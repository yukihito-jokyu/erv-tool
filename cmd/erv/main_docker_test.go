//go:build docker

package main_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/infra/process"
)

const ervYAML = `migrations:
  dir: db/migration
  format: flyway
database:
  dialect: postgres
output:
  dir: erv-site
`

// TestBuildLeavesNoContainer は、build した erv を動かし、正常に終わっても、SIGINT・SIGTERM で止めても、
// 持ち主（この PID 名前空間と erv のプロセス番号）のラベルのコンテナが残らないことを確かめる。
// 合図は、docker run がコンテナを作った直後か、コンテナが動き出して DB が接続を受けるのを待っている間に送る。
func TestBuildLeavesNoContainer(t *testing.T) {
	t.Parallel()

	bin, dir := buildErv(t), project(t)

	tests := []struct {
		name   string
		signal os.Signal
		// running なら、コンテナが動き出してから少し待って合図を送る（DB の用意を待つ間に当てる）。
		running  bool
		wantCode int
		wantOut  string
	}{
		{name: "正常に終わる", wantCode: 0, wantOut: "wrote erv-site"},
		{name: "SIGINT（docker run の間）", signal: os.Interrupt, wantCode: 1, wantOut: "provide database"},
		{name: "SIGTERM（docker run の間）", signal: syscall.SIGTERM, wantCode: 1, wantOut: "provide database"},
		{name: "SIGINT（DB の用意を待つ間）", signal: os.Interrupt, running: true, wantCode: 1, wantOut: "provide database"},
		{
			name: "SIGTERM（DB の用意を待つ間）", signal: syscall.SIGTERM, running: true, wantCode: 1,
			wantOut: "provide database",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cmd, out := startErv(t, bin, dir)
			owner := ownerOf(t, cmd)

			if tt.signal != nil {
				signalWhenStarted(t, cmd, owner, tt.signal, tt.running)
			}

			code := exitCode(t, cmd.Wait())
			t.Logf("exit %d, output:\n%s", code, out)

			if code != tt.wantCode || !strings.Contains(out.String(), tt.wantOut) {
				t.Errorf("exit code = %d, want %d with output containing %q", code, tt.wantCode, tt.wantOut)
			}

			if n := containers(t, owner); n != 0 {
				t.Errorf("containers of %s = %d, want 0", owner, n)
			}
		})
	}
}

// TestBuildRemovesContainerLeftBySIGKILL は、SIGKILL で残ったコンテナを、次の erv の起動が消すことを確かめる。
func TestBuildRemovesContainerLeftBySIGKILL(t *testing.T) {
	t.Parallel()

	bin, dir := buildErv(t), project(t)

	killed, _ := startErv(t, bin, dir)
	owner := ownerOf(t, killed)

	// 途中のどこで落ちても、殺した erv のコンテナを持ち主のラベルで消す。
	t.Cleanup(func() {
		ids := dockerOut(t, "ps", "--all", "--quiet", "--filter", "label=erv.owner="+owner)
		for id := range strings.FieldsSeq(ids) {
			dockerOut(t, "rm", "--force", "--volumes", id)
		}
	})

	waitContainer(t, owner)

	if err := killed.Process.Kill(); err != nil {
		t.Fatalf("kill: %v", err)
	}

	if err := killed.Wait(); err == nil {
		t.Fatal("killed erv exited normally")
	}

	// コンテナが接続を受けるまで待ってから数える（docker run の途中で殺すと、立ち上がりが遅れることがある）。
	if n := containers(t, owner); n != 1 {
		t.Fatalf("containers of %s after SIGKILL = %d, want 1", owner, n)
	}

	next, out := startErv(t, bin, dir)
	if code := exitCode(t, next.Wait()); code != 0 {
		t.Fatalf("next run exit code = %d, output:\n%s", code, out)
	}

	if n := containers(t, owner); n != 0 {
		t.Errorf("containers of %s after the next run = %d, want 0", owner, n)
	}
}

// TestBuildExamplesShowsChanges は、マイグレーションを流し、版ごとの変更を書くことを確かめる。
// examples/postgres の V1_0_22 はデザインの「変更」と同じものを、V1_0_19 は列の名前の変更（contacts.tel → phone）を、
// 削除と追加にせずに書く。ほかの一式は、examples に無い変更の形を確かめる。
func TestBuildExamplesShowsChanges(t *testing.T) {
	t.Parallel()

	migrations := map[string]map[string]string{
		"examples": nil,
		"keys": {
			"V1__init.sql": "CREATE TABLE p1 (id int PRIMARY KEY);\n" +
				"CREATE TABLE p2 (id int PRIMARY KEY);\n" +
				"CREATE TABLE t (a int, b int, CONSTRAINT ck_a CHECK (a > 0),\n" +
				"  CONSTRAINT fk_p FOREIGN KEY (a) REFERENCES p1 (id));\n" +
				"CREATE INDEX ix_t ON t (a);\n",
			"V2__recreate.sql": "ALTER TABLE t DROP CONSTRAINT ck_a, ADD CONSTRAINT ck_a CHECK (a > 100);\n" +
				"ALTER TABLE t DROP CONSTRAINT fk_p, ADD CONSTRAINT fk_p FOREIGN KEY (a) REFERENCES p2 (id);\n" +
				"DROP INDEX ix_t;\n" +
				"CREATE UNIQUE INDEX ix_t ON t (b) WHERE b IS NOT NULL;\n",
			"V3__rename.sql": "ALTER TABLE t RENAME a TO \"A b\";\n" +
				"ALTER TABLE p2 RENAME id TO pid;\n",
		},
		"parents": {
			"V1__init.sql": "CREATE TABLE logs (id int, at date, msg text) PARTITION BY RANGE (at);\n" +
				"CREATE TABLE logs_2025 PARTITION OF logs FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');\n" +
				"CREATE TABLE logs_2026 (id int, at date, msg text);\n" +
				"CREATE INDEX ix_logs_2026_at ON logs_2026 (at);\n" +
				"CREATE TABLE base_t (id int, note text);\n" +
				"CREATE TABLE child_t (extra int) INHERITS (base_t);\n",
			"V2__attach.sql": "ALTER TABLE logs ATTACH PARTITION logs_2026\n" +
				"  FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');\n" +
				"ALTER TABLE logs RENAME msg TO message;\n" +
				"ALTER TABLE logs ADD COLUMN level int;\n" +
				"CREATE INDEX ix_logs_id ON logs (id);\n" +
				"ALTER TABLE base_t RENAME note TO memo;\n",
			"V3__rename.sql": "ALTER TABLE logs RENAME at TO happened_at;\n",
			"V4__detach.sql": "ALTER TABLE logs DETACH PARTITION logs_2025;\n" +
				"ALTER TABLE child_t NO INHERIT base_t;\n",
			"V5__inherit.sql": "ALTER TABLE child_t INHERIT base_t;\n",
		},
		"extension": {
			"V1__init.sql":       "CREATE EXTENSION citext;\nCREATE SCHEMA ext;\n",
			"V2__set_schema.sql": "ALTER EXTENSION citext SET SCHEMA ext;\n",
		},
	}

	bin := buildErv(t)
	outs := make(map[string]string, len(migrations))

	for name, files := range migrations {
		dir := t.TempDir()
		if files == nil {
			if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "examples", "postgres"))); err != nil {
				t.Fatal(err)
			}
		} else {
			dir = projectWith(t, files)
		}

		cmd, out := startErv(t, bin, dir)
		if code := exitCode(t, cmd.Wait()); code != 0 {
			t.Fatalf("%s: exit code = %d, want 0, output:\n%s", name, code, out)
		}

		outs[name] = out.String()
	}

	tests := []struct {
		migrations string
		version    string
		want       []string
	}{
		{migrations: "examples", version: "1.0.19", want: []string{
			"table_added public.audit_logs",
			`column_renamed public.contacts.phone: "tel" -> "phone"`,
			"constraint_added public.contacts.ck_contacts_phone",
			"column_added public.customers.note",
		}},
		{migrations: "examples", version: "1.0.22", want: []string{
			"table_added public.invoices",
			"table_dropped public.legacy_bills",
			`column_type_changed public.orders.amount: "integer" -> "bigint"`,
			"column_added public.orders.invoiced_at",
			"index_added public.orders.ix_orders_invoiced_at",
		}},
		{migrations: "keys", version: "2", want: []string{
			`constraint_changed public.t.ck_a: "CHECK (a > 0)" -> "CHECK (a > 100)"`,
			`constraint_changed public.t.fk_p: "FOREIGN KEY (a) REFERENCES public.p1(id)" -> ` +
				`"FOREIGN KEY (a) REFERENCES public.p2(id)"`,
			`index_changed public.t.ix_t: "CREATE INDEX ix_t ON public.t USING btree (a)" -> ` +
				`"CREATE UNIQUE INDEX ix_t ON public.t USING btree (b) WHERE (b IS NOT NULL)"`,
		}},
		{migrations: "keys", version: "3", want: []string{
			`column_renamed public.p2.pid: "id" -> "pid"`,
			`column_renamed public.t.A b: "a" -> "A b"`,
		}},
		{migrations: "parents", version: "2", want: []string{
			`column_renamed public.base_t.memo: "note" -> "memo"`,
			`column_renamed public.logs.message: "msg" -> "message"`,
			"column_added public.logs.level",
			"index_added public.logs.ix_logs_id",
			`partition_attached public.logs_2026: "" -> "public.logs"`,
		}},
		{migrations: "parents", version: "3", want: []string{
			`column_renamed public.logs.happened_at: "at" -> "happened_at"`,
		}},
		{migrations: "parents", version: "4", want: []string{
			`inheritance_dropped public.child_t: "public.base_t" -> ""`,
			`partition_detached public.logs_2025: "public.logs" -> ""`,
		}},
		{migrations: "parents", version: "5", want: []string{
			`inheritance_added public.child_t: "" -> "public.base_t"`,
		}},
		{migrations: "extension", version: "2", want: []string{
			`extension_schema_changed citext: "public" -> "ext"`,
		}},
	}
	for _, tt := range tests {
		if got := changesOf(outs[tt.migrations], tt.version); !slices.Equal(got, tt.want) {
			t.Errorf("changes of %s %s =\n%s\nwant\n%s",
				tt.migrations, tt.version, strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
		}
	}

	// examples/postgres の記録ファイルの orders.billing_ref → invoices.invoice_no は、invoices を作った 1.0.22 から数える。
	for version, want := range map[string]string{
		"1.0.21": "relations: all 8, confirmed 3, inferred 5, excluded 0",
		"1.0.22": "relations: all 9, confirmed 4, inferred 5, excluded 0",
	} {
		if got := relationCountsOf(outs["examples"], version); got != want {
			t.Errorf("relation counts of examples %s = %q, want %q", version, got, want)
		}
	}
}

// MySQL は CHECK が使う列の名前を変えられないので、名前を変える列には索引と外部キーだけを付ける。
func TestBuildMySQLExamplesShowsChanges(t *testing.T) {
	t.Parallel()

	migrations := map[string]map[string]string{
		"examples": nil,
		"columns": {
			"V1__init.sql": "CREATE TABLE p (id int PRIMARY KEY);\n" +
				"CREATE TABLE t (id int, a int, b int, c int, CONSTRAINT ck_id CHECK (id > 0),\n" +
				"  CONSTRAINT fk_p FOREIGN KEY (id) REFERENCES p (id), KEY ix_a (a));\n",
			"V2__drop_middle.sql": "ALTER TABLE t DROP COLUMN b;\nALTER TABLE t ADD COLUMN x int AFTER id;\n",
			"V3__rename.sql": "ALTER TABLE t RENAME COLUMN a TO `A b`, CHANGE c d bigint;\n" +
				"ALTER TABLE p RENAME COLUMN id TO pid;\n",
		},
	}

	bin := buildErv(t)
	outs := make(map[string]string, len(migrations))

	for name, files := range migrations {
		dir := t.TempDir()
		if files == nil {
			if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "examples", "mysql"))); err != nil {
				t.Fatal(err)
			}
		} else {
			dir = projectOf(t, strings.Replace(ervYAML, "dialect: postgres", "dialect: mysql", 1), files)
		}

		cmd, out := startErv(t, bin, dir)
		if code := exitCode(t, cmd.Wait()); code != 0 {
			t.Fatalf("%s: exit code = %d, want 0, output:\n%s", name, code, out)
		}

		outs[name] = out.String()
	}

	tests := []struct {
		migrations string
		version    string
		want       []string
	}{
		{migrations: "examples", version: "1.0.19", want: []string{
			"table_added audit_logs",
			`column_renamed contacts.phone: "tel" -> "phone"`,
			"constraint_added contacts.ck_contacts_phone",
			"column_added customers.note",
		}},
		{migrations: "examples", version: "1.0.22", want: []string{
			"table_added invoices",
			"table_dropped legacy_bills",
			`column_type_changed orders.amount: "int" -> "bigint"`,
			"column_added orders.invoiced_at",
			"index_added orders.ix_orders_invoiced_at",
		}},
		{migrations: "columns", version: "2", want: []string{
			"column_dropped t.b",
			"column_added t.x",
		}},
		{migrations: "columns", version: "3", want: []string{
			`column_renamed p.pid: "id" -> "pid"`,
			`column_renamed t.A b: "a" -> "A b"`,
			`column_renamed t.d: "c" -> "d"`,
			`column_type_changed t.d: "int" -> "bigint"`,
		}},
	}
	for _, tt := range tests {
		if got := changesOf(outs[tt.migrations], tt.version); !slices.Equal(got, tt.want) {
			t.Errorf("changes of %s %s =\n%s\nwant\n%s",
				tt.migrations, tt.version, strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
		}
	}
}

// relationCountsOf は、erv build の出力 out から、版 version の関連の数の行を返す。無ければ空。
func relationCountsOf(out, version string) string {
	for _, line := range versionLines(out, version) {
		if strings.HasPrefix(line, relationCountsPrefix) {
			return line
		}
	}

	return ""
}

const relationCountsPrefix = "relations: "

// changesOf は、erv build の出力 out から、版 version の行の下に書いた変更を返す。関連の数の行は除く。
func changesOf(out, version string) []string {
	return slices.DeleteFunc(versionLines(out, version), func(line string) bool {
		return strings.HasPrefix(line, relationCountsPrefix)
	})
}

// versionLines は、erv build の出力 out から、版 version の行の下に書いた行を返す。
func versionLines(out, version string) []string {
	var (
		changes []string
		inside  bool
	)

	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")

		switch {
		case strings.HasPrefix(line, "erv build: applied "):
			inside = strings.HasPrefix(line, "erv build: applied "+version+" (")
		case inside && strings.HasPrefix(line, "erv build:   "):
			changes = append(changes, strings.TrimPrefix(line, "erv build:   "))
		}
	}

	return changes
}

// signalWhenStarted は、持ち主のコンテナが現れたら（running なら、動き出して少し経ったら）合図を送る。
func signalWhenStarted(t *testing.T, cmd *exec.Cmd, owner string, sig os.Signal, running bool) {
	t.Helper()

	waitContainer(t, owner)

	if running {
		waitRunning(t, owner)
		time.Sleep(200 * time.Millisecond)
	}

	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatalf("signal: %v", err)
	}
}

func buildErv(t *testing.T) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "erv")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v: %s", err, out)
	}

	return bin
}

func project(t *testing.T) string {
	t.Helper()

	return projectWith(t, map[string]string{"V1__create_users.sql": "CREATE TABLE users (id bigint PRIMARY KEY);\n"})
}

// projectWith は、db/migration に migrations（ファイルの名前から中身）を置いた、Flyway の形式の一式を作る。
func projectWith(t *testing.T, migrations map[string]string) string {
	t.Helper()

	return projectOf(t, ervYAML, migrations)
}

func projectOf(t *testing.T, setting string, migrations map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "db", "migration"), 0o750); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{"erv.yaml": setting}
	for name, body := range migrations {
		files[filepath.Join("db", "migration", name)] = body
	}

	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

// output は、erv の標準出力と標準エラー出力を、終わった後に読むために持つ。
type output struct {
	strings.Builder
}

func startErv(t *testing.T, bin, dir string) (*exec.Cmd, *output) {
	t.Helper()

	out := &output{}
	cmd := exec.Command(bin, "build")
	cmd.Dir = dir
	cmd.Stdout = out
	cmd.Stderr = out

	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}

	return cmd, out
}

func ownerOf(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()

	return process.PIDNamespace() + ":" + strconv.Itoa(cmd.Process.Pid)
}

func waitContainer(t *testing.T, owner string) {
	t.Helper()

	deadline := time.Now().Add(time.Minute)
	for containers(t, owner) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no container of %s appeared", owner)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func waitRunning(t *testing.T, owner string) {
	t.Helper()

	deadline := time.Now().Add(time.Minute)

	for {
		if dockerOut(t, "ps", "--quiet", "--filter", "status=running", "--filter", "label=erv.owner="+owner) != "" {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("no running container of %s", owner)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func containers(t *testing.T, owner string) int {
	t.Helper()

	return len(strings.Fields(dockerOut(t, "ps", "--all", "--quiet", "--filter", "label=erv.owner="+owner)))
}

func dockerOut(t *testing.T, args ...string) string {
	t.Helper()

	out, err := exec.Command("docker", args...).Output()
	if err != nil {
		t.Fatalf("docker %v: %v", args, err)
	}

	return strings.TrimSpace(string(out))
}

func exitCode(t *testing.T, err error) int {
	t.Helper()

	if err == nil {
		return 0
	}

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("wait: %v", err)
	}

	return exitErr.ExitCode()
}
