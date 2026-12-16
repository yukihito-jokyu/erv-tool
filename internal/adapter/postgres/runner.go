package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// sqlStateActiveTransaction は、トランザクションの中で流せない文（CREATE INDEX CONCURRENTLY など）を、
// トランザクションの中で流したときの SQLSTATE（active_sql_transaction）。
const sqlStateActiveTransaction = "25001"

// retryOutsideTransaction は、版を 1 つのトランザクションで囲んだために断られたときの SQLSTATE。
// transaction は、run がこれで断られたら、取り消してから囲まずに流し直す。
var retryOutsideTransaction = []string{
	// トランザクションの中で流せない文（CREATE INDEX CONCURRENTLY など）。
	sqlStateActiveTransaction,
	// unsafe_new_enum_value_usage。前の版で作った enum に ADD VALUE し、同じトランザクションで新しい値を使った。
	"55P04",
	// invalid_transaction_termination。COMMIT か ROLLBACK を中に持つ手続きを、トランザクションの中で CALL した。
	"2D000",
}

// txStatusIdle は、接続がトランザクションの外にいることを表す、ReadyForQuery の状態。
const txStatusIdle = 'I'

// ErrTransactionLeftOpen は、マイグレーションがトランザクションを開いたまま終わったことを表す。
var ErrTransactionLeftOpen = errors.New("postgres: the migration left a transaction open (BEGIN without COMMIT)")

// ErrCopyFromStdin は、COPY … FROM STDIN の文があることを表す。erv は COPY のデータを送れない。
var ErrCopyFromStdin = errors.New(
	"postgres: COPY ... FROM STDIN cannot be run, because erv does not send its data; write the rows as INSERT",
)

var _ usecase.MigrationRunner = (*MigrationRunner)(nil)

// MigrationRunner は、PostgreSQL にマイグレーションの SQL を流す接続を開く。
type MigrationRunner struct{}

// NewMigrationRunner は MigrationRunner を作る。
func NewMigrationRunner() *MigrationRunner {
	return &MigrationRunner{}
}

// Connect は url につなぐ。誤りには、パスワードを除いた接続先だけを出す。
func (*MigrationRunner) Connect(ctx context.Context, url domain.DatabaseURL) (usecase.MigrationSession, error) {
	conn, err := connect(ctx, url)
	if err != nil {
		return usecase.MigrationSession{}, err
	}

	lowers, err := lowersNonASCII(ctx, conn)
	if err != nil {
		return usecase.MigrationSession{}, errors.Join(err, conn.Close(context.WithoutCancel(ctx)))
	}

	s := &migrationSession{conn: conn, lowersNonASCII: lowers}

	return usecase.MigrationSession{
		Exec: s.exec, DataChanges: s.dataChanges, Transaction: s.transaction, Close: s.close,
	}, nil
}

type migrationSession struct {
	conn           *pgx.Conn
	atEnd          domain.PostgresNameChange
	rows           rowLog
	lowersNonASCII bool
}

// encodings は、PostgreSQL が文の名前をどのバイトにするかを決める、接続の文字コードとロケール。
type encodings struct {
	server, client string
	// lowersNonASCII は、PostgreSQL が引用符の無い名前の ASCII の外のバイトを、ロケールで小文字にしうること。
	lowersNonASCII bool
}

// splitsASCII は、client_encoding が、2 バイト目に ASCII のバイトを使いうる、クライアントにだけ使える文字コードで、
// sql に ASCII の外のバイトがあること。erv は文を UTF-8 として区切るので、そうした問い合わせを、PostgreSQL と同じ位置で
// 文に区切れるとは限らない（「ソ」の 2 バイト目の \ を、E 文字列の中で引用符を逃がす印と読むなど）。
func (e encodings) splitsASCII(sql string) bool {
	switch e.client {
	case "SJIS", "BIG5", "GBK", "UHC", "GB18030", "JOHAB", "SHIFT_JIS_2004":
		return strings.ContainsFunc(sql, func(r rune) bool { return r >= utf8.RuneSelf })
	default:
		return false
	}
}

// localeSQL は、DB の lc_ctype と、DB の文字コードの 1 文字の最大のバイト数を返す。
const localeSQL = `SELECT d.datctype, pg_catalog.pg_encoding_max_length(d.encoding)
FROM pg_catalog.pg_database d WHERE d.datname OPERATOR(pg_catalog.=) pg_catalog.current_database()`

// lowersNonASCII は、PostgreSQL が引用符の無い名前の ASCII の外のバイトを小文字にしうるかを返す。PostgreSQL は、
// 1 バイトの文字コードの DB では、名前のバイトを 1 つずつ lc_ctype の tolower にかける。UTF8 の DB では引かずに偽を返す。
func lowersNonASCII(ctx context.Context, conn *pgx.Conn) (bool, error) {
	if conn.PgConn().ParameterStatus("server_encoding") == "UTF8" {
		return false, nil
	}

	var (
		ctype    string
		maxBytes int
	)

	if err := conn.QueryRow(ctx, localeSQL).Scan(&ctype, &maxBytes); err != nil {
		return false, fmt.Errorf("postgres: read lc_ctype: %w", err)
	}

	return maxBytes == 1 && ctype != "C" && ctype != "POSIX", nil
}

// exec は、sql を simple query の 1 つの問い合わせとして送る。sql に複数の文があれば、PostgreSQL が 1 つの暗黙の
// トランザクションとして流す。そのため、トランザクションの中で流せない文は、sql にそれ 1 つのときだけ流せる。
// line は sql が始まるファイルの中の行で、誤りの行をファイルの中で数えるのに使う。
// 文ごとの結果（コマンドタグ）を読み、文が変えた行を s.rows に足す（record）。
func (s *migrationSession) exec(ctx context.Context, sql string, line int) error {
	// PostgreSQL は、問い合わせを受け取ったときの client_encoding で、問い合わせ全体を直す。中の SET は次の問い合わせから効く。
	enc := encodings{
		server:         s.conn.PgConn().ParameterStatus("server_encoding"),
		client:         s.conn.PgConn().ParameterStatus("client_encoding"),
		lowersNonASCII: s.lowersNonASCII,
	}

	unsplit := enc.splitsASCII(sql)

	// COPY … FROM STDIN を送ると、PostgreSQL がデータを待ち、pgx の Exec は返らない。送る前に誤りにする。
	if n := copyFromStdinLine(sql, unsplit); n > 0 {
		return fmt.Errorf("line %d: %w", line+n-1, ErrCopyFromStdin)
	}

	inTx := s.conn.PgConn().TxStatus() != txStatusIdle

	var split []domain.PostgresStatement
	if !unsplit {
		split = domain.SplitPostgresSQL(sql)
	}

	triggersBefore, err := eventTriggersBefore(ctx, s.conn, split, inTx)
	if err != nil {
		return err
	}

	tags, err := execTags(ctx, s.conn.PgConn(), sql)
	if err != nil {
		return execError(err, sql, line)
	}

	var (
		stmts  []domain.PostgresStatement
		paired bool
	)

	if !unsplit {
		stmts, paired = pairStatements(sql, tags, enc)
	}

	if !inTx {
		s.atEnd = domain.PostgresNameChange{}
	}

	eventTriggers, err := eventTriggersOn(ctx, s.conn, stmts, triggersBefore)
	if err != nil {
		return err
	}

	idleAfter := s.conn.PgConn().TxStatus() == txStatusIdle

	var lookupSafe []bool

	lookupSafe, s.atEnd = lookupSafety(stmts, s.atEnd, idleAfter, eventTriggers)

	// 組めない問い合わせが、トランザクションが終わるときに名前の引き方を変える文（SET LOCAL など）を流したかは分からない。
	if !paired && !idleAfter {
		s.atEnd = domain.PostgresNameChange{All: true}
	}

	s.rows.startQuery(inTx)

	if unsplit {
		return s.recordUnsplit(tags, sql)
	}

	return s.record(ctx, stmts, tags, lookupSafe, enc)
}

// copyFromStdinLine は、sql の COPY … FROM STDIN の文が始まる、sql の中の行（1 から）を返す。無ければ 0。
// 文に区切れない問い合わせ（unsplit）は、どこかに COPY と STDIN の語があれば 1 を返す。
func copyFromStdinLine(sql string, unsplit bool) int {
	if unsplit {
		if mentions(sql, "COPY") && mentions(sql, "STDIN") {
			return 1
		}

		return 0
	}

	for _, st := range domain.SplitPostgresSQL(sql) {
		if n := st.CopyFromStdinLine(); n > 0 {
			return n
		}
	}

	return 0
}

// dataChanges は、流した文が変えた行のうち、取り消していないものを、流した順に返す。
func (s *migrationSession) dataChanges() []domain.DataChange {
	return s.rows.all()
}

// execTags は、sql を simple query で送り、文ごとのコマンドタグを返す。
// pgx の Conn.Exec は最後の文のタグしか返さないので、文ごとの結果を読む。文が返す行は持たずに読み捨てる。
// 空の問い合わせ（コメントだけなど）の結果はタグが空なので除く。
func execTags(ctx context.Context, conn *pgconn.PgConn, sql string) ([]pgconn.CommandTag, error) {
	mrr := conn.Exec(ctx, sql)

	var tags []pgconn.CommandTag

	for mrr.NextResult() {
		// 誤りは、mrr.Close が同じものを返す。
		tag, _ := mrr.ResultReader().Close()
		if tag.String() != "" {
			tags = append(tags, tag)
		}
	}

	if err := mrr.Close(); err != nil {
		return nil, err //nolint:wrapcheck // 呼ぶ側の execError が、行と直し方を付けて包む
	}

	return tags, nil
}

// execError は、sql を流したときの誤り err に、ファイルの中の行と、分かれば直し方を付ける。
func execError(err error, sql string, line int) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return fmt.Errorf("postgres: %w", err)
	}

	if pgErr.Code == sqlStateActiveTransaction {
		err = fmt.Errorf("%w; erv sends a migration statement as one query, "+
			"so a statement that cannot run in a transaction block must be the only one in it", err)
	}

	if n := domain.SQLLineAt(sql, int(pgErr.Position)); n > 0 {
		err = fmt.Errorf("line %d: %w", line+n-1, err)
	}

	return err
}

// transaction は、BEGIN してから run を呼び、run が誤りを返さなければ COMMIT し、返せば ROLLBACK する。
// run が retryOutsideTransaction の SQLSTATE で断られたら、ROLLBACK してから、囲まずに run をもう一度呼ぶ。
// 取り消したので、前の文を二重に流さない。ROLLBACK できなければ、流し直さずに誤りを返す。
func (s *migrationSession) transaction(ctx context.Context, run func() error) error {
	s.rows.startQuery(s.conn.PgConn().TxStatus() != txStatusIdle)

	if _, err := s.conn.Exec(ctx, "BEGIN"); err != nil {
		return fmt.Errorf("postgres: begin: %w", err)
	}

	runErr := run()
	if runErr == nil {
		if _, err := s.conn.Exec(ctx, "COMMIT"); err != nil {
			return fmt.Errorf("postgres: commit: %w", err)
		}

		return s.rows.apply(domain.PostgresTxCommit, "")
	}

	// run の中の文がトランザクションを閉じていれば（COMMIT を流した後に失敗した）、ROLLBACK は何も取り消さない。
	if s.conn.PgConn().TxStatus() != txStatusIdle {
		if err := s.rows.apply(domain.PostgresTxRollback, ""); err != nil {
			return errors.Join(runErr, err)
		}
	}

	if _, err := s.conn.Exec(ctx, "ROLLBACK"); err != nil {
		return errors.Join(runErr, fmt.Errorf("postgres: rollback: %w", err))
	}

	var pgErr *pgconn.PgError
	if errors.As(runErr, &pgErr) && slices.Contains(retryOutsideTransaction, pgErr.Code) &&
		s.conn.PgConn().TxStatus() == txStatusIdle {
		return run()
	}

	return runErr
}

// close は接続を閉じる。トランザクションを開いたままなら、閉じて（流したものを取り消して）ErrTransactionLeftOpen を返す。
func (s *migrationSession) close(ctx context.Context) error {
	open := s.conn.PgConn().TxStatus() != txStatusIdle

	closeErr := s.conn.Close(ctx)
	if open {
		return errors.Join(ErrTransactionLeftOpen, closeErr)
	}

	if closeErr != nil {
		return fmt.Errorf("postgres: close: %w", closeErr)
	}

	return nil
}
