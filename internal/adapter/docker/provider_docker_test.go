//go:build docker

package docker

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/url"
	"os/exec"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// deadPID は、テストでいないことにするプロセス番号。
const deadPID = 999999

func TestProviderStartsAndRemovesPostgres(t *testing.T) {
	t.Parallel()

	owner := testOwner(t, 4242)
	p := NewProvider("docker", nil, owner, func(pid int) bool { return pid != deadPID })

	db, err := p.Provide(t.Context(), usecase.DatabaseRequest{
		Dialect: domain.DialectPostgres,
		Version: domain.DefaultPostgresVersion,
	})
	if err != nil {
		t.Fatalf("Provide: %v", err)
	}

	t.Cleanup(func() {
		if cleanupErr := db.Release(context.WithoutCancel(t.Context())); cleanupErr != nil {
			t.Errorf("cleanup: %v", cleanupErr)
		}
	})

	names := containers(t, owner)
	if len(names) != 1 {
		t.Fatalf("containers of %s = %v, want 1", owner, names)
	}

	volume := dockerOut(t, "inspect", "--format", "{{range .Mounts}}{{.Name}}{{end}}", names[0])
	t.Logf("container %s, volume %s, url %s", names[0], volume, db.URL)

	// コンテナの中の pg_isready だけでなく、ホストから転送したポートで SQL が通る。
	conn, err := pgx.Connect(t.Context(), db.URL.Reveal())
	if err != nil {
		t.Fatalf("connect from host: %v", err)
	}

	var version string
	if err := conn.QueryRow(t.Context(), "SHOW server_version").Scan(&version); err != nil {
		t.Fatalf("query: %v", err)
	}

	_ = conn.Close(t.Context())

	if want, _, _ := strings.Cut(domain.DefaultPostgresVersion, "-"); version != want {
		t.Errorf("server_version = %q, want the version of %s", version, domain.DefaultPostgresVersion)
	}

	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if names := containers(t, owner); len(names) != 0 {
		t.Errorf("containers after Release = %v, want none", names)
	}

	if err := exec.Command("docker", "volume", "inspect", volume).Run(); err == nil {
		t.Errorf("volume %s remains after Release", volume)
	}

	if err := db.Release(t.Context()); err != nil {
		t.Errorf("second Release: %v", err)
	}
}

// TestProviderStartsAndRemovesMySQL は、MySQL のコンテナを立て、ホストから転送したポートで SQL が通り、後片付けで消えることを
// 確かめる。
func TestProviderStartsAndRemovesMySQL(t *testing.T) {
	t.Parallel()

	owner := testOwner(t, 4343)
	p := NewProvider("docker", nil, owner, func(pid int) bool { return pid != deadPID })

	db, err := p.Provide(t.Context(), usecase.DatabaseRequest{
		Dialect: domain.DialectMySQL,
		Version: domain.DefaultMySQLVersion,
	})
	if err != nil {
		t.Fatalf("Provide: %v", err)
	}

	t.Cleanup(func() {
		if cleanupErr := db.Release(context.WithoutCancel(t.Context())); cleanupErr != nil {
			t.Errorf("cleanup: %v", cleanupErr)
		}
	})

	u, err := url.Parse(db.URL.Reveal())
	if err != nil {
		t.Fatal(err)
	}

	cfg := mysql.NewConfig()
	cfg.User = u.User.Username()
	cfg.Passwd, _ = u.User.Password()
	cfg.Net, cfg.Addr = "tcp", u.Host

	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}

	conn := sql.OpenDB(connector)
	defer func() { _ = conn.Close() }()

	var version string
	if err := conn.QueryRowContext(t.Context(), "SELECT VERSION()").Scan(&version); err != nil {
		t.Fatalf("query from host: %v", err)
	}

	// 4 桁の版（9.7.4.1）のサーバーも、VERSION() は 3 桁（9.7.4）を返す。
	if want, _, _ := strings.Cut(domain.DefaultMySQLVersion, "-"); !strings.HasPrefix(want, version) {
		t.Errorf("VERSION() = %q, want the version of %s", version, domain.DefaultMySQLVersion)
	}

	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if names := containers(t, owner); len(names) != 0 {
		t.Errorf("containers after Release = %v, want none", names)
	}
}

func TestProviderRemovesOrphans(t *testing.T) {
	t.Parallel()

	owner := testOwner(t, 4242)
	namespace, _, _ := strings.Cut(owner.String(), ":")

	// 消すのは、同じ名前空間で持ち主のプロセスがいないものだけ。
	// 別の名前空間（同じホスト名の別の機械や、--hostname・--network host のコンテナ）の pid は、ここで引いても生き死にが分からない。
	tests := []struct {
		label       string
		wantRemoved bool
	}{
		{label: namespace + ":999999", wantRemoved: true},
		{label: namespace + ":4243", wantRemoved: false},
		{label: namespace + "-other:999999", wantRemoved: false},
		{label: ":999999", wantRemoved: false},
		{label: "broken", wantRemoved: false},
	}

	names := make([]string, len(tests))
	for i, tt := range tests {
		names[i] = "erv-it-orphan-" + strings.ToLower(rand.Text())
		dockerOut(t, "create", "--name", names[i], "--label", LabelErv,
			"--label", LabelOwner+"="+tt.label, "postgres:"+domain.DefaultPostgresVersion)
		t.Cleanup(func() { dockerOut(t, "rm", "--force", "--volumes", names[i]) })
	}

	p := NewProvider("docker", nil, owner, func(pid int) bool { return pid != deadPID })

	db, err := p.Provide(t.Context(), usecase.DatabaseRequest{
		Dialect: domain.DialectPostgres,
		Version: domain.DefaultPostgresVersion,
	})
	if err != nil {
		t.Fatalf("Provide: %v", err)
	}

	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	for i, tt := range tests {
		exists := dockerOut(t, "ps", "--all", "--quiet", "--filter", "name=^"+names[i]+"$") != ""
		if exists == tt.wantRemoved {
			t.Errorf("owner %q: exists = %v, want removed = %v", tt.label, exists, tt.wantRemoved)
		}
	}
}

func TestProviderRemovesContainerWhenNotReady(t *testing.T) {
	t.Parallel()

	owner := testOwner(t, 4242)
	p := NewProvider("docker", nil, owner, func(pid int) bool { return pid != deadPID })

	// 無い tag では docker run が失敗する。立てかけたものも残さない。
	_, err := p.Provide(
		t.Context(),
		usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "0.0-erv-no-such-tag"},
	)
	if err == nil {
		t.Fatal("Provide succeeded with a missing tag")
	}

	if names := containers(t, owner); len(names) != 0 {
		t.Errorf("containers = %v, want none", names)
	}
}

// testOwner は、テストごとに別の名前空間の持ち主を作る。同時に動く他のテストのコンテナを消さないため。
func testOwner(t *testing.T, pid int) domain.DatabaseOwner {
	t.Helper()

	owner, err := domain.NewDatabaseOwner("erv-it-"+strings.ToLower(rand.Text()), pid)
	if err != nil {
		t.Fatal(err)
	}

	return owner
}

func containers(t *testing.T, owner domain.DatabaseOwner) []string {
	t.Helper()

	return strings.Fields(dockerOut(t, "ps", "--all", "--filter", "label="+LabelOwner+"="+owner.String(),
		"--format", "{{.Names}}"))
}

func dockerOut(t *testing.T, args ...string) string {
	t.Helper()

	out, err := exec.Command("docker", args...).Output()
	if err != nil {
		t.Fatalf("docker %v: %v", args, err)
	}

	return strings.TrimSpace(string(out))
}
