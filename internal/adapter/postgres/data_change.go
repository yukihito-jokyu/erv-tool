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

// dataChanges は、sql を流した結果 results から、文が変えた行を返す。
// 行数は、文ごとに PostgreSQL が返すコマンドタグ（INSERT 0 4・UPDATE 4 など）から取る。
// テーブルは、文の先頭に書いた対象（INSERT INTO <テーブル> など）を、同じ接続で pg_class から引く。
// sql を分けた文の数と結果の数が合わないか、対象が読めない文（WITH … INSERT など）は、テーブルを分からないものにする。
// 行数を返さない TRUNCATE は行数を分からないものに、中で行を変えたかを返さない DO・CALL は DataChangeUnknown にする。
// 0 行の文と、行を変えない文（SELECT など）は返さない。
func dataChanges(
	ctx context.Context,
	conn *pgx.Conn,
	sql string,
	results []*pgconn.Result,
) ([]domain.DataChange, error) {
	stmts := domain.SplitPostgresSQL(sql)
	paired := len(stmts) == len(results)

	var changes []domain.DataChange

	for i, r := range results {
		target := ""
		if paired {
			target = stmts[i].SQL()
		}

		p, ok := dataChangeOf(r.CommandTag, target)
		if !ok {
			continue
		}

		if name := targetTable(target); name != "" && p.Kind != domain.DataChangeUnknown {
			table, err := resolveTable(ctx, conn, name)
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

// dataChangeOf は、コマンドタグ tag から、文が変えた行の種類と行数を返す。行を変えていなければ ok は偽。
// stmt は、そのタグを返した文。分からなければ空。COPY は、stmt が COPY … TO と分かれば行を変えていないとする。
func dataChangeOf(tag pgconn.CommandTag, stmt string) (domain.DataChangeParams, bool) {
	var kind domain.DataChangeKind

	switch {
	case tag.Insert():
		kind = domain.DataChangeInsert

	case tag.Update(), strings.HasPrefix(tag.String(), "MERGE "):
		kind = domain.DataChangeUpdate
	case tag.Delete():
		kind = domain.DataChangeDelete
	case strings.HasPrefix(tag.String(), "COPY "):
		if stmt != "" && targetTable(stmt) == "" {
			return domain.DataChangeParams{}, false
		}

		kind = domain.DataChangeInsert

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

// maxTargetTokens は、targetTable が読む、文の先頭の字句の数の上限。
// COPY の列の並び（テーブルの列は 1600 まで。名前と「,」で 3200 字句）の後ろの FROM まで読める数にする。
const maxTargetTokens = 3300

// onlyWord は、継承の子のテーブルを含めないことを表す語。対象のテーブルの前に書ける。
const onlyWord = "only"

// targetLeads は、行を変える文の最初の語ごとに、対象のテーブルの前に来る語の並び。
// 各段は、その位置に来てよい語で、空の語があれば、その段を飛ばしてよい。
var targetLeads = map[string][][]string{
	"insert":   {{"into"}},
	"update":   {{onlyWord, ""}},
	"delete":   {{"from"}, {onlyWord, ""}},
	"merge":    {{"into"}, {onlyWord, ""}},
	"truncate": {{"table", ""}, {onlyWord, ""}},
	"copy":     {},
}

// targetTable は、行を変える文 stmt の対象のテーブルを、文に書いたまま（引用符・スキーマを含めて）返す。読めなければ空。
// 読むのは次の形だけで、WITH で始まる文などは読まない。
//
//	INSERT INTO <テーブル>
//	UPDATE [ONLY] <テーブル>
//	DELETE FROM [ONLY] <テーブル>
//	MERGE INTO [ONLY] <テーブル>
//	TRUNCATE [TABLE] [ONLY] <テーブル>   （テーブルが 1 つのときだけ）
//	COPY <テーブル> [(<列>, …)] FROM
func targetTable(stmt string) string {
	toks := sqlTokens(stmt, maxTargetTokens)
	if len(toks) == 0 {
		return ""
	}

	lead, ok := targetLeads[toks[0].word]
	if !ok {
		return ""
	}

	i, ok := skipLead(toks, lead)
	if !ok {
		return ""
	}

	name, next := qualifiedName(toks, i)
	if name == "" || !targetEnds(toks[0].word, toks, next) {
		return ""
	}

	return name
}

// skipLead は、toks の最初の語の後ろから、lead の段の順に語を読み、読んだ後ろの位置を返す。
// 飛ばせない段の語が無ければ ok は偽。
func skipLead(toks []sqlToken, lead [][]string) (int, bool) {
	i := 1

	for _, words := range lead {
		switch {
		case i < len(toks) && toks[i].word != "" && slices.Contains(words, toks[i].word):
			i++
		case !slices.Contains(words, ""):
			return i, false
		}
	}

	return i, true
}

// targetEnds は、最初の語が first の文で、テーブルの名前の後ろ toks[next] からが、対象を 1 つに決める形かを返す。
// TRUNCATE はテーブルが 1 つのとき、COPY は列の並びの後ろが FROM のとき（行を足すとき）だけ真。
func targetEnds(first string, toks []sqlToken, next int) bool {
	switch first {
	case "truncate":
		return next >= len(toks) || toks[next].text != ","
	case "copy":
		if next < len(toks) && toks[next].text == "(" {
			next = skipParens(toks, next)
		}

		return next < len(toks) && toks[next].word == "from"
	}

	return true
}

// qualifiedName は、toks[i] から「名前 [. 名前]…」を読み、書いたままの文字と、その後ろの位置を返す。読めなければ空。
func qualifiedName(toks []sqlToken, i int) (string, int) {
	var b strings.Builder

	for {
		if i >= len(toks) || !toks[i].ident {
			return "", i
		}

		b.WriteString(toks[i].text)

		i++
		if i >= len(toks) || toks[i].text != "." {
			return b.String(), i
		}

		b.WriteString(".")

		i++
	}
}

// skipParens は、toks[i] の「(」から、対になる「)」の後ろの位置を返す。閉じていなければ len(toks) を返す。
func skipParens(toks []sqlToken, i int) int {
	depth := 0

	for ; i < len(toks); i++ {
		switch toks[i].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}

	return len(toks)
}

// sqlToken は、文の先頭の字句 1 つ。
type sqlToken struct {
	// text は書いたままの字句。
	text string
	// word は、引用符で囲まない名前なら、その小文字。ほかは空。
	word string
	// ident は、名前（引用符で囲んだものを含む）であること。
	ident bool
}

// sqlTokens は、stmt の先頭から、空白とコメント（-- と、入れ子にできる /* */）を飛ばして、字句を max 個まで返す。
// 字句は、名前（英数字・_・$ と ASCII の外の文字）、引用符で囲んだ名前、それ以外の 1 文字。
// 文字列（'…'）とドル引用符は、対象のテーブルより後ろにしか来ないので、そこで読むのをやめる。
func sqlTokens(stmt string, limit int) []sqlToken {
	var toks []sqlToken

	for i := 0; i < len(stmt) && len(toks) < limit; {
		c := stmt[i]

		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case strings.HasPrefix(stmt[i:], "--"):
			i = skipLineComment(stmt, i)
		case strings.HasPrefix(stmt[i:], "/*"):
			i = skipBlockComment(stmt, i)
		case c == '"':
			end := skipQuotedName(stmt, i)
			toks = append(toks, sqlToken{text: stmt[i:end], ident: true})
			i = end

		case c == '\'' || c == '$':
			return toks
		case isNameByte(c):
			end := i
			for end < len(stmt) && (isNameByte(stmt[end]) || stmt[end] == '$') {
				end++
			}

			toks = append(toks, sqlToken{text: stmt[i:end], word: strings.ToLower(stmt[i:end]), ident: true})
			i = end

		default:
			toks = append(toks, sqlToken{text: stmt[i : i+1]})
			i++
		}
	}

	return toks
}

func isNameByte(c byte) bool {
	return c == '_' || c >= 0x80 || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func skipLineComment(s string, i int) int {
	for i < len(s) && s[i] != '\n' && s[i] != '\r' {
		i++
	}

	return i
}

func skipBlockComment(s string, i int) int {
	depth := 0

	for i < len(s) {
		switch {
		case strings.HasPrefix(s[i:], "/*"):
			depth++
			i += 2
		case strings.HasPrefix(s[i:], "*/"):
			depth--
			i += 2

			if depth == 0 {
				return i
			}

		default:
			i++
		}
	}

	return i
}

// skipQuotedName は、s[i] の「"」から、閉じる「"」の後ろの位置を返す。「""」は名前の中の「"」。
func skipQuotedName(s string, i int) int {
	for j := i + 1; j < len(s); j++ {
		if s[j] != '"' {
			continue
		}

		if j+1 < len(s) && s[j+1] == '"' {
			j++

			continue
		}

		return j + 1
	}

	return len(s)
}
