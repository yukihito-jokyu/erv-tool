package usecase_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	errRead           = errors.New("read failed")
	errReadMigrations = errors.New("read migrations failed")
	errWrite          = errors.New("write failed")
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

type fakeMigrationReader struct {
	migrations domain.Migrations
	err        error
	// gotCalls は、受け取ったフォルダと DB の種類とパスを「<フォルダ> <種類> <パス>...」の形で持つ。
	gotCalls []string
}

func (f *fakeMigrationReader) Read(_ context.Context, src usecase.MigrationSource) (domain.Migrations, error) {
	f.gotCalls = append(f.gotCalls, strings.Join(append([]string{src.Dir, string(src.Dialect)}, src.Paths...), " "))

	return f.migrations, f.err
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

	migrations := newMigrations(t, "1", "2")

	tests := []struct {
		name               string
		setting            *domain.BuildSetting
		readErr            error
		readMigrationsErr  error
		writeErr           error
		want               usecase.BuildOutput
		wantErr            error
		wantMigrationCalls []string
		wantWriteCalls     []string
	}{
		{
			name: "設定とマイグレーションを読んで書き出す",
			want: usecase.BuildOutput{
				MigrationsPath: "/repo/db/migration",
				VersionCount:   2,
				OutputPath:     "/repo/erv-site",
			},
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantWriteCalls:     []string{"/repo/erv-site"},
		},
		{
			name:    "設定を読めないとマイグレーションを読まず書き出さない",
			readErr: errRead,
			wantErr: errRead,
		},
		{
			name:    "形式に合う読み手が無ければ、マイグレーションを読まず書き出さない",
			setting: &domain.BuildSetting{},
			wantErr: domain.ErrUnsupportedMigrationFormat,
		},
		{
			name:               "マイグレーションを読めないと書き出さない",
			readMigrationsErr:  errReadMigrations,
			wantErr:            errReadMigrations,
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
		},
		{
			name:               "書き出しの誤りを返す",
			writeErr:           errWrite,
			wantErr:            errWrite,
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantWriteCalls:     []string{"/repo/erv-site"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reader := &fakeReader{setting: setting, err: tt.readErr}
			if tt.setting != nil {
				reader.setting = *tt.setting
			}

			migrationReader := &fakeMigrationReader{migrations: migrations, err: tt.readMigrationsErr}
			writer := &fakeWriter{err: tt.writeErr}
			u := usecase.NewBuildUsecase(reader, usecase.MigrationReaders{Flyway: migrationReader}, writer)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "conf/erv.yaml"})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("output = %+v, want %+v", got, tt.want)
			}

			assertCalls(t, "read paths", reader.gotPaths, []string{"conf/erv.yaml"})
			assertCalls(t, "migration calls", migrationReader.gotCalls, tt.wantMigrationCalls)
			assertCalls(t, "write paths", writer.gotPaths, tt.wantWriteCalls)
		})
	}
}

func TestBuildUsecaseBuildPicksMigrationReader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		format            string
		dialect           string
		wantFlywayDirs    []string
		wantGolangMigrate []string
		wantGoose         []string
		wantLiquibase     []string
		paths             []string
		wantPrisma        []string
		wantDeclarative   []string
		wantVersionCount  int
	}{
		{format: "flyway", dialect: "postgres", wantFlywayDirs: []string{"/repo/db postgres"}, wantVersionCount: 1},
		{
			format: "golang-migrate", dialect: "mysql",
			wantGolangMigrate: []string{"/repo/db mysql"}, wantVersionCount: 2,
		},
		{format: "goose", dialect: "postgres", wantGoose: []string{"/repo/db postgres"}, wantVersionCount: 3},
		{format: "liquibase", dialect: "mysql", wantLiquibase: []string{"/repo/db mysql"}, wantVersionCount: 4},
		{format: "prisma", dialect: "postgres", wantPrisma: []string{"/repo/db postgres"}, wantVersionCount: 5},
		{
			format: "declarative", dialect: "postgres", paths: []string{"schema.sql", "db"},
			wantDeclarative: []string{"/repo/db postgres schema.sql db"}, wantVersionCount: 6,
		},
	}
	for _, tt := range tests {
		t.Run(tt.format, func(t *testing.T) {
			t.Parallel()

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir:          "/repo",
				MigrationsDir:    "db",
				MigrationsFormat: tt.format,
				MigrationsPaths:  tt.paths,
				Dialect:          tt.dialect,
				OutputDir:        "erv-site",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			flyway := &fakeMigrationReader{migrations: newMigrations(t, "1")}
			golangMigrate := &fakeMigrationReader{migrations: newMigrations(t, "1", "2")}
			goose := &fakeMigrationReader{migrations: newMigrations(t, "1", "2", "3")}
			liquibase := &fakeMigrationReader{migrations: newMigrations(t, "1", "2", "3", "4")}
			prisma := &fakeMigrationReader{migrations: newMigrations(t, "1", "2", "3", "4", "5")}
			declarative := &fakeMigrationReader{migrations: newMigrations(t, "1", "2", "3", "4", "5", "6")}
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{
					Flyway:        flyway,
					GolangMigrate: golangMigrate,
					Goose:         goose,
					Liquibase:     liquibase,
					Prisma:        prisma,
					Declarative:   declarative,
				},
				&fakeWriter{},
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got.VersionCount != tt.wantVersionCount {
				t.Errorf("VersionCount = %d, want %d", got.VersionCount, tt.wantVersionCount)
			}

			assertCalls(t, "flyway calls", flyway.gotCalls, tt.wantFlywayDirs)
			assertCalls(t, "golang-migrate calls", golangMigrate.gotCalls, tt.wantGolangMigrate)
			assertCalls(t, "goose calls", goose.gotCalls, tt.wantGoose)
			assertCalls(t, "liquibase calls", liquibase.gotCalls, tt.wantLiquibase)
			assertCalls(t, "prisma calls", prisma.gotCalls, tt.wantPrisma)
			assertCalls(t, "declarative calls", declarative.gotCalls, tt.wantDeclarative)
		})
	}
}

func newMigrations(t *testing.T, versions ...string) domain.Migrations {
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

func assertCalls(t *testing.T, name string, got, want []string) {
	t.Helper()

	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}
