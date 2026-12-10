// Package postgres は、渡された PostgreSQL の接続先に、使い捨ての作業用の DB を作って消す。
package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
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
	// lockClass は、作業用の DB の持ち主が持つ advisory lock の 1 つ目の鍵。2 つ目は名前から決める（lockKey）。
	lockClass int32 = 0x65727600 // "erv\0"
	// maxNameTries は、ロックの鍵が他と重なったときに名前を選び直す回数の上限。
	maxNameTries = 3
	// workMark は、erv が作業用の DB に COMMENT で付ける印。
	workMark = "erv.work-database"
	// insufficientPrivilege は、権限が足りないことを表す SQLSTATE。
	insufficientPrivilege = "42501"
)

// workName は、erv が作る作業用の DB の名前の形。
var workName = regexp.MustCompile(`^` + NamePrefix + `[a-z2-7]{26}$`)

var (
	// ErrUnsupportedDialect は、PostgreSQL でない接続先を渡されたことを表す。
	ErrUnsupportedDialect = errors.New("postgres: unsupported dialect")
	// ErrLockTaken は、作業用の DB の名前から決まるロックが、何度選び直しても他に取られていたことを表す。
	ErrLockTaken = errors.New("postgres: advisory lock for a new work database is taken")
	// ErrLockNotKept は、取った advisory lock が、自分の接続のサーバー側のセッションに付いていないことを表す。
	// transaction モードの接続のプール（PgBouncer の pool_mode=transaction など）越しにつないだときに起きる。
	ErrLockNotKept = errors.New("postgres: the advisory lock is not kept by this connection's server session")
)

var _ usecase.DatabaseProvider = (*WorkDatabaseProvider)(nil)

// WorkDatabaseProvider は、渡された接続先のサーバーに作業用の DB を作り、後片付けで消す。
//
// 持ち主の印はリース（借りている間だけ有効な印）にする。erv は、作業用の DB を作る前に、その名前から決まる鍵の
// advisory lock を取り、後片付けまで接続ごと持ち続ける。持ち主が SIGKILL で死ぬと、OS が接続を閉じ、サーバーが
// ロックを外す。機械ごと消えて接続の終わりが届かないときは、サーバーが接続の切れに気づくまでロックが残る（消さないほうに外れる）。
// ロックはサーバーの上にあり、pg_locks にはどの DB につないだ接続のロックも見えるので、どの機械のどの名前空間の erv
// から見ても、生きている持ち主の DB を見分けられる。ロックが接続のサーバー側のセッションに付かない接続
// （transaction モードのプール越し）は、作る前に見分けて断る。
//
// 消してよい DB：名前が workName の形で、COMMENT が workMark で、その鍵のロックを誰も持たず、誰もつないでいないもの
// だけ。作る前にこれを消す。消すときは FORCE を付けない。渡された接続先の DB そのものには何も作らず、消さない。
// ロックやつないでいる接続の一覧を読めない利用者では、何も消さない。
type WorkDatabaseProvider struct {
	signalGrace time.Duration
}

// NewWorkDatabaseProvider は WorkDatabaseProvider を作る。
func NewWorkDatabaseProvider() *WorkDatabaseProvider {
	return &WorkDatabaseProvider{signalGrace: signalGrace}
}

// Provide は、req.URL につなぎ、ロックを取ってから作業用の DB を作り、その DB への接続先を返す。
// ロックを持つ接続は、返した Release が DB を消すまで開いたままにする。
// 誤りには、パスワードを除いた接続先だけを出す。
func (p *WorkDatabaseProvider) Provide(ctx context.Context, req usecase.DatabaseRequest) (usecase.Database, error) {
	if req.Dialect != domain.DialectPostgres {
		return usecase.Database{}, fmt.Errorf("%w: %s", ErrUnsupportedDialect, req.Dialect)
	}

	lease, err := connect(ctx, req.URL)
	if err != nil {
		return usecase.Database{}, err
	}

	name, err := p.create(ctx, lease, req.URL)
	if err != nil {
		_ = lease.Close(context.WithoutCancel(ctx))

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

			// 自分の DB は、残った接続（マイグレーションを流した接続など）があっても消す。消してからロックを手放す。
			_, dropErr := lease.Exec(ctx, dropStatement(name, true))
			if closeErr := lease.Close(ctx); dropErr == nil && closeErr != nil {
				dropErr = closeErr
			}

			if dropErr != nil {
				return fmt.Errorf("postgres: %s: drop work database %s: %w", req.URL, name, dropErr)
			}

			return nil
		},
	}, nil
}

// create は、持ち主のいない残りを消してから、ロックを取って作業用の DB を作り、印を付けて、その名前を返す。
// CREATE DATABASE と COMMENT は、ctx が切れても最後まで走らせ、終えてから ctx を見る。切れていれば作った DB を消す。
// 途中で止めると、サーバーでは作り終えたのに erv は知らない DB や、印の無い DB が残りうる。
// 合図を受けてから signalGrace たっても終わらなければ止める。
func (p *WorkDatabaseProvider) create(ctx context.Context, lease *pgx.Conn, url domain.DatabaseURL) (string, error) {
	if err := dropOrphans(ctx, lease); err != nil {
		return "", err
	}

	name, err := lockNewName(ctx, lease)
	if err != nil {
		return "", err
	}

	err = checkLockKept(ctx, lease, url, name)
	if err != nil {
		return "", err
	}

	createCtx, cancel := afterSignal(ctx, p.signalGrace)
	defer cancel()

	ident := pgx.Identifier{name}.Sanitize()

	_, err = lease.Exec(createCtx, "CREATE DATABASE "+ident)
	if err != nil {
		if createCtx.Err() != nil {
			err = fmt.Errorf("gave up %v after the signal: %w", p.signalGrace, err)
		}

		return "", errors.Join(ctx.Err(), fmt.Errorf("create: %w", err))
	}

	_, err = lease.Exec(createCtx, "COMMENT ON DATABASE "+ident+" IS '"+workMark+"'")
	if err == nil && ctx.Err() == nil {
		return name, nil
	}

	if err != nil {
		err = fmt.Errorf("comment: %w", err)
	}

	_, dropErr := lease.Exec(createCtx, dropStatement(name, true))

	return "", errors.Join(ctx.Err(), err, dropErr)
}

// lockNewName は、新しい名前を選び、その鍵の advisory lock を lease の接続で取る。ロックは接続が閉じるまで持つ。
// 鍵が他と重なってロックを取れなければ、名前を選び直す。
func lockNewName(ctx context.Context, lease *pgx.Conn) (string, error) {
	for range maxNameTries {
		name := NamePrefix + randomName()

		var locked bool

		err := lease.QueryRow(ctx, "SELECT pg_try_advisory_lock($1, $2)", lockClass, lockKey(name)).Scan(&locked)
		if err != nil {
			return "", fmt.Errorf("lock: %w", err)
		}

		if locked {
			return name, nil
		}
	}

	return "", ErrLockTaken
}

// checkLockKept は、lockNewName で取ったロックが、lease の接続のサーバー側のセッションに付いていることを確かめる。
//
// transaction モードのプール越しでは、ロックは文を流したサーバーの接続に付き、文が終わるとその接続はプールに戻る。
// プールがその接続を閉じるとロックが外れ、生きている erv の DB が残りに見える。逆に erv が死んでも、ロックが残る。
// そこで、別の接続（probe）でトランザクションを開いてサーバーの接続を 1 つ押さえたまま、同じ鍵を取れるかを試す。
// probe が取れたら、probe がロックを持つサーバーの接続に入った（共有されている）。lease が取れなければ、lease の
// 文はロックを持たないサーバーの接続で動いた。どちらもプール越しと見なして断る。直につないだときと session モードの
// プールでは、probe は取れず、lease は取れる（同じセッションは同じ鍵を重ねて取れる）。
// どちらもトランザクションの終わりに外れる pg_try_advisory_xact_lock で試すので、pg_locks を読む権限は要らない。
func checkLockKept(ctx context.Context, lease *pgx.Conn, url domain.DatabaseURL, name string) error {
	probe, err := connect(ctx, url)
	if err != nil {
		return err
	}

	defer func() { _ = probe.Close(context.WithoutCancel(ctx)) }()

	// probe のトランザクションは、probe を閉じると終わる。
	tx, err := probe.Begin(ctx)
	if err != nil {
		return fmt.Errorf("check lock: %w", err)
	}

	const try = "SELECT pg_try_advisory_xact_lock($1, $2)"

	var probeGot, leaseGot bool

	if err := tx.QueryRow(ctx, try, lockClass, lockKey(name)).Scan(&probeGot); err != nil {
		return fmt.Errorf("check lock: %w", err)
	}

	if err := lease.QueryRow(ctx, try, lockClass, lockKey(name)).Scan(&leaseGot); err != nil {
		return fmt.Errorf("check lock: %w", err)
	}

	if probeGot || !leaseGot {
		return fmt.Errorf("%w (database.url seems to go through a pool in transaction mode, "+
			"such as PgBouncer with pool_mode=transaction; use session mode or connect to the server directly)",
			ErrLockNotKept)
	}

	return nil
}

// dropOrphans は、持ち主のいない作業用の DB を消す。名前が workName の形で、COMMENT が workMark で、誰もつないで
// おらず、その鍵のロックを誰も持っていない（持ち主の接続が切れた）ものだけを消す。
//
// 先に DB の一覧を読み、後でロックを読む。持ち主はロックを取ってから DB を作るので、一覧に見えた DB の持ち主が
// 生きていれば、後で読むロックの一覧に必ず入っている。逆の順で読むと、間に作られた DB を持ち主のいないものと見誤る。
//
// pg_locks や pg_stat_activity を読めない利用者では、持ち主が生きているかを見分けられないので、何も消さずに返す。
// 消せない DB（別の利用者のもの、権限が無い、一覧を読んだ後に誰かがつないだ）は飛ばす。自分の作業用の DB を
// 作るのには差し支えない。
func dropOrphans(ctx context.Context, conn *pgx.Conn) error {
	names, err := queryAll[string](ctx, conn, "list work databases", `SELECT d.datname FROM pg_database AS d
		WHERE starts_with(d.datname, $1) AND shobj_description(d.oid, 'pg_database') = $2
		AND NOT EXISTS (SELECT FROM pg_stat_activity AS a WHERE a.datid = d.oid)`, NamePrefix, workMark)
	if denied(err) {
		return nil
	} else if err != nil {
		return err
	}

	keys, err := queryAll[int64](ctx, conn, "list locks", `SELECT objid::bigint FROM pg_locks
		WHERE locktype = 'advisory' AND objsubid = 2 AND classid::bigint = $1`, lockClass)
	if denied(err) {
		return nil
	} else if err != nil {
		return err
	}

	held := make(map[int64]bool, len(keys))
	for _, k := range keys {
		held[k] = true
	}

	for _, name := range names {
		if !workName.MatchString(name) || held[int64(lockKey(name))] {
			continue
		}

		_, _ = conn.Exec(ctx, dropStatement(name, false)) //nolint:errcheck // 消せない残りは飛ばす（上の説明）
	}

	return nil
}

// queryAll は、sql の結果の 1 列目を全行読んで返す。誤りには what を添える。
func queryAll[T any](ctx context.Context, conn *pgx.Conn, what, sql string, args ...any) ([]T, error) {
	rows, err := conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}

	values, err := pgx.CollectRows(rows, pgx.RowTo[T])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}

	return values, nil
}

// denied は、err が権限の足りない誤りかを返す。
func denied(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == insufficientPrivilege
}

// dropStatement は、DB を消す SQL を返す。force なら、消す DB への接続が残っていても消す（WITH (FORCE)、PostgreSQL 13 から）。
func dropStatement(name string, force bool) string {
	stmt := "DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize()
	if force {
		stmt += " WITH (FORCE)"
	}

	return stmt
}

// lockKey は、作業用の DB の名前から、advisory lock の 2 つ目の鍵を決める。pg_locks の objid（oid）と
// そのまま比べられるよう、負でない int32 にする。
func lockKey(name string) int32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))

	return int32(h.Sum32() & math.MaxInt32)
}

// connect は url につなぐ。pgx の誤りはパスワードを出さないが、念のため接続先は String（パスワードを除いたもの）で示す。
//
// 文の最中に ctx が切れたら、サーバーに文の取り消しを頼み、取り消したと返るのを cancelWait まで待ってから返す。
// pgx の既定では、接続をすぐ切り、取り消しは裏で頼む。erv はその後すぐ終わるので取り消しが届かず、
// サーバーが CREATE DATABASE を続けて、印の無い作業用の DB が残っていた。
func connect(ctx context.Context, url domain.DatabaseURL) (*pgx.Conn, error) {
	config, err := pgx.ParseConfig(url.Reveal())
	if err != nil {
		return nil, fmt.Errorf("postgres: connect to %s: %w", url, err)
	}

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
