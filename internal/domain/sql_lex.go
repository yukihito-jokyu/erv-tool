package domain

import (
	"slices"
	"strconv"
	"strings"
)

// sqlTokenKind は、SQL を字句に分けたときの字句の種類。
type sqlTokenKind int

const (
	// sqlTokenWord は、引用符の無い名前・キーワード・数。
	sqlTokenWord sqlTokenKind = iota
	sqlTokenQuoted
	// sqlTokenUnicodeQuoted は、U&"…" の名前。中の \XXXX と UESCAPE は解かない。
	sqlTokenUnicodeQuoted
	sqlTokenString
	sqlTokenParam
	sqlTokenOpen
	sqlTokenClose
	sqlTokenComma
	sqlTokenSemicolon
	sqlTokenDot
	sqlTokenOther
)

// sqlToken は、SQL の字句 1 つ。start と end は SQL の中の位置（end は字句の後ろ）。
// 空白とコメントは字句にしない。
type sqlToken struct {
	kind  sqlTokenKind
	start int
	end   int
	// word は、sqlTokenWord を大文字にしたもの。ほかの種類では空。
	word string
	// param は、sqlTokenParam の $n の n。
	param int
}

// lexPostgres は、PostgreSQL の SQL を字句に分ける。文字列・引用符で囲んだ名前・コメント・ドル引用符の読み方は、
// パラメータを数える countPostgresPlaceholders と同じ。
func lexPostgres(sql string) []sqlToken {
	return lexPostgresN(sql, -1)
}

// lexPostgresN は、lexPostgres と同じく字句に分け、先頭から limit 個までを返す。limit が負なら全部を返す。
func lexPostgresN(sql string, limit int) []sqlToken {
	var toks []sqlToken

	for i := 0; i < len(sql) && len(toks) != limit; {
		tok, next := lexPostgresOne(sql, i)
		if tok.end > tok.start {
			toks = append(toks, tok)
		}

		i = next
	}

	return toks
}

// lexPostgresOne は、sql[i] から字句を 1 つ読み、字句と次の位置を返す。空白とコメントなら、空の字句を返す。
func lexPostgresOne(sql string, i int) (sqlToken, int) {
	c := sql[i]
	single := func(kind sqlTokenKind) (sqlToken, int) {
		return sqlToken{kind: kind, start: i, end: i + 1}, i + 1
	}

	switch {
	case c == '\'':
		end := skipPostgresString(sql, i, false)

		return sqlToken{kind: sqlTokenString, start: i, end: end}, end

	case (c == 'e' || c == 'E') && i+1 < len(sql) && sql[i+1] == '\'':
		end := skipPostgresString(sql, i+1, true)

		return sqlToken{kind: sqlTokenString, start: i, end: end}, end

	case c == '"':
		end := skipQuoted(sql, i, '"', false)

		return sqlToken{kind: sqlTokenQuoted, start: i, end: end}, end

	case (c == 'u' || c == 'U') && strings.HasPrefix(sql[i+1:], `&"`):
		end := skipQuoted(sql, i+len("U&"), '"', false)

		return sqlToken{kind: sqlTokenUnicodeQuoted, start: i, end: end}, end

	case (c == 'u' || c == 'U') && strings.HasPrefix(sql[i+1:], "&'"):
		end := skipPostgresString(sql, i+len("U&"), false)

		return sqlToken{kind: sqlTokenString, start: i, end: end}, end

	case strings.HasPrefix(sql[i:], "--"):
		return sqlToken{}, skipLine(sql, i, "\n\r")
	case strings.HasPrefix(sql[i:], "/*"):
		return sqlToken{}, skipPostgresBlockComment(sql, i)
	case c == '$' && (i == 0 || !isIdentByte(sql[i-1])):
		return lexDollar(sql, i)
	case isIdentByte(c):
		end := i
		for end < len(sql) && (isIdentByte(sql[end]) || sql[end] == '$') {
			end++
		}

		return sqlToken{kind: sqlTokenWord, start: i, end: end, word: strings.ToUpper(sql[i:end])}, end

	case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
		return sqlToken{}, i + 1
	}

	return single(punctKind(c))
}

func punctKind(c byte) sqlTokenKind {
	switch c {
	case '(':
		return sqlTokenOpen
	case ')':
		return sqlTokenClose
	case ',':
		return sqlTokenComma
	case ';':
		return sqlTokenSemicolon
	case '.':
		return sqlTokenDot
	default:
		return sqlTokenOther
	}
}

// lexDollar は、$ で始まる字句（$n かドル引用符の文字列）を読む。$ だけなら、ほかの記号として返す。
func lexDollar(sql string, i int) (sqlToken, int) {
	end, num := scanDollar(sql, i)

	switch {
	case num > 0:
		return sqlToken{kind: sqlTokenParam, start: i, end: end, param: num}, end
	case end > i+1:
		return sqlToken{kind: sqlTokenString, start: i, end: end}, end
	default:
		return sqlToken{kind: sqlTokenOther, start: i, end: end}, end
	}
}

// renumberParams は、sql の $n を、使っているものだけ小さい順に $1 から振り直し、振り直した順の値を返す。
// params は、元の SQL の $1 から順の値。sql の $n が params に無ければ、そのまま残す（DB が誤りにする）。
func renumberParams(sql string, params []SQLParam) (string, []SQLParam) {
	toks := lexPostgres(sql)

	var used []int

	for _, t := range toks {
		if t.kind == sqlTokenParam && t.param <= len(params) && !slices.Contains(used, t.param) {
			used = append(used, t.param)
		}
	}

	slices.Sort(used)

	var b strings.Builder

	last := 0

	for _, t := range toks {
		n := slices.Index(used, t.param)
		if t.kind != sqlTokenParam || n < 0 {
			continue
		}

		b.WriteString(sql[last:t.start])
		b.WriteString("$" + strconv.Itoa(n+1))

		last = t.end
	}

	b.WriteString(sql[last:])

	out := make([]SQLParam, 0, len(used))
	for _, n := range used {
		out = append(out, params[n-1])
	}

	return b.String(), out
}
