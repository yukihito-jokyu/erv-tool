package domain

import (
	"fmt"
	"slices"
	"strings"
)

// SQLStageKind は、SELECT を SQL が処理する順に分けた段階の種類。
type SQLStageKind string

const (
	// SQLStageRead は、FROM と JOIN に書いた表などを、それぞれ読む段階。
	SQLStageRead SQLStageKind = "read"
	// SQLStageJoin は、JOIN（カンマ区切りを含む）1 つを付ける段階。
	SQLStageJoin SQLStageKind = "join"
	// SQLStageFilter は、WHERE をトップレベルの AND で分けた条件 1 つを足す段階。
	SQLStageFilter SQLStageKind = "filter"
	// SQLStageGroup は、GROUP BY でまとめる段階。
	SQLStageGroup SQLStageKind = "group"
	// SQLStageHaving は、HAVING でまとまりを絞る段階。
	SQLStageHaving SQLStageKind = "having"
	// SQLStageSelect は、GROUP BY が無いときに、列を選ぶ段階。
	SQLStageSelect SQLStageKind = "select"
	// SQLStageOrder は、ORDER BY・LIMIT・OFFSET で並べて絞る段階。
	SQLStageOrder SQLStageKind = "order"
	// SQLStageWhole は、段階に分けずに、SQL を 1 段階で流したもの。
	SQLStageWhole SQLStageKind = "whole"
)

// sqlPartEnd は、段階の SQL で、FROM の項目 1 つの列の後ろに置く区切りの列の名前。
// 段階の行の列を、どの項目の列かに分けるのに使う。
const sqlPartEnd = "erv:end"

// SQLSource は、FROM と JOIN に書いたもの 1 つ（表・副問い合わせ・関数など）。
type SQLSource struct {
	relation string
	alias    string
	ref      string
	refName  string
	lateral  bool
	// nullable は、外部結合で NULL で埋めうる項目か。LEFT JOIN の右と、RIGHT JOIN より前の項目。
	nullable bool
	columns  []string
	// schema は、別名の無い表を schema.table と書いたときのスキーマ名。3 つつないだ列の名前（schema.table.列）と照らす。
	// スキーマを書かない表と、3 つ以上つないだ表の名前では空。
	schema string
	// body は、関数の引数か副問い合わせを囲む括弧の字句の番号。表なら -1。
	body [2]int
	// table は、スキーマを付けない名前 1 つの表の、PostgreSQL が引く名前。CTE の名前と照らす。ほかの項目では空。
	table string
	// unknownTable は、スキーマを付けない名前 1 つの表だが、PostgreSQL が引く名前が分からない（sourceName が空）か。
	unknownTable bool
}

// Relation は書いたもの（customers・(SELECT ...)・generate_series(1, 3) など）を返す。
func (s SQLSource) Relation() string {
	return s.relation
}

// Alias は別名を返す。無ければ空。
func (s SQLSource) Alias() string {
	return s.alias
}

// Lateral は LATERAL かを返す。LATERAL のものは単独で読めないので、読む段階に出ない。
func (s SQLSource) Lateral() bool {
	return s.lateral
}

// SQLStageSQL は、段階の行を取るために流す SQL 1 つ。
type SQLStageSQL struct {
	sql    string
	params []SQLParam
	// sources は、行が持つ FROM の項目の番号を、列の順に並べたもの。空なら、行は SELECT の列そのもの。
	sources []int
	// then は、sql の後に同じ savepoint の中で流す SQL（パラメータは無い）。無ければ空。
	then string
}

// Then は、SQL の後に、その変更を戻す前に流す SQL を返す。無ければ空。
func (q SQLStageSQL) Then() string {
	return q.then
}

// SQL は流す SQL を返す。$n は、この SQL で使うものだけを $1 から振り直してある。
func (q SQLStageSQL) SQL() string {
	return q.sql
}

// Params は、振り直した $1 から順の値を返す。
func (q SQLStageSQL) Params() []SQLParam {
	return slices.Clone(q.params)
}

// SQLPlannedStage は、流す前の段階 1 つ。
type SQLPlannedStage struct {
	kind   SQLStageKind
	clause string
	// joined は、結合の段階で付けた項目の番号。ほかの段階では -1。
	joined  int
	queries []SQLStageSQL
	// lines は、句が SQL の何行目にあるか。uses は、条件の段階で条件が使う FROM の項目の番号。
	// order は並べて絞る段階の並べ方と件数で、ordered はそれを読めたか。
	lines   SQLLines
	columns []SQLColumn
	order   SQLOrder
	ordered bool
}

// Kind は段階の種類を返す。
func (s SQLPlannedStage) Kind() SQLStageKind {
	return s.kind
}

// Clause は段階の句を、SQL に書いたとおりに返す（SQLStage.Clause と同じ）。
func (s SQLPlannedStage) Clause() string {
	return s.clause
}

// Queries は、段階の行を取るために流す SQL を返す。読む段階は項目ごとに 1 つ、ほかは 1 つ、分けないものは 0。
// ただし、ORDER BY と LIMIT・OFFSET のある並べて絞る段階は、LIMIT・OFFSET の前までの SQL を先に置いた 2 つ。
func (s SQLPlannedStage) Queries() []SQLStageSQL {
	return slices.Clone(s.queries)
}

// SQLStagePlan は、SELECT を段階に分けたもの。
type SQLStagePlan struct {
	sql     string
	sources []SQLSource
	stages  []SQLPlannedStage
	// ordered は ORDER BY があるか。limited は LIMIT か OFFSET があるか。
	ordered bool
	limited bool
	// groupsKept は、ORDER BY を付けても、列を選ぶ前の行の組が変わらないか。
	// 変わるのは、行の順で決まる集約（string_agg・sum(float8) など）の値だけ。HAVING・DISTINCT があると、
	// その値で残るまとまりや、まとまりと行の対応が変わりうる。
	groupsKept bool
	statement  SQLStatementKind
	// unsplit は、段階に分けなかった理由。分けたら nil。
	unsplit error
	// dialect は、段階の SQL を流す DB の種類。分けなかったら空。
	dialect Dialect
	// parts は、本体の前に段階に分ける CTE と腕。setOps は、腕の間の集合演算（UNION・INTERSECT ALL など）を書いた順に持つ。
	parts  []SQLPlanPart
	setOps []string
}

// Stages は段階を返す。
func (p SQLStagePlan) Stages() []SQLPlannedStage {
	return slices.Clone(p.stages)
}

// Unsplit は、段階に分けなかった理由を返す。分けたら nil。
func (p SQLStagePlan) Unsplit() error {
	return p.unsplit
}

// Split は、段階に分けたかを返す。
func (p SQLStagePlan) Split() bool {
	return p.unsplit == nil
}

// PlanSQLStages は、SELECT を、SQL が処理する順の段階に分ける。
// 読む → 結合（JOIN 1 つごと）→ 条件（WHERE のトップレベルの AND 1 つごと）→ まとめる（GROUP BY・HAVING）か列を選ぶ
// → 並べて絞る（ORDER BY・LIMIT・OFFSET）の順にする。分けられない形は、理由を付けて 1 段階にする。
// params は SQL の $1 から順の値で、段階の SQL には、その SQL で使うものだけを振り直して渡す。
// mode は、MySQL の SQL を流す接続の sql_mode。PostgreSQL では使わない。
func PlanSQLStages(dialect Dialect, mode SQLMode, sql string, params []SQLParam) SQLStagePlan {
	var (
		plan SQLStagePlan
		err  error
	)

	switch dialect {
	case DialectPostgres:
		plan, err = planStatement(sql, lexSelect(sql), DialectPostgres)
		if err == nil {
			renumberPlan(&plan, params)
		}

	case DialectMySQL:
		plan, err = planMySQL(sql, params, mode)
	default:
		err = fmt.Errorf("%w: dialect %s", ErrSQLStageUnsupported, dialect)
	}

	if err != nil {
		return wholePlan(sql, err)
	}

	return plan
}

func wholePlan(sql string, reason error) SQLStagePlan {
	return SQLStagePlan{
		sql: sql,
		stages: []SQLPlannedStage{{
			kind: SQLStageWhole, clause: strings.TrimSpace(sql), joined: -1, lines: trimmedLines(sql),
		}},
		statement: sqlStatementOf(sql),
		unsplit:   reason,
	}
}

// sqlClause は、SELECT のトップレベルの句 1 つ。kw は句の語の字句、first と last は句の中身（BY の後）の最初と最後の字句。
type sqlClause struct {
	kw    int
	first int
	last  int
}

// selectSQL は、字句に分けた SELECT 1 つ。dialect は、段階の SQL を書く DB の種類。
type selectSQL struct {
	sql     string
	toks    []sqlToken
	clauses map[string]sqlClause
	dialect Dialect
	scopes  sqlScopes
}

func (s selectSQL) text(first, last int) string {
	return s.sql[s.toks[first].start:s.toks[last].end]
}

// upTo は、SQL の始まりから、句 name の終わりまでを返す。
func (s selectSQL) upTo(name string) string {
	return s.sql[:s.toks[s.clauses[name].last].end]
}

func (s selectSQL) has(name string) bool {
	_, ok := s.clauses[name]

	return ok
}

// lexSelect は、SELECT を字句に分け、最後の「;」を落とす。名前の「.」の直後の語（c.left・x.limit）は列などの名前で、
// 結合や句の語ではないので、語として読まない。
func lexSelect(sql string) []sqlToken {
	toks := lexPostgres(sql)
	for len(toks) > 0 && toks[len(toks)-1].kind == sqlTokenSemicolon {
		toks = toks[:len(toks)-1]
	}

	for i := 2; i < len(toks); i++ {
		if toks[i-1].kind == sqlTokenDot && qualifies(sql, toks[i-2]) {
			toks[i].word = ""
		}
	}

	return toks
}

func qualifies(sql string, t sqlToken) bool {
	switch t.kind {
	case sqlTokenQuoted, sqlTokenUnicodeQuoted, sqlTokenClose:
		return true
	case sqlTokenWord:
		return !isDigitByte(sql[t.start])
	default:
		return false
	}
}

// planStatement は、字句に分けた SQL toks を段階に分ける。段階の SQL のパラメータは、元の SQL の番号のまま残す。
func planStatement(sql string, toks []sqlToken, dialect Dialect) (SQLStagePlan, error) {
	if len(toks) > 0 && (toks[0].word == wordUpdate || toks[0].word == wordDelete) {
		return planRowChange(sql, toks, dialect)
	}

	if dialect == DialectPostgres && nestedQuery(toks) {
		return planQuery(sql, 0, len(sql), nil)
	}

	return planSelect(sql, toks, dialect)
}

// planSelect は、字句 toks に分けた SELECT 1 つを段階に分ける。
func planSelect(sql string, toks []sqlToken, dialect Dialect) (SQLStagePlan, error) {
	if len(toks) == 0 || toks[0].word != wordSelect {
		return SQLStagePlan{}, fmt.Errorf("%w: not a plain SELECT", ErrSQLStageUnsupported)
	}

	if slices.ContainsFunc(toks, func(t sqlToken) bool { return t.kind == sqlTokenSemicolon }) {
		return SQLStagePlan{}, fmt.Errorf("%w: more than one statement", ErrSQLStageUnsupported)
	}

	clauses, err := findClauses(toks)
	if err != nil {
		return SQLStagePlan{}, err
	}

	s := selectSQL{sql: sql, toks: toks, clauses: clauses, dialect: dialect}

	from, ok := clauses[clauseFrom]
	if !ok || from.kw == 1 {
		return SQLStagePlan{}, fmt.Errorf("%w: no FROM or no select list", ErrSQLStageUnsupported)
	}

	entries, err := splitFrom(toks, from.first, from.last)
	if err != nil {
		return SQLStagePlan{}, err
	}

	sources, err := parseSources(s, entries)
	if err != nil {
		return SQLStagePlan{}, err
	}

	s.scopes = newScopes(s)
	markLateral(s, sources, entries)

	if err := checkSources(s, sources); err != nil {
		return SQLStagePlan{}, err
	}

	markUsedColumns(s, sources)

	stages := buildStages(s, sources, entries)

	distinct := len(toks) > 1 && toks[1].word == "DISTINCT"

	return SQLStagePlan{
		sql:        sql,
		sources:    sources,
		stages:     stages,
		dialect:    dialect,
		statement:  SQLStatementSelect,
		ordered:    s.has(clauseOrder),
		limited:    s.has(clauseLimit) || s.has(clauseOffset),
		groupsKept: s.has(clauseGroup) && !s.has(clauseHaving) && !distinct,
	}, nil
}

// checkSources は、FROM の項目を段階に分けられなければ誤りにする。MySQL で大文字と小文字だけが違う名前がある
// （checkMySQLAliases）か、どの項目も LATERAL なら誤り。読む段階は LATERAL でない項目を読むので、どれも LATERAL なら
// 読む段階の集まりが無く、後の段階の行と比べられない。
func checkSources(s selectSQL, sources []SQLSource) error {
	if err := checkMySQLAliases(s); err != nil {
		return err
	}

	if !slices.ContainsFunc(sources, func(src SQLSource) bool { return !src.lateral }) {
		return fmt.Errorf("%w: no FROM item can be read alone", ErrSQLStageUnsupported)
	}

	return nil
}

// renumberStageParams は、段階の SQL の $n を、その SQL で使うものだけに振り直す。
func renumberStageParams(stages []SQLPlannedStage, params []SQLParam) {
	for i := range stages {
		for j := range stages[i].queries {
			q := &stages[i].queries[j]
			q.sql, q.params = renumberParams(q.sql, params)
		}
	}
}

const (
	clauseFrom   = "FROM"
	clauseWhere  = "WHERE"
	clauseGroup  = "GROUP"
	clauseHaving = "HAVING"
	clauseWindow = "WINDOW"
	clauseOrder  = "ORDER"
	clauseLimit  = "LIMIT"
	clauseOffset = "OFFSET"
)

// clauseSequence は、句を書ける順。LIMIT と OFFSET はどちらが先でもよいので、OFFSET は LIMIT と同じ順にする。
var clauseSequence = []string{
	clauseFrom, clauseWhere, clauseGroup, clauseHaving, clauseWindow, clauseOrder, clauseLimit,
}

func clauseRank(name string) int {
	if name == clauseOffset {
		name = clauseLimit
	}

	return slices.Index(clauseSequence, name)
}

// clauseInOrder は、前の句 prev の後に、句 name を書けるかを返す。
func clauseInOrder(clauses map[string]sqlClause, prev, name string) bool {
	if _, dup := clauses[name]; dup {
		return false
	}

	return prev == "" || clauseRank(name) > clauseRank(prev) || clauseRank(name) == clauseRank(clauseLimit)
}

// findClauses は、括弧の外の句を探す。段階に分けない句（UNION・FETCH・FOR など）があれば誤りにする。
func findClauses(toks []sqlToken) (map[string]sqlClause, error) {
	clauses := map[string]sqlClause{}
	prev := ""
	depth := 0

	for i, t := range toks {
		depth += depthDelta(t)
		if depth != 0 || t.kind != sqlTokenWord {
			continue
		}

		name, first, err := clauseAt(toks, i)
		if err != nil {
			return nil, err
		}

		if name == "" {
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

func checkClausesNotEmpty(clauses map[string]sqlClause) error {
	for name, c := range clauses {
		if c.first > c.last {
			return fmt.Errorf("%w: empty %s", ErrSQLStageUnsupported, name)
		}
	}

	return nil
}

func depthDelta(t sqlToken) int {
	switch t.kind {
	case sqlTokenOpen:
		return 1
	case sqlTokenClose:
		return -1
	default:
		return 0
	}
}

// clauseAt は、toks[i] の語が句の始まりなら、句の名前と中身の最初の字句を返す。句でなければ名前は空。
func clauseAt(toks []sqlToken, i int) (string, int, error) {
	switch w := toks[i].word; w {
	case wordFetch, wordFor, "INTO", wordUnion, wordIntersect, wordExcept:
		return "", 0, fmt.Errorf("%w: %s", ErrSQLStageUnsupported, w)
	case clauseFrom:
		if isDistinctFrom(toks, i) {
			return "", 0, nil
		}

		return w, i + 1, nil

	case clauseWhere, clauseHaving, clauseWindow, clauseLimit, clauseOffset:
		return w, i + 1, nil
	case clauseGroup, clauseOrder:
		if by := i + 1; by < len(toks) && toks[by].word == "BY" {
			return w, by + 1, nil
		}
	}

	return "", 0, nil
}

// isDistinctFrom は、toks[i] の FROM が IS [NOT] DISTINCT FROM の FROM かを返す。
func isDistinctFrom(toks []sqlToken, i int) bool {
	return i >= 2 && toks[i-1].word == "DISTINCT" && (toks[i-2].word == "IS" || toks[i-2].word == "NOT")
}

// fromEntry は、FROM の項目 1 つ。op は結合の語（JOIN・LEFT・カンマ）の字句で、最初の項目では -1。comma は op がカンマか。
// first と last は項目（ON・USING の前まで）の字句、end は結合の条件まで含めた最後の字句。
type fromEntry struct {
	op    int
	comma bool
	first int
	last  int
	end   int
}

var joinWords = []string{"NATURAL", "INNER", wordLeft, wordRight, wordFull, "OUTER", "CROSS"}

// splitFrom は、FROM の中身を、カンマと JOIN で項目に分ける。
func splitFrom(toks []sqlToken, first, last int) ([]fromEntry, error) {
	entries := []fromEntry{{op: -1, first: first, last: -1}}
	depth := 0

	for i := first; i <= last; i++ {
		t := toks[i]

		depth += depthDelta(t)
		if depth != 0 {
			continue
		}

		cur := &entries[len(entries)-1]

		switch {
		case t.kind == sqlTokenComma:
			cur.end = i - 1
			entries = append(entries, fromEntry{op: i, comma: true, first: i + 1, last: -1})
		case t.word == "JOIN" || isJoinWord(toks, i, last):
			j, err := joinKeyword(toks, i, last)
			if err != nil {
				return nil, err
			}

			cur.end = i - 1
			entries = append(entries, fromEntry{op: i, first: j + 1, last: -1})
			i = j

		case (t.word == "ON" || t.word == "USING") && cur.last < 0:
			cur.last = i - 1
		}
	}

	entries[len(entries)-1].end = last

	return closeEntries(entries)
}

// isJoinWord は、toks[i] が JOIN の前に書く結合の語（LEFT など）かを返す。直後が「(」なら、同じ綴りの関数
// （left(…)・right(…)）なので結合の語にしない。
func isJoinWord(toks []sqlToken, i, last int) bool {
	return slices.Contains(joinWords, toks[i].word) && (i == last || toks[i+1].kind != sqlTokenOpen)
}

// joinKeyword は、toks[i] から始まる結合の語（LEFT OUTER JOIN など）の、JOIN の字句の番号を返す。
func joinKeyword(toks []sqlToken, i, last int) (int, error) {
	j := i
	for j < last && slices.Contains(joinWords, toks[j].word) {
		j++
	}

	if toks[j].word != "JOIN" {
		return 0, fmt.Errorf("%w: join near %s", ErrSQLStageUnsupported, toks[i].word)
	}

	return j, nil
}

// closeEntries は、ON・USING の無い項目の終わりを、結合の終わりにそろえる。
func closeEntries(entries []fromEntry) ([]fromEntry, error) {
	for i := range entries {
		e := &entries[i]
		if e.last < 0 {
			e.last = e.end
		}

		if e.first > e.last {
			return nil, fmt.Errorf("%w: empty FROM item", ErrSQLStageUnsupported)
		}
	}

	return entries, nil
}

func parseSources(s selectSQL, entries []fromEntry) ([]SQLSource, error) {
	sources := make([]SQLSource, 0, len(entries))

	for _, e := range entries {
		src, err := parseSource(s, e.first, e.last)
		if err != nil {
			return nil, err
		}

		if src.ref == "" {
			return nil, fmt.Errorf("%w: subquery without alias", ErrSQLStageUnsupported)
		}

		sources = append(sources, src)
	}

	markNullable(s.toks, entries, sources)

	return sources, nil
}

// markNullable は、結合の語（LEFT・RIGHT・FULL）から、外部結合で NULL で埋めうる項目に印を付ける。
func markNullable(toks []sqlToken, entries []fromEntry, sources []SQLSource) {
	for k, e := range entries {
		before, joined := outerSides(toks, e)
		sources[k].nullable = sources[k].nullable || joined

		if !before {
			continue
		}

		for i := range k {
			sources[i].nullable = true
		}
	}
}

// outerSides は、結合 e が、前の項目（RIGHT・FULL）と、付ける項目（LEFT・FULL）を、NULL で埋めうるかを返す。
func outerSides(toks []sqlToken, e fromEntry) (bool, bool) {
	before, joined := false, false

	if e.op < 0 || toks[e.op].kind == sqlTokenComma {
		return before, joined
	}

	for j := e.op; toks[j].word != wordJoin; j++ {
		w := toks[j].word
		before = before || w == wordRight || w == wordFull
		joined = joined || w == wordLeft || w == wordFull
	}

	return before, joined
}

func isFunction(src SQLSource) bool {
	return !strings.HasPrefix(src.relation, "(") && strings.HasSuffix(src.relation, ")")
}

func markLateral(s selectSQL, sources []SQLSource, entries []fromEntry) {
	for k, e := range entries {
		sources[k].lateral = sources[k].lateral || isFunction(sources[k]) && usesEarlierSource(s, e)
	}
}

// FROM の関数は、LATERAL と書かなくても前の項目の列を使えるので（generate_series(1, d.id)）、単独では読めない。
// 前の項目の列かは、副問い合わせの中の同じ別名と分けて、PostgreSQL と同じ範囲で引く（resolve）。
func usesEarlierSource(s selectSQL, e fromEntry) bool {
	for i := e.first; i <= e.last; i++ {
		if len(s.scopes.resolve(s, i).sources) > 0 {
			return true
		}
	}

	return false
}

// opensQuery は、toks[i] が副問い合わせ（SELECT・VALUES・WITH・TABLE で始まる問い合わせ）を開く括弧かを返す。
// 括弧を重ねたもの（((SELECT …))）は、内側の括弧で見分ける。先頭の腕を括弧で囲んだ問い合わせ
// （((SELECT …) UNION …)・((SELECT …) LIMIT 1)）は、外側の括弧も問い合わせを開く。
func opensQuery(toks []sqlToken, i int) bool {
	if toks[i].kind != sqlTokenOpen || i+1 >= len(toks) {
		return false
	}

	if slices.Contains([]string{wordSelect, wordValues, wordWith, wordTable}, toks[i+1].word) {
		return true
	}

	if !startsQuery(toks, i+1) {
		return false
	}

	after := matchClose(toks, i+1) + 1

	return after < len(toks) && slices.Contains(
		[]string{wordUnion, wordIntersect, wordExcept, clauseOrder, clauseLimit, clauseOffset, wordFetch, wordFor},
		toks[after].word,
	)
}

// startsQuery は、toks[i] から括弧を重ねた後が、SELECT・VALUES・WITH・TABLE かを返す。
func startsQuery(toks []sqlToken, i int) bool {
	for i < len(toks) && toks[i].kind == sqlTokenOpen {
		i++
	}

	return i < len(toks) && slices.Contains([]string{wordSelect, wordValues, wordWith, wordTable}, toks[i].word)
}

// parseSource は、FROM の項目 1 つ（toks[first] から toks[last]）を読む。
// 形は [LATERAL] [ONLY] <名前 | 関数(...) | (副問い合わせ)> [*] [[AS] 別名 [(列, ...)]]。
func parseSource(s selectSQL, first, last int) (SQLSource, error) {
	toks := s.toks
	i := first

	var src SQLSource

	if toks[i].word == "LATERAL" {
		src.lateral = true
		i++
	}

	if i <= last && toks[i].word == "ONLY" {
		i++
	}

	if i > last {
		return SQLSource{}, fmt.Errorf("%w: FROM item %s", ErrSQLStageUnsupported, s.text(first, last))
	}

	end, nameLast, err := scanPrimary(toks, i, last)
	if err != nil {
		return SQLSource{}, fmt.Errorf("%w: FROM item %s", err, s.text(first, last))
	}

	src.relation = s.text(i, end)

	switch {
	case nameLast < 0:
		src.body = [2]int{i, end}
	case nameLast < end:
		src.body = [2]int{nameLast + 1, end}
	default:
		src.body = [2]int{-1, -1}
	}

	j, alias := scanAlias(s, end+1, last)
	if j <= last {
		return SQLSource{}, fmt.Errorf("%w: FROM item %s", ErrSQLStageUnsupported, s.text(first, last))
	}

	if i == end {
		src.table = sourceName(s.sql, toks[i])
		src.unknownTable = src.table == ""
	}

	switch {
	case alias >= 0:
		src.alias = s.text(alias, alias)
		src.ref = src.alias
		src.refName = s.refName(toks[alias])

	case nameLast == end:
		src.ref = src.relation
		src.refName = s.refName(toks[nameLast])

		if nameLast == i+2 {
			src.schema = s.refName(toks[i])
		}

	case nameLast >= 0:
		src.ref = s.text(nameLast, nameLast)
		src.refName = s.refName(toks[nameLast])
	}

	return src, nil
}

// scanPrimary は、FROM の項目の本体（名前・関数・副問い合わせ）を読み、最後の字句を返す。
// nameLast は、名前の最後の字句（関数なら関数の名前の最後）。副問い合わせなら -1。
func scanPrimary(toks []sqlToken, i, last int) (int, int, error) {
	switch toks[i].kind {
	case sqlTokenOpen:
		closing := matchClose(toks, i)
		if closing > last || i+1 >= closing {
			return 0, 0, ErrSQLStageUnsupported
		}

		if !opensQuery(toks, i) {
			return 0, 0, fmt.Errorf("%w: parenthesized join", ErrSQLStageUnsupported)
		}

		return closing, -1, nil

	case sqlTokenWord, sqlTokenQuoted, sqlTokenUnicodeQuoted:
		j := i
		for j+2 <= last && toks[j+1].kind == sqlTokenDot && isName(toks[j+2]) {
			j += 2
		}

		if j+1 <= last && toks[j+1].kind == sqlTokenOpen {
			closing := matchClose(toks, j+1)
			if closing > last {
				return 0, 0, ErrSQLStageUnsupported
			}

			return closing, j, nil
		}

		return j, j, nil

	default:
		return 0, 0, ErrSQLStageUnsupported
	}
}

// scanAlias は、toks[i] から [*] [[AS] 別名 [(列, ...)]] を読み、読んだ後ろの字句の番号と別名の字句の番号を返す。
func scanAlias(s selectSQL, i, last int) (int, int) {
	toks := s.toks
	if i <= last && s.text(i, i) == "*" {
		i++
	}

	if i <= last && toks[i].word == "AS" {
		i++
	}

	if i > last || !isName(toks[i]) || slices.Contains([]string{"TABLESAMPLE", "WITH"}, toks[i].word) {
		return i, -1
	}

	alias := i
	i++

	if i <= last && toks[i].kind == sqlTokenOpen {
		i = matchClose(toks, i) + 1
	}

	return i, alias
}

// sourceName は、名前の字句 tok を、PostgreSQL が引くときの名前にする。解けない U&"…" と、ASCII の外の文字を含む
// U&"…"（サーバーの文字コードで別の名前になりうる）は、どの名前とも照らさないよう空にする。
func sourceName(sql string, tok sqlToken) string {
	name, ok := relationName(sql, tok)
	if !ok || tok.kind == sqlTokenUnicodeQuoted && !isASCII(name) {
		return ""
	}

	return name
}

// refName は、FROM の項目を指す名前（別名・表の名前）の字句 tok を、項目どうしを比べる名前にする。
// PostgreSQL は、引用符の無い名前だけを小文字にする（sourceName）。
// MySQL は、` を外した名前で比べ、` の有無で名前を変えない。表の別名の大文字と小文字は、既定では Unix で区別し、
// Windows・macOS（lower_case_table_names が 1・2）では区別しない
// （https://dev.mysql.com/doc/refman/9.7/en/identifier-case-sensitivity.html）。どちらでも同じ項目を指すよう小文字に
// そろえ、大文字と小文字だけが違う項目は checkMySQLAliases で 1 段階に落とす。
func (s selectSQL) refName(tok sqlToken) string {
	name := sourceName(s.sql, tok)
	if s.dialect == DialectMySQL {
		return strings.ToLower(name)
	}

	return name
}

func isName(t sqlToken) bool {
	return t.kind == sqlTokenWord || t.kind == sqlTokenQuoted || t.kind == sqlTokenUnicodeQuoted
}

// matchClose は、toks[open] の ( と対になる ) の番号を返す。無ければ len(toks)。
func matchClose(toks []sqlToken, open int) int {
	depth := 0

	for i := open; i < len(toks); i++ {
		depth += depthDelta(toks[i])
		if depth == 0 {
			return i
		}
	}

	return len(toks)
}

// splitConditions は、WHERE の中身をトップレベルの AND で分け、条件ごとの最初と最後の字句を返す。
// 括弧・CASE の中の AND と、BETWEEN の AND では分けない。トップレベルに OR があれば、全体を 1 つの条件にする。
func splitConditions(s selectSQL, first, last int) [][2]int {
	cuts, hasOr := conditionCuts(s.toks, first, last)
	if hasOr {
		return [][2]int{{first, last}}
	}

	conds := make([][2]int, 0, len(cuts)+1)
	start := first

	for _, cut := range append(cuts, last+1) {
		if start > cut-1 {
			return [][2]int{{first, last}}
		}

		conds = append(conds, [2]int{start, cut - 1})
		start = cut + 1
	}

	return conds
}

// conditionCuts は、条件を分ける AND の字句の番号と、トップレベルに OR があるかを返す。
func conditionCuts(toks []sqlToken, first, last int) ([]int, bool) {
	var cuts []int

	depth, caseDepth := 0, 0
	between, hasOr := false, false

	for i := first; i <= last; i++ {
		depth += depthDelta(toks[i])
		if depth != 0 {
			continue
		}

		switch toks[i].word {
		case "CASE":
			caseDepth++
		case "END":
			caseDepth = max(caseDepth-1, 0)
		case "BETWEEN":
			between = between || caseDepth == 0
		case "OR":
			hasOr = hasOr || caseDepth == 0
		case "AND":
			if caseDepth == 0 && between {
				between = false
			} else if caseDepth == 0 {
				cuts = append(cuts, i)
			}
		}
	}

	return cuts, hasOr
}

// sourceColumns は、FROM の項目 0 から upTo までの列を、項目ごとに区切りの列を挟んで並べた SELECT の列を返す。
// 項目が 2 つ以上なら、区切りの列は、その項目の行があれば 1、外部結合で NULL で埋めた側なら NULL にする。
// 行全体（o.*）が NULL かで見分けるので、全部の列が NULL の行も、行があれば 1 になる。
// MySQL には行全体が NULL かを見る書き方が無いので、区切りの列はいつも NULL にする（collector.rowSet）。
func (s selectSQL) sourceColumns(sources []SQLSource, upTo int) (string, []int) {
	cols := make([]string, 0, upTo+1)
	idx := make([]int, 0, upTo+1)

	for i := 0; i <= upTo; i++ {
		mark := "NULL"
		if len(sources) > 1 && s.dialect != DialectMySQL {
			mark = "CASE WHEN (" + sources[i].ref + ".*) IS DISTINCT FROM NULL THEN 1 END"
		}

		cols = append(cols, sources[i].ref+".*, "+mark+` AS "`+sqlPartEnd+`"`)
		idx = append(idx, i)
	}

	return strings.Join(cols, ", "), idx
}

func buildStages(s selectSQL, sources []SQLSource, entries []fromEntry) []SQLPlannedStage {
	stages := []SQLPlannedStage{readStage(s, sources, entries)}
	from := s.clauses[clauseFrom]
	fromStart := s.toks[from.first].start

	for k := 1; k < len(entries); k++ {
		e := entries[k]
		cols, idx := s.sourceColumns(sources, k)

		op := e.op
		if s.toks[e.op].kind == sqlTokenComma {
			op = e.first
		}

		stages = append(stages, SQLPlannedStage{
			kind: SQLStageJoin, clause: s.text(op, e.end), joined: k, lines: s.tokenLines(op, e.end),
			columns: joinColumns(s, op, e),
			queries: []SQLStageSQL{{
				sql:     "SELECT " + cols + "\nFROM " + s.sql[fromStart:s.toks[e.end].end],
				sources: idx,
			}},
		})
	}

	stages = append(stages, filterStages(s, sources, s.text(from.first, from.last))...)

	return append(stages, shapeStages(s)...)
}

// filterStages は、WHERE の条件 1 つごとの段階を作る。fromText は、段階の SQL の FROM に置く項目。
func filterStages(s selectSQL, sources []SQLSource, fromText string) []SQLPlannedStage {
	where, ok := s.clauses[clauseWhere]
	if !ok {
		return nil
	}

	cols, idx := s.sourceColumns(sources, len(sources)-1)
	ranges := splitConditions(s, where.first, where.last)
	conds := make([]string, 0, len(ranges))

	for _, r := range ranges {
		conds = append(conds, s.text(r[0], r[1]))
	}

	stages := make([]SQLPlannedStage, 0, len(conds))

	for i, c := range conds {
		where := "(" + strings.Join(conds[:i+1], ")\n  AND (") + ")"
		stages = append(stages, SQLPlannedStage{
			kind:    SQLStageFilter,
			clause:  c,
			joined:  -1,
			lines:   s.tokenLines(ranges[i][0], ranges[i][1]),
			columns: clauseColumns(s, ranges[i][0], ranges[i][1]),
			queries: []SQLStageSQL{
				{sql: "SELECT " + cols + "\nFROM " + fromText + "\nWHERE " + where, sources: idx},
			},
		})
	}

	return stages
}

func readStage(s selectSQL, sources []SQLSource, entries []fromEntry) SQLPlannedStage {
	from := s.clauses[clauseFrom]

	return SQLPlannedStage{
		kind: SQLStageRead, joined: -1, lines: s.tokenLines(from.kw, from.last),
		queries: readQueries(s, sources, entries),
	}
}

// readQueries は、FROM の項目ごとに、その項目だけを読む SQL を返す。LATERAL のものは単独で読めないので除く。
func readQueries(s selectSQL, sources []SQLSource, entries []fromEntry) []SQLStageSQL {
	var queries []SQLStageSQL

	for i, src := range sources {
		if src.lateral {
			continue
		}

		queries = append(queries, SQLStageSQL{
			sql: "SELECT " + src.ref + `.*, NULL AS "` + sqlPartEnd + `"` + "\nFROM " + s.text(
				entries[i].first,
				entries[i].last,
			),
			sources: []int{i},
		})
	}

	return queries
}

// shapeStages は、行の形を変える段階（まとめる・列を選ぶ）と、並べて絞る段階を作る。どれも元の SQL の前の部分を流す。
func shapeStages(s selectSQL) []SQLPlannedStage {
	window := ""
	if w, ok := s.clauses[clauseWindow]; ok {
		window = "\n" + s.text(w.kw, w.last)
	}

	base := clauseFrom
	if s.has(clauseWhere) {
		base = clauseWhere
	}

	stage := func(kind SQLStageKind, sql string, first, last, from int) SQLPlannedStage {
		return SQLPlannedStage{
			kind: kind, clause: s.text(first, last), joined: -1, lines: s.tokenLines(from, last),
			queries: []SQLStageSQL{{sql: sql}},
		}
	}

	var stages []SQLPlannedStage

	if g, ok := s.clauses[clauseGroup]; ok {
		stages = append(stages, stage(SQLStageGroup, s.upTo(clauseGroup)+window, g.first, g.last, g.kw))
	} else {
		from := s.clauses[clauseFrom]
		stages = append(stages, stage(SQLStageSelect, s.upTo(base)+window, 1, from.kw-1, 0))
	}

	if h, ok := s.clauses[clauseHaving]; ok {
		stages = append(stages, stage(SQLStageHaving, s.upTo(clauseHaving)+window, h.first, h.last, h.kw))
	}

	first := len(s.toks)

	for _, name := range []string{clauseOrder, clauseLimit, clauseOffset} {
		if c, ok := s.clauses[name]; ok {
			first = min(first, c.kw)
		}
	}

	if first < len(s.toks) {
		last := len(s.toks) - 1
		order := stage(SQLStageOrder, s.sql[:s.toks[last].end], first, last, first)
		order.order, order.ordered = parseOrder(s)

		// DISTINCT ON は、ORDER BY で残す行が変わる。LIMIT・OFFSET の前の行を取り、前の段階の行と同じかを確かめる。
		if s.has(clauseOrder) && (s.has(clauseLimit) || s.has(clauseOffset)) {
			order.queries = slices.Insert(order.queries, 0, SQLStageSQL{sql: s.upTo(clauseOrder)})
		}

		stages = append(stages, order)
	}

	return stages
}
