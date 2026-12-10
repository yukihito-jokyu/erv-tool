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
