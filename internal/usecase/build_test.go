package usecase_test

import (
	"context"
	"errors"
	"fmt"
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
	errProvide        = errors.New("provide failed")
	errRelease        = errors.New("release failed")
	errReadSchema     = errors.New("read schema failed")
	errLocated        = errors.New("located")
)

type fakeReader struct {
	setting  domain.BuildSetting
	err      error
	gotPaths []string
	// gotLocates は、Locate に渡されたパスと誤りを「<パス> <誤り>」の形で持つ。
	gotLocates []string
}

// Locate は、渡された誤りを errLocated で包んで返す。
func (f *fakeReader) Locate(_ context.Context, path string, err error) error {
	f.gotLocates = append(f.gotLocates, path+" "+err.Error())

	return fmt.Errorf("%w: %w", errLocated, err)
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

// fakeSchemaReader は、スキーマを読んだ DB の接続先（パスワードを除いたもの）を記録する。
type fakeSchemaReader struct {
	err     error
	gotURLs []string
}

func (f *fakeSchemaReader) Read(_ context.Context, url domain.DatabaseURL) (domain.Schema, error) {
	f.gotURLs = append(f.gotURLs, url.String())

	return domain.Schema{}, f.err
}

// password は、テストの接続先のパスワード。
const password = "secret"

// fakeProvider は、頼まれた DB を「<種類> <版> <接続先>」の形で記録し、後片付けの回数と、そのときの ctx の誤りを記録する。
type fakeProvider struct {
	provideErr error
	releaseErr error
	gotCalls   []string
	released   int
	// releaseCtxErr は、後片付けのときの ctx.Err()。
	releaseCtxErr error
}

func (f *fakeProvider) Provide(_ context.Context, req usecase.DatabaseRequest) (usecase.Database, error) {
	f.gotCalls = append(f.gotCalls, strings.Join([]string{string(req.Dialect), req.Version, req.URL.String()}, " "))
	if f.provideErr != nil {
		return usecase.Database{}, f.provideErr
	}

	return usecase.Database{URL: req.URL, Release: func(ctx context.Context) error {
		f.released++
		f.releaseCtxErr = ctx.Err()

		return f.releaseErr
	}}, nil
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
	withFlow := func(version string) *domain.BuildSetting {
		t.Helper()

		s, flowErr := domain.NewBuildSetting(domain.BuildSettingParams{
			BaseDir:          "/repo",
			MigrationsDir:    "db/migration",
			MigrationsFormat: "flyway",
			Dialect:          "postgres",
			OutputDir:        "erv-site",
			SQLFlows:         []domain.SQLFlowParams{{Name: "q", Version: version, SQL: "SELECT 1"}},
		})
		if flowErr != nil {
			t.Fatalf("NewBuildSetting: %v", flowErr)
		}

		return &s
	}

	tests := []struct {
		name               string
		setting            *domain.BuildSetting
		wantLocates        []string
		readErr            error
		readMigrationsErr  error
		writeErr           error
		provideErr         error
		releaseErr         error
		readSchemaErr      error
		want               usecase.BuildOutput
		wantErr            error
		wantMigrationCalls []string
		wantProvideCalls   []string
		wantWriteCalls     []string
		wantSchemaReads    int
		wantReleased       int
	}{
		{
			name: "設定とマイグレーションを読んで書き出す",
			want: usecase.BuildOutput{
				MigrationsPath: "/repo/db/migration",
				VersionCount:   2,
				OutputPath:     "/repo/erv-site",
			},
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantWriteCalls:     []string{"/repo/erv-site"},
			wantSchemaReads:    1,
			wantReleased:       1,
		},
		{
			name:    "SQL の動きの版がマイグレーションにあれば書き出す",
			setting: withFlow("2.0"),
			want: usecase.BuildOutput{
				MigrationsPath: "/repo/db/migration",
				VersionCount:   2,
				OutputPath:     "/repo/erv-site",
			},
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantWriteCalls:     []string{"/repo/erv-site"},
			wantSchemaReads:    1,
			wantReleased:       1,
		},
		{
			name:    "SQL の動きの版がマイグレーションに無ければ、設定の場所を付けて返し、DB を用意しない",
			setting: withFlow("3"),
			wantErr: errLocated,
			wantLocates: []string{
				"conf/erv.yaml sqlFlows[0].version: " + domain.ErrSQLFlowVersionNotFound.Error(),
			},
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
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
			name:               "書き出しの誤りを返し、DB は消す",
			writeErr:           errWrite,
			wantErr:            errWrite,
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantWriteCalls:     []string{"/repo/erv-site"},
			wantSchemaReads:    1,
			wantReleased:       1,
		},
		{
			name:               "スキーマを読めないと書き出さず、DB は消す",
			readSchemaErr:      errReadSchema,
			wantErr:            errReadSchema,
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantSchemaReads:    1,
			wantReleased:       1,
		},
		{
			name:               "DB を用意できないと書き出さない",
			provideErr:         errProvide,
			wantErr:            errProvide,
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
		},
		{
			name:               "DB を消せない誤りを返す",
			releaseErr:         errRelease,
			wantErr:            errRelease,
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantWriteCalls:     []string{"/repo/erv-site"},
			wantSchemaReads:    1,
			wantReleased:       1,
		},
		{
			name:               "書き出しと後片付けの誤りを両方返す",
			writeErr:           errWrite,
			releaseErr:         errRelease,
			wantErr:            errRelease,
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantWriteCalls:     []string{"/repo/erv-site"},
			wantSchemaReads:    1,
			wantReleased:       1,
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
			docker := &fakeProvider{provideErr: tt.provideErr, releaseErr: tt.releaseErr}
			schemas := &fakeSchemaReader{err: tt.readSchemaErr}
			u := usecase.NewBuildUsecase(
				reader,
				usecase.MigrationReaders{Flyway: migrationReader},
				usecase.DatabaseProviders{Docker: docker, Server: &fakeProvider{}},
				schemas,
				writer,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "conf/erv.yaml"})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("output = %+v, want %+v", got, tt.want)
			}

			assertCalls(t, "read paths", reader.gotPaths, []string{"conf/erv.yaml"})
			assertCalls(t, "locates", reader.gotLocates, tt.wantLocates)
			assertCalls(t, "migration calls", migrationReader.gotCalls, tt.wantMigrationCalls)
			assertCalls(t, "write paths", writer.gotPaths, tt.wantWriteCalls)
			assertCalls(t, "provide calls", docker.gotCalls, tt.wantProvideCalls)

			assertCount(t, "schema reads", len(schemas.gotURLs), tt.wantSchemaReads)
			assertDatabaseUse(t, err, tt.writeErr, docker.released, tt.wantReleased)
		})
	}
}

func TestBuildUsecaseBuildPicksDatabaseProvider(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		url        string
		version    string
		wantDocker []string
		wantServer []string
		// wantSchema は、スキーマを読んだ接続先。用意した DB（fakeProvider は頼まれた接続先をそのまま返す）を読む。
		wantSchema []string
	}{
		{
			name:       "接続先が無ければ Docker で既定の版を立てる",
			wantDocker: []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantSchema: []string{""},
		},
		{
			name:       "版を選ぶ",
			version:    "17.12-alpine3.24",
			wantDocker: []string{"postgres 17.12-alpine3.24 "},
			wantSchema: []string{""},
		},
		{
			name:       "接続先があれば Docker を使わない",
			url:        "postgres://erv:" + password + "@db.example.com/app",
			wantServer: []string{"postgres  postgres://db.example.com/app"},
			wantSchema: []string{"postgres://db.example.com/app"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir:          "/repo",
				MigrationsDir:    "db",
				MigrationsFormat: "flyway",
				Dialect:          "postgres",
				DatabaseURL:      tt.url,
				DatabaseVersion:  tt.version,
				OutputDir:        "erv-site",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			docker, server, schemas := &fakeProvider{}, &fakeProvider{}, &fakeSchemaReader{}
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1")}},
				usecase.DatabaseProviders{Docker: docker, Server: server},
				schemas,
				&fakeWriter{},
			)

			if _, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"}); err != nil {
				t.Fatalf("err = %v", err)
			}

			assertCalls(t, "docker calls", docker.gotCalls, tt.wantDocker)
			assertCalls(t, "server calls", server.gotCalls, tt.wantServer)
			assertCalls(t, "schema reads", schemas.gotURLs, tt.wantSchema)

			if docker.released+server.released != 1 {
				t.Errorf("released = %d + %d, want 1", docker.released, server.released)
			}
		})
	}
}

// cancelingWriter は、書き出しの途中で ctx が切れた（SIGINT を受けた）ときを模す。
type cancelingWriter struct {
	cancel context.CancelFunc
}

func (w *cancelingWriter) Write(context.Context, string) error {
	w.cancel()

	return nil
}

func TestBuildUsecaseBuildReleasesAfterCancel(t *testing.T) {
	t.Parallel()

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres", OutputDir: "out",
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	docker := &fakeProvider{}
	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1")}},
		usecase.DatabaseProviders{Docker: docker, Server: &fakeProvider{}},
		&fakeSchemaReader{},
		&cancelingWriter{cancel: cancel},
	)

	if _, err := u.Build(ctx, usecase.BuildInput{ConfigPath: "erv.yaml"}); err != nil {
		t.Fatalf("err = %v", err)
	}

	if docker.released != 1 || docker.releaseCtxErr != nil {
		t.Errorf("released = %d, release ctx err = %v, want 1 and nil", docker.released, docker.releaseCtxErr)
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
				usecase.DatabaseProviders{Docker: &fakeProvider{}, Server: &fakeProvider{}},
				&fakeSchemaReader{},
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

func assertDatabaseUse(t *testing.T, err, writeErr error, released, wantReleased int) {
	t.Helper()

	if writeErr != nil && !errors.Is(err, writeErr) {
		t.Errorf("err = %v, want also %v", err, writeErr)
	}

	if released != wantReleased {
		t.Errorf("released = %d, want %d", released, wantReleased)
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

func assertCount(t *testing.T, name string, got, want int) {
	t.Helper()

	if got != want {
		t.Errorf("%s = %d, want %d", name, got, want)
	}
}
