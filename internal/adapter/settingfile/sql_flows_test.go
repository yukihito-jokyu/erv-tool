package settingfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

const (
	wantParamCount = "must have one value for each placeholder ($1, $2, ... or ?) in sql"
	wantNotFinite  = `must not be .inf or .nan; quote it like "Infinity", "-Infinity" or "NaN"`
)

const sqlFlowYAML = validYAML + `sqlFlows:
  - name: 未請求の注文を取引先ごとに集計する
    version: "1.0.25"
    sql: |
      SELECT c.name, SUM(o.amount) AS total
      FROM orders o
      JOIN customers c ON c.id = o.customer_id
      WHERE c.tenant_id = $1
        AND o.invoiced_at IS NULL
      GROUP BY c.name
      ORDER BY total DESC LIMIT 10;
    params: [7]
`

func TestReaderReadSQLFlows(t *testing.T) {
	t.Parallel()

	got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), sqlFlowYAML))
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	flows := got.SQLFlows()
	if len(flows) != 1 {
		t.Fatalf("len(SQLFlows()) = %d, want 1", len(flows))
	}

	f := flows[0]
	if f.Name() != "未請求の注文を取引先ごとに集計する" || f.Version().String() != "1.0.25" {
		t.Errorf("name, version = %q, %q", f.Name(), f.Version())
	}

	if !strings.HasPrefix(f.SQL(), "SELECT c.name") || !strings.HasSuffix(f.SQL(), "LIMIT 10;\n") {
		t.Errorf("SQL() = %q", f.SQL())
	}

	if p := f.Params(); len(p) != 1 || p[0].IsNull() || p[0].Text() != "7" {
		t.Errorf("Params() = %+v, want [7]", p)
	}
}

func TestReaderReadSQLFlowsNone(t *testing.T) {
	t.Parallel()

	for _, yaml := range []string{validYAML, validYAML + "sqlFlows:\n", validYAML + "sqlFlows: []\n"} {
		got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), yaml))
		if err != nil {
			t.Fatalf("err = %v", err)
		}

		if len(got.SQLFlows()) != 0 {
			t.Errorf("SQLFlows() = %v, want none", got.SQLFlows())
		}
	}
}

// TestReaderReadSQLFlowParams は、パラメータの値を YAML の型ごとに確かめる。null は NULL、ほかは書いたままの文字列。
func TestReaderReadSQLFlowParams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		value    string
		wantNull bool
		want     string
	}{
		{name: "整数", value: "7", want: "7"},
		{name: "引用符の文字列", value: `"7"`, want: "7"},
		{name: "引用符の無い文字列", value: "青葉商事", want: "青葉商事"},
		{name: "空の文字列", value: `""`, want: ""},
		{name: "小数", value: "1.50", want: "1.50"},
		{name: "16進数", value: "0x1F", want: "0x1F"},
		{name: "真偽値", value: "true", want: "true"},
		{name: "日付", value: "2026-01-01", want: "2026-01-01"},
		{name: "日時", value: "2026-01-01T10:00:00+09:00", want: "2026-01-01T10:00:00+09:00"},
		{name: "null", value: "null", wantNull: true},
		{name: "~", value: "~", wantNull: true},
		{name: "値を書かない", value: "", wantNull: true},
		{name: "引用符の null は文字列", value: `"null"`, want: "null"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			yaml := validYAML + "sqlFlows:\n  - name: q\n    version: \"1\"\n    sql: SELECT $1\n" +
				"    params:\n      - " + tt.value + "\n"

			got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), yaml))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			p := got.SQLFlows()[0].Params()
			if len(p) != 1 || p[0].IsNull() != tt.wantNull || p[0].Text() != tt.want {
				t.Errorf("Params() = %+v, want null=%v text=%q", p, tt.wantNull, tt.want)
			}
		})
	}
}

func TestReaderReadSQLFlowsInvalid(t *testing.T) {
	t.Parallel()

	const head = validYAML + "sqlFlows:\n"

	tests := []struct {
		name      string
		yaml      string
		wantLines []string
		wantErrs  []error
	}{
		{
			name:      "列でない",
			yaml:      head + "  name: q\n",
			wantLines: []string{"erv.yaml:10:3: sqlFlows: must be a sequence"},
			wantErrs:  []error{ErrNotSequence},
		},
		{
			name: "項目が項目の並びでなければ、後ろの項目の番号をずらさない",
			yaml: head + "  - q\n  - name: p\n    version: \"1\"\n    sql: \"\"\n",
			wantLines: []string{
				"erv.yaml:10:5: sqlFlows[0]: must be a mapping",
				"erv.yaml:13:10: sqlFlows[1].sql: is required",
			},
			wantErrs: []error{ErrNotMapping, domain.ErrSettingValueRequired},
		},
		{
			name: "欠けた項目は列の項目の場所で返す",
			yaml: head + "  - sql: SELECT 1\n",
			wantLines: []string{
				"erv.yaml:10:5: sqlFlows[0].name: is required",
				"erv.yaml:10:5: sqlFlows[0].version: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired},
		},
		{
			name: "空の SQL と知らない項目",
			yaml: head + "  - name: q\n    version: \"1\"\n    sql: \"  \"\n    file: q.sql\n",
			wantLines: []string{
				"erv.yaml:12:10: sqlFlows[0].sql: is required",
				"erv.yaml:13:5: sqlFlows[0].file: unknown field",
			},
			wantErrs: []error{domain.ErrSettingValueRequired, ErrUnknownField},
		},
		{
			name: "型の誤り",
			yaml: head + "  - name: [q]\n    version: 1.0\n    sql: SELECT $1, $2\n    params: 7\n",
			wantLines: []string{
				"erv.yaml:10:11: sqlFlows[0].name: must be a string",
				"erv.yaml:11:14: sqlFlows[0].version: must be a string; quote it like \"1.0\"",
				"erv.yaml:13:13: sqlFlows[0].params: must be a sequence",
			},
			wantErrs: []error{ErrNotString, ErrNotSequence},
		},
		{
			name: "パラメータの値の型の誤りは、数を変えない",
			yaml: head + "  - name: q\n    version: \"1\"\n    sql: SELECT $1, $2\n" +
				"    params:\n      - [1]\n      - {a: 1}\n",
			wantLines: []string{
				"erv.yaml:14:9: sqlFlows[0].params[0]: must be a string, number, boolean, timestamp or null",
				"erv.yaml:15:9: sqlFlows[0].params[1]: must be a string, number, boolean, timestamp or null",
			},
			wantErrs: []error{ErrNotParam},
		},
		{
			name: "パラメータの数が合わない",
			yaml: head + "  - name: q\n    version: \"1\"\n    sql: SELECT $1, $2\n    params: [7]\n",
			wantLines: []string{
				"erv.yaml:13:5: sqlFlows[0].params: " + wantParamCount + " (sql uses 2, params has 1)",
			},
			wantErrs: []error{domain.ErrSQLFlowParamCount},
		},
		{
			name: "パラメータが無いのに SQL が使う",
			yaml: head + "  - name: q\n    version: \"1\"\n    sql: SELECT $1\n",
			wantLines: []string{
				"erv.yaml:10:5: sqlFlows[0].params: " + wantParamCount + " (sql uses 1, params has 0)",
			},
			wantErrs: []error{domain.ErrSQLFlowParamCount},
		},
		{
			name: "版の形の誤りと名前の重なり",
			yaml: head + "  - name: q\n    version: V1_0_25\n    sql: SELECT 1\n" +
				"  - name: q\n    version: \"1\"\n    sql: SELECT 1\n",
			wantLines: []string{
				"erv.yaml:11:14: sqlFlows[0].version: must be a migration version like 1.0.25 or 1_0_25",
				"erv.yaml:13:11: sqlFlows[1].name: must be unique among sqlFlows",
			},
			wantErrs: []error{domain.ErrMigrationVersionInvalid, domain.ErrSQLFlowNameDuplicate},
		},
		{
			name: "無限大と NaN は引用符で書くよう案内する",
			yaml: head + "  - name: q\n    version: \"1\"\n    sql: SELECT $1, $2, $3, $4\n" +
				"    params: [.inf, -.Inf, .NaN, +.INF]\n",
			wantLines: []string{
				"erv.yaml:13:14: sqlFlows[0].params[0]: " + wantNotFinite,
				"erv.yaml:13:20: sqlFlows[0].params[1]: " + wantNotFinite,
				"erv.yaml:13:27: sqlFlows[0].params[2]: " + wantNotFinite,
				"erv.yaml:13:33: sqlFlows[0].params[3]: " + wantNotFinite,
			},
			wantErrs: []error{ErrParamNotFinite},
		},
		{
			name:      "マージキーの項目には、欠けた項目の誤りを重ねない",
			yaml:      head + "  - <<: {sql: SELECT $1, params: [1]}\n    name: q\n    version: \"1\"\n",
			wantLines: []string{"erv.yaml:10:5: sqlFlows[0]: merge keys are not allowed"},
			wantErrs:  []error{ErrMergeKey},
		},
		{
			name: "マージキーの項目でも、書いた項目の誤りは出す",
			yaml: head + "  - <<: {name: q}\n    version: V1\n    sql: SELECT 1\n",
			wantLines: []string{
				"erv.yaml:10:5: sqlFlows[0]: merge keys are not allowed",
				"erv.yaml:11:14: sqlFlows[0].version: must be a migration version like 1.0.25 or 1_0_25",
			},
			wantErrs: []error{ErrMergeKey, domain.ErrMigrationVersionInvalid},
		},
		{
			name: "マージキーにも本体にも無い params の数の誤りは出す",
			yaml: head + "  - <<: {name: q}\n    version: \"1\"\n    sql: SELECT $1\n",
			wantLines: []string{
				"erv.yaml:10:5: sqlFlows[0]: merge keys are not allowed",
				"erv.yaml:10:5: sqlFlows[0].params: " + wantParamCount + " (sql uses 1, params has 0)",
			},
			wantErrs: []error{ErrMergeKey, domain.ErrSQLFlowParamCount},
		},
		{
			name: "別名と列のマージキーでも、隠すのはマージキーが持つ項目だけ",
			yaml: head + "  - <<: &m {name: q, params: [1]}\n    version: \"1\"\n    sql: SELECT $1\n" +
				"  - <<: [*m]\n    sql: SELECT 1\n",
			wantLines: []string{
				"erv.yaml:10:5: sqlFlows[0]: merge keys are not allowed",
				"erv.yaml:13:5: sqlFlows[1]: merge keys are not allowed",
				"erv.yaml:13:5: sqlFlows[1].version: is required",
			},
			wantErrs: []error{ErrMergeKey, domain.ErrSettingValueRequired},
		},
		{
			name:      "別名",
			yaml:      head + "  - &f {name: q, version: \"1\", sql: SELECT 1}\n  - *f\n",
			wantLines: []string{"erv.yaml:11:5: sqlFlows[1]: aliases are not allowed"},
			wantErrs:  []error{ErrAlias},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			_, err := NewReader().Read(t.Context(), writeFile(t, dir, tt.yaml))

			if got := diagnosticLines(t, err, dir); !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}

			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("errors.Is(err, %v) = false", want)
				}
			}
		})
	}
}

func TestReaderLocate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := writeFile(t, dir, sqlFlowYAML+"  - name: q\n    version: \"2\"\n    sql: SELECT 1\n")

	setting, err := NewReader().Read(t.Context(), path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	m, err := domain.NewMigration(domain.MigrationParams{File: "V1__x.sql", Version: "1"})
	if err != nil {
		t.Fatalf("NewMigration: %v", err)
	}

	ms, err := domain.NewMigrations([]domain.Migration{m})
	if err != nil {
		t.Fatalf("NewMigrations: %v", err)
	}

	err = NewReader().Locate(t.Context(), path, setting.CheckSQLFlowVersions(ms))

	want := []string{
		"erv.yaml:11:14: sqlFlows[0].version: must be the version of a migration in migrations.dir",
		"erv.yaml:22:14: sqlFlows[1].version: must be the version of a migration in migrations.dir",
	}
	if got := diagnosticLines(t, err, dir); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if !errors.Is(err, domain.ErrSQLFlowVersionNotFound) {
		t.Errorf("errors.Is(err, ErrSQLFlowVersionNotFound) = false")
	}
}

func TestReaderLocateWithoutFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "erv.yaml")
	errIn := &domain.FieldError{Field: "sqlFlows[0].version", Err: domain.ErrSQLFlowVersionNotFound}

	if err := NewReader().Locate(t.Context(), path, errIn); !errors.Is(err, errIn) {
		t.Errorf("err = %v, want the given error", err)
	}

	if err := os.WriteFile(path, []byte("\t"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := NewReader().Locate(t.Context(), path, errIn); !errors.Is(err, errIn) {
		t.Errorf("err = %v, want the given error", err)
	}
}
