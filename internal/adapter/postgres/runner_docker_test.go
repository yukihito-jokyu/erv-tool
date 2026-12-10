//go:build docker

package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// TestMigrationRunner は、作業用の DB に 1 つの版の文を流し、流した後のテーブルと誤りを確かめる。
// 文の形は、ファイル全体を 1 つにする形式（golang-migrate・Prisma）と、文ごとに分ける形式（Flyway・goose・Liquibase）の両方。
func TestMigrationRunner(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	tests := []struct {
		name       string
		statements []string
		// lines は、文が始まるファイルの中の行。無ければどの文も 1 行目から。
		lines       []int
		wantTables  []string
		wantErr     error
		wantErrText string
		// noLine は、誤りに行を付けないこと。
		noLine bool
	}{
		{
			name:       "ファイル全体の複数の文を 1 つの問い合わせで流す",
			statements: []string{"CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n"},
			wantTables: []string{"public.a", "public.b"},
		},
		{
			name:       "文ごとに分けた版では、CREATE INDEX CONCURRENTLY を流せる",
			statements: []string{"CREATE TABLE a (id int);", "CREATE INDEX CONCURRENTLY ix_a ON a (id);"},
			wantTables: []string{"public.a"},
		},
		{
			name:       "CREATE INDEX CONCURRENTLY だけのファイルは流せる",
			statements: []string{"CREATE TABLE a (id int);", "-- 索引を足す\nCREATE INDEX CONCURRENTLY ix_a ON a (id);\n"},
			wantTables: []string{"public.a"},
		},
		{
			name:        "CREATE INDEX CONCURRENTLY をほかの文と同じファイルに書くと、案内を付けて誤りにする",
			statements:  []string{"CREATE TABLE a (id int);\nCREATE INDEX CONCURRENTLY ix_a ON a (id);"},
			wantErrText: "(SQLSTATE 25001); erv sends a migration statement as one query",
			noLine:      true,
		},
		{
			name:        "誤りに、文の中の行を付ける。同じ問い合わせの前の文も取り消される",
			statements:  []string{"CREATE TABLE a (id int);\n\n-- 日本語のコメント\nSELECT * FROM nope;"},
			wantErrText: `line 4: ERROR: relation "nope" does not exist (SQLSTATE 42P01)`,
		},
		{
			name:        "誤りの行は、文が始まるファイルの中の行から数える",
			statements:  []string{"CREATE TABLE a (id int);\n\n", "-- b\nSELECT * FROM nope;"},
			lines:       []int{1, 3},
			wantTables:  []string{"public.a"},
			wantErrText: `line 4: ERROR: relation "nope" does not exist (SQLSTATE 42P01)`,
		},
		{
			name:        "COPY … FROM stdin は、データを待たずに、ファイルの中の行を付けて誤りにする",
			statements:  []string{"CREATE TABLE c (id int);\n", "COPY c (id) FROM stdin;\n1\n2\n\\.\n"},
			lines:       []int{1, 2},
			wantErr:     ErrCopyFromStdin,
			wantErrText: "line 2: ",
			wantTables:  []string{"public.c"},
		},
		{
			name:        "データの無い COPY … FROM stdin も誤りにする",
			statements:  []string{"CREATE TABLE c (id int);", "COPY c (id) FROM stdin;"},
			wantErr:     ErrCopyFromStdin,
			wantErrText: "line 1: ",
			wantTables:  []string{"public.c"},
		},
		{
			name:        "ファイル全体を 1 つにする形式でも、COPY … FROM stdin の行を付けて誤りにし、前の文も流さない",
			statements:  []string{"CREATE TABLE c (id int);\n-- データ\nCOPY c (id) FROM stdin;\n1\n\\.\n"},
			wantErr:     ErrCopyFromStdin,
			wantErrText: "line 3: ",
		},
		{
			name:       "BEGIN と COMMIT を書いた版は流せる",
			statements: []string{"BEGIN;", "CREATE TABLE a (id int);", "COMMIT;"},
			wantTables: []string{"public.a"},
		},
		{
			name:       "BEGIN だけで COMMIT が無ければ、閉じるときに誤りにし、流したものは残らない",
			statements: []string{"BEGIN;\nCREATE TABLE a (id int);"},
			wantErr:    ErrTransactionLeftOpen,
		},
		{
			name:       "空の文とコメントだけの文",
			statements: []string{"", "-- コメントだけ\n"},
		},
		{
			name: "関数の中で起きた誤りには、行を付けない",
			statements: []string{
				"CREATE FUNCTION f() RETURNS int LANGUAGE plpgsql AS $$ BEGIN RETURN (SELECT 1 FROM nope); " +
					"END $$;\nSELECT f();",
			},
			wantErrText: `ERROR: relation "nope" does not exist (SQLSTATE 42P01)`,
			noLine:      true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db := provide(t, server)
			t.Cleanup(func() {
				if err := db.Release(context.WithoutCancel(t.Context())); err != nil {
					t.Errorf("Release: %v", err)
				}
			})

			checkRunError(t, runStatements(t, db.URL, tt.statements, tt.lines), tt.wantErr, tt.wantErrText, tt.noLine)

			s, readErr := NewCatalogReader().Read(t.Context(), db.URL)
			if readErr != nil {
				t.Fatalf("Read: %v", readErr)
			}

			if got := tableNames(s); !slices.Equal(got, tt.wantTables) && len(got)+len(tt.wantTables) > 0 {
				t.Errorf("tables = %v, want %v", got, tt.wantTables)
			}
		})
	}
}

// checkRunError は、err が wantErr を包み、wantText を含むことを確かめる。どちらも無ければ err も nil。
// noLine なら、誤りに行が付いていないことも確かめる。
func checkRunError(t *testing.T, err, wantErr error, wantText string, noLine bool) {
	t.Helper()

	text := ""
	if err != nil {
		text = err.Error()
	}

	switch {
	case wantErr == nil && wantText == "" && err != nil:
		t.Fatalf("err = %v, want nil", err)
	case wantErr != nil && !errors.Is(err, wantErr):
		t.Fatalf("err = %v, want %v", err, wantErr)
	case !strings.Contains(text, wantText):
		t.Errorf("err = %q, want one containing %q", text, wantText)
	case noLine && strings.Contains(text, "line "):
		t.Errorf("err = %q, want no line", text)
	}
}

// runTimeout は、runStatements が 1 つの版を流すのを待つ時間の上限。
const runTimeout = 20 * time.Second

// runStatements は、usecase と同じく 1 本の接続で statements を順に流し、最初の誤りか、閉じるときの誤りを返す。
// lines は文が始まるファイルの中の行で、無ければどの文も 1 行目から。
func runStatements(t *testing.T, url domain.DatabaseURL, statements []string, lines []int) error {
	t.Helper()

	// 止まったまま返らない文があっても、テストが止まらないよう時間を区切る。
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()

	session, err := NewMigrationRunner().Connect(ctx, url)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	var execErr error

	for i, sql := range statements {
		line := 1
		if lines != nil {
			line = lines[i]
		}

		if execErr = session.Exec(ctx, sql, line); execErr != nil {
			break
		}
	}

	closeErr := session.Close(context.WithoutCancel(ctx))

	if execErr != nil {
		return execErr
	}

	return closeErr
}
