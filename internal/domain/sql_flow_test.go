package domain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

const designSQL = `SELECT c.name, SUM(o.amount) AS total
FROM orders o
JOIN customers c ON c.id = o.customer_id
WHERE c.tenant_id = $1
  AND o.invoiced_at IS NULL
GROUP BY c.name
ORDER BY total DESC LIMIT 10;`

type wantErr struct {
	field string
	err   error
}

func TestNewBuildSettingSQLFlows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect string
		flows   []domain.SQLFlowParams
		want    []wantErr
	}{
		{name: "無い", flows: nil},
		{name: "デザインの SQL", flows: []domain.SQLFlowParams{flow("未請求", "1.0.25", designSQL, domain.SQLParamText("7"))}},
		{
			name: "NULL と文字列のパラメータ",
			flows: []domain.SQLFlowParams{
				flow("q", "1_0_25", "SELECT $1, $2", domain.SQLParamNull(), domain.SQLParamText("")),
			},
		},
		{
			name:    "mysql は ? を数える",
			dialect: "mysql",
			flows:   []domain.SQLFlowParams{flow("q", "1", "SELECT ?", texts(1)...)},
		},
		{
			name:    "DB の種類が誤りならパラメータの数を確かめない",
			dialect: "oracle",
			flows:   []domain.SQLFlowParams{flow("q", "1", "SELECT $1")},
			want:    []wantErr{{domain.FieldDatabaseDialect, domain.ErrUnsupportedDialect}},
		},
		{
			name:  "全部の項目が無い",
			flows: []domain.SQLFlowParams{{}},
			want: []wantErr{
				{"sqlFlows[0].name", domain.ErrSettingValueRequired},
				{"sqlFlows[0].version", domain.ErrSettingValueRequired},
				{"sqlFlows[0].sql", domain.ErrSettingValueRequired},
			},
		},
		{
			name:  "SQL が空白だけ",
			flows: []domain.SQLFlowParams{flow("q", "1", " \n\t")},
			want:  []wantErr{{"sqlFlows[0].sql", domain.ErrSettingValueRequired}},
		},
		{
			name:  "版が数でない",
			flows: []domain.SQLFlowParams{flow("q", "V1_0_25", "SELECT 1")},
			want:  []wantErr{{"sqlFlows[0].version", domain.ErrMigrationVersionInvalid}},
		},
		{
			name:  "版の部分が大きすぎる",
			flows: []domain.SQLFlowParams{flow("q", "18446744073709551616", "SELECT 1")},
			want:  []wantErr{{"sqlFlows[0].version", domain.ErrMigrationVersionTooLarge}},
		},
		{
			name:  "パラメータが足りない",
			flows: []domain.SQLFlowParams{flow("q", "1", designSQL)},
			want:  []wantErr{{"sqlFlows[0].params", domain.ErrSQLFlowParamCount}},
		},
		{
			name:  "パラメータが多い",
			flows: []domain.SQLFlowParams{flow("q", "1", "SELECT 1", texts(1)...)},
			want:  []wantErr{{"sqlFlows[0].params", domain.ErrSQLFlowParamCount}},
		},
		{
			name: "名前が同じ",
			flows: []domain.SQLFlowParams{
				flow("q", "1", "SELECT 1"),
				flow("p", "1", "SELECT 1"),
				flow("q", "1", "SELECT 2"),
			},
			want: []wantErr{{"sqlFlows[2].name", domain.ErrSQLFlowNameDuplicate}},
		},
		{
			name:  "名前に改行がある",
			flows: []domain.SQLFlowParams{flow("a\nb", "1", "SELECT 1")},
			want:  []wantErr{{"sqlFlows[0].name", domain.ErrSQLFlowNameHasControlChar}},
		},
		{
			name:  "名前に見えない結合文字（U+034F）がある",
			flows: []domain.SQLFlowParams{flow("a\u034fb", "1", "SELECT 1")},
			want:  []wantErr{{"sqlFlows[0].name", domain.ErrSQLFlowNameHasControlChar}},
		},
		{
			name:  "名前がちょうど上限の文字数",
			flows: []domain.SQLFlowParams{flow(strings.Repeat("名", domain.MaxSQLFlowNameLen), "1", "SELECT 1")},
		},
		{
			name:  "名前が上限より長い",
			flows: []domain.SQLFlowParams{flow(strings.Repeat("名", domain.MaxSQLFlowNameLen+1), "1", "SELECT 1")},
			want:  []wantErr{{"sqlFlows[0].name", domain.ErrSQLFlowNameTooLong}},
		},
		{
			name:  "SQL がちょうど上限のバイト数",
			flows: []domain.SQLFlowParams{flow("q", "1", "SELECT 1"+strings.Repeat(" ", domain.MaxSQLFlowSQLBytes-8))},
		},
		{
			name:  "SQL が上限より長い",
			flows: []domain.SQLFlowParams{flow("q", "1", "SELECT 1"+strings.Repeat(" ", domain.MaxSQLFlowSQLBytes-7))},
			want:  []wantErr{{"sqlFlows[0].sql", domain.ErrSQLFlowSQLTooLong}},
		},
		{
			name:  "パラメータがちょうど上限の数",
			flows: []domain.SQLFlowParams{flow("q", "1", "SELECT $100", texts(domain.MaxSQLFlowParams)...)},
		},
		{
			name:  "パラメータが上限より多い",
			flows: []domain.SQLFlowParams{flow("q", "1", "SELECT $101", texts(domain.MaxSQLFlowParams+1)...)},
			want:  []wantErr{{"sqlFlows[0].params", domain.ErrSQLFlowParamsTooMany}},
		},
		{
			name: "パラメータの値が上限より長い",
			flows: []domain.SQLFlowParams{flow("q", "1", "SELECT $1, $2",
				domain.SQLParamText(strings.Repeat("x", domain.MaxSQLParamBytes)),
				domain.SQLParamText(strings.Repeat("x", domain.MaxSQLParamBytes+1)))},
			want: []wantErr{{"sqlFlows[0].params[1]", domain.ErrSQLParamTooLong}},
		},
		{
			name:  "SQL の動きが上限より多い",
			flows: slices.Repeat([]domain.SQLFlowParams{flow("q", "1", "SELECT 1")}, domain.MaxSQLFlows+1),
			want:  []wantErr{{domain.FieldSQLFlows, domain.ErrSQLFlowsTooMany}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			if tt.dialect != "" {
				p.Dialect = tt.dialect
			}

			p.SQLFlows = tt.flows

			_, err := domain.NewBuildSetting(p)
			assertFieldErrors(t, err, tt.want)
		})
	}
}

func TestNewBuildSettingSQLFlowsUpToTheLimit(t *testing.T) {
	t.Parallel()

	flows := make([]domain.SQLFlowParams, domain.MaxSQLFlows)
	for i := range flows {
		flows[i] = flow(strings.Repeat("q", i+1), "1", "SELECT 1")
	}

	p := validParams()
	p.SQLFlows = flows

	s, err := domain.NewBuildSetting(p)
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	if got := len(s.SQLFlows()); got != domain.MaxSQLFlows {
		t.Errorf("len(SQLFlows) = %d, want %d", got, domain.MaxSQLFlows)
	}
}

// TestNewBuildSettingSQLFlowsPlaceholders は、SQL のパラメータの数え方を、ちょうどの数なら通り、1つ多いと誤りになることで確かめる。
func TestNewBuildSettingSQLFlowsPlaceholders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect string
		sql     string
		want    int
	}{
		{name: "パラメータが無い", dialect: "postgres", sql: "SELECT 1", want: 0},
		{name: "最大の番号", dialect: "postgres", sql: "SELECT $2, $1, $2", want: 2},
		{name: "飛んだ番号は最大まで数える", dialect: "postgres", sql: "SELECT $3", want: 3},
		{name: "2桁の番号", dialect: "postgres", sql: "SELECT $12", want: 12},
		{name: "文字列の中", dialect: "postgres", sql: "SELECT '$1 it''s $2', $1", want: 1},
		{name: "E の文字列の \\'", dialect: "postgres", sql: `SELECT E'\'$2', $1`, want: 1},
		{name: "E で終わる名前の後の文字列では \\ は普通の文字", dialect: "postgres", sql: `SELECT name'\', $1`, want: 1},
		{name: "$ を含み e で終わる名前の後の文字列", dialect: "postgres", sql: `SELECT a$e'\', $1`, want: 1},
		{name: "$ を含み e で終わる名前の後の文字列の続き", dialect: "postgres", sql: "SELECT a$e'a'\n'\\', $1", want: 1},
		{name: "改行をはさんだ E の文字列の続きの \\'", dialect: "postgres", sql: "SELECT E'a'\n'\\' $2 ', $1", want: 1},
		{name: "コメントと改行をはさんだ E の文字列の続き", dialect: "postgres", sql: "SELECT E'a' -- c\n '\\' $2 ', $1", want: 1},
		{name: "\\r をはさんだ E の文字列の続き", dialect: "postgres", sql: "SELECT E'a'\r'\\' $2 ', $1", want: 1},
		{name: "3 つ目の E の文字列の続き", dialect: "postgres", sql: "SELECT E'a'\n'b'\n'\\' $2 ', $1", want: 1},
		{name: "改行をはさんだ普通の文字列の続きの \\", dialect: "postgres", sql: "SELECT 'a'\n'\\', $1, '$2'", want: 1},
		{name: "引用符で囲んだ名前の中", dialect: "postgres", sql: `SELECT "a$2""b", $1`, want: 1},
		{name: "行のコメントの中", dialect: "postgres", sql: "SELECT $1 -- $2\n", want: 1},
		{name: "\\r で終わる行のコメント", dialect: "postgres", sql: "SELECT 1 -- $2\r, $1", want: 1},
		{name: "mysql の行のコメントは \\r で終わらない", dialect: "mysql", sql: "SELECT 1 -- ?\r, ? # ?\r, ?", want: 0},
		{name: "入れ子のブロックのコメントの中", dialect: "postgres", sql: "SELECT /* /* $3 */ $2 */ $1", want: 1},
		{name: "ドル引用符の中", dialect: "postgres", sql: "SELECT $$ $2 $$, $tag$ $3 $$ $tag$, $1", want: 1},
		{name: "名前の中の $", dialect: "postgres", sql: "SELECT a$2 FROM t WHERE x = $1", want: 1},
		{name: "閉じていない文字列", dialect: "postgres", sql: "SELECT $1, '$2", want: 1},
		{name: "? は数えない", dialect: "postgres", sql: "SELECT data ? 'a' FROM t", want: 0},
		{name: "mysql の ?", dialect: "mysql", sql: "SELECT ?, ? FROM t", want: 2},
		{name: "mysql の文字列と名前の中", dialect: "mysql", sql: "SELECT '?\\'?', \"?\", `?`, ?", want: 1},
		{name: "mysql のコメントの中", dialect: "mysql", sql: "SELECT ? # ?\n -- ?\n /* ? */ --?", want: 2},
		{name: "mysql は $ を数えない", dialect: "mysql", sql: "SELECT $1", want: 0},
		{name: "mysql の /*/*/ は入れ子にしない", dialect: "mysql", sql: "SELECT 1 /*/*/ , ?", want: 1},
		{name: "mysql の /*/ は閉じではない", dialect: "mysql", sql: "SELECT 1 /*/ ? */ , ?", want: 1},
		{name: "mysql の -- の後の制御文字", dialect: "mysql", sql: "SELECT 1 --\x01 ?\n, ? --\x7f ?\n, ?", want: 2},
		{
			name:    "mysql の -- の後の NBSP はコメントの始まりにしない（utf8mb4 の接続）",
			dialect: "mysql",
			sql:     "SELECT 1 --\u00a0?\n, ?",
			want:    2,
		},
		{name: "mysql の -- の後が記号ならコメントではない", dialect: "mysql", sql: "SELECT 5 --?", want: 1},
		{name: "mysql の実行コメントの中は数える", dialect: "mysql", sql: "SELECT 1 /*! , ? */", want: 1},
		{
			name:    "mysql の版の番号付きの実行コメントの中も数える",
			dialect: "mysql",
			sql:     "SELECT id FROM t /*!80000 FORCE INDEX (PRIMARY) */ WHERE id = ? /*!80400 AND x = ? */",
			want:    2,
		},
		{name: "mysql の未来の版の実行コメントも数える", dialect: "mysql", sql: "SELECT 1 /*!99999 , ? */", want: 1},
		{name: "mysql の実行コメントの中のコメント", dialect: "mysql", sql: "SELECT 1 /*! /* ? */ , ? */ + ?", want: 2},
		{name: "mysql の実行コメントの中の文字列の */", dialect: "mysql", sql: "SELECT 1 /*! , '*/ ?', ? */", want: 1},
		{
			name:    "mysql の実行コメントの閉じの直後の *",
			dialect: "mysql",
			sql:     "SELECT /*! STRAIGHT_JOIN */* FROM t WHERE id = ?",
			want:    1,
		},
		{name: "mysql の実行コメントの閉じの直後の *?", dialect: "mysql", sql: "SELECT 1 /*!80400 +?*/*?", want: 2},
		{name: "mysql のオプティマイザのヒントは数えない", dialect: "mysql", sql: "SELECT /*+ ? */ ?", want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, n := range []int{tt.want, tt.want + 1} {
				p := validParams()
				p.Dialect = tt.dialect
				p.SQLFlows = []domain.SQLFlowParams{flow("q", "1", tt.sql, texts(n)...)}

				_, err := domain.NewBuildSetting(p)

				var want []wantErr
				if n != tt.want {
					want = []wantErr{{"sqlFlows[0].params", domain.ErrSQLFlowParamCount}}
				}

				assertFieldErrors(t, err, want)
			}
		})
	}
}

func TestBuildSettingSQLFlowsAccessors(t *testing.T) {
	t.Parallel()

	p := validParams()
	p.SQLFlows = []domain.SQLFlowParams{
		flow("未請求", "1_0_25", designSQL, domain.SQLParamText("7")),
		flow("null", "1", "SELECT $1", domain.SQLParamNull()),
	}

	s, err := domain.NewBuildSetting(p)
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	p.SQLFlows[0].Params[0] = domain.SQLParamText("9")

	flows := s.SQLFlows()
	if len(flows) != 2 {
		t.Fatalf("len(SQLFlows) = %d, want 2", len(flows))
	}

	f := flows[0]
	if f.Name() != "未請求" || f.SQL() != designSQL || f.Version().String() != "1.0.25" {
		t.Errorf("flow = %q %q %q", f.Name(), f.Version(), f.SQL())
	}

	if got := f.Params(); len(got) != 1 || got[0].IsNull() || got[0].Text() != "7" {
		t.Errorf("params = %+v, want [7]", got)
	}

	if got := flows[1].Params(); len(got) != 1 || !got[0].IsNull() || got[0].Text() != "" {
		t.Errorf("params = %+v, want [NULL]", got)
	}

	f.Params()[0] = domain.SQLParamNull()
	flows[0] = flows[1]

	if got := s.SQLFlows()[0].Params()[0]; got.IsNull() || got.Text() != "7" {
		t.Errorf("params after changing the copies = %+v, want 7", got)
	}
}

func TestBuildSettingCheckSQLFlowVersions(t *testing.T) {
	t.Parallel()

	ms := migrationsOf(t, "1.0.15", "1_0_25")

	tests := []struct {
		name     string
		versions []string
		want     []wantErr
	}{
		{name: "SQL の動きが無い"},
		{name: "書き方の違う同じ版", versions: []string{"1.0.25", "1_0_15", "1.0.25.0"}},
		{
			name:     "無い版を全部返す",
			versions: []string{"1.0.25", "1.0.16", "2"},
			want: []wantErr{
				{"sqlFlows[1].version", domain.ErrSQLFlowVersionNotFound},
				{"sqlFlows[2].version", domain.ErrSQLFlowVersionNotFound},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			for i, v := range tt.versions {
				p.SQLFlows = append(p.SQLFlows, flow(strings.Repeat("q", i+1), v, "SELECT 1"))
			}

			s, err := domain.NewBuildSetting(p)
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			assertFieldErrors(t, s.CheckSQLFlowVersions(ms), tt.want)
		})
	}
}

func TestDialectParamMarker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		dialect domain.Dialect
		want    string
	}{
		{dialect: domain.DialectPostgres, want: "$"},
		{dialect: domain.DialectMySQL, want: "?"},
		{dialect: domain.Dialect("oracle"), want: ""},
	}
	for _, tt := range tests {
		if got := tt.dialect.ParamMarker(); got != tt.want {
			t.Errorf("%s: ParamMarker() = %q, want %q", tt.dialect, got, tt.want)
		}
	}
}

func migrationsOf(t *testing.T, versions ...string) domain.Migrations {
	t.Helper()

	ms := make([]domain.Migration, 0, len(versions))
	for _, v := range versions {
		m, err := domain.NewMigration(domain.MigrationParams{File: "V" + v + "__x.sql", Version: v})
		if err != nil {
			t.Fatalf("NewMigration: %v", err)
		}

		ms = append(ms, m)
	}

	migrations, err := domain.NewMigrations(ms)
	if err != nil {
		t.Fatalf("NewMigrations: %v", err)
	}

	return migrations
}

// assertFieldErrors は、err が want の項目と誤りの種類を、この順に持つことを確かめる。
func assertFieldErrors(t *testing.T, err error, want []wantErr) {
	t.Helper()

	var got []wantErr

	if err != nil {
		var joined interface{ Unwrap() []error }
		if !errors.As(err, &joined) {
			t.Fatalf("err = %v, want joined errors", err)
		}

		for _, e := range joined.Unwrap() {
			var fe *domain.FieldError
			if !errors.As(e, &fe) {
				t.Fatalf("err = %v, want *FieldError", e)
			}

			got = append(got, wantErr{field: fe.Field, err: fe.Err})
		}
	}

	if len(got) != len(want) {
		t.Fatalf("errors = %v, want %v", got, want)
	}

	for i := range want {
		if got[i].field != want[i].field || !errors.Is(got[i].err, want[i].err) {
			t.Errorf("errors[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func flow(name, version, sql string, params ...domain.SQLParam) domain.SQLFlowParams {
	return domain.SQLFlowParams{Name: name, Version: version, SQL: sql, Params: params}
}

func texts(n int) []domain.SQLParam {
	ps := make([]domain.SQLParam, n)
	for i := range ps {
		ps[i] = domain.SQLParamText("1")
	}

	return ps
}
