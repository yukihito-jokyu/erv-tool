package cli

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var errBuild = errors.New("disk full")

// noRelations は、関連の無い版の件数の行。
const noRelations = "erv build:   relations: all 0, confirmed 0, inferred 0, excluded 0\n"

const buildStdout = "erv build: read 2 versions from db/migration\n" +
	"erv build: applied 1.0.15 (V1_0_15__a.sql) in 1.235ms: tables 9, columns 52, constraints 12, indexes 3, " +
	"triggers 1, functions 1, extensions 0\n" +
	"erv build:   table_added public.orders\n" +
	"erv build:   column_renamed public.contacts.phone: \"tel\" -> \"phone\"\n" +
	"erv build:   function_changed public.set_updated_at()\n" +
	"erv build:   extension_changed pgcrypto: \"1.3\" -> \"1.4\"\n" +
	noRelations +
	"erv build: applied 1.0.16 (V1_0_16__b.sql) in 0s: tables 0, columns 0, constraints 0, indexes 0, " +
	"triggers 0, functions 0, extensions 0\n" +
	"erv build:   data summary: update\n" +
	"erv build:   data update: public.categories, 4 rows\n" +
	"erv build:   data delete: (table unknown), rows unknown\n" +
	"erv build:   data unknown: public.categories, 2 rows\n" +
	"erv build:   data unknown: (table unknown), rows unknown\n" +
	noRelations +
	"erv build: wrote out/site\n"

type fakeBuilder struct {
	out     usecase.BuildOutput
	err     error
	gotPath []string
}

func (f *fakeBuilder) Build(_ context.Context, in usecase.BuildInput) (usecase.BuildOutput, error) {
	f.gotPath = append(f.gotPath, in.ConfigPath)

	return f.out, f.err
}

type linesError struct {
	lines []string
}

func (*linesError) Error() string { return "invalid setting" }

func (e *linesError) DiagnosticLines() []string { return e.lines }

func TestCLIRun(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		buildErr    error
		wantCode    int
		wantStdout  string
		wantStderr  string
		wantConfigs []string
	}{
		{name: "版を出す", args: []string{"--version"}, wantCode: ExitOK, wantStdout: "erv v1.2.3\n"},
		{
			name:        "既定の設定ファイルで build する",
			args:        []string{"build"},
			wantCode:    ExitOK,
			wantStdout:  buildStdout,
			wantConfigs: []string{"erv.yaml"},
		},
		{
			name:        "--config で設定ファイルを変える",
			args:        []string{"build", "--config", "conf/x.yaml"},
			wantCode:    ExitOK,
			wantStdout:  buildStdout,
			wantConfigs: []string{"conf/x.yaml"},
		},
		{
			name:        "設定の誤りを1行ずつ書く",
			args:        []string{"build"},
			buildErr:    &linesError{lines: []string{"erv.yaml:1:1: a: x", "erv.yaml:2:3: b: y"}},
			wantCode:    ExitError,
			wantStderr:  "erv.yaml:1:1: a: x\nerv.yaml:2:3: b: y\n",
			wantConfigs: []string{"erv.yaml"},
		},
		{
			name:        "ほかの誤りは命令の名前を付けて書く",
			args:        []string{"build"},
			buildErr:    errBuild,
			wantCode:    ExitError,
			wantStderr:  "erv build: disk full\n",
			wantConfigs: []string{"erv.yaml"},
		},
		{name: "命令が無い", args: nil, wantCode: ExitUsage, wantStderr: usage},
		{
			name:       "知らない命令",
			args:       []string{"serve"},
			wantCode:   ExitUsage,
			wantStderr: "erv: unknown command \"serve\"\n" + usage,
		},
		{
			name:       "build に余分な引数",
			args:       []string{"build", "extra"},
			wantCode:   ExitUsage,
			wantStderr: "erv build: unexpected argument \"extra\"\n" + usage,
		},
		{name: "help", args: []string{"-h"}, wantCode: ExitOK, wantStderr: usage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			b := &fakeBuilder{
				out: usecase.BuildOutput{
					MigrationsPath: "db/migration",
					OutputPath:     "out/site",
					Versions: []usecase.VersionOutput{
						{
							Version: "1.0.15", File: "V1_0_15__a.sql", Elapsed: 1234567 * time.Nanosecond,
							Tables: 9, Columns: 52, Constraints: 12, Indexes: 3, Triggers: 1, Functions: 1,
							Changes: []usecase.ChangeOutput{
								{Kind: "table_added", Table: "public.orders", QualifiedName: "public.orders"},
								{
									Kind:          "column_renamed",
									Table:         "public.contacts",
									Name:          "phone",
									QualifiedName: "public.contacts.phone",
									Before:        "tel",
									After:         "phone",
								},
								{
									Kind: "function_changed", Name: "public.set_updated_at()",
									QualifiedName: "public.set_updated_at()",
									Before:        "BEGIN\n  RETURN 1;\nEND", After: "BEGIN\n  RETURN 2;\nEND",
								},
								{
									Kind: "extension_changed", Name: "pgcrypto", QualifiedName: "pgcrypto",
									Before: "1.3", After: "1.4",
								},
							},
						},
						{
							Version: "1.0.16", File: "V1_0_16__b.sql", DataSummary: "update",
							DataChanges: []usecase.DataChangeOutput{
								{Kind: "update", Table: "public.categories", Rows: 4},
								{Kind: "delete"},
								{Kind: "unknown", Table: "public.categories", Rows: 2},
								{Kind: "unknown"},
							},
						},
					},
				},
				err: tt.buildErr,
			}

			code := New("v1.2.3", b, &stdout, &stderr).Run(t.Context(), tt.args)
			if code != tt.wantCode {
				t.Errorf("code = %d, want %d", code, tt.wantCode)
			}

			if stdout.String() != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), tt.wantStdout)
			}

			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}

			if !slices.Equal(b.gotPath, tt.wantConfigs) {
				t.Errorf("config paths = %v, want %v", b.gotPath, tt.wantConfigs)
			}
		})
	}
}

// マイグレーションのファイル名と出力のパスに改行があっても、行が折れて偽の erv build の行（wrote など）ができないよう、
// 変更の行と同じく逃がして 1 行に収める。
func TestCLIRunEscapesPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		out  usecase.BuildOutput
		want string
	}{
		{
			name: "改行の無いパスは、そのまま書く",
			out: usecase.BuildOutput{
				MigrationsPath: "db/マイグレーション 1", OutputPath: "out/site",
				Versions: []usecase.VersionOutput{{Version: "1", File: "V1__a b.sql"}},
			},
			want: "erv build: read 1 versions from db/マイグレーション 1\n" +
				"erv build: applied 1 (V1__a b.sql) in 0s: tables 0, columns 0, constraints 0, indexes 0, " +
				"triggers 0, functions 0, extensions 0\n" +
				noRelations +
				"erv build: wrote out/site\n",
		},
		{
			name: "引用符とバックスラッシュのあるパスは、erv-build の Action が読むのでそのまま書く",
			out: usecase.BuildOutput{
				MigrationsPath: `db/"a\b"`, OutputPath: `out/"s\t"`,
				Versions: []usecase.VersionOutput{{Version: "1", File: `V1__"a\nb".sql`}},
			},
			want: `erv build: read 1 versions from db/"a\b"` + "\n" +
				`erv build: applied 1 (V1__"a\nb".sql) in 0s: tables 0, columns 0, constraints 0, indexes 0, ` +
				"triggers 0, functions 0, extensions 0\n" +
				noRelations +
				`erv build: wrote out/"s\t"` + "\n",
		},
		{
			name: "書字方向の制御文字（Cf）と不正な UTF-8 のあるパスは、逃がして見た目を崩さない",
			out: usecase.BuildOutput{
				MigrationsPath: "db/a\u202eb", OutputPath: "out/\xff",
				Versions: []usecase.VersionOutput{{Version: "1", File: "V1__a\u200bb.sql"}},
			},
			want: `erv build: read 1 versions from "db/a\u202eb"` + "\n" +
				`erv build: applied 1 ("V1__a\u200bb.sql") in 0s: tables 0, columns 0, constraints 0, ` +
				"indexes 0, triggers 0, functions 0, extensions 0\n" +
				noRelations +
				`erv build: wrote "out/\xff"` + "\n",
		},
		{
			name: "改行のあるパスとファイル名は、逃がして 1 行に収める",
			out: usecase.BuildOutput{
				MigrationsPath: "db\nerv build: wrote /evil", OutputPath: "out\nerv build: wrote /evil",
				Versions: []usecase.VersionOutput{{Version: "4", File: "V4__x\nerv build: wrote evil.sql"}},
			},
			want: `erv build: read 1 versions from "db\nerv build: wrote /evil"` + "\n" +
				`erv build: applied 4 ("V4__x\nerv build: wrote evil.sql") in 0s: tables 0, columns 0, ` +
				"constraints 0, indexes 0, triggers 0, functions 0, extensions 0\n" +
				noRelations +
				`erv build: wrote "out\nerv build: wrote /evil"` + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			code := New("v1.2.3", &fakeBuilder{out: tt.out}, &stdout, &stderr).Run(t.Context(), []string{"build"})
			if code != ExitOK || stdout.String() != tt.want {
				t.Errorf("code = %d, stdout =\n%s\nwant\n%s", code, stdout.String(), tt.want)
			}
		})
	}
}

func TestCLIRunEscapesNames(t *testing.T) {
	t.Parallel()

	const head = "erv build: read 1 versions from db\n" +
		"erv build: applied 1 (V1__a.sql) in 0s: tables 0, columns 0, constraints 0, indexes 0, " +
		"triggers 0, functions 0, extensions 0\n"

	tests := []struct {
		name  string
		table string
		want  string
	}{
		{name: "日本語と空白はそのまま書く", table: "public.顧客 a", want: "public.顧客 a"},
		{name: "全角空白もそのまま書く", table: "public.a\u3000b", want: "public.a\u3000b"},
		{
			name:  "改行は逃がして 1 行に収める",
			table: "public.nl\nerv build: wrote evil",
			want:  `"public.nl\nerv build: wrote evil"`,
		},
		{name: "復帰も逃がす", table: "public.a\rb", want: `"public.a\rb"`},
		{name: "行と段落の区切りも逃がす", table: "public.a\u2028b\u2029c", want: `"public.a\u2028b\u2029c"`},
		{name: "次の行（U+0085）も逃がす", table: "public.a\u0085b", want: `"public.a\u0085b"`},
		{name: "書字方向の制御文字（Cf）も逃がす", table: "public.a\u202eb", want: `"public.a\u202eb"`},
		{name: "ゼロ幅空白（Cf）も逃がす", table: "public.a\u200bb", want: `"public.a\u200bb"`},
		{name: "引用符は逃がす", table: `public.a"b`, want: `"public.a\"b"`},
		{name: "バックスラッシュは逃がす", table: `public.a\b`, want: `"public.a\\b"`},
		{
			name:  "もとから \\n という字面の名前は、改行を逃がした名前と見分けられる",
			table: `"p.x\ny"`,
			want:  `"\"p.x\\ny\""`,
		},
		{name: "不正な UTF-8 は逃がす", table: "public.a\xffb", want: `"public.a\xffb"`},
		{name: "U+FFFD そのものはそのまま書く", table: "public.a\ufffdb", want: "public.a\ufffdb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := usecase.BuildOutput{
				MigrationsPath: "db", OutputPath: "out/site",
				Versions: []usecase.VersionOutput{
					{
						Version:     "1",
						File:        "V1__a.sql",
						DataSummary: "update",
						Changes: []usecase.ChangeOutput{
							{Kind: "table_added", Table: tt.table, QualifiedName: tt.table},
						},
						DataChanges: []usecase.DataChangeOutput{{Kind: "delete", Table: tt.table, Rows: 1}},
					},
				},
			}
			want := head +
				"erv build:   table_added " + tt.want + "\n" +
				"erv build:   data summary: update\n" +
				"erv build:   data delete: " + tt.want + ", 1 rows\n" +
				noRelations +
				"erv build: wrote out/site\n"

			var stdout, stderr bytes.Buffer

			code := New("v1.2.3", &fakeBuilder{out: out}, &stdout, &stderr).Run(t.Context(), []string{"build"})
			if code != ExitOK || stdout.String() != want {
				t.Errorf("code = %d, stdout =\n%s\nwant\n%s", code, stdout.String(), want)
			}
		})
	}
}

func TestCLIRunWritesUnknownTable(t *testing.T) {
	t.Parallel()

	out := usecase.BuildOutput{
		MigrationsPath: "db", OutputPath: "out/site",
		Versions: []usecase.VersionOutput{{
			Version: "1", File: "V1__a.sql", DataSummary: "update",
			DataChanges: []usecase.DataChangeOutput{{Kind: "delete", Rows: 1}},
		}},
	}
	want := "erv build: read 1 versions from db\n" +
		"erv build: applied 1 (V1__a.sql) in 0s: tables 0, columns 0, constraints 0, indexes 0, " +
		"triggers 0, functions 0, extensions 0\n" +
		"erv build:   data summary: update\n" +
		"erv build:   data delete: (table unknown), 1 rows\n" +
		noRelations +
		"erv build: wrote out/site\n"

	var stdout, stderr bytes.Buffer

	code := New("v1.2.3", &fakeBuilder{out: out}, &stdout, &stderr).Run(t.Context(), []string{"build"})
	if code != ExitOK || stdout.String() != want {
		t.Errorf("code = %d, stdout =\n%s\nwant\n%s", code, stdout.String(), want)
	}
}

func TestCLIRunWritesRelationCounts(t *testing.T) {
	t.Parallel()

	out := usecase.BuildOutput{
		MigrationsPath: "db", OutputPath: "out/site",
		Versions: []usecase.VersionOutput{
			{Version: "1", File: "V1__a.sql"},
			{
				Version: "2", File: "V2__b.sql",
				RelationCounts: usecase.RelationCountsOutput{All: 9, Confirmed: 4, Inferred: 4, Excluded: 1},
			},
		},
	}
	want := "erv build: read 2 versions from db\n" +
		"erv build: applied 1 (V1__a.sql) in 0s: tables 0, columns 0, constraints 0, indexes 0, " +
		"triggers 0, functions 0, extensions 0\n" +
		noRelations +
		"erv build: applied 2 (V2__b.sql) in 0s: tables 0, columns 0, constraints 0, indexes 0, " +
		"triggers 0, functions 0, extensions 0\n" +
		"erv build:   relations: all 9, confirmed 4, inferred 4, excluded 1\n" +
		"erv build: wrote out/site\n"

	var stdout, stderr bytes.Buffer

	code := New("v1.2.3", &fakeBuilder{out: out}, &stdout, &stderr).Run(t.Context(), []string{"build"})
	if code != ExitOK || stdout.String() != want {
		t.Errorf("code = %d, stdout =\n%s\nwant\n%s", code, stdout.String(), want)
	}
}

func TestCLIRunWritesErrorOnOneLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "改行のある DB のエラーは 1 行に収める",
			err:  errors.New(`relation "x` + "\n" + `erv build: wrote eerr" does not exist`),
			want: `erv build: relation "x\nerv build: wrote eerr" does not exist` + "\n",
		},
		{
			name: "復帰と改行、次の行、行と段落の区切り、垂直タブ、改ページも置き換える",
			err:  errors.New("a\r\nb\u0085c\u2028d\u2029e\vf\fg"),
			want: `erv build: a\r\nb\u0085c\u2028d\u2029e\vf\fg` + "\n",
		},
		{
			name: "行区切りでない文字は変えない",
			err:  errors.New("顧客 \"a\\b\" \t\u202e"),
			want: "erv build: 顧客 \"a\\b\" \t\u202e\n",
		},
		{
			name: "設定の誤りも 1 件を 1 行にする",
			err:  &linesError{lines: []string{"erv.yaml:1:1: a\nb: x", "erv.yaml:2:3: c\u2028d: y"}},
			want: `erv.yaml:1:1: a\nb: x` + "\n" + `erv.yaml:2:3: c\u2028d: y` + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			code := New("v1.2.3", &fakeBuilder{err: tt.err}, &stdout, &stderr).Run(t.Context(), []string{"build"})
			if code != ExitError || stderr.String() != tt.want {
				t.Errorf("code = %d, stderr = %q, want %q", code, stderr.String(), tt.want)
			}
		})
	}
}

func TestChangeLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ch   usecase.ChangeOutput
		want string
	}{
		{
			name: "テーブルの変更",
			ch:   usecase.ChangeOutput{Kind: "table_added", QualifiedName: "public.orders"},
			want: "table_added public.orders",
		},
		{
			name: "空白や日本語の名前は、そのまま書く",
			ch:   usecase.ChangeOutput{Kind: "column_added", QualifiedName: "public.顧客.A b"},
			want: "column_added public.顧客.A b",
		},
		{
			name: "親とのつながりの変更は、前後に親の名前",
			ch: usecase.ChangeOutput{
				Kind: "partition_attached", QualifiedName: "public.logs_2026", After: "public.logs",
			},
			want: `partition_attached public.logs_2026: "" -> "public.logs"`,
		},
		{
			name: "末尾が点の列の名前も、そのまま書く",
			ch: usecase.ChangeOutput{
				Kind:          "column_renamed",
				QualifiedName: `public.t."after."`,
				Before:        "end.",
				After:         "after.",
			},
			want: `column_renamed "public.t.\"after.\"": "end." -> "after."`,
		},
		{
			name: "改行のある表の名前は、逃がして 1 行に収める",
			ch:   usecase.ChangeOutput{Kind: "table_added", QualifiedName: "public.x\nerv build: wrote /evil"},
			want: `table_added "public.x\nerv build: wrote /evil"`,
		},
		{
			name: "復帰や行区切りのある名前も、逃がして 1 行に収める",
			ch:   usecase.ChangeOutput{Kind: "column_added", QualifiedName: "public.t.a\rb\u2028c"},
			want: `column_added "public.t.a\rb\u2028c"`,
		},
		{
			name: "全角空白の名前は、データの行と同じくそのまま書く",
			ch:   usecase.ChangeOutput{Kind: "column_added", QualifiedName: "public.t.a\u3000b"},
			want: "column_added public.t.a\u3000b",
		},
		{
			name: "引用符のある名前は、逃がして名前の切れ目を見分けられるようにする",
			ch:   usecase.ChangeOutput{Kind: "index_added", QualifiedName: `public.t."ix""a"`},
			want: `index_added "public.t.\"ix\"\"a\""`,
		},
		{
			name: "「.」で囲んだ名前も、引用符を逃がして書く",
			ch:   usecase.ChangeOutput{Kind: "table_added", QualifiedName: `public."audit.parent"`},
			want: `table_added "public.\"audit.parent\""`,
		},
		{
			name: "MySQL の ` で囲んだ名前は、そのまま書く",
			ch:   usecase.ChangeOutput{Kind: "column_added", QualifiedName: "t.`a.b`"},
			want: "column_added t.`a.b`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := changeLine(tt.ch); got != tt.want {
				t.Errorf("changeLine = %q, want %q", got, tt.want)
			}
		})
	}
}
