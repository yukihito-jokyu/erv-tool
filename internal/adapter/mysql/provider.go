// Package mysql は、渡された MySQL の接続先に使い捨ての作業用の DB を作って消し、マイグレーションを流し、スキーマを読む。
package mysql

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

const (
	// NamePrefix は、erv が作る作業用の DB の名前の頭。後ろに randomName の 26 文字が続く。
	NamePrefix  = "erv_"
	signalGrace = 30 * time.Second
	defaultPort = "3306"
)

var (
	// ErrUnsupportedDialect は、MySQL でない接続先を渡されたことを表す。
	ErrUnsupportedDialect = errors.New("mysql: unsupported dialect")
	// ErrDatabaseURL は、接続先の問い合わせの部分を、ドライバーの設定として読めないことを表す。
	ErrDatabaseURL = errors.New("mysql: cannot read the parameters of the database url")
)

var _ usecase.DatabaseProvider = (*WorkDatabaseProvider)(nil)

// WorkDatabaseProvider は、渡された接続先のサーバーに作業用の DB を作り、後片付けで消す。
//
// 消すのは自分が作った DB だけで、ほかの erv が残した DB は消さない（PostgreSQL と同じ理由）。
// MySQL の DB にはコメントを付けられないので、残りは名前の形（NamePrefix と 26 文字）だけで人が探して消す。
type WorkDatabaseProvider struct {
	signalGrace time.Duration
}

// NewWorkDatabaseProvider は WorkDatabaseProvider を作る。
func NewWorkDatabaseProvider() *WorkDatabaseProvider {
	return &WorkDatabaseProvider{signalGrace: signalGrace}
}

// Provide は、req.URL につないで作業用の DB を作り、その DB への接続先を返す。誤りには、パスワードを除いた接続先だけを出す。
func (p *WorkDatabaseProvider) Provide(ctx context.Context, req usecase.DatabaseRequest) (usecase.Database, error) {
	if req.Dialect != domain.DialectMySQL {
		return usecase.Database{}, fmt.Errorf("%w: %s", ErrUnsupportedDialect, req.Dialect)
	}

	admin, err := open(req.URL)
	if err != nil {
		return usecase.Database{}, err
	}

	name, err := p.create(ctx, admin)
	if err != nil {
		_ = admin.Close()

		return usecase.Database{}, fmt.Errorf("mysql: %s: create work database: %w", req.URL, err)
	}

	released := false

	return usecase.Database{
		URL: req.URL.WithDatabase(name),
		Release: func(ctx context.Context) error {
			if released {
				return nil
			}

			released = true

			_, dropErr := admin.ExecContext(ctx, dropStatement(name))
			if closeErr := admin.Close(); dropErr == nil && closeErr != nil {
				dropErr = closeErr
			}

			if dropErr != nil {
				return fmt.Errorf("mysql: %s: drop work database %s: %w", req.URL, name, dropErr)
			}

			return nil
		},
	}, nil
}

// create は、作業用の DB を作り、その名前を返す。CREATE DATABASE は、ctx が切れても最後まで走らせ、終えてから ctx を見る。
// 切れていれば作った DB を消す。合図を受けてから signalGrace たっても終わらなければ止める。
func (p *WorkDatabaseProvider) create(ctx context.Context, admin *sql.DB) (string, error) {
	createCtx, cancel := afterSignal(ctx, p.signalGrace)
	defer cancel()

	name := NamePrefix + randomName()

	_, err := admin.ExecContext(createCtx, "CREATE DATABASE "+quoteIdentifier(name))
	if err != nil {
		if createCtx.Err() != nil {
			err = fmt.Errorf("gave up %v after the signal: %w", p.signalGrace, err)
		}

		return "", errors.Join(ctx.Err(), fmt.Errorf("create: %w", err))
	}

	if ctx.Err() == nil {
		return name, nil
	}

	_, dropErr := admin.ExecContext(createCtx, dropStatement(name))

	return "", errors.Join(ctx.Err(), dropErr)
}

func dropStatement(name string) string {
	return "DROP DATABASE IF EXISTS " + quoteIdentifier(name)
}

func quoteIdentifier(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func open(u domain.DatabaseURL) (*sql.DB, error) {
	cfg, err := config(u)
	if err != nil {
		return nil, err
	}

	connector, err := driver.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("mysql: connect to %s: %w", u, err)
	}

	return sql.OpenDB(connector), nil
}

// 1 つの問い合わせに複数の文を書けるようにする（ファイル全体を 1 つの問い合わせとして流す形式のため）。
// 接続先に charset も collation も無ければ（空の値は無いものとする）、charset だけを utf8mb4 にし、照合順序はサーバーの utf8mb4 の既定にする
// （ドライバーの既定の utf8mb4_general_ci のままだと、mysql の命令で通る版が照合順序の混在で止まる）。
// ドライバーの誤りは問い合わせの値を含みうるので、包まずに接続先（パスワードを除いたもの）だけを出す。
func config(u domain.DatabaseURL) (*driver.Config, error) {
	parsed, err := url.Parse(u.Reveal())
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrDatabaseURL, u)
	}

	// charset と collation の空の値と、= の無いものは、書かなかったものとする（ドライバーは空の charset で SET NAMES を送り、
	// 1064 で止まる）。ドライバーは charset の値の % を戻さない（utf8mb4,utf8 の , を %2C にすると読めない）ので、
	// ほかの項目は書いたまま渡す。
	params := slices.DeleteFunc(strings.Split(parsed.RawQuery, "&"), func(p string) bool {
		return slices.Contains([]string{"charset", "charset=", "collation", "collation="}, p)
	})
	rawQuery := strings.Join(params, "&")
	query := (&url.URL{RawQuery: rawQuery}).Query()

	cfg, err := driver.ParseDSN("/?" + rawQuery)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrDatabaseURL, u)
	}

	cfg.User = parsed.User.Username()
	cfg.Passwd, _ = parsed.User.Password()
	cfg.Net = "tcp"

	cfg.Addr = parsed.Host
	if parsed.Port() == "" {
		cfg.Addr = net.JoinHostPort(parsed.Hostname(), defaultPort)
	}

	cfg.DBName = u.DatabaseName()
	cfg.MultiStatements = true

	if !query.Has("charset") && !query.Has("collation") {
		// ドライバーの README（Unicode support）：charset だけを指定すると SET NAMES <charset> を送り、
		// サーバーの既定の照合順序を使う。
		if err := cfg.Apply(driver.Charset("utf8mb4", "")); err != nil {
			return nil, fmt.Errorf("%w: %s", ErrDatabaseURL, u)
		}
	}

	return cfg, nil
}

func afterSignal(ctx context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	inner, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(grace)
		defer timer.Stop()

		select {
		case <-timer.C:
			cancel()
		case <-inner.Done():
		}
	})

	return inner, func() {
		stop()
		cancel()
	}
}

func randomName() string {
	return strings.ToLower(rand.Text())
}
