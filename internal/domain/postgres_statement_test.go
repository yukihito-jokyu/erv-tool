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
			name: "BEGIN ATOMIC から END の間の ; では分けない。中の CASE … END も数える",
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
