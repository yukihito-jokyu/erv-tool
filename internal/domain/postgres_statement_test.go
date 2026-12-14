package domain_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestSplitPostgresSQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		sql       string
		want      []string
		wantLines []int
	}{
		{
			name:      "; で分け、文の後ろの改行は前の文に付ける",
			sql:       "CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n",
			want:      []string{"CREATE TABLE a (id int);\n", "CREATE TABLE b (id int);\n"},
			wantLines: []int{1, 2},
		},
		{
			name:      "文の前のコメントと空行は、前の文に付ける。最初の文は、ファイルの先頭から",
			sql:       "-- 説明\n\nSELECT 1;\n\n-- b を作る\nSELECT 2;",
			want:      []string{"-- 説明\n\nSELECT 1;\n\n-- b を作る\n", "SELECT 2;"},
			wantLines: []int{1, 6},
		},
		{
			name: "$$ の中の ; では分けない",
			sql: "CREATE FUNCTION f() RETURNS int LANGUAGE plpgsql AS $$\nBEGIN\n  RETURN 1;\nEND;\n$$;\n" +
				"SELECT 1;",
			want: []string{
				"CREATE FUNCTION f() RETURNS int LANGUAGE plpgsql AS $$\nBEGIN\n  RETURN 1;\nEND;\n$$;\n",
				"SELECT 1;",
			},
			wantLines: []int{1, 6},
		},
		{
			name:      "$tag$ の中の $$ と ; では分けない",
			sql:       "DO $body$ BEGIN PERFORM $$;$$; END $body$;SELECT 1;",
			want:      []string{"DO $body$ BEGIN PERFORM $$;$$; END $body$;", "SELECT 1;"},
			wantLines: []int{1, 1},
		},
		{
			name:      "名前の中の $ はドル引用符の始まりにしない",
			sql:       "SELECT a$b$c;SELECT 1;",
			want:      []string{"SELECT a$b$c;", "SELECT 1;"},
			wantLines: []int{1, 1},
		},
		{
			name:      "文字列と引用符で囲んだ名前の中の ; では分けない",
			sql:       "SELECT 'a;''b', \"c;\"\"d\";SELECT 1;",
			want:      []string{"SELECT 'a;''b', \"c;\"\"d\";", "SELECT 1;"},
			wantLines: []int{1, 1},
		},
		{
			name:      "E'…' の中の \\' では文字列を閉じない",
			sql:       "SELECT E'a\\';b';SELECT 1;",
			want:      []string{"SELECT E'a\\';b';", "SELECT 1;"},
			wantLines: []int{1, 1},
		},
		{
			name:      "'…' の中の \\ は文字のまま",
			sql:       "SELECT 'a\\';SELECT 1;",
			want:      []string{"SELECT 'a\\';", "SELECT 1;"},
			wantLines: []int{1, 1},
		},
		{
			name:      "コメントの中の ; では分けない。/* */ は入れ子にできる",
			sql:       "SELECT 1 -- a;b\n; /* c; /* d; */ e; */ SELECT 2;",
			want:      []string{"SELECT 1 -- a;b\n; /* c; /* d; */ e; */ ", "SELECT 2;"},
			wantLines: []int{1, 2},
		},
		{
			name: "括弧の中の ; では分けない（CREATE RULE の複数の動き）",
			sql:  "CREATE RULE r AS ON INSERT TO a DO ALSO (INSERT INTO b VALUES (1); DELETE FROM c);\nSELECT 1;",
			want: []string{
				"CREATE RULE r AS ON INSERT TO a DO ALSO (INSERT INTO b VALUES (1); DELETE FROM c);\n",
				"SELECT 1;",
			},
			wantLines: []int{1, 2},
		},
		{
			name: "BEGIN ATOMIC から END の間の ; では分けない。中の CASE … END の END では閉じない",
			sql: "CREATE FUNCTION f(a int) RETURNS int LANGUAGE sql\nBEGIN ATOMIC\n" +
				"  SELECT CASE WHEN a > 0 THEN 1 ELSE 0 END;\n  SELECT 2;\nEND;\nSELECT 3;",
			want: []string{
				"CREATE FUNCTION f(a int) RETURNS int LANGUAGE sql\nBEGIN ATOMIC\n" +
					"  SELECT CASE WHEN a > 0 THEN 1 ELSE 0 END;\n  SELECT 2;\nEND;\n",
				"SELECT 3;",
			},
			wantLines: []int{1, 6},
		},
		{
			name: "BEGIN ATOMIC の中の . の後ろの end と case は、END と CASE として数えない",
			sql: "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC\n" +
				"  SELECT t.end, t . end, t.case FROM t;\nEND;\nSELECT 2;",
			want: []string{
				"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC\n" +
					"  SELECT t.end, t . end, t.case FROM t;\nEND;\n",
				"SELECT 2;",
			},
			wantLines: []int{1, 4},
		},
		{
			name: "BEGIN ATOMIC の中の引用した \"end\" は、END として数えない",
			sql: "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC\n" +
				"  SELECT \"end\" FROM t;\nEND;\nSELECT 2;",
			want: []string{
				"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC\n  SELECT \"end\" FROM t;\nEND;\n",
				"SELECT 2;",
			},
			wantLines: []int{1, 4},
		},
		{
			name: "BEGIN ATOMIC の中の AS の後ろの end と case は、別名なので本体を閉じる END として数えない",
			sql: "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1 AS end; END;\n" +
				"CREATE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT 1 AS case; SELECT 2 AS END FROM t; END;\n" +
				"SELECT 3;",
			want: []string{
				"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1 AS end; END;\n",
				"CREATE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT 1 AS case; SELECT 2 AS END FROM t; END;\n",
				"SELECT 3;",
			},
			wantLines: []int{1, 2, 3},
		},
		{
			name: "BEGIN ATOMIC の中の AS の無い別名の end と case は、本体を閉じる END として数えない",
			sql: "CREATE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC\n" +
				"  SELECT a end FROM t;\n  SELECT a case FROM t;\n" +
				"  SELECT CASE WHEN a > 0 THEN a END end FROM t;\nEND;\nSELECT 2;",
			want: []string{
				"CREATE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC\n" +
					"  SELECT a end FROM t;\n  SELECT a case FROM t;\n" +
					"  SELECT CASE WHEN a > 0 THEN a END end FROM t;\nEND;\n",
				"SELECT 2;",
			},
			wantLines: []int{1, 6},
		},
		{
			name: "BEGIN ATOMIC の本体は、文の後ろの END（間にコメントがあってもよい）か、空の本体の END で閉じる",
			sql: "CREATE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT 1; /* c */ END;\n" +
				"CREATE PROCEDURE q() LANGUAGE sql BEGIN ATOMIC END;\nSELECT 2;",
			want: []string{
				"CREATE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT 1; /* c */ END;\n",
				"CREATE PROCEDURE q() LANGUAGE sql BEGIN ATOMIC END;\n",
				"SELECT 2;",
			},
			wantLines: []int{1, 2, 3},
		},
		{
			name: "CREATE OR REPLACE FUNCTION と CREATE OR REPLACE PROCEDURE の BEGIN ATOMIC も本体の始まり",
			sql: "CREATE OR REPLACE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END;\n" +
				"CREATE OR REPLACE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT 1; SELECT 2; END;\nSELECT 3;",
			want: []string{
				"CREATE OR REPLACE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END;\n",
				"CREATE OR REPLACE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT 1; SELECT 2; END;\n",
				"SELECT 3;",
			},
			wantLines: []int{1, 2, 3},
		},
		{
			name: "関数と手続きの定義でない文の begin atomic（表 begin の別名 atomic、列 begin の型 atomic）は、本体の始まりと見なさない",
			sql: "CREATE TABLE begin (id int); SELECT * FROM begin atomic; " +
				"CREATE INDEX CONCURRENTLY idx_begin_id ON begin (id);\n" +
				"CREATE TYPE atomic AS (v int); CREATE TABLE t (begin atomic); " +
				"CREATE INDEX CONCURRENTLY idx_t_begin ON t (begin);\nSELECT begin atomic FROM t; SELECT 2;",
			want: []string{
				"CREATE TABLE begin (id int); ", "SELECT * FROM begin atomic; ",
				"CREATE INDEX CONCURRENTLY idx_begin_id ON begin (id);\n",
				"CREATE TYPE atomic AS (v int); ", "CREATE TABLE t (begin atomic); ",
				"CREATE INDEX CONCURRENTLY idx_t_begin ON t (begin);\n",
				"SELECT begin atomic FROM t; ", "SELECT 2;",
			},
			wantLines: []int{1, 1, 1, 2, 2, 2, 3, 3},
		},
		{
			name: "関数の定義の括弧の中の begin atomic（引数 begin の型 atomic）は、本体の始まりと見なさない",
			sql:  "CREATE FUNCTION f(begin atomic) RETURNS int LANGUAGE sql RETURN 1;\nSELECT 2;",
			want: []string{
				"CREATE FUNCTION f(begin atomic) RETURNS int LANGUAGE sql RETURN 1;\n",
				"SELECT 2;",
			},
			wantLines: []int{1, 2},
		},
		{
			name:      "トランザクションの BEGIN は、BEGIN ATOMIC として数えない",
			sql:       "BEGIN;\nCREATE TABLE a (id int);\nCOMMIT;\n",
			want:      []string{"BEGIN;\n", "CREATE TABLE a (id int);\n", "COMMIT;\n"},
			wantLines: []int{1, 2, 3},
		},
		{
			name:      "; で終わらない最後の文",
			sql:       "SELECT 1;\nSELECT 2",
			want:      []string{"SELECT 1;\n", "SELECT 2"},
			wantLines: []int{1, 2},
		},
		{
			name:      "最後の文の後ろのコメントは、最後の文に付ける",
			sql:       "SELECT 1;\n-- 終わり\n",
			want:      []string{"SELECT 1;\n-- 終わり\n"},
			wantLines: []int{1},
		},
		{
			name:      "空の sql は、空の文 1 つ",
			sql:       "",
			want:      []string{""},
			wantLines: []int{1},
		},
		{
			name:      "コメントだけの sql は、そのまま 1 つ",
			sql:       "-- 何もしない\n",
			want:      []string{"-- 何もしない\n"},
			wantLines: []int{1},
		},
		{
			name:      "中身の無い文",
			sql:       ";;",
			want:      []string{";", ";"},
			wantLines: []int{1, 1},
		},
		{
			name:      "改行は \\n・\\r\\n・\\r のどれでも数える",
			sql:       "SELECT 1;\r\nSELECT 2;\rSELECT 3;",
			want:      []string{"SELECT 1;\r\n", "SELECT 2;\r", "SELECT 3;"},
			wantLines: []int{1, 2, 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stmts := domain.SplitPostgresSQL(tt.sql)

			got := make([]string, 0, len(stmts))
			lines := make([]int, 0, len(stmts))

			for _, s := range stmts {
				got = append(got, s.SQL())
				lines = append(lines, s.Line())
			}

			if !slices.Equal(got, tt.want) || !slices.Equal(lines, tt.wantLines) {
				t.Errorf("SplitPostgresSQL(%q) = %q at %v, want %q at %v", tt.sql, got, lines, tt.want, tt.wantLines)
			}

			if joined := strings.Join(got, ""); joined != tt.sql {
				t.Errorf("joined = %q, want the input %q", joined, tt.sql)
			}
		})
	}
}

func TestSplitPostgresSQLCopyFromStdin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
		// wantCopyLines は、文ごとの CopyFromStdinLine。
		wantCopyLines []int
	}{
		{
			name: "COPY … FROM stdin の後のデータ行と \\. の行は、COPY の文に入れる",
			sql:  "CREATE TABLE c (id int, n text);\nCOPY c (id, n) FROM stdin;\n1\tone;\n2\t'two\n\\.\nSELECT 1;\n",
			want: []string{
				"CREATE TABLE c (id int, n text);\n",
				"COPY c (id, n) FROM stdin;\n1\tone;\n2\t'two\n\\.\n",
				"SELECT 1;\n",
			},
			wantCopyLines: []int{0, 2, 0},
		},
		{
			name:          "COPY … FROM STDIN だけなら、後ろの全部を COPY の文に入れる",
			sql:           "-- データ\n\ncopy c FROM STDIN WITH (FORMAT csv);\r\nSELECT 1;",
			want:          []string{"-- データ\n\ncopy c FROM STDIN WITH (FORMAT csv);\r\nSELECT 1;"},
			wantCopyLines: []int{3},
		},
		{
			name:          "\\. の行の CRLF も COPY の文に入れる",
			sql:           "COPY c FROM stdin;\r\n1\r\n\\.\r\nSELECT 1;",
			want:          []string{"COPY c FROM stdin;\r\n1\r\n\\.\r\n", "SELECT 1;"},
			wantCopyLines: []int{1, 0},
		},
		{
			name: "COPY … TO STDOUT と、ファイルからの COPY は、データを待たない",
			sql:  "COPY c TO STDOUT;\nCOPY c FROM '/tmp/stdin';\nCOPY (SELECT * FROM stdin) TO STDOUT;\n",
			want: []string{
				"COPY c TO STDOUT;\n",
				"COPY c FROM '/tmp/stdin';\n",
				"COPY (SELECT * FROM stdin) TO STDOUT;\n",
			},
			wantCopyLines: []int{0, 0, 0},
		},
		{
			name:          "COPY で始まらない文の FROM stdin は COPY にしない",
			sql:           "SELECT * FROM stdin;\nSELECT 1;",
			want:          []string{"SELECT * FROM stdin;\n", "SELECT 1;"},
			wantCopyLines: []int{0, 0},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stmts := domain.SplitPostgresSQL(tt.sql)

			got := make([]string, 0, len(stmts))
			copyLines := make([]int, 0, len(stmts))

			for _, s := range stmts {
				got = append(got, s.SQL())
				copyLines = append(copyLines, s.CopyFromStdinLine())
			}

			if !slices.Equal(got, tt.want) || !slices.Equal(copyLines, tt.wantCopyLines) {
				t.Errorf("SplitPostgresSQL(%q) = %q with COPY at %v, want %q with COPY at %v",
					tt.sql, got, copyLines, tt.want, tt.wantCopyLines)
			}
		})
	}
}

func TestSplitPostgresSQLControlsTransaction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		// want は、文ごとの ControlsTransaction。
		want []bool
	}{
		{
			name: "BEGIN と COMMIT は、トランザクションを開け閉めする文",
			sql:  "BEGIN;\nCREATE TABLE a (id int);\nCOMMIT;\n",
			want: []bool{true, false, true},
		},
		{
			name: "START TRANSACTION・ROLLBACK・END・ABORT も、小文字でも、トランザクションを開け閉めする文",
			sql:  "start transaction;\nrollback;\nBegin Work;\nend;\nabort;\n",
			want: []bool{true, true, true, true, true},
		},
		{
			name: "先頭のコメントの後の BEGIN も、トランザクションを開け閉めする文",
			sql:  "-- 見出し\n/* 説明 */\nBEGIN;\nCOMMIT;",
			want: []bool{true, true},
		},
		{
			name: "BEGIN ATOMIC … END の関数と CASE … END は、トランザクションを開け閉めしない",
			sql: "CREATE FUNCTION f(x int) RETURNS int LANGUAGE sql BEGIN ATOMIC\n" +
				"  SELECT CASE WHEN x > 0 THEN 1 ELSE 0 END AS v;\nEND;\n" +
				"SELECT CASE WHEN true THEN 1 END;\n",
			want: []bool{false, false},
		},
		{
			name: "DO の本体の BEGIN … END と、文の途中の語は、トランザクションを開け閉めしない",
			sql:  "DO $$ BEGIN PERFORM 1; END $$;\nSELECT 1 AS begin, 'commit';\nCREATE TABLE \"end\" (id int);\n",
			want: []bool{false, false, false},
		},
		{
			name: "ROLLBACK TO と SAVEPOINT・RELEASE は、トランザクションを閉じない",
			sql: "SAVEPOINT sp;\nROLLBACK TO sp;\nROLLBACK TO SAVEPOINT sp;\nrollback work to sp;\n" +
				"ROLLBACK TRANSACTION TO SAVEPOINT sp;\nRELEASE SAVEPOINT sp;\n",
			want: []bool{false, false, false, false, false, false},
		},
		{
			name: "ROLLBACK WORK・ROLLBACK AND CHAIN・ROLLBACK PREPARED は、トランザクションを開け閉めする文",
			sql:  "ROLLBACK WORK;\nROLLBACK TRANSACTION;\nROLLBACK AND CHAIN;\nROLLBACK PREPARED 'x';\n",
			want: []bool{true, true, true, true},
		},
		{
			name: "PREPARE TRANSACTION はトランザクションを閉じる文。PREPARE … AS は開け閉めしない",
			sql:  "prepare transaction 'x';\nPREPARE q AS SELECT 1;\nPREPARE transaction_q AS SELECT 1;\n",
			want: []bool{true, false, false},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stmts := domain.SplitPostgresSQL(tt.sql)

			got := make([]bool, 0, len(stmts))
			for _, s := range stmts {
				got = append(got, s.ControlsTransaction())
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("SplitPostgresSQL(%q) ControlsTransaction = %v, want %v", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementEmpty(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		// want は、文ごとの Empty。
		want []bool
	}{
		{name: "「;;」の後ろの「;」だけの文は空", sql: "SELECT 1;; SELECT 2;", want: []bool{false, true, false}},
		{name: "空白とコメントと「;」だけの文も空", sql: "SELECT 1; /* c */ ; -- d\n", want: []bool{false, true}},
		{name: "コメントだけの SQL は空", sql: "-- c\n", want: []bool{true}},
		{name: "空の SQL は空", sql: "", want: []bool{true}},
		{name: "「;」の無い最後の文は空でない", sql: "SELECT 1", want: []bool{false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []bool
			for _, s := range domain.SplitPostgresSQL(tt.sql) {
				got = append(got, s.Empty())
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("SplitPostgresSQL(%q) Empty = %v, want %v", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementVerb(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql  string
		want string
	}{
		{sql: "-- c\n insert into t values (1)", want: "INSERT"},
		{sql: "WITH x AS (SELECT 1) UPDATE t SET a = 1", want: "WITH"},
		{sql: "(SELECT 1)", want: ""},
		{sql: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			if got := domain.SplitPostgresSQL(tt.sql)[0].Verb(); got != tt.want {
				t.Errorf("Verb(%q) = %q, want %q", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementCopiesIn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql  string
		want bool
	}{
		{sql: "COPY t (a, b) FROM '/tmp/x.csv'", want: true},
		{sql: `COPY U&"t" FROM PROGRAM 'cat x'`, want: true},
		{sql: "copy s.t to '/tmp/x.csv'", want: false},
		{sql: "COPY (SELECT a FROM t) TO STDOUT", want: false},
		{sql: "INSERT INTO t SELECT * FROM u", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			if got := domain.SplitPostgresSQL(tt.sql)[0].CopiesIn(); got != tt.want {
				t.Errorf("CopiesIn(%q) = %v, want %v", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementUpdatesOnConflict(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql  string
		want bool
	}{
		{sql: "INSERT INTO t VALUES (1) ON CONFLICT (id) DO UPDATE SET v = EXCLUDED.v", want: true},
		{sql: "insert into t values (1) on conflict on constraint t_pkey do update set v = 1", want: true},
		{sql: "WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x ON CONFLICT DO NOTHING", want: false},
		{sql: "INSERT INTO t VALUES (1) ON CONFLICT DO NOTHING", want: false},
		{sql: "INSERT INTO t SELECT 'on conflict do update'", want: false},
		{sql: "UPDATE t SET v = 1", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			if got := domain.SplitPostgresSQL(tt.sql)[0].UpdatesOnConflict(); got != tt.want {
				t.Errorf("UpdatesOnConflict(%q) = %v, want %v", tt.sql, got, tt.want)
			}
		})
	}
}

const searchRecursive = "WITH RECURSIVE r(n) AS (VALUES (1) UNION ALL SELECT n+1 FROM r WHERE n < 3)" +
	" SEARCH DEPTH FIRST BY n SET ord"

func TestPostgresStatementNestsRowChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql  string
		want bool
	}{
		{sql: "WITH u AS (UPDATE t SET v = 1 RETURNING id) SELECT count(*) FROM u", want: true},
		{sql: "with d as materialized (delete from t returning *) insert into log select * from d", want: true},
		{sql: "WITH x AS (INSERT INTO t VALUES (1) RETURNING id) SELECT * FROM x", want: true},
		{sql: "WITH m AS (MERGE INTO t USING u ON true WHEN MATCHED THEN DELETE RETURNING *) SELECT 1", want: true},
		{sql: "COPY (DELETE FROM t RETURNING id) TO STDOUT", want: true},
		{sql: "WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x", want: false},
		{sql: "INSERT INTO t SELECT * FROM (SELECT 1) s", want: false},
		{sql: "INSERT INTO t VALUES ('(update')", want: false},
		{sql: "WITH u AS (update only s.t * as x set v = 1 returning id) SELECT 1", want: true},
		{sql: `WITH u AS NOT MATERIALIZED (UPDATE "T" SET v = 1 RETURNING id) SELECT 1`, want: true},
		{sql: `WITH u AS (UPDATE U&"t" SET v = 1 RETURNING id) SELECT 1`, want: true},
		{sql: `WITH u AS (UPDATE s.U&"t" AS x SET v = 1 RETURNING id) SELECT 1`, want: true},
		{sql: "INSERT INTO perms (update, delete, name) VALUES (true, false, 'a')", want: false},
		{sql: "INSERT INTO perms (insert, merge) VALUES (true, false)", want: false},
		{sql: "SELECT (update) FROM t", want: false},
		{sql: "SELECT (delete), (merge) FROM t", want: false},
		{sql: "CREATE TABLE perms (update boolean, delete boolean)", want: false},
		{
			sql:  "WITH y AS (WITH z AS (SELECT 8 AS v) INSERT INTO log SELECT v FROM z RETURNING id) SELECT * FROM y",
			want: true,
		},
		{sql: "WITH y AS (WITH z AS (SELECT 8 AS v) UPDATE t SET v = z.v FROM z RETURNING id) SELECT 1", want: true},
		{sql: "WITH y AS (WITH z AS MATERIALIZED (SELECT 1) DELETE FROM t RETURNING id) SELECT 1", want: true},
		{
			sql: "WITH y AS (WITH z AS (SELECT 5 AS v) MERGE INTO t USING z ON true WHEN MATCHED THEN DELETE)" +
				" SELECT 1",
			want: true,
		},
		{sql: "COPY (WITH z AS (SELECT 2 AS v) DELETE FROM t USING z RETURNING t.id) TO STDOUT", want: true},
		{
			sql: "WITH y AS (WITH RECURSIVE r(n) AS (SELECT 1) SEARCH DEPTH FIRST BY n SET ord" +
				" INSERT INTO t SELECT n FROM r RETURNING n) SELECT 1",
			want: true,
		},
		{sql: "SELECT * FROM (WITH z AS (SELECT 1) SELECT 1 insert FROM z) q", want: false},
		{sql: "SELECT (WITH z AS (SELECT 1) SELECT (1) update FROM z)", want: false},
		{sql: "WITH y AS (WITH z AS (SELECT 1) UPDATE ONLY (t) SET v = 1 RETURNING t.id) SELECT 1", want: true},
		{sql: "COPY (WITH z AS (SELECT 1) UPDATE ONLY (s.t) AS x SET v = 1 RETURNING x.id) TO STDOUT", want: true},
		{sql: `WITH y AS (WITH z AS (SELECT 1) UPDATE t AS U&"\0061" SET v = 1 RETURNING a.id) SELECT 1`, want: true},
		{
			sql:  `COPY (WITH z AS (SELECT 1) UPDATE t U&"!0061" UESCAPE '!' SET v = 1 RETURNING a.id) TO STDOUT`,
			want: true,
		},
		{sql: `WITH u AS (UPDATE t * U&"a" SET v = 1 RETURNING id) SELECT 1`, want: true},
		{sql: "CREATE TABLE p (update int, set int)", want: false},
		{sql: "SELECT (" + searchRecursive + " SELECT n delete FROM r ORDER BY n LIMIT 1)", want: false},
		{sql: "COPY (" + searchRecursive + " SELECT n delete FROM r) TO STDOUT", want: false},
		{sql: "COPY (" + searchRecursive + " DELETE FROM t USING r RETURNING t.n) TO STDOUT", want: true},
		{sql: "SELECT array_agg(update ORDER BY id) FROM t", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			if got := domain.SplitPostgresSQL(tt.sql)[0].NestsRowChange(); got != tt.want {
				t.Errorf("NestsRowChange(%q) = %v, want %v", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementAnalyzesRowChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql  string
		want bool
	}{
		{sql: "EXPLAIN ANALYZE INSERT INTO t VALUES (1)", want: true},
		{sql: "explain analyse verbose update t set v = 1", want: true}, //nolint:misspell // PostgreSQL の英国式の綴り
		{sql: "EXPLAIN VERBOSE ANALYZE DELETE FROM t", want: true},
		{sql: "EXPLAIN (ANALYZE, COSTS OFF) DELETE FROM t", want: true},
		{sql: "EXPLAIN (COSTS OFF, ANALYZE true) MERGE INTO t USING u ON true WHEN MATCHED THEN DELETE", want: true},
		{sql: "EXPLAIN ANALYZE WITH d AS (DELETE FROM t RETURNING *) SELECT 1", want: true},
		{sql: "EXPLAIN ANALYZE EXECUTE q", want: true},
		{sql: "EXPLAIN ANALYZE " + searchRecursive + " SELECT n delete FROM r", want: false},
		{sql: "EXPLAIN INSERT INTO t VALUES (1)", want: false},
		{sql: "EXPLAIN (ANALYZE false) INSERT INTO t VALUES (1)", want: false},
		{sql: "EXPLAIN (ANALYZE off, COSTS OFF) DELETE FROM t", want: false},
		{sql: "EXPLAIN (ANALYZE 'false') INSERT INTO t VALUES (1)", want: false},
		{sql: "EXPLAIN (ANALYZE 'Off') INSERT INTO t VALUES (1)", want: false},
		{sql: `EXPLAIN (ANALYZE "false") INSERT INTO t VALUES (1)`, want: false},
		{sql: "EXPLAIN (ANALYZE 'true') INSERT INTO t VALUES (1)", want: true},
		{sql: "EXPLAIN (ANALYZE 'on') INSERT INTO t VALUES (1)", want: true},
		{sql: `EXPLAIN ("analyze") INSERT INTO t VALUES (1)`, want: true},
		{
			sql:  `EXPLAIN (U&"analyse") INSERT INTO t VALUES (1)`, //nolint:misspell // PostgreSQL は英国式の綴りも受け付ける
			want: true,
		},
		{sql: `EXPLAIN ("analyze" false) INSERT INTO t VALUES (1)`, want: false},
		{sql: `EXPLAIN ("analyze" $$false$$) INSERT INTO t VALUES (1)`, want: false},
		{sql: `EXPLAIN (ANALYZE E'o\x66f') INSERT INTO t VALUES (1)`, want: false},
		{sql: `EXPLAIN (ANALYZE $q$on$q$) INSERT INTO t VALUES (1)`, want: true},
		{sql: "EXPLAIN (U&\"an!0061lyze\" UESCAPE '!'\n'', timing off) INSERT INTO log VALUES (1)", want: true},
		{sql: "EXPLAIN (ANALYZE, U&\"c!006Fsts\" UESCAPE '!'\n'' off) INSERT INTO t VALUES (1)", want: true},
		{sql: "EXPLAIN (U&\"c!006Fsts\" UESCAPE '!'\n'' off, ANALYZE off) INSERT INTO t VALUES (1)", want: false},
		{sql: "EXPLAIN ANALYZE SELECT * FROM t", want: false},
		{sql: "EXPLAIN ANALYZE WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x", want: true},
		{sql: "EXPLAIN (ANALYZE) WITH x AS (SELECT 1) UPDATE ONLY (t) SET v = 1", want: true},
		{sql: "EXPLAIN ANALYZE WITH x AS (SELECT 1) SELECT * FROM x", want: false},
		{sql: "INSERT INTO t VALUES (1)", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			if got := domain.SplitPostgresSQL(tt.sql)[0].AnalyzesRowChange(); got != tt.want {
				t.Errorf("AnalyzesRowChange(%q) = %v, want %v", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementFiresEventTriggers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql            string
		fires          bool
		changesEvtT    bool
		callsFunctions bool
	}{
		{sql: "DROP TABLE s1.zz", fires: true},
		{sql: "create index on t (id)", fires: true},
		{sql: "COMMENT ON TABLE t IS 'x'", fires: true},
		{sql: "GRANT SELECT ON t TO r", fires: true},
		{sql: "REFRESH MATERIALIZED VIEW mv", fires: true, callsFunctions: true},
		{sql: "SELECT * INTO t2 FROM t", fires: true, callsFunctions: true},
		{sql: "EXPLAIN ANALYZE CREATE TABLE c AS SELECT 1", fires: true, callsFunctions: true},
		{sql: "CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION f()", fires: true, changesEvtT: true},
		{sql: "alter event trigger et disable", fires: true, changesEvtT: true},
		{sql: "DROP EVENT TRIGGER IF EXISTS et", fires: true, changesEvtT: true},
		{sql: "INSERT INTO t VALUES (1)", fires: false},
		{sql: "SELECT * FROM t", fires: false, callsFunctions: true},
		{sql: "TRUNCATE t", fires: false},
		{sql: "DROP TRIGGER tr ON t", fires: true},
		{sql: "SELECT * INTO t3 FROM f()", fires: true, callsFunctions: true},
		{sql: "WITH x AS (SELECT 1) SELECT * INTO t4 FROM x", fires: true, callsFunctions: true},
		{sql: "CREATE TABLE x AS SELECT mk()", fires: true, callsFunctions: true},
		{sql: "create temp table x on commit drop as select 1", fires: true, callsFunctions: true},
		{sql: "CREATE TABLE x AS EXECUTE q", fires: true, callsFunctions: true},
		{sql: "CREATE MATERIALIZED VIEW m AS SELECT mk()", fires: true, callsFunctions: true},
		{sql: "CREATE VIEW v AS SELECT mk()", fires: true},
		{sql: "CREATE TABLE g (a int GENERATED ALWAYS AS (1) STORED)", fires: true},
		{sql: "select mk()", callsFunctions: true},
		{sql: "(SELECT mk())", callsFunctions: true},
		{sql: "WITH x AS (SELECT mk()) SELECT * FROM x", callsFunctions: true},
		{sql: "WITH d AS (SELECT mk()) INSERT INTO t SELECT * FROM d", callsFunctions: true},
		{sql: "WITH x (a) AS (SELECT 1), y AS (SELECT 2) UPDATE t SET id = 1"},
		{sql: "WITH insert AS (SELECT mk()) SELECT * FROM insert", callsFunctions: true},
		{sql: "VALUES (mk())", callsFunctions: true},
		{sql: "TABLE v", callsFunctions: true},
		{sql: "CALL p()", callsFunctions: true},
		{sql: "EXECUTE q", callsFunctions: true},
		{sql: "DO $$ BEGIN END $$", callsFunctions: true},
		{sql: "EXPLAIN SELECT mk()", callsFunctions: true},
		{sql: "COPY (SELECT mk()) TO STDOUT", callsFunctions: true},
		{sql: "COPY public.t FROM PROGRAM 'seq 1 5'"},
		{sql: "FETCH c", callsFunctions: true},
		{sql: "ALTER TABLE s1.q ADD COLUMN c int DEFAULT mk()", fires: true, callsFunctions: true},
		{sql: "alter table q add column c int default last()", fires: true, callsFunctions: true},
		{sql: "ALTER TABLE q ALTER COLUMN c TYPE int USING s.f(c)", fires: true, callsFunctions: true},
		{sql: `ALTER TABLE q ADD CONSTRAINT k CHECK ("f"(id) > 0)`, fires: true, callsFunctions: true},
		{sql: "ALTER DOMAIN d ADD CONSTRAINT k CHECK (VALUE > set(1))", fires: true, callsFunctions: true},
		{sql: "CREATE INDEX i ON q (lower(c))", fires: true, callsFunctions: true},
		{sql: "CREATE TABLE p1 PARTITION OF p FOR VALUES FROM (mk()) TO (10)", fires: true, callsFunctions: true},
		{sql: "ALTER TABLE q ALTER COLUMN c TYPE varchar(20), ALTER COLUMN d TYPE numeric(5, 2)", fires: true},
		{sql: "ALTER TABLE q ALTER COLUMN c TYPE timestamptz(3) USING c::timestamptz(3)", fires: true},
		{sql: "ALTER TABLE q ADD CONSTRAINT k PRIMARY KEY (id) INCLUDE (c)", fires: true},
		{sql: "ALTER TABLE q ADD CONSTRAINT k FOREIGN KEY (id) REFERENCES s.p(id) ON DELETE CASCADE", fires: true},
		{sql: "ALTER TABLE q SET (fillfactor = 70)", fires: true},
		{sql: "ALTER FUNCTION f(int) OWNER TO x", fires: true},
		{sql: "CREATE INDEX i ON ONLY q USING btree (c) INCLUDE (d)", fires: true},
		{sql: "ALTER TABLE q ADD CONSTRAINT k EXCLUDE USING gist (c WITH &&)", fires: true, callsFunctions: true},
		{sql: "ALTER TABLE q ALTER COLUMN c TYPE int USING btree(c)", fires: true, callsFunctions: true},
		{sql: "CREATE TABLE x (c int DEFAULT mk(), CHECK (mk() > 0))", fires: true},
		{sql: "CREATE DOMAIN d AS int DEFAULT mk() CHECK (VALUE > mk())", fires: true},
		{sql: "CREATE FUNCTION f(a int DEFAULT mk()) RETURNS int LANGUAGE sql AS 'SELECT 1'", fires: true},
		{sql: "CREATE TRIGGER tr AFTER INSERT ON q FOR EACH ROW EXECUTE FUNCTION f()", fires: true},
		{sql: "INSERT INTO log SELECT mk()", callsFunctions: true},
		{sql: "insert into t values (1, now())", callsFunctions: true},
		{sql: "UPDATE t SET v = s.f(v)", callsFunctions: true},
		{sql: "DELETE FROM t WHERE id ##> 0", callsFunctions: true},
		{sql: "INSERT INTO log SELECT 1 WHERE 1 ##> 0", callsFunctions: true},
		{sql: "MERGE INTO t USING u ON t.id OPERATOR(s.===) u.id WHEN MATCHED THEN DELETE", callsFunctions: true},
		{sql: "COPY t FROM STDIN WHERE id ##> 0", callsFunctions: true},
		{sql: "COPY t FROM STDIN;\n1\t-2\tf(x)\n\\.\n"},
		{sql: "INSERT INTO t VALUES (1, 'a', NULL)"},
		{sql: "INSERT INTO t (id, v) VALUES (1, 'a')"},
		{sql: "INSERT INTO t SELECT u.*, * FROM u RETURNING *"},
		{sql: "INSERT INTO t SELECT 2 * 3", callsFunctions: true},
		{sql: "UPDATE t SET v = 1, (a, b) = (2, 3), c[1] = 4 RETURNING *"},
		{sql: "UPDATE t SET v = 1 WHERE id = 2", callsFunctions: true},
		{sql: "UPDATE t SET v = 1 FROM u, w WHERE u.id = w.id", callsFunctions: true},
		{sql: "UPDATE t SET v = 1 - 2", callsFunctions: true},
		{sql: "INSERT INTO t VALUES (1) ON CONFLICT (id) DO UPDATE SET v = EXCLUDED.v"},
		{sql: "MERGE INTO t USING u ON true WHEN MATCHED THEN UPDATE SET v = 1"},
		{sql: "WITH d AS (UPDATE t SET v = 1 RETURNING *) DELETE FROM u"},
		{sql: "DELETE FROM t WHERE set = 1", callsFunctions: true},
		{sql: "UPDATE t SET set = 1 WHERE set = 2", callsFunctions: true},
		{sql: "ALTER TABLE q ALTER COLUMN c SET DATA TYPE bool USING c = 'y'", fires: true, callsFunctions: true},
		{
			sql:   "ALTER TABLE q ALTER COLUMN c SET NOT NULL, ALTER COLUMN d TYPE bool USING d = 1",
			fires: true, callsFunctions: true,
		},
		{
			sql:            "ALTER TABLE q ALTER COLUMN c SET NOT NULL, ADD COLUMN d bool DEFAULT 1 = 1",
			fires:          true,
			callsFunctions: true,
		},
		{sql: "DELETE FROM t WHERE v LIKE 'a%'", callsFunctions: true},
		{sql: "UPDATE t SET v = 1 WHERE v NOT ILIKE 'a'", callsFunctions: true},
		{sql: "DELETE FROM t WHERE v SIMILAR TO 'a'", callsFunctions: true},
		{sql: "DELETE FROM t WHERE id IN (1, 2)", callsFunctions: true},
		{sql: "DELETE FROM t WHERE id NOT IN (SELECT id FROM u)", callsFunctions: true},
		{sql: "DELETE FROM t WHERE id BETWEEN 1 AND 2", callsFunctions: true},
		{sql: "DELETE FROM t WHERE id IS NOT DISTINCT FROM 1", callsFunctions: true},
		{sql: "INSERT INTO t VALUES (NULLIF(1, 2))", callsFunctions: true},
		{sql: "INSERT INTO t VALUES (CASE 1 WHEN 1 THEN 2 END)", callsFunctions: true},
		{sql: "ALTER TABLE q ADD CONSTRAINT k CHECK (c IN ('a', 'b'))", fires: true, callsFunctions: true},
		{sql: "INSERT INTO t VALUES (CASE WHEN true THEN 1 END)"},
		{sql: "INSERT INTO t VALUES (position('a' in 'b'), substring('a' similar 'b' escape '#'))"},
		{sql: "INSERT INTO t SELECT DISTINCT * FROM u"},
		{sql: "ALTER TABLE p ATTACH PARTITION p1 FOR VALUES IN (1)", fires: true},
		{sql: "ALTER DEFAULT PRIVILEGES IN SCHEMA s GRANT SELECT ON TABLES TO r", fires: true},
		{sql: "ALTER TABLE s1.q ADD CONSTRAINT k CHECK (id ##> 0)", fires: true, callsFunctions: true},
		{sql: "CREATE INDEX i ON q (c) WHERE c ##> 0", fires: true, callsFunctions: true},
		{sql: "BEGIN"},
		{sql: "SET search_path TO s1"},
		{sql: "LOCK TABLE t"},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			st := domain.SplitPostgresSQL(tt.sql)[0]
			if got := st.FiresEventTriggers(); got != tt.fires {
				t.Errorf("FiresEventTriggers(%q) = %v, want %v", tt.sql, got, tt.fires)
			}

			if got := st.ChangesEventTriggers(); got != tt.changesEvtT {
				t.Errorf("ChangesEventTriggers(%q) = %v, want %v", tt.sql, got, tt.changesEvtT)
			}

			if got := st.CallsFunctions(); got != tt.callsFunctions {
				t.Errorf("CallsFunctions(%q) = %v, want %v", tt.sql, got, tt.callsFunctions)
			}
		})
	}
}

func TestPostgresStatementSetsTransaction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql  string
		want bool
	}{
		{sql: "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE", want: true},
		{sql: "set local transaction read write", want: true},
		{sql: "SET SESSION TRANSACTION DEFERRABLE", want: true},
		{sql: "SET transaction_isolation = 'serializable'", want: true},
		{sql: "SET TRANSACTION SNAPSHOT '00000003-0000001B-1'", want: true},
		{sql: "SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL SERIALIZABLE", want: false},
		{sql: "SET default_transaction_isolation = 'serializable'", want: false},
		{sql: "SET LOCAL lock_timeout = '1s'", want: false},
		{sql: `SET "transaction_isolation" = 'serializable'`, want: true},
		{sql: "BEGIN ISOLATION LEVEL SERIALIZABLE", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			if got := domain.SplitPostgresSQL(tt.sql)[0].SetsTransaction(); got != tt.want {
				t.Errorf("SetsTransaction(%q) = %v, want %v", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementNameChange(t *testing.T) {
	t.Parallel()

	all := domain.PostgresNameChange{All: true}
	// names の「<スキーマ>.<名前>」は、スキーマの分かる名前。
	names := func(n ...string) domain.PostgresNameChange {
		c := domain.PostgresNameChange{Names: []domain.PostgresRelation{}}

		for _, s := range n {
			schema, name, ok := strings.Cut(s, ".")
			if !ok {
				schema, name = "", s
			}

			c.Names = append(c.Names, domain.PostgresRelation{Schema: schema, Name: name})
		}

		return c
	}
	unqualified := func(c domain.PostgresNameChange) domain.PostgresNameChange {
		c.Unqualified = true

		return c
	}

	tests := []struct {
		sql       string
		want      domain.PostgresNameChange
		wantAtEnd domain.PostgresNameChange
	}{
		{sql: "SET search_path TO s1", want: all},
		{sql: "set local search_path = s1", want: all, wantAtEnd: all},
		{sql: `SET "search_path" TO s1`, want: all},
		{sql: "SET SESSION SCHEMA 's1'", want: all},
		{sql: "SET LOCAL ROLE r", want: all, wantAtEnd: all},
		{sql: "SET SESSION AUTHORIZATION r", want: all},
		{sql: "SET LOCAL SESSION AUTHORIZATION r", want: all, wantAtEnd: all},
		{sql: "SET statement_timeout = 0", want: names()},
		{sql: "SET LOCAL lock_timeout = '5s'", want: names(), wantAtEnd: names()},
		{sql: "SET SESSION statement_timeout TO 0", want: names()},
		{sql: "SET TIME ZONE 'UTC'", want: names()},
		{sql: "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE", want: names()},
		{sql: "SET CONSTRAINTS ALL DEFERRED", want: names()},
		{sql: "SET myapp.search_path = 1", want: names()},
		{sql: "SET", want: all},
		{sql: "RESET search_path", want: all},
		{sql: "RESET ALL", want: all},
		{sql: "RESET ROLE", want: all},
		{sql: "RESET SESSION AUTHORIZATION", want: all},
		{sql: "RESET statement_timeout", want: names()},
		{sql: "DISCARD ALL", want: all},
		{sql: "IMPORT FOREIGN SCHEMA s FROM SERVER f INTO public", want: all},
		{sql: "DO $$ BEGIN SET search_path TO s1; END $$", want: all, wantAtEnd: all},
		{sql: "CALL p()", want: all, wantAtEnd: all},
		{sql: "SELECT pg_catalog.set_config('search_path', 's1', true)", want: all, wantAtEnd: all},
		{sql: `SELECT "set_config"('search_path', 's1', false)`, want: all, wantAtEnd: all},
		{sql: `SELECT pg_catalog."set_config"('search_path', 's1', true)`, want: all, wantAtEnd: all},
		{sql: `SELECT U&"set\005Fconfig"('search_path', 's1', true)`, want: all, wantAtEnd: all},
		{sql: "UPDATE pg_settings SET setting = 's1' WHERE name = 'search_path'", want: all},
		{sql: `UPDATE pg_catalog."pg_settings" SET setting = 's1' WHERE name = 'search_path'`, want: all},
		{sql: "SELECT U&\"set!005Fconfig\" UESCAPE '!'\n''('search_path', 's1', false)", want: all, wantAtEnd: all},
		{sql: "UPDATE ONLY pg_catalog.pg_settings SET setting = 's1' WHERE name = 'search_path'", want: all},
		{sql: "UPDATE ONLY (pg_settings) SET setting = 's1' WHERE name = 'search_path'", want: all},
		{sql: "UPDATE U&\"pg!005Fsettings\" UESCAPE '!'\n'' SET setting = 's1' WHERE name = 'search_path'", want: all},
		{
			sql:  "WITH x AS (UPDATE pg_settings SET setting = 's1' WHERE name = 'search_path' RETURNING 1) SELECT 1",
			want: all,
		},
		{sql: "SELECT setting FROM pg_settings WHERE name = 'search_path'", want: names()},
		{sql: "SAVEPOINT U&\"s!0070\" UESCAPE '!'\n''", want: names()},
		{sql: "SELECT set_config FROM log", want: names()},
		{
			sql:  "UPDATE log SET v = (SELECT setting FROM pg_settings WHERE name = 'server_version') WHERE id = -1",
			want: names(),
		},
		{sql: "UPDATE log SET v = 'pg_settings' WHERE id = -1", want: names()},
		{sql: "EXECUTE p", want: all, wantAtEnd: all},
		{sql: "execute p(1, 'x')", want: all, wantAtEnd: all},
		{sql: "EXPLAIN ANALYZE EXECUTE p", want: all, wantAtEnd: all},
		{sql: "CREATE TRIGGER tr AFTER INSERT ON t FOR EACH ROW EXECUTE FUNCTION f()", want: names()},
		{sql: "CREATE SCHEMA s1", want: all},
		{sql: "DROP SCHEMA s1 CASCADE", want: all},
		{sql: "CREATE EXTENSION IF NOT EXISTS citext", want: all},
		{sql: "DROP OWNED BY r", want: all},
		{sql: `CREATE TABLE s."Items" (id int)`, want: names("s.Items")},
		{sql: "CREATE OR REPLACE TEMP VIEW Items_V AS SELECT 1", want: names("pg_temp.items_v")},
		{sql: "create unique index concurrently if not exists ix on t (a)", want: names("ix")},
		{sql: "CREATE INDEX ON t (a)", want: names()},
		{
			sql:       "CREATE TEMP TABLE items (id int) ON COMMIT DROP",
			want:      names("pg_temp.items"),
			wantAtEnd: unqualified(names("pg_temp.items")),
		},
		{
			sql:       "CREATE GLOBAL TEMPORARY TABLE IF NOT EXISTS Items ON COMMIT DROP AS SELECT 1",
			want:      names("pg_temp.items"),
			wantAtEnd: unqualified(names("pg_temp.items")),
		},
		{
			sql:       "CREATE TABLE pg_temp.items (id int) ON COMMIT DROP",
			want:      names("pg_temp.items"),
			wantAtEnd: unqualified(names("pg_temp.items")),
		},
		{sql: "CREATE TEMP TABLE items (id int) ON COMMIT DELETE ROWS", want: names("pg_temp.items")},
		{
			sql:  "DROP TABLE IF EXISTS public.items, s.other CASCADE",
			want: unqualified(names("public.items", "s.other")),
		},
		{sql: "DROP TABLE s1.parent", want: unqualified(names("s1.parent"))},
		{sql: "drop foreign table if exists Ft restrict", want: unqualified(names("ft"))},
		{sql: "DROP TABLE", want: all},
		{sql: "DROP VIEW v CASCADE", want: all},
		{sql: "DROP VIEW IF EXISTS public.v, w", want: names("public.v", "w")},
		{sql: "DROP INDEX ix", want: names("ix")},
		{sql: "DROP MATERIALIZED VIEW mv", want: names("mv")},
		{sql: "ALTER TABLE items RENAME TO items_old", want: names("items", "items_old")},
		{sql: "ALTER TABLE IF EXISTS ONLY items SET SCHEMA s1", want: names("items")},
		{sql: "ALTER TABLE s1.items SET SCHEMA s2", want: names("items")},
		{sql: "ALTER VIEW v RENAME TO w", want: names("v", "w")},
		{sql: "ALTER TABLE log RENAME COLUMN v TO val", want: names()},
		{sql: "ALTER TABLE log RENAME v TO val", want: names()},
		{sql: "ALTER TABLE log RENAME CONSTRAINT log_pkey TO log_pk", want: names()},
		{sql: "ALTER VIEW v RENAME COLUMN a TO b", want: names()},
		{sql: "ALTER TYPE mood RENAME VALUE 'sad' TO 'blue'", want: names()},
		{sql: "ALTER TYPE pair RENAME ATTRIBUTE a TO b", want: names()},
		{sql: `CREATE TABLE U&"T" (id int)`, want: names("T")},
		{sql: `ALTER TABLE s1.other RENAME TO U&"t"`, want: names("s1.other", "t")},
		{sql: `ALTER TABLE s1.other RENAME TO U&"!0074" UESCAPE '!'`, want: names("s1.other", "t")},
		{sql: `DROP VIEW U&"\0074", U&"a""b"`, want: names("t", `a"b`)},
		{sql: `ALTER TABLE other RENAME TO U&"\zz"`, want: all},
		{sql: "SELECT * INTO TEMP items FROM t", want: names("pg_temp.items")},
		{sql: "select 1 into temporary table Items", want: names("pg_temp.items")},
		{sql: "SELECT 1 INTO s.Items", want: names("s.items")},
		{sql: "SELECT * INTO TEMP local FROM local", want: names("pg_temp.local")},
		{sql: "SELECT * INTO local FROM t", want: names("local")},
		{sql: "SELECT * INTO global FROM t", want: names("global")},
		{sql: "SELECT * INTO LOCAL TEMP x FROM t", want: names("pg_temp.x")},
		{sql: "SELECT * INTO GLOBAL TEMPORARY TABLE x FROM t", want: names("pg_temp.x")},
		{sql: "SELECT * INTO TABLE x FROM t", want: names("x")},
		{sql: "SELECT 1 AS id INTO temp FROM items", want: names("temp")},
		{sql: "SELECT 1 AS id INTO unlogged FROM items", want: names("unlogged")},
		{sql: "SELECT 1 AS id INTO temporary WHERE true", want: names("temporary")},
		{sql: "SELECT 1 AS id INTO unlogged ORDER BY 1", want: names("unlogged")},
		{sql: "SELECT 1 AS id INTO temporary UNION SELECT 2", want: names("temporary")},
		{sql: "SELECT 1 AS id INTO temp", want: names("temp")},
		{sql: "SELECT 1 AS id INTO temp;", want: names("temp")},
		{sql: "SELECT 1 AS id INTO temp.x", want: names("temp.x")},
		{sql: "SELECT 1 AS id INTO temp x", want: names("pg_temp.x")},
		{sql: `SELECT 1 AS id INTO unlogged "From"`, want: names("From")},
		{sql: "(SELECT 1 AS x INTO a.t1)", want: names("a.t1")},
		{sql: "((SELECT * INTO TEMP items FROM t))", want: names("pg_temp.items")},
		{sql: "WITH x AS (SELECT 1) SELECT * INTO UNLOGGED y FROM x", want: names("y")},
		{sql: "WITH x AS (SELECT 10 AS id) (SELECT * INTO a.t1 FROM x)", want: names("a.t1")},
		{sql: "EXPLAIN ANALYZE WITH x AS (SELECT 20 AS id) (SELECT * INTO a.t2 FROM x)", want: names("a.t2")},
		{sql: "WITH x AS (INSERT INTO t VALUES (1) RETURNING id) SELECT * FROM x", want: names()},
		{sql: "WITH x AS (MERGE INTO t USING u ON true WHEN MATCHED THEN DELETE RETURNING 1) SELECT 1", want: names()},
		{sql: "SELECT m.into AS id INTO items FROM m", want: names("items")},
		{sql: "SELECT (m.into IS NULL) AS id INTO temp FROM m", want: names("temp")},
		{sql: "SELECT (SELECT m.into FROM m LIMIT 1) AS id INTO temporary", want: names("temporary")},
		{sql: "WITH y AS (SELECT m.into AS id FROM m) SELECT id INTO items FROM y", want: names("items")},
		{sql: "WITH x AS (SELECT 1 AS into FROM t1) SELECT * INTO a.t1 FROM x", want: names("a.t1")},
		{sql: "SELECT 1 AS into INTO temp", want: names("temp")},
		{sql: "SELECT m . into INTO x FROM m", want: names("x")},
		{sql: "SELECT (m).into INTO x FROM m", want: names("x")},
		{sql: "SELECT m.as INTO x FROM m", want: names("x")},
		{sql: "SELECT 1 AS as INTO x", want: names("x")},
		{sql: "SELECT 1. INTO x", want: names("x")},
		{sql: "SELECT m.insert INTO x FROM m", want: names("x")},
		{sql: "SELECT 1 AS merge INTO x", want: names("x")},
		{sql: "SELECT count(*) FROM moves m WHERE (m.into) > 0", want: names()},
		{sql: "SELECT count(y.into) FROM (SELECT 1 AS into) y", want: names()},
		{sql: "SELECT 1 insert INTO x", want: names("x")},
		{sql: "SELECT a insert INTO x FROM t", want: names("x")},
		{sql: "SELECT 1 merge INTO x", want: names("x")},
		{sql: "SELECT insert INTO items FROM public.m", want: names("items")},
		{sql: "SELECT a, merge INTO x FROM m", want: names("x")},
		{sql: "SELECT (1) insert INTO x", want: names("x")},
		{sql: "SELECT abs(1) insert INTO x", want: names("x")},
		{sql: "WITH y AS (SELECT 1) SELECT (1) merge INTO x", want: names("x")},
		{sql: "WITH y AS MATERIALIZED (SELECT 1) SELECT 1 insert INTO x", want: names("x")},
		{sql: "WITH y AS NOT MATERIALIZED (SELECT 1) INSERT INTO t SELECT * FROM y", want: names()},
		{
			sql:  "WITH y AS (WITH z AS (SELECT 1) INSERT INTO t SELECT * FROM z RETURNING *) SELECT * FROM y",
			want: names(),
		},
		{
			sql:  "WITH RECURSIVE r(n) AS (SELECT 1) SEARCH DEPTH FIRST BY n SET ord INSERT INTO t SELECT n FROM r",
			want: names(),
		},
		{
			sql: "WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n FROM r)" +
				" CYCLE n SET c TO 1 DEFAULT 0 USING p INSERT INTO t SELECT 1",
			want: names(),
		},
		{sql: `SELECT (SELECT a FROM json_to_record('{"a":1}') AS (a int)) insert INTO x`, want: names("x")},
		{sql: "SELECT DISTINCT ON (id) insert INTO x FROM m", want: names("x")},
		{sql: "WITH y AS (SELECT 1), z AS (SELECT 2) INSERT INTO t SELECT * FROM z", want: names()},
		{
			sql:  "WITH RECURSIVE r(n) AS (SELECT 1) SEARCH BREADTH FIRST BY n SET ord SELECT 1 insert INTO x",
			want: names("x"),
		},
		{sql: searchRecursive + " SELECT 1 merge INTO y FROM r", want: names("y")},
		{sql: searchRecursive + ", b AS (SELECT 1) SELECT 1 insert INTO w FROM b", want: names("w")},
		{sql: searchRecursive + " CYCLE n SET c USING p INSERT INTO t SELECT n FROM r", want: names()},
		{
			sql: "WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n FROM r) CYCLE n SET c TO 1 DEFAULT 0 USING p" +
				" SELECT 1 insert INTO z",
			want: names("z"),
		},
		{
			sql: "WITH RECURSIVE r(n) AS (SELECT 1) SEARCH DEPTH FIRST BY n SET U&\"\\006Frd\" INSERT INTO t" +
				" SELECT n FROM r",
			want: names(),
		},
		{
			sql: "WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n FROM r) CYCLE n SET c" +
				" USING U&\"!0070ath\" UESCAPE '!' INSERT INTO t SELECT 1",
			want: names(),
		},
		{
			sql: "SELECT (WITH RECURSIVE r(n) AS (SELECT 1) SEARCH DEPTH FIRST BY n SET ord SELECT count(*) FROM r)" +
				" insert INTO fresh",
			want: names("fresh"),
		},
		{
			sql: "WITH y AS (WITH RECURSIVE r(n) AS (SELECT 1) SEARCH DEPTH FIRST BY n SET ord" +
				" INSERT INTO t SELECT n FROM r RETURNING n) SELECT 1 insert INTO x",
			want: names("x"),
		},
		{sql: "SELECT xmlelement(name into) INTO x", want: names("x")},
		{sql: "SELECT xmlpi(NAME into) INTO x", want: names("x")},
		{sql: "SELECT xmlelement(name e, xmlattributes(1 AS into), xmlelement(name into)) INTO x", want: names("x")},
		{sql: "SELECT 1 AS id INTO fresh FROM (SELECT xmlelement(name into) AS e) q", want: names("fresh")},
		{sql: "SELECT name INTO x FROM m", want: names("x")},
		{sql: "SELECT f(name) INTO x FROM m", want: names("x")},
		{sql: "SELECT m.xmlelement(name) INTO x FROM m", want: names("x")},
		{
			sql:  "CREATE TEMP TABLE " + strings.Repeat("n", 70) + " (id int)",
			want: names("pg_temp." + strings.Repeat("n", 63)),
		},
		{sql: `CREATE TABLE "` + strings.Repeat("é", 33) + `" (id int)`, want: names(strings.Repeat("é", 31))},
		{sql: "DROP TABLE " + strings.Repeat("N", 64) + " CASCADE", want: unqualified(names(strings.Repeat("n", 63)))},
		{sql: "DROP VIEW " + strings.Repeat("V", 64), want: names(strings.Repeat("v", 63))},
		{sql: "SELECT * INTO", want: all},
		{sql: "WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x", want: names()},
		{sql: "WITH x AS (SELECT 1) MERGE INTO t USING x ON true WHEN MATCHED THEN DELETE", want: names()},
		{sql: "SELECT (SELECT 1) FROM t", want: names()},
		{sql: "EXPLAIN ANALYZE CREATE TABLE c AS SELECT 1", want: names("c")},
		{sql: "EXPLAIN (ANALYZE) SELECT 1 INTO c", want: names("c")},
		{sql: "EXPLAIN CREATE TABLE c AS SELECT 1", want: names()},
		{sql: "ALTER TABLE items ADD COLUMN v int", want: names()},
		{sql: "ALTER TABLE a.t DROP COLUMN c CASCADE", want: unqualified(names())},
		{sql: "alter table if exists t drop constraint k cascade, add column x int", want: unqualified(names())},
		{sql: "ALTER TABLE t ADD COLUMN r int REFERENCES p ON DELETE CASCADE ON UPDATE CASCADE", want: names()},
		{sql: "ALTER TABLE a.t DROP COLUMN update CASCADE", want: unqualified(names())},
		{sql: "ALTER TABLE a.t DROP delete CASCADE", want: unqualified(names())},
		{sql: `ALTER TABLE a.t DROP "update" CASCADE`, want: unqualified(names())},
		{sql: "ALTER TABLE t DROP COLUMN exists CASCADE", want: unqualified(names())},
		{sql: "ALTER TABLE t DROP attribute CASCADE", want: unqualified(names())},
		{sql: "ALTER TYPE ct DROP ATTRIBUTE b CASCADE", want: unqualified(names())},
		{sql: "ALTER TABLE t DROP CONSTRAINT IF EXISTS k CASCADE", want: unqualified(names())},
		{
			sql:  "ALTER TABLE t ADD r int REFERENCES p ON UPDATE CASCADE, DROP COLUMN c CASCADE",
			want: unqualified(names()),
		},
		{sql: "ALTER TABLE public.other ADD COLUMN cascade int", want: names()},
		{sql: `ALTER TABLE public.other ADD COLUMN "cascade" int`, want: names()},
		{sql: "ALTER TABLE t DROP COLUMN cascade", want: names()},
		{sql: "ALTER TABLE t DROP COLUMN IF EXISTS cascade RESTRICT", want: names()},
		{sql: "ALTER TABLE t DROP COLUMN a, ADD COLUMN cascade int", want: names()},
		{sql: "ALTER TYPE ct DROP ATTRIBUTE cascade, ADD ATTRIBUTE c int", want: names()},
		{sql: "ALTER TABLE t DROP COLUMN cascade CASCADE", want: unqualified(names())},
		{sql: "ALTER TABLE t RENAME TO cascade", want: names("t", "cascade")},
		{sql: "ALTER TABLE other RENAME COLUMN x TO cascade", want: names()},
		{sql: "ALTER TABLE t RENAME CONSTRAINT k TO cascade", want: names()},
		{sql: "ALTER TABLE t OWNER TO cascade", want: names()},
		{sql: "ALTER TABLE t SET SCHEMA cascade", want: names("t")},
		{sql: "ALTER TABLE t OWNER TO cascade, DROP COLUMN c CASCADE", want: unqualified(names())},
		{sql: "ALTER TYPE pair RENAME ATTRIBUTE a TO b CASCADE", want: names()},
		{sql: "ALTER TABLE public.other ADD COLUMN c cascade", want: names()},
		{sql: "ALTER TABLE public.other INHERIT cascade", want: names()},
		{sql: "ALTER TABLE t NO INHERIT cascade", want: names()},
		{sql: "ALTER TABLE t ALTER COLUMN c TYPE cascade", want: names()},
		{sql: "ALTER TYPE ct ADD ATTRIBUTE c int CASCADE", want: names()},
		{sql: "ALTER TYPE ct ALTER ATTRIBUTE c TYPE text CASCADE", want: names()},
		{sql: "ALTER TABLE t ADD COLUMN c cascade, DROP COLUMN d CASCADE", want: unqualified(names())},
		{sql: "ALTER DOMAIN d DROP CONSTRAINT k CASCADE", want: unqualified(names())},
		{sql: `ALTER TABLE t DROP COLUMN U&"x" UESCAPE '!' CASCADE`, want: unqualified(names())},
		{sql: "ALTER TABLE items SET (fillfactor = 50)", want: names()},
		{sql: "CREATE FUNCTION f() RETURNS int LANGUAGE sql AS 'SELECT 1'", want: names()},
		{sql: "DROP TRIGGER IF EXISTS tr ON t", want: names()},
		{sql: "INSERT INTO items VALUES (1)", want: names()},
		{sql: "SELECT setval('items_id_seq', 1)", want: names()},
		{sql: "COMMIT", want: names()},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			st := domain.SplitPostgresSQL(tt.sql)[0]
			if got := st.NameChange(); !sameNameChange(got, tt.want) {
				t.Errorf("NameChange(%q) = %+v, want %+v", tt.sql, got, tt.want)
			}

			if got := st.NameChangeAtTransactionEnd(); !sameNameChange(got, tt.wantAtEnd) {
				t.Errorf("NameChangeAtTransactionEnd(%q) = %+v, want %+v", tt.sql, got, tt.wantAtEnd)
			}
		})
	}
}

func TestPostgresNameChangeCovers(t *testing.T) {
	t.Parallel()

	tempItems := domain.PostgresNameChange{Names: []domain.PostgresRelation{{Schema: "pg_temp", Name: "items"}}}
	s1Items := domain.PostgresNameChange{Names: []domain.PostgresRelation{{Schema: "s1", Name: "items"}}}

	tests := []struct {
		name   string
		change domain.PostgresNameChange
		sql    string
		want   bool
	}{
		{name: "変えないものは覆わない", sql: "INSERT INTO items VALUES (1)", want: false},
		{
			name:   "All はどの対象も覆う",
			change: domain.PostgresNameChange{All: true},
			sql:    "INSERT INTO s.x VALUES (1)",
			want:   true,
		},
		{
			name: "スキーマの分からない名前は、どのスキーマの同じ名前も覆う",
			change: domain.PostgresNameChange{
				Names: []domain.PostgresRelation{{Name: "items"}},
			},
			sql:  "INSERT INTO s.Items VALUES (1)",
			want: true,
		},
		{
			name: "違う名前は覆わない",
			change: domain.PostgresNameChange{
				Names: []domain.PostgresRelation{{Name: "items"}},
			},
			sql:  "INSERT INTO log VALUES (1)",
			want: false,
		},
		{
			name:   "一時表は、スキーマを書かない対象と pg_temp の対象を覆う",
			change: tempItems, sql: "INSERT INTO items VALUES (1)", want: true,
		},
		{name: "一時表は、pg_temp の対象を覆う", change: tempItems, sql: "INSERT INTO pg_temp.items VALUES (1)", want: true},
		{
			name:   "一時表は、pg_temp_<番号> の対象も覆う",
			change: tempItems,
			sql:    "INSERT INTO pg_temp_3.items VALUES (1)",
			want:   true,
		},
		{name: "一時表は、ほかのスキーマの対象を覆わない", change: tempItems, sql: "INSERT INTO public.items VALUES (1)", want: false},
		{name: "スキーマの分かる名前は、同じスキーマの対象を覆う", change: s1Items, sql: `INSERT INTO "s1".items VALUES (1)`, want: true},
		{name: "スキーマの分かる名前は、ほかのスキーマの対象を覆わない", change: s1Items, sql: "UPDATE public.items SET id = 1", want: false},
		{
			name: "足したものも覆う",
			change: domain.PostgresNameChange{
				Names: []domain.PostgresRelation{{Name: "a"}},
			}.With(
				domain.PostgresNameChange{Names: []domain.PostgresRelation{{Name: "log"}}},
			),
			sql:  "INSERT INTO log VALUES (1)",
			want: true,
		},
		{
			name:   "Unqualified は、スキーマを書いていない対象を覆う",
			change: domain.PostgresNameChange{Unqualified: true},
			sql:    "INSERT INTO items VALUES (1)",
			want:   true,
		},
		{
			name:   "Unqualified は、スキーマを書いた対象を覆わない",
			change: domain.PostgresNameChange{Unqualified: true},
			sql:    "DELETE FROM public.items",
			want:   false,
		},
		{
			name:   "Unqualified は、pg_temp を書いた対象を覆わない",
			change: domain.PostgresNameChange{Unqualified: true},
			sql:    "UPDATE pg_temp.items SET id = 1",
			want:   false,
		},
		{
			name:   "Unqualified を足せば、スキーマを書いていない対象を覆う",
			change: s1Items.With(domain.PostgresNameChange{Unqualified: true}),
			sql:    "TRUNCATE log",
			want:   true,
		},
		{
			name: "All を足せば All",
			change: domain.PostgresNameChange{
				Names: []domain.PostgresRelation{{Name: "a"}},
			}.With(
				domain.PostgresNameChange{All: true},
			),
			sql:  "INSERT INTO log VALUES (1)",
			want: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.change.Covers(domain.SplitPostgresSQL(tt.sql)[0]); got != tt.want {
				t.Errorf("%+v.Covers(%q) = %v, want %v", tt.change, tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresNameChangeCoversOnConnection(t *testing.T) {
	t.Parallel()

	names := func(rs ...domain.PostgresRelation) domain.PostgresNameChange {
		return domain.PostgresNameChange{Names: rs}
	}
	utf8FromLatin1 := connection{server: "UTF8", client: "LATIN1"}
	latin1FromUTF8 := connection{server: "LATIN1", client: "UTF8"}
	eucJPFromUTF8 := connection{server: "EUC_JP", client: "UTF8"}

	tests := []struct {
		name   string
		conn   connection
		change domain.PostgresNameChange
		sql    string
		want   bool
	}{
		{
			name: "UTF8 の DB に LATIN1 で送る対象は、ASCII の外の文字の名前なら、どの名前の変化にも覆われうる",
			conn: utf8FromLatin1, change: names(domain.PostgresRelation{Schema: "pg_temp", Name: "Ã©"}),
			sql: `INSERT INTO "é" VALUES (1)`, want: true,
		},
		{
			name: "LATIN1 の DB に UTF8 で送る対象も、ASCII の外の文字の名前なら、どの名前の変化にも覆われうる",
			conn: latin1FromUTF8, change: names(domain.PostgresRelation{Schema: "pg_temp", Name: "é"}),
			sql: `INSERT INTO "Ã©" VALUES (1)`, want: true,
		},
		{
			name: "ロケールで小文字にする DB の、引用符の無い ASCII の外の文字の対象は、どの名前の変化にも覆われうる",
			conn: lowering("KOI8R"), change: names(domain.PostgresRelation{Name: "ã"}),
			sql: "INSERT INTO ó VALUES (1)", want: true,
		},
		{
			name: "ロケールで小文字にする DB でも、引用符で囲んだ対象は、違う名前の変化に覆われない",
			conn: lowering("KOI8R"), change: names(domain.PostgresRelation{Name: "ã"}),
			sql: `INSERT INTO "ó" VALUES (1)`, want: false,
		},
		{
			name: "文を直す接続でも、ASCII の名前の対象は、違う名前の変化に覆われない",
			conn: utf8FromLatin1, change: names(domain.PostgresRelation{Name: "é"}),
			sql: "INSERT INTO t VALUES (1)", want: false,
		},
		{
			name: "文を直す接続でも、名前の分からない対象は、ほかのスキーマの名前の変化に覆われない",
			conn: eucJPFromUTF8, change: names(domain.PostgresRelation{Schema: "pg_temp", Name: "日本"}),
			sql: `INSERT INTO public."日本" VALUES (1)`, want: false,
		},
		{
			name: "文を直す接続でも、名前の変化が無ければ覆われない",
			conn: eucJPFromUTF8, sql: `INSERT INTO "日本" VALUES (1)`, want: false,
		},
		{
			name: "スキーマの分からない対象は、どのスキーマの同じ名前の変化にも覆われる",
			conn: eucJPFromUTF8, change: names(domain.PostgresRelation{Schema: "s", Name: "t"}),
			sql: `INSERT INTO "日本".t VALUES (1)`, want: true,
		},
		{
			name: "スキーマの分からない対象も、違う名前の変化には覆われない",
			conn: eucJPFromUTF8, change: names(domain.PostgresRelation{Schema: "s", Name: "u"}),
			sql: `INSERT INTO "日本".t VALUES (1)`, want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.change.Covers(tt.conn.statement(tt.sql)); got != tt.want {
				t.Errorf("%+v.Covers(%q) on %+v = %v, want %v", tt.change, tt.sql, tt.conn, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementTargetName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql  string
		want string
	}{
		{sql: "INSERT INTO Items VALUES (1)", want: "items"},
		{sql: `UPDATE s."Order ""x""" SET a = 1`, want: `Order "x"`},
		{sql: "INSERT INTO Ä VALUES (1)", want: "Ä"},
		{sql: "INSERT INTO " + strings.Repeat("N", 64) + " VALUES (1)", want: strings.Repeat("n", 63)},
		{sql: `INSERT INTO "` + strings.Repeat("é", 32) + `" VALUES (1)`, want: strings.Repeat("é", 31)},
		{sql: `INSERT INTO "`, want: `"`},
		{sql: `INSERT INTO "ab`, want: `"ab`},
		{sql: "SELECT 1", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			if got := domain.SplitPostgresSQL(tt.sql)[0].TargetName(); got != tt.want {
				t.Errorf("TargetName(%q) = %q, want %q", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPostgresStatementTransactionStep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sql      string
		want     domain.PostgresTransactionStep
		wantName string
	}{
		{sql: "BEGIN", want: domain.PostgresTxBegin},
		{sql: "start transaction isolation level serializable", want: domain.PostgresTxBegin},
		{sql: "COMMIT", want: domain.PostgresTxCommit},
		{sql: "END WORK", want: domain.PostgresTxCommit},
		{sql: "PREPARE TRANSACTION 'x'", want: domain.PostgresTxCommit},
		{sql: "ROLLBACK", want: domain.PostgresTxRollback},
		{sql: "ROLLBACK AND CHAIN", want: domain.PostgresTxRollback},
		{sql: "abort", want: domain.PostgresTxRollback},
		{sql: "SAVEPOINT Sp1", want: domain.PostgresTxSavepoint, wantName: "sp1"},
		{sql: `SAVEPOINT "Sp1"`, want: domain.PostgresTxSavepoint, wantName: "Sp1"},
		{sql: "RELEASE SAVEPOINT sp1", want: domain.PostgresTxRelease, wantName: "sp1"},
		{sql: "RELEASE sp1", want: domain.PostgresTxRelease, wantName: "sp1"},
		{sql: "ROLLBACK TO sp1", want: domain.PostgresTxRollbackTo, wantName: "sp1"},
		{sql: "ROLLBACK WORK TO SAVEPOINT sp1", want: domain.PostgresTxRollbackTo, wantName: "sp1"},
		{sql: `ROLLBACK TRANSACTION TO "A"`, want: domain.PostgresTxRollbackTo, wantName: "A"},
		{sql: "ROLLBACK TO savepoint", want: domain.PostgresTxRollbackTo, wantName: "savepoint"},
		{sql: "ROLLBACK TO savepoint;", want: domain.PostgresTxRollbackTo, wantName: "savepoint"},
		{sql: "ROLLBACK TO SAVEPOINT savepoint", want: domain.PostgresTxRollbackTo, wantName: "savepoint"},
		{sql: "RELEASE savepoint", want: domain.PostgresTxRelease, wantName: "savepoint"},
		{sql: "RELEASE SAVEPOINT savepoint", want: domain.PostgresTxRelease, wantName: "savepoint"},
		{sql: `RELEASE SAVEPOINT U&"sp"`, want: domain.PostgresTxRelease, wantName: "sp"},
		{
			sql:      "SAVEPOINT " + strings.Repeat("s", 64),
			want:     domain.PostgresTxSavepoint,
			wantName: strings.Repeat("s", 63),
		},
		{sql: `SAVEPOINT U&"usp"`, want: domain.PostgresTxSavepoint, wantName: "usp"},
		{sql: `SAVEPOINT U&"!0055sp" UESCAPE '!'`, want: domain.PostgresTxSavepoint, wantName: "Usp"},
		{sql: `SAVEPOINT U&"a""b\\"`, want: domain.PostgresTxSavepoint, wantName: `a"b\`},
		{
			sql:      `ROLLBACK WORK TO SAVEPOINT U&"\D83D\DE00" UESCAPE '\'`,
			want:     domain.PostgresTxRollbackTo,
			wantName: "\U0001F600",
		},
		{sql: `RELEASE U&"\+01F600"`, want: domain.PostgresTxRelease, wantName: "\U0001F600"},
		{sql: `SAVEPOINT U&"!0073p" UESCAPE $$!$$`, want: domain.PostgresTxSavepoint, wantName: "sp"},
		{sql: `SAVEPOINT U&"!0073p" UESCAPE $q$!$q$`, want: domain.PostgresTxSavepoint, wantName: "sp"},
		{sql: `SAVEPOINT U&"\0073p" UESCAPE E'\\'`, want: domain.PostgresTxSavepoint, wantName: "sp"},
		{sql: `ROLLBACK TO U&"!0073p" UESCAPE e'\041'`, want: domain.PostgresTxRollbackTo, wantName: "sp"},
		{sql: `RELEASE U&"x0073p" UESCAPE E'\x78'`, want: domain.PostgresTxRelease, wantName: "sp"},
		{sql: `SAVEPOINT U&"!0073p" UESCAPE E'!'`, want: domain.PostgresTxSavepoint, wantName: "sp"},
		{sql: `SAVEPOINT U&"\zz"`, want: domain.PostgresTxSavepoint, wantName: ""},
		{sql: `ROLLBACK TO U&"!0073p" UESCAPE E'!!'`, want: domain.PostgresTxRollbackTo, wantName: ""},
		{sql: "COMMIT PREPARED 'x'", want: domain.PostgresTxNone},
		{sql: "ROLLBACK PREPARED 'x'", want: domain.PostgresTxNone},
		{sql: "PREPARE q AS SELECT 1", want: domain.PostgresTxNone},
		{sql: "DO $$ BEGIN PERFORM 1; END $$", want: domain.PostgresTxNone},
		{sql: "", want: domain.PostgresTxNone},
	}
	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			t.Parallel()

			got, name := domain.SplitPostgresSQL(tt.sql)[0].TransactionStep()
			if got != tt.want || name != tt.wantName {
				t.Errorf("TransactionStep(%q) = %v %q, want %v %q", tt.sql, got, name, tt.want, tt.wantName)
			}
		})
	}
}

func TestPostgresStatementOnConnection(t *testing.T) {
	t.Parallel()

	e31, e32 := `"`+strings.Repeat("é", 31)+`"`, `"`+strings.Repeat("é", 32)+`"`

	tests := []struct {
		name, sql            string
		conn                 connection
		wantName, wantTarget string
		wantAll              bool
	}{
		{
			name: "LATIN1 では、64 バイトの ASCII の外の名前のセーブポイントは分からない", conn: same("LATIN1"),
			sql: "SAVEPOINT " + e32,
		},
		{
			name: "LATIN1 でも、62 バイトの名前は分かる", conn: same("LATIN1"),
			sql: "ROLLBACK TO " + e31, wantName: strings.Repeat("é", 31),
		},
		{
			name: "LATIN1 でも、ASCII だけの名前は 63 バイトで切る", conn: same("LATIN1"),
			sql: "RELEASE " + strings.Repeat("s", 64), wantName: strings.Repeat("s", 63),
		},
		{
			name: "LATIN1 でも、先頭の 63 バイトが ASCII の名前は 63 バイトで切る", conn: same("LATIN1"),
			sql: `SAVEPOINT "` + strings.Repeat("s", 63) + `é"`, wantName: strings.Repeat("s", 63),
		},
		{
			name: "UTF8 では、文字を割らずに切る", conn: same("UTF8"),
			sql: "SAVEPOINT " + e32, wantName: strings.Repeat("é", 31),
		},
		{name: "SQL_ASCII でも分からない", conn: same("SQL_ASCII"), sql: "SAVEPOINT " + e32},
		{name: "文字コードが分からなければ分からない", sql: "SAVEPOINT " + e31},
		{
			name: "LATIN1 では、分からない名前の対象は読まない", conn: same("LATIN1"),
			sql: "INSERT INTO public." + e32 + " VALUES (1)",
		},
		{
			name: "LATIN1 では、分からない名前のスキーマの対象も読まない", conn: same("LATIN1"),
			sql: "DELETE FROM " + e32 + ".t",
		},
		{
			name: "LATIN1 でも、分かる名前の対象は読む", conn: same("LATIN1"),
			sql: "INSERT INTO public." + e31 + " VALUES (1)", wantTarget: "public." + e31,
		},
		{
			name: "LATIN1 では、分からない名前を作る文は、どの名前の引き方も変えうる", conn: same("LATIN1"),
			sql: "CREATE TABLE " + e32 + " (id int)", wantAll: true,
		},
		{
			name: "LATIN1 では、ASCII の外の文字の U& のセーブポイントは、短くても分からない", conn: same("LATIN1"),
			sql: `SAVEPOINT U&"\00e9"`,
		},
		{
			name: "EUC_JP では、ASCII の外の文字の U& の名前に変える文は、どの名前の引き方も変えうる", conn: same("EUC_JP"),
			sql: `ALTER TABLE t RENAME TO U&"\00e9"`, wantAll: true,
		},
		{
			name: "LATIN1 では、ASCII の外の文字の U& の名前を作る文は、どの名前の引き方も変えうる", conn: same("LATIN1"),
			sql: `CREATE TABLE U&"a\00e9" (id int)`, wantAll: true,
		},
		{
			name: "LATIN1 でも、ASCII だけの U& の名前は分かる", conn: same("LATIN1"),
			sql: `ROLLBACK TO U&"s\0061"`, wantName: "sa",
		},
		{
			name: "UTF8 では、ASCII の外の文字の U& の名前は分かる", conn: same("UTF8"),
			sql: `SAVEPOINT U&"\00e9"`, wantName: "é",
		},
		{
			name: "ロケールで小文字にする LATIN1 では、引用符の無い ASCII の外の文字の名前は、短くても分からない", conn: lowering("LATIN1"),
			sql: "ROLLBACK TO É",
		},
		{
			name: "ロケールで小文字にする LATIN1 でも、引用符で囲んだ名前は分かる", conn: lowering("LATIN1"),
			sql: `SAVEPOINT "É"`, wantName: "É",
		},
		{
			name: "ロケールで小文字にする LATIN1 でも、引用符の無い ASCII の名前は分かる", conn: lowering("LATIN1"),
			sql: "SAVEPOINT Sa", wantName: "sa",
		},
		{
			name: "ロケールで小文字にしない LATIN1 では、引用符の無い ASCII の外の文字の名前は分かる", conn: same("LATIN1"),
			sql: "SAVEPOINT É", wantName: "É",
		},
		{
			name: "ロケールで小文字にする LATIN1 でも、引用符の無い名前の対象は読む", conn: lowering("LATIN1"),
			sql: "INSERT INTO École VALUES (1)", wantTarget: "École",
		},
		{
			name: "ロケールで小文字にする LATIN1 では、引用符の無い ASCII の外の文字の名前を作る文は、どの名前の引き方も変えうる",
			conn: lowering("LATIN1"), sql: "CREATE TABLE École (id int)", wantAll: true,
		},
		{
			name: "EUC_JP に UTF8 で送ると、短い ASCII の外の文字の名前も分からない", conn: connection{server: "EUC_JP", client: "UTF8"},
			sql: `SAVEPOINT "` + strings.Repeat("é", 21) + `"`,
		},
		{
			name: "UTF8 に LATIN1 で送ると、短い ASCII の外の文字の名前も分からない", conn: connection{server: "UTF8", client: "LATIN1"},
			sql: `ROLLBACK TO "` + strings.Repeat("é", 16) + `"`,
		},
		{
			name:    "EUC_JP に UTF8 で送ると、ASCII の外の文字の名前のスキーマを変える文は、どの名前の引き方も変えうる",
			conn:    connection{server: "EUC_JP", client: "UTF8"},
			sql:     `ALTER TABLE postgres."` + strings.Repeat("é", 22) + `" SET SCHEMA s3`,
			wantAll: true,
		},
		{
			name: "EUC_JP に UTF8 で送っても、サーバーが文と同じに引く対象は読む", conn: connection{server: "EUC_JP", client: "UTF8"},
			sql: `INSERT INTO "日本" VALUES (1)`, wantTarget: `"日本"`,
		},
		{
			name: "EUC_JP に UTF8 で送っても、ASCII だけの名前は分かる", conn: connection{server: "EUC_JP", client: "UTF8"},
			sql: "RELEASE " + strings.Repeat("s", 64), wantName: strings.Repeat("s", 63),
		},
		{
			name: "UTF8 に SQL_ASCII で送ると、直さないので分かる", conn: connection{server: "UTF8", client: "SQL_ASCII"},
			sql: `SAVEPOINT "` + strings.Repeat("é", 16) + `"`, wantName: strings.Repeat("é", 16),
		},
		{
			name: "SQL_ASCII に UTF8 で送ると、直さないので短い名前は分かる", conn: connection{server: "SQL_ASCII", client: "UTF8"},
			sql: `SAVEPOINT "é"`, wantName: "é",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			st := tt.conn.statement(tt.sql)
			if _, name := st.TransactionStep(); name != tt.wantName {
				t.Errorf("TransactionStep(%q) name = %q, want %q", tt.sql, name, tt.wantName)
			}

			if got := st.Target(); got != tt.wantTarget {
				t.Errorf("Target(%q) = %q, want %q", tt.sql, got, tt.wantTarget)
			}

			if got := st.NameChange().All; got != tt.wantAll {
				t.Errorf("NameChange(%q).All = %v, want %v", tt.sql, got, tt.wantAll)
			}
		})
	}
}

func TestPostgresStatementTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		stmt string
		want string
	}{
		{name: "INSERT INTO", stmt: "INSERT INTO categories (id) VALUES (1);", want: "categories"},
		{
			name: "先頭のコメントと空白を飛ばす",
			stmt: "-- 分類\n/* a /* 入れ子 */ b */\n  insert into Categories values (1)",
			want: "Categories",
		},
		{name: "スキーマと引用符はそのまま", stmt: `UPDATE public."Order ""x""" SET a = 1`, want: `public."Order ""x"""`},
		{name: "名前と「.」の間の空白とコメントもそのまま", stmt: "UPDATE s /* c */ . t SET a = 1", want: "s /* c */ . t"},
		{name: "U&\"…\" の名前は読まない", stmt: `INSERT INTO U&"t_unicode" VALUES (1)`, want: ""},
		{name: "小文字の u&\"…\" も読まない", stmt: `insert into s.u&"d\0061t" values (1)`, want: ""},
		{name: "UPDATE ONLY", stmt: "UPDATE ONLY t SET a = 1", want: "t"},
		{name: "DELETE FROM ONLY", stmt: "DELETE FROM ONLY s.t WHERE a = 1", want: "s.t"},
		{name: "MERGE INTO", stmt: "MERGE INTO t USING u ON t.id = u.id WHEN MATCHED THEN DELETE", want: "t"},
		{name: "TRUNCATE TABLE", stmt: "TRUNCATE TABLE t RESTART IDENTITY", want: "t"},
		{name: "TRUNCATE で 2 つ以上のテーブルは読まない", stmt: "TRUNCATE a, b", want: ""},
		{name: "TRUNCATE で * の後ろにテーブルが続けば読まない", stmt: "TRUNCATE TABLE t1 *, t2", want: ""},
		{name: "TRUNCATE ONLY で 2 つ以上のテーブルは読まない", stmt: "TRUNCATE ONLY a, b", want: ""},
		{name: "TRUNCATE t * は t", stmt: "TRUNCATE t * RESTART IDENTITY", want: "t"},
		{name: "COPY … FROM", stmt: "COPY t (a, b) FROM '/tmp/x.csv' WITH (FORMAT csv)", want: "t"},
		{name: "COPY … TO は行を変えない", stmt: "COPY t TO '/tmp/x.csv'", want: ""},
		{name: "COPY (問い合わせ) は読まない", stmt: "COPY (SELECT 1) TO STDOUT", want: ""},
		{name: "WITH で始まる文は読まない", stmt: "WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x", want: ""},
		{name: "行を変えない文", stmt: "SELECT setval('s', 1)", want: ""},
		{name: "空", stmt: "", want: ""},
		{name: "名前が無い", stmt: "INSERT INTO (", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stmts := domain.SplitPostgresSQL(tt.stmt)
			if len(stmts) != 1 {
				t.Fatalf("SplitPostgresSQL(%q) = %d statements, want 1", tt.stmt, len(stmts))
			}

			if got := stmts[0].Target(); got != tt.want {
				t.Errorf("Target(%q) = %q, want %q", tt.stmt, got, tt.want)
			}
		})
	}
}

func TestSQLLineAt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		text     string
		position int
		want     int
	}{
		{name: "1 行目", text: "SELECT * FROM nope;", position: 15, want: 1},
		{name: "空行の後の 3 行目", text: "CREATE TABLE b(id int);\n\nSELECT * FROM nope;", position: 40, want: 3},
		{name: "改行の文字そのものは前の行", text: "a\nb", position: 2, want: 1},
		{name: "CRLF の改行も数える", text: "a\r\nb\r\nc", position: 7, want: 3},
		{
			name: "CR だけの改行も数える", text: "-- line 1\rCREATE TABLE a (id int);\rSELECT * FROM nope;\r",
			position: 50, want: 3,
		},
		{name: "CRLF の CR と LF は前の行", text: "a\r\nb", position: 3, want: 1},
		{name: "位置はバイトでなく文字で数える", text: "-- 日本語のコメント\nSELECT * FROM nope2;", position: 27, want: 2},
		{name: "場所が無ければ 0", text: "SELECT 1", position: 0, want: 0},
		{name: "入力の終わり（文字数 + 1）は最後の行", text: "CREATE TABLE a (id int);\nSELECT * FROM", position: 39, want: 2},
		{
			name: "改行で終わる入力の終わりは、改行の前の行", text: "CREATE TABLE a (id int);\nSELECT * FROM\r\n",
			position: 41, want: 2,
		},
		{name: "空の入力の終わりは 1 行目", text: "", position: 1, want: 1},
		{name: "入力の終わりより後ろなら 0", text: "SELECT 1", position: 10, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := domain.SQLLineAt(tt.text, tt.position); got != tt.want {
				t.Errorf("SQLLineAt(%q, %d) = %d, want %d", tt.text, tt.position, got, tt.want)
			}
		})
	}
}

func sameRelations(a, b []domain.PostgresRelation) bool {
	return len(a) == len(b) && (len(a) == 0 || slices.Equal(a, b))
}

func sameNameChange(a, b domain.PostgresNameChange) bool {
	return a.All == b.All && a.Unqualified == b.Unqualified && sameRelations(a.Names, b.Names)
}

// connection は、文を流す接続。零値は、文字コードが分からない接続。
type connection struct {
	server, client string
	lowersNonASCII bool
}

// same は、文字コードが encoding の DB に、同じ文字コードで送る接続を返す。
func same(encoding string) connection {
	return connection{server: encoding, client: encoding}
}

// lowering は、same と同じ接続で、DB のロケールが、引用符の無い名前の ASCII の外のバイトを小文字にするものを返す。
func lowering(encoding string) connection {
	return connection{server: encoding, client: encoding, lowersNonASCII: true}
}

func (c connection) statement(sql string) domain.PostgresStatement {
	return domain.SplitPostgresSQL(sql)[0].OnConnection(c.server, c.client, c.lowersNonASCII)
}
