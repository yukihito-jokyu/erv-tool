// Package postgres は、渡された PostgreSQL の接続先に、使い捨ての作業用の DB を作って消す。
package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

const (
	// NamePrefix は、erv が作る作業用の DB の名前の頭。後ろに randomName の 26 文字が続く。
	NamePrefix = "erv_"
	// signalGrace は、合図（ctx の取り消し）を受けた後、作業用の DB を作り終えるのと、作りかけを消すのを待つ時間の上限。
	// 合図が無ければ上限なしで待つ。
	signalGrace = 30 * time.Second
	// cancelWait は、文の最中に ctx が切れた後、サーバーが文を取り消したと返すのを待つ時間の上限。
	cancelWait = 5 * time.Second
	// workMark は、erv が作業用の DB に COMMENT で付ける印。人が残りを探すときの手がかりにする。
	workMark = "erv.work-database"
)

// ErrUnsupportedDialect は、PostgreSQL でない接続先を渡されたことを表す。
var ErrUnsupportedDialect = errors.New("postgres: unsupported dialect")

var _ usecase.DatabaseProvider = (*WorkDatabaseProvider)(nil)

// WorkDatabaseProvider は、渡された接続先のサーバーに作業用の DB を作り、後片付けで消す。
//
// 消すのは自分が作った DB だけで、ほかの erv が残した DB（SIGKILL などで後片付けできなかったもの）は消さない。
// 持ち主が生きているかを、どの接続の仕方（transaction モードのプール越しなど）でも確かめる手が無く、確かめずに消すと
// 生きている erv の DB を消してしまうため。残りは、名前の形（NamePrefix と 26 文字）と COMMENT の印（workMark）で
// 人が探して消す。渡された接続先の DB そのものには何も作らず、消さない。
type WorkDatabaseProvider struct {
	signalGrace time.Duration
}

// NewWorkDatabaseProvider は WorkDatabaseProvider を作る。
func NewWorkDatabaseProvider() *WorkDatabaseProvider {
	return &WorkDatabaseProvider{signalGrace: signalGrace}
}

// Provide は、req.URL につないで作業用の DB を作り、その DB への接続先を返す。
// つないだ接続は、返した Release が DB を消すまで開いたままにする。
// 誤りには、パスワードを除いた接続先だけを出す。
func (p *WorkDatabaseProvider) Provide(ctx context.Context, req usecase.DatabaseRequest) (usecase.Database, error) {
	if req.Dialect != domain.DialectPostgres {
		return usecase.Database{}, fmt.Errorf("%w: %s", ErrUnsupportedDialect, req.Dialect)
	}

	admin, err := connect(ctx, req.URL)
	if err != nil {
		return usecase.Database{}, err
	}

	name, err := p.create(ctx, admin)
	if err != nil {
		_ = admin.Close(context.WithoutCancel(ctx))

		return usecase.Database{}, fmt.Errorf("postgres: %s: create work database: %w", req.URL, err)
	}

	released := false

	return usecase.Database{
		URL: req.URL.WithDatabase(name),
		Release: func(ctx context.Context) error {
			if released {
				return nil
			}

			released = true

			// 自分の DB は、残った接続（マイグレーションを流した接続など）があっても消す。
			_, dropErr := admin.Exec(ctx, dropStatement(name))
			if closeErr := admin.Close(ctx); dropErr == nil && closeErr != nil {
				dropErr = closeErr
			}

			if dropErr != nil {
				return fmt.Errorf("postgres: %s: drop work database %s: %w", req.URL, name, dropErr)
			}

			return nil
		},
	}, nil
}

// create は、作業用の DB を作って印を付け、その名前を返す。
// CREATE DATABASE と COMMENT は、ctx が切れても最後まで走らせ、終えてから ctx を見る。切れていれば作った DB を消す。
// 途中で止めると、サーバーでは作り終えたのに erv は知らない DB や、印の無い DB が残りうる。
// 合図を受けてから signalGrace たっても終わらなければ止める。
func (p *WorkDatabaseProvider) create(ctx context.Context, admin *pgx.Conn) (string, error) {
	createCtx, cancel := afterSignal(ctx, p.signalGrace)
	defer cancel()

	name := NamePrefix + randomName()
	ident := pgx.Identifier{name}.Sanitize()

	_, err := admin.Exec(createCtx, "CREATE DATABASE "+ident)
	if err != nil {
		if createCtx.Err() != nil {
			err = fmt.Errorf("gave up %v after the signal: %w", p.signalGrace, err)
		}

		return "", errors.Join(ctx.Err(), fmt.Errorf("create: %w", err))
	}

	_, err = admin.Exec(createCtx, "COMMENT ON DATABASE "+ident+" IS '"+workMark+"'")
	if err == nil && ctx.Err() == nil {
		return name, nil
	}

	if err != nil {
		err = fmt.Errorf("comment: %w", err)
	}

	_, dropErr := admin.Exec(createCtx, dropStatement(name))

	return "", errors.Join(ctx.Err(), err, dropErr)
}

// dropStatement は、DB を消す SQL を返す。消す DB への接続が残っていても消す（WITH (FORCE)、PostgreSQL 13 から）。
func dropStatement(name string) string {
	return "DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize() + " WITH (FORCE)"
}

// connect は url につなぐ。pgx の誤りはパスワードを出さないが、念のため接続先は String（パスワードを除いたもの）で示す。
//
// 文の最中に ctx が切れたら、サーバーに文の取り消しを頼み、取り消したと返るのを cancelWait まで待ってから返す。
// pgx の既定では、接続をすぐ切り、取り消しは裏で頼む。erv はその後すぐ終わるので取り消しが届かず、
// サーバーが CREATE DATABASE を続けて、印の無い作業用の DB が残っていた。
//
// 文字コードは、接続先の問い合わせ（?client_encoding=）に依らず UTF-8 にする。既定は DB の文字コードなので、
// EUC_JP や LATIN1 の DB では、名前やコメントが UTF-8 でないバイト列のまま返っていた。
func connect(ctx context.Context, url domain.DatabaseURL) (*pgx.Conn, error) {
	config, err := pgx.ParseConfig(url.Reveal())
	if err != nil {
		return nil, fmt.Errorf("postgres: connect to %s: %w", url, err)
	}

	config.RuntimeParams["client_encoding"] = "UTF8"

	config.BuildContextWatcherHandler = func(pgConn *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: pgConn, DeadlineDelay: cancelWait}
	}

	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("postgres: connect to %s: %w", url, err)
	}

	return conn, nil
}

// afterSignal は、ctx が切れても切れず、ctx が切れてから grace たつと切れる ctx を返す。
// 合図を受けても最後まで走らせたいが、いつまでも待たせたくない文に使う。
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

// randomName は、作業用の DB の名前に使う、推測できない小文字の英数字（26 文字）を返す。
func randomName() string {
	return strings.ToLower(rand.Text())
}
