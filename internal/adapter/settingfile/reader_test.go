package settingfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

const validYAML = `migrations:
  dir: db/migration
  format: flyway
database:
  dialect: postgres
  url: ""
output:
  dir: erv-site
`

const wantFormats = "must be flyway, golang-migrate, goose, liquibase, prisma or declarative"

func TestReaderReadValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		yaml           string
		wantDialect    domain.Dialect
		wantUsesDocker bool
	}{
		{name: "url が空", yaml: validYAML, wantDialect: domain.DialectPostgres, wantUsesDocker: true},
		{
			name: "url を省き mysql にする",
			yaml: "migrations:\n  dir: db/migration\n  format: flyway\n" +
				"database:\n  dialect: mysql\noutput:\n  dir: erv-site\n",
			wantDialect:    domain.DialectMySQL,
			wantUsesDocker: true,
		},
		{
			name:           "url がある",
			yaml:           strings.Replace(validYAML, `url: ""`, "url: postgres://localhost/db", 1),
			wantDialect:    domain.DialectPostgres,
			wantUsesDocker: false,
		},
		{
			name:           "版がある",
			yaml:           strings.Replace(validYAML, `url: ""`, "version: 17.12-alpine3.24", 1),
			wantDialect:    domain.DialectPostgres,
			wantUsesDocker: true,
		},
		{name: "先頭に文書の始まりの印がある", yaml: "---\n" + validYAML, wantDialect: domain.DialectPostgres, wantUsesDocker: true},
		{name: "末尾に文書の終わりの印がある", yaml: validYAML + "...\n", wantDialect: domain.DialectPostgres, wantUsesDocker: true},
		{name: "末尾の中身の無い文書は数えない", yaml: validYAML + "---\n", wantDialect: domain.DialectPostgres, wantUsesDocker: true},
		{
			name:           "末尾のコメントだけの文書は数えない",
			yaml:           validYAML + "---\n# comment\n",
			wantDialect:    domain.DialectPostgres,
			wantUsesDocker: true,
		},
		{
			name:           "先頭の中身の無い文書は数えない",
			yaml:           "---\n---\n" + validYAML,
			wantDialect:    domain.DialectPostgres,
			wantUsesDocker: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := writeFile(t, dir, tt.yaml)

			got, err := NewReader().Read(t.Context(), path)
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if want := filepath.Join(dir, "db", "migration"); got.MigrationsPath() != want {
				t.Errorf("MigrationsPath() = %q, want %q", got.MigrationsPath(), want)
			}

			if want := filepath.Join(dir, "erv-site"); got.OutputPath() != want {
				t.Errorf("OutputPath() = %q, want %q", got.OutputPath(), want)
			}

			if got.Dialect() != tt.wantDialect || got.UsesDocker() != tt.wantUsesDocker {
				t.Errorf("Dialect() = %q, UsesDocker() = %v", got.Dialect(), got.UsesDocker())
			}
		})
	}
}

func TestReaderReadMigrationsPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		yaml string
		want []string
	}{
		{name: "flyway は空", yaml: validYAML, want: nil},
		{
			name: "declarative は書いた順",
			yaml: strings.Replace(
				validYAML,
				"format: flyway",
				"format: declarative\n  paths:\n    - schema.sql\n    - db",
				1,
			),
			want: []string{"schema.sql", "db"},
		},
		{
			name: "流れの形の列も読む",
			yaml: strings.Replace(validYAML, "format: flyway", "format: declarative\n  paths: [db, schema.sql]", 1),
			want: []string{"db", "schema.sql"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), tt.yaml))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if !slices.Equal(got.MigrationsPaths(), tt.want) {
				t.Errorf("MigrationsPaths() = %q, want %q", got.MigrationsPaths(), tt.want)
			}
		})
	}
}

func TestReaderReadInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		yaml      string
		wantLines []string
		wantErrs  []error
	}{
		{
			name: "空のファイルは必須の項目を1行目で返す",
			yaml: "",
			wantLines: []string{
				"erv.yaml:1:1: database.dialect: is required",
				"erv.yaml:1:1: migrations.dir: is required",
				"erv.yaml:1:1: migrations.format: is required",
				"erv.yaml:1:1: output.dir: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name: "欠けた項目は親の項目の場所で返す",
			yaml: "migrations:\n  format: flyway\ndatabase:\n  dialect: postgres\noutput:\n  dir: erv-site\n",
			wantLines: []string{
				"erv.yaml:1:1: migrations.dir: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name: "欠けた項目は、下の行にある親の項目の場所で返す",
			yaml: "migrations:\n  dir: db\n  format: flyway\ndatabase:\n  url: \"\"\noutput:\n  dir: erv-site\n",
			wantLines: []string{
				"erv.yaml:4:1: database.dialect: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name: "null の値は項目名の場所で返す",
			yaml: strings.Replace(validYAML, "dir: erv-site", "dir:", 1),
			wantLines: []string{
				"erv.yaml:8:3: output.dir: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name: "誤りを全部返す",
			yaml: "migrations:\n  dir: /abs\n  format: rails\n" +
				"database:\n  dialect: oracle\n  port: 5432\noutput:\n  dir: 3\nextra: true\n",
			wantLines: []string{
				"erv.yaml:2:8: migrations.dir: must be a path relative to the setting file",
				"erv.yaml:3:11: migrations.format: " + wantFormats,
				"erv.yaml:5:12: database.dialect: must be postgres or mysql",
				"erv.yaml:6:3: database.port: unknown field",
				"erv.yaml:8:8: output.dir: must be a string; quote it like \"3\"",
				"erv.yaml:9:1: extra: unknown field",
			},
			wantErrs: []error{
				domain.ErrSettingPathNotRelative,
				domain.ErrUnsupportedMigrationFormat,
				domain.ErrUnsupportedDialect,
				ErrUnknownField,
				ErrNotString,
			},
		},
		{
			name: "接続先と版の誤りを、パスワードを出さずに返す",
			yaml: "migrations:\n  dir: db\n  format: flyway\n" +
				"database:\n  dialect: postgres\n  url: mysql://erv:s3cret@localhost/db\n  version: 'a:b'\n" +
				"output:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:6:8: database.url: must be a URL with a host and the scheme of database.dialect",
				"erv.yaml:7:12: database.version: is only used without database.url",
			},
			wantErrs: []error{domain.ErrDatabaseURLInvalid, domain.ErrSettingVersionWithURL},
		},
		{
			name: "接続先の DB 名を問い合わせで選ぶと、パスに書くよう返す",
			yaml: "migrations:\n  dir: db\n  format: flyway\n" +
				"database:\n  dialect: postgres\n  url: postgres://erv:s3cret@localhost/app?dbname=prod\n" +
				"output:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:6:8: database.url: must name the database in the path, not in the dbname or database query",
			},
			wantErrs: []error{domain.ErrDatabaseURLNameInQuery},
		},
		{
			name: "版を数で書くと、元の書き方のまま引用符で囲むよう添える",
			yaml: "migrations:\n  dir: db\n  format: flyway\n" +
				"database:\n  dialect: postgres\n  version: 18.10\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:6:12: database.version: must be a string; quote it like \"18.10\"",
			},
			wantErrs: []error{ErrNotString},
		},
		{
			name: "版が tag の文法に合わない",
			yaml: "migrations:\n  dir: db\n  format: flyway\n" +
				"database:\n  dialect: postgres\n  version: 'a:b'\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:6:12: database.version: must be a tag of the official image (e.g. 18.7-alpine3.24)",
			},
			wantErrs: []error{domain.ErrSettingVersionInvalid},
		},
		{
			name: "節の型の誤りは、その中の欠けた項目を重ねない",
			yaml: "migrations: x\ndatabase:\n  dialect: mysql\noutput:\n  dir: [a]\n  dir: b\n",
			wantLines: []string{
				"erv.yaml:1:13: migrations: must be a mapping",
				"erv.yaml:5:8: output.dir: must be a string",
				"erv.yaml:6:3: output.dir: duplicate field",
			},
			wantErrs: []error{ErrNotMapping, ErrNotString, ErrDuplicateField},
		},
		{
			name: "重複した項目は、1つ目の値の誤りと重複の誤りを両方返す",
			yaml: "migrations:\n  dir: db\n  format: rails\n  format: flyway\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:3:11: migrations.format: " + wantFormats,
				"erv.yaml:4:3: migrations.format: duplicate field",
			},
			wantErrs: []error{domain.ErrUnsupportedMigrationFormat, ErrDuplicateField},
		},
		{
			name: "直下に点で区切った項目名を書くと、知らない項目と必須の欠けを両方返す",
			yaml: "migrations.dir: db\nmigrations:\n  format: flyway\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:1:1: \"migrations.dir\": unknown field",
				"erv.yaml:2:1: migrations.dir: is required",
			},
			wantErrs: []error{ErrUnknownField, domain.ErrSettingValueRequired},
		},
		{
			name: "直下の点で区切った項目名と、節が無いことによる必須の欠けが同じ場所に並ぶ",
			yaml: "migrations.dir: db\ndatabase:\n  dialect: postgres\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:1:1: \"migrations.dir\": unknown field",
				"erv.yaml:1:1: migrations.dir: is required",
				"erv.yaml:1:1: migrations.format: is required",
			},
			wantErrs: []error{ErrUnknownField, domain.ErrSettingValueRequired},
		},
		{
			name: "項目の値の別名は使えないと返す",
			yaml: "d: &d site\nmigrations:\n  dir: db\n  format: flyway\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: *d\n",
			wantLines: []string{
				"erv.yaml:1:1: d: unknown field",
				"erv.yaml:8:8: output.dir: aliases are not allowed",
			},
			wantErrs: []error{ErrUnknownField, ErrAlias},
		},
		{
			name: "節の値の別名は使えないと返す",
			yaml: "m: &m\n  dir: db\n  format: flyway\nmigrations: *m\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:1:1: m: unknown field",
				"erv.yaml:4:13: migrations: aliases are not allowed",
			},
			wantErrs: []error{ErrUnknownField, ErrAlias},
		},
		{
			name: "キーの別名は使えないと返す",
			yaml: "k: &k dir\nmigrations:\n  *k : db\n  format: flyway\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:1:1: k: unknown field",
				"erv.yaml:2:1: migrations.dir: is required",
				"erv.yaml:3:3: migrations: aliases are not allowed",
			},
			wantErrs: []error{ErrUnknownField, ErrAlias, domain.ErrSettingValueRequired},
		},
		{
			name: "マージキーは使えないと返す",
			yaml: "base: &b\n  dir: db\nmigrations:\n  <<: *b\n  format: flyway\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:1:1: base: unknown field",
				"erv.yaml:3:1: migrations.dir: is required",
				"erv.yaml:4:3: migrations: merge keys are not allowed",
			},
			wantErrs: []error{ErrUnknownField, ErrMergeKey, domain.ErrSettingValueRequired},
		},
		{
			name: "引用符で囲んだ << は知らない項目として返す",
			yaml: strings.Replace(validYAML, "  format: flyway\n", "  format: flyway\n  \"<<\": x\n", 1),
			wantLines: []string{
				"erv.yaml:4:3: migrations.\"<<\": unknown field",
			},
			wantErrs: []error{ErrUnknownField},
		},
		{
			name: "英数字・_・- 以外を含むキーは、引用符付きのエスケープした形で返す",
			yaml: "a_b-1: x\nmigrations:\n  dir: db\n  format: flyway\n  \"\": y\n" +
				"database:\n  dialect: postgres\n  \"a b\": v\noutput:\n  dir: out\n  \"a\\nb\": z\n  \"a\\tb\": w\n",
			wantLines: []string{
				"erv.yaml:1:1: a_b-1: unknown field",
				"erv.yaml:5:3: migrations.\"\": unknown field",
				"erv.yaml:8:3: database.\"a b\": unknown field",
				"erv.yaml:11:3: output.\"a\\nb\": unknown field",
				"erv.yaml:12:3: output.\"a\\tb\": unknown field",
			},
			wantErrs: []error{ErrUnknownField},
		},
		{
			name: "重複した項目も、キーをエスケープした形で返す",
			yaml: validYAML + "\"a\\rb\": x\n\"a\\rb\": y\n",
			wantLines: []string{
				"erv.yaml:9:1: \"a\\rb\": unknown field",
				"erv.yaml:10:1: \"a\\rb\": duplicate field",
			},
			wantErrs: []error{ErrUnknownField, ErrDuplicateField},
		},
		{
			name:      "行の無い構文の誤りは、説明に yaml: を重ねない",
			yaml:      "migrations:\n  dir: *nope\n",
			wantLines: []string{"erv.yaml:1:1: (root): invalid YAML: unknown anchor 'nope' referenced"},
			wantErrs:  []error{ErrSyntax},
		},
		{
			name: "文字列でないキーは、親の項目名で返す",
			yaml: "migrations:\n  dir: db\n  format: flyway\n" +
				"database:\n  dialect: postgres\n  [a]: x\n  1: y\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:6:3: database: keys must be strings",
				"erv.yaml:7:3: database: keys must be strings",
			},
			wantErrs: []error{ErrKeyNotString},
		},
		{
			name:      "直下の文字列でないキーは (root) で返す",
			yaml:      validYAML + "1: x\n",
			wantLines: []string{"erv.yaml:9:1: (root): keys must be strings"},
			wantErrs:  []error{ErrKeyNotString},
		},
		{
			name: "空白だけのフォルダは必須の欠け、改行を含むフォルダは誤りにする",
			yaml: "migrations:\n  dir: \"a\\nb\"\n  format: flyway\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: \"  \"\n",
			wantLines: []string{
				"erv.yaml:2:8: migrations.dir: must not contain control or invisible characters",
				"erv.yaml:7:8: output.dir: is required",
			},
			wantErrs: []error{domain.ErrSettingPathHasControlChar, domain.ErrSettingValueRequired},
		},
		{
			name: "ゼロ幅空白や行の区切りを含むフォルダは誤りにする",
			yaml: "migrations:\n  dir: \"db\\u200bm\"\n  format: flyway\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: \"a\\u2028b\"\n",
			wantLines: []string{
				"erv.yaml:2:8: migrations.dir: must not contain control or invisible characters",
				"erv.yaml:7:8: output.dir: must not contain control or invisible characters",
			},
			wantErrs: []error{domain.ErrSettingPathHasControlChar},
		},
		{
			name: "declarative でスキーマのパスが無ければ、migrations の場所で返す",
			yaml: strings.Replace(validYAML, "format: flyway", "format: declarative", 1),
			wantLines: []string{
				"erv.yaml:1:1: migrations.paths: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name: "declarative でスキーマのパスが空の列なら、値の場所で返す",
			yaml: strings.Replace(validYAML, "format: flyway", "format: declarative\n  paths: []", 1),
			wantLines: []string{
				"erv.yaml:4:10: migrations.paths: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name: "スキーマのパスが列でなければ、必須の欠けを重ねない",
			yaml: strings.Replace(validYAML, "format: flyway", "format: declarative\n  paths: schema.sql", 1),
			wantLines: []string{
				"erv.yaml:4:10: migrations.paths: must be a sequence",
			},
			wantErrs: []error{ErrNotSequence},
		},
		{
			name: "スキーマのパスの項目の誤りは、項目ごとに項目の場所で返す",
			yaml: "a: &a db\nmigrations:\n  dir: .\n  format: declarative\n  paths:\n    - schema.sql\n" +
				"    -\n    - [x]\n    - /abs\n    - *a\n    - \"a\\nb\"\n" +
				"database:\n  dialect: postgres\noutput:\n  dir: out\n",
			wantLines: []string{
				"erv.yaml:1:1: a: unknown field",
				"erv.yaml:7:6: migrations.paths[1]: is required",
				"erv.yaml:8:7: migrations.paths[2]: must be a string",
				"erv.yaml:9:7: migrations.paths[3]: must be a path relative to migrations.dir",
				"erv.yaml:10:7: migrations.paths[4]: aliases are not allowed",
				"erv.yaml:11:7: migrations.paths[5]: must not contain control or invisible characters",
			},
			wantErrs: []error{
				ErrUnknownField, ErrNotString, ErrAlias, domain.ErrSettingValueRequired,
				domain.ErrSettingPathNotRelative, domain.ErrSettingPathHasControlChar,
			},
		},
		{
			name: "declarative でない形式のスキーマのパスは誤りにする",
			yaml: strings.Replace(validYAML, "format: flyway", "format: flyway\n  paths: [schema.sql]", 1),
			wantLines: []string{
				"erv.yaml:4:10: migrations.paths: is only used with format declarative",
			},
			wantErrs: []error{domain.ErrSettingPathsNotDeclarative},
		},
		{
			name:      "最上位が mapping でない",
			yaml:      "- a\n",
			wantLines: []string{"erv.yaml:1:1: (root): must be a mapping"},
			wantErrs:  []error{ErrNotMapping},
		},
		{
			name:      "YAML として読めない",
			yaml:      "migrations:\n\tdir: x\n",
			wantLines: []string{"erv.yaml:2:1: (root): invalid YAML: found character that cannot start any token"},
			wantErrs:  []error{ErrSyntax},
		},
		{
			name:      "文書が2つ以上ある",
			yaml:      validYAML + "---\nmigrations:\n  dir: other\n",
			wantLines: []string{"erv.yaml:9:1: (root): must contain a single document"},
			wantErrs:  []error{ErrMultipleDocuments},
		},
		{
			name:      "中身の無い文書を挟んだ2つ目の文書も誤りにする",
			yaml:      validYAML + "---\n# comment\n---\nmigrations:\n  dir: other\n",
			wantLines: []string{"erv.yaml:11:1: (root): must contain a single document"},
			wantErrs:  []error{ErrMultipleDocuments},
		},
		{
			name:      "2つ目の文書が明示した null なら誤りにする",
			yaml:      validYAML + "---\n~\n",
			wantLines: []string{"erv.yaml:9:1: (root): must contain a single document"},
			wantErrs:  []error{ErrMultipleDocuments},
		},
		{
			name: "中身の無い文書だけなら、必須の欠けを返す",
			yaml: "---\n---\n",
			wantLines: []string{
				"erv.yaml:1:1: database.dialect: is required",
				"erv.yaml:1:1: migrations.dir: is required",
				"erv.yaml:1:1: migrations.format: is required",
				"erv.yaml:1:1: output.dir: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name:      "中身の無い文書の後の構文の誤りを返す",
			yaml:      validYAML + "---\n---\nmigrations:\n\tdir: x\n",
			wantLines: []string{"erv.yaml:12:1: (root): invalid YAML: found character that cannot start any token"},
			wantErrs:  []error{ErrSyntax},
		},
		{
			name:      "2つ目の文書の構文の誤りを返す",
			yaml:      validYAML + "---\nmigrations:\n\tdir: x\n",
			wantLines: []string{"erv.yaml:11:1: (root): invalid YAML: found character that cannot start any token"},
			wantErrs:  []error{ErrSyntax},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := writeFile(t, dir, tt.yaml)

			_, err := NewReader().Read(t.Context(), path)

			if got := diagnosticLines(t, err, dir); !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}

			if got := strings.Count(err.Error(), "\n"); got != len(tt.wantLines)-1 {
				t.Errorf("newlines in Error() = %d, want %d", got, len(tt.wantLines)-1)
			}

			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("errors.Is(err, %v) = false", want)
				}
			}
		})
	}
}

func TestReaderReadMissingFile(t *testing.T) {
	t.Parallel()

	_, err := NewReader().Read(t.Context(), filepath.Join(t.TempDir(), "erv.yaml"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

func diagnosticLines(t *testing.T, err error, dir string) []string {
	t.Helper()

	var invalid *InvalidSettingError
	if !errors.As(err, &invalid) {
		t.Fatalf("err = %v, want *InvalidSettingError", err)
	}

	lines := invalid.DiagnosticLines()
	for i := range lines {
		lines[i] = strings.TrimPrefix(lines[i], dir+string(filepath.Separator))
	}

	return lines
}

func writeFile(t *testing.T, dir, content string) string {
	t.Helper()

	path := filepath.Join(dir, "erv.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	return path
}
