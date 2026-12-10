//go:build docker

package mysql

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// server は、このパッケージのテストで使う MySQL のサーバーの接続先。MySQL の起動は遅いので、TestMain で 1 つだけ立て、
// テストごとに作業用の DB を作って分ける。erv のラベルは付けず、終わりに名前で消す。
var server domain.DatabaseURL

func TestMain(m *testing.M) {
	name := "erv-it-mysql-" + strings.ToLower(rand.Text())

	url, err := startServer(name)
	code := 1

	if err == nil {
		server = url
		code = m.Run()
	} else {
		fmt.Fprintln(os.Stderr, err)
	}

	if out, rmErr := exec.Command("docker", "rm", "--force", "--volumes", name).CombinedOutput(); rmErr != nil {
		fmt.Fprintf(os.Stderr, "docker rm %s: %v: %s\n", name, rmErr, out)
	}

	os.Exit(code)
}

// startServer は、名前 name の MySQL のコンテナを立て、TCP で SQL が通るまで待って接続先を返す。
func startServer(name string) (domain.DatabaseURL, error) {
	password := strings.ToLower(rand.Text())

	out, err := exec.Command("docker", "run", "--detach", "--name", name, "--publish", "127.0.0.1::3306",
		"--env", "MYSQL_ROOT_PASSWORD="+password, "mysql:"+domain.DefaultMySQLVersion,
		"--performance-schema=OFF").CombinedOutput()
	if err != nil {
		return domain.DatabaseURL{}, fmt.Errorf("docker run: %w: %s", err, out)
	}

	out, err = exec.Command("docker", "port", name, "3306/tcp").Output()
	if err != nil {
		return domain.DatabaseURL{}, fmt.Errorf("docker port: %w", err)
	}

	addr, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")

	url, err := domain.NewDatabaseURL(domain.DialectMySQL, "mysql://root:"+password+"@"+addr+"/")
	if err != nil {
		return domain.DatabaseURL{}, err
	}

	db, err := open(url)
	if err != nil {
		return domain.DatabaseURL{}, err
	}

	defer func() { _ = db.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	for {
		err := db.PingContext(ctx)
		if err == nil {
			return url, nil
		}

		select {
		case <-ctx.Done():
			state, _ := exec.Command("docker", "inspect", "--format", "{{.State.Status}} {{.State.OOMKilled}}", name).
				CombinedOutput()
			logs, _ := exec.Command("docker", "logs", "--tail", "20", name).CombinedOutput()

			return domain.DatabaseURL{}, fmt.Errorf(
				"server %s did not become ready: %w\nstate (status, oom killed): %s\n%s",
				name,
				err,
				state,
				logs,
			)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// workDatabase は、server に作業用の DB を作り、テストの終わりに消す。
func workDatabase(t *testing.T) domain.DatabaseURL {
	t.Helper()

	db, err := NewWorkDatabaseProvider().Provide(t.Context(),
		usecase.DatabaseRequest{Dialect: domain.DialectMySQL, URL: server})
	if err != nil {
		t.Fatalf("Provide: %v", err)
	}

	t.Cleanup(func() {
		if err := db.Release(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Release: %v", err)
		}
	})

	return db.URL
}

// execAll は、url の DB に statements を順に流す。
func execAll(t *testing.T, url domain.DatabaseURL, statements ...string) {
	t.Helper()

	db, err := open(url)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = db.Close() }()

	for _, s := range statements {
		if _, err := db.ExecContext(t.Context(), s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
}

// databases は、server の DB の名前を返す。
func databases(t *testing.T) []string {
	t.Helper()

	db, err := open(server)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = db.Close() }()

	rows, err := db.QueryContext(t.Context(), "SHOW DATABASES")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rows.Close() }()

	var names []string

	for rows.Next() {
		var name sql.NullString
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}

		names = append(names, name.String)
	}

	return names
}
