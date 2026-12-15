package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// SQLValue は、段階の行の値 1 つ。NULL か、DB が文字にした値。
type SQLValue struct {
	text string
	null bool
}

// SQLValueText は、text の値を返す。
func SQLValueText(text string) SQLValue {
	return SQLValue{text: text}
}

// SQLValueNull は NULL の値を返す。
func SQLValueNull() SQLValue {
	return SQLValue{null: true}
}

// IsNull は NULL かを返す。
func (v SQLValue) IsNull() bool {
	return v.null
}

// Text は値の文字を返す。NULL なら空。
func (v SQLValue) Text() string {
	return v.text
}

// SQLQueryResult は、SQL を 1 つ流した結果。列の名前と、行ごとの値と、文が扱った行の数。
type SQLQueryResult struct {
	columns []string
	// types は列の順の型。DB の型を見分ける値（PostgreSQL では型の名前か OID）。等しいかを比べ、PostgreSQL の型の名前は
	// sameTextTypes で値の文字が変わらない組かも引く。分からなければ nil。
	types []string
	rows  [][]SQLValue
	// affected は、文が扱った行の数（PostgreSQL のコマンドタグの行の数）。RETURNING の無い UPDATE・DELETE では、
	// 書き換えた・消した行の数で、返した行の数とは違う。SHOW・EXPLAIN はコマンドタグに数が無く、行を返しても 0。
	affected int64
}

// maxSQLQueryAffected は、SQL の結果の、文が扱った行の数の上限。
const maxSQLQueryAffected = 2147483647

// NewSQLQueryResult は、行の値の数が列の数と同じかを確かめて SQLQueryResult を作る。文が扱った行の数は、返した行の数にする。
func NewSQLQueryResult(columns []string, rows [][]SQLValue) (SQLQueryResult, error) {
	return NewSQLCommandResult(columns, rows, int64(len(rows)))
}

// NewSQLCommandResult は、NewSQLQueryResult と同じく確かめ、文が扱った行の数を affected にした SQLQueryResult を作る。
// affected は 0 から maxSQLQueryAffected まで。
func NewSQLCommandResult(columns []string, rows [][]SQLValue, affected int64) (SQLQueryResult, error) {
	return NewSQLTypedResult(columns, nil, rows, affected)
}

// NewSQLTypedResult は、NewSQLCommandResult と同じく確かめ、列の型 types も持つ SQLQueryResult を作る。
// types は nil（分からない）か、列と同じ数。
func NewSQLTypedResult(columns, types []string, rows [][]SQLValue, affected int64) (SQLQueryResult, error) {
	if types != nil && len(types) != len(columns) {
		return SQLQueryResult{}, fmt.Errorf("%w: %d types for %d columns",
			ErrSQLQueryResultWidth, len(types), len(columns))
	}

	for i, r := range rows {
		if len(r) != len(columns) {
			return SQLQueryResult{}, fmt.Errorf("%w: row %d has %d values for %d columns",
				ErrSQLQueryResultWidth, i+1, len(r), len(columns))
		}
	}

	if affected < 0 || affected > maxSQLQueryAffected {
		return SQLQueryResult{}, fmt.Errorf("%w: %d", ErrSQLQueryResultAffected, affected)
	}

	out := make([][]SQLValue, 0, len(rows))
	for _, r := range rows {
		out = append(out, slices.Clone(r))
	}

	return SQLQueryResult{
		columns: slices.Clone(columns), types: slices.Clone(types), rows: out, affected: affected,
	}, nil
}

// Columns は列の名前を返す。
func (r SQLQueryResult) Columns() []string {
	return slices.Clone(r.columns)
}

// Rows は行ごとの値を返す。
func (r SQLQueryResult) Rows() [][]SQLValue {
	out := make([][]SQLValue, 0, len(r.rows))
	for _, row := range r.rows {
		out = append(out, slices.Clone(row))
	}

	return out
}

// SQLColumn は、段階の行の列 1 つ。
type SQLColumn struct {
	source int
	name   string
}

// Source は、列を持つ FROM の項目の番号（SQLStages.Sources の順）を返す。SELECT の列なら -1。
func (c SQLColumn) Source() int {
	return c.source
}

// Name は列の名前を返す。
func (c SQLColumn) Name() string {
	return c.name
}

// SQLStageRow は、段階の行 1 つ。
type SQLStageRow struct {
	values []SQLValue
	// sourceRows は、FROM の項目ごとに、この行の元になった読む段階の行の番号。無ければ -1。SELECT の列の行では nil。
	sourceRows []int
	// unknown は、FROM の項目ごとに、行があるか、どの行かを見分けられず、sourceRows を -1 にしたもの。
	unknown []bool
}

// Values は、列の順の値を返す。
func (r SQLStageRow) Values() []SQLValue {
	return slices.Clone(r.values)
}

// SourceRows は、FROM の項目ごと（SQLStages.Sources の順）に、この行の元になった読む段階の行の番号を返す。
// 番号は、読む段階のその項目の行の集まりの中の番号。外部結合で相手が無い・LATERAL で読む段階に無いものは -1。
// 関数の項目で値が全部 NULL のものは、外部結合で相手が無い側と見分けられないので -1。
// まとめた後の行など、SELECT の列の行では nil。
func (r SQLStageRow) SourceRows() []int {
	return slices.Clone(r.sourceRows)
}

// SQLRowSet は、段階に出る行の集まり 1 つ（画面の箱 1 つ）。
type SQLRowSet struct {
	// source は、読む段階で読んだ FROM の項目の番号。ほかの段階では -1。
	source  int
	columns []SQLColumn
	rows    []SQLStageRow
}

// Source は、読む段階なら読んだ FROM の項目の番号を、ほかの段階なら -1 を返す。
func (s SQLRowSet) Source() int {
	return s.source
}

// Columns は列を返す。
func (s SQLRowSet) Columns() []SQLColumn {
	return slices.Clone(s.columns)
}

// Rows は行を返す。
func (s SQLRowSet) Rows() []SQLStageRow {
	return slices.Clone(s.rows)
}

// SQLDropKind は、行が段階で外れた理由の種類。
type SQLDropKind string

const (
	// SQLDropNoPartner は、結合の相手が無いこと。LEFT JOIN の ON に足した条件で外れたものも含む。
	SQLDropNoPartner SQLDropKind = "no-partner"
	// SQLDropCondition は、WHERE の条件に合わないこと。
	SQLDropCondition SQLDropKind = "condition"
	// SQLDropHaving は、HAVING の条件に合わないこと。
	SQLDropHaving SQLDropKind = "having"
	// SQLDropOutsideLimit は、LIMIT・OFFSET の件数の外であること。
	SQLDropOutsideLimit SQLDropKind = "outside-limit"
)

// SQLDroppedRow は、段階で外れた行 1 つ。行は前の段階のもので、どの段階のどの集まりの何番目かで指す。
type SQLDroppedRow struct {
	stage  int
	set    int
	row    int
	kind   SQLDropKind
	clause string
}

// Stage は、外れた行がある段階の番号（0 から）を返す。
func (d SQLDroppedRow) Stage() int {
	return d.stage
}

// Set は、外れた行がある行の集まりの番号を返す。
func (d SQLDroppedRow) Set() int {
	return d.set
}

// Row は、外れた行の、行の集まりの中の番号を返す。
func (d SQLDroppedRow) Row() int {
	return d.row
}

// Kind は外れた理由の種類を返す。
func (d SQLDroppedRow) Kind() SQLDropKind {
	return d.kind
}

// Clause は、外れた理由の句（条件の式・結合の句）を、SQL に書いたとおりに返す。
func (d SQLDroppedRow) Clause() string {
	return d.clause
}

// SQLStage は、流した段階 1 つ。
type SQLStage struct {
	kind    SQLStageKind
	clause  string
	joined  int
	sets    []SQLRowSet
	dropped []SQLDroppedRow
	lines   SQLLines
	columns []SQLColumn
	order   SQLOrder
	ordered bool
}

// Lines は、段階の句が SQL の何行目から何行目にあるかを返す。読む段階では FROM の句、分けないものでは SQL 全体。
func (s SQLStage) Lines() SQLLines {
	return s.lines
}

// Uses は、条件の段階で、条件が別名（無ければ表の名前）を付けて使う FROM の項目の番号を返す。
// ほかの段階と、条件に副問い合わせがあって見分けられないときは空。別名を付けずに使う列は数えない。
func (s SQLStage) Uses() []int {
	if s.kind != SQLStageFilter {
		return nil
	}

	return sourcesOf(s.columns)
}

// Order は、並べて絞る段階の並べ方と件数を返す。ほかの段階と、NULLS などがあって読めないときは false。
func (s SQLStage) Order() (SQLOrder, bool) {
	return s.order, s.ordered
}

// Kind は段階の種類を返す。
func (s SQLStage) Kind() SQLStageKind {
	return s.kind
}

// Clause は段階の句を、SQL に書いたとおりに返す。読む段階では空、結合では JOIN の句、条件では条件の式、
// まとめるでは GROUP BY の式、列を選ぶでは SELECT の列、並べて絞るでは ORDER BY から後ろ、分けないものでは SQL。
func (s SQLStage) Clause() string {
	return s.clause
}

// Joined は、結合の段階で付けた FROM の項目の番号（Sources の順）を返す。ほかの段階では -1。
func (s SQLStage) Joined() int {
	return s.joined
}

// Sets は、段階に出る行の集まりを返す。読む段階は FROM の項目ごと（LATERAL を除く）、ほかは 1 つ。
func (s SQLStage) Sets() []SQLRowSet {
	return slices.Clone(s.sets)
}

// Dropped は、この段階で外れた前の段階の行を返す。
func (s SQLStage) Dropped() []SQLDroppedRow {
	return slices.Clone(s.dropped)
}

// SQLStages は、SELECT の段階ごとの行。
type SQLStages struct {
	sources []SQLSource
	stages  []SQLStage
	unsplit error
	// types は、段階を照らした SQL の結果（CollectSQLStages の original）の列の型。分からなければ nil。
	types []string
	// parts は、本体の前に段階に分けた CTE と腕。
	parts []SQLStagePart
	// inner は、CTE か腕（部分）の段階であること。部分の最後の段階の行は SQL の結果ではないので、結果のカードにしない。
	inner bool
	// uncounted は、段階に分けなかった文の結果の行が、行数として出せないこと。UPDATE・DELETE では結果の行が書き換えた・
	// 消した行ではなく、行を返さない文（RETURNING の無い INSERT・MERGE など）では行が無いのは返さないからである。
	uncounted bool
}

// Sources は FROM の項目を返す。分けなかったら空。
func (s SQLStages) Sources() []SQLSource {
	return slices.Clone(s.sources)
}

// Stages は段階を、処理する順に返す。
func (s SQLStages) Stages() []SQLStage {
	return slices.Clone(s.stages)
}

// Unsplit は、段階に分けなかった理由を返す。分けたら nil。
func (s SQLStages) Unsplit() error {
	return s.unsplit
}

// ResultRowCount は、最後の段階の行の数（SQL の結果の行数）を返す。UPDATE・DELETE を段階に分けたものでは、
// 書き換えた・消した行の数。段階に分けなかった UPDATE・DELETE と、行を返さない文（RETURNING の無い INSERT・MERGE など）は
// false。
func (s SQLStages) ResultRowCount() (int, bool) {
	if s.uncounted {
		return 0, false
	}

	if len(s.stages) == 0 || len(s.stages[len(s.stages)-1].sets) == 0 {
		return 0, true
	}

	return len(s.stages[len(s.stages)-1].sets[0].rows), true
}

// WholeSQLStages は、段階に分けず、元の SQL の結果を 1 段階にしたものを返す。reason は分けなかった理由。
// 種類を見分けられない文（INSERT・MERGE・SHOW など）は、結果に列が無ければ行を返さない文とみなし、行数を出さない。
// 列の無い SELECT（SELECT FROM t）は行を返すので数える。
func WholeSQLStages(sql string, original SQLQueryResult, reason error) SQLStages {
	kind := sqlStatementOf(sql)

	return SQLStages{
		stages: []SQLStage{{
			kind:   SQLStageWhole,
			clause: strings.TrimSpace(sql),
			joined: -1,
			sets:   []SQLRowSet{shapedSet(original)},
			lines:  trimmedLines(sql),
		}},
		unsplit: reason,
		uncounted: kind == SQLStatementUpdate || kind == SQLStatementDelete ||
			kind == SQLStatementOther && len(original.columns) == 0,
	}
}

// CollectSQLStages は、plan の段階の SQL を流した結果 results（段階ごと、SQL ごと）から、段階ごとの行と外れた行を集める。
// original は元の SQL の結果。plan が分けなかったものなら、original を 1 段階にする。
// 最後の段階が original と違うか、条件・HAVING・LIMIT の段階の行が前の段階の行に含まれないか、
// 並べ替えの段階の LIMIT・OFFSET の前の行が前の段階の行と同じでないか、結合の結果の同じ値の行が読む段階の行の組の数より
// 多ければ、分け方を誤ったとみなして ErrSQLStageMismatch を返す。
// UPDATE・DELETE の元の文は行を返さないので、書き換えた・消した行の数を original が扱った行の数と比べ、行を前の段階と
// 照らし合わせる（changedRows）。段階の SQL を流し直すたびに結果が変わる文（nextval を呼ぶ条件など）は、数が合わなくなる。
func CollectSQLStages(plan SQLStagePlan, original SQLQueryResult, results [][]SQLQueryResult) (SQLStages, error) {
	if !plan.Split() {
		return WholeSQLStages(plan.sql, original, plan.Unsplit()), nil
	}

	if len(results) != len(plan.stages) {
		return SQLStages{}, fmt.Errorf(
			"%w: %d results for %d stages",
			ErrSQLStageMismatch,
			len(results),
			len(plan.stages),
		)
	}

	c := collector{plan: plan}

	for i, ps := range plan.stages {
		add := c.add

		switch {
		case (ps.kind == SQLStageUpdate || ps.kind == SQLStageDelete) && plan.dialect == DialectMySQL:
			add = c.addMySQLChange
		case ps.kind == SQLStageUpdate || ps.kind == SQLStageDelete:
			add = c.addChange
		}

		if err := add(i, ps, results[i]); err != nil {
			return SQLStages{}, err
		}
	}

	last := c.stages[len(c.stages)-1].sets[0]

	if plan.statement == SQLStatementSelect {
		if err := sameResult(last, original, plan.ordered); err != nil {
			return SQLStages{}, err
		}
	} else if n := int64(len(last.rows)); n != original.affected {
		return SQLStages{}, fmt.Errorf("%w: %d rows changed, but the sql changed %d", ErrSQLStageMismatch, n,
			original.affected)
	}

	return SQLStages{sources: slices.Clone(plan.sources), stages: c.stages, types: slices.Clone(original.types)}, nil
}

// collector は、段階を 1 つずつ集める。
type collector struct {
	plan   SQLStagePlan
	stages []SQLStage
	// readRows は、FROM の項目ごとに、読む段階の行の値から、その値の行の番号を出てくる順に引く。
	readRows map[int]map[string][]int
}

func (c *collector) add(i int, ps SQLPlannedStage, results []SQLQueryResult) error {
	if len(results) != len(ps.queries) {
		return fmt.Errorf("%w: stage %d has %d results for %d queries",
			ErrSQLStageMismatch, i+1, len(results), len(ps.queries))
	}

	stage := SQLStage{
		kind: ps.kind, clause: ps.clause, joined: ps.joined,
		lines: ps.lines, columns: ps.columns, order: ps.order, ordered: ps.ordered,
	}

	for j, q := range ps.queries {
		set, err := c.rowSet(ps.kind, q, results[j])
		if err != nil {
			return fmt.Errorf("stage %d: %w", i+1, err)
		}

		stage.sets = append(stage.sets, set)
	}

	if ps.kind == SQLStageRead {
		c.indexReadRows(stage)
	}

	if ps.kind == SQLStageOrder && c.onlyValuesReordered(i, stage) {
		stage.sets = stage.sets[len(stage.sets)-1:]
		c.stages = append(c.stages, stage)

		return nil
	}

	if ps.kind == SQLStageOrder {
		unlimited := len(stage.sets) > 1 || !c.plan.limited
		if unlimited && !sameRows(stage.sets[0], c.stages[i-1].sets[0]) {
			return fmt.Errorf("stage %d: %w: the order stage changes the rows of the previous stage",
				i+1, ErrSQLStageMismatch)
		}

		stage.sets = stage.sets[len(stage.sets)-1:]
	}

	dropped, err := c.drops(i, ps, stage)
	if err != nil {
		return fmt.Errorf("stage %d: %w", i+1, err)
	}

	stage.dropped = dropped
	c.stages = append(c.stages, stage)

	return nil
}

func (c *collector) onlyValuesReordered(i int, stage SQLStage) bool {
	prev := c.stages[i-1].sets[0]
	cur := stage.sets[0]

	return c.plan.groupsKept && !c.plan.limited && len(cur.rows) == len(prev.rows) && !sameRows(cur, prev)
}

func (c *collector) indexReadRows(stage SQLStage) {
	c.readRows = map[int]map[string][]int{}

	for _, set := range stage.sets {
		keys := map[string][]int{}

		for r, row := range set.rows {
			key := valuesKey(row.values)
			keys[key] = append(keys[key], r)
		}

		c.readRows[set.source] = keys
	}
}

// rowSet は、SQL 1 つの結果を行の集まりにする。FROM の項目の列なら、区切りの列で項目ごとに分ける。
func (c *collector) rowSet(kind SQLStageKind, q SQLStageSQL, res SQLQueryResult) (SQLRowSet, error) {
	if len(q.sources) == 0 {
		return shapedSet(res), nil
	}

	set := SQLRowSet{source: -1}
	if kind == SQLStageRead {
		set.source = q.sources[0]
	}

	keep := make([]int, 0, len(res.columns))
	marks := make([]int, 0, len(q.sources))
	p := 0

	for i, name := range res.columns {
		switch {
		case p >= len(q.sources):
			return SQLRowSet{}, fmt.Errorf("%w: column %s after the last source", ErrSQLStageMismatch, name)
		case name == sqlPartEnd:
			marks = append(marks, i)
			p++
		default:
			set.columns = append(set.columns, SQLColumn{source: q.sources[p], name: name})
			keep = append(keep, i)
		}
	}

	if p != len(q.sources) {
		return SQLRowSet{}, fmt.Errorf("%w: %d sources, %d separators", ErrSQLStageMismatch, len(q.sources), p)
	}

	seen := map[string]int{}

	for r, values := range res.rows {
		row := SQLStageRow{values: make([]SQLValue, 0, len(keep))}
		for _, i := range keep {
			row.values = append(row.values, values[i])
		}

		set.rows = append(set.rows, row)
		key := valuesKey(values)

		present := make([]bool, 0, len(marks))
		for _, m := range marks {
			present = append(present, len(c.plan.sources) == 1 || c.plan.dialect == DialectMySQL || !values[m].null)
		}

		refs, unknown, err := c.sourceRows(set, q.sources, present, r, seen[key])
		if err != nil {
			return SQLRowSet{}, err
		}

		set.rows[r].sourceRows, set.rows[r].unknown = refs, unknown
		seen[key]++
	}

	return set, nil
}

// sourceRows は、行 r の、FROM の項目ごとの読む段階の行の番号と、見分けられなかった項目を返す。present は、
// sources の項目ごとに、区切りの列が行があると言うか。nth は、この集まりで r より前に出た、区切りの列も含めて
// 全く同じ値の行の数。
// 読む段階に同じ値の行が 2 つ以上あれば、nth を項目ごとの候補の数で桁に分け、同じ値の行ごとに別の組を指す
// （候補が 2 つずつなら、4 つの行が 4 つの組を指す）。
// 関数の項目は、値が 1 つで NULL なら行全体も NULL になり、NULL で埋めた側と見分けられないので、見分けられないとする。
func (c *collector) sourceRows(set SQLRowSet, sources []int, present []bool, r, nth int) ([]int, []bool, error) {
	out := make([]int, len(c.plan.sources))
	unknown := make([]bool, len(out))
	loose := false

	for src := range out {
		p := slices.Index(sources, src)
		rows := c.readRows[src][valuesKey(set.part(r, src))]

		switch {
		case p < 0:
			out[src] = -1
		case set.source == src:
			out[src] = r
			nth = 0
		case !present[p]:
			out[src] = -1
			unknown[src] = isFunction(c.plan.sources[src])
			loose = true

		// MySQL は区切りの列で行があるかを示せないので（selectSQL.sourceColumns）、外部結合で NULL で埋めうる項目の値が
		// 全部 NULL なら、NULL で埋めた側か、全部の列が NULL の行か見分けられない。
		case len(rows) == 0,
			c.plan.dialect == DialectMySQL && c.plan.sources[src].nullable && allNull(set.part(r, src)):
			out[src] = -1
			unknown[src] = true
			loose = true

		default:
			out[src] = rows[nth%len(rows)]
			nth /= len(rows)
		}
	}

	if nth > 0 && !loose {
		return nil, nil, fmt.Errorf("%w: more identical rows than combinations of the rows read", ErrSQLStageMismatch)
	}

	return out, unknown, nil
}

// missing は、行に FROM の項目 src の行が無い（外部結合で NULL で埋めた側）と分かっているかを返す。
func (r SQLStageRow) missing(src int) bool {
	return r.sourceRows[src] < 0 && !r.unknown[src]
}

func (c *collector) drops(i int, ps SQLPlannedStage, stage SQLStage) ([]SQLDroppedRow, error) {
	switch ps.kind {
	case SQLStageJoin:
		return c.joinDrops(i, ps, stage.sets[0]), nil
	case SQLStageFilter:
		return c.subsetDrops(i, stage.sets[0], SQLDropCondition, ps.clause)
	case SQLStageHaving:
		return c.subsetDrops(i, stage.sets[0], SQLDropHaving, ps.clause)
	case SQLStageOrder:
		return c.subsetDrops(i, stage.sets[0], SQLDropOutsideLimit, ps.clause)
	case SQLStageRead, SQLStageGroup, SQLStageSelect, SQLStageWhole, SQLStageUpdate, SQLStageDelete, SQLStageCombine:
		return nil, nil
	}

	return nil, nil
}

// joinDrops は、結合 i で付けた項目 k の相手が無く外れた行を返す。
// 左は前の段階の行のうち、項目 0〜k-1 の値がどの行にも残らないもの。右は項目 k の読む段階の行のうち、どの行にも残らないもの。
// 外部結合で NULL で埋めた側の値は、残った値に数えない。
func (c *collector) joinDrops(i int, ps SQLPlannedStage, joined SQLRowSet) []SQLDroppedRow {
	k := ps.joined
	leftKeys := map[string]bool{}
	rightKeys := map[string]bool{}

	for r, row := range joined.rows {
		if !allMissing(row, k) {
			leftKeys[joined.key(r, k)] = true
		}

		if !row.missing(k) {
			rightKeys[valuesKey(joined.part(r, k))] = true
		}
	}

	prev := c.stages[i-1]
	prevSet := 0

	if prev.kind == SQLStageRead {
		prevSet = readSetOf(prev, 0)
	}

	reason := SQLDroppedRow{kind: SQLDropNoPartner, clause: ps.clause}
	left := reason
	left.stage, left.set = i-1, prevSet
	right := reason
	right.stage, right.set = 0, readSetOf(c.stages[0], k)

	dropped := unmatched(prev, left, k, leftKeys)

	return append(dropped, unmatched(c.stages[0], right, k+1, rightKeys)...)
}

// unmatched は、drop が指す集まり（stage の drop.set）の行のうち、FROM の項目 before-1 までの値が kept に無いものを、
// drop の理由で返す。値が全部 NULL で、読む段階の行を指さないもの（外部結合で相手が無い側と見分けられないもの）は外さない。
// drop.set が -1 なら何も返さない。
// 全く同じ値の行は、結合でそろって残るかそろって外れるので、値で比べる。
func unmatched(stage SQLStage, drop SQLDroppedRow, before int, kept map[string]bool) []SQLDroppedRow {
	if drop.set < 0 {
		return nil
	}

	var out []SQLDroppedRow

	rows := stage.sets[drop.set]
	for r := range rows.rows {
		part := rows.partsBefore(r, before)
		if kept[valuesKey(part)] || allNull(part) && !pointsToRead(rows.rows[r], before) {
			continue
		}

		d := drop
		d.row = r
		out = append(out, d)
	}

	return out
}

// allMissing は、行に FROM の項目 0 から before-1 までのどの行も無いと分かっているかを返す（RIGHT JOIN で相手が無い行）。
func allMissing(row SQLStageRow, before int) bool {
	for src := range before {
		if !row.missing(src) {
			return false
		}
	}

	return true
}

func pointsToRead(row SQLStageRow, before int) bool {
	return slices.ContainsFunc(row.sourceRows[:min(before, len(row.sourceRows))], func(r int) bool { return r >= 0 })
}

// readSetOf は、読む段階 read の、FROM の項目 source を読んだ集まりの番号を返す。無ければ -1。
func readSetOf(read SQLStage, source int) int {
	return slices.IndexFunc(read.sets, func(s SQLRowSet) bool { return s.source == source })
}

// subsetDrops は、前の段階の行のうち、この段階に残らないものを返す。同じ値の行は数で比べる。
// この段階に、前の段階に無い行があれば、分け方を誤ったとみなして ErrSQLStageMismatch を返す。
func (c *collector) subsetDrops(i int, set SQLRowSet, kind SQLDropKind, clause string) ([]SQLDroppedRow, error) {
	left := map[string]int{}
	for r := range set.rows {
		left[valuesKey(set.rows[r].values)]++
	}

	var dropped []SQLDroppedRow

	prev := c.stages[i-1].sets[0]

	for r, row := range prev.rows {
		key := valuesKey(row.values)
		if left[key] > 0 {
			left[key]--

			continue
		}

		dropped = append(dropped, SQLDroppedRow{stage: i - 1, set: 0, row: r, kind: kind, clause: clause})
	}

	for _, n := range left {
		if n > 0 {
			return nil, fmt.Errorf("%w: rows that the previous stage does not have", ErrSQLStageMismatch)
		}
	}

	return dropped, nil
}

// part は、行 r の、FROM の項目 src の列の値を返す。
func (s SQLRowSet) part(r, src int) []SQLValue {
	var out []SQLValue

	for i, col := range s.columns {
		if col.source == src {
			out = append(out, s.rows[r].values[i])
		}
	}

	return out
}

// partsBefore は、行 r の、FROM の項目 0 から before-1 までの列の値を返す。
func (s SQLRowSet) partsBefore(r, before int) []SQLValue {
	var out []SQLValue

	for i, col := range s.columns {
		if col.source < before {
			out = append(out, s.rows[r].values[i])
		}
	}

	return out
}

// key は、行 r の、FROM の項目 0 から before-1 までの値を比べるための文字列を返す。
func (s SQLRowSet) key(r, before int) string {
	return valuesKey(s.partsBefore(r, before))
}

func shapedSet(res SQLQueryResult) SQLRowSet {
	set := SQLRowSet{source: -1}

	for _, name := range res.columns {
		set.columns = append(set.columns, SQLColumn{source: -1, name: name})
	}

	for _, values := range res.rows {
		set.rows = append(set.rows, SQLStageRow{values: slices.Clone(values)})
	}

	return set
}

func sameRows(a, b SQLRowSet) bool {
	keys := func(s SQLRowSet) []string {
		out := make([]string, 0, len(s.rows))
		for _, r := range s.rows {
			out = append(out, valuesKey(r.values))
		}

		slices.Sort(out)

		return out
	}

	return slices.Equal(keys(a), keys(b))
}

// sameResult は、最後の段階の行が、元の SQL の結果と同じかを確かめる。ORDER BY があれば順番も比べる。
func sameResult(last SQLRowSet, original SQLQueryResult, ordered bool) error {
	names := make([]string, 0, len(last.columns))
	for _, col := range last.columns {
		names = append(names, col.name)
	}

	got := make([]string, 0, len(last.rows))
	for _, r := range last.rows {
		got = append(got, valuesKey(r.values))
	}

	want := make([]string, 0, len(original.rows))
	for _, r := range original.rows {
		want = append(want, valuesKey(r))
	}

	if !ordered {
		slices.Sort(got)
		slices.Sort(want)
	}

	if !slices.Equal(names, original.columns) || !slices.Equal(got, want) {
		return fmt.Errorf("%w: the last stage differs from the result of the sql", ErrSQLStageMismatch)
	}

	return nil
}

// valuesKey は、値の並びを比べるための文字列を返す。NULL と文字の値を分け、区切りを長さで表す。
func valuesKey(values []SQLValue) string {
	var b strings.Builder

	for _, v := range values {
		if v.null {
			b.WriteString("N;")

			continue
		}

		b.WriteString(strconv.Itoa(len(v.text)) + ":" + v.text + ";")
	}

	return b.String()
}

func allNull(values []SQLValue) bool {
	return !slices.ContainsFunc(values, func(v SQLValue) bool { return !v.null })
}
