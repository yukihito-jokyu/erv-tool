package postgres

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// resolveTableSQL は、文に書いたテーブルの名前を、文を流したのと同じ接続の search_path で、スキーマと名前に直す。
// to_regclass は、テーブルが無ければ誤りにせず NULL を返す。一時表のスキーマ（pg_temp_<番号>）は、番号が接続ごとに
// 変わるので、どの接続でも同じ pg_temp と書く。
// 行を変えられるもの（テーブル・パーティションを持つテーブル・ビュー・外部テーブル）だけを引く。行を変えた後に、同じ名前の
// 索引やシーケンスを引いたなら、名前の引き方が変わったので、テーブルを分からないものにする。
// 名前は 16 進の文字で送り受けし、接続の今の client_encoding に左右されないようにする。$1 は書いた名前のバイト、
// $2 は文を受け取ったときの client_encoding で、サーバーが文を直したのと同じに直す。$3 は返す名前の文字コード。
// 文と同じ接続で引くので、文が search_path を pg_catalog より前に置いたスキーマの演算子を使わないよう、演算子も
// pg_catalog で書く。
const resolveTableSQL = `SELECT
  pg_catalog.encode(pg_catalog.convert_to(
    CASE WHEN n.oid OPERATOR(pg_catalog.=) pg_catalog.pg_my_temp_schema() THEN 'pg_temp' ELSE n.nspname::text END, $3),
    'hex'),
  pg_catalog.encode(pg_catalog.convert_to(c.relname::text, $3), 'hex')
FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
WHERE c.oid OPERATOR(pg_catalog.=) pg_catalog.to_regclass(pg_catalog.convert_from(pg_catalog.decode($1, 'hex'), $2))
  AND c.relkind OPERATOR(pg_catalog.=) ANY ('{r,p,v,f}')`

// rowLog は、1 本の接続で流した文が変えた行を、流した順に持つ。取り消した文の分は除く。
type rowLog struct {
	changes []domain.DataChange
	// txStart は、今のトランザクション（BEGIN で始めたものか、問い合わせの暗黙のもの）が始まったときの changes の長さ。
	txStart int
	// savepoints は、今のトランザクションのセーブポイント。古い順。
	savepoints []savepoint
}

// savepoint は、セーブポイントの名前と、それを置いたときの changes の長さ。名前が分からなければ空。
type savepoint struct {
	name string
	at   int
}

// startQuery は、問い合わせを流す前に呼ぶ。inTx は、問い合わせの前にトランザクションの中にいること。
// 外にいれば、問い合わせが暗黙のトランザクションを始める。PostgreSQL は、問い合わせの中の BEGIN の前の文も
// BEGIN で始めたトランザクションに入れ、BEGIN の無い ROLLBACK は、問い合わせの中の前の文を取り消す。
func (l *rowLog) startQuery(inTx bool) {
	if !inTx {
		l.txStart, l.savepoints = len(l.changes), nil
	}
}

func (l *rowLog) add(c domain.DataChange) {
	l.changes = append(l.changes, c)
}

// apply は、トランザクションを進める文の step を当てる。name はセーブポイントの名前で、分からなければ空。
// 無いセーブポイントの名前なら、PostgreSQL が誤りにするので、何もしない。
// 名前の分からないセーブポイントがあり、RELEASE・ROLLBACK TO の先が 1 つに決まらなければ、先になりうるセーブポイントの名前を
// 分からないものにする。ROLLBACK TO なら、先になりうるもののうち、いちばん古いものまで戻し、戻したかもしれない行の代わりに
// DataChangeUnknown を足す。
func (l *rowLog) apply(step domain.PostgresTransactionStep, name string) error {
	switch step {
	case domain.PostgresTxCommit:
		l.txStart, l.savepoints = len(l.changes), nil
	case domain.PostgresTxRollback:
		l.changes, l.savepoints = l.changes[:l.txStart], nil
	case domain.PostgresTxSavepoint:
		l.savepoints = append(l.savepoints, savepoint{name: name, at: len(l.changes)})
	case domain.PostgresTxRelease:
		i, sure := l.savepointIndex(name)

		switch {
		case i < 0:
		case sure:
			l.savepoints = l.savepoints[:i]
		default:
			l.forgetNames(i)
		}

	case domain.PostgresTxRollbackTo:
		i, sure := l.savepointIndex(name)

		switch {
		case i < 0:
		case sure:
			l.changes, l.savepoints = l.changes[:l.savepoints[i].at], l.savepoints[:i+1]
		default:
			return l.rollbackToUnsure(i)
		}

	case domain.PostgresTxNone, domain.PostgresTxBegin:
	}

	return nil
}

func (l *rowLog) forgetNames(i int) {
	for j := i; j < len(l.savepoints); j++ {
		l.savepoints[j].name = ""
	}
}

// rollbackToUnsure は、i から後ろのセーブポイントのどれまで戻したか分からない ROLLBACK TO を当てる。i まで戻す。
// i から後ろのセーブポイントは、残ったかもしれないので、名前を分からないものにして残す。どれも同じところに置いたものでなければ、
// 戻したかもしれない行の代わりに DataChangeUnknown を足し、後でそこまで戻しても消さないようにする。
func (l *rowLog) rollbackToUnsure(i int) error {
	at := l.savepoints[i].at
	l.changes = l.changes[:at]
	l.forgetNames(i)

	if !slices.ContainsFunc(l.savepoints[i:], func(sp savepoint) bool { return sp.at != at }) {
		return nil
	}

	for j := i; j < len(l.savepoints); j++ {
		l.savepoints[j].at = at + 1
	}

	return l.addUnknown()
}

func (l *rowLog) addUnknown() error {
	c, err := domain.NewDataChange(domain.DataChangeParams{Kind: domain.DataChangeUnknown})
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}

	l.add(c)

	return nil
}

// all は、取り消していない変えた行を、流した順に返す。
func (l *rowLog) all() []domain.DataChange {
	return slices.Clone(l.changes)
}

// savepointIndex は、name（分からなければ空）の文が指しうるセーブポイントのうち、いちばん古いものの位置と、
// 指すものが 1 つに決まるかを返す。PostgreSQL は、同じ名前のうちいちばん新しいものを指す。名前の分からないセーブポイントは、
// どの名前とも同じかもしれない。指しうるものが無ければ -1 を返す。
func (l *rowLog) savepointIndex(name string) (int, bool) {
	oldest, count := -1, 0

	for i, sp := range slices.Backward(l.savepoints) {
		if sp.name != "" && name != "" && sp.name != name {
			continue
		}

		oldest, count = i, count+1

		// 名前の同じセーブポイントより古いものは指さない。
		if sp.name != "" && name != "" {
			break
		}
	}

	return oldest, count == 1
}

// record は、1 つの問い合わせを流した結果のコマンドタグ tags（空の結果を除いたもの）から、文が変えた行を s.rows に
// 足し、トランザクションを進める文（BEGIN・COMMIT・ROLLBACK・SAVEPOINT など）を s.rows に当てる。
// stmts は、tags と組んだ文（pairStatements）。組めなければ nil。lookupSafe は lookupSafety の結果。
// enc は、問い合わせを受け取ったときの接続の文字コード。
func (s *migrationSession) record(
	ctx context.Context, stmts []domain.PostgresStatement, tags []pgconn.CommandTag, lookupSafe []bool, enc encodings,
) error {
	for i, tag := range tags {
		var stmt *domain.PostgresStatement
		if stmts != nil {
			stmt = &stmts[i]
		}

		stepped, err := s.rows.step(tag, stmt)
		if err != nil {
			return err
		}

		if stepped {
			continue
		}

		c, ok, err := s.dataChange(ctx, tag, stmt, stmt != nil && lookupSafe[i], enc)
		if err != nil {
			return err
		}

		if ok {
			s.rows.add(c)
		}
	}

	return nil
}

// recordUnsplit は、文に区切れない問い合わせ sql の結果のコマンドタグ tags を s.rows に当てる。トランザクションを進める
// 文はタグから読み、行を変えたかもしれない文は、テーブルも種類も行数も分からない DataChangeUnknown にする。
func (s *migrationSession) recordUnsplit(tags []pgconn.CommandTag, sql string) error {
	hides := hidesRowChange(sql)

	for _, tag := range tags {
		stepped, err := s.rows.step(tag, nil)
		if err != nil {
			return err
		}

		if stepped {
			continue
		}

		_, changed := dataChangeOf(tag, nil)
		if !changed && (!hides || (!tag.Select() && tag.String() != "EXPLAIN")) {
			continue
		}

		if err = s.rows.addUnknown(); err != nil {
			return err
		}
	}

	return nil
}

// hidesRowChange は、文に区切れない問い合わせ sql の SELECT と EXPLAIN が、行を変えたかもしれないかを返す。文を読めないので、
// データを変える CTE と EXPLAIN ANALYZE（準備した文の EXECUTE を含む）に要る語が、sql のどこかにあるかで決める。
func hidesRowChange(sql string) bool {
	// ANALY は、EXPLAIN の ANALYZE と、PostgreSQL が同じに読む英国式の綴りの両方に当たる。
	return mentions(sql, "WITH", "ANALY") && mentions(sql, "INSERT", "UPDATE", "DELETE", "MERGE", "EXECUTE")
}

// mentions は、sql のどこかに、words のどれかが、大文字と小文字を区別せずにあるかを返す。
func mentions(sql string, words ...string) bool {
	upper := strings.ToUpper(sql)

	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(upper, w) })
}

// step は、tag を返した文 stmt（分からなければ nil）がトランザクションを進める文なら、それを当てて stepped を真にする。
// 取り消したのが ROLLBACK か ROLLBACK TO か分からなければ、rollbackUnsure で当てる。
func (l *rowLog) step(tag pgconn.CommandTag, stmt *domain.PostgresStatement) (bool, error) {
	step, name, uncertain := transactionStep(tag, stmt)
	if step == domain.PostgresTxNone {
		return false, nil
	}

	if uncertain {
		return true, l.rollbackUnsure()
	}

	return true, l.apply(step, name)
}

// rollbackUnsure は、ROLLBACK か、どれかのセーブポイントまでの ROLLBACK TO か分からない取り消しを当てる。
// トランザクションの始まりまで戻し、取り消しすぎたかもしれない行の代わりに DataChangeUnknown を足す。
// ROLLBACK TO なら、セーブポイントは残るので、名前を分からないものにして、足した DataChangeUnknown の後ろに置き直す。
func (l *rowLog) rollbackUnsure() error {
	l.changes = l.changes[:l.txStart]
	if err := l.addUnknown(); err != nil {
		return err
	}

	for i := range l.savepoints {
		l.savepoints[i] = savepoint{at: len(l.changes)}
	}

	return nil
}

// transactionStep は、tag を返した文 stmt がトランザクションをどう進めたかと、セーブポイントの名前を返す。
// stmt が分からなければ tag から読む。tag の ROLLBACK は ROLLBACK TO とも読めるので、ROLLBACK として uncertain を真にする。
// tag の SAVEPOINT・RELEASE は、名前の分からないセーブポイントを置く・外すとする。
func transactionStep(
	tag pgconn.CommandTag, stmt *domain.PostgresStatement,
) (domain.PostgresTransactionStep, string, bool) {
	if stmt != nil {
		step, name := stmt.TransactionStep()
		// 失敗したトランザクションの COMMIT は、取り消して ROLLBACK を返す。
		if step == domain.PostgresTxCommit && tag.String() == "ROLLBACK" {
			step = domain.PostgresTxRollback
		}

		return step, name, false
	}

	switch tag.String() {
	case "BEGIN", "START TRANSACTION":
		return domain.PostgresTxBegin, "", false
	case "COMMIT":
		return domain.PostgresTxCommit, "", false
	case "ROLLBACK":
		return domain.PostgresTxRollback, "", true
	case "SAVEPOINT":
		return domain.PostgresTxSavepoint, "", false
	case "RELEASE":
		return domain.PostgresTxRelease, "", false
	}

	return domain.PostgresTxNone, "", false
}

// dataChange は、tag を返した文 stmt（分からなければ nil）が変えた行を返す。行を変えていなければ ok は偽。
// 行数は、PostgreSQL が返すコマンドタグ（INSERT 0 4・UPDATE 4 など）から取る。
// テーブルは、文の先頭に書いた対象（INSERT INTO <テーブル> など）を、流した後に同じ接続で pg_class から引く（resolveTable）。
// 対象が読めない文（WITH … INSERT など）と、流した後に引くと違うかもしれない文（lookupSafe が偽）は、
// テーブルを分からないものにする。
// 行数を返さない TRUNCATE は行数を分からないものに、中で行を変えたかを返さない DO・CALL と、
// 足したか直したかを返さない INSERT … ON CONFLICT DO UPDATE は DataChangeUnknown にする。
// 0 行の文と、行を変えない文（SELECT など）は ok を偽にする。
func (s *migrationSession) dataChange(
	ctx context.Context, tag pgconn.CommandTag, stmt *domain.PostgresStatement, lookupSafe bool, enc encodings,
) (domain.DataChange, bool, error) {
	p, ok := dataChangeOf(tag, stmt)
	if !ok {
		return domain.DataChange{}, false, nil
	}

	if lookupSafe && stmt.Target() != "" {
		table, err := resolveTable(ctx, s.conn, stmt.Target(), enc)
		if err != nil {
			return domain.DataChange{}, false, err
		}

		p.Table = table
	}

	c, err := domain.NewDataChange(p)
	if err != nil {
		return domain.DataChange{}, false, fmt.Errorf("postgres: %w", err)
	}

	return c, true, nil
}

// lookupSafety は、1 つの問い合わせの文 stmts ごとに、流した後にテーブルを引いても、流したときと同じものを引くかを返す。
// 後ろの文が対象の名前の引き方を変えうる（NameChange が対象を覆う）か、トランザクションが終わるときに対象の名前の
// 引き方が変わりうる（前に流した SET LOCAL や ON COMMIT DROP の一時表。NameChangeAtTransactionEnd）ときに、文の後ろで
// トランザクションが終わる（後ろに COMMIT などがあるか、問い合わせの後でトランザクションの外にいる）なら偽。
// atEnd は、問い合わせの前から、トランザクションが終わるときに変わりうるもの、idleAfter は、問い合わせの後でトランザクションの
// 外にいること。問い合わせの後も、トランザクションが終わるときに変わりうるものを返す。
// トランザクションを閉じる文の後ろでは、変わりうるものを空にする。同じ問い合わせの中のセーブポイントまでの ROLLBACK TO の後ろでは、
// セーブポイントを置いたときに戻す（atEndAfter）。
// eventTriggers は、問い合わせの間にイベントトリガーが動いたかもしれないこと。そうなら、イベントトリガーを動かしうる後ろの文は、
// どの名前の引き方も変えうるとする。
func lookupSafety(
	stmts []domain.PostgresStatement, atEnd domain.PostgresNameChange, idleAfter, eventTriggers bool,
) ([]bool, domain.PostgresNameChange) {
	safe := make([]bool, len(stmts))
	atEndAt := make([]domain.PostgresNameChange, len(stmts))

	var marks []atEndMark

	for i, st := range stmts {
		atEndAt[i] = atEnd
		atEnd, marks = atEndAfter(st, atEnd, marks)
	}

	var later domain.PostgresNameChange

	ended := idleAfter

	for i := len(stmts) - 1; i >= 0; i-- {
		safe[i] = !later.Covers(stmts[i]) && (!ended || !atEndAt[i].Covers(stmts[i]))

		c := stmts[i].NameChange()
		if eventTriggers && stmts[i].FiresEventTriggers() {
			c = domain.PostgresNameChange{All: true}
		}

		later = later.With(c)
		ended = ended || endsTransaction(stmts[i])
	}

	if idleAfter {
		return safe, domain.PostgresNameChange{}
	}

	return safe, atEnd
}

// eventTriggersSQL は、イベントトリガーがあるかを返す。止めた（evtenabled が D の）ものも入れる。問い合わせの中の関数が、
// 止めたものを動かしてから止めうる。
// 文と同じ接続で引くので、一時表を引かないよう、pg_catalog で書く。
const eventTriggersSQL = `SELECT EXISTS (SELECT FROM pg_catalog.pg_event_trigger)`

// eventTriggersBefore は、1 つの問い合わせの文 stmts を流す前に、流す間にイベントトリガーが動くかもしれないかを返す。
// stmts にイベントトリガーを動かしうる文が無ければ偽を、イベントトリガーを作るか、変えるか、消す文か、利用者の関数を呼びうる文
// （関数が作って消しうる）の後ろにイベントトリガーを動かしうる文があれば真を、引かずに返す。関数を呼んだ文そのものには、
// 関数が作ったイベントトリガーは動かない。PostgreSQL は、文を始めたときにイベントトリガーが無ければ、動かす用意をしない。
// ほかは、今イベントトリガーがあるかを引く。動いたイベントトリガーや問い合わせの中の関数が、それを止めるか消すと、
// 流した後に引いても分からない。inTx（トランザクションの中にいる）で、stmts が SetsTransaction の文を含めば、
// 先に引くとその SET が誤りになるので、引かずに真を返す。
func eventTriggersBefore(
	ctx context.Context,
	conn *pgx.Conn,
	stmts []domain.PostgresStatement,
	inTx bool,
) (bool, error) {
	switch {
	case !slices.ContainsFunc(stmts, domain.PostgresStatement.FiresEventTriggers):
		return false, nil
	case slices.ContainsFunc(stmts, domain.PostgresStatement.ChangesEventTriggers),
		firesAfterFunction(stmts),
		inTx && slices.ContainsFunc(stmts, domain.PostgresStatement.SetsTransaction):
		return true, nil
	}

	return hasEventTriggers(ctx, conn)
}

// eventTriggersOn は、1 つの問い合わせの文 stmts を流す間に、イベントトリガーが動いたかもしれないかを返す（lookupSafety）。
// before は、流す前の eventTriggersBefore。偽でも、stmts にイベントトリガーを動かしうる文があり、流した後にイベントトリガーが
// あれば真。問い合わせの中の関数が作ったかもしれない。
func eventTriggersOn(
	ctx context.Context, conn *pgx.Conn, stmts []domain.PostgresStatement, before bool,
) (bool, error) {
	if before || !slices.ContainsFunc(stmts, domain.PostgresStatement.FiresEventTriggers) {
		return before, nil
	}

	return hasEventTriggers(ctx, conn)
}

func firesAfterFunction(stmts []domain.PostgresStatement) bool {
	i := slices.IndexFunc(stmts, domain.PostgresStatement.CallsFunctions)

	return i >= 0 && slices.ContainsFunc(stmts[i+1:], domain.PostgresStatement.FiresEventTriggers)
}

func hasEventTriggers(ctx context.Context, conn *pgx.Conn) (bool, error) {
	var on bool
	if err := conn.QueryRow(ctx, eventTriggersSQL, pgx.QueryExecModeExec).Scan(&on); err != nil {
		return false, fmt.Errorf("postgres: read event triggers: %w", err)
	}

	return on, nil
}

// atEndMark は、問い合わせの中のセーブポイントの名前（分からなければ空）と、それを置いたときの、トランザクションが終わるときに
// 変わりうるもの。
type atEndMark struct {
	name  string
	atEnd domain.PostgresNameChange
}

// atEndAfter は、トランザクションが終わるときに変わりうるもの atEnd と、問い合わせの中のセーブポイント marks を、文 st を
// 流した後のものにする。ROLLBACK TO と RELEASE は、指すセーブポイントが marks の中で 1 つに決まるときだけ当てる。
// 決まらなければ（前の問い合わせのセーブポイントかもしれなければ）、atEnd を狭めずに残す。
func atEndAfter(
	st domain.PostgresStatement, atEnd domain.PostgresNameChange, marks []atEndMark,
) (domain.PostgresNameChange, []atEndMark) {
	if endsTransaction(st) {
		return domain.PostgresNameChange{}, nil
	}

	step, name := st.TransactionStep()

	switch step {
	case domain.PostgresTxSavepoint:
		return atEnd, append(marks, atEndMark{name: name, atEnd: atEnd})
	case domain.PostgresTxRollbackTo:
		if i := markIndex(marks, name); i >= 0 {
			return marks[i].atEnd, marks[:i+1]
		}

	case domain.PostgresTxRelease:
		if i := markIndex(marks, name); i >= 0 {
			return atEnd, marks[:i]
		}

	case domain.PostgresTxNone, domain.PostgresTxBegin, domain.PostgresTxCommit, domain.PostgresTxRollback:
	}

	return atEnd.With(st.NameChangeAtTransactionEnd()), marks
}

// markIndex は、name のセーブポイントのうち、いちばん新しいものの marks の中の位置を返す。name が空か、それより新しい
// 名前の分からないセーブポイントがあるか、marks に無ければ -1 を返す。
func markIndex(marks []atEndMark, name string) int {
	for i, m := range slices.Backward(marks) {
		if name == "" || m.name == "" {
			return -1
		}

		if m.name == name {
			return i
		}
	}

	return -1
}

// endsTransaction は、st がトランザクションを閉じる文（COMMIT・ROLLBACK など）かを返す。
func endsTransaction(st domain.PostgresStatement) bool {
	v := st.Verb()

	return st.ControlsTransaction() && v != "BEGIN" && v != "START"
}

// rowTagVerbs は、行を変えたことを返すコマンドタグの最初の語。
var rowTagVerbs = []string{"INSERT", "UPDATE", "DELETE", "MERGE", "COPY"}

// pairStatements は、sql を分けた文のうち空でないものを、同じ順に tags（空の結果を除いたもの）と組んで返す。
// 空の文（「;;」の後ろ）には、PostgreSQL は結果を返さない。
// 数が合わないか、行を変えたタグ（rowTagVerbs）の語が、組んだ文の最初の語とも WITH・EXECUTE とも違えば、
// 組めないとして ok を偽にする。
func pairStatements(sql string, tags []pgconn.CommandTag, enc encodings) ([]domain.PostgresStatement, bool) {
	var stmts []domain.PostgresStatement

	for _, st := range domain.SplitPostgresSQL(sql) {
		if !st.Empty() {
			stmts = append(stmts, st.OnConnection(enc.server, enc.client, enc.lowersNonASCII))
		}
	}

	if len(stmts) != len(tags) {
		return nil, false
	}

	for i, tag := range tags {
		if !isRowTag(tag) {
			continue
		}

		verb, _, _ := strings.Cut(tag.String(), " ")
		if v := stmts[i].Verb(); v != verb && v != "WITH" && v != "EXECUTE" {
			return nil, false
		}
	}

	return stmts, true
}

// isRowTag は、tag が行を変えたことを返すタグ（rowTagVerbs で始まる）かを返す。
func isRowTag(tag pgconn.CommandTag) bool {
	verb, _, _ := strings.Cut(tag.String(), " ")

	return slices.Contains(rowTagVerbs, verb)
}

// dataChangeOf は、コマンドタグ tag から、文が変えた行の種類と行数を返す。行を変えていなければ ok は偽。
// stmt は、そのタグを返した文。分からなければ nil。COPY は、stmt が COPY … TO なら行を変えていないとし、
// stmt が分からなければ DataChangeUnknown にする。
func dataChangeOf(tag pgconn.CommandTag, stmt *domain.PostgresStatement) (domain.DataChangeParams, bool) {
	// 括弧の中で行を変えた文（データを変える CTE など）の行は、タグに出ない。
	if stmt != nil && (tag.Select() || isRowTag(tag)) && stmt.NestsRowChange() {
		return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true
	}

	var kind domain.DataChangeKind

	switch {
	case tag.Insert():
		kind = domain.DataChangeInsert
		// 文が分からなければ、ON CONFLICT DO UPDATE で直したかも分からないが、決めのとおり insert にする。
		if stmt != nil && stmt.UpdatesOnConflict() {
			kind = domain.DataChangeUnknown
		}

	case tag.Update(), strings.HasPrefix(tag.String(), "MERGE "):
		kind = domain.DataChangeUpdate
	case tag.Delete():
		kind = domain.DataChangeDelete
	case strings.HasPrefix(tag.String(), "COPY "):
		// 文が分からなければ、COPY … TO（行を変えない）か COPY … FROM かも分からない。
		switch {
		case stmt == nil:
			return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true
		case !stmt.CopiesIn():
			return domain.DataChangeParams{}, false
		}

		kind = domain.DataChangeInsert

	case tag.String() == "EXPLAIN":
		// EXPLAIN ANALYZE は文を流すが、タグに変えた行の数が出ない。
		if stmt == nil || !stmt.AnalyzesRowChange() {
			return domain.DataChangeParams{}, false
		}

		return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true

	case tag.String() == "TRUNCATE TABLE":
		return domain.DataChangeParams{Kind: domain.DataChangeDelete}, true
	case tag.String() == "DO", tag.String() == "CALL":
		return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true
	default:
		return domain.DataChangeParams{}, false
	}

	if tag.RowsAffected() == 0 {
		return domain.DataChangeParams{}, false
	}

	return domain.DataChangeParams{Kind: kind, Rows: tag.RowsAffected()}, true
}

// resolveTable は、文に書いたテーブルの名前 name を、スキーマと名前に直す。テーブルが無ければゼロ値を返す。
// enc は、問い合わせを受け取ったときの接続の文字コード。サーバーは、問い合わせ全体をそのときの client_encoding から直すので、
// 名前も同じに直して引く。問い合わせの中や後で client_encoding を変えても、引き方は変わらない。
// 返す名前は、カタログを読むときと同じ readEncoding（ふつうは UTF8）に直して受け、ER 図の表の名前と同じにする。
// 引いた名前が UTF-8 でなければ、ゼロ値（分からないテーブル）を返す。UTF8 でないサーバーは、UTF-8 で送った長い名前を
// 文字の途中で切ることがある。そうした名前は、search_path から修飾なしで引いたときも返る。
func resolveTable(ctx context.Context, conn *pgx.Conn, name string, enc encodings) (domain.TableNameParams, error) {
	var namespace, table string

	err := conn.QueryRow(ctx, resolveTableSQL, pgx.QueryExecModeExec,
		hex.EncodeToString([]byte(name)), enc.client, readEncoding(enc.server)).Scan(&namespace, &table)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TableNameParams{}, nil
	}

	if err != nil {
		return domain.TableNameParams{}, fmt.Errorf("postgres: resolve table %s: %w", name, err)
	}

	nsBytes, nsErr := hex.DecodeString(namespace)
	tableBytes, tableErr := hex.DecodeString(table)

	if err = errors.Join(nsErr, tableErr); err != nil {
		return domain.TableNameParams{}, fmt.Errorf("postgres: resolve table %s: %w", name, err)
	}

	p := domain.TableNameParams{Namespace: string(nsBytes), Name: string(tableBytes)}
	if !utf8.ValidString(p.Namespace) || !utf8.ValidString(p.Name) {
		return domain.TableNameParams{}, nil
	}

	return p, nil
}
