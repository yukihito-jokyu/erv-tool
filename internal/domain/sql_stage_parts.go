package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// SQLStageCombine は、UNION・INTERSECT・EXCEPT で腕の行を合わせる段階。
const SQLStageCombine SQLStageKind = "combine"

// SQLCardPart は、合わせる段階で、腕 1 つの最後の段階の行（腕の結果）を出すカード。
const SQLCardPart SQLCardKind = "part"

// SQLPartKind は、SELECT の中で、本体の前に段階に分ける部分の種類。
type SQLPartKind string

const (
	// SQLPartCTE は、WITH の問い合わせ 1 つ（再帰でないもの）。
	SQLPartCTE SQLPartKind = "cte"
	// SQLPartArm は、UNION・INTERSECT・EXCEPT の腕 1 つ。
	SQLPartArm SQLPartKind = "arm"
)

// SQLPlanPart は、流す前の部分 1 つ。部分は、それだけで 1 つの SELECT として段階に分ける。
type SQLPlanPart struct {
	kind SQLPartKind
	// name は、CTE の名前を SQL に書いたとおりに持つ。腕では空。key は、CTE の名前を PostgreSQL が引く名前にしたもの。
	name  string
	key   string
	lines SQLLines
	// query は、部分を単独で流す SQL。部分の最後の段階と照らす。
	query SQLStageSQL
	plan  SQLStagePlan
}

// Kind は部分の種類を返す。
func (p SQLPlanPart) Kind() SQLPartKind {
	return p.kind
}

// Name は、CTE の名前を SQL に書いたとおりに返す。腕では空。
func (p SQLPlanPart) Name() string {
	return p.name
}

// Lines は、部分が SQL の何行目から何行目にあるかを返す。
func (p SQLPlanPart) Lines() SQLLines {
	return p.lines
}

// Query は、部分を単独で流す SQL を返す。前の CTE を WITH で付けてある。
func (p SQLPlanPart) Query() SQLStageSQL {
	return p.query
}

// Plan は、部分を段階に分けたものを返す。
func (p SQLPlanPart) Plan() SQLStagePlan {
	return p.plan
}

// Parts は、本体の前に段階に分ける部分（CTE を書いた順、続けて腕を書いた順）を返す。部分が無ければ空。
func (p SQLStagePlan) Parts() []SQLPlanPart {
	return slices.Clone(p.parts)
}

// SQLStagePart は、段階に分けた部分 1 つ。
type SQLStagePart struct {
	kind   SQLPartKind
	name   string
	key    string
	lines  SQLLines
	stages SQLStages
}

// Kind は部分の種類を返す。
func (p SQLStagePart) Kind() SQLPartKind {
	return p.kind
}

// Name は、CTE の名前を SQL に書いたとおりに返す。腕では空。
func (p SQLStagePart) Name() string {
	return p.name
}

// Lines は、部分が SQL の何行目から何行目にあるかを返す。
func (p SQLStagePart) Lines() SQLLines {
	return p.lines
}

// Stages は、部分の段階ごとの行を返す。
func (p SQLStagePart) Stages() SQLStages {
	return p.stages
}

// Parts は、本体の前に段階に分けた部分を返す。部分が無ければ空。
func (s SQLStages) Parts() []SQLStagePart {
	return slices.Clone(s.parts)
}

// CollectSQLStageParts は、CollectSQLStages と同じく段階ごとの行を集め、plan の部分ごとに集めたもの parts を付ける。
// parts は plan.Parts() の順で、部分を単独で流した結果で集めたもの。部分が 1 段階に落ちていたら、ErrSQLStageMismatch を返す。
// 合わせる段階の行が、腕の最後の段階の行を UNION・INTERSECT・EXCEPT の決まりで合わせたものと違うか、
// 読む段階で CTE を読んだ行が、その CTE の最後の段階の行と違えば、ErrSQLStageMismatch を返す。
func CollectSQLStageParts(
	plan SQLStagePlan, original SQLQueryResult, results [][]SQLQueryResult, parts []SQLStages,
) (SQLStages, error) {
	if len(parts) != len(plan.parts) {
		return SQLStages{}, fmt.Errorf("%w: %d parts for %d", ErrSQLStageMismatch, len(parts), len(plan.parts))
	}

	stages, err := CollectSQLStages(plan, original, results)
	if err != nil || !plan.Split() {
		return stages, err
	}

	for k, p := range plan.parts {
		if parts[k].unsplit != nil {
			return SQLStages{}, fmt.Errorf("%w: part %d: %w", ErrSQLStageMismatch, k+1, parts[k].unsplit)
		}

		part := parts[k]
		part.inner = true
		stages.parts = append(stages.parts,
			SQLStagePart{kind: p.kind, name: p.name, key: p.key, lines: p.lines, stages: part})
	}

	if len(plan.setOps) > 0 {
		if err := stages.checkCombine(plan.setOps); err != nil {
			return SQLStages{}, err
		}
	}

	if err := stages.checkCTEs(map[string]SQLRowSet{}); err != nil {
		return SQLStages{}, err
	}

	return stages, nil
}

// lastSet は、最後の段階の行の集まりを返す。
func (s SQLStages) lastSet() SQLRowSet {
	return s.stages[len(s.stages)-1].sets[0]
}

// checkCombine は、合わせる段階（最初の段階）の行が、腕の最後の段階の行を ops で合わせたものと、行の多重集合で同じかを確かめる。
// INTERSECT は UNION・EXCEPT より先に合わせ、ほかは左から順に合わせる。
func (s SQLStages) checkCombine(ops []string) error {
	var arms []map[string]int

	for _, p := range s.parts {
		if p.kind != SQLPartArm {
			continue
		}

		if err := s.sameTypes(len(arms)+1, p.stages); err != nil {
			return err
		}

		arms = append(arms, rowCounts(p.stages.lastSet()))
	}

	if len(arms) != len(ops)+1 {
		return fmt.Errorf("%w: %d arms for %d set operations", ErrSQLStageMismatch, len(arms), len(ops))
	}

	terms := []map[string]int{arms[0]}

	var joins []string

	for k, op := range ops {
		if strings.HasPrefix(op, wordIntersect) {
			terms[len(terms)-1] = combineRows(op, terms[len(terms)-1], arms[k+1])

			continue
		}

		terms = append(terms, arms[k+1])
		joins = append(joins, op)
	}

	want := terms[0]
	for k, op := range joins {
		want = combineRows(op, want, terms[k+1])
	}

	got := rowCounts(s.stages[0].sets[0])
	if len(got) != len(want) {
		return fmt.Errorf("%w: the combined rows differ from the rows of the arms", ErrSQLStageMismatch)
	}

	for key, n := range want {
		if got[key] != n {
			return fmt.Errorf("%w: the combined rows differ from the rows of the arms", ErrSQLStageMismatch)
		}
	}

	return nil
}

// sameTypes は、腕 arm（1 から）を単独で流した結果 part の列の型が、合わせた結果の列の型と同じかを確かめる。
// 違えば、DB は腕の値をその型に直してから合わせており（float4 の 0.1 を float8 の 0.10000000149011612 にするなど）、
// 腕を単独で流した値は合わせた値と違いうる。型が分からなければ、同じと言い切れないので違うとみなす。
// ただし、腕の値がすべて NULL の列と、直しても値の文字が変わらない型の組（sameTextTypes）は比べない。
func (s SQLStages) sameTypes(arm int, part SQLStages) error {
	types := part.types
	if s.types == nil || types == nil {
		return fmt.Errorf("%w: arm %d: the column types are unknown", ErrSQLStageMismatch, arm)
	}

	if len(types) != len(s.types) {
		return fmt.Errorf("%w: arm %d has %d columns for %d", ErrSQLStageMismatch, arm, len(types), len(s.types))
	}

	rows := part.lastSet().rows

	for i, t := range types {
		if t == s.types[i] || slices.Contains(sameTextTypes[t], s.types[i]) ||
			!slices.ContainsFunc(rows, func(r SQLStageRow) bool { return !r.values[i].null }) {
			continue
		}

		return fmt.Errorf("%w: arm %d: column %d is %s alone but %s in the combined rows",
			ErrSQLStageMismatch, arm, i+1, t, s.types[i])
	}

	return nil
}

// sameTextTypes は、腕の列の型（PostgreSQL の型の名前）から、合わせた列の型にしても値の文字が変わらない型を引く。
// 整数を広い整数にしても、text と varchar（修飾子の長さで切らない）を互いにしても、値の文字は変わらない。
// PostgreSQL 18 で、腕を単独で流した値の文字と合わせた値の文字が同じことを確かめた組だけを入れる。
var sameTextTypes = map[string][]string{
	pgInt2:    {pgInt4, pgInt8},
	pgInt4:    {pgInt8},
	pgText:    {pgVarchar},
	pgVarchar: {pgText},
}

// PostgreSQL の型の名前（pgx の名前）。
const (
	pgInt2    = "int2"
	pgInt4    = "int4"
	pgInt8    = "int8"
	pgText    = "text"
	pgVarchar = "varchar"
)

func rowCounts(set SQLRowSet) map[string]int {
	out := map[string]int{}
	for _, r := range set.rows {
		out[valuesKey(r.values)]++
	}

	return out
}

// setCounts は、集合演算ごとに、左と右の同じ値の行の数から、合わせた後の数を出す。
var setCounts = map[string]func(a, b int) int{
	wordUnion:     func(a, b int) int { return a + b },
	wordIntersect: func(a, b int) int { return min(a, b) },
	wordExcept:    func(a, b int) int { return a - b },
}

// combineRows は、行の多重集合 a と b を、集合演算 op（UNION・INTERSECT・EXCEPT と、その ALL）で合わせる。
// ALL の無いものは、左と右の数を有る（1）・無い（0）にしてから合わせ、残る行を 1 つにする。
func combineRows(op string, a, b map[string]int) map[string]int {
	word, all := strings.CutSuffix(op, " ALL")
	count := setCounts[word]
	out := map[string]int{}

	for _, key := range slices.Concat(slices.Collect(maps.Keys(a)), slices.Collect(maps.Keys(b))) {
		x, y := a[key], b[key]
		if !all {
			x, y = min(x, 1), min(y, 1)
		}

		n := count(x, y)
		if n <= 0 {
			continue
		}

		if !all {
			n = 1
		}

		out[key] = n
	}

	return out
}

// checkCTEs は、読む段階で CTE の名前の表を読んだ行が、その CTE の最後の段階の行と同じかを確かめる。scope は、
// 外の WITH で前に定めた CTE の名前から、その最後の段階の行を引く。部分の中も、その部分より前に定めた CTE で確かめる。
func (s SQLStages) checkCTEs(scope map[string]SQLRowSet) error {
	inner := maps.Clone(scope)

	for _, p := range s.parts {
		if err := p.stages.checkCTEs(inner); err != nil {
			return err
		}

		if p.kind == SQLPartCTE {
			inner[p.key] = p.stages.lastSet()
		}
	}

	if len(s.stages) == 0 || s.stages[0].kind != SQLStageRead {
		return nil
	}

	for _, set := range s.stages[0].sets {
		want, ok := inner[s.sources[set.source].table]
		if ok && s.sources[set.source].table != "" && !sameRows(set, want) {
			return fmt.Errorf("%w: the rows read from %s differ from the rows of the cte",
				ErrSQLStageMismatch, s.sources[set.source].relation)
		}
	}

	return nil
}

// nestedQuery は、字句 toks の SELECT が、部分に分ける形（WITH で始まる・括弧で始まる・括弧の外に集合演算がある）かを返す。
func nestedQuery(toks []sqlToken) bool {
	return len(toks) > 0 && (toks[0].word == wordWith || toks[0].kind == sqlTokenOpen || len(setOperations(toks)) > 0)
}

func renumberPlan(plan *SQLStagePlan, params []SQLParam) {
	renumberStageParams(plan.stages, params)

	for k := range plan.parts {
		p := &plan.parts[k]
		p.query.sql, p.query.params = renumberParams(p.query.sql, params)
		renumberPlan(&p.plan, params)
	}
}

// maskSQL は、sql の start から end（バイトの位置）の外を、改行を残して空白にする。字句の位置と行は元の SQL と同じになる。
func maskSQL(sql string, start, end int) string {
	b := []byte(sql)
	for i := range b {
		if (i < start || i >= end) && b[i] != '\n' {
			b[i] = ' '
		}
	}

	return string(b)
}

// withPrefix は、前に定めた CTE（「名前 AS (…)」）を、段階の SQL の前に付ける WITH にする。無ければ空。
func withPrefix(ctes []string) string {
	if len(ctes) == 0 {
		return ""
	}

	return "WITH " + strings.Join(ctes, ", ") + "\n"
}

// planQuery は、sql の start から end までの問い合わせを段階に分ける。ctes は、外の WITH で前に定めた CTE で、
// 段階の SQL の前に付ける。$n は振り直さない（PlanSQLStages が最後に renumberPlan でまとめて振り直す）。
func planQuery(sql string, start, end int, ctes []string) (SQLStagePlan, error) {
	masked := maskSQL(sql, start, end)
	toks := lexSelect(masked)

	switch {
	case len(toks) == 0:
		return SQLStagePlan{}, fmt.Errorf("%w: empty query", ErrSQLStageUnsupported)
	case slices.ContainsFunc(toks, func(t sqlToken) bool { return t.kind == sqlTokenSemicolon }):
		return SQLStagePlan{}, fmt.Errorf("%w: more than one statement", ErrSQLStageUnsupported)
	case toks[0].word == wordWith:
		return planWith(sql, masked, toks, ctes)
	case len(setOperations(toks)) > 0:
		return planSetOperation(sql, masked, toks, ctes)
	case toks[0].kind == sqlTokenOpen && matchClose(toks, 0) == len(toks)-1:
		return planParenthesized(sql, toks, ctes)
	case toks[0].kind == sqlTokenOpen && matchClose(toks, 0) < len(toks)-1:
		return planParenthesizedSet(sql, masked, toks, ctes)
	}

	plan, err := planSelect(masked, toks, DialectPostgres)
	if err != nil {
		return SQLStagePlan{}, err
	}

	// 名前の分からない表は、前の CTE を読むのかを決められず、読んだ行を CTE の行と照らせない。
	if i := slices.IndexFunc(plan.sources, func(s SQLSource) bool { return s.unknownTable }); i >= 0 && len(ctes) > 0 {
		return SQLStagePlan{}, fmt.Errorf("%w: FROM %s: the name may differ on the server",
			ErrSQLStageUnsupported, plan.sources[i].relation)
	}

	if err := checkCTEReads(masked, toks, 0, len(toks)-1, ctes); err != nil {
		return SQLStagePlan{}, err
	}

	prefix := withPrefix(ctes)

	for i := range plan.stages {
		for j := range plan.stages[i].queries {
			plan.stages[i].queries[j].sql = prefix + plan.stages[i].queries[j].sql
		}
	}

	return plan, nil
}

// checkCTEReads は、字句 first から last の、括弧の中で前の CTE ctes の名前を表として読むものを断る。checkCTEs が CTE の行と
// 照らすのは、FROM の項目そのものとして読んだ行だけで、副問い合わせ・派生表・LATERAL の中で読んだ行は照らせない。
// CTE を流すたびに行が変わると、本体が読んだ行と CTE の最後の段階の行が食い違っても分けてしまう（#12）。
// 名前の分からない名前も、CTE を読むのかを決められないので断る。前か後ろに「.」のある名前（r.id）と、表として読む位置に
// ないと分かる名前（関数の名前・引数、列）は、表を読まないので除く。位置の分からない名前は断る。
func checkCTEReads(sql string, toks []sqlToken, first, last int, ctes []string) error {
	if len(ctes) == 0 {
		return nil
	}

	keys := cteKeys(ctes)
	depth := 0

	for i := first; i <= last; i++ {
		depth += depthDelta(toks[i])
		if depth == 0 || !isName(toks[i]) || i > 0 && toks[i-1].kind == sqlTokenDot ||
			i+1 < len(toks) && toks[i+1].kind == sqlTokenDot {
			continue
		}

		if name := sourceName(sql, toks[i]); name != "" && !keys[name] || !readsTable(toks, first, i) {
			continue
		}

		return fmt.Errorf("%w: %s in a subquery: the rows read from a cte there cannot be checked",
			ErrSQLStageUnsupported, sql[toks[i].start:toks[i].end])
	}

	return nil
}

// namePlace は、名前の前で、名前の位置を決める語の種類。
type namePlace int

const (
	// placeTable は、後ろの名前を表として読む語（FROM・JOIN・TABLE など）。
	placeTable namePlace = iota + 1
	// placeValue は、後ろの名前を値として読む語（SELECT・WHERE・BY など）。
	placeValue
	// placeJoinCondition は、JOIN の ON・USING。後ろの名前は値だが、カンマの後なら FROM の次の項目になる。
	placeJoinCondition
)

var namePlaces = map[string]namePlace{
	clauseFrom: placeTable, wordJoin: placeTable, wordTable: placeTable, "ONLY": placeTable, "LATERAL": placeTable,
	wordSelect: placeValue, clauseWhere: placeValue, "HAVING": placeValue, clauseLimit: placeValue,
	clauseOffset: placeValue, wordFetch: placeValue, "WINDOW": placeValue,
	"ON": placeJoinCondition, wordUsing: placeJoinCondition,
	// 後ろの名前の位置を決められない語。BY・VALUES は PostgreSQL の予約語でなく、表の名前・別名にも書ける
	// （「FROM a by, r」・「FROM a AS values, r」）。BY は、句の始まりと言い切れる形だけ wordPlace で値の位置にする。
	wordWith: 0, wordUnion: 0, wordIntersect: 0, wordExcept: 0, "RETURNING": 0, "BY": 0, wordValues: 0,
}

// wordPlace は、字句 j の語が、後ろの名前の位置を決める語ならその種類と true を返す。後ろに「.」のある語は、
// スキーマや表の名前（「by.t」）なので語と見ない。BY は、前が ORDER・GROUP か、「(PARTITION」のときだけ値の位置にする。
// PARTITION も予約語でなく、「FROM partition by」では表の名前と別名になる。窓の PARTITION BY は括弧の始まりに来る。
func wordPlace(toks []sqlToken, first, j int) (namePlace, bool) {
	t := toks[j]

	place, ok := namePlaces[t.word]
	if t.kind != sqlTokenWord || !ok || j+1 < len(toks) && toks[j+1].kind == sqlTokenDot {
		return 0, false
	}

	if t.word == "BY" && j > first && toks[j-1].kind == sqlTokenWord {
		switch prev := toks[j-1].word; {
		case prev == "ORDER" || prev == "GROUP",
			prev == wordPartition && j-1 > first && toks[j-2].kind == sqlTokenOpen:
			return placeValue, true
		}
	}

	return place, true
}

// readsTable は、字句 i の名前が、表として読む位置にあるか、位置が分からないかを返す。名前の前を first まで戻り、
// 同じ括弧の中で最初に出会う namePlaces の語（wordPlace）で決める。閉じた括弧は飛ばす。名前を囲む括弧の前が名前なら、関数の引数か
// 列の別名の並びなので、表として読まない。ほかの括弧は、外に出て戻り続ける（「FROM (r JOIN a …)」・「IN (r)」）。
func readsTable(toks []sqlToken, first, i int) bool {
	comma := false

	for j := i - 1; j >= first; j-- {
		t := toks[j]

		if t.kind == sqlTokenClose {
			j = matchOpen(toks, j)

			continue
		}

		if t.kind == sqlTokenComma {
			comma = true

			continue
		}

		if t.kind == sqlTokenOpen {
			if namedParens(toks, first, j) {
				return false
			}

			comma = false

			continue
		}

		if place, ok := wordPlace(toks, first, j); ok {
			return place == placeTable || place == 0 || place == placeJoinCondition && comma
		}
	}

	return true
}

// namedParens は、字句 open の ( の前が、namePlaces の語でない名前（関数の名前、列の別名の並びを付けた表の別名）かを返す。
func namedParens(toks []sqlToken, first, open int) bool {
	if open <= first || !isName(toks[open-1]) {
		return false
	}

	_, ok := namePlaces[toks[open-1].word]

	return !ok
}

// matchOpen は、toks[closing] の ) と対になる ( の番号を返す。無ければ -1。
func matchOpen(toks []sqlToken, closing int) int {
	depth := 0

	for i := closing; i >= 0; i-- {
		depth -= depthDelta(toks[i])
		if depth == 0 {
			return i
		}
	}

	return -1
}

// cteKeys は、前の CTE（「名前 AS (…)」）の名前を、PostgreSQL が引く名前にして返す。
func cteKeys(ctes []string) map[string]bool {
	keys := map[string]bool{}
	for _, c := range ctes {
		keys[sourceName(c, lexSelect(c)[0])] = true
	}

	return keys
}

// planParenthesized は、括弧で包んだ問い合わせの、括弧の中を段階に分ける。括弧の中の LIMIT・OFFSET・FETCH は、
// 単独で流すと、腕の中で選ぶ行と同じ行を選ぶと言い切れないので、分けない。
func planParenthesized(sql string, toks []sqlToken, ctes []string) (SQLStagePlan, error) {
	last := len(toks) - 1 - 1
	if last < 1 {
		return SQLStagePlan{}, fmt.Errorf("%w: empty parentheses", ErrSQLStageUnsupported)
	}

	if err := checkParenthesizedWith(toks, ctes); err != nil {
		return SQLStagePlan{}, err
	}

	limits := []string{clauseLimit, clauseOffset, wordFetch}

	if i := wordAtDepth0(toks, 1, last, func(w string) bool { return slices.Contains(limits, w) }, -1); i >= 0 {
		return SQLStagePlan{}, fmt.Errorf("%w: %s in parentheses", ErrSQLStageUnsupported, toks[i].word)
	}

	return planQuery(sql, toks[1].start, toks[last].end, ctes)
}

// planParenthesizedSet は、括弧で包んだ集合演算の後ろに ORDER BY・LIMIT・OFFSET を付けた問い合わせを、括弧を外した
// 集合演算と同じく、腕の部分と、合わせる段階と、全体を並べて絞る段階に分ける。括弧の中の末尾の句は、ORDER BY だけで、
// 括弧の外が LIMIT・OFFSET だけのときに、外の句と 1 つの段階にまとめる（mergedOrder）。ほかは分けない。
func planParenthesizedSet(sql, masked string, toks []sqlToken, ctes []string) (SQLStagePlan, error) {
	closing := matchClose(toks, 0)
	tail := closing + 1

	if !slices.Contains([]string{clauseOrder, clauseLimit, clauseOffset}, toks[tail].word) {
		return SQLStagePlan{}, fmt.Errorf("%w: %s after parentheses", ErrSQLStageUnsupported, toks[tail].word)
	}

	if err := checkParenthesizedWith(toks, ctes); err != nil {
		return SQLStagePlan{}, err
	}

	plan, err := planQuery(sql, toks[1].start, toks[closing-1].end, ctes)
	if err != nil {
		return SQLStagePlan{}, err
	}

	unsupported := fmt.Errorf("%w: parenthesized query with %s", ErrSQLStageUnsupported, toks[tail].word)
	if len(plan.setOps) == 0 || len(plan.stages) > 2 {
		return SQLStagePlan{}, unsupported
	}

	plan.sql = masked

	// 括弧の中の末尾の句が、2 つ目の段階になっている。
	if len(plan.stages) > 1 {
		plan.stages[1], err = mergedOrder(sql, masked, toks, closing, ctes)
		if err != nil {
			return SQLStagePlan{}, fmt.Errorf("%w: %w", unsupported, err)
		}

		plan.ordered, plan.limited = true, true

		return plan, nil
	}

	order, names, err := trailingOrder(sql, masked, toks, tail, ctes)
	if err != nil {
		return SQLStagePlan{}, err
	}

	plan.stages = append(plan.stages, order)
	plan.ordered = slices.Contains(names, clauseOrder)
	plan.limited = slices.Contains(names, clauseLimit) || slices.Contains(names, clauseOffset)

	return plan, nil
}

// mergedOrder は、括弧の中の集合演算の末尾の ORDER BY と、括弧の外（字句 closing の後ろ）の LIMIT・OFFSET を、
// 1 つの並べて絞る段階にする。PostgreSQL は括弧の外の句を括弧の中の問い合わせに足すので、「(… ORDER BY id) LIMIT 1」は
// 「… ORDER BY id LIMIT 1」と同じ問い合わせになる。並べる SQL は括弧を閉じたところまで、絞る SQL は全体。
// 括弧の中に LIMIT・OFFSET があるか、括弧の外に ORDER BY があるものは、まとめると句の重なり方が変わりうるので分けない。
func mergedOrder(sql, masked string, toks []sqlToken, closing int, ctes []string) (SQLPlannedStage, error) {
	if len(setOperations(toks[1:closing])) == 0 {
		return SQLPlannedStage{}, fmt.Errorf("%w: ORDER BY in nested parentheses", ErrSQLStageUnsupported)
	}

	split, err := splitArms(toks[1:closing])
	if err != nil {
		return SQLPlannedStage{}, err
	}

	first := split.tail + 1

	inner, err := trailingClauses(toks[:closing], first)
	if err != nil {
		return SQLPlannedStage{}, err
	}

	outer, err := trailingClauses(toks, closing+1)
	if err != nil {
		return SQLPlannedStage{}, err
	}

	if _, ok := inner[clauseOrder]; !ok || len(inner) != 1 || len(outer) == 0 {
		return SQLPlannedStage{}, fmt.Errorf("%w: clauses inside and outside", ErrSQLStageUnsupported)
	}

	if _, ok := outer[clauseOrder]; ok {
		return SQLPlannedStage{}, fmt.Errorf("%w: clauses inside and outside", ErrSQLStageUnsupported)
	}

	if err := checkCTEReads(masked, toks, closing+1, len(toks)-1, ctes); err != nil {
		return SQLPlannedStage{}, err
	}

	maps.Copy(outer, inner)

	s := selectSQL{sql: masked, toks: toks, clauses: outer}
	last := len(toks) - 1
	prefix := withPrefix(ctes)
	order := SQLPlannedStage{
		kind: SQLStageOrder, clause: s.text(first, closing-1) + " " + s.text(closing+1, last), joined: -1,
		lines: linesOf(sql, toks[first].start, toks[last].end),
		queries: []SQLStageSQL{
			{sql: prefix + masked[:toks[closing].end]},
			{sql: prefix + masked[:toks[last].end]},
		},
	}
	order.order, order.ordered = parseOrder(s)

	return order, nil
}

// checkParenthesizedWith は、前の CTE があるときに、括弧の中が WITH で始まるものを断る。前の CTE の WITH を付けると、
// PostgreSQL は「(WITH …)」の前の WITH を断る（multiple WITH clauses not allowed）。
func checkParenthesizedWith(toks []sqlToken, ctes []string) error {
	if len(ctes) > 0 && len(toks) > 1 && toks[1].word == wordWith {
		return fmt.Errorf("%w: WITH in parentheses after WITH", ErrSQLStageUnsupported)
	}

	return nil
}

// setOperations は、括弧の外の UNION・INTERSECT・EXCEPT の字句の番号を返す。
func setOperations(toks []sqlToken) []int {
	var out []int

	depth := 0
	for i, t := range toks {
		depth += depthDelta(t)
		if depth == 0 && slices.Contains([]string{wordUnion, wordIntersect, wordExcept}, t.word) {
			out = append(out, i)
		}
	}

	return out
}

// planSetOperation は、UNION・INTERSECT・EXCEPT で合わせる問い合わせを、腕ごとの部分と、合わせる段階と、
// 末尾の ORDER BY・LIMIT・OFFSET で並べて絞る段階に分ける。末尾の句は、最後の腕でなく全体にかかる。
func planSetOperation(sql, masked string, toks []sqlToken, ctes []string) (SQLStagePlan, error) {
	split, err := splitArms(toks)
	if err != nil {
		return SQLStagePlan{}, err
	}

	ops, tail := split.ops, split.tail
	plan := SQLStagePlan{sql: masked, statement: SQLStatementSelect, setOps: ops}

	for _, a := range split.arms {
		from, to := toks[a[0]].start, toks[a[1]].end

		arm, err := planQuery(sql, from, to, ctes)
		if err != nil {
			return SQLStagePlan{}, err
		}

		plan.parts = append(plan.parts, SQLPlanPart{
			kind: SQLPartArm, lines: linesOf(sql, from, to), plan: arm,
			query: SQLStageSQL{sql: withPrefix(ctes) + maskSQL(sql, from, to)},
		})
	}

	setEnd := toks[tail-1].end
	plan.stages = []SQLPlannedStage{{
		kind: SQLStageCombine, clause: strings.Join(slices.Compact(slices.Clone(ops)), ", "), joined: -1,
		lines:   linesOf(sql, toks[0].start, setEnd),
		queries: []SQLStageSQL{{sql: withPrefix(ctes) + maskSQL(sql, toks[0].start, setEnd)}},
	}}

	if tail < len(toks) {
		order, names, err := trailingOrder(sql, masked, toks, tail, ctes)
		if err != nil {
			return SQLStagePlan{}, err
		}

		plan.stages = append(plan.stages, order)
		plan.ordered = slices.Contains(names, clauseOrder)
		plan.limited = slices.Contains(names, clauseLimit) || slices.Contains(names, clauseOffset)
	}

	return plan, nil
}

// setArms は、集合演算を腕に分けたもの。arms は腕の最初と最後の字句、ops は腕の間の集合演算（UNION ALL など）、
// tail は末尾の句の最初の字句（無ければ字句の数）。
type setArms struct {
	arms [][2]int
	ops  []string
	tail int
}

// splitArms は、集合演算を腕に分ける。末尾の FETCH・FOR と、空の腕は分けない。
func splitArms(toks []sqlToken) (setArms, error) {
	var (
		arms [][2]int
		ops  []string
	)

	start := 0

	for _, i := range setOperations(toks) {
		arms = append(arms, [2]int{start, i - 1})
		op := toks[i].word
		start = i + 1

		if start < len(toks) && (toks[start].word == wordAll || toks[start].word == wordDistinct) {
			if toks[start].word == wordAll {
				op += " ALL"
			}

			start++
		}

		ops = append(ops, op)
	}

	last := len(toks) - 1
	ends := slices.Concat(setOperationEnds, []string{wordFor})

	tail := wordAtDepth0(toks, start, last, func(w string) bool { return slices.Contains(ends, w) }, last+1)
	if tail <= last && (toks[tail].word == wordFetch || toks[tail].word == wordFor) {
		return setArms{}, fmt.Errorf("%w: %s", ErrSQLStageUnsupported, toks[tail].word)
	}

	arms = append(arms, [2]int{start, tail - 1})

	for _, a := range arms {
		if a[0] > a[1] {
			return setArms{}, fmt.Errorf("%w: empty arm of a set operation", ErrSQLStageUnsupported)
		}
	}

	return setArms{arms: arms, ops: ops, tail: tail}, nil
}

// trailingOrder は、集合演算の末尾の ORDER BY・LIMIT・OFFSET（字句 tail から）で並べて絞る段階を作る。
// SELECT 1 つの並べて絞る段階と同じく、ORDER BY と LIMIT・OFFSET の両方があれば、LIMIT・OFFSET の前までの SQL を先に置く。
// 段階と、末尾にある句の名前を返す。
func trailingOrder(
	sql, masked string, toks []sqlToken, tail int, ctes []string,
) (SQLPlannedStage, []string, error) {
	clauses, err := trailingClauses(toks, tail)
	if err != nil {
		return SQLPlannedStage{}, nil, err
	}

	if err := checkCTEReads(masked, toks, tail, len(toks)-1, ctes); err != nil {
		return SQLPlannedStage{}, nil, err
	}

	s := selectSQL{sql: masked, toks: toks, clauses: clauses}
	last := len(toks) - 1
	prefix := withPrefix(ctes)
	order := SQLPlannedStage{
		kind: SQLStageOrder, clause: s.text(tail, last), joined: -1,
		lines:   linesOf(sql, toks[tail].start, toks[last].end),
		queries: []SQLStageSQL{{sql: prefix + masked[:toks[last].end]}},
	}
	order.order, order.ordered = parseOrder(s)

	if s.has(clauseOrder) && (s.has(clauseLimit) || s.has(clauseOffset)) {
		order.queries = slices.Insert(order.queries, 0, SQLStageSQL{sql: prefix + s.upTo(clauseOrder)})
	}

	return order, slices.Collect(maps.Keys(clauses)), nil
}

// trailingClauses は、字句 tail から後ろの、括弧の外の ORDER BY・LIMIT・OFFSET の句を探す（findClauses と同じ形）。
func trailingClauses(toks []sqlToken, tail int) (map[string]sqlClause, error) {
	clauses := map[string]sqlClause{}
	prev := ""
	depth := 0

	for i := tail; i < len(toks); i++ {
		depth += depthDelta(toks[i])
		if depth != 0 || toks[i].kind != sqlTokenWord {
			continue
		}

		name, first, err := clauseAt(toks, i)
		if err != nil || name == "" {
			if err != nil {
				return nil, err
			}

			continue
		}

		if !clauseInOrder(clauses, prev, name) {
			return nil, fmt.Errorf("%w: clause %s out of order", ErrSQLStageUnsupported, name)
		}

		if c, ok := clauses[prev]; ok {
			c.last = i - 1
			clauses[prev] = c
		}

		clauses[name] = sqlClause{kw: i, first: first, last: len(toks) - 1}
		prev = name
	}

	if err := checkClausesNotEmpty(clauses); err != nil {
		return nil, err
	}

	return clauses, nil
}

// planWith は、WITH の CTE ごとの部分と、本体を段階に分ける。本体の部分（腕）は、CTE の後に続ける。
// RECURSIVE と、SELECT・VALUES・TABLE で始まらない CTE（データを変えるもの）は分けない。
func planWith(sql, masked string, toks []sqlToken, ctes []string) (SQLStagePlan, error) {
	if len(toks) > 1 && toks[1].word == "RECURSIVE" {
		return SQLStagePlan{}, fmt.Errorf("%w: WITH RECURSIVE", ErrSQLStageUnsupported)
	}

	own := slices.Clone(ctes)

	keys := cteKeys(ctes)

	var parts []SQLPlanPart

	i := 1

	for {
		part, next, err := planCTE(sql, masked, toks, i, own)
		if err != nil {
			return SQLStagePlan{}, err
		}

		// 外の CTE と同じ名前を中の WITH で定めると、段階の SQL で 1 つの WITH にまとめられない。
		if keys[part.key] {
			return SQLStagePlan{}, fmt.Errorf("%w: WITH %s shadows a cte", ErrSQLStageUnsupported, part.name)
		}

		keys[part.key] = true
		parts = append(parts, part)
		own = append(own, masked[toks[i].start:toks[next-1].end])

		i = next
		if i < len(toks) && toks[i].kind == sqlTokenComma {
			i++

			continue
		}

		break
	}

	if i >= len(toks) {
		return SQLStagePlan{}, fmt.Errorf("%w: WITH without a body", ErrSQLStageUnsupported)
	}

	body, err := planQuery(sql, toks[i].start, toks[len(toks)-1].end, own)
	if err != nil {
		return SQLStagePlan{}, err
	}

	body.parts = append(parts, body.parts...)

	return body, nil
}

// wordMaterialized は、CTE の AS の後に書ける MATERIALIZED。
const wordMaterialized = "MATERIALIZED"

// planCTE は、字句 i から始まる CTE 1 つ（名前 [(列, …)] AS [NOT] [MATERIALIZED] (問い合わせ)）を部分にし、
// その後ろの字句の番号を返す。ctes は、この CTE より前に定めた CTE。
func planCTE(sql, masked string, toks []sqlToken, i int, ctes []string) (SQLPlanPart, int, error) {
	open, err := cteBody(toks, i)
	if err != nil {
		return SQLPlanPart{}, 0, err
	}

	closing := matchClose(toks, open)
	if closing >= len(toks) || closing == open+1 {
		return SQLPlanPart{}, 0, fmt.Errorf("%w: WITH", ErrSQLStageUnsupported)
	}

	if !startsQuery(toks, open+1) {
		return SQLPlanPart{}, 0, fmt.Errorf("%w: WITH %s is not a query", ErrSQLStageUnsupported, toks[open+1].word)
	}

	from, to := toks[open+1].start, toks[closing-1].end

	plan, err := planQuery(sql, from, to, ctes)
	if err != nil {
		return SQLPlanPart{}, 0, err
	}

	name := toks[i]

	// 名前が分からなければ、本体が読んだ行をこの CTE の行と照らせない。
	key := sourceName(masked, name)
	if key == "" {
		return SQLPlanPart{}, 0, fmt.Errorf("%w: WITH %s: the name may differ on the server",
			ErrSQLStageUnsupported, masked[name.start:name.end])
	}

	return SQLPlanPart{
		kind: SQLPartCTE, name: masked[name.start:name.end], key: key,
		lines: linesOf(sql, from, to), plan: plan,
		query: SQLStageSQL{sql: partQuery(sql, from, to, ctes)},
	}, closing + 1, nil
}

// partQuery は、sql の from から to までの部分を単独で流す SQL にする。ctes は前に定めた CTE。部分が WITH で始まれば、
// その WITH を「,」に替え、ctes と 1 つの WITH にまとめる。名前の重なりは planWith が先に断る。
func partQuery(sql string, from, to int, ctes []string) string {
	masked := maskSQL(sql, from, to)
	toks := lexSelect(masked)

	if len(ctes) == 0 || len(toks) == 0 || toks[0].word != wordWith {
		return withPrefix(ctes) + masked
	}

	w := toks[0]

	return withPrefix(ctes) + masked[:w.start] + "," + strings.Repeat(" ", w.end-w.start-1) + masked[w.end:]
}

// cteBody は、字句 i から始まる CTE の、問い合わせを囲む「(」の字句の番号を返す。
func cteBody(toks []sqlToken, i int) (int, error) {
	bad := fmt.Errorf("%w: WITH", ErrSQLStageUnsupported)
	if i >= len(toks) || !isName(toks[i]) {
		return 0, bad
	}

	j := i + 1
	if j < len(toks) && toks[j].kind == sqlTokenOpen {
		j = matchClose(toks, j) + 1
	}

	if j >= len(toks) || toks[j].word != "AS" {
		return 0, bad
	}

	j++
	for j < len(toks) && (toks[j].word == wordNot || toks[j].word == wordMaterialized) {
		j++
	}

	if j >= len(toks) || toks[j].kind != sqlTokenOpen {
		return 0, bad
	}

	return j, nil
}

// partCards は、合わせる段階に出す、腕ごとの最後の段階の行のカードを返す。行の状態は付けない。腕の行のどれが合わせた行に
// 残ったかは、UNION で重なる行のどれを残したかを見分けられないため。
func (s SQLStages) partCards(limit int) []SQLCard {
	var cards []SQLCard

	for k, p := range s.parts {
		if p.kind != SQLPartArm {
			continue
		}

		set := p.stages.lastSet()
		card := SQLCard{kind: SQLCardPart, source: k, columns: set.Columns(), total: len(set.rows)}

		for _, row := range set.rows[:min(len(set.rows), limit)] {
			card.rows = append(card.rows, SQLCardRow{values: row.Values(), state: SQLRowPlain})
		}

		cards = append(cards, card)
	}

	return cards
}
