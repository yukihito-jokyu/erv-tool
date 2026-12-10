package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// sqlStateActiveTransaction は、トランザクションの中で流せない文（CREATE INDEX CONCURRENTLY など）を、
// トランザクションの中で流したときの SQLSTATE（active_sql_transaction）。
const sqlStateActiveTransaction = "25001"

// txStatusIdle は、接続がトランザクションの外にいることを表す、ReadyForQuery の状態。
const txStatusIdle = 'I'

// ErrTransactionLeftOpen は、マイグレーションがトランザクションを開いたまま終わったことを表す。
var ErrTransactionLeftOpen = errors.New("postgres: the migration left a transaction open (BEGIN without COMMIT)")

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

	s := &migrationSession{conn: conn}

	return usecase.MigrationSession{Exec: s.exec, Close: s.close}, nil
}

type migrationSession struct {
	conn *pgx.Conn
}

// exec は、sql を simple query の 1 つの問い合わせとして送る。sql に複数の文があれば、PostgreSQL が 1 つの暗黙の
// トランザクションとして流す。そのため、トランザクションの中で流せない文は、sql にそれ 1 つのときだけ流せる。
func (s *migrationSession) exec(ctx context.Context, sql string) error {
	_, err := s.conn.Exec(ctx, sql)
	if err == nil {
		return nil
	}

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return fmt.Errorf("postgres: %w", err)
	}

	if pgErr.Code == sqlStateActiveTransaction {
		err = fmt.Errorf("%w; erv sends a migration statement as one query, "+
			"so a statement that cannot run in a transaction block must be the only one in it", err)
	}

	if line := lineAt(sql, pgErr.Position); line > 0 {
		err = fmt.Errorf("line %d: %w", line, err)
	}

	return err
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

// lineAt は、PostgreSQL が返した誤りの場所 position（sql の 1 から数えた文字の位置）が、sql の何行目かを返す。
// 改行は \n・\r\n・\r のどれでもよく、改行の文字はその前の行に数える。
// 入力の終わりで起きた誤りでは、position が文字数 + 1 になる。そのときは最後の文字の行（空なら 1）を返す。
// 場所が無い（0）か、それより後ろなら 0 を返す。PL/pgSQL の関数の中で起きた誤りなどは、場所が無い。
func lineAt(sql string, position int32) int {
	if position <= 0 {
		return 0
	}

	line, last := 1, 1

	var n int32

	for i, r := range sql {
		n++
		if n == position {
			return line
		}

		last = line

		if r == '\n' || (r == '\r' && !strings.HasPrefix(sql[i+1:], "\n")) {
			line++
		}
	}

	if position == n+1 {
		return last
	}

	return 0
}
