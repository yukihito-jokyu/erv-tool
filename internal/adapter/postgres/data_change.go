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
// to_regclass は、テーブルが無ければ誤りにせず NULL を返す。一時表のスキーマ（pg_temp_<番号>）は、番号が接続ごとに
// 変わるので、どの接続でも同じ pg_temp と書く。
const resolveTableSQL = `SELECT
  CASE WHEN n.oid = pg_catalog.pg_my_temp_schema() THEN 'pg_temp' ELSE n.nspname END,
  c.relname
FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.oid = pg_catalog.to_regclass($1)`

// rowLog は、1 本の接続で流した文が変えた行を、流した順に持つ。取り消した文の分は除く。
type rowLog struct {
	changes []domain.DataChange
	// txStart は、今のトランザクション（BEGIN で始めたものか、問い合わせの暗黙のもの）が始まったときの changes の長さ。
	txStart int
	// savepoints は、今のトランザクションのセーブポイント。古い順。
	savepoints []savepoint
}

// savepoint は、セーブポイントの名前と、それを置いたときの changes の長さ。
type savepoint struct {
	name string
	at   int
}

// startQuery は、問い合わせを流す前に呼ぶ。inTx は、問い合わせの前にトランザクションの中にいること。
// 外にいれば、問い合わせが暗黙のトランザクションを始める。PostgreSQL は、問い合わせの中の BEGIN の前の文も
// BEGIN で始めたトランザクションに入れ、BEGIN の無い ROLLBACK は、問い合わせの中の前の文を取り消す。
func (l *rowLog) startQuery(inTx bool) {
	if !inTx {
		l.txStart, l.savepoints = len(l.changes), nil
	}
}

func (l *rowLog) add(c domain.DataChange) {
	l.changes = append(l.changes, c)
}

// apply は、トランザクションを進める文の step を当てる。name はセーブポイントの名前。
// 無いセーブポイントの名前なら、PostgreSQL が誤りにするので、何もしない。
func (l *rowLog) apply(step domain.PostgresTransactionStep, name string) error {
	switch step {
	case domain.PostgresTxCommit:
		l.txStart, l.savepoints = len(l.changes), nil
	case domain.PostgresTxRollback:
		l.changes, l.savepoints = l.changes[:l.txStart], nil
	case domain.PostgresTxSavepoint:
		l.savepoints = append(l.savepoints, savepoint{name: name, at: len(l.changes)})
	case domain.PostgresTxRelease:
		if i := l.savepointIndex(name); i >= 0 {
			l.savepoints = l.savepoints[:i]
		}

	case domain.PostgresTxRollbackTo:
		if i := l.savepointIndex(name); i >= 0 {
			l.changes, l.savepoints = l.changes[:l.savepoints[i].at], l.savepoints[:i+1]
		}

	case domain.PostgresTxNone, domain.PostgresTxBegin:
	}

	return nil
}

// all は、取り消していない変えた行を、流した順に返す。
func (l *rowLog) all() []domain.DataChange {
	return slices.Clone(l.changes)
}

// savepointIndex は、name のセーブポイントのうち、いちばん新しいものの位置を返す。無ければ -1。
func (l *rowLog) savepointIndex(name string) int {
	for i, sp := range slices.Backward(l.savepoints) {
		if sp.name == name {
			return i
		}
	}

	return -1
}

// record は、1 つの問い合わせを流した結果のコマンドタグ tags（空の結果を除いたもの）から、文が変えた行を s.rows に
// 足し、トランザクションを進める文（BEGIN・COMMIT・ROLLBACK・SAVEPOINT など）を s.rows に当てる。
// stmts は、tags と組んだ文（pairStatements）。組めなければ nil。lookupSafe は lookupSafety の結果。
func (s *migrationSession) record(
	ctx context.Context, stmts []domain.PostgresStatement, tags []pgconn.CommandTag, lookupSafe []bool,
) error {
	for i, tag := range tags {
		var stmt *domain.PostgresStatement
		if stmts != nil {
			stmt = &stmts[i]
		}

		stepped, err := s.rows.step(tag, stmt)
		if err != nil {
			return err
		}

		if stepped {
			continue
		}

		c, ok, err := dataChange(ctx, s.conn, tag, stmt, stmt != nil && lookupSafe[i])
		if err != nil {
			return err
		}

		if ok {
			s.rows.add(c)
		}
	}

	return nil
}

// step は、tag を返した文 stmt（分からなければ nil）がトランザクションを進める文なら、それを当てて stepped を真にする。
// 取り消したのが ROLLBACK か ROLLBACK TO か分からなければ、取り消しすぎたかもしれないので、DataChangeUnknown を足す。
func (l *rowLog) step(tag pgconn.CommandTag, stmt *domain.PostgresStatement) (bool, error) {
	step, name, uncertain := transactionStep(tag, stmt)
	if step == domain.PostgresTxNone {
		return false, nil
	}

	if err := l.apply(step, name); err != nil {
		return true, err
	}

	if uncertain {
		c, err := domain.NewDataChange(domain.DataChangeParams{Kind: domain.DataChangeUnknown})
		if err != nil {
			return true, fmt.Errorf("postgres: %w", err)
		}

		l.add(c)
	}

	return true, nil
}

// transactionStep は、tag を返した文 stmt がトランザクションをどう進めたかと、セーブポイントの名前を返す。
// stmt が分からなければ tag から読む。tag の ROLLBACK は ROLLBACK TO とも読めるので、ROLLBACK として uncertain を真にする。
// tag の SAVEPOINT・RELEASE は名前が分からないので、進めないとする。
func transactionStep(
	tag pgconn.CommandTag, stmt *domain.PostgresStatement,
) (domain.PostgresTransactionStep, string, bool) {
	if stmt != nil {
		step, name := stmt.TransactionStep()
		// 失敗したトランザクションの COMMIT は、取り消して ROLLBACK を返す。
		if step == domain.PostgresTxCommit && tag.String() == "ROLLBACK" {
			step = domain.PostgresTxRollback
		}

		return step, name, false
	}

	switch tag.String() {
	case "BEGIN", "START TRANSACTION":
		return domain.PostgresTxBegin, "", false
	case "COMMIT":
		return domain.PostgresTxCommit, "", false
	case "ROLLBACK":
		return domain.PostgresTxRollback, "", true
	}

	return domain.PostgresTxNone, "", false
}

// dataChange は、tag を返した文 stmt（分からなければ nil）が変えた行を返す。行を変えていなければ ok は偽。
// 行数は、PostgreSQL が返すコマンドタグ（INSERT 0 4・UPDATE 4 など）から取る。
// テーブルは、文の先頭に書いた対象（INSERT INTO <テーブル> など）を、流した後に同じ接続で pg_class から引く。
// 対象が読めない文（WITH … INSERT など）と、流した後に引くと違うかもしれない文（lookupSafe が偽）は、
// テーブルを分からないものにする。
// 行数を返さない TRUNCATE は行数を分からないものに、中で行を変えたかを返さない DO・CALL と、
// 足したか直したかを返さない INSERT … ON CONFLICT DO UPDATE は DataChangeUnknown にする。
// 0 行の文と、行を変えない文（SELECT など）は ok を偽にする。
func dataChange(
	ctx context.Context, conn *pgx.Conn, tag pgconn.CommandTag, stmt *domain.PostgresStatement, lookupSafe bool,
) (domain.DataChange, bool, error) {
	p, ok := dataChangeOf(tag, stmt)
	if !ok {
		return domain.DataChange{}, false, nil
	}

	if lookupSafe && stmt.Target() != "" {
		table, err := resolveTable(ctx, conn, stmt.Target())
		if err != nil {
			return domain.DataChange{}, false, err
		}

		p.Table = table
	}

	c, err := domain.NewDataChange(p)
	if err != nil {
		return domain.DataChange{}, false, fmt.Errorf("postgres: %w", err)
	}

	return c, true, nil
}

// lookupSafety は、1 つの問い合わせの文 stmts ごとに、流した後にテーブルを引いても、流したときと同じものを引くかを返す。
// 後ろの文が対象の名前の引き方を変えうる（NameChange が対象を覆う）か、トランザクションが終わるときに対象の名前の
// 引き方が変わりうる（前に流した SET LOCAL や ON COMMIT DROP の一時表。NameChangeAtTransactionEnd）ときに、文の後ろで
// トランザクションが終わる（後ろに COMMIT などがあるか、問い合わせの後でトランザクションの外にいる）なら偽。
// atEnd は、問い合わせの前から、トランザクションが終わるときに変わりうるもの、idleAfter は、問い合わせの後でトランザクションの
// 外にいること。問い合わせの後も、トランザクションが終わるときに変わりうるものを返す。
func lookupSafety(
	stmts []domain.PostgresStatement, atEnd domain.PostgresNameChange, idleAfter bool,
) ([]bool, domain.PostgresNameChange) {
	safe := make([]bool, len(stmts))
	atEndAt := make([]domain.PostgresNameChange, len(stmts))

	for i, st := range stmts {
		atEndAt[i] = atEnd
		atEnd = atEnd.With(st.NameChangeAtTransactionEnd())
	}

	var later domain.PostgresNameChange

	ended := idleAfter

	for i := len(stmts) - 1; i >= 0; i-- {
		safe[i] = !later.Covers(stmts[i]) && (!ended || !atEndAt[i].Covers(stmts[i]))
		later = later.With(stmts[i].NameChange())
		ended = ended || endsTransaction(stmts[i])
	}

	if idleAfter {
		return safe, domain.PostgresNameChange{}
	}

	return safe, atEnd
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
