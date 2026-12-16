//go:build docker

package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// workName は、erv が作る作業用の DB の名前の形。
var workName = regexp.MustCompile(`^` + NamePrefix + `[a-z2-7]{26}$`)

// TestWorkDatabaseProviderOnServer は、名前を付けて立てた PostgreSQL を「渡された接続先」として使う。
// erv のラベルは付けず、テストの終わりに名前で消す。
func TestWorkDatabaseProviderOnServer(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	t.Run("作業用の DB を作って使い、消す", func(t *testing.T) {
		t.Parallel()
		testCreatesAndDrops(t, server)
	})
	t.Run("ほかの DB を消さない", func(t *testing.T) {
		t.Parallel()
		testKeepsOthers(t, server)
	})
	t.Run("パスワードが違う誤りにパスワードを出さない", func(t *testing.T) {
		t.Parallel()
		testHidesPassword(t, server)
	})
}

// TestWorkDatabaseProviderBoundsCreateOnlyAfterSignal は、CREATE DATABASE を待つ時間に上限を付けるのが、合図（ctx の取り消し）を
// 受けた後だけであることを確かめる。別のセッションが pg_database をロックして CREATE DATABASE を待たせる。
// ロックはサーバー全体に効くので、行ごとに別のサーバーを使う。
func TestWorkDatabaseProviderBoundsCreateOnlyAfterSignal(t *testing.T) {
	t.Parallel()

	tests := []boundsCase{
		{name: "合図が無ければ、上限を過ぎても作り終えるまで待つ", block: 2 * time.Second},
		{name: "合図を受けたら、上限で止めて何も残さない", cancel: true, wantErr: context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testBoundsCreate(t, tt)
		})
	}
}

// TestWorkDatabaseProviderCanceledDuringCreate は、CREATE DATABASE の最中に ctx が切れても（SIGINT）、
// 作業用の DB を残さないことを確かめる。CREATE DATABASE が長くかかるよう、template1 に大きな表を入れた別のサーバーを使う。
func TestWorkDatabaseProviderCanceledDuringCreate(t *testing.T) {
	t.Parallel()

	server := startServer(t)
	// template1 につないだままだと CREATE DATABASE が断られるので、表を作ったら閉じる。
	template, connErr := pgx.Connect(t.Context(), server.WithDatabase("template1").Reveal())
	if connErr != nil {
		t.Fatal(connErr)
	}

	execSQL(t, template, "CREATE TABLE big AS SELECT g, repeat('x', 100) AS pad FROM generate_series(1, 3000000) AS g")

	if closeErr := template.Close(t.Context()); closeErr != nil {
		t.Fatal(closeErr)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cancelWhenCreating(ctx, t, server, cancel)

	req := usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: server}

	start := time.Now()
	_, err := NewWorkDatabaseProvider().Provide(ctx, req)
	t.Logf("Provide returned after %v: %v", time.Since(start), err)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want %v", err, context.Canceled)
	}

	if names := workDatabases(t, server); len(names) != 0 {
		t.Errorf("work databases after cancel = %v, want none", names)
	}
}

// boundsCase は、TestWorkDatabaseProviderBoundsCreateOnlyAfterSignal の 1 行。block は CREATE DATABASE を待たせる時間。
// 合図を受ける行は、Provide が返るまで待たせる。
type boundsCase struct {
	name    string
	block   time.Duration
	cancel  bool
	wantErr error
}

func testBoundsCreate(t *testing.T, tt boundsCase) {
	t.Helper()

	server := startServer(t)
	release, released := blockCreate(t, server)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// 合図を受ける行では、合図から既定の signalGrace の半分たつまでロックを放さず、放す前に返ることを確かめる。
	// ロックが放されるまで待つ実装や、設定した上限（300 ミリ秒）でなく既定の上限で止める実装は、放されてから返るので落ちる。
	// 正しい実装には、CPU を取り合っても返るまで十分な時間が残る。
	var releasedEarly atomic.Bool

	// 合図を出した時刻。cancel の前に取るので、合図から返るまでの経過は実際より短くはならない。
	signaled := make(chan time.Time, 1)

	if !tt.cancel {
		time.AfterFunc(tt.block, release)
	} else {
		cancelWhenCreating(ctx, t, server, func() {
			signaled <- time.Now()

			cancel()
			time.AfterFunc(signalGrace/2, func() {
				releasedEarly.Store(true)
				release()
			})
		})
	}

	p := NewWorkDatabaseProvider()
	p.signalGrace = 300 * time.Millisecond

	start := time.Now()
	db, err := p.Provide(ctx, usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: server})
	t.Logf("Provide returned after %v: %v", time.Since(start), err)

	if releasedEarly.Load() {
		t.Errorf("Provide returned only after the lock on pg_database was released, want to give up without waiting")
	}

	if !errors.Is(err, tt.wantErr) {
		t.Fatalf("err = %v, want %v", err, tt.wantErr)
	}

	if err == nil {
		if releaseErr := db.Release(t.Context()); releaseErr != nil {
			t.Fatalf("Release: %v", releaseErr)
		}
	}

	if tt.cancel && !strings.Contains(err.Error(), "gave up") {
		t.Errorf("err = %v, want to give up %v after the signal", err, p.signalGrace)
	}

	if tt.cancel {
		checkWaitedGrace(t, signaled, p.signalGrace)
	}

	// 止めたときは、サーバーが CREATE DATABASE を取り消した（query_canceled）のを受けてから返る。erv は返った後
	// すぐ終わるので、取り消しを後に回すと届かず、サーバーが CREATE を続けて印の無い DB が残る。
	var pgErr *pgconn.PgError
	if tt.cancel && (!errors.As(err, &pgErr) || pgErr.Code != "57014") {
		t.Errorf("err = %v, want query_canceled (57014) from the server", err)
	}

	release()

	if err := <-released; err != nil {
		t.Errorf("release the lock on pg_database: %v", err)
	}

	// erv が手を離した CREATE DATABASE が、サーバーでまだ走っていれば終わるのを待ってから見る。
	waitNoCreate(t, server)

	if names := workDatabases(t, server); len(names) != 0 {
		t.Errorf("work databases = %v, want none", names)
	}
}

// checkWaitedGrace は、合図（signaled に入った時刻）から今までに grace たったことを確かめる。合図を受けてすぐ止める実装は、
// 上限まで待たずに返るので落ちる。CPU を取り合っても、経過は長くなる向きにしかずれない。
func checkWaitedGrace(t *testing.T, signaled <-chan time.Time, grace time.Duration) {
	t.Helper()

	select {
	case at := <-signaled:
		if waited := time.Since(at); waited < grace {
			t.Errorf("Provide returned %v after the signal, want to wait at least %v", waited, grace)
		}

	default:
		t.Errorf("Provide returned before the signal, want to return after it")
	}
}

// cancelWhenCreating は、サーバーで CREATE DATABASE が動き始めたら cancel を呼ぶ。CREATE の最中に合図を受けたときを模す。
func cancelWhenCreating(ctx context.Context, t *testing.T, server domain.DatabaseURL, cancel context.CancelFunc) {
	t.Helper()

	watcher := connectT(t, server)

	go func() {
		defer cancel()

		for ctx.Err() == nil {
			var creating bool

			err := watcher.QueryRow(ctx, `SELECT count(*) > 0 FROM pg_stat_activity
				WHERE state = 'active' AND query LIKE 'CREATE DATABASE%'`).Scan(&creating)
			if err != nil || creating {
				return
			}

			time.Sleep(10 * time.Millisecond)
		}
	}()
}

// waitNoCreate は、サーバーで CREATE DATABASE が走っていなくなるまで待つ。
func waitNoCreate(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	conn := connectT(t, server)

	for range 100 {
		var running bool

		err := conn.QueryRow(t.Context(), `SELECT count(*) > 0 FROM pg_stat_activity
			WHERE state = 'active' AND query LIKE 'CREATE DATABASE%'`).Scan(&running)
		if err != nil {
			t.Fatal(err)
		}

		if !running {
			return
		}

		time.Sleep(50 * time.Millisecond)
	}

	t.Fatal("CREATE DATABASE is still running")
}

// blockCreate は、別のセッションで pg_database をロックし、CREATE DATABASE を待たせる。
// ロックを放す関数（2 回目からは何もしない）と、放した結果を送る chan を返す。
func blockCreate(t *testing.T, server domain.DatabaseURL) (func(), <-chan error) {
	t.Helper()

	ctx := context.WithoutCancel(t.Context())

	tx, err := connectT(t, server).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tx.Exec(ctx, "LOCK TABLE pg_database IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}

	released := make(chan error, 1)

	return sync.OnceFunc(func() { released <- tx.Commit(ctx) }), released
}

func testCreatesAndDrops(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	db := provide(t, server)
	name := db.URL.DatabaseName()

	t.Cleanup(func() { dropDatabase(t, server, name) })
	t.Logf("work database %s at %s", name, db.URL)

	if !workName.MatchString(name) {
		t.Errorf("work database %s does not match %s", name, workName)
	}

	var mark string

	err := connectT(t, server).QueryRow(t.Context(),
		"SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname = $1", name).Scan(&mark)
	if err != nil || mark != workMark {
		t.Errorf("COMMENT on %s = %q, %v, want %q", name, mark, err, workMark)
	}

	var current string

	err = connectT(t, db.URL).QueryRow(t.Context(), "SELECT current_database()").Scan(&current)
	if err != nil || current != name {
		t.Errorf("current_database() = %q, %v, want %q", current, err, name)
	}

	// 作業用の DB への接続が残っていても消せる。
	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if exists(t, server, name) {
		t.Errorf("work database %s remains after Release", name)
	}

	if !exists(t, server, server.DatabaseName()) {
		t.Errorf("given database %s was dropped", server.DatabaseName())
	}

	if err := db.Release(t.Context()); err != nil {
		t.Errorf("second Release: %v", err)
	}
}

// testKeepsOthers は、erv が自分の作業用の DB だけを消し、ほかの DB を消さないことを確かめる。
// 持ち主のいない印付きの残りも、生きている別の erv の作業用の DB と見分けられないので消さない。
func testKeepsOthers(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	// live は、別の DB につないで生きている erv の作業用の DB。誰もつないでいない。
	other := "app_" + randomName()
	execSQL(t, connectT(t, server), "CREATE DATABASE "+other)
	t.Cleanup(func() { dropDatabase(t, server, other) })

	live := provide(t, server.WithDatabase(other))
	t.Cleanup(func() {
		if err := live.Release(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Release: %v", err)
		}
	})

	tests := []struct {
		name   string
		marked bool
	}{
		// 持ち主が SIGKILL で死んで残った作業用の DB を模す。
		{name: NamePrefix + randomName(), marked: true},
		// 利用者が同じ形の名前で作った DB。
		{name: NamePrefix + randomName()},
	}

	admin := connectT(t, server)

	for _, tt := range tests {
		execSQL(t, admin, "CREATE DATABASE "+tt.name)
		t.Cleanup(func() { dropDatabase(t, server, tt.name) })

		if tt.marked {
			execSQL(t, admin, "COMMENT ON DATABASE "+tt.name+" IS '"+workMark+"'")
		}
	}

	if err := provide(t, server).Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	for _, name := range []string{live.URL.DatabaseName(), other, tests[0].name, tests[1].name} {
		if !exists(t, server, name) {
			t.Errorf("%s was dropped by another erv", name)
		}
	}
}

func testHidesPassword(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	addr := strings.TrimPrefix(server.String(), "postgres://")
	addr, _, _ = strings.Cut(addr, "/")

	if _, _, err := net.SplitHostPort(addr); err != nil {
		t.Fatal(err)
	}

	wrong := mustURL(t, "postgres://postgres:"+password+"@"+addr+"/postgres?sslmode=disable")

	_, err := NewWorkDatabaseProvider().Provide(t.Context(),
		usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: wrong})
	if err == nil {
		t.Fatal("Provide succeeded with a wrong password")
	}

	t.Logf("err = %v", err)

	if strings.Contains(err.Error(), password) {
		t.Errorf("err = %q, must not contain the password", err)
	}
}

func provide(t *testing.T, server domain.DatabaseURL) usecase.Database {
	t.Helper()

	db, err := NewWorkDatabaseProvider().Provide(t.Context(),
		usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: server})
	if err != nil {
		t.Fatalf("Provide: %v", err)
	}

	return db
}

// startServer は、名前を付けた PostgreSQL のコンテナを立て、接続先を返す。テストの終わりに名前で消す。
func startServer(t *testing.T) domain.DatabaseURL {
	t.Helper()

	return startServerImage(t, domain.DefaultPostgresVersion, "")
}

// startServerImage は、startServer と同じに、postgres:<tag> のコンテナを立てる。setup が空でなければ、PostgreSQL を
// 起動する前に、コンテナの中の bash で流す。
func startServerImage(t *testing.T, tag, setup string) domain.DatabaseURL {
	t.Helper()

	name := "erv-it-server-" + strings.ToLower(rand.Text())
	serverPassword := strings.ToLower(rand.Text())

	args := []string{
		"run",
		"--detach",
		"--name",
		name,
		"--publish",
		"127.0.0.1::5432",
		"--env",
		"POSTGRES_PASSWORD=" + serverPassword,
	}
	if setup != "" {
		args = append(
			args,
			"--entrypoint",
			"bash",
			"postgres:"+tag,
			"-c",
			setup+" && exec docker-entrypoint.sh postgres",
		)
	} else {
		args = append(args, "postgres:"+tag)
	}

	// docker run は、コンテナを作った後に起動で失敗しても、コンテナを Created のまま残す。誤りを見る前に、名前で消す後始末を登録する。
	t.Cleanup(func() {
		rmOut, rmErr := exec.Command("docker", "rm", "--force", "--volumes", name).CombinedOutput()
		t.Logf("docker rm %s: %v %s", name, rmErr, strings.TrimSpace(string(rmOut)))
	})

	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v: %s", err, out)
	}

	out, err = exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatalf("docker port: %v", err)
	}

	addr, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	url := mustURL(t, "postgres://postgres:"+serverPassword+"@"+addr+"/postgres?sslmode=disable")
	waitServer(t, url)
	t.Logf("server %s at %s", name, url)

	return url
}

func waitServer(t *testing.T, url domain.DatabaseURL) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	for {
		conn, err := pgx.Connect(ctx, url.Reveal())
		if err == nil {
			_ = conn.Close(ctx)

			return
		}

		select {
		case <-ctx.Done():
			t.Fatalf("server %s did not become ready: %v", url, err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func mustURL(t *testing.T, raw string) domain.DatabaseURL {
	t.Helper()

	u, err := domain.NewDatabaseURL(domain.DialectPostgres, raw)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

func connectT(t *testing.T, u domain.DatabaseURL) *pgx.Conn {
	t.Helper()

	conn, err := pgx.Connect(t.Context(), u.Reveal())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(t.Context())) })

	return conn
}

func execSQL(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()

	if _, err := conn.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// dropDatabase は、テストで作った DB を消す。t.Context は Cleanup の前に切れるので、切れない ctx を使う。
func dropDatabase(t *testing.T, server domain.DatabaseURL, name string) {
	t.Helper()

	ctx := context.WithoutCancel(t.Context())

	conn, err := pgx.Connect(ctx, server.Reveal())
	if err != nil {
		t.Errorf("connect: %v", err)

		return
	}

	defer func() { _ = conn.Close(ctx) }()

	if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
		t.Errorf("drop %s: %v", name, err)
	}
}

func exists(t *testing.T, server domain.DatabaseURL, name string) bool {
	t.Helper()

	var n int

	err := connectT(t, server).
		QueryRow(t.Context(), "SELECT count(*) FROM pg_database WHERE datname = $1", name).
		Scan(&n)
	if err != nil {
		t.Fatal(err)
	}

	return n == 1
}

// workDatabases は、erv の作業用の DB の名前の形に合う DB を返す。
func workDatabases(t *testing.T, server domain.DatabaseURL) []string {
	t.Helper()

	rows, err := connectT(t, server).Query(t.Context(), "SELECT datname FROM pg_database")
	if err != nil {
		t.Fatal(err)
	}

	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}

	var work []string

	for _, n := range names {
		if workName.MatchString(n) {
			work = append(work, n)
		}
	}

	return work
}
