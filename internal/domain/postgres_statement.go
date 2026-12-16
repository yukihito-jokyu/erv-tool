package domain

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// PostgresStatement は、SQL を PostgreSQL の文に分けた 1 つ。
type PostgresStatement struct {
	sql  string
	line int
	// copyLine は、COPY … FROM STDIN の文なら、分ける前の SQL の中で COPY が始まる行。ほかの文なら 0。
	copyLine int
	// controlsTx は、文がトランザクションを開け閉めすること。
	controlsTx bool
	// empty は、文に「;」のほかの字句が無いこと。
	empty   bool
	nonUTF8 bool
	// converted は、サーバーが文を client_encoding から server_encoding に直すこと。
	converted bool
	// lowersNonASCII は、サーバーが、引用符の無い名前の ASCII の外のバイトを、ロケールで小文字にしうること。
	lowersNonASCII bool
}

// OnConnection は、文を、文字コードが serverEncoding（server_encoding）のサーバーに、clientEncoding（client_encoding）の
// 接続で流すものにして返す。lowersNonASCII は、サーバーが引用符の無い名前の ASCII の外のバイトを小文字にしうること
// （1 バイトの文字コードで、lc_ctype が C でない）。erv が SQL から名前のバイトを決められなければ、分からない名前にする
// （unknownName・changedName）。文字コードが空なら、UTF8 でなく、client_encoding と違うとみなす。
// どちらかが SQL_ASCII なら、PostgreSQL は文を直さない。
func (s PostgresStatement) OnConnection(serverEncoding, clientEncoding string, lowersNonASCII bool) PostgresStatement {
	s.nonUTF8 = serverEncoding != "UTF8"
	s.converted = serverEncoding == "" || clientEncoding == "" ||
		(clientEncoding != serverEncoding && clientEncoding != sqlASCII && serverEncoding != sqlASCII)
	s.lowersNonASCII = lowersNonASCII

	return s
}

const sqlASCII = "SQL_ASCII"

// SQL は文を返す。分ける前の SQL の一部を、そのまま切り出したもの。
func (s PostgresStatement) SQL() string {
	return s.sql
}

// Line は、分ける前の SQL の中で、文が始まる行（1 から）を返す。
func (s PostgresStatement) Line() int {
	return s.line
}

// CopyFromStdinLine は、文が COPY … FROM STDIN なら、分ける前の SQL の中で COPY が始まる行を返す。ほかの文なら 0。
// COPY … FROM STDIN は、文の後ろにデータを送るまで終わらない。
func (s PostgresStatement) CopyFromStdinLine() int {
	return s.copyLine
}

// ControlsTransaction は、文がトランザクションを開け閉めする（BEGIN・START TRANSACTION・COMMIT・ROLLBACK・END・ABORT・
// PREPARE TRANSACTION で始まる）かを返す。PREPARE <名前> AS … は入らない。
// 文の先頭の語で見るので、BEGIN ATOMIC … END の関数、CASE … END、DO の本体の BEGIN … END は入らない。
// ROLLBACK [WORK | TRANSACTION] TO は、セーブポイントまで戻すだけでトランザクションを閉じないので入らない。
// SAVEPOINT・RELEASE も入らない。
func (s PostgresStatement) ControlsTransaction() bool {
	return s.controlsTx
}

// Empty は、文に「;」のほかの字句が無い（空白とコメントだけの）かを返す。
// PostgreSQL は、1 つの問い合わせの中の空の文には結果を返さない（問い合わせ全体が空なら、空の結果を 1 つ返す）。
func (s PostgresStatement) Empty() bool {
	return s.empty
}

// Verb は、文の最初の字句が語なら、その語を大文字で返す。語でなければ空。
func (s PostgresStatement) Verb() string {
	toks := lexPostgresN(s.sql, 1)
	if len(toks) == 0 {
		return ""
	}

	return toks[0].word
}

// CopiesIn は、文が行を足す COPY（COPY … FROM）かを返す。COPY … TO と COPY (問い合わせ) TO は偽。
// テーブルの名前に引用符の無い FROM・TO は書けないので、括弧の外の最初の FROM か TO で見分ける。
func (s PostgresStatement) CopiesIn() bool {
	toks := lexPostgres(s.sql)
	if len(toks) == 0 || toks[0].word != wordCopy {
		return false
	}

	depth := 0

	for _, t := range toks[1:] {
		switch {
		case t.kind == sqlTokenOpen:
			depth++
		case t.kind == sqlTokenClose:
			depth--
		case depth == 0 && (t.word == clauseFrom || t.word == "TO"):
			return t.word == clauseFrom
		}
	}

	return false
}

// UpdatesOnConflict は、文が、ぶつかった行を直す INSERT（括弧の外に ON CONFLICT … DO UPDATE を持つ）かを返す。
// PostgreSQL は、足した行と直した行を合わせた数を INSERT 0 n で返すので、足したか直したかを区別できない。
func (s PostgresStatement) UpdatesOnConflict() bool {
	toks := lexPostgres(s.sql)
	if len(toks) == 0 || (toks[0].word != wordInsert && toks[0].word != wordWith) {
		return false
	}

	depth, conflict := 0, false

	for i, t := range toks {
		switch {
		case t.kind == sqlTokenOpen:
			depth++
		case t.kind == sqlTokenClose:
			depth--
		case depth != 0 || i == 0:
		case t.word == "CONFLICT" && toks[i-1].word == "ON":
			conflict = true
		case conflict && t.word == wordUpdate && toks[i-1].word == "DO":
			return true
		}
	}

	return false
}

// NestsRowChange は、文が、括弧の中に行を変える文（データを変える CTE の WITH x AS (UPDATE …) や、
// WITH x AS (WITH y AS (…) DELETE …)、COPY (DELETE … RETURNING …) TO）を持ちうるかを返す（headsRowChange）。
// 括弧の中の文が変えた行は、外の文のコマンドタグに出ない。括弧の外（深さ 0）の文の頭で始まる文の行はタグに出るので見ない。
func (s PostgresStatement) NestsRowChange() bool {
	return headsRowChange(lexPostgres(s.sql), 1)
}

// AnalyzesRowChange は、文が、行を変えうる文を流して計画を見る EXPLAIN ANALYZE かを返す。
// 見るのは、EXPLAIN [ANALYZE] [VERBOSE] <文> と EXPLAIN (<オプション>, …) <文> の形。
// ANALYZE（英国式の綴りも）に false・off・0 を付けたものは流さないので偽。<文> が EXECUTE か、<文> のどこかの文の頭で
// 行を変える文が始まりうれば（headsRowChange）真。EXPLAIN のタグには、変えた行の数が出ない。
func (s PostgresStatement) AnalyzesRowChange() bool {
	toks := lexPostgres(s.sql)
	if len(toks) < 2 || toks[0].word != wordExplain {
		return false
	}

	analyze, i := explainOptions(s.sql, toks)
	if !analyze || i >= len(toks) {
		return false
	}

	return toks[i].word == wordExecute || headsRowChange(toks[i:], 0)
}

// PostgresTransactionStep は、文がトランザクションをどう進めるか。
type PostgresTransactionStep int

const (
	// PostgresTxNone は、トランザクションを進めない文。
	PostgresTxNone PostgresTransactionStep = iota
	// PostgresTxBegin は、BEGIN・START TRANSACTION。
	PostgresTxBegin
	// PostgresTxCommit は、COMMIT・END・PREPARE TRANSACTION。
	PostgresTxCommit
	// PostgresTxRollback は、ROLLBACK・ABORT。
	PostgresTxRollback
	// PostgresTxSavepoint は、SAVEPOINT <名前>。
	PostgresTxSavepoint
	// PostgresTxRelease は、RELEASE [SAVEPOINT] <名前>。
	PostgresTxRelease
	// PostgresTxRollbackTo は、ROLLBACK [WORK | TRANSACTION] TO [SAVEPOINT] <名前>。
	PostgresTxRollbackTo
)

// TransactionStep は、文がトランザクションをどう進めるかと、セーブポイントの文ならその名前を返す。
// 名前は、PostgreSQL が比べるときの形（引用符を解き、引用符の無いものは ASCII の英字を小文字にしたもの）にする。
// 名前が読めなければ（解けない U&"…" など）空にする。PostgreSQL は空の名前を受け付けないので、空は分からない名前を表す。
// COMMIT PREPARED・ROLLBACK PREPARED は、ほかのトランザクションを閉じる文なので PostgresTxNone。
func (s PostgresStatement) TransactionStep() (PostgresTransactionStep, string) {
	toks := lexPostgresN(s.sql, maxTransactionTokens)
	if len(toks) == 0 {
		return PostgresTxNone, ""
	}

	rest := toks[1:]
	word := func(i int) string {
		if i < len(rest) {
			return rest[i].word
		}

		return ""
	}

	switch toks[0].word {
	case "BEGIN", "START":
		return PostgresTxBegin, ""
	case "END":
		return PostgresTxCommit, ""
	case "COMMIT", "ABORT":
		if word(0) == "PREPARED" {
			return PostgresTxNone, ""
		}

		if toks[0].word == "ABORT" {
			return PostgresTxRollback, ""
		}

		return PostgresTxCommit, ""

	case "PREPARE":
		if word(0) == "TRANSACTION" {
			return PostgresTxCommit, ""
		}

	case wordSavepoint:
		return PostgresTxSavepoint, s.savepointName(rest)
	case "RELEASE":
		// 後ろに名前が続かない SAVEPOINT は、セーブポイントの名前。
		if word(0) == wordSavepoint && startsName(rest, 1) {
			rest = rest[1:]
		}

		return PostgresTxRelease, s.savepointName(rest)

	case "ROLLBACK":
		return s.rollbackStep(rest)
	}

	return PostgresTxNone, ""
}

// PostgresNameChange は、文が、テーブルの名前の引き方をどう変えうるか。
type PostgresNameChange struct {
	// All は、どの名前の引き方も変えうること（search_path を変える SET、スキーマを作る・消す文、DO など）。
	All bool
	// Unqualified は、スキーマを書いていない名前の引き方を、どれも変えうること。名前を書いていないもの（パーティションなど）を
	// 消す文は、search_path の前のスキーマのものを消して、後ろのスキーマの同じ名前のものを引かせうる。スキーマを書いた名前は、
	// 消えたものを引けなくなるだけで、別のものを引かない。
	Unqualified bool
	// Names は、作るか、消すか、名前やスキーマを変える、pg_class に入るもの（テーブル・ビュー・インデックス・シーケンス・型）
	// の名前。
	Names []PostgresRelation
}

// PostgresRelation は、pg_class に入るものの名前。どちらも、PostgreSQL が引くときの形（TargetName と同じ形）にしたもの。
type PostgresRelation struct {
	// Schema は、スキーマ。一時表は pg_temp。分からなければ（search_path のどこかか、対象のバイトが分からなければ）空。
	Schema string
	// Name は、スキーマを除いた最後の部分。行を変える文の対象（TargetName）では、バイトが分からなければ空。
	Name string
}

// allNamesVerbs は、どの名前の引き方も変えうる文の最初の語。DO・CALL・EXECUTE は、中で何をするかが分からない。
var allNamesVerbs = []string{"DISCARD", "IMPORT", "DO", wordCall, wordExecute}

// lookupSettings は、テーブルの名前の引き方を変える設定。role と session_authorization は、search_path の $user と、
// search_path のうち使えるスキーマを変える。
var lookupSettings = []string{"search_path", "role", "session_authorization"}

// tempWords は、一時表を作ることを表す語。
var tempWords = []string{"TEMP", "TEMPORARY"}

// relationKinds は、CREATE・DROP・ALTER の後ろの、pg_class に入るものの種類の語。
var relationKinds = []string{wordTable, "VIEW", wordIndex, "SEQUENCE", "TYPE"}

// allNamesKinds は、CREATE・DROP・ALTER の後ろの、どのテーブルを作るか消すかが名前から分からないものの種類の語。
var allNamesKinds = []string{wordSchema, "EXTENSION", "OWNED"}

// objectModifiers は、CREATE・DROP・ALTER と、ものの種類の語の間に書ける語。
var objectModifiers = []string{
	"OR",
	"REPLACE",
	"TEMP",
	"TEMPORARY",
	wordUnlogged,
	"GLOBAL",
	wordLocal,
	"RECURSIVE",
	"MATERIALIZED",
	"FOREIGN",
	"UNIQUE",
}

// namePrefixes は、ものの種類の語と、ものの名前の間に書ける語。
var namePrefixes = []string{"IF", "NOT", "EXISTS", "CONCURRENTLY", wordOnly}

// NameChange は、文が、テーブルの名前の引き方をどう変えうるかを返す。
// 1 つの問い合わせの後ろにこういう文があると、流した後に引いた前の文のテーブルは、流したときのものと違うかもしれない。
// 最初の語が allNamesVerbs のどれかか、set_config を呼ぶか、pg_settings を書き換えるか、lookupSettings の設定を変える
// SET・RESET か、スキーマ・拡張を作る・消す・変える文は、All を真にする。テーブル以外の DROP … CASCADE も All を真にする。
// pg_class に入るものを作る・消す文（括弧で囲んだものも含めて SELECT … INTO を含む）と、その名前かスキーマを変える ALTER
// （RENAME TO・SET SCHEMA）は、Names にその名前を入れる。名前が読めなければ All を真にする。EXPLAIN ANALYZE は、流す文で見る。
// DROP TABLE と、ALTER … DROP COLUMN … CASCADE などは、パーティションや、CASCADE なら継承の子と頼るビューなど、名前を
// 書いていないものも消すので、Unqualified も真にする。
func (s PostgresStatement) NameChange() PostgresNameChange {
	toks := executedTokens(s.sql, lexPostgres(s.sql))
	for len(toks) > 0 && toks[0].kind == sqlTokenOpen {
		toks = toks[1:]
	}

	if len(toks) == 0 {
		return PostgresNameChange{}
	}

	switch verb := toks[0].word; {
	case slices.Contains(allNamesVerbs, verb), callsSetConfig(s.sql, toks), writesSettings(s.sql, toks):
		return PostgresNameChange{All: true}
	case verb == wordSet || verb == "RESET":
		return PostgresNameChange{All: setsLookup(s.sql, toks)}
	case verb == wordSelect || verb == wordWith:
		return s.selectInto(toks)
	case verb == wordCreate || verb == wordDrop || verb == wordAlter:
		return s.relationChange(toks)
	}

	return PostgresNameChange{}
}

// eventTriggerVerbs は、イベントトリガーを動かしうる文の最初の語。PostgreSQL の文書の Event Trigger Firing Matrix にある文。
var eventTriggerVerbs = []string{
	wordCreate, wordAlter, wordDrop, "COMMENT", "GRANT", "REVOKE", "SECURITY", "IMPORT", "REFRESH", "REINDEX",
}

// FiresEventTriggers は、文がイベントトリガー（ddl_command_start・sql_drop など）を動かしうるかを返す。イベントトリガーは
// 何でもできるので、これを流すと、どの名前の引き方も変わりうる。テーブルを作る SELECT … INTO も動かす。
func (s PostgresStatement) FiresEventTriggers() bool {
	toks := executedTokens(s.sql, lexPostgres(s.sql))
	for len(toks) > 0 && toks[0].kind == sqlTokenOpen {
		toks = toks[1:]
	}

	switch {
	case len(toks) == 0:
		return false
	case toks[0].word == wordSelect || toks[0].word == wordWith:
		c := s.selectInto(toks)

		return c.All || len(c.Names) > 0
	}

	return slices.Contains(eventTriggerVerbs, toks[0].word)
}

var eventTriggerKind = []string{"EVENT", "TRIGGER"}

// ChangesEventTriggers は、文がイベントトリガーを作るか、変えるか、消すかを返す。
func (s PostgresStatement) ChangesEventTriggers() bool {
	toks := lexPostgresN(s.sql, len(eventTriggerKind)+1)
	if len(toks) <= len(eventTriggerKind) || !slices.Contains([]string{wordCreate, wordAlter, wordDrop}, toks[0].word) {
		return false
	}

	for i, w := range eventTriggerKind {
		if toks[i+1].word != w {
			return false
		}
	}

	return true
}

var functionVerbs = []string{
	wordSelect, wordWith, wordValues, wordTable, wordCall, wordExecute, "DO", wordExplain, wordFetch, "MOVE", wordCopy,
	"REFRESH",
}

// CallsFunctions は、文が利用者の関数を呼びうるかを返す。関数は、イベントトリガーを作ってから消しうる。
// 問い合わせを流す DDL（SELECT … INTO・CREATE TABLE … AS・CREATE MATERIALIZED VIEW・REFRESH MATERIALIZED VIEW）も真とする。
// 式を評価する文（ALTER と、索引か FOR VALUES の境界を持つ CREATE と、行を変える文。主の文が行を変える WITH と、
// COPY … FROM を含む）は、関数の呼び出しと読める字句か演算子があれば真とする（callsInExpression）。ほかの CREATE の式
// （列の DEFAULT・CHECK など）は、作るときには評価しない。行トリガーと列の既定値の中の関数は読まない。
func (s PostgresStatement) CallsFunctions() bool {
	toks := lexPostgres(s.sql)
	for len(toks) > 0 && toks[0].kind == sqlTokenOpen {
		toks = toks[1:]
	}

	switch {
	case len(toks) == 0:
		return false
	case toks[0].word == wordCreate:
		return createsFromQuery(toks) || (createEvaluates(toks) && callsInExpression(s.sql, toks))
	case toks[0].word == wordAlter, slices.Contains(rowChangeVerbs, toks[0].word),
		toks[0].word == wordWith && changesRowsAfterWith(toks), s.CopiesIn():
		return callsInExpression(s.sql, toks)
	}

	return slices.Contains(functionVerbs, toks[0].word)
}

// SetsTransaction は、文が今のトランザクションの特性を決める SET（SET [LOCAL | SESSION] TRANSACTION … と、
// transaction_isolation などの transaction_ で始まる設定の SET）かを返す。PostgreSQL は、トランザクションの中で問い合わせを
// 流した後にこれを流すと、分離レベルなどを変えるものを誤りにする。引用符で囲んだ設定の名前は読まずに、真とする。
func (s PostgresStatement) SetsTransaction() bool {
	toks := lexPostgresN(s.sql, maxSetTransactionTokens)
	if len(toks) < 2 || toks[0].word != wordSet {
		return false
	}

	if toks[1].word == wordLocal || toks[1].word == wordSession {
		toks = toks[1:]
	}

	return len(toks) > 1 && (toks[1].word == "" || strings.HasPrefix(toks[1].word, "TRANSACTION"))
}

// TargetName は、Target のテーブルの名前の最後の部分（スキーマを除いたもの）を、PostgreSQL が引くときの形
// （引用符を解き、引用符の無いものは ASCII の英字を小文字にしたもの）で返す。読めないか、erv が名前のバイトを
// PostgreSQL と同じに作れなければ空。
func (s PostgresStatement) TargetName() string {
	target, _ := s.targetRelation()

	return target.Name
}

// NameChangeAtTransactionEnd は、文を流したトランザクションが終わるときに、テーブルの名前の引き方がどう変わりうるかを返す。
// lookupSettings の設定を変える SET LOCAL と set_config は、トランザクションが終わると設定が戻るので All を真にする。
// 中で何をするかが分からない DO・CALL・EXECUTE も All を真にする。
// CREATE … TEMP TABLE … ON COMMIT DROP は、トランザクションが終わるとテーブルが消えるので、Names にその名前を入れる。
// 消すときは CASCADE と同じく、頼る一時のビューや継承の子など、名前を書いていないものも消すので、Unqualified も真にする。
// 前に流した文のテーブルを、トランザクションが終わった後に引くと、流したときのものと違うかもしれない。
func (s PostgresStatement) NameChangeAtTransactionEnd() PostgresNameChange {
	toks := executedTokens(s.sql, lexPostgres(s.sql))

	switch {
	case len(toks) == 0:
		return PostgresNameChange{}
	case toks[0].word == "DO", toks[0].word == wordCall, toks[0].word == wordExecute, callsSetConfig(s.sql, toks):
		return PostgresNameChange{All: true}
	case len(toks) > 1 && toks[0].word == wordSet && toks[1].word == wordLocal:
		return PostgresNameChange{All: setsLookup(s.sql, toks)}
	case toks[0].word == wordCreate && dropsOnCommit(toks):
		c := s.relationChange(toks)
		c.Unqualified = !c.All

		return c
	}

	return PostgresNameChange{}
}

// Covers は、c が、文 st の対象のテーブル（Target）の引き方を変えうるかを返す。c の名前が対象の名前と同じか、対象の名前が
// 分からないもので、どちらかのスキーマが分からないか、スキーマも同じなら覆う。一時表のスキーマ（pg_temp と
// pg_temp_<番号>）は同じとみなす。Unqualified なら、スキーマを書いていない対象も覆う。
func (c PostgresNameChange) Covers(st PostgresStatement) bool {
	if c.All {
		return true
	}

	target, ok := st.targetRelation()
	if !ok {
		return false
	}

	return (c.Unqualified && target.Schema == "") || slices.ContainsFunc(c.Names, func(r PostgresRelation) bool {
		return (target.Name == "" || r.Name == target.Name) &&
			(r.Schema == "" || target.Schema == "" || sameSchema(r.Schema, target.Schema))
	})
}

// With は、c と o を合わせた変化を返す。
func (c PostgresNameChange) With(o PostgresNameChange) PostgresNameChange {
	if c.All || o.All {
		return PostgresNameChange{All: true}
	}

	return PostgresNameChange{Unqualified: c.Unqualified || o.Unqualified, Names: slices.Concat(c.Names, o.Names)}
}

// maxTargetTokens は、Target が読む、文の先頭の字句の数の上限。
// COPY の列の並び（テーブルの列は 1600 まで。名前と「,」で 3200 字句）の後ろの FROM まで読める数にする。
const maxTargetTokens = 3300

const (
	wordInto      = "INTO"
	wordUnlogged  = "UNLOGGED"
	wordCopy      = "COPY"
	wordWith      = "WITH"
	wordSet       = "SET"
	wordValues    = "VALUES"
	wordUsing     = "USING"
	wordBetween   = "BETWEEN"
	wordDistinct  = "DISTINCT"
	wordCase      = "CASE"
	wordAlter     = "ALTER"
	wordTable     = "TABLE"
	wordIndex     = "INDEX"
	wordPartition = "PARTITION"
	wordSavepoint = "SAVEPOINT"
	wordLocal     = "LOCAL"
	wordSession   = "SESSION"
	wordExplain   = "EXPLAIN"
	wordCall      = "CALL"
	wordFetch     = "FETCH"
	wordSchema    = "SCHEMA"
	wordSelect    = "SELECT"
	wordCreate    = "CREATE"
	wordDrop      = "DROP"
	// maxTransactionTokens は、TransactionStep が読む、文の先頭の字句の数。ROLLBACK WORK TO SAVEPOINT <名前> の 5 つ。
	maxTransactionTokens    = 5
	maxSetTransactionTokens = 3
	wordInsert              = "INSERT"
	wordUpdate              = "UPDATE"
	wordDelete              = "DELETE"
	wordMerge               = "MERGE"
	wordExecute             = "EXECUTE"
	// wordOnly は、継承の子のテーブルを含めないことを表す語。対象のテーブルの前に書ける。
	wordOnly = "ONLY"
	// tempSchema は、一時表のスキーマの名前。接続ごとのスキーマは、後ろに _<番号> が付く。
	tempSchema = "pg_temp"
)

// targetLeads は、行を変える文の最初の語ごとに、対象のテーブルの前に来る語の並び。
// 各段は、その位置に来てよい語で、空の語があれば、その段を飛ばしてよい。
var targetLeads = map[string][][]string{
	wordInsert: {{wordInto}},
	wordUpdate: {{wordOnly, ""}},
	wordDelete: {{"FROM"}, {wordOnly, ""}},
	wordMerge:  {{wordInto}, {wordOnly, ""}},
	"TRUNCATE": {{wordTable, ""}, {wordOnly, ""}},
	wordCopy:   {},
}

// Target は、行を変える文の対象のテーブルを、文に書いたまま（引用符・スキーマを含めて）返す。読めないか、
// PostgreSQL が文字の途中で切るかもしれない名前（unknownName）を含めば空。PostgreSQL が文字の途中で切った名前は、
// UTF-8 として読めない。読むのは次の形だけで、WITH で始まる文などは読まない。
//
//	INSERT INTO <テーブル>
//	UPDATE [ONLY] <テーブル>
//	DELETE FROM [ONLY] <テーブル>
//	MERGE INTO [ONLY] <テーブル>
//	TRUNCATE [TABLE] [ONLY] <テーブル>   （テーブルが 1 つのときだけ）
//	COPY <テーブル> [(<列>, …)] FROM
func (s PostgresStatement) Target() string {
	toks := lexPostgresN(s.sql, maxTargetTokens)
	if len(toks) == 0 {
		return ""
	}

	lead, ok := targetLeads[toks[0].word]
	if !ok {
		return ""
	}

	i, ok := skipLead(toks, lead)
	if !ok {
		return ""
	}

	next := qualifiedName(toks, i)
	if next == i || !targetEnds(s.sql, toks, next) ||
		slices.ContainsFunc(toks[i:next], func(t sqlToken) bool { return s.unknownName(s.sql, t) }) {
		return ""
	}

	return s.sql[toks[i].start:toks[next-1].end]
}

// targetRelation は、Target のテーブルのスキーマと名前を、PostgreSQL が引くときの形で返す。スキーマを書いていないか、
// erv がスキーマや名前のバイトを PostgreSQL と同じに作れなければ（nameOf）、そこは空。Target が読めなければ ok は偽。
func (s PostgresStatement) targetRelation() (PostgresRelation, bool) {
	target := s.Target()
	if target == "" {
		return PostgresRelation{}, false
	}

	toks := lexPostgres(target)
	r := PostgresRelation{}
	r.Name, _ = s.nameOf(target, toks[len(toks)-1])

	if n := len(toks); n > 2 && toks[n-2].kind == sqlTokenDot {
		r.Schema, _ = s.nameOf(target, toks[n-3])
	}

	return r, true
}

// SplitPostgresSQL は、sql を PostgreSQL の文に分ける。文は「;」で終わる。
// 文字列（'…'・E'…'）、引用符で囲んだ名前、コメント（-- と、入れ子にできる /* */）、ドル引用符（$$…$$・$tag$…$tag$）、
// 括弧の中、SQL で書いた関数と手続きの本体（CREATE [OR REPLACE] FUNCTION・PROCEDURE の括弧の外の BEGIN ATOMIC … END）の中の「;」では分けない。
// COPY … FROM STDIN の文には、psql と同じく、後ろのデータの行を「\.」だけの行まで（無ければ終わりまで）入れる。
//
// 文は sql をそのまま切り出し、つなぐと sql に戻る。文と文の間の空白とコメントは前の文の後ろに付け、
// 最後の文の後ろの空白とコメントも最後の文に付ける。SQL の無い sql（空・コメントだけ）は、そのまま 1 つの文にする。
func SplitPostgresSQL(sql string) []PostgresStatement {
	sp := postgresSplitter{sql: sql, line: 1}

	for i := 0; i < len(sql); {
		i = sp.next(i)
	}

	sp.emit(len(sql))

	return sp.stmts
}

// postgresSplitter は、SplitPostgresSQL の途中の状態。
type postgresSplitter struct {
	sql   string
	stmts []PostgresStatement
	// start は、まだ切り出していない文の始まり。line はその行。
	start int
	line  int
	// ended は、文が「;」で終わり、次の文の始まりを待っていること。
	ended bool
	// depth は閉じていない括弧の数。atomic は、BEGIN ATOMIC の本体の中にいること。
	depth  int
	atomic bool
	// bodyStart は、BEGIN ATOMIC の本体の中で、すぐ前の字句が ATOMIC か「;」であること。
	bodyStart bool
	// prev は、すぐ前の字句が語ならその語。語でなければ空。
	prev string
	// tokens は、文の中の字句の数。
	tokens int
	// copyAt は、文が COPY で始まるなら、その sql の中の位置。fromStdin は、その文が括弧の外に FROM STDIN を持つこと。
	copyAt    int
	isCopy    bool
	fromStdin bool
	// head は、文の先頭から続く語（小文字、maxHeadWords まで）。語でない字句の後ろの語は入れない。
	head []string
}

// next は、sql[i] から始まる字句を 1 つ読み（lexPostgresOne）、その後ろの位置を返す。
func (sp *postgresSplitter) next(i int) int {
	tok, end := lexPostgresOne(sp.sql, i)
	if tok.end == tok.start {
		return end
	}

	sp.begin(i)

	switch {
	case tok.kind == sqlTokenWord:
		sp.word(i, tok.word)

		return end

	case tok.kind == sqlTokenOpen:
		sp.depth++
	case tok.kind == sqlTokenClose:
		sp.depth = max(sp.depth-1, 0)
	case tok.kind == sqlTokenSemicolon && sp.atomic:
		end = sp.token(end)
		sp.bodyStart = true

		return end

	case tok.kind == sqlTokenSemicolon && sp.depth == 0:
		sp.ended = true

		if sp.fromStdin {
			return sp.token(copyDataEnd(sp.sql, end))
		}
	}

	return sp.token(end)
}

// begin は、i から字句が始まる前に呼ぶ。前の文が「;」で終わっていれば、i の前までを前の文として切り出す。
func (sp *postgresSplitter) begin(i int) {
	if sp.ended {
		sp.emit(i)
	}

	sp.tokens++
}

// emit は、sp.start から end の前までを 1 つの文にする。
func (sp *postgresSplitter) emit(end int) {
	if end == sp.start && len(sp.stmts) > 0 {
		return
	}

	text := sp.sql[sp.start:end]

	copyLine := 0
	if sp.fromStdin {
		copyLine = sp.line + countLineBreaks(sp.sql[sp.start:sp.copyAt])
	}

	sp.stmts = append(sp.stmts, PostgresStatement{
		sql: text, line: sp.line, copyLine: copyLine, controlsTx: controlsTransaction(sp.head),
		empty: sp.tokens == 0 || (sp.tokens == 1 && sp.ended),
	})
	sp.line += countLineBreaks(text)
	sp.start = end
	*sp = postgresSplitter{sql: sp.sql, stmts: sp.stmts, start: sp.start, line: sp.line}
}

// token は、語でない字句を読んだ後に呼び、その後ろの位置 end をそのまま返す。
func (sp *postgresSplitter) token(end int) int {
	sp.prev, sp.bodyStart = "", false

	return end
}

// word は、sql[i] から始まる語 w を読んだ後に呼ぶ。COPY … FROM STDIN を見分け、文の先頭の語を集め、BEGIN ATOMIC の本体の始まりと終わりを見分ける。
func (sp *postgresSplitter) word(i int, w string) {
	if sp.tokens == 1 && strings.EqualFold(w, "copy") {
		sp.isCopy, sp.copyAt = true, i
	}

	if len(sp.head) == sp.tokens-1 && len(sp.head) < maxHeadWords {
		sp.head = append(sp.head, strings.ToLower(w))
	}

	if sp.isCopy && sp.depth == 0 && strings.EqualFold(sp.prev, "from") && strings.EqualFold(w, "stdin") {
		sp.fromStdin = true
	}

	// 本体の中の文は、どれも「;」で終わる。本体を閉じる END は、文の後ろの「;」か ATOMIC のすぐ後ろにしか来ない。
	// ほかの位置の end は、CASE … END の END か、別名（AS end・AS の無い end）や名前（t.end）なので数えない。
	// 括弧の外の begin atomic が本体以外の意味で来る形は、関数と手続きの定義には無い（PostgreSQL 18.7 で構文の誤り）。
	opens := !sp.atomic && sp.depth == 0 && definesRoutine(sp.head) &&
		strings.EqualFold(sp.prev, "begin") && strings.EqualFold(w, "atomic")

	switch {
	case opens:
		sp.atomic = true
	case sp.bodyStart && strings.EqualFold(w, "end"):
		sp.atomic = false
	}

	sp.prev, sp.bodyStart = w, opens
}

// SQLLineAt は、position（text の 1 から数えた文字の位置）が text の何行目かを返す。
// 改行は \n・\r\n・\r のどれでもよく、改行の文字はその前の行に数える。
// position が文字数 + 1（入力の終わり）なら、最後の文字の行（text が空なら 1）を返す。
// position が 0 以下か、それより後ろなら 0 を返す。
func SQLLineAt(text string, position int) int {
	if position <= 0 {
		return 0
	}

	line, last, n := 1, 1, 0

	for i := range text {
		n++
		if n == position {
			return line
		}

		last = line

		if isLineBreak(text, i) {
			line++
		}
	}

	if position == n+1 {
		return last
	}

	return 0
}

// controlsTransaction は、文の先頭から続く語 head（小文字）から、文がトランザクションを開け閉めするかを返す。
func controlsTransaction(head []string) bool {
	if len(head) == 0 {
		return false
	}

	switch rest := head[1:]; head[0] {
	case "begin", "start", "commit", "end", "abort":
		return true
	case "rollback":
		if len(rest) > 0 && (rest[0] == "work" || rest[0] == "transaction") {
			rest = rest[1:]
		}

		return len(rest) == 0 || rest[0] != "to"

	case "prepare":
		return len(rest) > 0 && rest[0] == "transaction"
	}

	return false
}

// definesRoutine は、文の先頭から続く語 head（小文字）から、文が CREATE [OR REPLACE] FUNCTION・PROCEDURE かを返す。
func definesRoutine(head []string) bool {
	if len(head) < 2 || head[0] != "create" {
		return false
	}

	kind := head[1]
	if len(head) == 4 && head[1] == "or" && head[2] == "replace" {
		kind = head[3]
	}

	return kind == "function" || kind == "procedure"
}

// maxHeadWords は、文の先頭の語を集める数。definesRoutine が見る CREATE OR REPLACE FUNCTION の 4 つ。
const maxHeadWords = 4

// countLineBreaks は、text の改行（\n・\r\n・\r）の数を返す。
func countLineBreaks(text string) int {
	n := 0

	for i := range len(text) {
		if isLineBreak(text, i) {
			n++
		}
	}

	return n
}

// isLineBreak は、text[i] で 1 つの改行が終わるかを返す。\r\n は \n で終わる 1 つの改行とする。
func isLineBreak(text string, i int) bool {
	switch text[i] {
	case '\n':
		return true
	case '\r':
		return i+1 >= len(text) || text[i+1] != '\n'
	}

	return false
}

// copyDataEnd は、COPY … FROM STDIN の文の「;」の後ろ i から、その行の残りと、「\.」だけの行までのデータの行を読み、
// その後ろの位置を返す。「\.」だけの行が無ければ sql の終わりを返す。
func copyDataEnd(sql string, i int) int {
	for i = lineEnd(sql, i); i < len(sql); {
		end := lineEnd(sql, i)
		if strings.TrimRight(sql[i:end], "\r\n") == `\.` {
			return end
		}

		i = end
	}

	return len(sql)
}

// lineEnd は、sql[i] からの行の、改行（\n・\r\n・\r）の後ろの位置を返す。改行が無ければ sql の終わりを返す。
func lineEnd(sql string, i int) int {
	for j := i; j < len(sql); j++ {
		if isLineBreak(sql, j) {
			return j + 1
		}
	}

	return len(sql)
}

// skipLead は、toks の最初の語の後ろから、lead の段の順に語を読み、読んだ後ろの位置を返す。
// 飛ばせない段の語が無ければ ok は偽。
func skipLead(toks []sqlToken, lead [][]string) (int, bool) {
	i := 1

	for _, words := range lead {
		switch {
		case i < len(toks) && toks[i].kind == sqlTokenWord && slices.Contains(words, toks[i].word):
			i++
		case !slices.Contains(words, ""):
			return i, false
		}
	}

	return i, true
}

// targetEnds は、テーブルの名前の後ろ toks[next] からが、対象を 1 つに決める形かを返す。
// TRUNCATE はテーブルが 1 つのとき（名前の後ろの子のテーブルを含める「*」は飛ばす）、
// COPY は列の並びの後ろが FROM のとき（行を足すとき）だけ真。sql は toks を読んだ文。
func targetEnds(sql string, toks []sqlToken, next int) bool {
	switch toks[0].word {
	case "TRUNCATE":
		if next < len(toks) && sql[toks[next].start:toks[next].end] == "*" {
			next++
		}

		return next >= len(toks) || toks[next].kind != sqlTokenComma

	case "COPY":
		if next < len(toks) && toks[next].kind == sqlTokenOpen {
			next = skipParens(toks, next)
		}

		return next < len(toks) && toks[next].word == "FROM"
	}

	return true
}

// qualifiedName は、toks[i] から「名前 [. 名前]…」を読み、読んだ後ろの位置を返す。
// 読めなければ（「.」の後ろが名前でないときも）i を返す。
func qualifiedName(toks []sqlToken, i int) int {
	for j := i; j < len(toks) && isNameToken(toks[j]); j += 2 {
		if j+1 >= len(toks) || toks[j+1].kind != sqlTokenDot {
			return j + 1
		}
	}

	return i
}

// isNameToken は、tok が名前（引用符で囲んだものを含む）かを返す。
func isNameToken(tok sqlToken) bool {
	return tok.kind == sqlTokenWord || tok.kind == sqlTokenQuoted
}

// skipParens は、toks[i] の「(」から、対になる「)」の後ろの位置を返す。閉じていなければ len(toks) を返す。
func skipParens(toks []sqlToken, i int) int {
	depth := 0

	for ; i < len(toks); i++ {
		switch toks[i].kind {
		case sqlTokenOpen:
			depth++
		case sqlTokenClose:
			depth--
			if depth == 0 {
				return i + 1
			}

		default:
		}
	}

	return len(toks)
}

// explainOptions は、EXPLAIN で始まる toks のオプションを読み、ANALYZE を付けたかと、計画を見る文が始まる位置を返す。
// ANALYZE の値は、PostgreSQL と同じく、語か文字列か引用符で囲んだ名前の false・off（大文字と小文字を区別しない）と 0 を偽と読む。
func explainOptions(sql string, toks []sqlToken) (bool, int) {
	// 括弧の中のオプションの名前は、引用符で囲んでもよい。
	isAnalyze := func(t sqlToken) bool {
		return namesAs(sql, t, "analyze") || namesAs(sql, t, "analyse") //nolint:misspell // PostgreSQL は英国式の綴りも受け付ける
	}

	if toks[1].kind != sqlTokenOpen {
		analyze, i := false, 1
		for ; i < len(toks) && (isAnalyze(toks[i]) || toks[i].word == "VERBOSE"); i++ {
			analyze = analyze || isAnalyze(toks[i])
		}

		return analyze, i
	}

	end := skipParens(toks, 1)
	analyze := false

	// オプションは「名前 [値]」を「,」で区切る。
	for i := 2; i < end-1; i++ {
		if !isAnalyze(toks[i]) || (toks[i-1].kind != sqlTokenOpen && toks[i-1].kind != sqlTokenComma) {
			continue
		}

		analyze = analyzeOption(sql, toks[i], toks[i+1], analyze)
	}

	return analyze, end
}

// analyzeOption は、EXPLAIN の括弧の中の、ANALYZE かもしれないオプションの名前 name と値 value を読んだ後に、ANALYZE を
// 付けたかを返す。analyze は、前のオプションまでで ANALYZE を付けたか。解けない名前は ANALYZE かもしれないだけなので、
// analyze を偽にしない。
func analyzeOption(sql string, name, value sqlToken, analyze bool) bool {
	v := strings.ToUpper(optionValue(sql, value))
	on := v != "FALSE" && v != "OFF" && v != "0"

	if _, ok := relationName(sql, name); !ok {
		return analyze || on
	}

	return on
}

// optionValue は、オプションの値の字句 tok を、文字列と引用符で囲んだ名前なら、引用符を解いて返す。
// ほかの字句は、書いたまま返す。
func optionValue(sql string, tok sqlToken) string {
	text := sql[tok.start:tok.end]

	if tok.kind == sqlTokenQuoted {
		name, _ := relationName(sql, tok)

		return name
	}

	if tok.kind != sqlTokenString {
		return text
	}

	if v, ok := stringValue(text); ok {
		return v
	}

	return text
}

// executedTokens は、文の字句 toks が EXPLAIN なら、流す文の字句を返す。ANALYZE の無い EXPLAIN は流さないので空を返す。
// EXPLAIN でなければ toks をそのまま返す。
func executedTokens(sql string, toks []sqlToken) []sqlToken {
	if len(toks) < 2 || toks[0].word != wordExplain {
		return toks
	}

	analyze, i := explainOptions(sql, toks)
	if !analyze || i >= len(toks) {
		return nil
	}

	return toks[i:]
}

// setsLookup は、SET・RESET で始まる toks が、lookupSettings の設定を変えうるかを返す。
// SET SCHEMA は search_path、SET SESSION AUTHORIZATION は session_authorization、RESET ALL は全部の設定を変える。
// 設定の名前は大文字と小文字を区別しない。名前が読めなければ真。
func setsLookup(sql string, toks []sqlToken) bool {
	word := func(i int) string {
		if i < len(toks) {
			return toks[i].word
		}

		return ""
	}

	i := 1
	// SET の後ろの LOCAL・SESSION は効く範囲。SESSION AUTHORIZATION の SESSION は設定の名前。
	if toks[0].word == wordSet && (word(i) == wordLocal || (word(i) == wordSession && word(i+1) != "AUTHORIZATION")) {
		i++
	}

	switch {
	case i >= len(toks):
		return true
	case word(i) == wordSchema, word(i) == "ALL", word(i) == wordSession && word(i+1) == "AUTHORIZATION":
		return true
	case !isNameToken(toks[i]) && toks[i].kind != sqlTokenUnicodeQuoted:
		return true
	case i+1 < len(toks) && toks[i+1].kind == sqlTokenDot:
		// myapp.x のような、拡張やアプリケーションの設定。
		return false
	}

	name, ok := relationName(sql, toks[i])

	return !ok || slices.Contains(lookupSettings, strings.ToLower(name))
}

// selectInto は、SELECT・WITH で始まる toks が、INTO で作るテーブル（SELECT … INTO）の名前を返す。
// WITH の後ろの括弧で囲んだ SELECT … INTO もテーブルを作る。PostgreSQL は、副問い合わせと WITH の中の SELECT … INTO を
// 誤りにするので、括弧の中の INTO も見る。文の頭（placeTokens）の INSERT INTO・MERGE INTO の INTO は見ない。
// ほかの位置の INSERT・MERGE は、AS を省いた別名や列の名前と読む。文の頭か読み分けられなければ All にする。
func (s PostgresStatement) selectInto(toks []sqlToken) PostgresNameChange {
	var change PostgresNameChange

	places := placeTokens(toks)

	for i, t := range toks {
		if t.word != wordInto || i == 0 || places.label[i] {
			continue
		}

		if verb := toks[i-1].word; verb == wordInsert || verb == wordMerge {
			switch places.head[i-1] {
			case stmtHead:
				continue
			case maybeStmtHead:
				return PostgresNameChange{All: true}
			case notStmtHead:
			}
		}

		j, temp := intoName(toks, i+1)

		names, ok := s.relationNames(toks, j, false, temp)
		if !ok {
			return PostgresNameChange{All: true}
		}

		change.Names = append(change.Names, names...)
	}

	return change
}

type stmtPlace int

const (
	notStmtHead stmtPlace = iota
	// stmtHead は、文の頭。「(」の直後、WITH の問い合わせの本体を閉じる「)」の直後、SEARCH … SET 列・
	// CYCLE … USING 列の直後。
	stmtHead
	maybeStmtHead
)

type tokenPlaces struct {
	label []bool
	head  []stmtPlace
	depth []int
}

// placeTokens は、toks の字句ごとの位置を返す。WITH の問い合わせの本体は、AS・AS [NOT] MATERIALIZED の後ろの括弧とする。
func placeTokens(toks []sqlToken) tokenPlaces {
	places := tokenPlaces{
		label: make([]bool, len(toks)),
		head:  make([]stmtPlace, len(toks)),
		depth: make([]int, len(toks)),
	}

	closesCTE := make([]bool, len(toks))
	scopes := []parenScope{{}}

	for i, t := range toks {
		top := len(scopes) - 1
		places.label[i] = labelAt(toks, places.label, i)
		places.depth[i] = top
		places.head[i] = headAt(toks, places.label, closesCTE, scopes[top], i)

		if places.head[i] == stmtHead && beginsStatement(t) {
			scopes[top].inSearchCycle = false
		}

		switch {
		case t.kind == sqlTokenOpen:
			scopes = append(scopes, parenScope{cteBody: opensCTEBody(toks, places.label, i)})
		case t.kind == sqlTokenClose && top > 0:
			closesCTE[i] = scopes[top].cteBody
			scopes = scopes[:top]
		case (t.word == "SEARCH" || t.word == "CYCLE") && i > 0 && !places.label[i] && closesCTE[i-1]:
			scopes[top].inSearchCycle = true
		}
	}

	return places
}

// parenScope は、括弧の中（scopes[0] は括弧の外）の読み分けの状態。cteBody は、WITH の問い合わせの本体の括弧であること。
// inSearchCycle は、WITH の問い合わせの後ろの SEARCH・CYCLE の句を読んでいて、まだ文が始まっていないこと。
type parenScope struct {
	cteBody       bool
	inSearchCycle bool
}

// beginsStatement は、文の頭の t で、WITH の後ろの文が始まるかを返す。SEARCH … SET 列の後ろの「,」・CYCLE や、
// CYCLE … SET 列の後ろの TO・USING では、まだ文が始まらない。
func beginsStatement(t sqlToken) bool {
	switch t.word {
	case wordSelect, "VALUES", "TABLE", wordInsert, wordUpdate, wordDelete, wordMerge:
		return true
	}

	return t.kind == sqlTokenOpen
}

func headAt(toks []sqlToken, label, closesCTE []bool, scope parenScope, i int) stmtPlace {
	switch {
	case label[i]:
		return notStmtHead
	case i == 0 || toks[i-1].kind == sqlTokenOpen || closesCTE[i-1]:
		return stmtHead
	case !scope.inSearchCycle:
		return notStmtHead
	case i >= 2 && (isNameToken(toks[i-1]) || toks[i-1].kind == sqlTokenUnicodeQuoted) &&
		(toks[i-2].word == wordSet || toks[i-2].word == "USING"):
		return stmtHead
	}

	return maybeStmtHead
}

// opensCTEBody は、「(」の toks[i] が、WITH の問い合わせの本体を開くか（キーワードの AS・AS [NOT] MATERIALIZED の
// 後ろか）を返す。
func opensCTEBody(toks []sqlToken, label []bool, i int) bool {
	keyword := func(j int, word string) bool {
		return j >= 0 && toks[j].word == word && !label[j]
	}

	j := i - 1
	if keyword(j, "MATERIALIZED") {
		j--
		if keyword(j, wordNot) {
			j--
		}
	}

	return keyword(j, "AS")
}

// labelAt は、toks[i] が、予約語も名前として書ける位置にあるかを返す。
// そうした位置は、列や項目を選ぶ「.」の後ろ（「1.」のような数の「.」は除く）と、別名を付けるキーワードの AS の後ろと、
// xmlelement・xmlpi の括弧の頭の NAME の後ろ。AS の後ろでも、WITH の問い合わせの MATERIALIZED・NOT MATERIALIZED は
// キーワード。
// lexSelect は「.」の後ろの名前の word を空にするので、word の空の語は、数ではなく名前と読む。
func labelAt(toks []sqlToken, label []bool, i int) bool {
	switch {
	case i == 0:
		return false
	case toks[i-1].kind == sqlTokenDot:
		return i < 2 || toks[i-2].kind != sqlTokenWord || toks[i-2].word == "" || !isDigitByte(toks[i-2].word[0])
	case toks[i-1].word == "NAME" && i >= 3 && toks[i-2].kind == sqlTokenOpen:
		return (toks[i-3].word == "XMLELEMENT" || toks[i-3].word == "XMLPI") && !label[i-3]
	}

	return toks[i-1].word == "AS" && !label[i-1] && !materializes(toks, i)
}

func materializes(toks []sqlToken, i int) bool {
	if toks[i].word == wordNot {
		i++
	}

	return i+1 < len(toks) && toks[i].word == "MATERIALIZED" && toks[i+1].kind == sqlTokenOpen
}

// intoName は、SELECT … INTO の INTO の後ろ toks[i] から修飾の語を飛ばし、名前の位置と、一時表を作るかを返す。
// 修飾の語は、PostgreSQL の文法のとおり、[LOCAL | GLOBAL] {TEMP | TEMPORARY} [TABLE]・UNLOGGED [TABLE]・TABLE。
// LOCAL・GLOBAL は、後ろが TEMP・TEMPORARY のときだけ修飾の語で、ほかは名前。TEMP・TEMPORARY・UNLOGGED も、後ろに
// 名前も TABLE も続かなければ（INTO temp FROM … など）、PostgreSQL はその語を名前と読む。
func intoName(toks []sqlToken, i int) (int, bool) {
	word := func(j int) string {
		if j < len(toks) {
			return toks[j].word
		}

		return ""
	}

	temp := false

	switch {
	case (word(i) == wordLocal || word(i) == "GLOBAL") && slices.Contains(tempWords, word(i+1)):
		i++

		fallthrough

	case slices.Contains(tempWords, word(i)) || word(i) == wordUnlogged:
		if !startsName(toks, i+1) && word(i+1) != wordTable {
			return i, false
		}

		i, temp = i+1, word(i) != wordUnlogged
	}

	if word(i) == wordTable {
		i++
	}

	return i, temp
}

// intoFollowers は、SELECT … INTO の名前の後ろに続けて書ける、名前にできない語。
var intoFollowers = []string{
	clauseFrom,
	"WHERE",
	"GROUP",
	"HAVING",
	"WINDOW",
	"UNION",
	"INTERSECT",
	"EXCEPT",
	"ORDER",
	"LIMIT",
	"OFFSET",
	wordFetch,
	"FOR",
}

// startsName は、toks[i] が、ものの名前の始まりになりうるかを返す。
func startsName(toks []sqlToken, i int) bool {
	return i < len(toks) && (isNameToken(toks[i]) || toks[i].kind == sqlTokenUnicodeQuoted) &&
		!slices.Contains(intoFollowers, toks[i].word)
}

// dropsOnCommit は、toks が、括弧の外に ON COMMIT DROP を持つ（トランザクションが終わると消える一時表を作る）かを返す。
func dropsOnCommit(toks []sqlToken) bool {
	depth := 0

	for i, t := range toks {
		switch {
		case t.kind == sqlTokenOpen:
			depth++
		case t.kind == sqlTokenClose:
			depth--
		case depth == 0 && i >= 2 && t.word == wordDrop && toks[i-1].word == "COMMIT" && toks[i-2].word == "ON":
			return true
		}
	}

	return false
}

// callsSetConfig は、toks が、set_config の名前（引用符で囲んだものも含む）に「(」が続く（set_config を呼ぶ）字句を持つかを返す。
func callsSetConfig(sql string, toks []sqlToken) bool {
	for i := 1; i < len(toks); i++ {
		if toks[i].kind == sqlTokenOpen && namesAs(sql, toks[i-1], "set_config") {
			return true
		}
	}

	return false
}

// writesSettings は、toks が、pg_settings（スキーマを書いたもの、引用符で囲んだものも含む）を対象にする UPDATE
// （WITH の中のものも含む）を持つ（設定を書き換えうる）かを返す。pg_settings の UPDATE は、set_config と同じく設定を変える。
func writesSettings(sql string, toks []sqlToken) bool {
	for i, t := range toks {
		if t.word != wordUpdate {
			continue
		}

		// UPDATE ONLY ( <テーブル> ) とも書ける。
		j := i + 1
		if j < len(toks) && toks[j].word == wordOnly {
			j++
			if j < len(toks) && toks[j].kind == sqlTokenOpen {
				j++
			}
		}

		if k := skipTableName(toks, j); k > j && namesAs(sql, toks[k-1], "pg_settings") {
			return true
		}
	}

	return false
}

// namesAs は、名前の字句 tok を PostgreSQL が引くときの形にすると name になりうるかを返す。name は小文字で書く。
// 解けない名前（読めない UESCAPE の U&"…" など）は、name かもしれないので真。
func namesAs(sql string, tok sqlToken, name string) bool {
	if !isNameToken(tok) && tok.kind != sqlTokenUnicodeQuoted {
		return false
	}

	got, ok := relationName(sql, tok)

	return !ok || got == name
}

func headsRowChange(toks []sqlToken, minDepth int) bool {
	places := placeTokens(toks)

	for i := range toks {
		if places.depth[i] >= minDepth && places.head[i] != notStmtHead && startsRowChange(toks, i) {
			return true
		}
	}

	return false
}

// startsRowChange は、toks[i] から、行を変える文が始まりうるかを返す。偽を返すのは、文として読めないと言い切れるときだけ。
// INSERT・MERGE の文は INTO、DELETE の文は FROM がすぐ後ろに要る。UPDATE の文は、同じ括弧の中の後ろに SET が要る
// （UPDATE [ONLY] <テーブル> [*] [[AS] <別名>] SET）。その前に「,」か括弧の終わりが来れば、INSERT INTO t (update, x) や
// SELECT (update) の列の名前の update と言い切れる。テーブルと別名の形（ONLY (t)・U&"…" UESCAPE '…' など）は読まない。
func startsRowChange(toks []sqlToken, i int) bool {
	if i+1 >= len(toks) {
		return false
	}

	switch toks[i].word {
	case wordInsert, wordMerge:
		return toks[i+1].word == wordInto
	case wordDelete:
		return toks[i+1].word == clauseFrom
	case wordUpdate:
		return setFollows(toks, i+1)
	}

	return false
}

func setFollows(toks []sqlToken, i int) bool {
	for i < len(toks) {
		switch {
		case toks[i].kind == sqlTokenOpen:
			i = skipParens(toks, i)
		case toks[i].kind == sqlTokenClose || toks[i].kind == sqlTokenComma:
			return false
		case toks[i].word == wordSet:
			return true
		default:
			i++
		}
	}

	return false
}

// skipTableName は、toks[i] から、「.」で区切った名前を飛ばした後ろの位置を返す。名前が無ければ i を返す。
// qualifiedName と違い、U&"…" の名前も飛ばす。どの表かは読まないので、引用符を解かなくてよい。
func skipTableName(toks []sqlToken, i int) int {
	for j := i; j < len(toks) && (isNameToken(toks[j]) || toks[j].kind == sqlTokenUnicodeQuoted); j += 2 {
		if j+1 >= len(toks) || toks[j+1].kind != sqlTokenDot {
			return j + 1
		}
	}

	return i
}

// skipObjectModifiers は、CREATE・DROP・ALTER で始まる toks の objectModifiers の語を飛ばし、ものの種類の語の位置と、
// 一時のものかを返す。
func skipObjectModifiers(toks []sqlToken) (int, bool) {
	i, temp := 1, false
	for i < len(toks) && slices.Contains(objectModifiers, toks[i].word) {
		temp = temp || slices.Contains(tempWords, toks[i].word)
		i++
	}

	return i, temp
}

// hasWord は、toks の括弧の外に、語 w があるかを返す。
func hasWord(toks []sqlToken, w string) bool {
	depth := 0

	for _, t := range toks {
		switch {
		case t.kind == sqlTokenOpen:
			depth++
		case t.kind == sqlTokenClose:
			depth--
		case depth == 0 && t.word == w:
			return true
		}
	}

	return false
}

// createsFromQuery は、CREATE で始まる toks が、問い合わせを流して中身を作る CREATE TABLE … AS か
// CREATE MATERIALIZED VIEW かを返す。
func createsFromQuery(toks []sqlToken) bool {
	i, _ := skipObjectModifiers(toks)

	switch {
	case i >= len(toks):
		return false
	case toks[i].word == "VIEW":
		return hasWord(toks[:i], "MATERIALIZED")
	}

	return toks[i].word == wordTable && hasWord(toks[i+1:], "AS")
}

// createEvaluates は、CREATE で始まる toks が、作るときに式を評価しうるかを返す。索引は式と WHERE を行ごとに評価し、
// パーティションは FOR VALUES の境界の式を評価する。
func createEvaluates(toks []sqlToken) bool {
	i, _ := skipObjectModifiers(toks)

	return (i < len(toks) && toks[i].word == wordIndex) || hasWord(toks, wordValues)
}

// syntaxParenWords は、すぐ後ろに「(」を書いても関数の呼び出しにならない語。PostgreSQL の予約語と、関数の名前にできない語
// （pg_get_keywords の catcode が R か C）のうち、「(」の前に書けるもの。型の修飾子を取る組み込みの型（VARCHAR など）も含む。
var syntaxParenWords = strings.Fields(`
	ALL AND ANY ARRAY AS ASC BETWEEN BIT CASE CAST CHAR CHARACTER CHECK COALESCE COLLATE CONSTRAINT DEC
	DECIMAL DEFAULT DESC DISTINCT DO ELSE EXCEPT EXISTS EXTRACT FLOAT FOR FROM GREATEST GROUP GROUPING
	HAVING IN INTERSECT INTERVAL INTO LATERAL LEAST LIMIT NCHAR NOT NULLIF NUMERIC OFFSET ON OR ORDER
	OVERLAY POSITION RETURNING ROW SELECT SOME SUBSTRING TABLE THEN TIME TIMESTAMP TO TREAT TRIM UNION
	UNIQUE USING VALUES VARCHAR WHEN WHERE WINDOW WITH
`)

// clauseParenWords は、関数の名前にもできるが、名前か「)」か「::」の後ろでは、句の語（PRIMARY KEY (…)・INCLUDE (…)・
// SET (…)・PARTITION BY RANGE (…) など）か、型の修飾子を取る型（timestamptz(3) など）になる語。
var clauseParenWords = strings.Fields(`
	BPCHAR COLUMNS CONFLICT EXCLUDE FILTER HASH IDENTITY INCLUDE INHERITS KEY LIST OPTIONS OVER RANGE
	RESET SET TIMESTAMPTZ TIMETZ VARBIT VARYING
`)

// exprWords は、後ろに式が来る語。clauseParenWords の語がこの後ろにあれば、関数の呼び出しとする。
var exprWords = strings.Fields(`AND BETWEEN CASE DEFAULT ELSE FROM IN IS NOT OR SELECT THEN TO USING WHEN WHERE`)

// signatureWords は、すぐ後ろの名前と「(」が、関数の呼び出しでなく、ものの名前と列の並び（ON t (…)・INSERT INTO t (…)・
// REFERENCES t (…)・WITH x (…) AS）か、関数の宣言（FUNCTION f(int)）になる語。
var signatureWords = strings.Fields(`
	AGGREGATE FUNCTION INTO OF ON ONLY PROCEDURE RECURSIVE REFERENCES ROUTINE TABLE VIEW WITH
`)

// callsInExpression は、toks の最初の「;」までに、関数の呼び出しと読める「名前（修飾してもよい）の直後の (」か、演算子か、
// 演算子を引く語の式（operatorWordAt）があるかを返す。組み込みの関数と演算子も、search_path で前に置いたスキーマの同じ名前のものに替わりうるので数える。
// syntaxParenWords の語と、句の位置の clauseParenWords の語と、signatureWords の後ろの名前と、アクセスメソッドは、
// 関数の呼び出しとしない。UPDATE の SET の並びと、SET (…)・WITH (…) の設定の並びで値を入れる「=」（UPDATE … SET c = …・
// SET (fillfactor = 70) など）と、すべての列を表す「*」は、演算子としない。
// ほかは、読み分けられなくても関数の呼び出しか演算子とする。「;」の後ろは、COPY … FROM STDIN のデータ。
func callsInExpression(sql string, toks []sqlToken) bool {
	var sets assignments

	for i, t := range toks {
		switch {
		case t.kind == sqlTokenSemicolon:
			return false
		case t.kind == sqlTokenOpen && i > 0 && callsAt(sql, toks, i-1):
			return true
		case t.kind == sqlTokenOther && strings.Contains(operatorChars, sql[t.start:t.end]):
			if !sets.assigns(sql, toks, i) && !starAt(sql, toks, i) {
				return true
			}

			continue

		case t.kind == sqlTokenWord && operatorWordAt(toks, i, sets.openers):
			return true
		}

		sets.read(toks, i)
	}

	return false
}

// operatorWordAt は、語 toks[i] が、search_path で演算子を引く式（LIKE・ILIKE・SIMILAR TO・IN・BETWEEN・
// IS DISTINCT FROM・NULLIF(…)・CASE x WHEN …）の語かを返す。openers は、toks[i] を囲む括弧の直前の語で、外から順。
// 演算子を引かない文法の語（FOR VALUES IN (…)・IN SCHEMA・position(a IN b)・substring(a SIMILAR b ESCAPE c)・SELECT DISTINCT・
// CASE WHEN）は偽。
func operatorWordAt(toks []sqlToken, i int, openers []string) bool {
	var prev, next sqlToken
	if i > 0 {
		prev = toks[i-1]
	}

	if i+1 < len(toks) {
		next = toks[i+1]
	}

	var opener string
	if len(openers) > 0 {
		opener = openers[len(openers)-1]
	}

	switch toks[i].word {
	case "LIKE", "ILIKE", wordBetween:
		return true
	case "SIMILAR":
		return opener != "SUBSTRING"
	case "IN":
		return prev.word != wordValues && next.word != "SCHEMA" && opener != "POSITION"
	case wordDistinct:
		return next.word == clauseFrom && (prev.word == "IS" || prev.word == wordNot)
	case "NULLIF":
		return next.kind == sqlTokenOpen
	case wordCase:
		return next.word != "WHEN"
	}

	return false
}

// operatorChars は、演算子の名前に使える字。
const operatorChars = "+-*/<>=~!@#%^&|`?"

// starWords は、すぐ後ろの「*」が、掛け算でなく、すべての列（SELECT *・RETURNING *）になる語。
var starWords = strings.Fields(`ALL DISTINCT RETURNING SELECT`)

// starAt は、演算子の字 toks[i] が、すべての列を表す「*」かを返す。左に値の無い「*」は、掛け算にならない。
func starAt(sql string, toks []sqlToken, i int) bool {
	if sql[toks[i].start:toks[i].end] != "*" || i == 0 {
		return false
	}

	prev := toks[i-1]

	return prev.kind == sqlTokenOpen || prev.kind == sqlTokenComma || prev.kind == sqlTokenDot ||
		slices.Contains(starWords, prev.word)
}

// setListEnds は、UPDATE … SET の並びの後ろに来る句の最初の語。
var setListEnds = strings.Fields(`FROM RETURNING WHEN WHERE`)

// assignments は、字句を前から読み、値を入れる並び（UPDATE・ON CONFLICT DO UPDATE・MERGE の UPDATE の SET c = …, d = … と、
// SET (…)・WITH (…) の設定の並び）を追う。lists は、並びのある括弧の深さごとに、その深さの次の「=」が値を入れるものかを
// 持つ。updates は、UPDATE の語の後ろで、まだ SET が来ていない括弧の深さ。openers は、今いる括弧の直前の語で、外から順。
type assignments struct {
	depth   int
	lists   map[int]bool
	updates map[int]bool
	openers []string
}

// read は、演算子でない字句 toks[i] を読む。
func (a *assignments) read(toks []sqlToken, i int) {
	t := toks[i]

	switch {
	case t.kind == sqlTokenOpen:
		a.depth++
		a.openers = append(a.openers, toks[max(i-1, 0)].word)

		if i > 0 && (toks[i-1].word == wordSet || toks[i-1].word == wordWith) {
			a.arm()
		}

	case t.kind == sqlTokenClose:
		delete(a.lists, a.depth)
		delete(a.updates, a.depth)

		a.depth--
		a.openers = a.openers[:max(len(a.openers)-1, 0)]

	case t.word == wordUpdate:
		if a.updates == nil {
			a.updates = map[int]bool{}
		}

		a.updates[a.depth] = true

	case t.word == wordSet && a.updates[a.depth]:
		delete(a.updates, a.depth)
		a.arm()
	case t.kind == sqlTokenComma:
		if _, ok := a.lists[a.depth]; ok {
			a.arm()
		}

	case slices.Contains(setListEnds, t.word):
		delete(a.lists, a.depth)
	}
}

// arm は、今の深さの次の「=」を、値を入れるものとする。
func (a *assignments) arm() {
	if a.lists == nil {
		a.lists = map[int]bool{}
	}

	a.lists[a.depth] = true
}

// assigns は、演算子の字 toks[i] が、値を入れる「=」かを返す。そうなら、同じ並びの次の「,」まで、「=」を演算子とする。
func (a *assignments) assigns(sql string, toks []sqlToken, i int) bool {
	next, ok := a.lists[a.depth]
	if !ok || !next || sql[toks[i].start:toks[i].end] != "=" ||
		(i+1 < len(toks) && toks[i+1].kind == sqlTokenOther && toks[i+1].start == toks[i].end) {
		return false
	}

	a.lists[a.depth] = false

	return true
}

// callsAt は、「(」の直前の字句 toks[n] が、関数の名前と読めるかを返す。
func callsAt(sql string, toks []sqlToken, n int) bool {
	t := toks[n]
	if t.kind != sqlTokenQuoted && t.kind != sqlTokenUnicodeQuoted &&
		(t.kind != sqlTokenWord || (t.word[0] >= '0' && t.word[0] <= '9')) {
		return false
	}

	qualified := n > 1 && toks[n-1].kind == sqlTokenDot
	if !qualified && t.kind == sqlTokenWord {
		switch {
		case slices.Contains(syntaxParenWords, t.word):
			return false
		case slices.Contains(clauseParenWords, t.word) && n > 0 && clausePosition(sql, toks[n-1]):
			return false
		}
	}

	j := n
	for j > 1 && toks[j-1].kind == sqlTokenDot && isNameToken(toks[j-2]) {
		j -= 2
	}

	return j == 0 || !slices.Contains(signatureWords, toks[j-1].word) && !methodAt(toks, j)
}

// methodAt は、toks[j] の名前が、索引か EXCLUDE の制約のアクセスメソッド（USING btree (…)）かを返す。CREATE の USING の
// 後ろと、EXCLUDE USING の後ろだけを見る。ALTER の USING の後ろは、型を変えるときの式。
func methodAt(toks []sqlToken, j int) bool {
	return toks[j-1].word == wordUsing && (toks[0].word == wordCreate || (j > 1 && toks[j-2].word == "EXCLUDE"))
}

// clausePosition は、clauseParenWords の語の直前の字句 prev から、その語が句の語か型の位置にあるかを返す。
func clausePosition(sql string, prev sqlToken) bool {
	if prev.kind == sqlTokenWord {
		return !slices.Contains(exprWords, prev.word)
	}

	return prev.kind == sqlTokenClose || prev.kind == sqlTokenQuoted ||
		(prev.kind == sqlTokenOther && sql[prev.start:prev.end] == ":")
}

// rowChangeVerbs は、行を変える文の最初の語。
var rowChangeVerbs = []string{wordInsert, wordUpdate, wordDelete, wordMerge}

// changesRowsAfterWith は、WITH で始まる toks の主の文が、行を変える文かを返す。括弧の外で、「)」のすぐ後ろに行を変える文の
// 最初の語があれば真。CTE の名前は「)」のすぐ後ろに来ない。SEARCH・CYCLE の後ろの主の文は読まずに偽とする。
func changesRowsAfterWith(toks []sqlToken) bool {
	depth := 0

	for i, t := range toks {
		switch {
		case t.kind == sqlTokenOpen:
			depth++
		case t.kind == sqlTokenClose:
			depth--
		case depth == 0 && i > 0 && toks[i-1].kind == sqlTokenClose && slices.Contains(rowChangeVerbs, t.word):
			return true
		}
	}

	return false
}

// dropsCascade は、ALTER の toks に、頼るものも消す CASCADE があるかを返す。PostgreSQL の文法では、それを書けるのは
// DROP で始まる動作（DROP [COLUMN] …・DROP CONSTRAINT …・ALTER TYPE の DROP ATTRIBUTE …）の終わりだけ。ほかの動作の終わりの
// cascade は、名前（型・親のテーブル・新しい名前など）か、型付きのテーブルへ広げる CASCADE（ALTER TYPE の ADD ATTRIBUTE など）
// か、外部キーの ON DELETE CASCADE で、何も消さない。DROP で始まる動作の終わりの cascade は、消すものの名前と読めるとき
// （droppedName）のほかは、消し方とする。kind は ALTER の後ろのものの種類の語で、ATTRIBUTE は TYPE でだけ語として読む。
func dropsCascade(kind string, toks []sqlToken) bool {
	depth, drop := 0, false

	for i, t := range toks {
		switch {
		case t.kind == sqlTokenOpen:
			depth++
		case t.kind == sqlTokenClose:
			depth--
		case depth > 0:
		case t.kind == sqlTokenComma:
			drop = false
		case t.word == wordDrop:
			drop = true
		case drop && t.word == "CASCADE" && endsAction(toks, i+1) && !droppedName(kind, toks, i):
			return true
		}
	}

	return false
}

func endsAction(toks []sqlToken, i int) bool {
	return i >= len(toks) || toks[i].kind == sqlTokenComma || toks[i].kind == sqlTokenSemicolon
}

func droppedName(kind string, toks []sqlToken, i int) bool {
	j := i - 1
	if j >= 1 && toks[j].word == "EXISTS" && toks[j-1].word == "IF" {
		j -= 2
	}

	if j >= 0 &&
		(toks[j].word == "COLUMN" || toks[j].word == "CONSTRAINT" || (kind == "TYPE" && toks[j].word == "ATTRIBUTE")) {
		j--
	}

	return j >= 0 && toks[j].word == wordDrop
}

func setsSchema(toks []sqlToken) bool {
	for i := 1; i < len(toks); i++ {
		if toks[i].word == wordSchema && toks[i-1].word == wordSet {
			return true
		}
	}

	return false
}

// movesName は、ALTER で始まる toks が、ものの名前かスキーマを変える（RENAME TO か SET SCHEMA を持つ）かを返す。
// 列・制約・型の値などの名前を変える RENAME COLUMN・RENAME <列> TO・RENAME CONSTRAINT・RENAME VALUE などは、
// ものの名前を変えないので偽。
func movesName(toks []sqlToken) bool {
	for i := 1; i < len(toks); i++ {
		if toks[i].word == "TO" && toks[i-1].word == "RENAME" {
			return true
		}
	}

	return setsSchema(toks)
}

// relationNames は、toks[i] から、ものの名前を読んで返す。list なら「,」で区切った名前の並びを読む。
// temp なら、スキーマを書いていない名前のスキーマを pg_temp にする。名前が読めなければ ok は偽。
func (s PostgresStatement) relationNames(toks []sqlToken, i int, list, temp bool) ([]PostgresRelation, bool) {
	var names []PostgresRelation

	for {
		next := skipTableName(toks, i)
		if next == i {
			return nil, false
		}

		r, ok := s.qualifiedRelation(toks[i:next])
		if !ok {
			return nil, false
		}

		if temp && r.Schema == "" {
			r.Schema = tempSchema
		}

		names = append(names, r)

		if !list || next >= len(toks) || toks[next].kind != sqlTokenComma {
			return names, true
		}

		i = next + 1
	}
}

// qualifiedRelation は、「.」で区切った名前の字句 toks を、スキーマと名前にする。読めなければ ok は偽。
func (s PostgresStatement) qualifiedRelation(toks []sqlToken) (PostgresRelation, bool) {
	n := len(toks)

	name, ok := s.nameOf(s.sql, toks[n-1])
	if !ok || n == 1 {
		return PostgresRelation{Name: name}, ok
	}

	schema, ok := s.nameOf(s.sql, toks[n-3])

	return PostgresRelation{Schema: schema, Name: name}, ok
}

// renamedTo は、ALTER で始まる toks の RENAME TO の後ろの名前を返す。無ければ空。後ろの名前が読めなければ ok は偽。
func (s PostgresStatement) renamedTo(toks []sqlToken) ([]PostgresRelation, bool) {
	for i := 2; i < len(toks); i++ {
		if toks[i-1].word == "TO" && toks[i-2].word == "RENAME" {
			return s.relationNames(toks, i, false, false)
		}
	}

	return nil, true
}

// relationName は、名前の字句 tok を、PostgreSQL が引くときの形にする。引用符で囲んだものは引用符を解き（「""」は「"」）、
// U&"…" はエスケープも解き（unicodeName）、引用符の無いものは ASCII の英字を小文字にする（PostgreSQL は、UTF-8 では
// ASCII の外の文字を小文字にしない）。PostgreSQL と同じく、maxNameBytes より長い名前は切る。
// U&"…" を解けなければ ok は偽。
func relationName(sql string, tok sqlToken) (string, bool) {
	name, ok := fullName(sql, tok)

	return truncateName(name), ok
}

func (s PostgresStatement) nameOf(sql string, tok sqlToken) (string, bool) {
	if s.unknownName(sql, tok) || s.changedName(sql, tok) {
		return "", false
	}

	return relationName(sql, tok)
}

// changedName は、サーバーが、名前の字句 tok の ASCII の外のバイトを、erv の知らない形に変えうるかを返す。
// Target は、サーバーが文と同じに引くので、これでは空にしない。名前の変化と比べるとき（Covers）だけ、分からない名前にする。
//
//   - サーバーが文を直す（converted）なら、どの名前も。直した後のバイトは、erv の書いたバイトと違う。
//   - lowersNonASCII なら、引用符の無い名前。PostgreSQL は、UTF-8 の文字のバイトを 1 バイトずつロケールで小文字にし、
//     結果が別の文字の正しい UTF-8 になることもある（KOI8-R の DB で ó が ã になる）。
func (s PostgresStatement) changedName(sql string, tok sqlToken) bool {
	if !s.converted && (!s.lowersNonASCII || tok.kind != sqlTokenWord) {
		return false
	}

	name, _ := fullName(sql, tok)

	return !isASCII(name)
}

// unknownName は、サーバーの文字コードが UTF8 でなく、文 sql の名前の字句 tok が、PostgreSQL でどの名前になるかを
// 決められないかを返す。次の 2 つは決められない。
//
//   - maxNameBytes より長く、先頭の maxNameBytes バイトに ASCII の外の文字がある名前。PostgreSQL は、サーバーの文字コードの
//     文字の境目で切る。client_encoding が同じなら、UTF-8 のバイトを LATIN1 などの 1 バイト 1 文字と読み、UTF-8 の文字の
//     途中で切る。先頭の maxNameBytes バイトが ASCII なら、どの文字コードでもそこで切る。
//   - ASCII の外の文字を含む U&"…" の名前。PostgreSQL は、U& の文字をサーバーの文字コードに直す。そのため、EUC_JP では
//     é が 3 バイトになり、LATIN1 では U&"\00e9" と、UTF-8 のバイトのまま読む "é" が別の名前になる。
func (s PostgresStatement) unknownName(sql string, tok sqlToken) bool {
	if !s.nonUTF8 {
		return false
	}

	name, _ := fullName(sql, tok)
	if tok.kind == sqlTokenUnicodeQuoted && !isASCII(name) {
		return true
	}

	return len(name) > maxNameBytes && !isASCII(name[:maxNameBytes])
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}

	return true
}

func fullName(sql string, tok sqlToken) (string, bool) {
	text := sql[tok.start:tok.end]

	switch {
	case tok.kind == sqlTokenUnicodeQuoted:
		return unicodeName(text)
	// 閉じていない「"」の名前は、閉じた形でないので、書いたまま返す。
	case tok.kind == sqlTokenQuoted && len(text) >= len(`""`) && strings.HasSuffix(text, `"`):
		return strings.ReplaceAll(text[1:len(text)-1], `""`, `"`), true
	case tok.kind == sqlTokenQuoted && len(text) >= len("``") && strings.HasPrefix(text, "`") &&
		strings.HasSuffix(text, "`"):
		return strings.ReplaceAll(text[1:len(text)-1], "``", "`"), true
	}

	b := []byte(text)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}

	return string(b), true
}

// maxNameBytes は、PostgreSQL の名前のバイト数の上限（NAMEDATALEN - 1）。
const maxNameBytes = 63

// truncateName は、name が maxNameBytes より長ければ、PostgreSQL と同じく、文字を割らずに maxNameBytes 以下に切る。
func truncateName(name string) string {
	if len(name) <= maxNameBytes {
		return name
	}

	n := maxNameBytes
	for n > 0 && !utf8.RuneStart(name[n]) {
		n--
	}

	return name[:n]
}

// relationChange は、CREATE・DROP・ALTER で始まる toks が、名前の引き方をどう変えうるかを返す（NameChange）。
func (s PostgresStatement) relationChange(toks []sqlToken) PostgresNameChange {
	verb := toks[0].word
	i, temp := skipObjectModifiers(toks)

	switch {
	case i >= len(toks):
		return PostgresNameChange{}
	case slices.Contains(allNamesKinds, toks[i].word),
		verb == wordDrop && toks[i].word != wordTable && hasWord(toks, "CASCADE"):
		return PostgresNameChange{All: true}
	case !slices.Contains(relationKinds, toks[i].word), verb == wordAlter && !movesName(toks):
		return PostgresNameChange{Unqualified: dropsUnnamed(verb, toks[i].word, toks)}
	}

	kind := toks[i].word

	i++
	for i < len(toks) && slices.Contains(namePrefixes, toks[i].word) {
		i++
	}

	// CREATE INDEX ON <テーブル> は、名前を書かない。PostgreSQL が付ける名前は、テーブルの名前と違う。
	if verb == wordCreate && kind == wordIndex && i < len(toks) && toks[i].word == "ON" {
		return PostgresNameChange{}
	}

	names, ok := s.relationNames(toks, i, verb == wordDrop, temp)
	if !ok {
		return PostgresNameChange{All: true}
	}

	if verb == wordAlter {
		// SET SCHEMA は、同じ名前のものを別のスキーマに置く。
		if setsSchema(toks) {
			names[0].Schema = ""
		}

		renamed, ok := s.renamedTo(toks)
		if !ok {
			return PostgresNameChange{All: true}
		}

		names = append(names, renamed...)
	}

	return PostgresNameChange{Unqualified: dropsUnnamed(verb, kind, toks), Names: names}
}

// DROP TABLE はパーティションを消し、ALTER … DROP COLUMN … CASCADE などは頼るビューを消す。
func dropsUnnamed(verb, kind string, toks []sqlToken) bool {
	return (verb == wordDrop && kind == wordTable) || (verb == wordAlter && dropsCascade(kind, toks))
}

// rollbackStep は、ROLLBACK の後ろの字句 rest から、ROLLBACK か ROLLBACK TO <名前> かを返す。
func (s PostgresStatement) rollbackStep(rest []sqlToken) (PostgresTransactionStep, string) {
	if len(rest) > 0 && (rest[0].word == "WORK" || rest[0].word == "TRANSACTION") {
		rest = rest[1:]
	}

	switch {
	case len(rest) > 0 && rest[0].word == "PREPARED":
		return PostgresTxNone, ""
	case len(rest) == 0 || rest[0].word != "TO":
		return PostgresTxRollback, ""
	}

	rest = rest[1:]
	if len(rest) > 0 && rest[0].word == wordSavepoint && startsName(rest, 1) {
		rest = rest[1:]
	}

	return PostgresTxRollbackTo, s.savepointName(rest)
}

// savepointName は、rest の最初の字句を、セーブポイントの名前として返す。名前として読めなければ空を返す。
func (s PostgresStatement) savepointName(rest []sqlToken) string {
	if len(rest) == 0 || (!isNameToken(rest[0]) && rest[0].kind != sqlTokenUnicodeQuoted) {
		return ""
	}

	name, ok := s.nameOf(s.sql, rest[0])
	if !ok {
		return ""
	}

	return name
}

// sameSchema は、スキーマ a と b が同じかを返す。一時表のスキーマは、pg_temp と pg_temp_<番号> を同じとみなす。
func sameSchema(a, b string) bool {
	return a == b || (strings.HasPrefix(a, tempSchema) && strings.HasPrefix(b, tempSchema))
}
