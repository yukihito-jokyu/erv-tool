package domain

import "strings"

// PostgresStatement は、SQL を PostgreSQL の文に分けた 1 つ。
type PostgresStatement struct {
	sql  string
	line int
	// copyLine は、COPY … FROM STDIN の文なら、分ける前の SQL の中で COPY が始まる行。ほかの文なら 0。
	copyLine int
	// controlsTx は、文がトランザクションを開け閉めすること。
	controlsTx bool
}

// SQL は文を返す。分ける前の SQL の一部を、そのまま切り出したもの。
func (s PostgresStatement) SQL() string {
	return s.sql
}

// Line は、分ける前の SQL の中で、文が始まる行（1 から）を返す。
func (s PostgresStatement) Line() int {
	return s.line
}

// CopyFromStdinLine は、文が COPY … FROM STDIN なら、分ける前の SQL の中で COPY が始まる行を返す。ほかの文なら 0。
// COPY … FROM STDIN は、文の後ろにデータを送るまで終わらない。
func (s PostgresStatement) CopyFromStdinLine() int {
	return s.copyLine
}

// ControlsTransaction は、文がトランザクションを開け閉めする（BEGIN・START TRANSACTION・COMMIT・ROLLBACK・END・ABORT・
// PREPARE TRANSACTION で始まる）かを返す。PREPARE <名前> AS … は入らない。
// 文の先頭の語で見るので、BEGIN ATOMIC … END の関数、CASE … END、DO の本体の BEGIN … END は入らない。
// ROLLBACK [WORK | TRANSACTION] TO は、セーブポイントまで戻すだけでトランザクションを閉じないので入らない。
// SAVEPOINT・RELEASE も入らない。
func (s PostgresStatement) ControlsTransaction() bool {
	return s.controlsTx
}

// SplitPostgresSQL は、sql を PostgreSQL の文に分ける。文は「;」で終わる。
// 文字列（'…'・E'…'）、引用符で囲んだ名前、コメント（-- と、入れ子にできる /* */）、ドル引用符（$$…$$・$tag$…$tag$）、
// 括弧の中、SQL で書いた関数と手続きの本体（CREATE [OR REPLACE] FUNCTION・PROCEDURE の括弧の外の BEGIN ATOMIC … END）の中の「;」では分けない。
// COPY … FROM STDIN の文には、psql と同じく、後ろのデータの行を「\.」だけの行まで（無ければ終わりまで）入れる。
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
	// depth は閉じていない括弧の数。atomic は、BEGIN ATOMIC の本体の中にいること。
	depth  int
	atomic bool
	// bodyStart は、BEGIN ATOMIC の本体の中で、すぐ前の字句が ATOMIC か「;」であること。
	bodyStart bool
	// prev は、すぐ前の字句が語ならその語。語でなければ空。
	prev string
	// tokens は、文の中の字句の数。
	tokens int
	// copyAt は、文が COPY で始まるなら、その sql の中の位置。fromStdin は、その文が括弧の外に FROM STDIN を持つこと。
	copyAt    int
	isCopy    bool
	fromStdin bool
	// head は、文の先頭から続く語（小文字、maxHeadWords まで）。語でない字句の後ろの語は入れない。
	head []string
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

		sp.word(i, sql[i:end])

		return end

	case c == '(':
		sp.depth++
	case c == ')':
		sp.depth = max(sp.depth-1, 0)
	case c == ';' && sp.atomic:
		end := sp.token(i + 1)
		sp.bodyStart = true

		return end

	case c == ';' && sp.depth == 0:
		sp.ended = true

		if sp.fromStdin {
			return sp.token(copyDataEnd(sql, i+1))
		}
	}

	return sp.token(i + 1)
}

// begin は、i から字句が始まる前に呼ぶ。前の文が「;」で終わっていれば、i の前までを前の文として切り出す。
func (sp *postgresSplitter) begin(i int) {
	if sp.ended {
		sp.emit(i)
	}

	sp.tokens++
}

// emit は、sp.start から end の前までを 1 つの文にする。
func (sp *postgresSplitter) emit(end int) {
	if end == sp.start && len(sp.stmts) > 0 {
		return
	}

	text := sp.sql[sp.start:end]

	copyLine := 0
	if sp.fromStdin {
		copyLine = sp.line + countLineBreaks(sp.sql[sp.start:sp.copyAt])
	}

	sp.stmts = append(sp.stmts, PostgresStatement{
		sql: text, line: sp.line, copyLine: copyLine, controlsTx: controlsTransaction(sp.head),
	})
	sp.line += countLineBreaks(text)
	sp.start = end
	*sp = postgresSplitter{sql: sp.sql, stmts: sp.stmts, start: sp.start, line: sp.line}
}

// token は、語でない字句を読んだ後に呼び、その後ろの位置 end をそのまま返す。
func (sp *postgresSplitter) token(end int) int {
	sp.prev, sp.bodyStart = "", false

	return end
}

// word は、sql[i] から始まる語 w を読んだ後に呼ぶ。COPY … FROM STDIN を見分け、文の先頭の語を集め、BEGIN ATOMIC の本体の始まりと終わりを見分ける。
func (sp *postgresSplitter) word(i int, w string) {
	if sp.tokens == 1 && strings.EqualFold(w, "copy") {
		sp.isCopy, sp.copyAt = true, i
	}

	if len(sp.head) == sp.tokens-1 && len(sp.head) < maxHeadWords {
		sp.head = append(sp.head, strings.ToLower(w))
	}

	if sp.isCopy && sp.depth == 0 && strings.EqualFold(sp.prev, "from") && strings.EqualFold(w, "stdin") {
		sp.fromStdin = true
	}

	// 本体の中の文は、どれも「;」で終わる。本体を閉じる END は、文の後ろの「;」か ATOMIC のすぐ後ろにしか来ない。
	// ほかの位置の end は、CASE … END の END か、別名（AS end・AS の無い end）や名前（t.end）なので数えない。
	// 括弧の外の begin atomic が本体以外の意味で来る形は、関数と手続きの定義には無い（PostgreSQL 18.7 で構文の誤り）。
	opens := !sp.atomic && sp.depth == 0 && definesRoutine(sp.head) &&
		strings.EqualFold(sp.prev, "begin") && strings.EqualFold(w, "atomic")

	switch {
	case opens:
		sp.atomic = true
	case sp.bodyStart && strings.EqualFold(w, "end"):
		sp.atomic = false
	}

	sp.prev, sp.bodyStart = w, opens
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

// controlsTransaction は、文の先頭から続く語 head（小文字）から、文がトランザクションを開け閉めするかを返す。
func controlsTransaction(head []string) bool {
	if len(head) == 0 {
		return false
	}

	switch rest := head[1:]; head[0] {
	case "begin", "start", "commit", "end", "abort":
		return true
	case "rollback":
		if len(rest) > 0 && (rest[0] == "work" || rest[0] == "transaction") {
			rest = rest[1:]
		}

		return len(rest) == 0 || rest[0] != "to"

	case "prepare":
		return len(rest) > 0 && rest[0] == "transaction"
	}

	return false
}

// definesRoutine は、文の先頭から続く語 head（小文字）から、文が CREATE [OR REPLACE] FUNCTION・PROCEDURE かを返す。
func definesRoutine(head []string) bool {
	if len(head) < 2 || head[0] != "create" {
		return false
	}

	kind := head[1]
	if len(head) == 4 && head[1] == "or" && head[2] == "replace" {
		kind = head[3]
	}

	return kind == "function" || kind == "procedure"
}

// maxHeadWords は、文の先頭の語を集める数。definesRoutine が見る CREATE OR REPLACE FUNCTION の 4 つ。
const maxHeadWords = 4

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

// copyDataEnd は、COPY … FROM STDIN の文の「;」の後ろ i から、その行の残りと、「\.」だけの行までのデータの行を読み、
// その後ろの位置を返す。「\.」だけの行が無ければ sql の終わりを返す。
func copyDataEnd(sql string, i int) int {
	for i = lineEnd(sql, i); i < len(sql); {
		end := lineEnd(sql, i)
		if strings.TrimRight(sql[i:end], "\r\n") == `\.` {
			return end
		}

		i = end
	}

	return len(sql)
}

// lineEnd は、sql[i] からの行の、改行（\n・\r\n・\r）の後ろの位置を返す。改行が無ければ sql の終わりを返す。
func lineEnd(sql string, i int) int {
	for j := i; j < len(sql); j++ {
		if isLineBreak(sql, j) {
			return j + 1
		}
	}

	return len(sql)
}
