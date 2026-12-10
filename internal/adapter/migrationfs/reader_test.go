package migrationfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

func TestReaderReadWholeFileAsOneStatement(t *testing.T) {
	t.Parallel()

	const sql = "-- a を足す。\nCREATE TABLE a (id int);\nCREATE INDEX a_id ON a (id);\n"

	tests := []struct {
		name   string
		reader *Reader
		file   string
	}{
		{name: "golang-migrate", reader: NewGolangMigrateReader(), file: "1_a.up.sql"},
		{name: "Prisma", reader: NewPrismaReader(), file: "20240101000000_a/migration.sql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{tt.file: sql})

			ms, err := tt.reader.Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := ms.All()[0].Statements(); !slices.Equal(got, []string{sql}) {
				t.Errorf("Statements() = %q, want [%q]", got, sql)
			}
		})
	}
}

func TestFlywayReaderReadStatements(t *testing.T) {
	t.Parallel()

	const sql = "-- a を足す。\nCREATE TABLE a (id int);\n\nDROP INDEX CONCURRENTLY IF EXISTS a_id;\n" +
		"CREATE FUNCTION f() RETURNS int LANGUAGE plpgsql AS $$\nBEGIN\n  RETURN 1;\nEND;\n$$;\n"

	tests := []struct {
		name      string
		dialect   domain.Dialect
		want      []string
		wantLines []int
	}{
		{
			name:    "PostgreSQL では、Flyway と同じく文に分けて 1 つずつ流す",
			dialect: domain.DialectPostgres,
			want: []string{
				"-- a を足す。\nCREATE TABLE a (id int);\n\n",
				"DROP INDEX CONCURRENTLY IF EXISTS a_id;\n",
				"CREATE FUNCTION f() RETURNS int LANGUAGE plpgsql AS $$\nBEGIN\n  RETURN 1;\nEND;\n$$;\n",
			},
			wantLines: []int{1, 4, 5},
		},
		{
			name:      "PostgreSQL でなければ、ファイル全体を 1 つにする",
			dialect:   domain.DialectMySQL,
			want:      []string{sql},
			wantLines: []int{1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"V1__a.sql": sql})

			ms, err := NewFlywayReader().Read(t.Context(), source(dir, tt.dialect))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			m := ms.All()[0]
			if got, lines := m.Statements(), m.StatementLines(); !slices.Equal(got, tt.want) ||
				!slices.Equal(lines, tt.wantLines) {
				t.Errorf("Statements() = %q at %v, want %q at %v", got, lines, tt.want, tt.wantLines)
			}
		})
	}
}

func TestReaderReadInTransaction(t *testing.T) {
	t.Parallel()

	const plain = "CREATE TABLE a (id int);\nLOCK TABLE a;\n"

	tests := []struct {
		name    string
		reader  *Reader
		file    string
		sql     string
		dialect domain.Dialect
		want    bool
	}{
		{
			name: "Flyway の版を PostgreSQL に流すときは、1 つのトランザクションで囲む", reader: NewFlywayReader(),
			file: "V1__a.sql", sql: plain, dialect: domain.DialectPostgres, want: true,
		},
		{
			name: "Flyway の版が BEGIN ATOMIC の関数を持っていても囲む", reader: NewFlywayReader(), file: "V1__a.sql",
			sql:     "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END;\nLOCK TABLE a;\n",
			dialect: domain.DialectPostgres, want: true,
		},
		{
			name: "Flyway の版が自分で BEGIN と COMMIT を書いていれば囲まない", reader: NewFlywayReader(),
			file: "V1__a.sql", sql: "-- a\nBEGIN;\n" + plain + "COMMIT;\n", dialect: domain.DialectPostgres,
		},
		{
			name: "Flyway の版が BEGIN だけを書いていても囲まない", reader: NewFlywayReader(),
			file: "V1__a.sql", sql: "BEGIN;\n" + plain, dialect: domain.DialectPostgres,
		},
		{
			name: "Flyway の版が END でトランザクションを閉じていれば囲まない", reader: NewFlywayReader(),
			file: "V1__a.sql", sql: "START TRANSACTION;\n" + plain + "END;\n", dialect: domain.DialectPostgres,
		},
		{
			name: "Flyway でも PostgreSQL でなければ囲まない", reader: NewFlywayReader(),
			file: "V1__a.sql", sql: plain, dialect: domain.DialectMySQL,
		},
		{
			name: "golang-migrate は囲まない", reader: NewGolangMigrateReader(),
			file: "1_a.up.sql", sql: plain, dialect: domain.DialectPostgres,
		},
		{
			name: "Prisma は囲まない", reader: NewPrismaReader(),
			file: "20240101000000_a/migration.sql", sql: plain, dialect: domain.DialectPostgres,
		},
		{
			name: "goose は囲まない", reader: NewGooseReader(),
			file: "1_a.sql", sql: "-- +goose Up\n" + plain, dialect: domain.DialectPostgres,
		},
		{
			name: "Liquibase は囲まない", reader: NewLiquibaseReader(),
			file: "a.sql", sql: plain, dialect: domain.DialectPostgres,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{tt.file: tt.sql})

			ms, err := tt.reader.Read(t.Context(), source(dir, tt.dialect))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := ms.All()[0].InTransaction(); got != tt.want {
				t.Errorf("InTransaction() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReaderReadDropsBOM(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		reader *Reader
		file   string
		sql    string
		want   []string
	}{
		{
			name: "Flyway", reader: NewFlywayReader(), file: "V1__a.sql",
			sql: "\xef\xbb\xbfCREATE TABLE a (id int);\n", want: []string{"CREATE TABLE a (id int);\n"},
		},
		{
			name: "golang-migrate", reader: NewGolangMigrateReader(), file: "1_a.up.sql",
			sql: "\xef\xbb\xbfCREATE TABLE a (id int);\n", want: []string{"CREATE TABLE a (id int);\n"},
		},
		{
			name: "Prisma", reader: NewPrismaReader(), file: "20240101000000_a/migration.sql",
			sql: "\xef\xbb\xbfCREATE TABLE a (id int);\n", want: []string{"CREATE TABLE a (id int);\n"},
		},
		{
			name: "goose", reader: NewGooseReader(), file: "1_a.sql",
			sql: "\xef\xbb\xbf-- +goose Up\nCREATE TABLE a (id int);\n", want: []string{"CREATE TABLE a (id int);"},
		},
		{
			name: "Liquibase の SQL だけのファイル", reader: NewLiquibaseReader(), file: "a.sql",
			sql: "\xef\xbb\xbfCREATE TABLE a (id int);\n", want: []string{"CREATE TABLE a (id int);"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{tt.file: tt.sql})

			ms, err := tt.reader.Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := ms.All()[0].Statements(); !slices.Equal(got, tt.want) {
				t.Errorf("Statements() = %q, want %q", got, tt.want)
			}
		})
	}
}

func migrationLines(t *testing.T, dir string, ms domain.Migrations) []string {
	t.Helper()

	lines := []string{}
	for _, m := range ms.All() {
		lines = append(
			lines,
			migrationLine(relPath(t, dir, m.File()), m.Version().String(), m.Name(), m.Description()),
		)
	}

	return lines
}

func migrationLine(file, version, name, description string) string {
	return fmt.Sprintf("%s %s %s %q", file, version, name, description)
}

func relativeLines(t *testing.T, dir string, err error) []string {
	t.Helper()

	ie, ok := errors.AsType[*domain.InvalidMigrationsError](err)
	if !ok {
		t.Fatalf("err = %v, want *domain.InvalidMigrationsError", err)
	}

	lines := make([]string, 0, len(ie.Errors))
	for _, line := range ie.DiagnosticLines() {
		lines = append(lines, strings.ReplaceAll(line, dir+string(filepath.Separator), ""))
	}

	return lines
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	writeFilesIn(t, dir, files)

	return dir
}

func writeFilesIn(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func writeLinksIn(t *testing.T, dir string, links map[string]string) {
	t.Helper()

	for link, target := range links {
		path := filepath.Join(dir, filepath.FromSlash(link))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		symlink(t, filepath.FromSlash(target), path)
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(path, info.Mode().Perm()); err != nil {
			t.Error(err)
		}
	})
}

func symlink(t *testing.T, target, link string) string {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	return link
}

func relPath(t *testing.T, dir, path string) string {
	t.Helper()

	rel, err := filepath.Rel(dir, path)
	if err != nil {
		t.Fatal(err)
	}

	return filepath.ToSlash(rel)
}

// source は、Read に渡す読む元を作る。
func source(dir string, dialect domain.Dialect) usecase.MigrationSource {
	return usecase.MigrationSource{Dir: dir, Dialect: dialect}
}
