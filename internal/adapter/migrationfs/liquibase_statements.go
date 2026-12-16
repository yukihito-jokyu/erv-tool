package migrationfs

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// liquibaseStatements は、changeset の SQL を、Liquibase と同じく流す文に分ける。
// Liquibase の StringUtil.processMultiLineSQL（main 5fbc433）を写したもの。
//   - strip なら、コメントを除く（stripComments の既定は true）
//   - split が偽なら分けない（splitStatements の既定は true）
//   - 区切りは、endDelimiter が無ければ「;」と、行頭の「/」か「go」。あればその文字列
//   - BEGIN から END の間は区切らない（BEGIN TRANSACTION などは除く）
//
// endDelimiter が2文字以上なら、Liquibase は文を分けるときだけ Java の正規表現として当てる。
// split なのに Go の正規表現で読めなければ誤りを返す。
func liquibaseStatements(sql string, strip, split bool, endDelimiter *string) ([]string, error) {
	tokens := liquibaseTokens(sql, !strip)

	var d liquibaseDelimiter

	if split {
		var err error
		if d, err = newLiquibaseDelimiter(endDelimiter); err != nil {
			return nil, err
		}
	}

	if endDelimiter != nil {
		tokens = mergeDelimiterTokens(tokens, *endDelimiter)
	}

	sp := statementSplitter{split: split, delimiter: d}
	for i, piece := range tokens {
		sp.nest(piece, nextPiece(tokens[i+1:]))
		sp.add(piece)
	}

	sp.flush()

	return sp.stmts, nil
}

// statementSplitter は、字句を1つずつ受け取り、Liquibase と同じく文に分ける。
type statementSplitter struct {
	split         bool
	delimiter     liquibaseDelimiter
	stmts         []string
	cur           strings.Builder
	prev          *string
	prevDelimiter bool
	// depth は、閉じていない BEGIN の数。
	depth int
}

// nest は、BEGIN と END を数える。next は、次の空白でない字句。
func (s *statementSplitter) nest(piece, next string) {
	switch {
	case strings.EqualFold(piece, "BEGIN") && !equalFoldAny(next, "transaction", "trans", "tran") &&
		!equalFoldAny(next, "dialog", "conversation", "distributed"):
		s.depth++
	case strings.EqualFold(piece, "END") && s.depth > 0 && !equalFoldAny(next, "transaction", "trans", "tran"):
		s.depth--
	}
}

// add は、piece が区切りなら文を閉じ、そうでなければ文に足す。区切りの後の空白と、文の前の空白は足さない。
func (s *statementSplitter) add(piece string) {
	if s.depth == 0 && s.split && s.delimiter.is(piece, s.prev) {
		s.flush()

		s.prevDelimiter = true
	} else {
		if blank := javaTrim(piece) == ""; (!s.prevDelimiter || !blank) && (s.cur.Len() > 0 || !blank) {
			s.cur.WriteString(piece)
		}

		s.prevDelimiter = false
	}

	s.prev = &piece
}

func (s *statementSplitter) flush() {
	if stmt := javaTrim(s.cur.String()); stmt != "" {
		s.stmts = append(s.stmts, stmt)
	}

	s.cur.Reset()
}

func nextPiece(tokens []string) string {
	for _, t := range tokens {
		if s := javaTrim(t); s != "" {
			return s
		}
	}

	return ""
}

func equalFoldAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.EqualFold(s, w) {
			return true
		}
	}

	return false
}

var errLiquibaseEndDelimiter = errors.New("endDelimiter cannot be read as a regular expression")

// liquibaseDelimiter は、Liquibase の StringUtil.isDelimiter の区切りの見分け方。
type liquibaseDelimiter struct {
	text *string
	// re は、2文字以上の endDelimiter を Java の正規表現として当てるもの。
	re *regexp.Regexp
}

func newLiquibaseDelimiter(endDelimiter *string) (liquibaseDelimiter, error) {
	d := liquibaseDelimiter{text: endDelimiter}
	if endDelimiter == nil || utf8.RuneCountInString(*endDelimiter) == 1 {
		return d, nil
	}

	re, err := regexp.Compile(`^(?:[\t\n\v\f\r ]*` + strings.ToLower(*endDelimiter) + `)$`)
	if err != nil {
		return liquibaseDelimiter{}, fmt.Errorf("%w: %q", errLiquibaseEndDelimiter, *endDelimiter)
	}

	d.re = re

	return d, nil
}

// is は、piece が区切りかを返す。prev は1つ前の字句で、無ければ nil。
func (d liquibaseDelimiter) is(piece string, prev *string) bool {
	afterNewline := prev == nil || strings.HasSuffix(*prev, "\n")

	if d.text == nil {
		return piece == ";" || ((strings.EqualFold(piece, "go") || piece == "/") && afterNewline)
	}

	if d.re == nil {
		if *d.text == "/" && !afterNewline {
			return false
		}

		return strings.EqualFold(piece, *d.text)
	}

	before := "null"
	if prev != nil {
		before = *prev
	}

	return strings.EqualFold(piece, *d.text) || d.re.MatchString(strings.ToLower(before+piece))
}

// mergeDelimiterTokens は、Liquibase の StringUtil.mergeTokens と同じく、続けて並ぶと endDelimiter になる字句を1つにする。
// Liquibase と同じく、末尾で endDelimiter になりきらなかった字句は捨てる。
func mergeDelimiterTokens(tokens []string, endDelimiter string) []string {
	var out, pending []string

	for _, t := range tokens {
		if len(pending) == 0 {
			if strings.HasPrefix(endDelimiter, t) {
				pending = append(pending, t)
			} else {
				out = append(out, t)
			}

			continue
		}

		merged := strings.Join(pending, "") + t

		switch {
		case merged == endDelimiter:
			out = append(out, merged)
			pending = nil
		case strings.HasPrefix(endDelimiter, merged):
			pending = append(pending, t)
		default:
			out = append(out, pending...)
			out = append(out, t)
			pending = nil
		}
	}

	return out
}

// liquibaseTokens は、SQL を Liquibase の SimpleSqlGrammar.jj（main 5fbc433）の字句に分ける。
// 空白と、comments なら行と複数行のコメントも字句にする。区切りと BEGIN・END の見分けに要る字句だけを写し、
// 数の形は細かく分けない。Liquibase が字句にできない制御文字は、1文字の記号にする。
func liquibaseTokens(sql string, comments bool) []string {
	var tokens []string

	for i := 0; i < len(sql); {
		n, comment := tokenLen(sql[i:])
		if !comment || comments {
			tokens = append(tokens, sql[i:i+n])
		}

		i += n
	}

	return tokens
}

// tokenLen は、s の先頭の字句の長さと、それがコメントかを返す。
func tokenLen(s string) (int, bool) {
	r, size := utf8.DecodeRuneInString(s)

	switch {
	case isLiquibaseSpace(r):
		return spaceLen(s), false
	case strings.HasPrefix(s, "--"):
		if i := strings.IndexAny(s, "\r\n"); i >= 0 {
			return i, true
		}

		return len(s), true

	case strings.HasPrefix(s, "/*"):
		if i := strings.Index(s[len("/*"):], "*/"); i >= 0 {
			return len("/*") + i + len("*/"), true
		}

	case r == '\'' || r == '"' || r == '`' || r == '[':
		if n := quotedLen(s); n > 0 {
			return n, false
		}

	case r >= '0' && r <= '9':
		return numberLen(s), false
	case isIdentStart(r):
		if n := oracleQuoteLen(s); n > 0 {
			return n, false
		}

		n := identLen(s)

		return max(complexIdentLen(s, n), prefixedStringLen(s, n)), false
	}

	return size, false
}

func spaceLen(s string) int {
	n := 0

	for _, r := range s {
		if !isLiquibaseSpace(r) {
			break
		}

		n += utf8.RuneLen(r)
	}

	return n
}

// isLiquibaseSpace は、SimpleSqlGrammar の WHITESPACE の文字かを返す。
func isLiquibaseSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\u0085', '\u00A0', '\u1680', '\u180E', '\u200B', '\u200C', '\u200D',
		'\u2028', '\u2029', '\u202F', '\u205F', '\u2060', '\u3000', '\uFEFF':
		return true
	}

	return r >= '\u2000' && r <= '\u200A'
}

// isIdentStart は、SimpleSqlGrammar の S_IDENTIFIER の1文字目（英字・$・_・@・#・ほかの言語の文字）かを返す。
func isIdentStart(r rune) bool {
	return isASCIILetter(r) || strings.ContainsRune("$_@#", r) ||
		r >= 0x80 && (unicode.IsLetter(r) || r >= '\uFF00' && r <= '\uFFEF')
}

func identLen(s string) int {
	n := 0

	for _, r := range s {
		if !isIdentStart(r) && (r < '0' || r > '9') {
			break
		}

		n += utf8.RuneLen(r)
	}

	return n
}

// complexIdentLen は、長さ n の識別子の後に「.」でつないだ識別子（a.b や a . "b"）が続けば、全体の長さを返す。
func complexIdentLen(s string, n int) int {
	for {
		i := n + len(s[n:]) - len(strings.TrimLeft(s[n:], "\r\n "))
		if !strings.HasPrefix(s[i:], ".") {
			return n
		}

		i++
		i += len(s[i:]) - len(strings.TrimLeft(s[i:], "\r\n "))

		r, _ := utf8.DecodeRuneInString(s[i:])

		var m int

		switch {
		case isIdentStart(r):
			m = identLen(s[i:])
		case r == '"' || r == '`' || r == '[':
			m = quotedIdentLen(s[i:])
		}

		if m == 0 {
			return n
		}

		n = i + m
	}
}

// prefixedStringLen は、長さ n の識別子が文字列の前置き（u・e・n・r・b・rb・_utf8、大文字と小文字は区別しない）で、
// 直後に文字列が続けば、前置きを含めた文字列の長さを返す。当たらなければ 0。SimpleSqlGrammar の S_QUOTED_STRING と同じ。
func prefixedStringLen(s string, n int) int {
	if n >= len(s) || (s[n] != '\'' && s[n] != '"') ||
		!equalFoldAny(s[:n], "u", "e", "n", "r", "b", "rb", "_utf8") {
		return 0
	}

	if m := stringLen(s[n:], s[n]); m > 0 {
		return n + m
	}

	return 0
}

// numberLen は、数（12・1.5・1e3 など）の長さを返す。
func numberLen(s string) int {
	n := digitsLen(s)
	if strings.HasPrefix(s[n:], ".") {
		n += 1 + digitsLen(s[n+1:])
	}

	if n < len(s) && (s[n] == 'e' || s[n] == 'E') {
		i := n + 1
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}

		if m := digitsLen(s[i:]); m > 0 {
			n = i + m
		}
	}

	return n
}

func digitsLen(s string) int {
	return len(s) - len(strings.TrimLeft(s, "0123456789"))
}

// quotedLen は、s の先頭の文字列か引用した識別子の長さを返す。閉じていなければ 0。
// 「'」と「"」の文字列は、同じ引用符2つと「\」の後の1文字を中身とし、行をまたいでもよい。
// 「.」でつないだ名前（"a".b など）を続けられるのは、引用した識別子だけ。文字列（'a' など）には続けない。
func quotedLen(s string) int {
	n := 0
	if m := quotedIdentLen(s); m > 0 {
		n = complexIdentLen(s, m)
	}

	if q := s[0]; q == '\'' || q == '"' {
		n = max(n, stringLen(s, q))
	}

	return n
}

// stringLen は、s の先頭の q で囲んだ文字列の長さを返す。閉じていなければ 0。
// SimpleSqlGrammar の S_QUOTED_STRING と同じく、閉じる所の候補（「\'」の後と、引用符2つの1つ目を含めた引用符の後）の
// うち、いちばん後ろの所までを文字列にする。JavaCC は、いちばん長く当たる字句を選ぶため。
func stringLen(s string, q byte) int {
	end := 0

	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 < len(s) && s[i+1] == q {
				end = i + len(`\'`)
			}

			i++

		case q:
			end = i + 1

			if i+1 < len(s) && s[i+1] == q {
				i++

				continue
			}

			return end
		}
	}

	return end
}

// quotedIdentLen は、"x"・`x`・[x] の形の識別子の長さを返す。当たらなければ 0。中身は1文字以上で、改行を含まない。
// ただし [ の次の1文字は、数字と ] でなければ何でもよい（改行でもよい）。SimpleSqlGrammar の S_QUOTED_IDENTIFIER と同じ。
func quotedIdentLen(s string) int {
	closing := map[byte]byte{'"': '"', '`': '`', '[': ']'}[s[0]]
	if closing == 0 || len(s) < 3 {
		return 0
	}

	start := 1

	if s[0] == '[' {
		if s[1] >= '0' && s[1] <= '9' || s[1] == ']' {
			return 0
		}

		start = 2
	}

	i := strings.IndexAny(s[start:], string(closing)+"\r\n")
	if i < 0 || s[start+i] != closing || start+i == 1 {
		return 0
	}

	return start + i + 1
}

// oracleQuoteLen は、Oracle の q'[...]' の形（N を前に付けてもよい）の文字列の長さを返す。当たらなければ 0。
// Liquibase と同じく、閉じていなければ最後までを1つの字句にする。
func oracleQuoteLen(s string) int {
	head := s
	if head[0] == 'n' || head[0] == 'N' {
		head = head[1:]
	}

	if len(head) <= len("q'") || (head[0] != 'q' && head[0] != 'Q') || head[1] != '\'' {
		return 0
	}

	body := head[len("q'"):]

	open, size := utf8.DecodeRuneInString(body)
	if strings.ContainsRune(" \t\n\r", open) {
		return 0
	}

	closing := map[rune]rune{'[': ']', '{': '}', '(': ')', '<': '>'}[open]
	if closing == 0 {
		closing = open
	}

	offset := len(s) - len(body) + size
	prev := rune(0)

	for j, r := range s[offset:] {
		if prev == closing && r == '\'' {
			return offset + j + 1
		}

		prev = r
	}

	return len(s)
}

func isASCIILetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}
