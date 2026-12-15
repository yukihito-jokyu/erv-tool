package domain

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// SQLMode は、SQL を流す MySQL の接続の sql_mode（@@SESSION.sql_mode）のうち、SQL の字句の読み方を変えるもの。
// erv は既定の sql_mode の読み方（" は文字列を囲み、文字列の中の \ は次の文字を逃がす）で字句に分けるので、
// 読み方の変わる文字を含む SQL は段階に分けない（check）。PostgreSQL ではゼロ値。
//
// https://dev.mysql.com/doc/refman/9.7/en/sql-mode.html の sql_mode のうち、字句の読み方を変えるのは次の 2 つ。
//   - ANSI_QUOTES：" を、文字列でなく名前を囲む引用符にする。ANSI は ANSI_QUOTES を含み、@@SESSION.sql_mode には
//     中のモードに広げて出る。
//   - NO_BACKSLASH_ESCAPES：文字列の中の \ を、逃がしでなくただの文字にする。
//
// ほかは字句の読み方を変えない。PIPES_AS_CONCAT（|| を文字をつなぐ演算子にする）は、|| を OR と同じく条件を分けない印に
// する（lexMySQLSelect）ので、句を分けずに 1 つの条件として流す。HIGH_NOT_PRECEDENCE・IGNORE_SPACE は式の読み方を
// 変えるが、段階の SQL は元の SQL の句をそのまま同じ接続で流すので、元の SQL と同じに読まれる。
type SQLMode struct {
	ansiQuotes         bool
	noBackslashEscapes bool
}

// NewSQLMode は、@@SESSION.sql_mode の値（モードの名前を , でつないだもの）から SQLMode を作る。
func NewSQLMode(text string) SQLMode {
	var m SQLMode

	for name := range strings.SplitSeq(text, ",") {
		switch strings.ToUpper(strings.TrimSpace(name)) {
		case "ANSI_QUOTES", "ANSI":
			m.ansiQuotes = true
		case "NO_BACKSLASH_ESCAPES":
			m.noBackslashEscapes = true
		}
	}

	return m
}

// check は、sql が、sql_mode で読み方の変わる文字（ANSI_QUOTES の "、NO_BACKSLASH_ESCAPES の \）を含めば誤りにする。
// 含まなければ、字句の読み方は既定の sql_mode と同じ。段階の SQL に erv が足す "erv:end" は、どちらで読んでも列の名前に
// なる（"…" の文字列も、AS の後では列の名前）。
func (m SQLMode) check(sql string) error {
	switch {
	case m.ansiQuotes && strings.Contains(sql, `"`):
		return fmt.Errorf("%w: sql_mode ANSI_QUOTES reads \" as a quote of names", ErrSQLStageUnsupported)
	case m.noBackslashEscapes && strings.Contains(sql, `\`):
		return fmt.Errorf("%w: sql_mode NO_BACKSLASH_ESCAPES reads \\ as an ordinary character", ErrSQLStageUnsupported)
	default:
		return nil
	}
}

// planMySQL は、MySQL の SELECT・UPDATE・DELETE を、PostgreSQL と同じ段階に分ける。MySQL の書き方の違いはここで扱う。
//
//   - パラメータは ? で、出てくる順に値を当てる。段階の SQL は元の SQL の一部を並べ直すので、? を出てくる順の番号の $k に
//     置き換えた SQL を段階に分け、段階の SQL ごとに $k を ? に戻し、その SQL に入った順に値を並べる（bindMySQLParams）。
//     句など画面に出す文字も ? に戻す。
//   - 区切りの列は NULL にする（selectSQL.sourceColumns）。外部結合で NULL で埋めうる項目の値が全部 NULL なら、行があるか
//     見分けられないものとする。
//   - UPDATE・DELETE には RETURNING が無いので、文を流した後に読み直した対象の表を、読む行と照らす（addMySQLChange）。
//
// PostgreSQL の読み方のままでは誤って分ける形（FULL は別名で FULL JOIN は無い、DELETE の USING は消す表の並び など）は、
// 理由を付けて 1 段階にする。
func planMySQL(sql string, params []SQLParam, mode SQLMode) (SQLStagePlan, error) {
	if err := mode.check(sql); err != nil {
		return SQLStagePlan{}, err
	}

	toks := lexMySQL(sql, MySQLVersion{})
	if err := checkMySQLText(sql, toks); err != nil {
		return SQLStagePlan{}, err
	}

	numbered, err := numberMySQLParams(sql, toks)
	if err != nil {
		return SQLStagePlan{}, err
	}

	ntoks := lexMySQLSelect(numbered)
	if wordErr := checkMySQLWords(ntoks); wordErr != nil {
		return SQLStagePlan{}, wordErr
	}

	plan, err := planStatement(numbered, ntoks, DialectMySQL)
	if err != nil {
		return SQLStagePlan{}, err
	}

	return restoreMySQLPlan(plan, sql, params), nil
}

// checkMySQLText は、実行コメント（/*! … */）か最適化のヒント（/*+ … */）か、$ で始まる名前があれば誤りにする。
// 字句の間の文字はコメントの種類ごとに読み、#・-- ・/* */ のコメントの中の /*! と /*+ は、ただの文字とする。
//
//   - 実行コメントの中は SQL として読むが、段階の SQL は句を切り出すので、開きと閉じの片方だけが段階の SQL に入りうる。
//   - 最適化のヒントは、SELECT・UPDATE・DELETE の語の直後（間は空白だけ）にあれば効き、SET_VAR などで値を変えうる。
//     段階の SQL は句を切り出すので、ヒントの効く段階と効かない段階ができる。ほかの所の /*+ は、ただのコメント。
//   - $ で始まる名前は、? を置き換えた $k と見分けられない。
func checkMySQLText(sql string, toks []sqlToken) error {
	prev := 0
	hinted := false

	for _, t := range append(slices.Clone(toks), sqlToken{start: len(sql), end: len(sql)}) {
		if err := checkMySQLGap(sql, prev, t.start, hinted); err != nil {
			return err
		}

		if t.kind == sqlTokenWord && strings.HasPrefix(t.word, "$") {
			return fmt.Errorf("%w: name starting with $ %s", ErrSQLStageUnsupported, sql[t.start:t.end])
		}

		hinted = t.kind == sqlTokenWord && (t.word == wordSelect || t.word == wordUpdate || t.word == wordDelete)
		prev = t.end
	}

	return nil
}

// checkMySQLGap は、字句の間の文字 sql[from:to]（空白とコメント）に、実行コメントの開きか、hinted（直前の字句が
// SELECT・UPDATE・DELETE）なら空白だけを挟んだ最適化のヒントがあれば誤りにする。
func checkMySQLGap(sql string, from, to int, hinted bool) error {
	for i := from; i < to; {
		switch {
		case strings.HasPrefix(sql[i:], "/*!"):
			return fmt.Errorf("%w: executable comment", ErrSQLStageUnsupported)
		case hinted && strings.HasPrefix(sql[i:], "/*+"):
			return fmt.Errorf("%w: optimizer hint", ErrSQLStageUnsupported)
		}

		next, _ := skipMySQLComment(sql, i, false, MySQLVersion{})
		if next == i {
			i++

			continue
		}

		hinted = false
		i = next
	}

	return nil
}

// numberMySQLParams は、sql の ? を、出てくる順の番号の $k（1 から）に置き換える。? の前後が名前の文字なら、置き換えると
// 名前とつながるので誤りにする。
func numberMySQLParams(sql string, toks []sqlToken) (string, error) {
	var b strings.Builder

	last, k := 0, 0

	for _, t := range toks {
		if !isMySQLParam(sql, t) {
			continue
		}

		if t.start > 0 && isIdentByte(sql[t.start-1]) || t.end < len(sql) && isIdentByte(sql[t.end]) {
			return "", fmt.Errorf("%w: ? next to a name", ErrSQLStageUnsupported)
		}

		k++

		b.WriteString(sql[last:t.start])
		b.WriteString("$" + strconv.Itoa(k))

		last = t.end
	}

	b.WriteString(sql[last:])

	return b.String(), nil
}

func isMySQLParam(sql string, t sqlToken) bool {
	return t.kind == sqlTokenOther && sql[t.start:t.end] == "?"
}

// lexMySQLSelect は、? を $k に置き換えた MySQL の SQL を字句に分ける（lexSelect の MySQL 版）。
//   - $k は sqlTokenParam にする。
//   - 最後の「;」を落とす。
//   - 「.」の直後に空白なしで続く語（c.left）は名前なので、語として読まない。
//   - || と XOR は、AND より弱く結び付くので、OR と同じく条件を AND で分けない印にする（MySQL の既定の sql_mode では
//     || は OR。sql_mode の PIPES_AS_CONCAT で文字をつなぐときも、条件を分けずに 1 つの段階で流すだけなので誤らない）。
func lexMySQLSelect(sql string) []sqlToken {
	toks := lexMySQL(sql, MySQLVersion{})
	for len(toks) > 0 && toks[len(toks)-1].kind == sqlTokenSemicolon {
		toks = toks[:len(toks)-1]
	}

	for i := range toks {
		t := &toks[i]

		switch {
		case t.kind == sqlTokenWord && strings.HasPrefix(t.word, "$"):
			n, err := strconv.Atoi(t.word[1:])
			if err == nil {
				t.kind, t.word, t.param = sqlTokenParam, "", n
			}

		case i >= 2 && toks[i-1].kind == sqlTokenDot && toks[i-1].end == t.start && qualifies(sql, toks[i-2]):
			t.word = ""
		case t.word == "XOR",
			i+1 < len(toks) && sql[t.start:t.end] == "|" && toks[i+1].start == t.end && sql[t.end:toks[i+1].end] == "|":
			t.word = "OR"
		}
	}

	return toks
}

// mysqlUnsupportedWords は、括弧の外にあれば段階に分けない語。どれも MySQL の予約語で、名前としては ` で囲まないと書けない。
// 索引のヒント（USE・FORCE・IGNORE INDEX）・PARTITION・LOCK IN SHARE MODE は FROM の項目と句の読み方を変え、
// STRAIGHT_JOIN は JOIN と同じ所に書ける。LOW_PRIORITY・IGNORE は UPDATE・DELETE の対象の前に書く。
var mysqlUnsupportedWords = []string{
	"USE", "FORCE", "IGNORE", wordPartition, "LOCK", "STRAIGHT_JOIN", "LOW_PRIORITY", "HIGH_PRIORITY",
}

// mysqlSelectModifiers は、SELECT の直後（DISTINCT・ALL の後）に書く修飾。DISTINCTROW は DISTINCT と同じだが、DISTINCT と
// してまとめる段階を読むので、分けない側に倒す。
var mysqlSelectModifiers = []string{
	"DISTINCTROW", "SQL_SMALL_RESULT", "SQL_BIG_RESULT", "SQL_BUFFER_RESULT", "SQL_NO_CACHE", "SQL_CALC_FOUND_ROWS",
}

const (
	wordFull  = "FULL"
	wordJoin  = "JOIN"
	wordLeft  = "LEFT"
	wordRight = "RIGHT"
)

// checkMySQLWords は、PostgreSQL の読み方では誤って分ける MySQL だけの書き方があれば誤りにする。
func checkMySQLWords(toks []sqlToken) error {
	if len(toks) == 0 {
		return nil
	}

	rowChange := toks[0].word == wordUpdate || toks[0].word == wordDelete
	depth := 0

	for i, t := range toks {
		depth += depthDelta(t)
		if depth != 0 {
			continue
		}

		switch {
		case slices.Contains(mysqlUnsupportedWords, t.word):
			return fmt.Errorf("%w: %s", ErrSQLStageUnsupported, t.word)
		// MySQL に FULL JOIN は無い。FULL は予約語でないので、o FULL JOIN c は o を FULL と名付けた内部結合になる。
		case t.word == wordFull && i+1 < len(toks) && (toks[i+1].word == wordJoin || toks[i+1].word == "OUTER"):
			return fmt.Errorf("%w: FULL is an alias in MySQL", ErrSQLStageUnsupported)
		case rowChange && (t.word == clauseOrder || t.word == clauseLimit):
			return fmt.Errorf("%w: ORDER BY or LIMIT in %s", ErrSQLStageUnsupported, toks[0].word)
		}
	}

	return checkMySQLSelectModifiers(toks)
}

// checkMySQLSelectModifiers は、SELECT の直後（DISTINCT・ALL の後）に mysqlSelectModifiers があれば誤りにする。
func checkMySQLSelectModifiers(toks []sqlToken) error {
	if toks[0].word != wordSelect {
		return nil
	}

	for _, t := range toks[1:] {
		switch {
		case t.word == wordDistinct || t.word == wordAll:
		case slices.Contains(mysqlSelectModifiers, t.word):
			return fmt.Errorf("%w: %s", ErrSQLStageUnsupported, t.word)
		default:
			return nil
		}
	}

	return nil
}

// checkMySQLAliases は、SQL 全体（副問い合わせ・WITH・派生表の中を含む）の FROM の項目の名前（別名・表の名前）に、大文字と
// 小文字の違いだけで重なるものがあれば誤りにする。MySQL（Linux）は表の別名の大文字と小文字を区別するが、erv は ` の有無に
// 依らず名前を小文字にそろえて比べる（selectSQL.refName）ので、別の項目を同じ項目と読んでしまう。外の O と副問い合わせの
// 中の o では、中の o が外の O を隠すと読み、O.k を外の項目の列にできない。
// 同じ書き方の名前の重なり（副問い合わせの中で外と同じ別名を定める）は、erv も MySQL と同じく内の項目を引くので、誤りにしない。
// PostgreSQL では誤りにしない。
func checkMySQLAliases(s selectSQL) error {
	if s.dialect != DialectMySQL {
		return nil
	}

	var items []scopeItem

	for _, sc := range s.scopes.scopes {
		for _, arm := range sc.arms {
			items = appendScopeItems(items, arm.from)
		}
	}

	spelled := map[string]string{}

	for _, item := range items {
		name := mysqlSpelling(item.src.ref)
		if prev, ok := spelled[item.src.refName]; ok && prev != name {
			return fmt.Errorf("%w: aliases %s that differ only in case", ErrSQLStageUnsupported, item.src.refName)
		}

		spelled[item.src.refName] = name
	}

	return nil
}

// appendScopeItems は、FROM の項目 f の、名前を引ける項目と、括弧の結合の中の項目を items に足す。
func appendScopeItems(items []scopeItem, f fromScope) []scopeItem {
	items = append(items, f.items...)
	for _, k := range slices.Sorted(maps.Keys(f.nested)) {
		items = appendScopeItems(items, f.nested[k])
	}

	return items
}

// mysqlSpelling は、FROM の項目を指す名前 ref（別名・表の名前。schema.table も）の最後の名前を、` を外して書いたとおりに返す。
func mysqlSpelling(ref string) string {
	toks := lexMySQL(ref, MySQLVersion{})
	if len(toks) == 0 {
		return ""
	}

	last := toks[len(toks)-1]

	return identifierValue(last, ref[last.start:last.end])
}

// restoreMySQLPlan は、? を $k に置き換えた SQL で分けた plan を、元の SQL sql の書き方に戻す。段階の SQL は $k を ? に
// 戻して値を並べ、句・FROM の項目・並べ方などの画面に出す文字は $k を ? に戻す。
func restoreMySQLPlan(plan SQLStagePlan, sql string, params []SQLParam) SQLStagePlan {
	plan.sql = sql

	for i := range plan.sources {
		plan.sources[i].relation, _ = bindMySQLParams(plan.sources[i].relation, nil)
	}

	for i := range plan.stages {
		st := &plan.stages[i]
		st.clause, _ = bindMySQLParams(st.clause, nil)
		st.order.limit, _ = bindMySQLParams(st.order.limit, nil)
		st.order.offset, _ = bindMySQLParams(st.order.offset, nil)

		for j := range st.order.keys {
			st.order.keys[j].expr, _ = bindMySQLParams(st.order.keys[j].expr, nil)
		}

		for j := range st.queries {
			q := &st.queries[j]
			q.sql, q.params = bindMySQLParams(q.sql, params)
		}
	}

	return plan
}

// bindMySQLParams は、text の $k を ? に戻し、? の順に、元の SQL の k 番目の値を並べて返す。params が無ければ値は返さない。
func bindMySQLParams(text string, params []SQLParam) (string, []SQLParam) {
	var (
		b   strings.Builder
		out []SQLParam
	)

	last := 0

	for _, t := range lexMySQLSelect(text) {
		if t.kind != sqlTokenParam {
			continue
		}

		b.WriteString(text[last:t.start])
		b.WriteString("?")

		if t.param <= len(params) {
			out = append(out, params[t.param-1])
		}

		last = t.end
	}

	b.WriteString(text[last:])

	return b.String(), out
}

// mysqlPrimaryKey は、UPDATE の対象の主キーの列を読む SQL。前と後の行を主キーで合わせる（updatedRows）。
const mysqlPrimaryKey = "SHOW KEYS FROM %s WHERE Key_name = 'PRIMARY'"

// mysqlChangeQueries は、MySQL の書き換える・消す段階で流す SQL を返す。MySQL には RETURNING が無いので、文 stmt を
// そのまま流し、rowChangeStages が後ろに付ける対象の読み直しと、読む行とを照らす。UPDATE は、前と後の行を合わせる主キーの
// 列を先に読む。
func mysqlChangeQueries(stmt string, target SQLSource, statement SQLStatementKind) []SQLStageSQL {
	queries := []SQLStageSQL{{sql: stmt}}
	if statement == SQLStatementUpdate {
		queries = slices.Insert(queries, 0, SQLStageSQL{sql: fmt.Sprintf(mysqlPrimaryKey, target.relation)})
	}

	return queries
}

// addMySQLChange は、MySQL の書き換える・消す段階 i を足す（addChange の MySQL 版）。results は、UPDATE なら主キーの列・
// 文・読み直した対象の表の 3 つ、DELETE なら文・読み直した対象の表の 2 つ。
// 書き換えた・消した行は、前の結合か条件の段階（無ければ読む段階）の行が指す、対象の読む行とする。読み直した表が、
// それを書き換えた・消した表と同じでなければ、ErrSQLStageMismatch を返す。
func (c *collector) addMySQLChange(i int, ps SQLPlannedStage, results []SQLQueryResult) error {
	if len(results) != len(ps.queries)+1 {
		return fmt.Errorf("%w: stage %d has %d results for %d queries and the table after them",
			ErrSQLStageMismatch, i+1, len(results), len(ps.queries))
	}

	read := c.stages[0]

	rs := readSetOf(read, 0)
	if rs < 0 {
		return fmt.Errorf("stage %d: %w: the target is not read", i+1, ErrSQLStageMismatch)
	}

	target := read.sets[rs]

	changed, ok := c.targetRows(i, target)
	if !ok {
		return fmt.Errorf("stage %d: %w: cannot tell which target rows the previous stage has", i+1,
			ErrSQLStageMismatch)
	}

	after := results[len(results)-1]

	parts, err := returnedParts(after.columns, target.columns, SQLStageDelete)
	if err != nil {
		return fmt.Errorf("stage %d: the table after the change: %w", i+1, err)
	}

	rows := make([][]SQLValue, 0, len(after.rows))
	for _, r := range after.rows {
		rows = append(rows, r[parts[0][0]:parts[0][1]])
	}

	var set SQLRowSet
	if ps.kind == SQLStageUpdate {
		set, err = updatedRows(target, changed, results[0], rows)
	} else {
		set, err = deletedRows(target, changed, rows)
	}

	if err != nil {
		return fmt.Errorf("stage %d: %w", i+1, err)
	}

	c.stages = append(c.stages, SQLStage{
		kind: ps.kind, clause: ps.clause, joined: ps.joined, lines: ps.lines, columns: ps.columns,
		sets: []SQLRowSet{set},
	})

	return nil
}

// deletedRows は、対象の読む行 target のうち changed の行を消した行にする。読み直した表 after が、target から changed を除いた
// ものと、重なりを数えて同じでなければ（自己参照の外部キーの CASCADE やトリガーが別の行も変えた）、ErrSQLStageMismatch を
// 返す。全く同じ値の行の一部だけを消したときは、どの行を消したか見分けられないので、ErrSQLStageMismatch を返す。
func deletedRows(target SQLRowSet, changed map[int]bool, after [][]SQLValue) (SQLRowSet, error) {
	left := map[string]int{}
	gone := map[string]int{}
	all := map[string]int{}

	for r, row := range target.rows {
		key := valuesKey(row.values)
		all[key]++

		if changed[r] {
			gone[key]++
		} else {
			left[key]++
		}
	}

	for key, n := range gone {
		if n != all[key] {
			return SQLRowSet{}, fmt.Errorf("%w: only some of the identical target rows are changed",
				ErrSQLStageMismatch)
		}
	}

	for _, values := range after {
		left[valuesKey(values)]--
	}

	for _, n := range left {
		if n != 0 {
			return SQLRowSet{}, fmt.Errorf("%w: the target table after the change differs from the changed rows",
				ErrSQLStageMismatch)
		}
	}

	return changedSet(target, changed, func(r int) []SQLValue { return target.rows[r].values }), nil
}

// updatedRows は、対象の読む行 target のうち changed の行を、読み直した表 after の、主キーの同じ行の値に書き換えた行にする。
// keys は、対象の主キーの列を読んだ結果（SHOW KEYS）。
// 主キーが無い・読む列に無いときは、前と後の行を合わせられないので ErrSQLStageMismatch を返す。読む行の主キーの行が after に
// 無い（主キーを書き換えた）か、changed でない行の値が変わった（トリガーなどが別の行も変えた）ときも、ErrSQLStageMismatch を
// 返す。MySQL は主キーの重なりを 1 行ごとに確かめるので、書き換えた行の主キーが入れ替わったまま、どの主キーも残ることは無い。
func updatedRows(
	target SQLRowSet, changed map[int]bool, keys SQLQueryResult, after [][]SQLValue,
) (SQLRowSet, error) {
	cols, err := primaryKeyColumns(target, keys)
	if err != nil {
		return SQLRowSet{}, err
	}

	key := func(values []SQLValue) string {
		picked := make([]SQLValue, 0, len(cols))
		for _, k := range cols {
			picked = append(picked, values[k])
		}

		return valuesKey(picked)
	}

	byKey := map[string][]SQLValue{}
	for _, values := range after {
		byKey[key(values)] = values
	}

	if len(byKey) != len(after) || len(after) != len(target.rows) {
		return SQLRowSet{}, fmt.Errorf("%w: the target table after the change has %d rows, not %d", ErrSQLStageMismatch,
			len(after), len(target.rows))
	}

	newValues := map[int][]SQLValue{}

	for r, row := range target.rows {
		values, ok := byKey[key(row.values)]

		switch {
		case !ok:
			return SQLRowSet{}, fmt.Errorf("%w: a target row has a different primary key after the change",
				ErrSQLStageMismatch)
		case !changed[r] && valuesKey(values) != valuesKey(row.values):
			return SQLRowSet{}, fmt.Errorf("%w: rows the sql did not target changed", ErrSQLStageMismatch)
		}

		newValues[r] = values
	}

	return changedSet(target, changed, func(r int) []SQLValue { return newValues[r] }), nil
}

// primaryKeyColumns は、SHOW KEYS の結果 keys から、主キーの列の、target の列の番号を、主キーの順に返す。
func primaryKeyColumns(target SQLRowSet, keys SQLQueryResult) ([]int, error) {
	name := slices.Index(keys.columns, "Column_name")
	seq := slices.Index(keys.columns, "Seq_in_index")

	if name < 0 || seq < 0 || len(keys.rows) == 0 {
		return nil, fmt.Errorf("%w: the target has no primary key to match rows before and after the change",
			ErrSQLStageMismatch)
	}

	type part struct{ seq, col int }

	parts := make([]part, 0, len(keys.rows))

	for _, r := range keys.rows {
		n, err := strconv.Atoi(r[seq].text)
		k := slices.IndexFunc(target.columns, func(c SQLColumn) bool { return strings.EqualFold(c.name, r[name].text) })

		if err != nil || r[name].null || k < 0 {
			return nil, fmt.Errorf("%w: the primary key is not among the target columns", ErrSQLStageMismatch)
		}

		parts = append(parts, part{seq: n, col: k})
	}

	slices.SortFunc(parts, func(a, b part) int { return a.seq - b.seq })

	cols := make([]int, 0, len(parts))
	for _, p := range parts {
		cols = append(cols, p.col)
	}

	return cols, nil
}

// changedSet は、対象の読む行 target のうち changed の行を、読む順に、values の値で並べた行の集まりにする。
func changedSet(target SQLRowSet, changed map[int]bool, values func(r int) []SQLValue) SQLRowSet {
	set := SQLRowSet{source: -1, columns: slices.Clone(target.columns)}

	for _, r := range slices.Sorted(maps.Keys(changed)) {
		refs := []int{r}

		set.rows = append(set.rows, SQLStageRow{
			values: slices.Clone(values(r)), sourceRows: refs, unknown: make([]bool, len(refs)),
		})
	}

	return set
}
