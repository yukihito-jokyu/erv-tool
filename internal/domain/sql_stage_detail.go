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

// Limit は LIMIT の値を SQL に書いたとおりに返す。無ければ空。
func (o SQLOrder) Limit() string {
	return o.limit
}

// Offset は OFFSET の値を SQL に書いたとおりに返す。無ければ空。
func (o SQLOrder) Offset() string {
	return o.offset
}

// parseOrder は、ORDER BY・LIMIT・OFFSET を並べ方と件数に分ける。NULLS・USING のある並べ方と、
// ROW・ROWS の付いた OFFSET は、読み違えないよう分けずに false を返す。
func parseOrder(s selectSQL) (SQLOrder, bool) {
	var order SQLOrder

	if c, ok := s.clauses[clauseOrder]; ok {
		for _, item := range splitTopLevel(s.toks, c.first, c.last) {
			key, ok := orderKey(s, item[0], item[1])
			if !ok {
				return SQLOrder{}, false
			}

			order.keys = append(order.keys, key)
		}
	}

	if c, ok := s.clauses[clauseLimit]; ok {
		order.limit = s.text(c.first, c.last)
	}

	if c, ok := s.clauses[clauseOffset]; ok {
		if slices.ContainsFunc(s.toks[c.first:c.last+1], func(t sqlToken) bool {
			return t.word == "ROW" || t.word == "ROWS"
		}) {
			return SQLOrder{}, false
		}

		order.offset = s.text(c.first, c.last)
	}

	return order, true
}

func orderKey(s selectSQL, first, last int) (SQLOrderKey, bool) {
	depth := 0

	for i := first; i <= last; i++ {
		depth += depthDelta(s.toks[i])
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

// splitTopLevel は、字句 first から last までを、括弧の外のカンマで分け、項目ごとの最初と最後の字句を返す。
func splitTopLevel(toks []sqlToken, first, last int) [][2]int {
	var items [][2]int

	start, depth := first, 0

	for i := first; i <= last; i++ {
		depth += depthDelta(toks[i])
		if depth == 0 && toks[i].kind == sqlTokenComma {
			items = append(items, [2]int{start, i - 1})
			start = i + 1
		}
	}

	return append(items, [2]int{start, last})
}

// usedSources は、字句 first から last までの式が、別名（無ければ表の名前）を付けて使う FROM の項目の番号を、
// 番号の順に返す。式の中に副問い合わせがあれば、その中の別名と見分けられないので、空を返す。
func usedSources(s selectSQL, sources []SQLSource, first, last int) []int {
	for i := first; i < last; i++ {
		if s.toks[i].kind == sqlTokenOpen && s.toks[i+1].word == wordSelect {
			return nil
		}
	}

	var used []int

	for i := first; i < last; i++ {
		if !qualifiesColumn(s.toks, i) {
			continue
		}

		name := sourceName(s.sql, s.toks[i])
		for k, src := range sources {
			if src.refName == name && !slices.Contains(used, k) {
				used = append(used, k)
			}
		}
	}

	slices.Sort(used)

	return used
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

// Uses は、条件の段階で条件が使う FROM の項目の番号を返す（SQLStage.Uses と同じ）。
func (s SQLPlannedStage) Uses() []int {
	return slices.Clone(s.uses)
}

// Order は、並べて絞る段階の並べ方と件数を返す（SQLStage.Order と同じ）。
func (s SQLPlannedStage) Order() (SQLOrder, bool) {
	return s.order, s.ordered
}

// Columns は、SQL がこの項目の別名（無ければ表の名前）を付けて使う列の名前を、SQL に出てくる順に返す。
// 別名を付けずに使う列（ORDER BY total など）は、どの項目の列か分からないので入れない。
func (s SQLSource) Columns() []string {
	return slices.Clone(s.columns)
}

// markUsedColumns は、SQL の中の「別名.列」から、項目ごとに使う列を集める。
func markUsedColumns(s selectSQL, sources []SQLSource) {
	for i := 1; i+2 < len(s.toks); i++ {
		if !qualifiesColumn(s.toks, i) || !isName(s.toks[i+2]) {
			continue
		}

		name := sourceName(s.sql, s.toks[i])
		column := sourceName(s.sql, s.toks[i+2])

		for k := range sources {
			if sources[k].refName == name && !slices.Contains(sources[k].columns, column) {
				sources[k].columns = append(sources[k].columns, column)
			}
		}
	}
}
