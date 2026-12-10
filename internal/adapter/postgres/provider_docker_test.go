//go:build docker

package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// TestWorkDatabaseProviderOnServer は、名前を付けて立てた PostgreSQL を「渡された接続先」として使う。
// erv のラベルは付けず、テストの終わりに名前で消す。
func TestWorkDatabaseProviderOnServer(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	t.Run("作業用の DB を作って使い、消す", func(t *testing.T) {
		t.Parallel()
		testCreatesAndDrops(t, server)
	})
	t.Run("別の DB につないだ erv の生きている作業用の DB を消さない", func(t *testing.T) {
		t.Parallel()
		testKeepsLiveAcrossDatabases(t, server)
	})
	t.Run("パスワードが違う誤りにパスワードを出さない", func(t *testing.T) {
		t.Parallel()
		testHidesPassword(t, server)
	})
}

// TestWorkDatabaseProviderDropsOrphans は、残りを消す決まりを確かめる。ほかのテストの erv が仕込んだ残りを
// 消さないよう、別のサーバーを使い、2 つを並べずに続けて流す。
func TestWorkDatabaseProviderDropsOrphans(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	testDropsOrphans(t, server)
	testSkipsUndroppable(t, server)
	testSkipsCleanupWithoutStats(t, server)
}

// TestWorkDatabaseProviderBoundsCreateOnlyAfterSignal は、CREATE DATABASE を待つ時間に上限を付けるのが、合図（ctx の取り消し）を
// 受けた後だけであることを確かめる。別のセッションが pg_database をロックして CREATE DATABASE を待たせる。
// ロックはサーバー全体に効くので、行ごとに別のサーバーを使う。
func TestWorkDatabaseProviderBoundsCreateOnlyAfterSignal(t *testing.T) {
	t.Parallel()

	tests := []boundsCase{
		{name: "合図が無ければ、上限を過ぎても作り終えるまで待つ", block: 2 * time.Second},
		{name: "合図を受けたら、上限で止めて何も残さない", block: 5 * time.Second, cancel: true, wantErr: context.Canceled},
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
type boundsCase struct {
	name    string
	block   time.Duration
	cancel  bool
	wantErr error
}

func testBoundsCreate(t *testing.T, tt boundsCase) {
	t.Helper()

	server := startServer(t)
	released := blockCreate(t, server, tt.block)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	if tt.cancel {
		cancelWhenCreating(ctx, t, server, cancel)
	}

	p := NewWorkDatabaseProvider()
	p.signalGrace = 300 * time.Millisecond

	start := time.Now()
	db, err := p.Provide(ctx, usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: server})
	elapsed := time.Since(start)
	t.Logf("Provide returned after %v: %v", elapsed, err)

	if !errors.Is(err, tt.wantErr) {
		t.Fatalf("err = %v, want %v", err, tt.wantErr)
	}

	if err == nil {
		if releaseErr := db.Release(t.Context()); releaseErr != nil {
			t.Fatalf("Release: %v", releaseErr)
		}
	}

	if tt.cancel && elapsed > tt.block-time.Second {
		t.Errorf("Provide took %v, want to stop about %v after the signal", elapsed, p.signalGrace)
	}

	// 止めたときは、サーバーが CREATE DATABASE を取り消した（query_canceled）のを受けてから返る。erv は返った後
	// すぐ終わるので、取り消しを後に回すと届かず、サーバーが CREATE を続けて印の無い DB が残る。
	var pgErr *pgconn.PgError
	if tt.cancel && (!errors.As(err, &pgErr) || pgErr.Code != "57014") {
		t.Errorf("err = %v, want query_canceled (57014) from the server", err)
	}

	if err := <-released; err != nil {
		t.Errorf("release the lock on pg_database: %v", err)
	}

	// erv が手を離した CREATE DATABASE が、サーバーでまだ走っていれば終わるのを待ってから見る。
	waitNoCreate(t, server)

	if names := workDatabases(t, server); len(names) != 0 {
		t.Errorf("work databases = %v, want none", names)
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

// blockCreate は、別のセッションで pg_database をロックし、d の間 CREATE DATABASE を待たせる。
// ロックを放したら、放した結果を送る chan を返す。
func blockCreate(t *testing.T, server domain.DatabaseURL, d time.Duration) <-chan error {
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

	time.AfterFunc(d, func() { released <- tx.Commit(ctx) })

	return released
}

// testSkipsCleanupWithoutStats は、pg_locks や pg_stat_activity を読めない利用者では、残りの片付けだけを飛ばして
// 自分の作業用の DB を作れることを確かめる。読めないと、残りの持ち主が生きているか分からないので、何も消さない。
func testSkipsCleanupWithoutStats(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	for _, view := range []string{"pg_locks", "pg_stat_activity"} {
		role := "erv_it_" + randomName()
		rolePassword := randomName()
		admin := connectT(t, server)
		execSQL(t, admin, "CREATE ROLE "+role+" LOGIN CREATEDB PASSWORD '"+rolePassword+"'")
		t.Cleanup(func() { dropRole(t, server, role) })

		// 持ち主のいない残り。読めれば消すもの。
		orphan := NamePrefix + randomName()
		execSQL(t, admin, "CREATE DATABASE "+orphan+" OWNER "+role)
		execSQL(t, admin, "COMMENT ON DATABASE "+orphan+" IS '"+workMark+"'")
		t.Cleanup(func() { dropDatabase(t, server, orphan) })

		// 次の行の前に戻す。サーバーはこのテストの後に捨てる。
		execSQL(t, admin, "REVOKE SELECT ON "+view+" FROM PUBLIC")

		addr := strings.TrimPrefix(server.String(), "postgres://")
		addr, _, _ = strings.Cut(addr, "/")
		asRole := mustURL(t, "postgres://"+role+":"+rolePassword+"@"+addr+"/postgres?sslmode=disable")

		if err := provide(t, asRole).Release(t.Context()); err != nil {
			t.Fatalf("Release: %v", err)
		}

		if !exists(t, server, orphan) {
			t.Errorf("%s was dropped although %s could not be read", orphan, view)
		}

		execSQL(t, admin, "GRANT SELECT ON "+view+" TO PUBLIC")
	}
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

	if !locked(t, server, name) {
		t.Errorf("no advisory lock for %s while in use", name)
	}

	var current string

	err := connectT(t, db.URL).QueryRow(t.Context(), "SELECT current_database()").Scan(&current)
	if err != nil || current != name {
		t.Errorf("current_database() = %q, %v, want %q", current, err, name)
	}

	// 作業用の DB への接続が残っていても消せる。
	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if exists(t, server, name) || locked(t, server, name) {
		t.Errorf("work database %s or its lock remains after Release", name)
	}

	if !exists(t, server, server.DatabaseName()) {
		t.Errorf("given database %s was dropped", server.DatabaseName())
	}

	if err := db.Release(t.Context()); err != nil {
		t.Errorf("second Release: %v", err)
	}
}

func testDropsOrphans(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	// marked は、erv が作業用の DB に付ける COMMENT の印があること。消すのは、名前の形・印・ロックが無いことの 3 つが
	// 揃い、誰もつないでいないものだけ。
	// live は、別の機械で生きている erv が作業用の DB を持つときを模す。erv と同じ鍵の advisory lock を持ち続ける。
	// connected は、ロックは無いが誰かがつないでいる DB。DROP を試さずに飛ばす（試すと 1 つごとに 5 秒待つ）。
	tests := []struct {
		name        string
		marked      bool
		live        bool
		connected   bool
		wantDropped bool
	}{
		{name: NamePrefix + randomName(), marked: true, wantDropped: true},
		{name: NamePrefix + randomName(), marked: true, live: true},
		{name: NamePrefix + randomName(), marked: true, connected: true},
		{name: NamePrefix + randomName(), marked: true, connected: true},
		// 利用者が同じ形の名前で作った DB。印が無いので消さない。
		{name: NamePrefix + randomName()},
		{name: NamePrefix + "userdata", marked: true},
		{name: "app_" + randomName(), marked: true},
	}

	admin := connectT(t, server)

	for _, tt := range tests {
		if tt.live {
			_, err := connectT(
				t,
				server,
			).Exec(t.Context(), "SELECT pg_advisory_lock($1, $2)", lockClass, lockKey(tt.name))
			if err != nil {
				t.Fatal(err)
			}
		}

		execSQL(t, admin, "CREATE DATABASE "+tt.name)
		t.Cleanup(func() { dropDatabase(t, server, tt.name) })

		if tt.marked {
			execSQL(t, admin, "COMMENT ON DATABASE "+tt.name+" IS '"+workMark+"'")
		}

		if tt.connected {
			connectT(t, server.WithDatabase(tt.name))
		}
	}

	start := time.Now()

	if err := provide(t, server).Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("Provide and Release took %v, want no wait for the connected leftovers", elapsed)
	}

	for _, tt := range tests {
		if exists(t, server, tt.name) == tt.wantDropped {
			t.Errorf("%s (marked %v, live %v, connected %v): dropped = %v, want %v",
				tt.name, tt.marked, tt.live, tt.connected, !tt.wantDropped, tt.wantDropped)
		}
	}
}

// testSkipsUndroppable は、権限の無い利用者で erv を動かし、別の利用者の残り（消せない DB）があっても、
// 飛ばして自分の作業用の DB を作れることを確かめる。
func testSkipsUndroppable(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	role := "erv_it_" + randomName()
	rolePassword := randomName()
	admin := connectT(t, server)
	execSQL(t, admin, "CREATE ROLE "+role+" LOGIN CREATEDB PASSWORD '"+rolePassword+"'")
	t.Cleanup(func() { dropRole(t, server, role) })

	orphan := NamePrefix + randomName()
	execSQL(t, admin, "CREATE DATABASE "+orphan)
	execSQL(t, admin, "COMMENT ON DATABASE "+orphan+" IS '"+workMark+"'")
	t.Cleanup(func() { dropDatabase(t, server, orphan) })

	addr := strings.TrimPrefix(server.String(), "postgres://")
	addr, _, _ = strings.Cut(addr, "/")
	asRole := mustURL(t, "postgres://"+role+":"+rolePassword+"@"+addr+"/postgres?sslmode=disable")

	db := provide(t, asRole)
	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if !exists(t, server, orphan) {
		t.Errorf("%s owned by another role was dropped", orphan)
	}
}

// testKeepsLiveAcrossDatabases は、渡された接続先の DB 名が違う 2 つの erv でも、生きている相手の作業用の DB を
// 消さないことを確かめる。advisory lock はつないだ DB ごとに分かれるが、pg_locks にはどの DB のロックも見える。
// 相手の作業用の DB には誰もつないでいないので、守るのはロックだけ。
func testKeepsLiveAcrossDatabases(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	other := "app_" + randomName()
	execSQL(t, connectT(t, server), "CREATE DATABASE "+other)
	t.Cleanup(func() { dropDatabase(t, server, other) })

	live := provide(t, server)
	t.Cleanup(func() {
		if err := live.Release(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Release: %v", err)
		}
	})

	if err := provide(t, server.WithDatabase(other)).Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if name := live.URL.DatabaseName(); !exists(t, server, name) {
		t.Errorf("live work database %s was dropped by an erv connected to %s", name, other)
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

	name := "erv-it-server-" + strings.ToLower(rand.Text())
	serverPassword := strings.ToLower(rand.Text())

	out, err := exec.Command("docker", "run", "--detach", "--name", name, "--publish", "127.0.0.1::5432",
		"--env", "POSTGRES_PASSWORD="+serverPassword, "postgres:"+domain.DefaultPostgresVersion).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v: %s", err, out)
	}

	t.Cleanup(func() {
		rmOut, rmErr := exec.Command("docker", "rm", "--force", "--volumes", name).CombinedOutput()
		t.Logf("docker rm %s: %v %s", name, rmErr, strings.TrimSpace(string(rmOut)))
	})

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

// locked は、作業用の DB の名前から決まる鍵の advisory lock を、誰かが持っているかを返す。
func locked(t *testing.T, server domain.DatabaseURL, name string) bool {
	t.Helper()

	var held bool

	err := connectT(t, server).QueryRow(t.Context(), `SELECT count(*) > 0 FROM pg_locks
		WHERE locktype = 'advisory' AND objsubid = 2 AND classid::bigint = $1 AND objid::bigint = $2`,
		lockClass, lockKey(name)).Scan(&held)
	if err != nil {
		t.Fatal(err)
	}

	return held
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

func dropRole(t *testing.T, server domain.DatabaseURL, role string) {
	t.Helper()

	ctx := context.WithoutCancel(t.Context())

	conn, err := pgx.Connect(ctx, server.Reveal())
	if err != nil {
		t.Errorf("connect: %v", err)

		return
	}

	defer func() { _ = conn.Close(ctx) }()

	if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+role); err != nil {
		t.Errorf("drop role %s: %v", role, err)
	}
}
