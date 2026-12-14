package domain

import (
	"fmt"
	"maps"
	"slices"
)

const (
	// SQLStageUpdate は、UPDATE の文そのものを流し、対象の行を書き換える段階。
	SQLStageUpdate SQLStageKind = "update"
	// SQLStageDelete は、DELETE の文そのものを流し、対象の行を消す段階。
	SQLStageDelete SQLStageKind = "delete"
)

// SQLStatementKind は、SQL の動きの SQL の文の種類。
type SQLStatementKind string

const (
	// SQLStatementSelect は、行を返す問い合わせ（SELECT・VALUES・TABLE と、それを WITH で始めたもの）。
	SQLStatementSelect SQLStatementKind = "select"
	// SQLStatementUpdate は UPDATE（WITH で始めたものを含む）。
	SQLStatementUpdate SQLStatementKind = "update"
	// SQLStatementDelete は DELETE（WITH で始めたものを含む）。
	SQLStatementDelete SQLStatementKind = "delete"
	// SQLStatementOther は、INSERT・MERGE などと、種類を見分けられない文。
	SQLStatementOther SQLStatementKind = "other"
)

var statementWords = map[string]SQLStatementKind{
	wordSelect: SQLStatementSelect, wordValues: SQLStatementSelect, wordTable: SQLStatementSelect,
	wordUpdate: SQLStatementUpdate, wordDelete: SQLStatementDelete,
	wordInsert: SQLStatementOther, wordMerge: SQLStatementOther,
}

// sqlStatementOf は、sql の文の種類を返す。WITH で始まれば、問い合わせの並びの後ろの本体の文で決める。
// 括弧で始まる問い合わせ（(SELECT …) UNION …）は、括弧の後の最初の語で決める。本体を見分けられなければ other。
func sqlStatementOf(sql string) SQLStatementKind {
	toks := lexSelect(sql)
	start := 0

	if len(toks) > 0 && toks[0].word == wordWith {
		places := placeTokens(toks)
		start = len(toks)

		for i := 1; i < len(toks); i++ {
			if places.depth[i] == 0 && places.head[i] == stmtHead && beginsStatement(toks[i]) {
				start = i

				break
			}
		}
	}

	for _, t := range toks[start:] {
		if t.kind == sqlTokenOpen {
			continue
		}

		if kind, ok := statementWords[t.word]; ok {
			return kind
		}

		break
	}

	return SQLStatementOther
}

// Statement は、文の種類を返す。
func (p SQLStagePlan) Statement() SQLStatementKind {
	return p.statement
}

// planRowChange は、UPDATE と DELETE を段階に分ける。FROM（DELETE は USING）の項目は、対象の後ろに並べる。
// 読む（対象と FROM の項目ごと）→ 結合（FROM の項目 1 つごと。対象と最初の項目はカンマ区切りの結合）→ 条件（WHERE の
// トップレベルの AND 1 つごと）→ 書き換える・消す（文そのものに RETURNING を足したもの）の順にする。
func planRowChange(sql string, toks []sqlToken, dialect Dialect) (SQLStagePlan, error) {
	if slices.ContainsFunc(toks, func(t sqlToken) bool { return t.kind == sqlTokenSemicolon }) {
		return SQLStagePlan{}, fmt.Errorf("%w: more than one statement", ErrSQLStageUnsupported)
	}

	statement := SQLStatementUpdate

	if toks[0].word == wordDelete {
		statement = SQLStatementDelete
	}

	s, target, err := rowChangeClauses(sql, toks, statement)
	if err != nil {
		return SQLStagePlan{}, err
	}

	s.dialect = dialect

	// MySQL の UPDATE には FROM が無く、DELETE の USING は、消す表の並びの後に結合を書く（DELETE FROM a USING a JOIN b）。
	// どちらも、対象の後ろに FROM の項目を並べる PostgreSQL の読み方では読めない。
	if _, ok := s.clauses[clauseFrom]; ok && dialect == DialectMySQL {
		return SQLStagePlan{}, fmt.Errorf("%w: multi-table %s", ErrSQLStageUnsupported, statement)
	}

	entries := []fromEntry{target}

	if from, ok := s.clauses[clauseFrom]; ok {
		items, splitErr := splitFrom(toks, from.first, from.last)
		if splitErr != nil {
			return SQLStagePlan{}, splitErr
		}

		if joinErr := checkRowChangeJoins(toks, items); joinErr != nil {
			return SQLStagePlan{}, joinErr
		}

		entries = append(entries, items...)
	}

	sources, err := parseSources(s, entries)
	if err != nil {
		return SQLStagePlan{}, err
	}

	if t := sources[0]; t.lateral || t.body[0] >= 0 {
		return SQLStagePlan{}, fmt.Errorf("%w: target %s", ErrSQLStageUnsupported, t.relation)
	}

	s.scopes = newRowChangeScopes(s, sources, entries)
	if aliasErr := checkMySQLAliases(s); aliasErr != nil {
		return SQLStagePlan{}, aliasErr
	}

	markRowChangeColumns(s, sources)

	stages := rowChangeStages(s, sources, entries, statement)

	return SQLStagePlan{sql: sql, sources: sources, stages: stages, statement: statement, dialect: dialect}, nil
}

// checkRowChangeJoins は、FROM（DELETE は USING）の項目に RIGHT JOIN・FULL JOIN があれば誤りにする。JOIN はカンマより先に
// 結び付くので、t, a RIGHT JOIN b は t と (a RIGHT JOIN b) の結合になる。結合の段階は対象と a を先に結合するので、a が 0 行
// なら、実際には残る対象の行を、結合の相手が無いとして外してしまう。
func checkRowChangeJoins(toks []sqlToken, items []fromEntry) error {
	for _, e := range items {
		if e.op < 0 || toks[e.op].kind == sqlTokenComma {
			continue
		}

		for _, t := range toks[e.op:e.first] {
			if t.word == wordRight || t.word == wordFull {
				return fmt.Errorf("%w: %s JOIN after the target", ErrSQLStageUnsupported, t.word)
			}
		}
	}

	return nil
}

// rowChangeClauses は、UPDATE・DELETE の対象と、括弧の外の SET・FROM（DELETE は USING。FROM の句として持つ）・
// WHERE の句を探す。RETURNING と WHERE CURRENT OF があれば誤りにする。
func rowChangeClauses(sql string, toks []sqlToken, statement SQLStatementKind) (selectSQL, fromEntry, error) {
	s := selectSQL{sql: sql, toks: toks, clauses: map[string]sqlClause{}}

	start := 1

	if statement == SQLStatementDelete {
		if len(toks) < 3 || toks[1].word != clauseFrom {
			return selectSQL{}, fromEntry{}, fmt.Errorf("%w: not a plain DELETE", ErrSQLStageUnsupported)
		}

		start = 2
	}

	prev := ""
	depth := 0

	for i := start; i < len(toks); i++ {
		depth += depthDelta(toks[i])
		if depth != 0 {
			continue
		}

		name, err := rowChangeClauseAt(s, i, statement, prev)
		if err != nil {
			return selectSQL{}, fromEntry{}, err
		}

		if name == "" {
			continue
		}

		if c, ok := s.clauses[prev]; ok {
			c.last = i - 1
			s.clauses[prev] = c
		}

		s.clauses[name] = sqlClause{kw: i, first: i + 1, last: len(toks) - 1}
		prev = name
	}

	return checkRowChangeClauses(s, start, statement)
}

const clauseSet = wordSet

// rowChangeClauseAt は、toks[i] が、前の句 prev の後に始まる句の語なら、句の名前を返す。句でなければ空。
func rowChangeClauseAt(s selectSQL, i int, statement SQLStatementKind, prev string) (string, error) {
	toks := s.toks

	switch w := toks[i].word; {
	case w == wordReturning:
		return "", fmt.Errorf("%w: RETURNING", ErrSQLStageUnsupported)
	case w == clauseWhere && prev != clauseWhere:
		if i+2 < len(toks) && toks[i+1].word == "CURRENT" && toks[i+2].word == "OF" {
			return "", fmt.Errorf("%w: WHERE CURRENT OF", ErrSQLStageUnsupported)
		}

		return clauseWhere, nil

	case statement == SQLStatementUpdate && w == wordSet && prev == "":
		return clauseSet, nil
	case statement == SQLStatementUpdate && w == clauseFrom && prev == clauseSet && !isDistinctFrom(toks, i):
		return clauseFrom, nil
	case statement == SQLStatementDelete && w == wordUsing && prev == "":
		return clauseFrom, nil
	}

	return "", nil
}

// checkRowChangeClauses は、句が空でないこと、UPDATE に SET があることを確かめ、対象の字句を返す。
func checkRowChangeClauses(s selectSQL, start int, statement SQLStatementKind) (selectSQL, fromEntry, error) {
	if statement == SQLStatementUpdate && !s.has(clauseSet) {
		return selectSQL{}, fromEntry{}, fmt.Errorf("%w: no SET", ErrSQLStageUnsupported)
	}

	if err := checkClausesNotEmpty(s.clauses); err != nil {
		return selectSQL{}, fromEntry{}, err
	}

	last := len(s.toks) - 1
	for _, c := range s.clauses {
		last = min(last, c.kw-1)
	}

	if last < start {
		return selectSQL{}, fromEntry{}, fmt.Errorf("%w: no target", ErrSQLStageUnsupported)
	}

	return s, fromEntry{op: -1, first: start, last: last, end: last}, nil
}

func rowChangeStages(
	s selectSQL, sources []SQLSource, entries []fromEntry, statement SQLStatementKind,
) []SQLPlannedStage {
	target := entries[0]
	targetText := s.text(target.first, target.last)

	readLast := target.last
	if from, ok := s.clauses[clauseFrom]; ok {
		readLast = from.last
	}

	stages := []SQLPlannedStage{{
		kind: SQLStageRead, joined: -1, lines: s.tokenLines(target.first, readLast),
		queries: readQueries(s, sources, entries),
	}}

	fromText := targetText

	if from, ok := s.clauses[clauseFrom]; ok {
		fromText += ", " + s.text(from.first, from.last)
		fromStart := s.toks[from.first].start

		for k := 1; k < len(entries); k++ {
			e := entries[k]
			cols, idx := s.sourceColumns(sources, k)

			op := e.op
			if op < 0 || s.toks[op].kind == sqlTokenComma {
				op = e.first
			}

			stages = append(stages, SQLPlannedStage{
				kind: SQLStageJoin, clause: s.text(op, e.end), joined: k, lines: s.tokenLines(op, e.end),
				columns: joinColumns(s, op, e),
				queries: []SQLStageSQL{{
					sql:     "SELECT " + cols + "\nFROM " + targetText + ", " + s.sql[fromStart:s.toks[e.end].end],
					sources: idx,
				}},
			})
		}
	}

	stages = append(stages, filterStages(s, sources, fromText)...)

	change := changeStage(s, sources, statement)
	change.queries[len(change.queries)-1].then = stages[0].queries[0].sql

	return append(stages, change)
}

// changeStage は、文そのものに、書き換える前（と後）の対象の行を返す RETURNING を足して流す段階を作る。
// rowChangeStages が、同じ savepoint の中で対象を読み直す SQL（読む段階の対象の SQL）を後ろに付ける。
// UPDATE の RETURNING WITH (OLD …) は PostgreSQL 18 から。17 以前では DB が断るので、1 段階に落ちる。
// 対象の別名が old・new でも重ならないよう、WITH で名前を付け替える。
// MySQL には RETURNING が無いので、文をそのまま流す（mysqlChangeQueries）。
func changeStage(s selectSQL, sources []SQLSource, statement SQLStatementKind) SQLPlannedStage {
	stmt := s.sql[:s.toks[len(s.toks)-1].end]
	end := `NULL AS "` + sqlPartEnd + `"`

	if statement == SQLStatementDelete {
		queries := []SQLStageSQL{{sql: stmt + "\nRETURNING " + sources[0].ref + ".*, " + end, sources: []int{0}}}
		if s.dialect == DialectMySQL {
			queries = mysqlChangeQueries(stmt, sources[0], statement)
		}

		return SQLPlannedStage{
			kind: SQLStageDelete, joined: -1, lines: s.tokenLines(0, s.clauseStart()-1), queries: queries,
		}
	}

	set := s.clauses[clauseSet]
	returning := `RETURNING WITH (OLD AS "erv:old", NEW AS "erv:new") "erv:old".*, ` + end + `, "erv:new".*, ` + end

	var columns []SQLColumn
	for _, name := range setColumns(s, set) {
		columns = append(columns, SQLColumn{source: 0, name: name})

		if !slices.Contains(sources[0].columns, name) {
			sources[0].columns = append(sources[0].columns, name)
		}
	}

	queries := []SQLStageSQL{{sql: stmt + "\n" + returning, sources: []int{0}}}
	if s.dialect == DialectMySQL {
		queries = mysqlChangeQueries(stmt, sources[0], statement)
	}

	return SQLPlannedStage{
		kind: SQLStageUpdate, clause: s.text(set.first, set.last), joined: -1,
		lines: s.tokenLines(set.kw, set.last), columns: columns, queries: queries,
	}
}

// clauseStart は、最初の句の語の字句の番号を返す。句が無ければ字句の数。
func (s selectSQL) clauseStart() int {
	first := len(s.toks)
	for _, c := range s.clauses {
		first = min(first, c.kw)
	}

	return first
}

// markRowChangeColumns は、markUsedColumns と同じく、文が「別名.列」で使う列を項目に足す。SET の書き換える列の名前
// （PostgreSQL の s.x の s。フィールドは対象の列のもの。MySQL の o.x・t.x）は常に対象の表の列なので、FROM の同じ名前の
// 項目の列として引かない。添字（arr[s.i] の s.i）は値の式なので引く。書き換える列は changeStage が対象に足す。
func markRowChangeColumns(s selectSQL, sources []SQLSource) {
	first := 0

	if set, ok := s.clauses[clauseSet]; ok {
		for _, target := range setTargets(s, set) {
			addUsedColumns(sources, qualifiedColumns(s, first, target[0]-1))

			first = target[1] + 1
		}
	}

	addUsedColumns(sources, qualifiedColumns(s, first, len(s.toks)-1))
}

// setTargets は、SET の句で書き換える列の名前の、最初と最後の字句の番号を、前から返す。a = …, b = … は各項目の
// 最初の名前、(a, b) = (…) は括弧の中の各項目の最初の名前。
// MySQL は、SET の左辺に「表.列」「DB.表.列」を書けるので、「.」でつないだ名前の全体を返し、最後の名前を列とする。
// PostgreSQL の s.x は、s が列で x はそのフィールドなので、最初の名前だけを返す。
func setTargets(s selectSQL, set sqlClause) [][2]int {
	var targets [][2]int

	add := func(first int) {
		last := first
		for s.dialect == DialectMySQL && isName(s.toks[last]) && last+2 <= set.last &&
			s.toks[last+1].kind == sqlTokenDot && isName(s.toks[last+2]) {
			last += 2
		}

		targets = append(targets, [2]int{first, last})
	}

	for _, item := range splitTopLevel(s, set.first, set.last) {
		first := item[0]
		if s.toks[first].kind != sqlTokenOpen {
			add(first)

			continue
		}

		closing := matchClose(s.toks, first)
		for _, part := range splitTopLevel(s, first+1, closing-1) {
			add(part[0])
		}
	}

	return targets
}

// setColumns は、SET の句で書き換える列の名前を返す（setTargets の最後の名前）。
func setColumns(s selectSQL, set sqlClause) []string {
	var names []string

	for _, target := range setTargets(s, set) {
		if !isName(s.toks[target[1]]) {
			continue
		}

		if name := sourceName(s.sql, s.toks[target[1]]); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names
}

const (
	// SQLRowUpdated は、書き換えた行。
	SQLRowUpdated SQLRowState = "updated"
	// SQLRowDeleted は、消した行。
	SQLRowDeleted SQLRowState = "deleted"
)

// addChange は、書き換える・消す段階 i を足す。行は collector.rowSet を通さず、changedRows で集める。
// results は、RETURNING の結果と、書き換えた・消した後に読み直した対象の表の 2 つ。
func (c *collector) addChange(i int, ps SQLPlannedStage, results []SQLQueryResult) error {
	if len(results) != len(ps.queries)+1 {
		return fmt.Errorf("%w: stage %d has %d results for 1 query and the table after it", ErrSQLStageMismatch, i+1,
			len(results))
	}

	set, err := c.changedRows(i, ps.kind, results[0])
	if err != nil {
		return fmt.Errorf("stage %d: %w", i+1, err)
	}

	if err := c.sameTableAfter(ps.kind, set, results[1]); err != nil {
		return fmt.Errorf("stage %d: %w", i+1, err)
	}

	c.stages = append(c.stages, SQLStage{
		kind: ps.kind, clause: ps.clause, joined: ps.joined, lines: ps.lines, columns: ps.columns,
		sets: []SQLRowSet{set},
	})

	return nil
}

// changedRows は、書き換える・消す段階の結果 res（RETURNING の行）を、行の集まりにする。結果の列は "erv:end" で区切り、
// 1 つ目を書き換える前の対象の行（OLD）、UPDATE なら 2 つ目を書き換えた後の行（NEW）とする。
// 集まりの列は対象の列で、行は UPDATE なら NEW の値、DELETE なら OLD の値。SourceRows の対象の番号は、OLD の値で
// 引いた読む段階の行（同じ値の行は出てくる順に別の行）で、ほかの項目は -1。
// 全く同じ値の対象の行は、一部だけを書き換えた・消したか、別々の値に書き換えたなら、どの行がどうなったか見分けられないので、
// ErrSQLStageMismatch を返す。
// OLD の値の行が読む段階に無いか、書き換えた・消した行が、前の結合か条件の段階（無ければ読む段階）の行が指す対象の
// 読む行と同じ集まりでなければ、ErrSQLStageMismatch を返す。UPDATE … FROM で 1 つの対象の行に相手が 2 つあると、
// 条件の段階では 2 行に出るが、書き換わるのは 1 回なので、重ならない集まりで比べる。
func (c *collector) changedRows(i int, kind SQLStageKind, res SQLQueryResult) (SQLRowSet, error) {
	read := c.stages[0]

	rs := readSetOf(read, 0)
	if rs < 0 {
		return SQLRowSet{}, fmt.Errorf("%w: the target is not read", ErrSQLStageMismatch)
	}

	target := read.sets[rs]

	parts, err := returnedParts(res.columns, target.columns, kind)
	if err != nil {
		return SQLRowSet{}, err
	}

	set := SQLRowSet{source: -1, columns: slices.Clone(target.columns)}
	seen := map[string]int{}
	shownOf := map[string]string{}
	changed := map[int]bool{}

	for _, values := range res.rows {
		old := values[parts[0][0]:parts[0][1]]
		key := valuesKey(old)
		rows := c.readRows[0][key]

		if seen[key] >= len(rows) {
			return SQLRowSet{}, fmt.Errorf("%w: a changed row that the read stage does not have", ErrSQLStageMismatch)
		}

		r := rows[seen[key]]
		seen[key]++
		changed[r] = true

		refs := slices.Repeat([]int{-1}, len(c.plan.sources))
		refs[0] = r

		shown := old
		if kind == SQLStageUpdate {
			shown = values[parts[1][0]:parts[1][1]]
		}

		if prev, ok := shownOf[key]; ok && prev != valuesKey(shown) {
			return SQLRowSet{}, fmt.Errorf(
				"%w: identical target rows are changed to different values",
				ErrSQLStageMismatch,
			)
		}

		shownOf[key] = valuesKey(shown)

		set.rows = append(set.rows, SQLStageRow{
			values: slices.Clone(shown), sourceRows: refs, unknown: make([]bool, len(refs)),
		})
	}

	for key, n := range seen {
		if n < len(c.readRows[0][key]) {
			return SQLRowSet{}, fmt.Errorf(
				"%w: only some of the identical target rows are changed",
				ErrSQLStageMismatch,
			)
		}
	}

	want, ok := c.targetRows(i, target)
	if !ok || !maps.Equal(want, changed) {
		return SQLRowSet{}, fmt.Errorf("%w: the changed rows differ from the rows of the previous stage",
			ErrSQLStageMismatch)
	}

	return set, nil
}

// sameTableAfter は、書き換えた・消した後に読み直した対象の表 res が、対象の読む行から消した行を除き、書き換えた行を
// 後の値にした表と、重なりを数えて同じかを確かめる。行の順は比べない。違えば、自己参照の外部キーの CASCADE や AFTER の
// トリガーが、文が直に対象にしなかった行も変えたので、ErrSQLStageMismatch を返す（RETURNING には出ない）。
func (c *collector) sameTableAfter(kind SQLStageKind, changed SQLRowSet, res SQLQueryResult) error {
	read := c.stages[0]
	target := read.sets[readSetOf(read, 0)]

	parts, err := returnedParts(res.columns, target.columns, SQLStageDelete)
	if err != nil {
		return fmt.Errorf("the table after the change: %w", err)
	}

	after := map[int][]SQLValue{}
	for _, row := range changed.rows {
		after[row.sourceRows[0]] = row.values
	}

	left := map[string]int{}

	for r, row := range target.rows {
		values, ok := after[r]

		switch {
		case !ok:
			left[valuesKey(row.values)]++
		case kind == SQLStageUpdate:
			left[valuesKey(values)]++
		}
	}

	for _, values := range res.rows {
		left[valuesKey(values[parts[0][0]:parts[0][1]])]--
	}

	for _, n := range left {
		if n != 0 {
			return fmt.Errorf("%w: the target table after the change differs from the changed rows",
				ErrSQLStageMismatch)
		}
	}

	return nil
}

// returnedParts は、RETURNING の結果の列 columns を "erv:end" で区切った、項目ごとの列の範囲 [始め, 終わり) を返す。
// 区切りの数（UPDATE は 2、DELETE は 1）と、どの範囲の列の名前も対象の列 target と同じかを確かめる。
func returnedParts(columns []string, target []SQLColumn, kind SQLStageKind) ([][2]int, error) {
	want := 1
	if kind == SQLStageUpdate {
		want = 2
	}

	names := make([]string, 0, len(target))
	for _, col := range target {
		names = append(names, col.name)
	}

	var parts [][2]int

	start := 0

	for i, name := range columns {
		if name != sqlPartEnd {
			continue
		}

		if !slices.Equal(columns[start:i], names) {
			return nil, fmt.Errorf("%w: the returned columns differ from the target", ErrSQLStageMismatch)
		}

		parts = append(parts, [2]int{start, i})
		start = i + 1
	}

	if len(parts) != want || start != len(columns) {
		return nil, fmt.Errorf("%w: %d returned parts, want %d", ErrSQLStageMismatch, len(parts), want)
	}

	return parts, nil
}

// targetRows は、段階 i の前で、行を FROM の項目の行につなげる最後の段階（結合か条件）の行が指す、対象の読む行を返す。
// そのような段階が無ければ、対象の読む行の全部。対象のどの行を指すか見分けられない行があれば false。
func (c *collector) targetRows(i int, target SQLRowSet) (map[int]bool, bool) {
	for j := i - 1; j > 0; j-- {
		if k := c.stages[j].kind; k == SQLStageJoin || k == SQLStageFilter {
			return c.stages[j].sets[0].readRowsOf(0)
		}
	}

	all := map[int]bool{}
	for r := range target.rows {
		all[r] = true
	}

	return all, true
}

// changedReadRows は、段階 i が書き換える・消す段階で、source が対象なら、対象の読む行のうち書き換えた・消した行の状態を、
// 行の番号から引く。ほかは nil。
func (s SQLStages) changedReadRows(i, source int) map[int]SQLRowState {
	st := s.stages[i]
	if source != 0 || st.kind != SQLStageUpdate && st.kind != SQLStageDelete {
		return nil
	}

	state := SQLRowUpdated
	if st.kind == SQLStageDelete {
		state = SQLRowDeleted
	}

	out := map[int]SQLRowState{}
	for _, row := range st.sets[0].rows {
		out[row.sourceRows[0]] = state
	}

	return out
}

// changedTableCard は、書き換える・消す段階 i の結果のカードを返す。対象の書き換えた後のテーブルで、対象の読む行を読む順に
// 並べ、書き換えた行は書き換えた後の値（書き換える前の値と、値が変わった列の番号を添える）、消した行は値を残して
// 消した行にし、ほかの行は印を付けない。行は limit までにする。
func (s SQLStages) changedTableCard(i, limit int) SQLCard {
	st := s.stages[i]
	target := s.stages[0].sets[readSetOf(s.stages[0], 0)]
	card := SQLCard{kind: SQLCardResult, source: -1, columns: target.Columns(), total: len(target.rows)}

	after := map[int][]SQLValue{}
	for _, row := range st.sets[0].rows {
		after[row.sourceRows[0]] = row.values
	}

	for r, row := range target.rows[:min(len(target.rows), limit)] {
		out := SQLCardRow{values: row.Values(), state: SQLRowPlain}

		switch values, ok := after[r]; {
		case !ok:
		case st.kind == SQLStageDelete:
			out.state = SQLRowDeleted
		default:
			out.state, out.values, out.before = SQLRowUpdated, slices.Clone(values), row.Values()
			out.changed = changedColumns(row.values, values)
		}

		card.rows = append(card.rows, out)
	}

	return card
}

func changedColumns(before, after []SQLValue) []int {
	out := []int{}

	for k := range before {
		if before[k] != after[k] {
			out = append(out, k)
		}
	}

	return out
}
