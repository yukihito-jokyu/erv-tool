package domain

import (
	"slices"
	"strings"
)

// ColumnRename は、版の SQL に書いた、列の名前の変更 1 つ。MySQL には名前を変えても変わらない列の番号が無いので、
// 前の版の列と後の版の列を、これを手がかりに合わせる。
type ColumnRename struct {
	table string
	from  string
	to    string
}

// NewColumnRename は、テーブル table の列 from を to に変えたことを表す ColumnRename を作る。
func NewColumnRename(table, from, to string) ColumnRename {
	return ColumnRename{table: table, from: from, to: to}
}

// Table は、名前を変えた列のテーブルの名前を返す。
func (r ColumnRename) Table() string {
	return r.table
}

// From は前の名前を返す。
func (r ColumnRename) From() string {
	return r.from
}

// To は後の名前を返す。
func (r ColumnRename) To() string {
	return r.to
}

// MySQLColumnRenames は、1 つの版の MySQL の SQL（statements を順に流すもの）から、列の名前の変更を読む。
// 読むのは ALTER TABLE の RENAME COLUMN a TO b と CHANGE [COLUMN] a b … で、同じ版の中で続けて変えたもの（a → b → c）は
// 版の前と後の名前の組（a → c）にまとめる。名前を入れ替えたもの（a → tmp、b → a、tmp → b）も、前と後の組にする。
// 1 つの ALTER TABLE の中の句は、MySQL と同じく同時に当てる（RENAME COLUMN a TO b, RENAME COLUMN b TO a は入れ替え）。
// DROP [COLUMN] した名前は、版の前の列をもう指さないので、後で同じ名前で足した列は版の前の列と対応させない。
// 列の名前は大文字と小文字を区別しない（MySQL と同じ）。テーブルの名前は書いたまま比べ、DB 名で修飾した名前は DB 名を除く。
// 名前が前と後で同じもの（変えて戻したもの）は返さない。返す順は、版の中で最初に名前を変えた順。
// 手続きの本体（BEGIN … END と、BEGIN の無い 1 文）の中の ALTER TABLE も、版を流したときに走ったものとして読む。
// 走らない枝（IF の通らない側など）も読む。イベントの本体（CREATE EVENT・ALTER EVENT の DO の後ろ）は、定義するだけで
// 版を流すときには走らないものとして読まない。トリガーと関数の本体には ALTER TABLE を書けない（MySQL が 1422 で断る）。
// 実行コメント /*!NNNNN … */ は、版の番号がサーバー server の版より大きければ、MySQL と同じく中を読まない。
func MySQLColumnRenames(statements []string, server MySQLVersion) []ColumnRename {
	var c renameChain

	for _, sql := range statements {
		c.read(sql, server)
	}

	return c.renames()
}

// definedKind は、stmt が CREATE か ALTER で始まるとき、DEFINER の句の後ろの、定義するものの種類（EVENT・PROCEDURE など）の
// 位置を返す。CREATE でも ALTER でもなければ -1。
func definedKind(stmt []sqlToken) int {
	if !wordAt(stmt, 0, "CREATE") && !wordAt(stmt, 0, "ALTER") {
		return -1
	}

	if !wordAt(stmt, 1, "DEFINER") {
		return 1
	}

	// 利用者は DEFINER = の後ろの、名前 1 つか、名前@ホスト（3 つ）か、CURRENT_USER と () の 3 つ。
	// 引用符の無いホストは、点で区切った名前や IP（db.example.com・127.0.0.1）でもよい。
	const (
		user     = 3
		userLong = 3
	)

	if user+1 >= len(stmt) || (stmt[user+1].kind != sqlTokenOther &&
		(!wordAt(stmt, user, "CURRENT_USER") || stmt[user+1].kind != sqlTokenOpen)) {
		return user + 1
	}

	i := user + userLong
	for i+1 < len(stmt) && stmt[i].kind == sqlTokenDot && stmt[i+1].kind == sqlTokenWord {
		i += 2
	}

	return i
}

// eventBody は、stmt がイベントの定義（CREATE EVENT・ALTER EVENT）なら、DO の後ろの字句（本体の始まり）を返す。
// DO は、イベントの名前と RENAME TO の後ろの名前（do という名前もある）と、ON SCHEDULE の中の @ の変数（@a..do など）・x.do・
// 括弧と ODBC の { … } の中を除いて探す。
func eventBody(sql string, stmt []sqlToken) ([]sqlToken, bool) {
	const (
		ifNotExists = 3
		renameTo    = 2
	)

	kind := definedKind(stmt)
	if kind < 0 || !wordAt(stmt, kind, "EVENT") {
		return nil, false
	}

	i := kind + 1
	if wordAt(stmt, i, "IF") {
		i += ifNotExists
	}

	parens := 0

	for i = afterMySQLObjectName(stmt, i); i < len(stmt); i++ {
		switch {
		case mysqlOpen(sql, stmt[i]):
			parens++
		case mysqlClose(sql, stmt[i]):
			parens = max(parens-1, 0)
		case mysqlPunct(sql, stmt[i], "@"):
			i = afterMySQLVariable(sql, stmt, i) - 1
		case parens > 0 || qualifiedMySQLName(stmt, i):
		case wordAt(stmt, i, "RENAME") && wordAt(stmt, i+1, "TO"):
			i = afterMySQLObjectName(stmt, i+renameTo) - 1
		case wordAt(stmt, i, "DO"):
			return stmt[i+1:], true
		}
	}

	return nil, true
}

func afterMySQLObjectName(stmt []sqlToken, i int) int {
	for i+1 < len(stmt) && stmt[i+1].kind == sqlTokenDot {
		i += 2
	}

	return i + 1
}

// mysqlStatements は、複合文（BEGIN・CASE・IF・LOOP・WHILE・REPEAT）の中の、; で区切った sql の字句 toks を、文の始まりの位置
// from から読む。toks の中の文の始まりの位置と、depth 個の閉じていない複合文の中で読んだ後の、閉じていない数を返す。
// 複合文の始まりと END は、文の始まりの位置（と、REPEAT の UNTIL の条件の後ろ）にあるものだけを数える。
// 文の中の関数の IF(…)、式の CASE … END、begin や end という名前の列は数えない。
func mysqlStatements(sql string, toks []sqlToken, from, depth int) ([]int, int) {
	// ラベル（l: BEGIN・`l`: BEGIN など）は名前と : の 2 つ。DECLARE CONTINUE HANDLER FOR の HANDLER は 3 つ目、FOR は 4 つ目。
	const (
		label      = 2
		handler    = 2
		handlerFor = 3
	)

	var starts []int

	for i := from; i < len(toks); {
		if i+1 < len(toks) && (toks[i].kind == sqlTokenWord || toks[i].kind == sqlTokenQuoted) &&
			sql[toks[i+1].start:toks[i+1].end] == ":" &&
			slices.ContainsFunc([]string{"BEGIN", "LOOP", "WHILE", "REPEAT"}, func(w string) bool {
				return wordAt(toks, i+label, w)
			}) {
			i += label
		}

		starts = append(starts, i)

		switch {
		case wordAt(toks, i, "BEGIN"), wordAt(toks, i, "LOOP"), wordAt(toks, i, "REPEAT"):
			depth++
			i++
		case wordAt(toks, i, "ELSE"):
			i++
		case wordAt(toks, i, "IF"), wordAt(toks, i, "CASE"):
			depth++
			i = afterMySQLCondition(sql, toks, i+1, "THEN")
		case wordAt(toks, i, "WHILE"):
			depth++
			i = afterMySQLCondition(sql, toks, i+1, "DO")
		case wordAt(toks, i, "ELSEIF"), wordAt(toks, i, "WHEN"):
			i = afterMySQLCondition(sql, toks, i+1, "THEN")
		case wordAt(toks, i, "UNTIL"):
			if afterMySQLCondition(sql, toks, i+1, "END") <= len(toks) {
				depth--
			}

			return starts, depth

		case wordAt(toks, i, "END"):
			return starts, depth - 1
		case wordAt(toks, i, "DECLARE") && wordAt(toks, i+handler, "HANDLER") && wordAt(toks, i+handlerFor, "FOR"):
			i = afterHandlerConditions(toks, i+handlerFor+1)
		default:
			return starts, depth
		}
	}

	return starts, depth
}

// afterMySQLCondition は、toks[i:] の条件の後ろの word（THEN・DO・END）の次の位置を返す。word と数えるのは、括弧の外で、
// 式の値（名前・数・文字列・@ の変数・閉じ括弧・ODBC の { … } の閉じ）の後ろにあるものだけ。@ の変数の名前（@do・@a..end）、
// u.then という列、式の値の位置の do や end という名前、括弧と ODBC の { … } の中、条件の中の式の CASE … END の中は見ない。
// ESCAPE は、値の後ろ（LIKE の右辺の後ろ）にあるときだけ演算子と読み、その後ろの do や end を名前とする。
// word が無ければ len(toks)+1。
func afterMySQLCondition(sql string, toks []sqlToken, i int, word string) int {
	cases, parens, operand := 0, 0, false

	for j := i; j < len(toks); j++ {
		switch {
		case mysqlOpen(sql, toks[j]):
			parens++
		case mysqlClose(sql, toks[j]):
			parens = max(parens-1, 0)
			operand = true
		case mysqlPunct(sql, toks[j], "@"):
			j = afterMySQLVariable(sql, toks, j) - 1
			operand = true
		case parens > 0:
		case qualifiedMySQLName(toks, j):
			operand = true
		case wordAt(toks, j, "CASE"):
			cases++
			operand = false
		case !operand:
			operand = endsMySQLOperand(toks, j)
		case cases == 0 && wordAt(toks, j, word):
			return j + 1
		case cases > 0 && wordAt(toks, j, "END"):
			cases--
		case wordAt(toks, j, "ESCAPE"):
			operand = false
		default:
			operand = endsMySQLOperand(toks, j)
		}
	}

	return len(toks) + 1
}

// afterMySQLVariable は、toks[i] の @ に続く変数の名前の後ろの位置を返す。MySQL は、@ の直後から英数字・.・_・$ が空白なしで
// 続く間を 1 つの名前と読むので、@ と空白なしで隣り合う名前・数・. を名前に含める（@a..do・@.do・@dt. は 1 つの変数で、
// @dt. DO の DO は名前に含めない）。@@ の後ろのシステム変数（@@x.do）と、引用符の名前（@'q'・@`q`）も 1 つの変数とする。
func afterMySQLVariable(sql string, toks []sqlToken, i int) int {
	next := func(j int) bool { return j < len(toks) && toks[j].start == toks[j-1].end }

	j := i + 1
	if next(j) && mysqlPunct(sql, toks[j], "@") {
		j++
	}

	if next(j) && (toks[j].kind == sqlTokenString || toks[j].kind == sqlTokenQuoted) {
		return j + 1
	}

	for next(j) && (toks[j].kind == sqlTokenWord || toks[j].kind == sqlTokenDot) {
		j++
	}

	return j
}

// mysqlOpen と mysqlClose は、t が括弧か ODBC の { … }（{d '…'}・{ d do }・{ do '…' }）の開きと閉じなら true を返す。
// MySQL は { の後ろに名前を 1 つと式を書かせるので、中は括弧と同じく式の値の一部として飛ばす。
func mysqlOpen(sql string, t sqlToken) bool {
	return t.kind == sqlTokenOpen || mysqlPunct(sql, t, "{")
}

func mysqlClose(sql string, t sqlToken) bool {
	return t.kind == sqlTokenClose || mysqlPunct(sql, t, "}")
}

func mysqlPunct(sql string, t sqlToken, punct string) bool {
	return t.kind == sqlTokenOther && sql[t.start:t.end] == punct
}

// qualifiedMySQLName は、toks[i] が名前（引用符付きを含む）と . の後ろに空白なしで続く名前なら true を返す。
// MySQL は . の直後の語だけを名前と読み、. と空白の後ろの語はキーワードと読む。数の後ろの .（1. や 0.）は小数点なので、
// その後ろは名前としない。
func qualifiedMySQLName(toks []sqlToken, i int) bool {
	if i < 1 || toks[i-1].kind != sqlTokenDot || toks[i-1].end != toks[i].start {
		return false
	}

	prev := i - 1 - 1

	return prev >= 0 && (toks[prev].kind == sqlTokenQuoted || (toks[prev].kind == sqlTokenWord &&
		(!mysqlNumber(toks[prev]) || qualifiedMySQLName(toks, prev))))
}

// mysqlNumber は、t が数字だけの字句（1. の 1）なら true を返す。1_0 や 1a は、MySQL では名前になる。
func mysqlNumber(t sqlToken) bool {
	return t.kind == sqlTokenWord && strings.Trim(t.word, "0123456789") == ""
}

func endsMySQLOperand(toks []sqlToken, i int) bool {
	switch t := toks[i]; t.kind {
	case sqlTokenQuoted, sqlTokenString:
		return true
	case sqlTokenDot:
		return i > 0 && mysqlNumber(toks[i-1]) && !qualifiedMySQLName(toks, i-1)
	case sqlTokenWord:
		return qualifiedMySQLName(toks, i) || !slices.Contains([]string{
			"AND", "OR", "XOR", wordNot, "IS", "LIKE", "BETWEEN", "DIV", "MOD", "REGEXP", "RLIKE", "INTERVAL",
			"BINARY", "CASE", "WHEN", "THEN", "ELSE",
		}, t.word)

	default:
		return false
	}
}

// afterHandlerConditions は、DECLARE … HANDLER FOR の後ろの toks[i:] の条件（SQLEXCEPTION・NOT FOUND・
// SQLSTATE [VALUE] '…'・番号・名前を , で並べたもの）の後ろの、ハンドラーの文が始まる位置を返す。
func afterHandlerConditions(toks []sqlToken, i int) int {
	for i < len(toks) {
		switch {
		case wordAt(toks, i, "SQLSTATE"):
			i++
			if wordAt(toks, i, "VALUE") {
				i++
			}

		case wordAt(toks, i, wordNot):
			i++
		}

		i++

		if i >= len(toks) || toks[i].kind != sqlTokenComma {
			return i
		}

		i++
	}

	return i
}

// procedureBody は、stmt が手続きの定義（CREATE PROCEDURE）なら、本体が始まる位置（引数の括弧と、COMMENT・SQL SECURITY
// などの特性の後ろ）を返す。手続きの定義でなければ -1。
func procedureBody(stmt []sqlToken) int {
	i := definedKind(stmt)
	if i < 0 || !wordAt(stmt, 0, "CREATE") || !wordAt(stmt, i, "PROCEDURE") {
		return -1
	}

	for i < len(stmt) && stmt[i].kind != sqlTokenOpen {
		i++
	}

	for depth := 0; i < len(stmt); {
		if stmt[i].kind == sqlTokenOpen {
			depth++
		}

		if stmt[i].kind == sqlTokenClose {
			depth--
		}

		i++

		if depth == 0 {
			break
		}
	}

	for i < len(stmt) && (stmt[i].kind == sqlTokenString || procedureCharacteristic(stmt[i])) {
		i++
	}

	return i
}

const wordNot = "NOT"

func procedureCharacteristic(t sqlToken) bool {
	return t.kind == sqlTokenWord && (t.word == wordNot || slices.Contains([]string{
		"COMMENT", "LANGUAGE", "SQL", "DETERMINISTIC", "CONTAINS", "NO", "READS", "MODIFIES", "DATA", "SECURITY",
		"DEFINER", "INVOKER",
	}, t.word))
}

type renameChain struct {
	items []ColumnRename
	gone  []ColumnRename
}

// read は、1 つの問い合わせ sql の ALTER TABLE を読む。event は、読んでいるイベントの本体の、閉じていない複合文の数。
func (c *renameChain) read(sql string, server MySQLVersion) {
	event := 0

	for _, stmt := range splitTokens(lexMySQL(sql, server), sqlTokenSemicolon) {
		if event > 0 {
			_, event = mysqlStatements(sql, stmt, 0, event)

			continue
		}

		if body, ok := eventBody(sql, stmt); ok {
			_, event = mysqlStatements(sql, body, 0, 0)

			continue
		}

		from := max(procedureBody(stmt), 0)

		starts, _ := mysqlStatements(sql, stmt, from, 0)
		for _, i := range starts {
			c.alterTable(sql, stmt[i:])
		}
	}
}

type columnChange struct {
	from string
	to   string
}

func (c *renameChain) alterTable(sql string, stmt []sqlToken) {
	if !wordAt(stmt, 0, "ALTER") {
		return
	}

	i := 1
	for wordAt(stmt, i, "ONLINE") || wordAt(stmt, i, "OFFLINE") || wordAt(stmt, i, "IGNORE") {
		i++
	}

	if !wordAt(stmt, i, "TABLE") {
		return
	}

	table, next, ok := mysqlName(sql, stmt, i+1)
	if !ok {
		return
	}

	for next < len(stmt) && stmt[next].kind == sqlTokenDot {
		if table, next, ok = mysqlName(sql, stmt, next+1); !ok {
			return
		}
	}

	var changes []columnChange

	for _, spec := range splitTokens(stmt[next:], sqlTokenComma) {
		if ch, ok := changedColumn(sql, spec); ok {
			changes = append(changes, ch)
		}
	}

	c.apply(table, changes)
}

func changedColumn(sql string, spec []sqlToken) (columnChange, bool) {
	const renameColumnWords = 2

	switch {
	case wordAt(spec, 0, "RENAME") && wordAt(spec, 1, "COLUMN"):
		from, next, ok := mysqlName(sql, spec, renameColumnWords)
		if !ok || !wordAt(spec, next, "TO") {
			return columnChange{}, false
		}

		to, _, ok := mysqlName(sql, spec, next+1)

		return columnChange{from: from, to: to}, ok

	case wordAt(spec, 0, "CHANGE"):
		i := 1
		if wordAt(spec, i, "COLUMN") {
			i++
		}

		from, next, ok := mysqlName(sql, spec, i)
		if !ok {
			return columnChange{}, false
		}

		to, _, ok := mysqlName(sql, spec, next)

		return columnChange{from: from, to: to}, ok

	case wordAt(spec, 0, "DROP"):
		i := 1
		if wordAt(spec, i, "COLUMN") {
			i++
		} else if droppedNotColumn(spec) {
			return columnChange{}, false
		}

		from, _, ok := mysqlName(sql, spec, i)

		return columnChange{from: from}, ok

	default:
		return columnChange{}, false
	}
}

func droppedNotColumn(spec []sqlToken) bool {
	for _, word := range []string{wordIndex, "KEY", "PRIMARY", "FOREIGN", "CHECK", "CONSTRAINT", wordPartition} {
		if wordAt(spec, 1, word) {
			return true
		}
	}

	return false
}

func (c *renameChain) apply(table string, changes []columnChange) {
	type update struct {
		item int
		to   string
	}

	var (
		updates []update
		added   []ColumnRename
	)

	for _, ch := range changes {
		switch i := c.current(table, ch.from); {
		case i >= 0:
			updates = append(updates, update{item: i, to: ch.to})
		case ch.to == "":
		case c.isGone(table, ch.from):
			added = append(added, ColumnRename{table: table, to: ch.to})
		default:
			added = append(added, ColumnRename{table: table, from: ch.from, to: ch.to})
		}
	}

	for _, u := range updates {
		c.items[u.item].to = u.to
	}

	c.items = append(c.items, added...)

	for _, ch := range changes {
		c.gone = append(c.gone, ColumnRename{table: table, from: ch.from})
	}
}

func (c *renameChain) current(table, name string) int {
	for i, r := range c.items {
		if r.table == table && r.to != "" && strings.EqualFold(r.to, name) {
			return i
		}
	}

	return -1
}

func (c *renameChain) isGone(table, name string) bool {
	for _, g := range c.gone {
		if g.table == table && strings.EqualFold(g.from, name) {
			return true
		}
	}

	return false
}

func (c *renameChain) renames() []ColumnRename {
	var out []ColumnRename

	for _, r := range c.items {
		if r.from != "" && r.to != "" && r.from != r.to {
			out = append(out, r)
		}
	}

	return out
}

func mysqlName(sql string, toks []sqlToken, i int) (string, int, bool) {
	if i >= len(toks) || (toks[i].kind != sqlTokenWord && toks[i].kind != sqlTokenQuoted) {
		return "", i, false
	}

	return identifierValue(toks[i], sql[toks[i].start:toks[i].end]), i + 1, true
}

func wordAt(toks []sqlToken, i int, word string) bool {
	return i < len(toks) && toks[i].kind == sqlTokenWord && toks[i].word == word
}

func splitTokens(toks []sqlToken, sep sqlTokenKind) [][]sqlToken {
	var (
		out   [][]sqlToken
		depth int
		start int
	)

	for i, t := range toks {
		switch {
		case t.kind == sqlTokenOpen:
			depth++
		case t.kind == sqlTokenClose && depth > 0:
			depth--
		case t.kind == sep && depth == 0:
			if i > start {
				out = append(out, toks[start:i])
			}

			start = i + 1
		}
	}

	if start < len(toks) {
		out = append(out, toks[start:])
	}

	return out
}

// lexMySQL は、MySQL の SQL を既定の sql_mode の読み方で字句に分ける。文字列（'…' と "…"。\ の次の文字も中の文字）、
// ` で囲んだ名前、コメント（#、後ろが空白か終わりの --、/* */）の読み方は、パラメータを数える countMySQLPlaceholders と同じ。
// 実行コメント（/*! */ と、版の番号の付いた /*!80000 */）の中は、サーバー server が読むものなら、コメントとせず SQL として読む。
func lexMySQL(sql string, server MySQLVersion) []sqlToken {
	var toks []sqlToken

	inExecutable := false

	i := 0
	for i < len(sql) {
		if next, executable := skipMySQLComment(sql, i, inExecutable, server); next != i {
			i, inExecutable = next, executable

			continue
		}

		start := i

		switch c := sql[i]; {
		case c == '\'' || c == '"':
			i = skipQuoted(sql, i, c, true)
			toks = append(toks, sqlToken{kind: sqlTokenString, start: start, end: i})
		case c == '`':
			i = skipQuoted(sql, i, '`', false)
			toks = append(toks, sqlToken{kind: sqlTokenQuoted, start: start, end: i})
		case isIdentByte(c) || c == '$':
			for i < len(sql) && (isIdentByte(sql[i]) || sql[i] == '$') {
				i++
			}

			toks = append(toks, sqlToken{kind: sqlTokenWord, start: start, end: i, word: strings.ToUpper(sql[start:i])})

		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		default:
			i++
			toks = append(toks, sqlToken{kind: punctKind(c), start: start, end: i})
		}
	}

	return toks
}

// 実行コメントは、開き（/*! と版の番号）と閉じ（*/）だけを飛ばし、中は SQL として読ませる。版の番号がサーバー server の版より
// 大きければ、MySQL と同じく中を読まずに全体を飛ばす。server がゼロ値（版が分からない）なら読む側に倒す。
func skipMySQLComment(sql string, i int, inExecutable bool, server MySQLVersion) (int, bool) {
	switch {
	case sql[i] == '#', strings.HasPrefix(sql[i:], "--") && startsMySQLDashComment(sql[i+2:]):
		return skipLine(sql, i, "\n"), inExecutable
	case !inExecutable && strings.HasPrefix(sql[i:], "/*!"):
		id, digits := mysqlCommentVersion(sql, i+len("/*!"))
		if digits > 0 && !server.runs(id) {
			return skipUnrunMySQLComment(sql, i), false
		}

		return i + len("/*!") + digits, true

	case inExecutable && strings.HasPrefix(sql[i:], "*/"):
		return i + len("*/"), false
	case strings.HasPrefix(sql[i:], "/*"):
		return skipMySQLBlockComment(sql, i), inExecutable
	default:
		return i, inExecutable
	}
}
