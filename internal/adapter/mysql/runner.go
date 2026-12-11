package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	driver "github.com/go-sql-driver/mysql"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// errQueryEmpty は、問い合わせに文が 1 つも無い（コメントと空白だけの）ときの MySQL の誤りの番号（ER_EMPTY_QUERY）。
const errQueryEmpty = 1065

var _ usecase.MigrationRunner = (*MigrationRunner)(nil)

// MigrationRunner は、MySQL にマイグレーションの SQL を流す接続を開く。
type MigrationRunner struct{}

// NewMigrationRunner は MigrationRunner を作る。
func NewMigrationRunner() *MigrationRunner {
	return &MigrationRunner{}
}

// Connect は url につなぐ。誤りには、パスワードを除いた接続先だけを出す。
func (*MigrationRunner) Connect(ctx context.Context, url domain.DatabaseURL) (usecase.MigrationSession, error) {
	db, err := open(url)
	if err != nil {
		return usecase.MigrationSession{}, err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()

		return usecase.MigrationSession{}, fmt.Errorf("mysql: connect to %s: %w", url, err)
	}

	version, err := serverVersion(ctx, conn)
	if err != nil {
		_ = conn.Close()
		_ = db.Close()

		return usecase.MigrationSession{}, fmt.Errorf("mysql: %s: %w", url, err)
	}

	s := &migrationSession{db: db, conn: conn, version: version}

	return usecase.MigrationSession{
		Exec: s.exec, MySQLVersion: version, DataChanges: s.dataChanges, Transaction: s.transaction, Close: s.close,
	}, nil
}

// serverVersion は、つないだサーバーの版を返す。版を読めない形なら、ゼロ値（版が分からない）を返す。
func serverVersion(ctx context.Context, conn *sql.Conn) (domain.MySQLVersion, error) {
	var version string
	if err := conn.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
		return domain.MySQLVersion{}, fmt.Errorf("read server version: %w", err)
	}

	// 読めない形の版のサーバーにもつなぐ。ゼロ値（版が分からない）は、実行コメントを読む側に倒す。
	v, err := domain.ParseMySQLVersion(version)
	if err != nil {
		return domain.MySQLVersion{}, nil //nolint:nilerr // 版が読めなくても流せるので、つなぐのを止めない
	}

	return v, nil
}

type migrationSession struct {
	db      *sql.DB
	conn    *sql.Conn
	version domain.MySQLVersion
}

// exec は、query を 1 つの問い合わせとして送る。文が複数あれば、MySQL が順に流し、誤りのあった文で止める。
// コメントと空白だけの問い合わせは、流すものが無いので、MySQL の誤り（Query was empty）にしない。
// 問い合わせの途中の空の文（コメントだけの文など）は、mysql の命令と同じく送らない（MySQLWithoutEmptyStatements）。
// MySQL の誤りは、誤りのあった文の中の行（at line n）しか示さないので、ファイルの中の行は付けない。
func (s *migrationSession) exec(ctx context.Context, query string, _ int) error {
	_, err := s.conn.ExecContext(ctx, domain.MySQLWithoutEmptyStatements(query, s.version))

	var myErr *driver.MySQLError
	if errors.As(err, &myErr) && myErr.Number == errQueryEmpty {
		return nil
	}

	if err != nil {
		return fmt.Errorf("mysql: %w", err)
	}

	return nil
}

func (*migrationSession) dataChanges() []domain.DataChange {
	return nil
}

// transaction は、トランザクションで囲まずに run を呼ぶ。MySQL は DDL の前後で暗黙に確定するので、囲んでも DDL は
// 取り消せない。run が誤りを返せば、erv はその版で止め、途中まで流したものが残る作業用の DB は読まずに消す。
func (*migrationSession) transaction(_ context.Context, run func() error) error {
	return run()
}

// close は接続を閉じる。マイグレーションがトランザクションを開いたままなら、閉じると MySQL が取り消す。
// 取り消されるのは DDL の後の行の変更だけで、スキーマは変わらないので、誤りにしない。
func (s *migrationSession) close(context.Context) error {
	err := errors.Join(s.conn.Close(), s.db.Close())
	if err != nil {
		return fmt.Errorf("mysql: close: %w", err)
	}

	return nil
}
