package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// resolveTableSQL は、文に書いたテーブルの名前を、文を流したのと同じ接続の search_path で、スキーマと名前に直す。
// to_regclass は、テーブルが無ければ誤りにせず NULL を返す。
const resolveTableSQL = `SELECT n.nspname, c.relname
FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.oid = pg_catalog.to_regclass($1)`

// dataChanges は、1 つの問い合わせを流した結果のコマンドタグ tags（空の結果を除いたもの）から、文が変えた行を返す。
// stmts は、tags と組んだ文（pairStatements）。組めなければ nil。
// 行数は、文ごとに PostgreSQL が返すコマンドタグ（INSERT 0 4・UPDATE 4 など）から取る。
// テーブルは、文の先頭に書いた対象（INSERT INTO <テーブル> など）を、流した後に同じ接続で pg_class から引く。
// 組めないとき、対象が読めない文（WITH … INSERT など）と、流した後に引くと違うかもしれない文（lookupSafe が偽）は、
// テーブルを分からないものにする。
// 行数を返さない TRUNCATE は行数を分からないものに、中で行を変えたかを返さない DO・CALL と、
// 足したか直したかを返さない INSERT … ON CONFLICT DO UPDATE は DataChangeUnknown にする。
// 0 行の文と、行を変えない文（SELECT など）は返さない。
func dataChanges(
	ctx context.Context,
	conn *pgx.Conn,
	stmts []domain.PostgresStatement,
	tags []pgconn.CommandTag,
	lookupSafe []bool,
) ([]domain.DataChange, error) {
	var changes []domain.DataChange

	for i, tag := range tags {
		var stmt *domain.PostgresStatement
		if stmts != nil {
			stmt = &stmts[i]
		}

		p, ok := dataChangeOf(tag, stmt)
		if !ok {
			continue
		}

		if stmt != nil && lookupSafe[i] && stmt.Target() != "" {
			table, err := resolveTable(ctx, conn, stmt.Target())
			if err != nil {
				return nil, err
			}

			p.Table = table
		}

		c, err := domain.NewDataChange(p)
		if err != nil {
			return nil, fmt.Errorf("postgres: %w", err)
		}

		changes = append(changes, c)
	}

	return changes, nil
}

// lookupSafety は、1 つの問い合わせの文 stmts ごとに、流した後にテーブルを引いても、流したときと同じものを引くかを返す。
// 後ろの文が名前の引き方を変えうる（NameChange が All か、対象と同じ名前を持つ）か、SET LOCAL が効いているときに流した
// 文の後ろでトランザクションが終わる（後ろに COMMIT などがあるか、問い合わせの後でトランザクションの外にいる）なら偽。
// local は、問い合わせの前から SET LOCAL が効いているかもしれないこと、idleAfter は、問い合わせの後でトランザクションの外に
// いること。問い合わせの後も SET LOCAL が効いているかもしれないかを localAfter で返す。
func lookupSafety(stmts []domain.PostgresStatement, local, idleAfter bool) ([]bool, bool) {
	safe := make([]bool, len(stmts))
	localAt := make([]bool, len(stmts))

	for i, st := range stmts {
		localAt[i] = local
		local = local || st.SetsLocal()
	}

	all, ended := false, idleAfter
	names := map[string]bool{}

	for i := len(stmts) - 1; i >= 0; i-- {
		safe[i] = !all && (len(names) == 0 || !names[stmts[i].TargetName()]) && (!ended || !localAt[i])

		change := stmts[i].NameChange()
		all = all || change.All

		for _, n := range change.Names {
			names[n] = true
		}

		ended = ended || endsTransaction(stmts[i])
	}

	return safe, local && !idleAfter
}

// endsTransaction は、st がトランザクションを閉じる文（COMMIT・ROLLBACK など）かを返す。
func endsTransaction(st domain.PostgresStatement) bool {
	v := st.Verb()

	return st.ControlsTransaction() && v != "BEGIN" && v != "START"
}

// rowTagVerbs は、行を変えたことを返すコマンドタグの最初の語。
var rowTagVerbs = []string{"INSERT", "UPDATE", "DELETE", "MERGE", "COPY"}

// pairStatements は、sql を分けた文のうち空でないものを、同じ順に tags（空の結果を除いたもの）と組んで返す。
// 空の文（「;;」の後ろ）には、PostgreSQL は結果を返さない。
// 数が合わないか、行を変えたタグ（rowTagVerbs）の語が、組んだ文の最初の語とも WITH・EXECUTE とも違えば、
// 組めないとして nil を返す。
func pairStatements(sql string, tags []pgconn.CommandTag) []domain.PostgresStatement {
	var stmts []domain.PostgresStatement

	for _, st := range domain.SplitPostgresSQL(sql) {
		if !st.Empty() {
			stmts = append(stmts, st)
		}
	}

	if len(stmts) != len(tags) {
		return nil
	}

	for i, tag := range tags {
		if !isRowTag(tag) {
			continue
		}

		verb, _, _ := strings.Cut(tag.String(), " ")
		if v := stmts[i].Verb(); v != verb && v != "WITH" && v != "EXECUTE" {
			return nil
		}
	}

	return stmts
}

// isRowTag は、tag が行を変えたことを返すタグ（rowTagVerbs で始まる）かを返す。
func isRowTag(tag pgconn.CommandTag) bool {
	verb, _, _ := strings.Cut(tag.String(), " ")

	return slices.Contains(rowTagVerbs, verb)
}

// dataChangeOf は、コマンドタグ tag から、文が変えた行の種類と行数を返す。行を変えていなければ ok は偽。
// stmt は、そのタグを返した文。分からなければ nil。COPY は、stmt が COPY … TO なら行を変えていないとし、
// stmt が分からなければ DataChangeUnknown にする。
func dataChangeOf(tag pgconn.CommandTag, stmt *domain.PostgresStatement) (domain.DataChangeParams, bool) {
	// 括弧の中で行を変えた文（データを変える CTE など）の行は、タグに出ない。
	if stmt != nil && (tag.Select() || isRowTag(tag)) && stmt.NestsRowChange() {
		return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true
	}

	var kind domain.DataChangeKind

	switch {
	case tag.Insert():
		kind = domain.DataChangeInsert
		// 文が分からなければ、ON CONFLICT DO UPDATE で直したかも分からないが、決めのとおり insert にする。
		if stmt != nil && stmt.UpdatesOnConflict() {
			kind = domain.DataChangeUnknown
		}

	case tag.Update(), strings.HasPrefix(tag.String(), "MERGE "):
		kind = domain.DataChangeUpdate
	case tag.Delete():
		kind = domain.DataChangeDelete
	case strings.HasPrefix(tag.String(), "COPY "):
		// 文が分からなければ、COPY … TO（行を変えない）か COPY … FROM かも分からない。
		switch {
		case stmt == nil:
			return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true
		case !stmt.CopiesIn():
			return domain.DataChangeParams{}, false
		}

		kind = domain.DataChangeInsert

	case tag.String() == "EXPLAIN":
		// EXPLAIN ANALYZE は文を流すが、タグに変えた行の数が出ない。
		if stmt == nil || !stmt.AnalyzesRowChange() {
			return domain.DataChangeParams{}, false
		}

		return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true

	case tag.String() == "TRUNCATE TABLE":
		return domain.DataChangeParams{Kind: domain.DataChangeDelete}, true
	case tag.String() == "DO", tag.String() == "CALL":
		return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true
	default:
		return domain.DataChangeParams{}, false
	}

	if tag.RowsAffected() == 0 {
		return domain.DataChangeParams{}, false
	}

	return domain.DataChangeParams{Kind: kind, Rows: tag.RowsAffected()}, true
}

// resolveTable は、文に書いたテーブルの名前 name を、スキーマと名前に直す。テーブルが無ければゼロ値を返す。
func resolveTable(ctx context.Context, conn *pgx.Conn, name string) (domain.TableNameParams, error) {
	var p domain.TableNameParams

	err := conn.QueryRow(ctx, resolveTableSQL, pgx.QueryExecModeExec, name).Scan(&p.Namespace, &p.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TableNameParams{}, nil
	}

	if err != nil {
		return domain.TableNameParams{}, fmt.Errorf("postgres: resolve table %s: %w", name, err)
	}

	return p, nil
}
