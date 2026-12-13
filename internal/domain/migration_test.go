package domain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestParseMigrationVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		text     string
		wantText string
		wantErr  error
	}{
		{name: "1つの数", text: "1", wantText: "1"},
		{name: "_ で区切る", text: "1_0_15", wantText: "1.0.15"},
		{name: ". で区切る", text: "1.0.15", wantText: "1.0.15"},
		{name: "_ と . を混ぜる", text: "1_0.15", wantText: "1.0.15"},
		{name: "先頭の 0 は書かれたとおり残す", text: "001", wantText: "001"},
		{name: "日時の 14 桁", text: "20240101120000", wantText: "20240101120000"},
		{name: "uint64 の最大", text: "18446744073709551615", wantText: "18446744073709551615"},
		{name: "uint64 を超える", text: "18446744073709551616", wantErr: domain.ErrMigrationVersionTooLarge},
		{name: "空", text: "", wantErr: domain.ErrMigrationVersionInvalid},
		{name: "数でない", text: "1a", wantErr: domain.ErrMigrationVersionInvalid},
		{name: "区切りが続く", text: "1__2", wantErr: domain.ErrMigrationVersionInvalid},
		{name: "区切りで終わる", text: "1.", wantErr: domain.ErrMigrationVersionInvalid},
		{name: "区切りで始まる", text: "_1", wantErr: domain.ErrMigrationVersionInvalid},
		{name: "符号", text: "+1", wantErr: domain.ErrMigrationVersionInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.ParseMigrationVersion(tt.text)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if got.String() != tt.wantText {
				t.Errorf("String() = %q, want %q", got.String(), tt.wantText)
			}
		})
	}
}

func TestMigrationVersionCompare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a, b string
		want int
	}{
		{name: "9 は 10 より前", a: "1_0_9", b: "1_0_10", want: -1},
		{name: "部分ごとに数で比べる", a: "2", b: "1.99", want: 1},
		{name: "_ と . は同じ版", a: "1_0_1", b: "1.0.1", want: 0},
		{name: "先頭の 0 を無視する", a: "001", b: "1", want: 0},
		{name: "末尾の 0 の部分を無視する", a: "1", b: "1.0.0", want: 0},
		{name: "短い方が前", a: "1", b: "1.0.1", want: -1},
		{name: "途中の 0 は残す", a: "1.0.1", b: "1.1", want: -1},
		{name: "0 と 0.0 は同じ版", a: "0", b: "0.0", want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			a := mustVersion(t, tt.a)
			b := mustVersion(t, tt.b)

			if got := a.Compare(b); got != tt.want {
				t.Errorf("Compare(%s, %s) = %d, want %d", tt.a, tt.b, got, tt.want)
			}

			if got := b.Compare(a); got != -tt.want {
				t.Errorf("Compare(%s, %s) = %d, want %d", tt.b, tt.a, got, -tt.want)
			}
		})
	}
}

func TestNewMigration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		params domain.MigrationParams
		// wantLines は、文が始まるファイルの中の行。
		wantLines []int
	}{
		{
			name:      "流す文が無い",
			params:    domain.MigrationParams{File: "m/V1__a.sql", Version: "1", Name: "a", Description: "説明"},
			wantLines: []int{},
		},
		{
			name: "流す文を順に持ち、行が無ければどの文も 1 行目から",
			params: domain.MigrationParams{
				File: "m/1_a.sql", Version: "1", Name: "a",
				Statements: []string{"CREATE TABLE a (id int);", "CREATE FUNCTION f() ...;\nEND;"},
			},
			wantLines: []int{1, 1},
		},
		{
			name: "文ごとに、ファイルの中で始まる行を持つ",
			params: domain.MigrationParams{
				File: "m/V1__a.sql", Version: "1",
				Statements:     []string{"CREATE TABLE a (id int);\n\n", "CREATE TABLE b (id int);\n"},
				StatementLines: []int{1, 3},
			},
			wantLines: []int{1, 3},
		},
		{
			name: "1 つのトランザクションで囲んで流す版",
			params: domain.MigrationParams{
				File: "m/V1__a.sql", Version: "1",
				Statements:    []string{"CREATE TABLE a (id int);\n", "LOCK TABLE a;\n"},
				InTransaction: true,
			},
			wantLines: []int{1, 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewMigration(tt.params)
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got.File() != tt.params.File || got.Version().String() != tt.params.Version ||
				got.Name() != tt.params.Name || got.Description() != tt.params.Description ||
				!slices.Equal(got.Statements(), tt.params.Statements) ||
				!slices.Equal(got.StatementLines(), tt.wantLines) ||
				got.InTransaction() != tt.params.InTransaction {
				t.Errorf("got %+v, want %+v and lines %v", got, tt.params, tt.wantLines)
			}
		})
	}
}

func TestMigrationStatementsAreCopied(t *testing.T) {
	t.Parallel()

	in := []string{"SELECT 1;"}

	m, err := domain.NewMigration(domain.MigrationParams{File: "m/1_a.sql", Version: "1", Statements: in})
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	in[0] = "DROP TABLE a;"
	m.Statements()[0] = "DROP TABLE b;"

	if got := m.Statements(); !slices.Equal(got, []string{"SELECT 1;"}) {
		t.Errorf("Statements() = %q, want [\"SELECT 1;\"]", got)
	}
}

func TestNewMigrationInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		params  domain.MigrationParams
		wantErr error
		want    string
	}{
		{
			name:    "ファイルが無い",
			params:  domain.MigrationParams{Version: "1", Name: "a"},
			wantErr: domain.ErrMigrationFileRequired,
			want:    "migration: file is required",
		},
		{
			name:    "版の誤りにファイルを付ける",
			params:  domain.MigrationParams{File: "m/V1x__a.sql", Version: "1x", Name: "a"},
			wantErr: domain.ErrMigrationVersionInvalid,
			want:    "m/V1x__a.sql: migration: version must be numbers separated by . or _",
		},
		{
			name: "文の行の数が文の数と違う",
			params: domain.MigrationParams{
				File:           "m/V1__a.sql",
				Version:        "1",
				Statements:     []string{"SELECT 1;", "SELECT 2;"},
				StatementLines: []int{1},
			},
			wantErr: domain.ErrMigrationStatementLine,
			want:    "m/V1__a.sql: " + domain.ErrMigrationStatementLine.Error(),
		},
		{
			name: "文の行が 1 より小さい",
			params: domain.MigrationParams{
				File: "m/V1__a.sql", Version: "1", Statements: []string{"SELECT 1;"}, StatementLines: []int{0},
			},
			wantErr: domain.ErrMigrationStatementLine,
			want:    "m/V1__a.sql: " + domain.ErrMigrationStatementLine.Error(),
		},
		{
			name: "文の行が上限より大きい",
			params: domain.MigrationParams{
				File: "m/V1__a.sql", Version: "1", Statements: []string{"SELECT 1;"}, StatementLines: []int{1 << 31},
			},
			wantErr: domain.ErrMigrationStatementLine,
			want:    "m/V1__a.sql: " + domain.ErrMigrationStatementLine.Error(),
		},
		{
			name:    "改行などの見えない文字を含むファイルの名前は引用符で囲む",
			params:  domain.MigrationParams{File: "m/V1x\nV2__b.sql\u200b", Version: "1x", Name: "a"},
			wantErr: domain.ErrMigrationVersionInvalid,
			want:    `"m/V1x\nV2__b.sql\u200b": migration: version must be numbers separated by . or _`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.NewMigration(tt.params)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err.Error() != tt.want {
				t.Errorf("err = %q, want %q", err.Error(), tt.want)
			}
		})
	}
}

func TestNewMigrations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{name: "空", files: map[string]string{}, want: []string{}},
		{
			name: "版の数の順に並べる",
			files: map[string]string{
				"V1_0_10__b.sql": "1_0_10",
				"V1_0_9__a.sql":  "1_0_9",
				"V2__c.sql":      "2",
				"V1_1__d.sql":    "1_1",
			},
			want: []string{"V1_0_9__a.sql", "V1_0_10__b.sql", "V1_1__d.sql", "V2__c.sql"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewMigrations(newMigrations(t, tt.files))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			gotFiles := []string{}
			for _, m := range got.All() {
				gotFiles = append(gotFiles, m.File())
			}

			if !slices.Equal(gotFiles, tt.want) || got.Len() != len(tt.want) {
				t.Errorf("files = %v (len %d), want %v", gotFiles, got.Len(), tt.want)
			}
		})
	}
}

func TestNewMigrationsZeroValue(t *testing.T) {
	t.Parallel()

	valid, err := domain.NewMigration(domain.MigrationParams{File: "V1__a.sql", Version: "1"})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		ms   []domain.Migration
	}{
		{name: "ゼロ値だけ", ms: []domain.Migration{{}}},
		{name: "正しい版に混ざったゼロ値", ms: []domain.Migration{valid, {}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewMigrations(tt.ms)
			if !errors.Is(err, domain.ErrMigrationFileRequired) {
				t.Errorf("err = %v, want ErrMigrationFileRequired", err)
			}

			if got.Len() != 0 {
				t.Errorf("Len() = %d, want 0", got.Len())
			}
		})
	}
}

func TestNewMigrationsDuplicate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name:  "区切りの違う同じ版は重なり",
			files: map[string]string{"V1_0_1__a.sql": "1_0_1", "V1.0.1__b.sql": "1.0.1", "V2__c.sql": "2"},
			want:  []string{"V1.0.1__b.sql, V1_0_1__a.sql: migration: version is duplicated"},
		},
		{
			name: "重なりを版ごとにまとめて全部返す",
			files: map[string]string{
				"V1__a.sql":   "1",
				"V1_0__b.sql": "1_0",
				"V01__c.sql":  "01",
				"V3__d.sql":   "3",
				"V3_0__e.sql": "3.0",
				"V4__f.sql":   "4",
			},
			want: []string{
				"V01__c.sql, V1_0__b.sql, V1__a.sql: migration: version is duplicated",
				"V3_0__e.sql, V3__d.sql: migration: version is duplicated",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.NewMigrations(newMigrations(t, tt.files))
			if !errors.Is(err, domain.ErrMigrationVersionDuplicate) {
				t.Fatalf("err = %v, want ErrMigrationVersionDuplicate", err)
			}

			var ie *domain.InvalidMigrationsError
			if !errors.As(err, &ie) || !slices.Equal(ie.DiagnosticLines(), tt.want) {
				t.Errorf("err = %v, want lines %q", err, tt.want)
			}
		})
	}
}

func TestMigrationDescriptionFromSQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		sql     string
		want    string
		wantErr error
	}{
		{name: "1行", sql: "-- 表を作る。\n\nCREATE TABLE a (id int);\n", want: "表を作る。"},
		{name: "コメントだけで末尾に改行が無い", sql: "-- 何も変えない版です。", want: "何も変えない版です。"},
		{name: "コメントが無ければ空", sql: "CREATE TABLE a (id int);\n", want: ""},
		{name: "空のファイル", sql: "", want: ""},
		{name: "続く行を改行でつなぐ", sql: "-- 1行目\n-- 2行目\nSELECT 1;\n", want: "1行目\n2行目"},
		{name: "空行で切れたら後のコメントは含めない", sql: "-- 説明\n\n-- 別のメモ\nSELECT 1;\n", want: "説明"},
		{name: "文の後のコメントは含めない", sql: "SELECT 1;\n-- 後ろ\n", want: ""},
		{name: "中身の無いコメント行を捨てる", sql: "--\n-- 説明\n--\n-- 続き\n", want: "説明\n続き"},
		{name: "先頭の空行を飛ばす", sql: "\n  \n-- 説明\n", want: "説明"},
		{name: "-- の直後に空白が無い", sql: "--説明\n", want: "説明"},
		{name: "行頭の空白を許す", sql: "  -- 説明\n", want: "説明"},
		{name: "CRLF", sql: "-- 1行目\r\n-- 2行目\r\nSELECT 1;\r\n", want: "1行目\n2行目"},
		{name: "BOM", sql: "\uFEFF-- 説明\n", want: "説明"},
		{name: "1行のブロックコメント", sql: "/* 説明 */\nSELECT 1;\n", want: "説明"},
		{
			name: "複数行のブロックコメントは行頭の * を除く",
			sql:  "/*\n * 1行目\n *\n * 2行目\n */\nSELECT 1;\n",
			want: "1行目\n2行目",
		},
		{name: "/** で始まるブロックコメント", sql: "/** 説明 **/\nSELECT 1;\n", want: "説明"},
		{name: "ブロックコメントの中の空行では切れない", sql: "/* 1行目\n\n2行目 */\nSELECT 1;\n", want: "1行目\n2行目"},
		{name: "ブロックコメントの中の罫線を捨てる", sql: "/* =====\n説明\n===== */\n", want: "説明"},
		{name: "ブロックコメントの後に続く -- も説明", sql: "/* 1行目 */\n-- 2行目\nSELECT 1;\n", want: "1行目\n2行目"},
		{name: "-- の後に続くブロックコメントも説明", sql: "-- 1行目\n/* 2行目 */\n\n-- 別\n", want: "1行目\n2行目"},
		{name: "ブロックコメントの後の同じ行の文", sql: "/* 説明 */ SELECT 1;\n-- 後ろ\n", want: "説明"},
		{name: "閉じていないブロックコメントは最後まで", sql: "/* 1行目\n2行目", want: "1行目\n2行目"},
		{name: "MySQL の実行されるコメントは説明にしない", sql: "/*!40101 SET NAMES utf8 */;\n", want: ""},
		{name: "MySQL のヒントは説明にしない", sql: "/*+ SET_VAR(a=1) */\n", want: ""},
		{name: "-- の後の実行されるコメントで切れる", sql: "-- 説明\n/*!40101 SET NAMES utf8 */;\n", want: "説明"},
		{name: "# の行（MySQL）", sql: "# 1行目\n#2行目\nSELECT 1;\n", want: "1行目\n2行目"},
		{name: "# と -- を混ぜる", sql: "# 1行目\n-- 2行目\n", want: "1行目\n2行目"},
		{name: "# の罫線を捨てる", sql: "#####\n# 説明\n# ----\n", want: "説明"},
		{
			name: "同じ記号の繰り返しだけの罫線の行を捨てる",
			sql:  "-- =====\n-- 説明\n-- -----\n------------\n-- ＝＝＝\n-- 続き\n",
			want: "説明\n続き",
		},
		{name: "文字や数の繰り返しは残す", sql: "-- aaa\n-- 111\n-- == 見出し ==\n", want: "aaa\n111\n== 見出し =="},
		{name: "1文字の記号の行は残す", sql: "-- )\n-- ※\n-- ?\n-- *\n", want: ")\n※\n?\n*"},
		{name: "2文字の繰り返しは残す", sql: "-- ==\n-- **\n", want: "==\n**"},
		{name: "罫線の文字でない記号の繰り返しは残す", sql: "-- ???\n-- ※※※\n-- )))\n", want: "???\n※※※\n)))"},
		{name: "長音と罫線の記号の罫線を捨てる", sql: "-- ーーーー\n-- ━━━\n-- ───\n-- ~~~\n-- 説明\n", want: "説明"},
		{name: "-- に続く - だけの行は罫線として捨てる", sql: "---\n----\n-- 説明\n", want: "説明"},
		{name: "CR だけの改行", sql: "-- 1行目\r-- 2行目\rSELECT 1;\r", want: "1行目\n2行目"},
		{name: "UTF-8 でない", sql: "-- \x82\xa0\nSELECT 1;\n", wantErr: domain.ErrMigrationSQLNotUTF8},
		{name: "説明の後ろでも UTF-8 でなければ誤り", sql: "-- 説明\nSELECT '\xff';\n", wantErr: domain.ErrMigrationSQLNotUTF8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.MigrationDescriptionFromSQL(tt.sql)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func mustVersion(t *testing.T, text string) domain.MigrationVersion {
	t.Helper()

	v, err := domain.ParseMigrationVersion(text)
	if err != nil {
		t.Fatalf("ParseMigrationVersion(%q): %v", text, err)
	}

	return v
}

func newMigrations(t *testing.T, files map[string]string) []domain.Migration {
	t.Helper()

	ms := make([]domain.Migration, 0, len(files))
	for file, version := range files {
		m, err := domain.NewMigration(domain.MigrationParams{File: file, Version: version})
		if err != nil {
			t.Fatalf("NewMigration: %v", err)
		}

		ms = append(ms, m)
	}

	return ms
}
