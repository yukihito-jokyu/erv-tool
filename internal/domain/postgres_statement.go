package domain

import "strings"

// PostgresStatement は、SQL を PostgreSQL の文に分けた 1 つ。
type PostgresStatement struct {
	sql  string
	line int
}

// SQL は文を返す。分ける前の SQL の一部を、そのまま切り出したもの。
func (s PostgresStatement) SQL() string {
	return s.sql
}

// Line は、分ける前の SQL の中で、文が始まる行（1 から）を返す。
func (s PostgresStatement) Line() int {
	return s.line
}

// SplitPostgresSQL は、sql を PostgreSQL の文に分ける。文は「;」で終わる。
// 文字列（'…'・E'…'）、引用符で囲んだ名前、コメント（-- と、入れ子にできる /* */）、ドル引用符（$$…$$・$tag$…$tag$）、
// 括弧の中、SQL で書いた関数の本体（BEGIN ATOMIC … END）の中の「;」では分けない。
//
// 文は sql をそのまま切り出し、つなぐと sql に戻る。文と文の間の空白とコメントは前の文の後ろに付け、
// 最後の文の後ろの空白とコメントも最後の文に付ける。SQL の無い sql（空・コメントだけ）は、そのまま 1 つの文にする。
func SplitPostgresSQL(sql string) []PostgresStatement {
	sp := postgresSplitter{sql: sql, line: 1}

	for i := 0; i < len(sql); {
		i = sp.next(i)
	}

	sp.emit(len(sql))

	return sp.stmts
}

// postgresSplitter は、SplitPostgresSQL の途中の状態。
type postgresSplitter struct {
	sql   string
	stmts []PostgresStatement
	// start は、まだ切り出していない文の始まり。line はその行。
	start int
	line  int
	// ended は、文が「;」で終わり、次の文の始まりを待っていること。
	ended bool
	// depth は閉じていない括弧の数、atomic は閉じていない BEGIN ATOMIC と、その中の CASE の数。
	depth  int
	atomic int
	// prev は、すぐ前の字句が語ならその語。語でなければ空。
	prev string
}

// next は、sql[i] から始まる字句を 1 つ読み、その後ろの位置を返す。
func (sp *postgresSplitter) next(i int) int {
	sql := sp.sql

	switch c := sql[i]; {
	case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
		return i + 1
	case strings.HasPrefix(sql[i:], "--"):
		return skipLine(sql, i, "\n\r")
	case strings.HasPrefix(sql[i:], "/*"):
		return skipPostgresBlockComment(sql, i)
	}

	sp.begin(i)

	switch c := sql[i]; {
	case c == '\'':
		return sp.token(skipPostgresString(sql, i, false))
	case (c == 'e' || c == 'E') && i+1 < len(sql) && sql[i+1] == '\'':
		return sp.token(skipPostgresString(sql, i+1, true))
	case c == '"':
		return sp.token(skipQuoted(sql, i, '"', false))
	case c == '$':
		end, _ := scanDollar(sql, i)

		return sp.token(end)

	case isIdentByte(c):
		end := i
		for end < len(sql) && (isIdentByte(sql[end]) || sql[end] == '$') {
			end++
		}

		sp.word(sql[i:end])

		return end

	case c == '(':
		sp.depth++
	case c == ')':
		sp.depth = max(sp.depth-1, 0)
	case c == ';' && sp.depth == 0 && sp.atomic == 0:
		sp.ended = true
	}

	return sp.token(i + 1)
}

// begin は、i から字句が始まる前に呼ぶ。前の文が「;」で終わっていれば、i の前までを前の文として切り出す。
func (sp *postgresSplitter) begin(i int) {
	if sp.ended {
		sp.emit(i)
	}
}

// emit は、sp.start から end の前までを 1 つの文にする。
func (sp *postgresSplitter) emit(end int) {
	if end == sp.start && len(sp.stmts) > 0 {
		return
	}

	text := sp.sql[sp.start:end]
	sp.stmts = append(sp.stmts, PostgresStatement{sql: text, line: sp.line})
	sp.line += countLineBreaks(text)
	sp.start = end
	*sp = postgresSplitter{sql: sp.sql, stmts: sp.stmts, start: sp.start, line: sp.line}
}

// token は、語でない字句を読んだ後に呼び、その後ろの位置 end をそのまま返す。
func (sp *postgresSplitter) token(end int) int {
	sp.prev = ""

	return end
}

// word は語を読んだ後に呼ぶ。BEGIN ATOMIC と、その中の CASE と END を数える。
func (sp *postgresSplitter) word(w string) {
	switch {
	case sp.atomic == 0 && strings.EqualFold(sp.prev, "begin") && strings.EqualFold(w, "atomic"):
		sp.atomic = 1
	case sp.atomic > 0 && strings.EqualFold(w, "case"):
		sp.atomic++
	case sp.atomic > 0 && strings.EqualFold(w, "end"):
		sp.atomic--
	}

	sp.prev = w
}

// SQLLineAt は、position（text の 1 から数えた文字の位置）が text の何行目かを返す。
// 改行は \n・\r\n・\r のどれでもよく、改行の文字はその前の行に数える。
// position が文字数 + 1（入力の終わり）なら、最後の文字の行（text が空なら 1）を返す。
// position が 0 以下か、それより後ろなら 0 を返す。
func SQLLineAt(text string, position int) int {
	if position <= 0 {
		return 0
	}

	line, last, n := 1, 1, 0

	for i := range text {
		n++
		if n == position {
			return line
		}

		last = line

		if isLineBreak(text, i) {
			line++
		}
	}

	if position == n+1 {
		return last
	}

	return 0
}

// countLineBreaks は、text の改行（\n・\r\n・\r）の数を返す。
func countLineBreaks(text string) int {
	n := 0

	for i := range len(text) {
		if isLineBreak(text, i) {
			n++
		}
	}

	return n
}

// isLineBreak は、text[i] で 1 つの改行が終わるかを返す。\r\n は \n で終わる 1 つの改行とする。
func isLineBreak(text string, i int) bool {
	switch text[i] {
	case '\n':
		return true
	case '\r':
		return i+1 >= len(text) || text[i+1] != '\n'
	}

	return false
}
