package cli

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var errBuild = errors.New("disk full")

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
			wantStdout:  "erv build: read 11 versions from db/migration\nerv build: wrote out/site\n",
			wantConfigs: []string{"erv.yaml"},
		},
		{
			name:        "--config で設定ファイルを変える",
			args:        []string{"build", "--config", "conf/x.yaml"},
			wantCode:    ExitOK,
			wantStdout:  "erv build: read 11 versions from db/migration\nerv build: wrote out/site\n",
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
				out: usecase.BuildOutput{MigrationsPath: "db/migration", VersionCount: 11, OutputPath: "out/site"},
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
