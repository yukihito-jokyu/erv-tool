package domain

import (
	"slices"
	"strings"
	"unicode"
)

// SQLLines は、段階の句が SQL の何行目から何行目にあるか。行は 1 から数える。
type SQLLines struct {
	first int
	last  int
}

// First は句の最初の行を返す。
func (l SQLLines) First() int {
	return l.first
}

// Last は句の最後の行を返す。
func (l SQLLines) Last() int {
	return l.last
}

// linesOf は、sql の start から end（バイトの位置）までが、何行目から何行目にあるかを返す。
func linesOf(sql string, start, end int) SQLLines {
	first := strings.Count(sql[:start], "\n") + 1

	return SQLLines{first: first, last: first + strings.Count(sql[start:end], "\n")}
}

// tokenLines は、字句 first から last までが、SQL の何行目から何行目にあるかを返す。
func (s selectSQL) tokenLines(first, last int) SQLLines {
	return linesOf(s.sql, s.toks[first].start, s.toks[last].end)
}

// SQLOrderKey は、ORDER BY の並べ方 1 つ。
type SQLOrderKey struct {
	expr string
	desc bool
}

// Expr は並べる式を、SQL に書いたとおりに返す。
func (k SQLOrderKey) Expr() string {
	return k.expr
}

// Desc は、大きい順（DESC）かを返す。
func (k SQLOrderKey) Desc() bool {
	return k.desc
}

// SQLOrder は、並べて絞る段階の、並べ方と件数。
type SQLOrder struct {
	keys   []SQLOrderKey
	limit  string
	offset string
}

// Keys は ORDER BY の並べ方を、書いた順に返す。ORDER BY が無ければ空。
func (o SQLOrder) Keys() []SQLOrderKey {
	return slices.Clone(o.keys)
}

// Limit は LIMIT の件数を SQL に書いたとおりに返す。無いか、上限なし（ALL・NULL）なら空。
func (o SQLOrder) Limit() string {
	return o.limit
}

// Offset は OFFSET の件数を SQL に書いたとおりに返す。無いか、読み飛ばしなし（NULL）なら空。
func (o SQLOrder) Offset() string {
	return o.offset
}

// parseOrder は、ORDER BY・LIMIT・OFFSET を並べ方と件数に分ける。NULLS・USING のある並べ方と、件数が数でない
// LIMIT・OFFSET（$1・式・ROW・ROWS の付いたもの）は、読み違えないよう分けずに false を返す。
func parseOrder(s selectSQL) (SQLOrder, bool) {
	var order SQLOrder

	if c, ok := s.clauses[clauseOrder]; ok {
		for _, item := range splitTopLevel(s, c.first, c.last) {
			key, ok := orderKey(s, item[0], item[1])
			if !ok {
				return SQLOrder{}, false
			}

			order.keys = append(order.keys, key)
		}
	}

	limit, ok := rowCount(s, clauseLimit)
	if !ok {
		return SQLOrder{}, false
	}

	offset, ok := rowCount(s, clauseOffset)
	if !ok {
		return SQLOrder{}, false
	}

	order.limit, order.offset = limit, offset

	return order, true
}

// rowCount は、LIMIT か OFFSET の句 name の件数を返す。句が無いか、NULL（LIMIT なら ALL も）なら、上限なし・
// 読み飛ばしなしなので空。件数が数 1 つでなければ false。
func rowCount(s selectSQL, name string) (string, bool) {
	c, ok := s.clauses[name]
	if !ok {
		return "", true
	}

	if c.first != c.last {
		return "", false
	}

	if w := s.toks[c.first].word; w == "NULL" || name == clauseLimit && w == "ALL" {
		return "", true
	}

	text := s.text(c.first, c.last)

	return text, strings.Trim(text, "0123456789") == ""
}

func orderKey(s selectSQL, first, last int) (SQLOrderKey, bool) {
	depth := 0

	for i := first; i <= last; i++ {
		depth += s.nestDelta(i)
		if depth == 0 && (s.toks[i].word == "NULLS" || s.toks[i].word == wordUsing) {
			return SQLOrderKey{}, false
		}
	}

	key := SQLOrderKey{}

	switch s.toks[last].word {
	case "DESC":
		key.desc = true
		last--
	case "ASC":
		last--
	}

	if last < first {
		return SQLOrderKey{}, false
	}

	key.expr = s.text(first, last)

	return key, true
}

// splitTopLevel は、字句 first から last までを、括弧と角括弧の外のカンマで分け、項目ごとの最初と最後の字句を返す。
func splitTopLevel(s selectSQL, first, last int) [][2]int {
	var items [][2]int

	start, depth := first, 0

	for i := first; i <= last; i++ {
		depth += s.nestDelta(i)
		if depth == 0 && s.toks[i].kind == sqlTokenComma {
			items = append(items, [2]int{start, i - 1})
			start = i + 1
		}
	}

	return append(items, [2]int{start, last})
}

// nestDelta は、字句 i が括弧か角括弧（ARRAY[a, b]）を開けば 1、閉じれば -1、ほかは 0 を返す。
func (s selectSQL) nestDelta(i int) int {
	if s.toks[i].kind == sqlTokenOther {
		switch s.sql[s.toks[i].start:s.toks[i].end] {
		case "[":
			return 1
		case "]":
			return -1
		}
	}

	return depthDelta(s.toks[i])
}

// trimmedLines は、前後の空白を除いた sql が、何行目から何行目にあるかを返す。
func trimmedLines(sql string) SQLLines {
	start := len(sql) - len(strings.TrimLeftFunc(sql, unicode.IsSpace))
	end := len(strings.TrimRightFunc(sql, unicode.IsSpace))

	return linesOf(sql, start, max(start, end))
}

// Lines は、段階の句が SQL の何行目から何行目にあるかを返す（SQLStage.Lines と同じ）。
func (s SQLPlannedStage) Lines() SQLLines {
	return s.lines
}

// Order は、並べて絞る段階の並べ方と件数を返す（SQLStage.Order と同じ）。
func (s SQLPlannedStage) Order() (SQLOrder, bool) {
	return s.order, s.ordered
}

// Columns は、SQL がこの項目の別名（無ければ表の名前）を付けて使う列の名前を、SQL に出てくる順に返す。
// 別名を付けずに使う列（ORDER BY total など）は、どの項目の列か分からないので入れない。
// UPDATE の対象では、SET で書き換える列を後ろに足す。
func (s SQLSource) Columns() []string {
	return slices.Clone(s.columns)
}

// markUsedColumns は、SQL の中の「別名.列」から、項目ごとに使う列を集める。
func markUsedColumns(s selectSQL, sources []SQLSource) {
	for _, c := range qualifiedColumns(s, sources, 1, len(s.toks)-1) {
		if !slices.Contains(sources[c.source].columns, c.name) {
			sources[c.source].columns = append(sources[c.source].columns, c.name)
		}
	}
}

// qualifiedColumns は、字句 first から last までの「別名.列」を、出てくる順に返す。同じ列は 1 つにする。
// FROM の項目の名前（JOIN o.customers の o.customers）は、スキーマ名が別名と同じでも列ではないので入れない。
func qualifiedColumns(s selectSQL, sources []SQLSource, first, last int) []SQLColumn {
	var out []SQLColumn

	for i := first; i+2 <= last; i++ {
		if !qualifiesColumn(s, i) || !isName(s.toks[i+2]) || namesSource(sources, i) {
			continue
		}

		name := sourceName(s.sql, s.toks[i])
		column := sourceName(s.sql, s.toks[i+2])

		for k, src := range sources {
			c := SQLColumn{source: k, name: column}
			if src.refName == name && !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}

	return out
}

// namesSource は、字句 i が FROM の項目の名前の始まりかを返す。
func namesSource(sources []SQLSource, i int) bool {
	return slices.ContainsFunc(sources, func(src SQLSource) bool { return src.nameAt == i })
}

// clauseColumns は、結合と条件の段階の句が「別名.列」で使う列を返す。句に副問い合わせがあれば、その中の別名と
// 見分けられないので空を返す。
func clauseColumns(s selectSQL, sources []SQLSource, first, last int) []SQLColumn {
	for i := first; i < last; i++ {
		if opensQuery(s.toks, i) {
			return nil
		}
	}

	return qualifiedColumns(s, sources, first, last)
}

// joinColumns は、結合の段階の句（字句 op から e.end まで）が使う列を、項目と結合の条件（ON・USING）に分けて集める。
// 項目が副問い合わせでも、見分けられないのはその中の別名だけなので、条件が使う列は拾う。
func joinColumns(s selectSQL, sources []SQLSource, op int, e fromEntry) []SQLColumn {
	out := clauseColumns(s, sources, op, e.last)

	for _, c := range clauseColumns(s, sources, e.last+1, e.end) {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}

	return out
}

// Columns は、結合と条件の段階で、句が別名を付けて使う列を、句に出てくる順に返す。ほかの段階と、句に副問い合わせが
// あって見分けられないときは空。結合の段階は、項目と結合の条件を分けて見分ける。
func (s SQLStage) Columns() []SQLColumn {
	return slices.Clone(s.columns)
}

// sourcesOf は、列 columns を持つ FROM の項目の番号を、番号の順に 1 つずつ返す。
func sourcesOf(columns []SQLColumn) []int {
	var out []int

	for _, c := range columns {
		if !slices.Contains(out, c.source) {
			out = append(out, c.source)
		}
	}

	slices.Sort(out)

	return out
}

// Uses は、条件の段階で条件が使う FROM の項目の番号を返す（SQLStage.Uses と同じ）。
func (s SQLPlannedStage) Uses() []int {
	if s.kind != SQLStageFilter {
		return nil
	}

	return sourcesOf(s.columns)
}
