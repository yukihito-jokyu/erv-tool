package domain

import "strings"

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
// 列の名前は大文字と小文字を区別しない（MySQL と同じ）。テーブルの名前は書いたまま比べ、DB 名で修飾した名前は DB 名を除く。
// 名前が前と後で同じもの（変えて戻したもの）は返さない。返す順は、版の中で最初に名前を変えた順。
// 手続きの本体（BEGIN … END）の中の ALTER TABLE も、版を流したときに走ったものとして読む。
func MySQLColumnRenames(statements []string) []ColumnRename {
	var c renameChain

	for _, sql := range statements {
		toks := lexMySQL(sql)
		for _, stmt := range splitTokens(toks, sqlTokenSemicolon) {
			c.alterTable(sql, stmt)
		}
	}

	return c.renames()
}

// renameChain は、版の中の列の名前の変更を、順に重ねたもの。
type renameChain struct {
	// items は、名前を変えた列の、版の前の名前と今の名前。最初に名前を変えた順に並ぶ。
	items []ColumnRename
}

// alterTable は、文 stmt（sql の字句）が ALTER TABLE なら、その中の列の名前の変更を重ねる。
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

	// DB 名で修飾した名前（db.t）は、テーブルの名前だけにする。
	for next < len(stmt) && stmt[next].kind == sqlTokenDot {
		if table, next, ok = mysqlName(sql, stmt, next+1); !ok {
			return
		}
	}

	for _, spec := range splitTokens(stmt[next:], sqlTokenComma) {
		if from, to, ok := renamedColumn(sql, spec); ok {
			c.rename(table, from, to)
		}
	}
}

// renamedColumn は、ALTER TABLE の変更 1 つ spec が列の名前の変更なら、前と後の名前を返す。
func renamedColumn(sql string, spec []sqlToken) (string, string, bool) {
	// renameColumnWords は、名前の前の RENAME COLUMN の語の数。
	const renameColumnWords = 2

	switch {
	case wordAt(spec, 0, "RENAME") && wordAt(spec, 1, "COLUMN"):
		from, next, ok := mysqlName(sql, spec, renameColumnWords)
		if !ok || !wordAt(spec, next, "TO") {
			return "", "", false
		}

		to, _, ok := mysqlName(sql, spec, next+1)

		return from, to, ok

	case wordAt(spec, 0, "CHANGE"):
		i := 1
		if wordAt(spec, i, "COLUMN") {
			i++
		}

		from, next, ok := mysqlName(sql, spec, i)
		if !ok {
			return "", "", false
		}

		to, _, ok := mysqlName(sql, spec, next)

		return from, to, ok

	default:
		return "", "", false
	}
}

// rename は、テーブル table の列 from を to に変えたことを重ねる。
func (c *renameChain) rename(table, from, to string) {
	for i, r := range c.items {
		if r.table == table && strings.EqualFold(r.to, from) {
			c.items[i].to = to

			return
		}
	}

	c.items = append(c.items, ColumnRename{table: table, from: from, to: to})
}

// renames は、前と後の名前が違うものを返す。
func (c *renameChain) renames() []ColumnRename {
	var out []ColumnRename

	for _, r := range c.items {
		if r.from != r.to {
			out = append(out, r)
		}
	}

	return out
}

// mysqlName は、toks[i] が名前（引用符の無い名前か、` で囲んだ名前）なら、引用符を外した名前と次の位置を返す。
func mysqlName(sql string, toks []sqlToken, i int) (string, int, bool) {
	if i >= len(toks) || (toks[i].kind != sqlTokenWord && toks[i].kind != sqlTokenQuoted) {
		return "", i, false
	}

	return identifierValue(toks[i], sql[toks[i].start:toks[i].end]), i + 1, true
}

// wordAt は、toks[i] が引用符の無い名前・キーワード word（大文字）かを返す。
func wordAt(toks []sqlToken, i int, word string) bool {
	return i < len(toks) && toks[i].kind == sqlTokenWord && toks[i].word == word
}

// splitTokens は、toks を、括弧の外の sep の字句で分ける。sep は含めず、空のものは返さない。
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

// lexMySQL は、MySQL の SQL を字句に分ける。文字列（'…' と "…"。\ の次の文字も中の文字）、` で囲んだ名前、
// コメント（#、後ろが空白か終わりの --、/* */）の読み方は、パラメータを数える countMySQLPlaceholders と同じ。
// 実行コメント（/*! */）は、ふつうのコメントとして読まない。
func lexMySQL(sql string) []sqlToken {
	var toks []sqlToken

	i := 0
	for i < len(sql) {
		start := i

		switch c := sql[i]; {
		case c == '\'' || c == '"':
			i = skipQuoted(sql, i, c, true)
			toks = append(toks, sqlToken{kind: sqlTokenString, start: start, end: i})
		case c == '`':
			i = skipQuoted(sql, i, '`', false)
			toks = append(toks, sqlToken{kind: sqlTokenQuoted, start: start, end: i})
		case c == '#', strings.HasPrefix(sql[i:], "--") && startsMySQLDashComment(sql[i+2:]):
			i = skipLine(sql, i, "\n")
		case strings.HasPrefix(sql[i:], "/*"):
			i = skipMySQLBlockComment(sql, i)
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
