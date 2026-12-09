package usecase_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	errRead  = errors.New("read failed")
	errWrite = errors.New("write failed")
)

type fakeReader struct {
	setting  domain.BuildSetting
	err      error
	gotPaths []string
}

func (f *fakeReader) Read(_ context.Context, path string) (domain.BuildSetting, error) {
	f.gotPaths = append(f.gotPaths, path)

	return f.setting, f.err
}

type fakeWriter struct {
	err      error
	gotPaths []string
}

func (f *fakeWriter) Write(_ context.Context, outputPath string) error {
	f.gotPaths = append(f.gotPaths, outputPath)

	return f.err
}

func TestBuildUsecaseBuild(t *testing.T) {
	t.Parallel()

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir:          "/repo",
		MigrationsDir:    "db/migration",
		MigrationsFormat: "flyway",
		Dialect:          "postgres",
		OutputDir:        "erv-site",
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	tests := []struct {
		name           string
		readErr        error
		writeErr       error
		want           usecase.BuildOutput
		wantErr        error
		wantWriteCalls []string
	}{
		{
			name:           "設定を読んで書き出す",
			want:           usecase.BuildOutput{OutputPath: "/repo/erv-site"},
			wantWriteCalls: []string{"/repo/erv-site"},
		},
		{
			name:    "設定を読めないと書き出さない",
			readErr: errRead,
			wantErr: errRead,
		},
		{
			name:           "書き出しの誤りを返す",
			writeErr:       errWrite,
			wantErr:        errWrite,
			wantWriteCalls: []string{"/repo/erv-site"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reader := &fakeReader{setting: setting, err: tt.readErr}
			writer := &fakeWriter{err: tt.writeErr}
			u := usecase.NewBuildUsecase(reader, writer)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "conf/erv.yaml"})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("output = %+v, want %+v", got, tt.want)
			}

			if !slices.Equal(reader.gotPaths, []string{"conf/erv.yaml"}) {
				t.Errorf("read paths = %v, want [conf/erv.yaml]", reader.gotPaths)
			}

			if !slices.Equal(writer.gotPaths, tt.wantWriteCalls) {
				t.Errorf("write paths = %v, want %v", writer.gotPaths, tt.wantWriteCalls)
			}
		})
	}
}
