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

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

const (
	deadPID  = 999999
	ownerPID = 4242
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
	t.Run("持ち主のいない作業用の DB だけを、作る前に消す", func(t *testing.T) {
		t.Parallel()
		testDropsOrphans(t, server)
	})
	t.Run("印が替わった DB は消さない", func(t *testing.T) {
		t.Parallel()
		testKeepsForeign(t, server)
	})
	t.Run("パスワードが違う誤りにパスワードを出さない", func(t *testing.T) {
		t.Parallel()
		testHidesPassword(t, server)
	})
}

func testCreatesAndDrops(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	owner := testOwner(t)
	db := provide(t, owner, server)
	name := db.URL.DatabaseName()

	t.Cleanup(func() { dropDatabase(t, server, name) })
	t.Logf("work database %s at %s, comment %q", name, db.URL, comment(t, server, name))

	if got := comment(t, server, name); !strings.HasPrefix(name, NamePrefix) || got != OwnerMarker+owner.String() {
		t.Errorf("work database %s has comment %q", name, got)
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

func testDropsOrphans(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	owner := testOwner(t)
	host, _, _ := strings.Cut(owner.String(), ":")
	suffix := strings.ToLower(rand.Text())

	tests := []struct {
		name        string
		comment     string
		wantDropped bool
	}{
		{name: "erv_dead_" + suffix, comment: "erv.owner=" + host + ":999999", wantDropped: true},
		{name: "erv_live_" + suffix, comment: "erv.owner=" + host + ":4243"},
		{name: "erv_other_" + suffix, comment: "erv.owner=other-host:999999"},
		{name: "erv_nocomment_" + suffix},
		{name: "app_" + suffix, comment: "erv.owner=" + host + ":999999"},
	}

	admin := connectT(t, server)
	for _, tt := range tests {
		execSQL(t, admin, "CREATE DATABASE "+tt.name)
		t.Cleanup(func() { dropDatabase(t, server, tt.name) })

		if tt.comment != "" {
			execSQL(t, admin, "COMMENT ON DATABASE "+tt.name+" IS '"+tt.comment+"'")
		}
	}

	if err := provide(t, owner, server).Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	for _, tt := range tests {
		if exists(t, server, tt.name) == tt.wantDropped {
			t.Errorf("%s (comment %q): dropped = %v, want %v", tt.name, tt.comment, !tt.wantDropped, tt.wantDropped)
		}
	}
}

func testKeepsForeign(t *testing.T, server domain.DatabaseURL) {
	t.Helper()

	db := provide(t, testOwner(t), server)
	name := db.URL.DatabaseName()

	t.Cleanup(func() { dropDatabase(t, server, name) })
	execSQL(t, connectT(t, server), "COMMENT ON DATABASE "+name+" IS 'someone else'")

	if err := db.Release(t.Context()); !errors.Is(err, ErrNotOwned) {
		t.Errorf("Release: err = %v, want %v", err, ErrNotOwned)
	}

	if !exists(t, server, name) {
		t.Errorf("%s was dropped", name)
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

	_, err := NewWorkDatabaseProvider(testOwner(t), alive).Provide(t.Context(),
		usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: wrong})
	if err == nil {
		t.Fatal("Provide succeeded with a wrong password")
	}

	t.Logf("err = %v", err)

	if strings.Contains(err.Error(), password) {
		t.Errorf("err = %q, must not contain the password", err)
	}
}

func alive(pid int) bool { return pid != deadPID }

func provide(t *testing.T, owner domain.DatabaseOwner, server domain.DatabaseURL) usecase.Database {
	t.Helper()

	db, err := NewWorkDatabaseProvider(owner, alive).Provide(t.Context(),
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

func testOwner(t *testing.T) domain.DatabaseOwner {
	t.Helper()

	owner, err := domain.NewDatabaseOwner("erv-it-"+strings.ToLower(rand.Text()), ownerPID)
	if err != nil {
		t.Fatal(err)
	}

	return owner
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

func comment(t *testing.T, server domain.DatabaseURL, name string) string {
	t.Helper()

	var c *string

	err := connectT(t, server).QueryRow(t.Context(),
		"SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname = $1", name).Scan(&c)
	if err != nil {
		t.Fatal(err)
	}

	if c == nil {
		return ""
	}

	return *c
}
