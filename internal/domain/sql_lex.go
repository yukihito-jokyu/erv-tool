package domain

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// sqlTokenKind は、SQL を字句に分けたときの字句の種類。
type sqlTokenKind int

const (
	// sqlTokenWord は、引用符の無い名前・キーワード・数。
	sqlTokenWord sqlTokenKind = iota
	sqlTokenQuoted
	// sqlTokenUnicodeQuoted は、U&"…" の名前。後ろに UESCAPE '<文字>' が続けば、それも含める。解くのは unicodeName。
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
		end := uescapeEnd(sql, skipQuoted(sql, i+len("U&"), '"', false))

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

// uescapeEnd は、U&"…" の後ろの位置 i から、空白とコメントをはさんで UESCAPE '<文字>' が続けば、その後ろの位置を返す。
// 続かなければ i を返す。
func uescapeEnd(sql string, i int) int {
	word, ok := nextPostgresToken(sql, i)
	if !ok || word.word != "UESCAPE" {
		return i
	}

	str, ok := nextPostgresToken(sql, word.end)
	if !ok || str.kind != sqlTokenString {
		return i
	}

	return str.end
}

// nextPostgresToken は、sql[i] から、空白とコメントを飛ばした次の字句を返す。無ければ ok は偽。
func nextPostgresToken(sql string, i int) (sqlToken, bool) {
	for i < len(sql) {
		tok, next := lexPostgresOne(sql, i)
		if tok.end > tok.start {
			return tok, true
		}

		i = next
	}

	return sqlToken{}, false
}

// unicodeName は、U&"…" [UESCAPE '<文字>'] の名前の字句 text を、PostgreSQL と同じく解く。「""」は「"」にし、
// エスケープの文字（既定は \）の後ろの 4 桁か、+ と 6 桁の 16 進数を文字にし、エスケープの文字を 2 つ重ねたものは 1 つにする。
// UTF-16 のサロゲートの対は 1 つの文字にする。英字を小文字にはしない。PostgreSQL が誤りにする形なら ok は偽。
func unicodeName(text string) (string, bool) {
	q := skipQuoted(text, len("U&"), '"', false)
	quoted := text[len("U&"):q]

	if len(quoted) < len(`""`) || !strings.HasSuffix(quoted, `"`) {
		return "", false
	}

	esc, ok := uescapeChar(text[q:])
	if !ok {
		return "", false
	}

	return decodeUnicodeEscapes(strings.ReplaceAll(quoted[1:len(quoted)-1], `""`, `"`), esc)
}

// uescapeChar は、U&"…" の後ろ rest（空か、UESCAPE '<文字>'）から、エスケープの文字を返す。
// PostgreSQL と同じく、1 バイトで、16 進数の数字・+・'・"・空白でない文字だけを受け付ける。
func uescapeChar(rest string) (byte, bool) {
	if rest == "" {
		return '\\', true
	}

	const quotedChar = len("'c'")

	lit := rest[len(rest)-min(len(rest), quotedChar):]
	if len(lit) != quotedChar || lit[0] != '\'' || lit[2] != '\'' {
		return 0, false
	}

	c := lit[1]
	if isHexDigit(c) || strings.IndexByte("+'\" \t\n\r\f\v", c) >= 0 {
		return 0, false
	}

	return c, true
}

// decodeUnicodeEscapes は、body のエスケープ esc を解く（unicodeName）。
func decodeUnicodeEscapes(body string, esc byte) (string, bool) {
	var units []rune

	for i := 0; i < len(body); {
		r, next, ok := unicodeEscapeAt(body, i, esc)
		if !ok {
			return "", false
		}

		units, i = append(units, r), next
	}

	return joinSurrogates(units)
}

// unicodeEscapeAt は、body[i] からの 1 文字を読み、その文字と後ろの位置を返す。エスケープなら解く。
// エスケープの後ろが 16 進数でないか、文字にならない数なら ok は偽。
func unicodeEscapeAt(body string, i int, esc byte) (rune, int, bool) {
	if body[i] != esc {
		r, size := utf8.DecodeRuneInString(body[i:])

		return r, i + size, true
	}

	if i+1 < len(body) && body[i+1] == esc {
		return rune(esc), i + len("\\\\"), true
	}

	start, digits := i+1, len("XXXX")
	if start < len(body) && body[start] == '+' {
		start, digits = start+1, len("XXXXXX")
	}

	if start+digits > len(body) {
		return 0, start, false
	}

	n, err := strconv.ParseUint(body[start:start+digits], 16, 32)
	if err != nil || n == 0 || n > unicode.MaxRune {
		return 0, start, false
	}

	return rune(n), start + digits, true
}

// joinSurrogates は、エスケープで書いた UTF-16 のサロゲートの対を 1 つの文字にする。対にならないサロゲートがあれば ok は偽。
func joinSurrogates(units []rune) (string, bool) {
	var b strings.Builder

	for i := 0; i < len(units); i++ {
		r := units[i]
		if utf16.IsSurrogate(r) {
			if i+1 >= len(units) {
				return "", false
			}

			r = utf16.DecodeRune(r, units[i+1])
			if r == unicode.ReplacementChar {
				return "", false
			}

			i++
		}

		b.WriteRune(r)
	}

	return b.String(), true
}

// isHexDigit は、c が 16 進数の数字かを返す。
func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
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
