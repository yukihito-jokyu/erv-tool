//go:build docker

package postgres

import (
	"context"
	"errors"
	"fmt"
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
			name: "SJIS の接続で ASCII の外のバイトを書いた問い合わせも、COPY … FROM stdin をデータを待たずに誤りにする",
			statements: []string{
				"CREATE TABLE c (id int);",
				"SET client_encoding = 'SJIS';",
				"SELECT E'\x83\x5c'; COPY c FROM stdin; SELECT '; SELECT 1; --';",
			},
			lines:       []int{1, 2, 3},
			wantErr:     ErrCopyFromStdin,
			wantErrText: "line 3: ",
			wantTables:  []string{"public.c"},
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

// TestMigrationRunnerTransaction は、Flyway の 1 つの版のファイルを、erv と同じく文に分け、
// 版が自分でトランザクションを開け閉めしなければ 1 つのトランザクションで囲んで流し、流した後のスキーマと誤りを確かめる。
func TestMigrationRunnerTransaction(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	tests := []struct {
		name string
		// before は、sql の前の版として、先に流して確定させる SQL。無ければ流さない。
		before      string
		sql         string
		wantTables  []string
		wantIndexes []string
		wantErr     error
		wantErrText string
	}{
		{
			name:       "BEGIN を書いていない LOCK TABLE の版を流せる",
			sql:        "CREATE TABLE a (id int);\nLOCK TABLE a IN ACCESS EXCLUSIVE MODE;\nALTER TABLE a ADD b int;\n",
			wantTables: []string{"public.a"},
		},
		{
			name:       "BEGIN を書いていない SET LOCAL が、版の後ろの文に効く",
			sql:        "CREATE SCHEMA app;\nSET LOCAL search_path = app;\nCREATE TABLE t (id int);\n",
			wantTables: []string{"app.t"},
		},
		{
			name: "CREATE INDEX CONCURRENTLY を含む版は、取り消してから囲まずに流し直し、前の文を二重に流さない",
			sql: "CREATE TABLE a (id int);\nINSERT INTO a VALUES (1);\n" +
				"CREATE INDEX CONCURRENTLY ix_a ON a (id);\nCREATE TABLE b (id int);\n",
			wantTables:  []string{"public.a", "public.b"},
			wantIndexes: []string{"public.a.ix_a"},
		},
		{
			name:        "流し直した版で失敗したら、流し直したときの誤りを返す",
			sql:         "CREATE TABLE a (id int);\nCREATE INDEX CONCURRENTLY ix_a ON a (id);\nSELECT * FROM nope;\n",
			wantTables:  []string{"public.a"},
			wantIndexes: []string{"public.a.ix_a"},
			wantErrText: `statement 3 of 3: line 3: ERROR: relation "nope" does not exist (SQLSTATE 42P01)`,
		},
		{
			name:       "自分で BEGIN と COMMIT を書いた版を流せる",
			sql:        "BEGIN;\nCREATE TABLE a (id int);\nLOCK TABLE a;\nCOMMIT;\n",
			wantTables: []string{"public.a"},
		},
		{
			name:       "自分でトランザクションを書いた版は囲まないので、ROLLBACK は自分のトランザクションだけを取り消す",
			sql:        "CREATE TABLE a (id int);\nBEGIN;\nCREATE TABLE b (id int);\nROLLBACK;\n",
			wantTables: []string{"public.a"},
		},
		{
			name:    "BEGIN だけで COMMIT の無い版は、囲まずに流し、閉じるときに誤りにする",
			sql:     "BEGIN;\nCREATE TABLE a (id int);\n",
			wantErr: ErrTransactionLeftOpen,
		},
		{
			name: "BEGIN ATOMIC の関数を含む版も囲む",
			sql: "CREATE TABLE a (id int);\n" +
				"CREATE FUNCTION f(x int) RETURNS int LANGUAGE sql BEGIN ATOMIC\n" +
				"  SELECT CASE WHEN x > 0 THEN 1 END AS v;\nEND;\n" +
				"LOCK TABLE a;\n",
			wantTables: []string{"public.a"},
		},
		{
			name: "SAVEPOINT と ROLLBACK TO SAVEPOINT の版も囲み、ROLLBACK TO はその間だけを取り消す",
			sql: "CREATE TABLE a (id int);\nSAVEPOINT sp1;\nCREATE TABLE b (id int);\n" +
				"ROLLBACK TO SAVEPOINT sp1;\nCREATE TABLE c (id int);\n",
			wantTables: []string{"public.a", "public.c"},
		},
		{
			name:   "前の版の enum に ADD VALUE し、同じ版で新しい値を使う版は、取り消してから囲まずに流し直す",
			before: "CREATE TYPE status AS ENUM ('a');\nCREATE TABLE t (s status);\n",
			sql: "ALTER TYPE status ADD VALUE 'b';\nALTER TABLE t ALTER s SET DEFAULT 'b';\n" +
				"INSERT INTO t VALUES ('b');\nCREATE TABLE u (id int);\n",
			wantTables: []string{"public.t", "public.u"},
		},
		{
			name: "BEGIN ATOMIC の中の t.end を本体の END と見なさず、関数を 1 つの文で流す",
			sql: "CREATE TABLE t (\"end\" int);\n" +
				"CREATE FUNCTION f() RETURNS SETOF int LANGUAGE sql BEGIN ATOMIC\n  SELECT t.end FROM t;\nEND;\n" +
				"CREATE TABLE u (id int);\n",
			wantTables: []string{"public.t", "public.u"},
		},
		{
			name: "BEGIN ATOMIC の中の別名の end（AS end と AS の無い end）を本体の END と見なさず、関数を 1 つの文で流す",
			sql: "CREATE TABLE t (a int);\n" +
				"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1 AS end; END;\n" +
				"CREATE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT CASE WHEN a > 0 THEN a END end FROM t; END;\n" +
				"CREATE TABLE u (id int);\n",
			wantTables: []string{"public.t", "public.u"},
		},
		{
			name: "表 begin の別名 atomic の後ろの CREATE INDEX CONCURRENTLY を、前の文につながず流し直す",
			sql: "CREATE TABLE begin (id int); SELECT * FROM begin atomic; " +
				"CREATE INDEX CONCURRENTLY idx_begin_id ON begin (id);\n",
			wantTables:  []string{"public.begin"},
			wantIndexes: []string{"public.begin.idx_begin_id"},
		},
		{
			name: "列 begin の型 atomic の後ろの CREATE INDEX CONCURRENTLY を、前の文につながず流し直す",
			sql: "CREATE TYPE atomic AS (v int); CREATE TABLE t (begin atomic); " +
				"CREATE INDEX CONCURRENTLY idx_t_begin ON t (begin);\n",
			wantTables:  []string{"public.t"},
			wantIndexes: []string{"public.t.idx_t_begin"},
		},
		{
			name: "COMMIT を中に持つ手続きを CALL する版は、取り消してから囲まずに流し直す",
			sql: "CREATE PROCEDURE p() LANGUAGE plpgsql AS $$ BEGIN CREATE TABLE x (id int); COMMIT; END $$;\n" +
				"CALL p();\n",
			wantTables: []string{"public.x"},
		},
		{
			name:        "途中で失敗した版は、前の文も取り消され、何も残らない",
			sql:         "CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n\nSELECT * FROM nope;\n",
			wantErrText: `statement 3 of 3: line 4: ERROR: relation "nope" does not exist (SQLSTATE 42P01)`,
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

			if tt.before != "" {
				if err := runFlywayVersion(t, db.URL, tt.before); err != nil {
					t.Fatalf("before: %v", err)
				}
			}

			checkRunError(t, runFlywayVersion(t, db.URL, tt.sql), tt.wantErr, tt.wantErrText, false)

			s, readErr := NewCatalogReader().Read(t.Context(), db.URL)
			if readErr != nil {
				t.Fatalf("Read: %v", readErr)
			}

			assertNames(t, "tables", tableNames(s), tt.wantTables)
			assertNames(t, "indexes", indexNames(s), tt.wantIndexes)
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

// runFlywayVersion は、erv が Flyway の版を読んで流すのと同じく、sql を文に分け、
// 版が自分でトランザクションを開け閉めしなければ Transaction で囲み、1 本の接続で文を順に流す。
// 文が 2 つ以上あれば、誤りに何番目の文かを付ける。
func runFlywayVersion(t *testing.T, url domain.DatabaseURL, sql string) error {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()

	session, err := NewMigrationRunner().Connect(ctx, url)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	stmts := domain.SplitPostgresSQL(sql)
	run := func() error {
		for i, st := range stmts {
			if err := session.Exec(ctx, st.SQL(), st.Line()); err != nil {
				return fmt.Errorf("statement %d of %d: %w", i+1, len(stmts), err)
			}
		}

		return nil
	}

	var execErr error
	if slices.ContainsFunc(stmts, domain.PostgresStatement.ControlsTransaction) {
		execErr = run()
	} else {
		execErr = session.Transaction(ctx, run)
	}

	closeErr := session.Close(context.WithoutCancel(ctx))

	if execErr != nil {
		return execErr
	}

	return closeErr
}

// assertNames は、名前の並び got が want と同じかを確かめる。nil と空は同じとみなす。
func assertNames(t *testing.T, name string, got, want []string) {
	t.Helper()

	if !slices.Equal(got, want) && len(got)+len(want) > 0 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// indexNames は、s の索引を「<テーブル>.<索引>」の形で返す。
func indexNames(s domain.Schema) []string {
	var names []string

	for _, tb := range s.Tables() {
		for _, ix := range tb.Indexes() {
			names = append(names, tb.Name().String()+"."+ix.Name())
		}
	}

	return names
}
