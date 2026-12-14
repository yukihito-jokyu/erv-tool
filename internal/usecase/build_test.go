package usecase_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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
	errExec           = errors.New("exec failed")
	errConnect        = errors.New("connect failed")
	errClose          = errors.New("close failed")
	errLocated        = errors.New("located")
)

type fakeReader struct {
	setting  domain.BuildSetting
	err      error
	gotPaths []string
	// gotLocates は、Locate に渡されたパスと誤りを「<パス> <誤り>」の形で持つ。
	gotLocates     []string
	records        domain.RelationRecords
	recordsErr     error
	gotRecordPaths []string
	// gotRecordLocates は、LocateRelationRecords に渡されたパスと誤りを「<パス> <誤り>」の形で持つ。
	gotRecordLocates []string
}

func (f *fakeReader) ReadRelationRecords(_ context.Context, path string) (domain.RelationRecords, error) {
	f.gotRecordPaths = append(f.gotRecordPaths, path)

	return f.records, f.recordsErr
}

func (f *fakeReader) LocateRelationRecords(_ context.Context, path string, err error) error {
	f.gotRecordLocates = append(f.gotRecordLocates, path+" "+err.Error())

	return fmt.Errorf("%w: %w", errLocated, err)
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
	err         error
	gotPaths    []string
	gotVersions []string
	gotGroups   []usecase.DiagramGroupOutput
	gotTenants  bool
}

func (f *fakeWriter) Write(_ context.Context, site usecase.Site) error {
	f.gotPaths = append(f.gotPaths, site.OutputPath)
	f.gotVersions = append(f.gotVersions, joinVersions(site.Versions))
	f.gotGroups = site.Groups
	f.gotTenants = site.TenantColumns

	return f.err
}

// step は、fakeDB の時計が、文を 1 つ流すごとに進む時間。
const step = 10 * time.Millisecond

// fakeDB は、MigrationRunner と SchemaReader を兼ねる、DB の手書きのフェイク。
// 流した文を接続先（パスワードを除いたもの）ごとに記録し、スキーマを読むと、その接続先に流した文の数だけテーブルを返す。
// 時計は、文を 1 つ流すごとに step、接続を開く・閉じる・スキーマを読むごとに 1 秒進む。版の時間が流した文だけを測ることを確かめるため。
type fakeDB struct {
	failOn string
	// retryOnFail は、Transaction の中で失敗したら、取り消してから、failOn を外してもう一度流すこと。
	// PostgreSQL が囲んだために断った文を、囲まずに流し直すのをまねる。
	retryOnFail bool
	// changes は、文ごとに、その文が変えた行。
	changes      map[string][]domain.DataChange
	connectErr   error
	closeErr     error
	mysqlVersion domain.MySQLVersion
	readErr      error
	// readErrAt があれば、readErr を返すのは、その回数目に読むときだけ。
	readErrAt int
	// schemas があれば、n 回目に読むときに schemas[n-1] のスキーマを返す。無ければ、流した文ごとにテーブルを 1 つ持たせる。
	schemas []domain.SchemaParams

	clock     time.Time
	executed  map[string][]string
	gotReads  []string
	gotCloses int
	// gotLog は、流した文と、トランザクションの始まり（begin）と終わり（commit・rollback）を、順に並べたもの。
	gotLog []string
}

func (f *fakeDB) Connect(_ context.Context, url domain.DatabaseURL) (usecase.MigrationSession, error) {
	f.clock = f.clock.Add(time.Second)
	if f.connectErr != nil {
		return usecase.MigrationSession{}, f.connectErr
	}

	// changes は、この接続で流した文が変えた行。Transaction が取り消したら、取り消した分を除く。
	var changes []domain.DataChange

	return usecase.MigrationSession{
		MySQLVersion: f.mysqlVersion,
		Exec: func(_ context.Context, sql string, line int) error {
			f.clock = f.clock.Add(step)
			if sql == f.failOn {
				return fmt.Errorf("from line %d: %w", line, errExec)
			}

			f.executed[url.String()] = append(f.executed[url.String()], sql)
			f.gotLog = append(f.gotLog, sql)
			changes = append(changes, f.changes[sql]...)

			return nil
		},
		DataChanges: func() []domain.DataChange { return changes },
		Transaction: func(_ context.Context, run func() error) error {
			f.gotLog = append(f.gotLog, "begin")
			start := len(changes)

			err := run()
			if err != nil {
				f.gotLog = append(f.gotLog, "rollback")
				changes = changes[:start]

				if f.retryOnFail {
					f.failOn = ""

					return run()
				}

				return err
			}

			f.gotLog = append(f.gotLog, "commit")

			return nil
		},
		Close: func(context.Context) error {
			f.clock = f.clock.Add(time.Second)
			f.gotCloses++

			return f.closeErr
		},
	}, nil
}

func (f *fakeDB) Read(_ context.Context, url domain.DatabaseURL) (domain.Schema, error) {
	f.clock = f.clock.Add(time.Second)
	f.gotReads = append(f.gotReads, url.String())

	if f.readErr != nil && (f.readErrAt == 0 || f.readErrAt == len(f.gotReads)) {
		return domain.Schema{}, f.readErr
	}

	if f.schemas != nil {
		return domain.NewSchema(f.schemas[len(f.gotReads)-1])
	}

	tables := make([]domain.TableParams, 0, len(f.executed[url.String()]))
	for i := range f.executed[url.String()] {
		tables = append(tables, domain.TableParams{
			Namespace: "public", Name: fmt.Sprintf("t%d", i), Kind: domain.TableKindTable,
			Columns: []domain.ColumnParams{{Number: 1, Name: "id", Type: "integer"}},
		})
	}

	return domain.NewSchema(domain.SchemaParams{Tables: tables})
}

func (f *fakeDB) now() time.Time {
	return f.clock
}

// password は、テストの接続先のパスワード。
const password = "secret"

// fakeProvider は、頼まれた DB を「<種類> <版> <接続先>」の形で記録し、後片付けの回数と、そのときの ctx の誤りを記録する。
// 接続先を渡されれば、その DB 名を「work<何回目か>」に替えて返し（作業用の DB）、渡されなければ url を返す（Docker で立てたサーバー）。
type fakeProvider struct {
	url        domain.DatabaseURL
	provideErr error
	releaseErr error
	// errAt があれば、provideErr と releaseErr を返すのは、その回数目に用意した DB だけ。
	errAt    int
	gotCalls []string
	released int
	// releaseCtxErr は、後片付けのときの ctx.Err()。
	releaseCtxErr error
}

func (f *fakeProvider) Provide(_ context.Context, req usecase.DatabaseRequest) (usecase.Database, error) {
	f.gotCalls = append(f.gotCalls, strings.Join([]string{string(req.Dialect), req.Version, req.URL.String()}, " "))

	n := len(f.gotCalls)
	fails := f.errAt == 0 || f.errAt == n

	if f.provideErr != nil && fails {
		return usecase.Database{}, f.provideErr
	}

	url := f.url
	if !req.URL.IsZero() {
		url = req.URL.WithDatabase(fmt.Sprintf("work%d", len(f.gotCalls)))
	}

	return usecase.Database{URL: url, Release: func(ctx context.Context) error {
		f.released++
		f.releaseCtxErr = ctx.Err()

		if fails {
			return f.releaseErr
		}

		return nil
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
	twoVersions := []usecase.VersionOutput{
		{
			Version:       "1",
			File:          "V1__x.sql",
			Elapsed:       step,
			Tables:        1,
			Columns:       1,
			Changes:       tablesAdded("t0"),
			Diagram:       diagramAdded("t0"),
			SchemaSummary: "tablesAdded", SummaryTables: 1,
		},
		{
			Version:       "2",
			File:          "V2__x.sql",
			Elapsed:       step,
			Tables:        2,
			Columns:       2,
			Changes:       tablesAdded("t1"),
			Diagram:       diagramAdded("t1"),
			Unchanged:     diagramUnchanged("t0"),
			SchemaSummary: "tablesAdded", SummaryTables: 1,
		},
	}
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
				OutputPath:     "/repo/erv-site",
				Versions:       twoVersions,
			},
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantWriteCalls:     []string{"/repo/erv-site"},
			wantSchemaReads:    2,
			wantReleased:       1,
		},
		{
			name:    "SQL の動きの版がマイグレーションにあれば書き出す",
			setting: withFlow("2.0"),
			want: usecase.BuildOutput{
				MigrationsPath: "/repo/db/migration",
				OutputPath:     "/repo/erv-site",
				Versions:       twoVersions,
			},
			wantMigrationCalls: []string{"/repo/db/migration postgres"},
			wantProvideCalls:   []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantWriteCalls:     []string{"/repo/erv-site"},
			wantSchemaReads:    2,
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
			wantSchemaReads:    2,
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
			wantSchemaReads:    2,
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
			wantSchemaReads:    2,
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
			db := newFakeDB()
			db.readErr = tt.readSchemaErr
			u := usecase.NewBuildUsecase(
				reader,
				usecase.MigrationReaders{Flyway: migrationReader},
				usecase.Databases{Docker: docker, Dialects: dialects(&fakeProvider{}, db)},
				writer,
				db.now,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "conf/erv.yaml"})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			assertOutput(t, got, tt.want)

			assertCalls(t, "read paths", reader.gotPaths, []string{"conf/erv.yaml"})
			assertCalls(t, "locates", reader.gotLocates, tt.wantLocates)
			assertCalls(t, "migration calls", migrationReader.gotCalls, tt.wantMigrationCalls)
			assertCalls(t, "write paths", writer.gotPaths, tt.wantWriteCalls)
			assertCalls(t, "written versions", writer.gotVersions,
				slices.Repeat([]string{joinVersions(twoVersions)}, len(tt.wantWriteCalls)))
			assertCalls(t, "provide calls", docker.gotCalls, tt.wantProvideCalls)

			assertCount(t, "schema reads", len(db.gotReads), tt.wantSchemaReads)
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
		// wantSchema は、スキーマを読んだ接続先。作業用の DB を読む。
		wantSchema []string
	}{
		{
			name:       "接続先が無ければ Docker で既定の版を立て、その上に作業用の DB を作る",
			wantDocker: []string{"postgres " + domain.DefaultPostgresVersion + " "},
			wantServer: []string{"postgres  postgres://127.0.0.1:5432/postgres"},
			wantSchema: []string{"postgres://127.0.0.1:5432/work1"},
		},
		{
			name:       "版を選ぶ",
			version:    "17.12-alpine3.24",
			wantDocker: []string{"postgres 17.12-alpine3.24 "},
			wantServer: []string{"postgres  postgres://127.0.0.1:5432/postgres"},
			wantSchema: []string{"postgres://127.0.0.1:5432/work1"},
		},
		{
			name:       "接続先があれば Docker を使わず、接続先に作業用の DB を作る",
			url:        "postgres://erv:" + password + "@db.example.com/app",
			wantServer: []string{"postgres  postgres://db.example.com/app"},
			wantSchema: []string{"postgres://db.example.com/work1"},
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

			docker, server, db := &fakeProvider{url: dockerURL(t)}, &fakeProvider{}, newFakeDB()
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1")}},
				usecase.Databases{Docker: docker, Dialects: dialects(server, db)},
				&fakeWriter{},
				db.now,
			)

			if _, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"}); err != nil {
				t.Fatalf("err = %v", err)
			}

			assertCalls(t, "docker calls", docker.gotCalls, tt.wantDocker)
			assertCalls(t, "server calls", server.gotCalls, tt.wantServer)
			assertCalls(t, "schema reads", db.gotReads, tt.wantSchema)

			if docker.released != len(tt.wantDocker) || server.released != 1 {
				t.Errorf("released = docker %d, server %d, want %d and 1", docker.released, server.released,
					len(tt.wantDocker))
			}
		})
	}
}

func TestBuildUsecaseBuildSnapshots(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		format      string
		failOn      string
		connectErr  error
		closeErr    error
		want        []usecase.VersionOutput
		wantErr     error
		wantErrText string
		// wantServer は、作業用の DB を頼んだ回数。
		wantServer int
		// wantExecuted は、作業用の DB ごとに流した文。
		wantExecuted map[string][]string
		wantReads    []string
		wantCloses   int
	}{
		{
			name:   "前の版に重ねる形式は、1 つの作業用の DB に版の順に流し、1 つ流すごとに読む",
			format: "flyway",
			want: []usecase.VersionOutput{
				{
					Version:       "1",
					File:          "V1__x.sql",
					Elapsed:       step,
					Tables:        1,
					Columns:       1,
					Changes:       tablesAdded("t0"),
					Diagram:       diagramAdded("t0"),
					SchemaSummary: "tablesAdded", SummaryTables: 1,
				},
				{
					Version: "2", File: "V2__x.sql", Elapsed: 2 * step, Tables: 3, Columns: 3,
					Changes: tablesAdded("t1", "t2"), Diagram: diagramAdded("t1", "t2"),
					Unchanged:     diagramUnchanged("t0"),
					SchemaSummary: "tablesAdded", SummaryTables: 2,
				},
			},
			wantServer:   1,
			wantExecuted: map[string][]string{"postgres://db.example.com/work1": {"a", "b", "c"}},
			wantReads:    []string{"postgres://db.example.com/work1", "postgres://db.example.com/work1"},
			wantCloses:   2,
		},
		{
			name:   "宣言型は、版ごとに新しい作業用の DB に流す",
			format: "declarative",
			want: []usecase.VersionOutput{
				{
					Version:       "1",
					File:          "V1__x.sql",
					Elapsed:       step,
					Tables:        1,
					Columns:       1,
					Changes:       tablesAdded("t0"),
					Diagram:       diagramAdded("t0"),
					SchemaSummary: "tablesAdded", SummaryTables: 1,
				},
				{
					Version:       "2",
					File:          "V2__x.sql",
					Elapsed:       2 * step,
					Tables:        2,
					Columns:       2,
					Changes:       tablesAdded("t1"),
					Diagram:       diagramAdded("t1"),
					Unchanged:     diagramUnchanged("t0"),
					SchemaSummary: "tablesAdded", SummaryTables: 1,
				},
			},
			wantServer: 2,
			wantExecuted: map[string][]string{
				"postgres://db.example.com/work1": {"a"},
				"postgres://db.example.com/work2": {"b", "c"},
			},
			wantReads:  []string{"postgres://db.example.com/work1", "postgres://db.example.com/work2"},
			wantCloses: 2,
		},
		{
			name:         "流せない文があれば、ファイル・版・何番目の文かを付けて止まり、後の版は流さない",
			format:       "flyway",
			failOn:       "c",
			wantErr:      errExec,
			wantErrText:  "apply migration: V2__x.sql: version 2: statement 2 of 2: from line 4: exec failed",
			wantServer:   1,
			wantExecuted: map[string][]string{"postgres://db.example.com/work1": {"a", "b"}},
			wantReads:    []string{"postgres://db.example.com/work1"},
			wantCloses:   2,
		},
		{
			name:         "文が 1 つの版では、何番目の文かを付けない",
			format:       "flyway",
			failOn:       "a",
			wantErr:      errExec,
			wantErrText:  "apply migration: V1__x.sql: version 1: from line 1: exec failed",
			wantServer:   1,
			wantExecuted: map[string][]string{},
			wantCloses:   1,
		},
		{
			name:         "宣言型で流せない版があれば、そこで止まる",
			format:       "declarative",
			failOn:       "a",
			wantErr:      errExec,
			wantErrText:  "apply migration: V1__x.sql: version 1: from line 1: exec failed",
			wantServer:   1,
			wantExecuted: map[string][]string{},
			wantCloses:   1,
		},
		{
			name:         "つなげなければ、ファイルと版を付けて止まる",
			format:       "flyway",
			connectErr:   errConnect,
			wantErr:      errConnect,
			wantErrText:  "apply migration: V1__x.sql: version 1: connect failed",
			wantServer:   1,
			wantExecuted: map[string][]string{},
		},
		{
			name:         "閉じるときの誤り（トランザクションを開いたままなど）で止まる",
			format:       "flyway",
			closeErr:     errClose,
			wantErr:      errClose,
			wantErrText:  "apply migration: V1__x.sql: version 1: close failed",
			wantServer:   1,
			wantExecuted: map[string][]string{"postgres://db.example.com/work1": {"a"}},
			wantCloses:   1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			params := domain.BuildSettingParams{
				BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: tt.format, Dialect: "postgres",
				DatabaseURL: "postgres://erv:" + password + "@db.example.com/app", OutputDir: "out",
			}
			if tt.format == string(domain.MigrationFormatDeclarative) {
				params.MigrationsPaths = []string{"schema.sql"}
			}

			setting, err := domain.NewBuildSetting(params)
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			migrations := newMigrationsOf(
				t,
				map[string][]string{"1": {"a"}, "2": {"b", "c"}},
				map[string][]int{"2": {1, 4}},
			)
			server, writer, db := &fakeProvider{}, &fakeWriter{}, newFakeDB()
			db.failOn, db.connectErr, db.closeErr = tt.failOn, tt.connectErr, tt.closeErr
			reader := &fakeMigrationReader{migrations: migrations}
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: reader, Declarative: reader},
				usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(server, db)},
				writer,
				db.now,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			assertBuildError(t, err, tt.wantErr, tt.wantErrText)

			if !reflect.DeepEqual(got.Versions, tt.want) {
				t.Errorf("versions = %+v, want %+v", got.Versions, tt.want)
			}

			if !maps.EqualFunc(db.executed, tt.wantExecuted, slices.Equal) {
				t.Errorf("executed = %v, want %v", db.executed, tt.wantExecuted)
			}

			assertCalls(t, "schema reads", db.gotReads, tt.wantReads)
			assertCount(t, "closes", db.gotCloses, tt.wantCloses)
			assertCount(t, "work databases", len(server.gotCalls), tt.wantServer)
			assertCount(t, "released work databases", server.released, tt.wantServer)
			assertCount(t, "writes", len(writer.gotPaths), min(len(tt.want), 1))
		})
	}
}

func TestBuildUsecaseBuildInTransaction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// statements と inTransaction は、版ごとの流す文と、1 つのトランザクションで囲むか。
		statements    map[string][]string
		inTransaction map[string]bool
		failOn        string
		wantErr       error
		wantErrText   string
		wantLog       []string
	}{
		{
			name:          "囲む版だけを、文の全部ごと 1 つのトランザクションで流す",
			statements:    map[string][]string{"1": {"a", "b"}, "2": {"c"}},
			inTransaction: map[string]bool{"1": true},
			wantLog:       []string{"begin", "a", "b", "commit", "c"},
		},
		{
			name:          "囲んだ版の文で失敗したら、取り消し、ファイル・版・何番目の文かを付けた誤りを返す",
			statements:    map[string][]string{"1": {"a", "b"}},
			inTransaction: map[string]bool{"1": true},
			failOn:        "b",
			wantErr:       errExec,
			wantErrText:   "apply migration: V1__x.sql: version 1: statement 2 of 2: from line 1: exec failed",
			wantLog:       []string{"begin", "a", "rollback"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres",
				DatabaseURL: "postgres://erv:" + password + "@db.example.com/app", OutputDir: "out",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			db := newFakeDB()
			db.failOn = tt.failOn
			reader := &fakeMigrationReader{migrations: newMigrationsInTransaction(t, tt.statements, tt.inTransaction)}
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: reader},
				usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
				&fakeWriter{},
				db.now,
			)

			_, err = u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			assertBuildError(t, err, tt.wantErr, tt.wantErrText)

			assertCalls(t, "log", db.gotLog, tt.wantLog)
		})
	}
}

func TestBuildUsecaseBuildDataChanges(t *testing.T) {
	t.Parallel()

	change := func(kind domain.DataChangeKind, table string, rows int64) domain.DataChange {
		return newDataChange(t, kind, table, rows)
	}

	tests := []struct {
		name          string
		statements    map[string][]string
		inTransaction map[string]bool
		changes       map[string][]domain.DataChange
		failOn        string
		retryOnFail   bool
		// want は、版ごとの DataSummary と DataChanges。
		want map[string]usecase.VersionOutput
	}{
		{
			name:       "版ごとに、文が変えた行を種類とテーブルの組でまとめる",
			statements: map[string][]string{"1": {"create"}, "2": {"seed1", "seed2"}, "3": {"rename"}},
			changes: map[string][]domain.DataChange{
				"seed1":  {change(domain.DataChangeInsert, "categories", 2)},
				"seed2":  {change(domain.DataChangeInsert, "categories", 2)},
				"rename": {change(domain.DataChangeUpdate, "categories", 4)},
			},
			want: map[string]usecase.VersionOutput{
				"1": {},
				"2": {DataSummary: "insert", DataChanges: []usecase.DataChangeOutput{
					{
						Kind:        "insert",
						Table:       "public.categories",
						TableSchema: "public",
						TableName:   "categories",
						TableLabel:  "categories",
						Rows:        4,
					},
				}},
				"3": {DataSummary: "update", DataChanges: []usecase.DataChangeOutput{
					{
						Kind:        "update",
						Table:       "public.categories",
						TableSchema: "public",
						TableName:   "categories",
						TableLabel:  "categories",
						Rows:        4,
					},
				}},
			},
		},
		{
			name:       "テーブルと行数が分からなければ空と 0 にする",
			statements: map[string][]string{"1": {"truncate", "do"}},
			changes: map[string][]domain.DataChange{
				"truncate": {change(domain.DataChangeDelete, "", 0)},
				"do":       {change(domain.DataChangeUnknown, "", 0)},
			},
			want: map[string]usecase.VersionOutput{
				"1": {DataSummary: "update", DataChanges: []usecase.DataChangeOutput{
					{Kind: "delete"}, {Kind: "unknown"},
				}},
			},
		},
		{
			name:          "取り消して流し直した版は、取り消した分を数えない",
			statements:    map[string][]string{"1": {"seed", "concurrently"}},
			inTransaction: map[string]bool{"1": true},
			changes:       map[string][]domain.DataChange{"seed": {change(domain.DataChangeInsert, "tenants", 1)}},
			failOn:        "concurrently",
			retryOnFail:   true,
			want: map[string]usecase.VersionOutput{
				"1": {DataSummary: "insert", DataChanges: []usecase.DataChangeOutput{
					{
						Kind:        "insert",
						Table:       "public.tenants",
						TableSchema: "public",
						TableName:   "tenants",
						TableLabel:  "tenants",
						Rows:        1,
					},
				}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres",
				DatabaseURL: "postgres://erv:" + password + "@db.example.com/app", OutputDir: "out",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			db := newFakeDB()
			db.changes, db.failOn, db.retryOnFail = tt.changes, tt.failOn, tt.retryOnFail
			reader := &fakeMigrationReader{migrations: newMigrationsInTransaction(t, tt.statements, tt.inTransaction)}
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: reader},
				usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
				&fakeWriter{},
				db.now,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}

			if gotData := dataByVersion(got.Versions); !reflect.DeepEqual(gotData, tt.want) {
				t.Errorf("data = %+v, want %+v", gotData, tt.want)
			}
		})
	}
}

func TestBuildUsecaseBuildDeclarativeFailsOnSecondVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		provideErr   error
		releaseErr   error
		readErr      error
		wantErr      error
		wantErrText  string
		wantExecuted map[string][]string
		wantReads    []string
		wantProvided int
		wantReleased int
	}{
		{
			name:         "2 版目の作業用の DB を用意できなければ、1 版目の DB は返して止まる",
			provideErr:   errProvide,
			wantErr:      errProvide,
			wantErrText:  "provide database: provide failed",
			wantExecuted: map[string][]string{"postgres://db.example.com/work1": {"a"}},
			wantReads:    []string{"postgres://db.example.com/work1"},
			wantProvided: 2,
			wantReleased: 1,
		},
		{
			name:        "2 版目の作業用の DB を返せなければ止まり、書き出さない",
			releaseErr:  errRelease,
			wantErr:     errRelease,
			wantErrText: "release database: release failed",
			wantExecuted: map[string][]string{
				"postgres://db.example.com/work1": {"a"},
				"postgres://db.example.com/work2": {"b", "c"},
			},
			wantReads:    []string{"postgres://db.example.com/work1", "postgres://db.example.com/work2"},
			wantProvided: 2,
			wantReleased: 2,
		},
		{
			name:        "2 版目のスキーマを読めなければ、版を付けて止まり、2 版目の DB も返す",
			readErr:     errReadSchema,
			wantErr:     errReadSchema,
			wantErrText: "read schema: version 2: read schema failed",
			wantExecuted: map[string][]string{
				"postgres://db.example.com/work1": {"a"},
				"postgres://db.example.com/work2": {"b", "c"},
			},
			wantReads:    []string{"postgres://db.example.com/work1", "postgres://db.example.com/work2"},
			wantProvided: 2,
			wantReleased: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir:          "/repo",
				MigrationsDir:    "db",
				MigrationsFormat: "declarative",
				MigrationsPaths:  []string{"schema.sql"},
				Dialect:          "postgres",
				DatabaseURL:      "postgres://erv:" + password + "@db.example.com/app",
				OutputDir:        "out",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			reader := &fakeMigrationReader{
				migrations: newMigrationsOf(t, map[string][]string{"1": {"a"}, "2": {"b", "c"}}, nil),
			}
			server := &fakeProvider{provideErr: tt.provideErr, releaseErr: tt.releaseErr, errAt: 2}
			writer, db := &fakeWriter{}, newFakeDB()
			db.readErr, db.readErrAt = tt.readErr, 2
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Declarative: reader},
				usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(server, db)},
				writer,
				db.now,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			if !errors.Is(err, tt.wantErr) || !strings.Contains(err.Error(), tt.wantErrText) {
				t.Fatalf("err = %v, want %v containing %q", err, tt.wantErr, tt.wantErrText)
			}

			if len(got.Versions) != 0 {
				t.Errorf("versions = %+v, want none", got.Versions)
			}

			if !maps.EqualFunc(db.executed, tt.wantExecuted, slices.Equal) {
				t.Errorf("executed = %v, want %v", db.executed, tt.wantExecuted)
			}

			assertCalls(t, "schema reads", db.gotReads, tt.wantReads)
			assertCount(t, "work databases", len(server.gotCalls), tt.wantProvided)
			assertCount(t, "released work databases", server.released, tt.wantReleased)
			assertCount(t, "writes", len(writer.gotPaths), 0)
		})
	}
}

func TestBuildUsecaseBuildVersionFiles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		format string
		paths  []string
		file   string
		want   string
	}{
		{name: "マイグレーションのフォルダからの相対パスにする", format: "flyway", file: "/repo/db/V1__a.sql", want: "V1__a.sql"},
		{name: "中のフォルダも付ける", format: "flyway", file: "/repo/db/sub/V1__a.sql", want: "sub/V1__a.sql"},
		{
			name: "宣言型の <コミット>:<ファイル> はそのまま", format: "declarative", paths: []string{"schema.sql"},
			file: "abc1234:schema.sql", want: "abc1234:schema.sql",
		},
		{name: "フォルダの外のファイルはそのまま", format: "flyway", file: "/other/V1__a.sql", want: "/other/V1__a.sql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: tt.format, MigrationsPaths: tt.paths,
				Dialect: "postgres", OutputDir: "out",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			reader, db := &fakeMigrationReader{migrations: newMigrationIn(t, tt.file)}, newFakeDB()
			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: reader, Declarative: reader},
				usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
				&fakeWriter{},
				db.now,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if len(got.Versions) != 1 || got.Versions[0].File != tt.want {
				t.Errorf("versions = %+v, want one with file %q", got.Versions, tt.want)
			}
		})
	}
}

// cancelingWriter は、書き出しの途中で ctx が切れた（SIGINT を受けた）ときを模す。
type cancelingWriter struct {
	cancel context.CancelFunc
}

func (w *cancelingWriter) Write(context.Context, usecase.Site) error {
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

	docker, db := &fakeProvider{}, newFakeDB()
	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1")}},
		usecase.Databases{Docker: docker, Dialects: dialects(&fakeProvider{}, db)},
		&cancelingWriter{cancel: cancel},
		db.now,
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
			db := newFakeDB()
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
				usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
				&fakeWriter{},
				db.now,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if len(got.Versions) != tt.wantVersionCount {
				t.Errorf("versions = %d, want %d", len(got.Versions), tt.wantVersionCount)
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

// assertBuildError は、err が wantErr を包み、wantText を含むことを確かめる。wantErr が nil なら err も nil。
func assertBuildError(t *testing.T, err, wantErr error, wantText string) {
	t.Helper()

	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}

	if err == nil {
		return
	}

	var fileErr *domain.MigrationFileError
	if !errors.As(err, &fileErr) || !strings.Contains(err.Error(), wantText) {
		t.Errorf("err = %q, want a *domain.MigrationFileError containing %q", err, wantText)
	}
}

// newMigrationsOf は、版ごとの文と、文が始まる行（無ければ 1 行目）から Migrations を作る。ファイルは「V<版>__x.sql」。
func newMigrationsOf(t *testing.T, statements map[string][]string, lines map[string][]int) domain.Migrations {
	t.Helper()

	ms := make([]domain.Migration, 0, len(statements))
	for v, sqls := range statements {
		m, err := domain.NewMigration(domain.MigrationParams{
			File: "V" + v + "__x.sql", Version: v, Statements: sqls, StatementLines: lines[v],
		})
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

// newMigrationsInTransaction は、版ごとの流す文 statements と、1 つのトランザクションで囲むか inTransaction から Migrations を作る。
func newMigrationsInTransaction(
	t *testing.T, statements map[string][]string, inTransaction map[string]bool,
) domain.Migrations {
	t.Helper()

	ms := make([]domain.Migration, 0, len(statements))
	for v, sqls := range statements {
		m, err := domain.NewMigration(domain.MigrationParams{
			File: "V" + v + "__x.sql", Version: v, Statements: sqls, InTransaction: inTransaction[v],
		})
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

func dockerURL(t *testing.T) domain.DatabaseURL {
	t.Helper()

	url, err := domain.NewDatabaseURL(
		domain.DialectPostgres,
		"postgres://postgres:"+password+"@127.0.0.1:5432/postgres",
	)
	if err != nil {
		t.Fatalf("NewDatabaseURL: %v", err)
	}

	return url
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
		m, err := domain.NewMigration(domain.MigrationParams{
			File: "V" + v + "__x.sql", Version: v, Statements: []string{"SQL " + v},
		})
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

// tablesAdded は、fakeDB が作るテーブル（public.<名前>）を足した変更を返す。
func tablesAdded(names ...string) []usecase.ChangeOutput {
	changes := make([]usecase.ChangeOutput, 0, len(names))
	for _, name := range names {
		changes = append(changes, usecase.ChangeOutput{
			Kind: "table_added", Table: "public." + name, TableSchema: "public", TableName: name,
			Label: name, QualifiedName: "public." + name,
		})
	}

	return changes
}

// diagramAdded は、テストの DB が作る列 id だけのテーブル names を、足したテーブルとして図に出したもの。
func diagramAdded(names ...string) []usecase.DiagramTableOutput {
	tables := make([]usecase.DiagramTableOutput, 0, len(names))
	for _, name := range names {
		tables = append(tables, usecase.DiagramTableOutput{
			ID: `"public"."` + name + `"`, Schema: "public", Name: name, Label: name, Kind: "table", Status: "added",
			Columns: []usecase.DiagramColumnOutput{{Name: "id", Type: "integer", InKeys: true}},
			Changes: tablesAdded(name),
		})
	}

	return tables
}

// diagramUnchanged は、テストの DB が作る列 id だけのテーブル names を、変わっていないテーブルとして図に出したもの。
func diagramUnchanged(names ...string) []usecase.DiagramTableOutput {
	tables := make([]usecase.DiagramTableOutput, 0, len(names))
	for _, name := range names {
		tables = append(tables, usecase.DiagramTableOutput{
			ID:      `"public"."` + name + `"`,
			Schema:  "public",
			Name:    name,
			Label:   name,
			Kind:    "table",
			Status:  "unchanged",
			Columns: []usecase.DiagramColumnOutput{{Name: "id", Type: "integer"}},
		})
	}

	return tables
}

func assertOutput(t *testing.T, got, want usecase.BuildOutput) {
	t.Helper()

	if got.MigrationsPath != want.MigrationsPath || got.OutputPath != want.OutputPath ||
		!reflect.DeepEqual(got.Versions, want.Versions) {
		t.Errorf("output = %+v, want %+v", got, want)
	}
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

func newFakeDB() *fakeDB {
	return &fakeDB{clock: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), executed: map[string][]string{}}
}

// newMigrationIn は、ファイル file の 1 つの版だけの Migrations を作る。
func newMigrationIn(t *testing.T, file string) domain.Migrations {
	t.Helper()

	m, err := domain.NewMigration(domain.MigrationParams{File: file, Version: "1", Statements: []string{"a"}})
	if err != nil {
		t.Fatalf("NewMigration: %v", err)
	}

	migrations, err := domain.NewMigrations([]domain.Migration{m})
	if err != nil {
		t.Fatalf("NewMigrations: %v", err)
	}

	return migrations
}

// newDataChange は、public スキーマの table（空ならテーブルが分からない）の DataChange を作る。
func newDataChange(t *testing.T, kind domain.DataChangeKind, table string, rows int64) domain.DataChange {
	t.Helper()

	p := domain.DataChangeParams{Kind: kind, Rows: rows}
	if table != "" {
		p.Table = domain.TableNameParams{Namespace: "public", Name: table}
	}

	c, err := domain.NewDataChange(p)
	if err != nil {
		t.Fatalf("NewDataChange: %v", err)
	}

	return c
}

// dataByVersion は、版ごとの DataSummary と DataChanges だけを残した VersionOutput を、版で引けるようにする。
func dataByVersion(versions []usecase.VersionOutput) map[string]usecase.VersionOutput {
	out := make(map[string]usecase.VersionOutput, len(versions))
	for _, v := range versions {
		out[v.Version] = usecase.VersionOutput{DataSummary: v.DataSummary, DataChanges: v.DataChanges}
	}

	return out
}

func joinVersions(versions []usecase.VersionOutput) string {
	names := make([]string, 0, len(versions))
	for _, v := range versions {
		names = append(names, v.Version)
	}

	return strings.Join(names, ",")
}
