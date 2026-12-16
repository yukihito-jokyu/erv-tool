package migrationfs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

const lbHeader = "--liquibase formatted sql\n"

func TestLiquibaseReaderRead(t *testing.T) {
	t.Parallel()

	const dbmsChangelog = lbHeader +
		"--changeset x:1 dbms:all\nSELECT 1;\n" +
		"--changeset x:2 dbms:none\nSELECT 2;\n" +
		"--changeset x:3 DBMS:MySQL,PostgreSQL\nSELECT 3;\n" +
		// dbms の値は「,」と英数字と「!」だけを読むので、「!mysql,」になる。末尾の空の名前は除く。
		"--changeset x:4 dbms:!mysql, postgresql\nSELECT 4;\n" +
		"--changeset x:5 dbms:!postgresql\nSELECT 5;\n" +
		"--changeset x:6 dbms:mysql,mariadb\nSELECT 6;\n" +
		"--changeset x:7 dbms:all,!postgresql\nSELECT 7;\n" +
		"--changeset x:8 dbms:none,postgresql\nSELECT 8;\n" +
		"--changeset x:9 dbms:!mysql,mariadb\nSELECT 9;\n"

	const dupDbmsChangelog = lbHeader +
		"--changeset alice:1 dbms:postgresql\n--comment pg\nSELECT 1;\n" +
		"--changeset alice:1 dbms:mysql\n--comment my\nSELECT 1;\n"

	tests := []struct {
		name  string
		files map[string]string
		// dialect は Read に渡す DB の種類。空なら postgres。
		dialect domain.Dialect
		want    []string
	}{
		{name: "空のフォルダ", files: map[string]string{}, want: []string{}},
		{
			name: "パスの順とファイルの中の順に版を振り、名前を <作者>:<id> にする",
			files: map[string]string{
				"002_posts.sql": lbHeader + "--changeset bob:posts-1\n--comment posts を作る\n" +
					"CREATE TABLE posts (id int);\n" +
					"--changeset bob:posts-2\n-- posts に列を足す。\nALTER TABLE posts ADD c int;\n",
				"001_users.sql": lbHeader + "\n--changeset alice:1\n-- users を作る。\n-- 2行目\n" +
					"CREATE TABLE users (id int);\n",
			},
			want: []string{
				migrationLine("001_users.sql", "1", "alice:1", "users を作る。\n2行目"),
				migrationLine("002_posts.sql", "2", "bob:posts-1", "posts を作る"),
				migrationLine("002_posts.sql", "3", "bob:posts-2", "posts に列を足す。"),
			},
		},
		{
			name: "パスの文字列の順に並べる（a-b.sql は a/b.sql より前）",
			files: map[string]string{
				"a/b.sql":   lbHeader + "--changeset x:2\nSELECT 2;\n",
				"a-b.sql":   lbHeader + "--changeset x:1\nSELECT 1;\n",
				"a/c/d.sql": lbHeader + "--changeset x:3\nSELECT 3;\n",
			},
			want: []string{
				migrationLine("a-b.sql", "1", "x:1", ""),
				migrationLine("a/b.sql", "2", "x:2", ""),
				migrationLine("a/c/d.sql", "3", "x:3", ""),
			},
		},
		{
			name: "引用符で囲んだ作者と id、同じ作者と id でもファイルが違えば重ならない",
			files: map[string]string{
				"a.sql": lbHeader + "--changeset \"Alice Smith\":\"create users\" runOnChange:true context:dev\n" +
					"SELECT 1;\n",
				"b.sql": lbHeader + "--changeset \"Alice Smith\":\"create users\"\nSELECT 2;\n",
			},
			want: []string{
				migrationLine("a.sql", "1", "Alice Smith:create users", ""),
				migrationLine("b.sql", "2", "Alice Smith:create users", ""),
			},
		},
		{
			name: "--liquibase formatted sql で始まらない .sql は、ファイル全体を1つの版にする",
			files: map[string]string{
				"1.sql": "-- 生の SQL。\nCREATE TABLE a (id int);\n--changeset x:1\n",
				"2.SQL": "\n  \n" + lbHeader + "--changeset x:1\nSELECT 1;\n",
			},
			want: []string{
				migrationLine("1.sql", "1", "includeAll:raw", "生の SQL。"),
				migrationLine("2.SQL", "2", "x:1", ""),
			},
		},
		{
			name: "changeset の無いファイルは版を持たない。.sql でないファイル、隠しファイルは読まない",
			files: map[string]string{
				"a.sql":         lbHeader + "-- 説明だけ\nSELECT 0;\n",
				"b.sql":         lbHeader + "--changeset x:1\nSELECT 1;\n",
				"README.md":     "# changelog\n",
				"c.sql.bak":     notUTF8,
				".hidden.sql":   notUTF8,
				".git/x.sql":    notUTF8,
				"sub/README.md": "",
			},
			want: []string{migrationLine("b.sql", "1", "x:1", "")},
		},
		{
			name: "ignore:true の changeset は版にせず、重なりも確かめない",
			files: map[string]string{
				"a.sql": lbHeader + "--changeset x:1 ignore:true\nSELECT 0;\n--changeset x:1\nSELECT 1;\n" +
					"--changeset x:2 ignore:false\nSELECT 2;\n",
			},
			want: []string{migrationLine("a.sql", "1", "x:1", ""), migrationLine("a.sql", "2", "x:2", "")},
		},
		{
			name:  "dbms が postgresql に合わない changeset は版にしない",
			files: map[string]string{"a.sql": dbmsChangelog},
			want: []string{
				migrationLine("a.sql", "1", "x:1", ""),
				migrationLine("a.sql", "2", "x:3", ""),
				migrationLine("a.sql", "3", "x:4", ""),
				migrationLine("a.sql", "4", "x:7", ""),
			},
		},
		{
			name:    "dbms が mysql に合わない changeset は版にしない。mariadb は mysql に含めない",
			files:   map[string]string{"a.sql": dbmsChangelog},
			dialect: domain.DialectMySQL,
			want: []string{
				migrationLine("a.sql", "1", "x:1", ""),
				migrationLine("a.sql", "2", "x:3", ""),
				migrationLine("a.sql", "3", "x:5", ""),
				migrationLine("a.sql", "4", "x:6", ""),
				migrationLine("a.sql", "5", "x:7", ""),
			},
		},
		{
			name:  "dbms で書き分けた同じ <作者>:<id> は、流す先の DB に合うものだけで重なりを確かめる（postgres）",
			files: map[string]string{"a.sql": dupDbmsChangelog},
			want:  []string{migrationLine("a.sql", "1", "alice:1", "pg")},
		},
		{
			name:    "dbms で書き分けた同じ <作者>:<id> は、流す先の DB に合うものだけで重なりを確かめる（mysql）",
			files:   map[string]string{"a.sql": dupDbmsChangelog},
			dialect: domain.DialectMySQL,
			want:    []string{migrationLine("a.sql", "1", "alice:1", "my")},
		},
		{
			name: "先頭の BOM と \\r\\n・\\r の改行",
			files: map[string]string{
				"a.sql": "\xef\xbb\xbf--liquibase formatted sql\r\n--changeset x:1\r-- 説明\r\nSELECT 1;\r\n",
			},
			want: []string{migrationLine("a.sql", "1", "x:1", "説明")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			dialect := tt.dialect
			if dialect == "" {
				dialect = domain.DialectPostgres
			}

			ms, err := NewLiquibaseReader().Read(t.Context(), source(dir, dialect))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestLiquibaseReaderReadStatements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "「;」で分け、文字列の中の「;」とコメントは区切りにしない",
			sql: "--changeset x:1\nCREATE TABLE a (s text DEFAULT 'a;b', t text DEFAULT \"c;d\");\n" +
				"-- コメント; です\nCREATE INDEX i ON a (s); /* x; y */\n",
			want: []string{"CREATE TABLE a (s text DEFAULT 'a;b', t text DEFAULT \"c;d\")", "CREATE INDEX i ON a (s)"},
		},
		{
			name: "rollback の行と複数行の rollback は流さない",
			sql: "--changeset x:1\nCREATE TABLE a (id int);\n--rollback DROP TABLE a;\n  -- rollback DROP TABLE b;\n" +
				"/* liquibase rollback\nDROP TABLE c;\nDROP TABLE d;\n*/\nCREATE TABLE e (id int);\n",
			want: []string{"CREATE TABLE a (id int)", "CREATE TABLE e (id int)"},
		},
		{
			name: "rollback に見えない行は SQL のコメントとして流す",
			sql:  "--changeset x:1 stripComments:false\nSELECT 1;\n--rollback\n--rollback\tDROP TABLE a;\n",
			want: []string{"SELECT 1", "--rollback\n--rollback\tDROP TABLE a;"},
		},
		{
			name: "splitStatements:false なら分けない",
			sql: "--changeset x:1 splitStatements:false\n" +
				"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql;\n",
			want: []string{"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql;"},
		},
		{
			name: "splitStatements:false なら、正規表現として読めない endDelimiter でも誤りにしない",
			sql:  "--changeset x:1 (splitStatements:false endDelimiter:;)\nSELECT 1;\nSELECT 2;\n",
			// Liquibase の mergeTokens と同じく、末尾で endDelimiter になりきらなかった「;」は捨てる。
			want: []string{"SELECT 1;\nSELECT 2"},
		},
		{
			name: "Liquibase と同じく、$$ の中でも BEGIN と END の間でなければ「;」で分ける",
			sql:  "--changeset x:1\nCREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql;\n",
			want: []string{"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1", "$$ LANGUAGE sql"},
		},
		{
			name: "BEGIN から END の間は分けない。BEGIN TRANSACTION は数えない",
			sql: "--changeset x:1\nDO $$ BEGIN PERFORM 1; END $$;\nBEGIN TRANSACTION;\nSELECT 1;\n" +
				"END TRANSACTION;\n",
			want: []string{"DO $$ BEGIN PERFORM 1; END $$", "BEGIN TRANSACTION", "SELECT 1", "END TRANSACTION"},
		},
		{
			name: "endDelimiter で分ける",
			sql: "--changeset x:1 endDelimiter://\nCREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END//\n" +
				"SELECT 3; SELECT 4//\n",
			want: []string{"CREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END", "SELECT 3; SELECT 4"},
		},
		{
			name: "1文字の endDelimiter の「/」は行頭だけ",
			sql:  "--changeset x:1 endDelimiter:/\nSELECT 4 / 2;\n/\nSELECT 1\n/\n",
			want: []string{"SELECT 4 / 2;", "SELECT 1"},
		},
		{
			name: "endDelimiter が無ければ、行頭の go と / でも分ける",
			sql:  "--changeset x:1\nSELECT 1\ngo\nSELECT 2\n/\nSELECT 3 go\n--changeset x:2\nSELECT 4;\n",
			want: []string{"SELECT 1", "SELECT 2", "SELECT 3 go"},
		},
		{
			name: "最後の changeset の SQL が「/」の行で終われば、「;」で分けない",
			sql:  "--changeset x:1\nSELECT 1;\nSELECT 2\n/\n",
			want: []string{"SELECT 1;\nSELECT 2"},
		},
		{
			name: "stripComments:false ならコメントを残す",
			sql:  "--changeset x:1 stripComments:false\n-- 説明\nSELECT 1; -- 後ろ\n",
			want: []string{"-- 説明\nSELECT 1", "-- 後ろ"},
		},
		{
			name: "--comment・precondition・validCheckSum・property・tagDatabase の行は流さない",
			sql: "--property name:t value:a\n--changeset x:1\n--comment 説明\n--preconditions onFail:MARK_RAN\n" +
				"--precondition-sql-check expectedResult:0 SELECT count(*) FROM a\n" +
				"--precondition-table-exists table:a\n" +
				"--validCheckSum 1:any\n--tagDatabase: v1\n--rollbackSqlFile path:r.sql\nSELECT 1;\n",
			want: []string{"SELECT 1"},
		},
		{
			name: "--ignoreLines で読み飛ばす",
			sql: "--changeset x:1\n--ignoreLines:start\nSELECT 0;\n--ignoreLines:end\nSELECT 1;\n--ignoreLines:1\n" +
				"SELECT 2;\nSELECT 3;\n",
			want: []string{"SELECT 1", "SELECT 3"},
		},
		{
			name: "最初の changeset の前の SQL は流さない",
			sql:  "CREATE TABLE before (id int);\n--changeset x:1\nSELECT 1;\n",
			want: []string{"SELECT 1"},
		},
		{
			name: "閉じない文字列の中に '' があれば、Liquibase と同じく、いちばん後ろで閉じられる所まで文字列にする",
			sql:  "--changeset x:1\nSELECT ';''\n",
			want: []string{"SELECT ';''"},
		},
		{
			name: "「[」の直後の改行は、Liquibase と同じく「]」までの識別子の中身にする",
			sql:  "--changeset x:1\nSELECT [\n;] FROM t;\n",
			want: []string{"SELECT [\n;] FROM t"},
		},
		{
			name: "文字列の後の「.名前」は、Liquibase と同じく文字列とつなげない",
			sql:  "--changeset x:1\nSELECT 'a'.\ngo\nSELECT \"a\".\ngo\n",
			want: []string{"SELECT 'a'.", "SELECT \"a\".\ngo"},
		},
		{
			name: "前置き（E など）の付いた文字列の後の「.名前」も、Liquibase と同じく文字列とつなげない",
			sql:  "--changeset x:1\nSELECT E\"a\".\ngo\nSELECT 2\n",
			want: []string{"SELECT E\"a\".", "SELECT 2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"a.sql": lbHeader + tt.sql})

			ms, err := NewLiquibaseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := ms.All()[0].Statements(); !slices.Equal(got, tt.want) {
				t.Errorf("Statements() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLiquibaseReaderReadRawStatements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{name: "分けずに前後の空白と \\r を除く", sql: "\r\nSELECT 1;\r\nSELECT 2;\r\n", want: []string{"SELECT 1;\nSELECT 2;"}},
		{name: "コメントだけでも1つの文にする", sql: "-- 説明\n", want: []string{"-- 説明"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"a.sql": tt.sql})

			ms, err := NewLiquibaseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := ms.All()[0].Statements(); !slices.Equal(got, tt.want) {
				t.Errorf("Statements() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLiquibaseReaderReadInvalid(t *testing.T) {
	t.Parallel()

	const sqlErr = ": migration: invalid Liquibase formatted SQL changelog: "

	tests := []struct {
		name      string
		files     map[string]string
		wantErrs  []error
		wantLines []string
	}{
		{
			name: "XML・YAML・JSON の changelog は開かずに知らせる",
			files: map[string]string{
				"a.sql":                   lbHeader + "--changeset x:1\nSELECT 1;\n",
				"db.changelog-master.xml": notUTF8,
				"b.yaml":                  notUTF8,
				"c.YML":                   notUTF8,
				"d.json":                  notUTF8,
			},
			wantErrs: []error{ErrLiquibaseChangelogFormat},
			wantLines: []string{
				"b.yaml: migration: XML, YAML and JSON changelogs cannot be read; erv reads only SQL changelogs",
				"c.YML: migration: XML, YAML and JSON changelogs cannot be read; erv reads only SQL changelogs",
				"d.json: migration: XML, YAML and JSON changelogs cannot be read; erv reads only SQL changelogs",
				"db.changelog-master.xml: migration: XML, YAML and JSON changelogs cannot be read; " +
					"erv reads only SQL changelogs",
			},
		},
		{
			name:      "UTF-8 でないファイル",
			files:     map[string]string{"a.sql": lbHeader + "--changeset x:1\n" + notUTF8},
			wantErrs:  []error{domain.ErrMigrationSQLNotUTF8},
			wantLines: []string{"a.sql: migration: sql must be UTF-8"},
		},
		{
			name:      "見えない文字を含む名前は引用する",
			files:     map[string]string{"a\nb.sql": lbHeader + "--changeset x:1\n"},
			wantErrs:  []error{ErrLiquibaseSQL},
			wantLines: []string{`"a\nb.sql"` + sqlErr + "line 2: changeset \"x:1\" has no SQL"},
		},
		{
			name: "注釈の誤り",
			files: map[string]string{
				"01_empty.sql":    "",
				"02_bom_only.sql": "\xef\xbb\xbf",
				"03_duplicate.sql": lbHeader + "--changeset x:1\nSELECT 1;\n--changeset y:1\n" +
					"SELECT 2;\n--changeset x:1\nSELECT 3;\n",
				"04_no_sql.sql": lbHeader + "--changeset x:1\n--rollback DROP TABLE a;\n" +
					"--changeset x:2\nSELECT 1;\n",
				"05_no_sql_last.sql":       lbHeader + "--changeset x:1\nSELECT 1;\n--changeset x:2\n\n",
				"06_space_after_colon.sql": lbHeader + "--changeset x: 1\nSELECT 1;\n",
				"07_no_id.sql":             lbHeader + "--changeset x\nSELECT 1;\n",
				"08_one_dash.sql":          lbHeader + "-changeset x:1\nSELECT 1;\n",
				"09_empty_id.sql":          lbHeader + "--changeset x:\" \"\nSELECT 1;\n",
				"10_comment_outside.sql":   lbHeader + "--comment 説明\n--changeset x:1\nSELECT 1;\n",
				"11_comments.sql":          lbHeader + "--changeset x:1\n--comments 説明\nSELECT 1;\n",
				"12_one_dash_rollback.sql": lbHeader + "--changeset x:1\nSELECT 1;\n-rollback DROP TABLE a;\n",
				"13_rollback_open.sql": lbHeader + "--changeset x:1\nSELECT 1;\n" +
					"/* liquibase rollback\nDROP TABLE a;\n",
				"14_precondition.sql":       lbHeader + "--changeset x:1\n--precondition-foo-bar x\nSELECT 1;\n",
				"15_precondition_empty.sql": lbHeader + "--changeset x:1\n--precondition-table-exists\nSELECT 1;\n",
				"16_precondition_table.sql": lbHeader + "--changeset x:1\n" +
					"--precondition-table-exists schema:s\nSELECT 1;\n",
				"17_include.sql":      lbHeader + "--include file:other.sql\n",
				"18_ignore_lines.sql": lbHeader + "--changeset x:1\n--ignoreLines:many\nSELECT 1;\n",
				"19_ignore_lines_end.sql": lbHeader + "--changeset x:1\n--ignoreLines:start\n" +
					"-ignoreLines:end\nSELECT 1;\n",
				"20_property.sql":          lbHeader + "--property x\n",
				"22_blank_raw.sql":         " \n\t\n",
				"23_ignored_no_sql.sql":    lbHeader + "--changeset x:1 ignore:true\n--changeset x:2\nSELECT 1;\n",
				"21_end_delimiter.sql":     lbHeader + "--changeset x:1 endDelimiter:(?<=x)go\nSELECT 1;\n",
				"24_other_dbms_no_sql.sql": lbHeader + "--changeset x:1 dbms:mysql\n--changeset x:2\nSELECT 1;\n",
				"25_duplicate_dbms.sql": lbHeader + "--changeset x:1 dbms:postgresql\nSELECT 1;\n" +
					"--changeset x:1 dbms:all\nSELECT 2;\n",
			},
			wantErrs: []error{ErrLiquibaseSQL},
			wantLines: []string{
				"01_empty.sql" + sqlErr + "file is empty",
				"02_bom_only.sql" + sqlErr + "file is empty",
				"03_duplicate.sql" + sqlErr + "line 6: changeset \"x:1\" appears twice (line 2)",
				"04_no_sql.sql" + sqlErr + "line 2: changeset \"x:1\" has no SQL",
				"05_no_sql_last.sql" + sqlErr + "line 4: changeset \"x:2\" has no SQL",
				"06_space_after_colon.sql" + sqlErr + "line 2: changeset must be --changeset <author>:<id>",
				"07_no_id.sql" + sqlErr + "line 2: changeset must be --changeset <author>:<id>",
				"08_one_dash.sql" + sqlErr + "line 2: changeset must be --changeset <author>:<id>",
				"09_empty_id.sql" + sqlErr + "line 2: changeset id is empty",
				"10_comment_outside.sql" + sqlErr + "line 2: --comment must be inside a changeset",
				"11_comments.sql" + sqlErr + "line 3: comment must be --comment <comment>",
				"12_one_dash_rollback.sql" + sqlErr + "line 4: rollback must be --rollback <SQL>",
				"13_rollback_open.sql" + sqlErr + "line 4: rollback comment is not closed",
				"14_precondition.sql" + sqlErr + `line 3: precondition type "foo-bar" is not supported`,
				"15_precondition_empty.sql" + sqlErr + "line 3: precondition-table-exists has invalid parameters",
				"16_precondition_table.sql" + sqlErr + "line 3: precondition-table-exists has invalid parameters",
				"17_include.sql" + sqlErr +
					"line 2: include and includeAll cannot be read; erv reads the changelogs in migrations.dir",
				"18_ignore_lines.sql" + sqlErr + `line 3: unknown ignoreLines "many"`,
				"19_ignore_lines_end.sql" + sqlErr + "line 4: ignoreLines must end with --ignoreLines:end",
				"20_property.sql" + sqlErr + "line 2: property must be --property name:<name> value:<value>",
				"21_end_delimiter.sql" + sqlErr + `line 2: endDelimiter cannot be read as a regular expression: ` +
					`"(?<=x)go"`,
				"22_blank_raw.sql" + sqlErr + "file has no SQL",
				"23_ignored_no_sql.sql" + sqlErr + `line 2: changeset "x:1" has no SQL`,
				"24_other_dbms_no_sql.sql" + sqlErr + `line 2: changeset "x:1" has no SQL`,
				"25_duplicate_dbms.sql" + sqlErr + `line 4: changeset "x:1" appears twice (line 2)`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			_, err := NewLiquibaseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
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

func TestLiquibaseReaderReadUnreadable(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root は権限の無いファイルも読める")
	}

	const unreadable = ": migration: cannot read: "

	dir := writeFiles(t, map[string]string{
		"a.sql":        lbHeader + "--changeset x:1\nSELECT 1;\n",
		"b.sql":        "",
		"locked/c.sql": "",
	})
	writeLinksIn(t, dir, map[string]string{"broken.sql": "nowhere", "gone": "nowhere"})
	chmod(t, filepath.Join(dir, "b.sql"), 0o000)
	chmod(t, filepath.Join(dir, "locked"), 0o000)

	_, err := NewLiquibaseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
	if !errors.Is(err, ErrUnreadable) {
		t.Errorf("err = %v, want ErrUnreadable", err)
	}

	want := []string{
		"b.sql" + unreadable + "permission denied",
		"broken.sql" + unreadable + "no such file or directory",
		"gone" + unreadable + "no such file or directory",
		"locked" + unreadable + "permission denied",
	}
	if got := relativeLines(t, dir, err); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLiquibaseReaderReadSymlink(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		links map[string]string
		want  []string
	}{
		{
			name: "フォルダへのリンクをたどり、リンクのパスの順に並べる",
			files: map[string]string{
				"m/b.sql":     lbHeader + "--changeset x:2\nSELECT 2;\n",
				"other/a.sql": lbHeader + "--changeset x:1\nSELECT 1;\n",
			},
			links: map[string]string{"m/a": "../other"},
			want:  []string{migrationLine("a/a.sql", "1", "x:1", ""), migrationLine("b.sql", "2", "x:2", "")},
		},
		{
			name:  "ファイルへのリンクを読む",
			files: map[string]string{"other/a.sql": lbHeader + "--changeset x:1\n-- a\nSELECT 1;\n"},
			links: map[string]string{"m/a.sql": "../other/a.sql"},
			want:  []string{migrationLine("a.sql", "1", "x:1", "a")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			writeFilesIn(t, base, tt.files)
			writeLinksIn(t, base, tt.links)

			dir := filepath.Join(base, "m")

			ms, err := NewLiquibaseReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestLiquibaseReaderReadCanceled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
	}{
		{name: "ファイルのあるフォルダ", files: map[string]string{"a.sql": lbHeader + "--changeset x:1\nSELECT 1;\n"}},
		{name: "空のフォルダ", files: map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			ms, err := NewLiquibaseReader().Read(ctx, source(dir, domain.DialectPostgres))
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want context.Canceled", err)
			}

			if ms.Len() != 0 {
				t.Errorf("Len() = %d, want 0", ms.Len())
			}
		})
	}
}

func TestLiquibaseReaderReadDirIsNotDirectory(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{name: "無いフォルダ", path: "none", wantErr: fs.ErrNotExist},
		{name: "ファイル", path: "a.sql", wantErr: ErrNotDirectory},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := writeFiles(t, map[string]string{"a.sql": lbHeader})

			src := source(filepath.Join(base, tt.path), domain.DialectPostgres)

			_, err := NewLiquibaseReader().Read(t.Context(), src)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}

			if fe, ok := errors.AsType[*domain.FieldError](err); !ok || fe.Field != domain.FieldMigrationsDir {
				t.Errorf("err = %v, want *domain.FieldError of %s", err, domain.FieldMigrationsDir)
			}
		})
	}
}
