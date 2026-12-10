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
		{name: "Flyway", reader: NewFlywayReader(), file: "V1__a.sql"},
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
