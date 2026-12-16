package migrationfs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestGooseReaderRead(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		dirs  []string
		want  []string
	}{
		{name: "空のフォルダ", files: map[string]string{}, want: []string{}},
		{
			name: "版の数の順に並べ、説明を注釈の前と Up の後のコメントから取る",
			files: map[string]string{
				"00010_add_b.sql": "-- +goose Up\n-- b を足す。\nCREATE TABLE b (id int);\n" +
					"-- +goose Down\n-- b を消す。\nDROP TABLE b;\n",
				"00009_add_a.sql":     "-- a を足す。\n-- +goose Up\n-- 2行目\nCREATE TABLE a (id int);\n",
				"00011_only_down.sql": "-- +goose Up\n-- +goose Down\n-- c を消す。\nDROP TABLE c;\n",
				"00012_block.sql": "-- +goose Up\n-- +goose StatementBegin\n-- 関数を作る。\n" +
					"CREATE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;\n" +
					"-- +goose StatementEnd\n",
			},
			want: []string{
				migrationLine("00009_add_a.sql", "00009", "add_a", "a を足す。\n2行目"),
				migrationLine("00010_add_b.sql", "00010", "add_b", "b を足す。"),
				migrationLine("00011_only_down.sql", "00011", "only_down", ""),
				migrationLine("00012_block.sql", "00012", "block", "関数を作る。"),
			},
		},
		{
			name:  "先頭の BOM を除いて説明を取る",
			files: map[string]string{"1_a.sql": "\xef\xbb\xbf-- +goose Up\n-- a を足す。\nSELECT 1;\n"},
			want:  []string{migrationLine("1_a.sql", "1", "a", "a を足す。")},
		},
		{
			name: "日時の版と番号の版",
			files: map[string]string{
				"20240102030405_b.sql": "-- +goose Up\n",
				"1_a.sql":              "-- +goose Up\n",
			},
			want: []string{
				migrationLine("1_a.sql", "1", "a", ""),
				migrationLine("20240102030405_b.sql", "20240102030405", "b", ""),
			},
		},
		{
			name: "版は最初の _ の前、名前は .sql の前まで",
			files: map[string]string{
				"1_2_x.sql": "-- +goose Up\n",
				"2_.sql":    "-- +goose Up\n",
				"3_a.b.sql": "-- +goose Up\n",
			},
			want: []string{
				migrationLine("1_2_x.sql", "1", "2_x", ""),
				migrationLine("2_.sql", "2", "", ""),
				migrationLine("3_a.b.sql", "3", "a.b", ""),
			},
		},
		{
			name: "版の無い .go、_test.go、.sql でないファイル、隠しファイル、中のフォルダは読まない",
			files: map[string]string{
				"1_a.sql":          "-- +goose Up\n",
				"helpers.go":       "package migrations\n",
				"0_zero.go":        "package migrations\n",
				"main.go":          "package main\n",
				"00002_x_test.go":  "package migrations\n",
				"README.md":        "# migrations\n",
				"3_x.sql.bak":      notUTF8,
				".4_hidden.sql":    notUTF8,
				"sub/5_nested.sql": notUTF8,
			},
			dirs: []string{"6_dir.sql"},
			want: []string{migrationLine("1_a.sql", "1", "a", "")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)
			for _, d := range tt.dirs {
				if err := os.Mkdir(filepath.Join(dir, d), 0o750); err != nil {
					t.Fatal(err)
				}
			}

			ms, err := NewGooseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestGooseReaderReadStatements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{name: "Up が空", sql: "-- +goose Up\n-- +goose Down\nDROP TABLE a;\n", want: nil},
		{
			name: "行の末尾の ; で文に分け、Down は入れない",
			sql: "-- +goose Up\nCREATE TABLE a (id int);\nCREATE TABLE b (\n  id int\n);\n" +
				"-- +goose Down\nDROP TABLE b;\nDROP TABLE a;\n",
			want: []string{"CREATE TABLE a (id int);", "CREATE TABLE b (\n  id int\n);"},
		},
		{
			name: "文の前のコメントと空行は入れず、文の途中のコメントは入れる",
			sql:  "-- +goose Up\n-- 説明\n\nCREATE TABLE a (\n  -- 主キー\n  id int\n);\n",
			want: []string{"CREATE TABLE a (\n  -- 主キー\n  id int\n);"},
		},
		{
			name: "; の後ろのコメントでも文を閉じ、行の途中の ; では閉じない",
			sql:  "-- +goose Up\nSELECT 1; -- 1つ目\nSELECT ';' AS x,\n 2;\n",
			want: []string{"SELECT 1; -- 1つ目", "SELECT ';' AS x,\n 2;"},
		},
		{
			name: "StatementBegin〜StatementEnd は ; で分けず1つの文にする",
			sql: "-- +goose Up\n-- +goose StatementBegin\nCREATE FUNCTION f() RETURNS trigger AS $$\nBEGIN\n" +
				"  NEW.updated_at = now();\n  RETURN NEW;\nEND;\n$$ LANGUAGE plpgsql;\n-- +goose StatementEnd\n" +
				"CREATE TABLE a (id int);\n-- +goose Down\n-- +goose StatementBegin\nDROP FUNCTION f;\n" +
				"-- +goose StatementEnd\n",
			want: []string{
				"CREATE FUNCTION f() RETURNS trigger AS $$\nBEGIN\n  NEW.updated_at = now();\n  RETURN NEW;\nEND;\n" +
					"$$ LANGUAGE plpgsql;",
				"CREATE TABLE a (id int);",
			},
		},
		{
			name: "注釈の綴りの揺れ（大文字と小文字、-- と +goose の間の空白）を受け付ける",
			sql: "--+goose up\nSELECT 1;\n--  +goose   STATEMENTBEGIN\nSELECT 2;\n" +
				"-- +goose statementend  \n-- +goose DOWN\nSELECT 3;\n",
			want: []string{"SELECT 1;", "SELECT 2;"},
		},
		{
			name: "+goose の綴りは大文字と小文字を区別し、+GOOSE の行はただのコメントにする",
			sql:  "-- +goose Up\nSELECT 1;\n-- +GOOSE Down\nSELECT 2;\n",
			want: []string{"SELECT 1;", "SELECT 2;"},
		},
		{
			name: "NO TRANSACTION と ENVSUB は受け付け、環境変数は展開しない",
			sql: "-- +goose NO TRANSACTION\n-- +goose Up\n-- +goose ENVSUB ON\nCREATE SCHEMA ${SCHEMA};\n" +
				"-- +goose ENVSUB OFF\n",
			want: []string{"CREATE SCHEMA ${SCHEMA};"},
		},
		{
			name: "文の前の空白だけの行は文に入れても、文の前後の空白は除く",
			sql:  "-- +goose Up\n  \nSELECT 1;\n\t\n-- +goose Down\n-- Up の空白だけの行は Down の文に入れない\n  \n",
			want: []string{"SELECT 1;"},
		},
		{
			name: "改行が CRLF でも分ける",
			sql:  "-- +goose Up\r\nSELECT 1;\r\nSELECT\r\n 2;\r\n-- +goose Down\r\nSELECT 3;\r\n",
			want: []string{"SELECT 1;", "SELECT\n 2;"},
		},
		{
			name: "先頭の BOM は除く",
			sql:  "\xef\xbb\xbf-- +goose Up\nSELECT 1;\n",
			want: []string{"SELECT 1;"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"1_a.sql": tt.sql})

			ms, err := NewGooseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := ms.All()[0].Statements(); !slices.Equal(got, tt.want) {
				t.Errorf("Statements() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGooseReaderReadStatementLines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []int
	}{
		{
			name: "文が始まるファイルの中の行。文の前のコメントと空行は飛ばす",
			sql:  "-- +goose Up\nCREATE TABLE a (id int);\n\n-- b を作る\nCREATE TABLE b (\n  id int\n);\n",
			want: []int{2, 5},
		},
		{
			name: "StatementBegin の文は、その次の行から",
			sql: "-- +goose Up\n-- +goose StatementBegin\n" +
				"CREATE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;\n" +
				"-- +goose StatementEnd\nSELECT 1;\n",
			want: []int{3, 5},
		},
		{
			name: "文の前の空白だけの行は文に入るが、行は空白でない行から",
			sql:  "-- +goose Up\n  \nSELECT 1;\n",
			want: []int{3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"1_a.sql": tt.sql})

			ms, err := NewGooseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := ms.All()[0].StatementLines(); !slices.Equal(got, tt.want) {
				t.Errorf("StatementLines() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGooseReaderReadInvalid(t *testing.T) {
	t.Parallel()

	const (
		nameErr = ": migration: file name must be <version>_<name>.sql"
		sqlErr  = ": migration: invalid goose SQL migration: "
	)

	tests := []struct {
		name      string
		files     map[string]string
		wantErrs  []error
		wantLines []string
	}{
		{
			name: "形に合わない .sql",
			files: map[string]string{
				"1_a.sql":    "-- +goose Up\n",
				"create.sql": "",
				"1-x.sql":    "",
				"2_x.SQL":    "",
				"V3__x.sql":  "",
				"x_4.sql":    "",
			},
			wantErrs: []error{ErrGooseFileName},
			wantLines: []string{
				"1-x.sql" + nameErr,
				"2_x.SQL" + nameErr,
				"V3__x.sql" + nameErr,
				"create.sql" + nameErr,
				"x_4.sql" + nameErr,
			},
		},
		{
			name: "版が 0 か int64 より大きい",
			files: map[string]string{
				"0_x.sql":                   "",
				"9223372036854775808_y.sql": "",
				"9223372036854775807_z.sql": "-- +goose Up\n",
			},
			wantErrs: []error{ErrGooseVersion},
			wantLines: []string{
				"0_x.sql: migration: goose version must be between 1 and 9223372036854775807",
				"9223372036854775808_y.sql: migration: goose version must be between 1 and 9223372036854775807",
			},
		},
		{
			name: "Go で書いたマイグレーションは開かずに知らせる",
			files: map[string]string{
				"00001_a.sql":        "-- +goose Up\n",
				"00002_add_users.go": notUTF8,
				"+3_plus.go":         notUTF8,
				"4_a\nb.go":          notUTF8,
				"-5_minus.go":        notUTF8,
			},
			wantErrs: []error{ErrGoMigration},
			wantLines: []string{
				"+3_plus.go: migration: Go migrations cannot be read; erv reads only SQL migrations",
				"00002_add_users.go: migration: Go migrations cannot be read; erv reads only SQL migrations",
				`"4_a\nb.go": migration: Go migrations cannot be read; erv reads only SQL migrations`,
			},
		},
		{
			name:      "数として同じ版の重なり",
			files:     map[string]string{"00001_a.sql": "-- +goose Up\n", "1_b.sql": "-- +goose Up\n"},
			wantErrs:  []error{domain.ErrMigrationVersionDuplicate},
			wantLines: []string{"00001_a.sql, 1_b.sql: migration: version is duplicated"},
		},
		{
			name:      "UTF-8 でないファイル",
			files:     map[string]string{"1_a.sql": "-- +goose Up\n" + notUTF8},
			wantErrs:  []error{domain.ErrMigrationSQLNotUTF8},
			wantLines: []string{"1_a.sql: migration: sql must be UTF-8"},
		},
		{
			name: "注釈の誤り",
			files: map[string]string{
				"01_no_up.sql":             "CREATE TABLE a (id int);\n",
				"02_empty.sql":             "",
				"03_sql_before_up.sql":     "-- 説明\nSELECT 1;\n-- +goose Up\n",
				"04_up_twice.sql":          "-- +goose Up\n-- +goose Down\n-- +goose Up\n",
				"05_down_first.sql":        "-- +goose Down\n-- +goose Up\n",
				"06_down_twice.sql":        "-- +goose Up\n-- +goose Down\n-- +goose Down\n",
				"07_no_end.sql":            "-- +goose Up\n-- +goose StatementBegin\nSELECT 1;\n",
				"08_no_end_down.sql":       "-- +goose Up\n-- +goose StatementBegin\nSELECT 1;\n-- +goose Down\n",
				"09_nested.sql":            "-- +goose Up\n-- +goose StatementBegin\n-- +goose StatementBegin\n",
				"10_end_alone.sql":         "-- +goose Up\n-- +goose StatementEnd\n",
				"11_no_semicolon.sql":      "-- +goose Up\nSELECT 1;\nSELECT\n 2\n-- +goose Down\n",
				"12_no_semicolon.sql":      "-- +goose Up\nSELECT 1\n",
				"13_unknown.sql":           "-- +goose Up\n-- +goose Upp\n",
				"14_indented.sql":          "  -- +goose Up\n",
				"15_twice.sql":             "-- +goose Up +goose Down\n",
				"16_begin_first.sql":       "-- +goose StatementBegin\n",
				"17_comment.sql":           "-- +goose Up\n-- see +goose docs\n",
				"18_blank_comment.sql":     "-- +goose Up\n  \n-- コメントだけ\n",
				"22_blank_comment_sql.sql": "-- +goose Up\n  \n-- コメント\nSELECT 1\n",
				"19_down_no_semi.sql":      "-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT\n 2\n",
				"20_down_after_end.sql": "-- +goose Up\n-- +goose Down\n-- +goose StatementBegin\nSELECT 1;\n" +
					"-- +goose StatementEnd\nSELECT 2\n",
				"21_down_no_end.sql": "-- +goose Up\n-- +goose Down\n-- +goose StatementBegin\nSELECT 1;\n",
			},
			wantErrs: []error{ErrGooseSQL},
			wantLines: []string{
				"01_no_up.sql" + sqlErr + "line 1: SQL comes before -- +goose Up",
				"02_empty.sql" + sqlErr + "-- +goose Up is missing",
				"03_sql_before_up.sql" + sqlErr + "line 2: SQL comes before -- +goose Up",
				"04_up_twice.sql" + sqlErr + "line 3: -- +goose Up appears twice",
				"05_down_first.sql" + sqlErr + "line 1: -- +goose Down comes before -- +goose Up",
				"06_down_twice.sql" + sqlErr + "line 3: -- +goose Down appears twice",
				"07_no_end.sql" + sqlErr + "-- +goose StatementEnd is missing for line 2",
				"08_no_end_down.sql" + sqlErr + "line 4: -- +goose StatementEnd is missing for line 2",
				"09_nested.sql" + sqlErr + "line 3: -- +goose StatementEnd is missing for line 2",
				"10_end_alone.sql" + sqlErr + "line 2: -- +goose StatementEnd has no StatementBegin",
				"11_no_semicolon.sql" + sqlErr + "line 3: statement does not end with ;",
				"12_no_semicolon.sql" + sqlErr + "line 2: statement does not end with ;",
				"13_unknown.sql" + sqlErr + `line 2: unknown annotation "-- +goose Upp"`,
				"14_indented.sql" + sqlErr + `line 1: annotation "  -- +goose Up" starts with a space`,
				"15_twice.sql" + sqlErr + `line 1: annotation "-- +goose Up +goose Down" has +goose twice`,
				"16_begin_first.sql" + sqlErr + "line 1: -- +goose StatementBegin comes before -- +goose Up",
				"17_comment.sql" + sqlErr + `line 2: unknown annotation "-- see +goose docs"`,
				"18_blank_comment.sql" + sqlErr + "line 3: statement does not end with ;",
				"19_down_no_semi.sql" + sqlErr + "line 4: statement does not end with ;",
				"20_down_after_end.sql" + sqlErr + "line 6: statement does not end with ;",
				"21_down_no_end.sql" + sqlErr + "-- +goose StatementEnd is missing for line 3",
				"22_blank_comment_sql.sql" + sqlErr + "line 4: statement does not end with ;",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			_, err := NewGooseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("err = %v, want %v", err, want)
				}
			}

			got := relativeLines(t, dir, err)
			if !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}
		})
	}
}
