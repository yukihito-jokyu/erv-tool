package domain

import (
	"slices"
	"strings"
)

const (
	wordUnion     = "UNION"
	wordIntersect = "INTERSECT"
	wordExcept    = "EXCEPT"
	wordAll       = "ALL"
	wordFor       = "FOR"
	wordColumns   = "COLUMNS"
	wordOver      = "OVER"
	wordInterval  = "INTERVAL"
	wordReturning = "RETURNING"
)

// sqlScopes は、SELECT の中の問い合わせ（SQL 全体と、括弧の中の副問い合わせ）と、字句ごとの一番内側の問い合わせ。
// 「別名.列」がどの問い合わせの FROM の項目を指すかを、PostgreSQL と同じく内から外へ引くのに使う。
type sqlScopes struct {
	scopes []sqlScope
	of     []int
}

// sqlScope は、問い合わせ 1 つ。parent は外の問い合わせの番号で、SQL 全体なら -1。
type sqlScope struct {
	parent int
	arms   []scopeArm
}

// scopeArm は、問い合わせを UNION・INTERSECT・EXCEPT で分けた腕 1 つ。start から last までが腕の字句で、first は
// WITH の後ろの SELECT か TABLE。unread は、FROM を読めない（TABLESAMPLE など）か。「TABLE 名前」の腕は、
// 「SELECT * FROM 名前」と同じく、名前を FROM の項目にする。
type scopeArm struct {
	start  int
	first  int
	last   int
	unread bool
	from   fromScope
}

// fromScope は、FROM の項目。items は名前を引ける項目で、entry は項目がある entries の番号。括弧の結合は、
// 別名が無ければ中の項目を、あれば別名を items に入れ、中の項目は nested に分けて持つ。
type fromScope struct {
	entries []fromEntry
	items   []scopeItem
	nested  map[int]fromScope
}

// scopeItem は、名前を引ける FROM の項目 1 つ。unsure は、名前を書いたが解けない（ASCII の外の文字の U&"…" など）か。
type scopeItem struct {
	src    SQLSource
	entry  int
	unsure bool
}

// sqlRef は、SQL の中の「別名.列」「schema.table.列」か裸の名前 1 つ。qualifier は列の前の名前（0 から 2 つ）、column は
// 列の名前で、「別名.*」なら空。
type sqlRef struct {
	qualifier []string
	column    string
}

// sqlResolved は、resolve で引いた結果。sources は SQL 全体の FROM の項目の番号、unsure は、途中に名前を読めない
// 問い合わせがあり、そこで定めた項目かもしれないか。
type sqlResolved struct {
	sources []int
	column  string
	unsure  bool
}

func newScopes(s selectSQL) sqlScopes {
	sc := sqlScopes{of: make([]int, len(s.toks))}
	sc.add(s, -1, 0, len(s.toks)-1)

	return sc
}

// newRowChangeScopes は、UPDATE・DELETE の問い合わせの範囲を作る。文全体を 1 つの腕にし、対象と FROM（DELETE は USING）の
// 項目を、その腕の FROM の項目にする。
func newRowChangeScopes(s selectSQL, sources []SQLSource, entries []fromEntry) sqlScopes {
	f := fromScope{entries: entries, nested: map[int]fromScope{}}
	for k, src := range sources {
		f.items = append(f.items, newScopeItem(src, k))
	}

	last := len(s.toks) - 1
	sc := sqlScopes{of: make([]int, len(s.toks))}
	sc.addArms(s, -1, 0, last, []scopeArm{{start: 0, first: 0, last: last, from: f}})

	return sc
}

func (sc *sqlScopes) add(s selectSQL, parent, first, last int) {
	sc.addArms(s, parent, first, last, readArms(s, first, last))
}

// addArms は、字句 first から last までの問い合わせを、腕 arms の範囲として足し、中の副問い合わせの範囲も足す。
func (sc *sqlScopes) addArms(s selectSQL, parent, first, last int, arms []scopeArm) {
	n := len(sc.scopes)
	sc.scopes = append(sc.scopes, sqlScope{parent: parent, arms: arms})

	for i := first; i <= last; i++ {
		sc.of[i] = n
		if !opensQuery(s.toks, i) {
			continue
		}

		closing := min(matchClose(s.toks, i), last+1)
		sc.add(s, n, i+1, closing-1)

		if closing <= last {
			sc.of[closing] = n
		}

		i = closing
	}
}

// resolve は、字句 i から始まる「別名.列」か「schema.table.列」が指す、SQL 全体の FROM の項目の番号と、列の名前を返す。
// 副問い合わせの中の項目を指すもの、名前の位置（型・関数・演算子・FROM の項目の名前）、どれを指すか分からないものは、
// 項目を返さない。名前を読めない問い合わせは、そこで定めた項目が無いとして外へ引き、unsure にする。裸の名前は
// resolveBare で引く。
func (sc *sqlScopes) resolve(s selectSQL, i int) sqlResolved {
	ref, ok := readRef(s, i)

	switch {
	case !ok:
		return sqlResolved{}
	case len(ref.qualifier) == 0:
		return sc.resolveBare(s, i, ref.column)
	}

	unsure := false

	for n := sc.of[i]; n >= 0; n = sc.scopes[n].parent {
		arm := sc.scopes[n].armAt(i)
		if arm == nil {
			return sqlResolved{}
		}

		if arm.unread {
			unsure = true

			continue
		}

		visible, ok := arm.visible(i)
		if !ok {
			return sqlResolved{}
		}

		found, maybe := matchRef(ref, visible)
		unsure = unsure || maybe

		switch {
		case len(found) == 0:
			continue
		case n != 0:
			return sqlResolved{}
		}

		return sqlResolved{sources: found, column: ref.column, unsure: unsure}
	}

	return sqlResolved{}
}

// scopeLevel は、字句から引ける項目を、問い合わせ 1 つ分まとめたもの。n は問い合わせの番号。
type scopeLevel struct {
	n     int
	items []indexedItem
}

// resolveBare は、字句 i の裸の名前 name が、SQL 全体の FROM の項目の列の別名の並びにある列か、項目の行全体を指すなら、
// その項目の番号を返す（列の名前は空）。PostgreSQL と同じく、まずどの問い合わせの項目の列かを内から外へ引き、無ければ項目の
// 名前として内から外へ引く。項目の列は別名の並びでしか分からないので、並びに無ければ項目の名前として引く（同じ名前の列が
// あっても、前の項目を使う側に倒す）。値の式でない位置（nonValueName）の名前は引かない。行全体として引くのは、
// wholeRowPosition の位置だけにする。
func (sc *sqlScopes) resolveBare(s selectSQL, i int, name string) sqlResolved {
	if nonValueName(s, i) || sc.orderByOutput(s, i, name) {
		return sqlResolved{}
	}

	levels, ok := sc.levelsAt(i)
	if !ok {
		return sqlResolved{}
	}

	if lv, it, ok := aliasColumnOf(levels, name); ok {
		if lv.n == 0 && it.index >= 0 {
			return sqlResolved{sources: []int{it.index}}
		}

		return sqlResolved{}
	}

	if !wholeRowPosition(s, i) {
		return sqlResolved{}
	}

	for _, lv := range levels {
		found, _ := matchRef(sqlRef{qualifier: []string{name}}, lv.items)

		switch {
		case len(found) == 0:
			continue
		case lv.n != 0:
			return sqlResolved{}
		}

		return sqlResolved{sources: found}
	}

	return sqlResolved{}
}

// nonValueName は、字句 i の裸の名前が、値の式ではない位置にあるかを返す。名前付き引数の名前（名前 => 値・名前 := 値）、
// EXTRACT(フィールド FROM …) のフィールド、2 語以上の型の名前の続きの語、窓の名前（OVER w・OVER (w …)・
// WINDOW w AS (…)・AS (w …)）、JOIN の USING (…) の列。
func nonValueName(s selectSQL, i int) bool {
	toks := s.toks
	open := enclosingOpen(toks, i)
	first := open >= 0 && open == i-1 && open > 0
	next := i + 1

	switch {
	case operatorAt(s, next, "=>") || operatorAt(s, next, ":="):
		return true
	case first && slices.Contains([]string{"EXTRACT", wordOver, "AS"}, toks[open-1].word):
		return true
	case open > 0 && toks[open-1].word == wordUsing:
		return true
	case tokenAt(toks, i-1).word == wordOver:
		return true
	case tokenAt(toks, next).word == "AS" && tokenAt(toks, next+1).kind == sqlTokenOpen:
		return true
	}

	return typeNameWord(toks, i)
}

// intervalFields は、INTERVAL の型と値に続けるフィールドの語。
var intervalFields = []string{"YEAR", "MONTH", "DAY", "HOUR", "MINUTE", "SECOND"}

// typeNameWord は、字句 i が、2 語以上の型の名前（DOUBLE PRECISION・CHARACTER VARYING・WITH TIME ZONE・
// INTERVAL YEAR TO MONTH など）と AT TIME ZONE の、2 語目からの語かを返す。
func typeNameWord(toks []sqlToken, i int) bool {
	prev := tokenAt(toks, i-1)

	switch toks[i].word {
	case "PRECISION":
		return prev.word == "DOUBLE"
	case "VARYING":
		return slices.Contains([]string{"CHARACTER", "CHAR", "NCHAR", "BIT"}, prev.word)
	case "TIME":
		return slices.Contains([]string{"WITH", "WITHOUT", "AT"}, prev.word) && tokenAt(toks, i+1).word == "ZONE"
	case "ZONE":
		return prev.word == "TIME"
	}

	if !slices.Contains(intervalFields, toks[i].word) {
		return false
	}

	before := tokenAt(toks, i-1-1)

	return prev.word == wordInterval || prev.kind == sqlTokenString && before.word == wordInterval ||
		prev.word == "TO" && slices.Contains(intervalFields, before.word)
}

// orderItemEnds は、ORDER BY の項目の後ろに続く語。
var orderItemEnds = []string{
	"ASC", "DESC", "NULLS", wordUsing, clauseLimit, clauseOffset, wordFetch, wordFor, wordUnion, wordIntersect,
	wordExcept,
}

// orderItemStops は、ORDER BY の項目か調べるとき、前へ戻るのを止める語。
var orderItemStops = []string{
	wordSelect, clauseFrom, clauseWhere, clauseHaving, clauseWindow, "BY", clauseLimit, clauseOffset, wordValues,
	wordReturning, "SET", "ON", wordUsing,
}

// orderByOutput は、字句 i の名前 name が、問い合わせの ORDER BY の項目そのもの（ORDER BY t・ORDER BY 1, t DESC）で、
// 同じ問い合わせの SELECT の並びに同じ名前の出力列があるかを返す。PostgreSQL は、その名前を出力列として引く。
// 窓や集約の中の ORDER BY と GROUP BY は、入力の列から引くので入れない。
func (sc *sqlScopes) orderByOutput(s selectSQL, i int, name string) bool {
	toks := s.toks
	if !orderByItem(toks, i) {
		return false
	}

	if open := enclosingOpen(toks, i); open >= 0 && !opensQuery(toks, open) {
		return false
	}

	scope := sc.scopes[sc.of[i]]

	arm := scope.armAt(i)
	if arm == nil {
		return false
	}

	if arm.first > arm.last {
		arm = &scope.arms[0]
	}

	return slices.Contains(outputNames(s, *arm), name)
}

// orderByItem は、字句 i の名前が、ORDER BY の項目そのものかを返す。
func orderByItem(toks []sqlToken, i int) bool {
	prev, next := tokenAt(toks, i-1), tokenAt(toks, i+1)
	if prev.word != "BY" && prev.kind != sqlTokenComma {
		return false
	}

	if i+1 < len(toks) &&
		!slices.Contains([]sqlTokenKind{sqlTokenComma, sqlTokenClose, sqlTokenSemicolon}, next.kind) &&
		!slices.Contains(orderItemEnds, next.word) {
		return false
	}

	depth := 0

	for j := i - 1; j > 0; j-- {
		depth -= depthDelta(toks[j])

		switch {
		case depth < 0:
			return false
		case depth == 0 && toks[j].kind == sqlTokenWord && slices.Contains(orderItemStops, toks[j].word):
			return toks[j].word == "BY" && toks[j-1].word == clauseOrder
		}
	}

	return false
}

// outputNames は、腕の SELECT の並びの、各項目の出力列の名前を返す。項目の最後の字句が名前なら、それを出力列の名前とする
// （x AS n・x n・t.n・n）。関数などで名前の分からない項目は入れない。
func outputNames(s selectSQL, arm scopeArm) []string {
	toks := s.toks
	if arm.first > arm.last || toks[arm.first].word != wordSelect {
		return nil
	}

	start := arm.first + 1

	switch tokenAt(toks, start).word {
	case wordAll:
		start++
	case wordDistinct:
		start++
		if tokenAt(toks, start).word == "ON" && tokenAt(toks, start+1).kind == sqlTokenOpen {
			start = matchClose(toks, start+1) + 1
		}
	}

	end := arm.last + 1
	for j := wordAtDepth0(toks, start, arm.last, selectListEnd, end); j < end; {
		if !isDistinctFrom(toks, j) {
			end = j

			break
		}

		j = wordAtDepth0(toks, j+1, arm.last, selectListEnd, end)
	}

	var names []string

	if start >= end {
		return nil
	}

	for _, item := range splitTopLevel(s, start, end-1) {
		if last := item[1]; item[0] <= last && isName(toks[last]) {
			names = append(names, sourceName(s.sql, toks[last]))
		}
	}

	return names
}

func selectListEnd(w string) bool {
	return w == clauseFrom || w == "INTO" || slices.Contains(fromEnds, w)
}

// wholeRowPosition は、字句 i の裸の名前が、PostgreSQL の資料（8.16.5・4.2.4・4.2.6・4.2.13）が行全体の参照に挙げる
// 位置にあるかを返す。関数の引数そのもの（f(t)・f(a, t)・ROW(t)）、型の変換（t::型）、フィールドの選択（(t).列）。
// 資料ではほかの値の式でも項目の名前は行全体を表すが、同じ綴りの別の名前と取り違えないよう、この位置に絞る。
func wholeRowPosition(s selectSQL, i int) bool {
	toks := s.toks
	if operatorAt(s, i+1, "::") {
		return true
	}

	open := enclosingOpen(toks, i)
	if open < 0 || i+1 >= len(toks) || opensQuery(toks, open) {
		return false
	}

	prev, next := toks[i-1], toks[i+1]
	if prev.kind != sqlTokenOpen && prev.kind != sqlTokenComma ||
		next.kind != sqlTokenClose && next.kind != sqlTokenComma {
		return false
	}

	if open > 0 && isName(toks[open-1]) {
		return !slices.Contains([]string{wordOver, "AS", "ON", "IN", wordUsing, "BY"}, toks[open-1].word)
	}

	after := i + 1 + 1

	return prev.kind == sqlTokenOpen && next.kind == sqlTokenClose &&
		(tokenAt(toks, after).kind == sqlTokenDot || operatorAt(s, after, "::"))
}

// enclosingOpen は、字句 i を囲む一番内側の「(」の番号を返す。無ければ -1。
func enclosingOpen(toks []sqlToken, i int) int {
	depth := 0

	for j := i - 1; j >= 0; j-- {
		depth -= depthDelta(toks[j])
		if depth < 0 {
			return j
		}
	}

	return -1
}

// operatorAt は、字句 j から、空白を挟まずに演算子 op（2 文字）が続くかを返す。
func operatorAt(s selectSQL, j int, op string) bool {
	if j+1 >= len(s.toks) || s.toks[j].kind != sqlTokenOther || s.toks[j+1].kind != sqlTokenOther {
		return false
	}

	return s.sql[s.toks[j].start:s.toks[j+1].end] == op
}

// tokenAt は、字句 j を返す。範囲の外なら、種類が sqlTokenOther の空の字句を返す。
func tokenAt(toks []sqlToken, j int) sqlToken {
	if j < 0 || j >= len(toks) {
		return sqlToken{kind: sqlTokenOther}
	}

	return toks[j]
}

// levelsAt は、字句 i から引ける項目を、内の問い合わせから順に返す。FROM を読めない問い合わせは飛ばす。i が名前の位置
// （FROM の項目の名前・別名・WITH の名前）なら ok は偽。
func (sc *sqlScopes) levelsAt(i int) ([]scopeLevel, bool) {
	var levels []scopeLevel

	for n := sc.of[i]; n >= 0; n = sc.scopes[n].parent {
		arm := sc.scopes[n].armAt(i)
		if arm == nil || n == sc.of[i] && i < arm.first {
			return nil, false
		}

		if arm.unread {
			continue
		}

		visible, ok := arm.visible(i)
		if !ok {
			return nil, false
		}

		levels = append(levels, scopeLevel{n: n, items: visible})
	}

	return levels, true
}

// aliasColumnOf は、列の別名の並びに name を持つ項目を、内の問い合わせから探す。
func aliasColumnOf(levels []scopeLevel, name string) (scopeLevel, indexedItem, bool) {
	for _, lv := range levels {
		for _, it := range lv.items {
			if slices.Contains(it.item.src.aliasColumns, name) {
				return lv, it, true
			}
		}
	}

	return scopeLevel{}, indexedItem{}, false
}

// matchRef は、引ける項目 items のうち ref が指すものの番号を返す。名前を解けない項目があれば maybe は真。
// 「schema.table.列」は、別名の無い表だけを指す（別名を付けた表は、別名でしか引けない）。スキーマを書かない表は、
// どのスキーマの表か分からないので、同じ表の名前なら maybe を真にする（外の項目を指すかもしれない）。
func matchRef(ref sqlRef, items []indexedItem) ([]int, bool) {
	var found []int

	maybe := false

	for _, it := range items {
		src := it.item.src
		maybe = maybe || it.item.unsure

		switch {
		case src.refName == "":
		case len(ref.qualifier) == 1 && src.refName == ref.qualifier[0]:
			found = append(found, it.index)
		case len(ref.qualifier) == 2 && src.alias == "" && src.body[0] < 0 && src.refName == ref.qualifier[1]:
			maybe = maybe || src.schema == ""

			if src.schema == ref.qualifier[0] {
				found = append(found, it.index)
			}
		}
	}

	return found, maybe
}

// indexedItem は、引ける項目と、腕の items の中の番号。括弧の結合の中だけで引ける項目は -1。
type indexedItem struct {
	item  scopeItem
	index int
}

func (sc sqlScope) armAt(i int) *scopeArm {
	for k := range sc.arms {
		if sc.arms[k].start <= i && i <= sc.arms[k].last {
			return &sc.arms[k]
		}
	}

	return nil
}

// visible は、腕の中の字句 i から引ける項目を返す。WITH の副問い合わせの中からは、腕の項目を引けない。
func (a *scopeArm) visible(i int) ([]indexedItem, bool) {
	if i < a.first {
		return nil, true
	}

	out, _, ok := a.from.reach(i)

	return out, ok
}

// reach は、字句 i から引ける項目を返す。PostgreSQL と同じく、FROM の外（列・WHERE など）からは全部を、
// FROM の関数と LATERAL の副問い合わせの中からは前の項目を（lateral は真）、JOIN の ON・USING からはその JOIN の木の
// 項目（前のカンマの後ろから、その JOIN まで）を引ける。LATERAL でない副問い合わせの中からは引けない。i が FROM の項目の名前や別名、列の定義の位置なら、
// 列ではないので ok は偽。
func (f *fromScope) reach(i int) ([]indexedItem, bool, bool) {
	k := slices.IndexFunc(f.entries, func(e fromEntry) bool { return e.first <= i && i <= e.end })

	switch {
	case k < 0:
		return f.itemsUpTo(len(f.entries) - 1), false, true
	case i > f.entries[k].last:
		return f.joinTreeItems(k), false, true
	}

	if inner, ok := f.nested[k]; ok {
		out, lateral, ok := inner.reach(i)
		for n := range out {
			out[n].index = -1
		}

		if lateral {
			out = append(out, f.itemsUpTo(k-1)...)
		}

		return out, lateral, ok
	}

	it := f.items[slices.IndexFunc(f.items, func(it scopeItem) bool { return it.entry == k })]
	if i <= it.src.body[0] || it.src.body[1] <= i {
		return nil, false, false
	}

	if it.src.lateral || isFunction(it.src) {
		return f.itemsUpTo(k - 1), true, true
	}

	return nil, false, true
}

// joinTreeItems は、entries の k 番目の項目までの JOIN の木の項目を返す。JOIN はカンマより強く結び付くので、
// 前のカンマより前の項目は入れない。
func (f *fromScope) joinTreeItems(k int) []indexedItem {
	tree := k
	for tree > 0 && !f.entries[tree].comma {
		tree--
	}

	return slices.DeleteFunc(f.itemsUpTo(k), func(it indexedItem) bool { return it.item.entry < tree })
}

func (f *fromScope) itemsUpTo(k int) []indexedItem {
	var out []indexedItem

	for n, it := range f.items {
		if it.entry <= k {
			out = append(out, indexedItem{item: it, index: n})
		}
	}

	return out
}

// readArms は、字句 first から last までの問い合わせを、UNION・INTERSECT・EXCEPT で腕に分けて読む。腕が 2 つ以上なら、
// 括弧の外の末尾の ORDER BY・LIMIT・OFFSET・FETCH は集合演算の全体にかかり、どの腕の FROM も引けないので、FROM の無い腕にする。
func readArms(s selectSQL, first, last int) []scopeArm {
	var arms []scopeArm

	start, depth := first, 0

	for i := first; i <= last; i++ {
		depth += depthDelta(s.toks[i])
		if depth != 0 || !slices.Contains([]string{wordUnion, wordIntersect, wordExcept}, s.toks[i].word) {
			continue
		}

		arms = append(arms, readArm(s, start, i-1))
		start = i + 1

		if start <= last && (s.toks[start].word == wordAll || s.toks[start].word == wordDistinct) {
			start++
		}
	}

	if len(arms) == 0 {
		return []scopeArm{readArm(s, start, last)}
	}

	tail := wordAtDepth0(
		s.toks,
		start,
		last,
		func(w string) bool { return slices.Contains(setOperationEnds, w) },
		last+1,
	)

	return append(arms, readArm(s, start, tail-1), scopeArm{start: tail, first: last + 1, last: last})
}

var setOperationEnds = []string{clauseOrder, clauseLimit, clauseOffset, wordFetch}

var fromEnds = []string{
	clauseWhere, clauseGroup, clauseHaving, clauseWindow, clauseOrder, clauseLimit, clauseOffset, wordFetch, wordFor,
}

func readArm(s selectSQL, start, last int) scopeArm {
	arm := scopeArm{start: start, first: start, last: last}
	if start > last {
		return arm
	}

	if s.toks[start].word == wordWith {
		arm.first = wordAtDepth0(
			s.toks,
			start,
			last,
			func(w string) bool { return w == wordSelect || w == wordTable },
			last+1,
		)
	}

	if arm.first > last {
		return arm
	}

	from := -1

	switch s.toks[arm.first].word {
	case wordTable:
		from = arm.first
	case wordSelect:
		from = wordAtDepth0(s.toks, arm.first, last, func(w string) bool { return w == clauseFrom }, -1)
		for from >= 0 && isDistinctFrom(s.toks, from) {
			from = wordAtDepth0(s.toks, from+1, last, func(w string) bool { return w == clauseFrom }, -1)
		}
	}

	if from < 0 {
		return arm
	}

	end := wordAtDepth0(s.toks, from+1, last, func(w string) bool { return slices.Contains(fromEnds, w) }, last+1)
	f, ok := readFrom(s, from+1, end-1)
	arm.from, arm.unread = f, !ok

	return arm
}

// wordAtDepth0 は、字句 first から last までの括弧の外で、語が match に合う最初の字句の番号を返す。無ければ none。
func wordAtDepth0(toks []sqlToken, first, last int, match func(string) bool, none int) int {
	depth := 0

	for i := first; i <= last; i++ {
		depth += depthDelta(toks[i])
		if depth == 0 && toks[i].kind == sqlTokenWord && match(toks[i].word) {
			return i
		}
	}

	return none
}

func readFrom(s selectSQL, first, last int) (fromScope, bool) {
	if first > last {
		return fromScope{}, false
	}

	entries, err := splitFrom(s.toks, first, last)
	if err != nil {
		return fromScope{}, false
	}

	f := fromScope{entries: entries, nested: map[int]fromScope{}}

	for k, e := range entries {
		if s.toks[e.first].kind == sqlTokenOpen && !opensQuery(s.toks, e.first) {
			if !f.addNestedJoin(s, k) {
				return fromScope{}, false
			}

			continue
		}

		src, ok := parseOnlyParenthesized(s, e)
		if !ok {
			var err error

			src, err = parseSource(s, e.first, e.last)
			if err != nil {
				return fromScope{}, false
			}
		}

		f.items = append(f.items, newScopeItem(src, k))
	}

	return f, true
}

// parseOnlyParenthesized は、FROM の項目 ONLY (表) [[AS] 別名] を読む。ONLY (表) は ONLY 表 と同じ表。
func parseOnlyParenthesized(s selectSQL, e fromEntry) (SQLSource, bool) {
	toks := s.toks

	open := e.first + 1
	if toks[e.first].word != wordOnly || open > e.last || toks[open].kind != sqlTokenOpen {
		return SQLSource{}, false
	}

	closing := matchClose(toks, open)
	if closing > e.last || open+1 >= closing {
		return SQLSource{}, false
	}

	src, err := parseSource(s, open+1, closing-1)
	if err != nil || src.body[0] >= 0 || src.alias != "" {
		return SQLSource{}, false
	}

	j, alias := scanAlias(s, closing+1, e.last)
	if j <= e.last {
		return SQLSource{}, false
	}

	if alias >= 0 {
		src.alias, src.ref, src.refName, src.schema = s.text(alias, alias), s.text(alias, alias),
			sourceName(s.sql, toks[alias]), ""
		src.aliasColumns = aliasColumns(s, alias)
	}

	return src, true
}

// newScopeItem は、FROM の項目 src の、名前を引く形を作る。名前（別名・表・関数の名前）を書いたのに refName が空なら、
// 解けない名前。
func newScopeItem(src SQLSource, k int) scopeItem {
	named := src.alias != "" || !strings.HasPrefix(src.relation, "(")

	return scopeItem{src: src, entry: k, unsure: named && src.refName == ""}
}

// addNestedJoin は、entries の k 番目の括弧の結合（(a JOIN b ON …) [AS 別名]）を読む。別名が無ければ中の項目を、
// あれば別名を、引ける項目にする。
func (f *fromScope) addNestedJoin(s selectSQL, k int) bool {
	e := f.entries[k]

	closing := matchClose(s.toks, e.first)
	if closing > e.last {
		return false
	}

	j, alias := scanAlias(s, closing+1, e.last)
	if j <= e.last {
		return false
	}

	inner, ok := readFrom(s, e.first+1, closing-1)
	if !ok {
		return false
	}

	f.nested[k] = inner

	if alias >= 0 {
		src := SQLSource{
			alias: s.text(alias, alias), refName: sourceName(s.sql, s.toks[alias]), body: [2]int{-1, -1},
			aliasColumns: aliasColumns(s, alias),
		}
		f.items = append(f.items, scopeItem{src: src, entry: k, unsure: src.refName == ""})

		return true
	}

	for _, it := range inner.items {
		f.items = append(f.items, scopeItem{src: it.src, entry: k, unsure: it.unsure})
	}

	return true
}

// readRef は、字句 i から始まる「別名.列」「別名.*」「schema.table.列」と、裸の名前（qualifier は空）を読む。名前の位置
// （関数・型・演算子・照合順序・型付きの文字列の型）と、4 つ以上つないだ名前は読まない。
func readRef(s selectSQL, i int) (sqlRef, bool) {
	toks := s.toks
	if !isName(toks[i]) || toks[i].kind == sqlTokenWord && isDigitByte(s.sql[toks[i].start]) ||
		i > 0 && (toks[i-1].kind == sqlTokenDot || namesNonColumn(s, i)) {
		return sqlRef{}, false
	}

	names, star, ok := readChain(s, i)
	if !ok {
		return sqlRef{}, false
	}

	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, sourceName(s.sql, toks[n]))
	}

	ref := sqlRef{qualifier: parts}
	if !star {
		ref.qualifier, ref.column = parts[:len(parts)-1], parts[len(parts)-1]
	}

	if len(ref.qualifier) > 2 || slices.Contains(parts, "") {
		return sqlRef{}, false
	}

	return ref, true
}

// readChain は、字句 i から「.」でつないだ名前を読み、名前の字句の番号と、最後が「.*」かを返す。後ろに「(」か文字列が
// 続けば、関数の名前か型付きの文字列の型なので ok は偽。
func readChain(s selectSQL, i int) ([]int, bool, bool) {
	toks := s.toks
	names := []int{i}
	star := false
	j := i

	for j+2 < len(toks) && toks[j+1].kind == sqlTokenDot {
		next := toks[j+2]
		star = s.sql[next.start:next.end] == "*"

		if !star && !isName(next) {
			return nil, false, false
		}

		j += 2

		if star {
			break
		}

		names = append(names, j)
	}

	if j+1 < len(toks) && (toks[j+1].kind == sqlTokenOpen || toks[j+1].kind == sqlTokenString) {
		return nil, false, false
	}

	return names, star, true
}

// namesNonColumn は、字句 i の前が、名前が列でない位置（CAST(x AS 型)・x::型・COLLATE 照合順序・OPERATOR(演算子)・
// JSON_VALUE(… RETURNING 型)・XMLTABLE と JSON_TABLE の COLUMNS の「列 型」）かを返す。
func namesNonColumn(s selectSQL, i int) bool {
	prev := s.toks[i-1]
	if slices.Contains([]string{"AS", "COLLATE", wordReturning}, prev.word) {
		return true
	}

	if prev.kind == sqlTokenOpen {
		return i >= 2 && s.toks[i-2].word == "OPERATOR"
	}

	return prev.start > 0 && s.sql[prev.start-1:prev.end] == "::" || columnsType(s.toks, i)
}

// columnsType は、字句 i が、COLUMNS の並び（XMLTABLE(… COLUMNS 列 型, …)、JSON_TABLE の COLUMNS (列 型, …)）の
// 「列 型」の型かを返す。i の前が列の名前で、その前が COLUMNS・COLUMNS の後の「(」・並びのカンマなら型。
func columnsType(toks []sqlToken, i int) bool {
	name := i - 1
	if name < 1 || !isName(toks[name]) {
		return false
	}

	j := name - 1
	switch {
	case toks[j].kind == sqlTokenOpen:
		return j > 0 && toks[j-1].word == wordColumns
	case toks[j].kind != sqlTokenComma:
		return toks[j].word == wordColumns && (j == 0 || toks[j-1].kind != sqlTokenDot)
	}

	columns := false

	for depth := 0; j >= 0; j-- {
		depth -= depthDelta(toks[j])

		switch {
		case depth < 0:
			return j > 0 && (toks[j-1].word == wordColumns || columns && toks[j-1].word == "XMLTABLE")
		case depth == 0 && toks[j].word == wordColumns:
			columns = true
		}
	}

	return false
}
