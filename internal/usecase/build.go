package usecase

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// BuildInput は erv build に渡す値。
type BuildInput struct {
	ConfigPath string
}

// BuildOutput は erv build の結果。
type BuildOutput struct {
	MigrationsPath string
	OutputPath     string
	// Versions は、版ごとに流した結果。版の順に並ぶ。
	Versions []VersionOutput
}

// VersionOutput は、1 つの版を流した結果。
type VersionOutput struct {
	Version string
	// File は、マイグレーションのフォルダからの相対パス。フォルダの中に無いもの（宣言型の <コミット>:<ファイル> など）はそのまま。
	File string
	// Elapsed は、版の SQL を流すのにかかった時間。接続を開く時間と、流した後にスキーマを読む時間は含めない。
	Elapsed time.Duration
	// Tables からは、流した後のスキーマにあるものの数。Tables はビューも含み、Columns などは全部のテーブルの合計。
	Tables      int
	Columns     int
	Constraints int
	Indexes     int
	Triggers    int
	Functions   int
	Extensions  int
	// Changes は、1 つ前の版のスキーマからの変更。最初の版は、空のスキーマからの変更（全部の追加）。
	Changes []ChangeOutput
}

// ChangeOutput は、隣り合う版のスキーマの変更 1 つ。
type ChangeOutput struct {
	// Kind は変更の種類（table_added・column_renamed・column_type_changed など）。
	Kind string
	// Table は、変わったもののテーブル（<スキーマ>.<名前>）。関数と拡張では空。
	Table string
	// Name は、変わったもの（列・制約・索引・トリガー・関数・拡張）の名前。テーブルそのものの変更では空。
	// 名前の変更では後の名前。関数は <スキーマ>.<名前>(<引数の型>)。
	Name string
	// Before・After は、変わる前と後の値（名前・型・コメント・定義・版など）。追加と削除では空。
	Before string
	After  string
}

// MigrationReaders は、マイグレーションの形式ごとの読み手。
type MigrationReaders struct {
	Flyway        MigrationReader
	GolangMigrate MigrationReader
	Goose         MigrationReader
	Liquibase     MigrationReader
	Prisma        MigrationReader
	Declarative   MigrationReader
}

// Databases は、マイグレーションを流す使い捨ての DB に関わる実装。
// マイグレーションは、いつもサーバー（Docker で立てたものか、設定の接続先）の上に Server で作った作業用の DB に流す。
type Databases struct {
	// Docker は、Docker でコンテナを立てる。設定に接続先が無いときに使う。DB の種類は DatabaseRequest で渡す。
	Docker DatabaseProvider
	// Dialects は、DB の種類ごとの、作業用の DB を作り、流し、読む実装。
	Dialects map[domain.Dialect]DialectDatabases
}

// DialectDatabases は、1 つの DB の種類の、作業用の DB を作り、流し、読む実装。
type DialectDatabases struct {
	// Server は、渡された接続先のサーバーに作業用の DB を作る。
	Server DatabaseProvider
	// Runner は、作業用の DB にマイグレーションを流す。
	Runner MigrationRunner
	// Schemas は、作業用の DB のスキーマを読む。
	Schemas SchemaReader
}

// releaseTimeout は、使い捨ての DB の後片付けを待つ時間の上限。
const releaseTimeout = 30 * time.Second

// BuildUsecase は設定とマイグレーションを読み、版ごとに流してスキーマを読み、サイトを書き出す。
type BuildUsecase struct {
	reader     SettingReader
	migrations MigrationReaders
	databases  Databases
	writer     SiteWriter
	now        func() time.Time
}

// NewBuildUsecase は BuildUsecase を作る。now は、版を流した時間を測るのに使う。
func NewBuildUsecase(
	reader SettingReader, migrations MigrationReaders, databases Databases, writer SiteWriter, now func() time.Time,
) *BuildUsecase {
	return &BuildUsecase{reader: reader, migrations: migrations, databases: databases, writer: writer, now: now}
}

// Build は設定とマイグレーションを読み、版ごとに流してスキーマを読み、サイトを書き出す。
func (u *BuildUsecase) Build(ctx context.Context, in BuildInput) (BuildOutput, error) {
	setting, err := u.reader.Read(ctx, in.ConfigPath)
	if err != nil {
		return BuildOutput{}, fmt.Errorf("read setting: %w", err)
	}

	migrations, err := u.readMigrations(ctx, setting)
	if err != nil {
		return BuildOutput{}, err
	}

	if versionErr := setting.CheckSQLFlowVersions(migrations); versionErr != nil {
		return BuildOutput{}, fmt.Errorf("read setting: %w", u.reader.Locate(ctx, in.ConfigPath, versionErr))
	}

	dbs, ok := u.databases.Dialects[setting.Dialect()]
	if !ok {
		return BuildOutput{}, fmt.Errorf("build: %w: %s", domain.ErrUnsupportedDialect, setting.Dialect())
	}

	var versions []VersionOutput

	err = u.withServer(ctx, setting, func(server domain.DatabaseURL) error {
		snapshots, elapsed, snapErr := u.snapshot(ctx, setting, dbs, server, migrations)
		if snapErr != nil {
			return snapErr
		}

		versions = summarize(setting, migrations, snapshots, elapsed)

		if writeErr := u.writer.Write(ctx, setting.OutputPath()); writeErr != nil {
			return fmt.Errorf("write site: %w", writeErr)
		}

		return nil
	})
	if err != nil {
		return BuildOutput{}, err
	}

	return BuildOutput{
		MigrationsPath: setting.MigrationsPath(),
		OutputPath:     setting.OutputPath(),
		Versions:       versions,
	}, nil
}

func (u *BuildUsecase) readMigrations(ctx context.Context, setting domain.BuildSetting) (domain.Migrations, error) {
	var reader MigrationReader

	switch setting.MigrationsFormat() {
	case domain.MigrationFormatFlyway:
		reader = u.migrations.Flyway
	case domain.MigrationFormatGolangMigrate:
		reader = u.migrations.GolangMigrate
	case domain.MigrationFormatGoose:
		reader = u.migrations.Goose
	case domain.MigrationFormatLiquibase:
		reader = u.migrations.Liquibase
	case domain.MigrationFormatPrisma:
		reader = u.migrations.Prisma
	case domain.MigrationFormatDeclarative:
		reader = u.migrations.Declarative
	default:
		return domain.Migrations{}, fmt.Errorf("read migrations: %w: %q",
			domain.ErrUnsupportedMigrationFormat, setting.MigrationsFormat())
	}

	migrations, err := reader.Read(ctx, MigrationSource{
		Dir:     setting.MigrationsPath(),
		Paths:   setting.MigrationsPaths(),
		Dialect: setting.Dialect(),
	})
	if err != nil {
		return domain.Migrations{}, fmt.Errorf("read migrations: %w", err)
	}

	return migrations, nil
}

// snapshot は、版の順にマイグレーションを流し、1 つ流すごとにスキーマを読む。
// 前の版に重ねる形式は全部の版を 1 つの作業用の DB に順に流し、宣言型は版ごとに新しい作業用の DB に流す。
// 最初に失敗した版で止まる。返す時間は、版ごとに SQL を流すのにかかった時間（スナップショットと同じ順）。
func (u *BuildUsecase) snapshot(
	ctx context.Context, setting domain.BuildSetting, dbs DialectDatabases, server domain.DatabaseURL,
	migrations domain.Migrations,
) (domain.Snapshots, []time.Duration, error) {
	all := migrations.All()

	groups := [][]domain.Migration{all}
	if !setting.MigrationsFormat().Cumulative() {
		groups = make([][]domain.Migration, 0, len(all))
		for _, m := range all {
			groups = append(groups, []domain.Migration{m})
		}
	}

	items := make([]domain.Snapshot, 0, len(all))
	elapsed := make([]time.Duration, 0, len(all))

	for _, group := range groups {
		err := withDatabase(ctx, dbs.Server, DatabaseRequest{Dialect: setting.Dialect(), URL: server},
			func(db Database) error {
				s, d, err := u.applyAll(ctx, dbs, setting.Dialect(), db.URL, group)
				items = append(items, s...)
				elapsed = append(elapsed, d...)

				return err
			})
		if err != nil {
			return domain.Snapshots{}, nil, err
		}
	}

	snapshots, err := domain.NewSnapshots(items)
	if err != nil {
		return domain.Snapshots{}, nil, fmt.Errorf("snapshot: %w", err)
	}

	return snapshots, elapsed, nil
}

// applyAll は、ms を順に url の DB に流し、1 つ流すごとにスキーマを読む。失敗したら、それまでの結果と誤りを返す。
func (u *BuildUsecase) applyAll(
	ctx context.Context, dbs DialectDatabases, kind domain.Dialect, url domain.DatabaseURL, ms []domain.Migration,
) ([]domain.Snapshot, []time.Duration, error) {
	items := make([]domain.Snapshot, 0, len(ms))
	elapsed := make([]time.Duration, 0, len(ms))

	for _, m := range ms {
		s, d, err := u.apply(ctx, dbs, kind, url, m)
		if err != nil {
			return items, elapsed, err
		}

		items = append(items, s)
		elapsed = append(elapsed, d)
	}

	return items, elapsed, nil
}

// apply は、m を url の DB に流し、流した後のスキーマを読む。流すのにかかった時間も返す。
// 流せなければ、ファイルと版を付けた誤り（*domain.MigrationFileError）を返す。
// MySQL では、前の版の列と合わせる手がかりに、版の SQL に書いた列の名前の変更をスナップショットに添える。
func (u *BuildUsecase) apply(
	ctx context.Context, dbs DialectDatabases, kind domain.Dialect, url domain.DatabaseURL, m domain.Migration,
) (domain.Snapshot, time.Duration, error) {
	elapsed, err := u.run(ctx, dbs.Runner, url, m)
	if err != nil {
		return domain.Snapshot{}, 0, fmt.Errorf("apply migration: %w",
			&domain.MigrationFileError{Files: []string{m.File()}, Err: fmt.Errorf("version %s: %w", m.Version(), err)})
	}

	schema, err := dbs.Schemas.Read(ctx, url)
	if err != nil {
		return domain.Snapshot{}, 0, fmt.Errorf("read schema: version %s: %w", m.Version(), err)
	}

	var renames []domain.ColumnRename
	if kind == domain.DialectMySQL {
		renames = domain.MySQLColumnRenames(m.Statements())
	}

	snapshot, err := domain.NewSnapshotWithColumnRenames(m.Version(), schema, renames)
	if err != nil {
		return domain.Snapshot{}, 0, fmt.Errorf("snapshot: %w", err)
	}

	return snapshot, elapsed, nil
}

// run は、1 本の接続で m の文を順に流し、流すのにかかった時間を返す。接続を開く時間と閉じる時間は含めない。
// m.InTransaction() なら、文の全部を 1 つのトランザクションで囲んで流す。
func (u *BuildUsecase) run(
	ctx context.Context, runner MigrationRunner, url domain.DatabaseURL, m domain.Migration,
) (time.Duration, error) {
	session, err := runner.Connect(ctx, url)
	if err != nil {
		return 0, err
	}

	exec := func() error { return execAll(ctx, session, m.Statements(), m.StatementLines()) }

	start := u.now()

	var execErr error
	if m.InTransaction() {
		execErr = session.Transaction(ctx, exec)
	} else {
		execErr = exec()
	}

	elapsed := u.now().Sub(start)
	closeErr := session.Close(ctx)

	// 流せなかったときは、その誤りだけを返す。閉じる誤り（失敗した文の中で開いたトランザクションなど）は、その結果なので添えない。
	if execErr != nil {
		return 0, execErr
	}

	if closeErr != nil {
		return 0, closeErr
	}

	return elapsed, nil
}

// execAll は statements を順に流す。lines は文ごとの、ファイルの中で文が始まる行。
// 文が 2 つ以上あれば、誤りに何番目の文かを付ける。
func execAll(ctx context.Context, session MigrationSession, statements []string, lines []int) error {
	for i, sql := range statements {
		err := session.Exec(ctx, sql, lines[i])
		if err == nil {
			continue
		}

		if len(statements) > 1 {
			return fmt.Errorf("statement %d of %d: %w", i+1, len(statements), err)
		}

		return err
	}

	return nil
}

// summarize は、版ごとの結果を、版の順に並べる。migrations・snapshots・elapsed は同じ順に並んでいる。
// ファイルは、マイグレーションのフォルダからの相対パスにする。
func summarize(
	setting domain.BuildSetting, migrations domain.Migrations, snapshots domain.Snapshots, elapsed []time.Duration,
) []VersionOutput {
	all := migrations.All()
	diffs := snapshots.Diffs(setting.MigrationsFormat(), setting.Dialect())
	out := make([]VersionOutput, 0, snapshots.Len())

	for i, s := range snapshots.All() {
		v := VersionOutput{
			Version:    s.Version().String(),
			File:       relativeFile(setting.MigrationsPath(), all[i].File()),
			Elapsed:    elapsed[i],
			Tables:     len(s.Schema().Tables()),
			Functions:  len(s.Schema().Functions()),
			Extensions: len(s.Schema().Extensions()),
			Changes:    changeOutputs(diffs[i].Changes()),
		}

		for _, t := range s.Schema().Tables() {
			v.Columns += len(t.Columns())
			v.Constraints += len(t.Constraints())
			v.Indexes += len(t.Indexes())
			v.Triggers += len(t.Triggers())
		}

		out = append(out, v)
	}

	return out
}

func changeOutputs(changes []domain.Change) []ChangeOutput {
	out := make([]ChangeOutput, 0, len(changes))
	for _, c := range changes {
		o := ChangeOutput{Kind: string(c.Kind()), Name: c.Name(), Before: c.Before(), After: c.After()}
		if c.Table() != (domain.TableName{}) {
			o.Table = c.Table().String()
		}

		out = append(out, o)
	}

	return out
}

// relativeFile は、file が dir の中にあれば dir からの相対パスを、無ければ file をそのまま返す。
func relativeFile(dir, file string) string {
	rel, err := filepath.Rel(dir, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return file
	}

	return rel
}

// withServer は、マイグレーションを流すサーバーの接続先を use に渡す。
// 設定に接続先があればそれを渡す。無ければ Docker でコンテナを立てて渡し、use の後に消す。
func (u *BuildUsecase) withServer(
	ctx context.Context, setting domain.BuildSetting, use func(domain.DatabaseURL) error,
) error {
	if !setting.UsesDocker() {
		return use(setting.DatabaseURL())
	}

	req := DatabaseRequest{Dialect: setting.Dialect(), Version: setting.DatabaseVersion()}

	return withDatabase(ctx, u.databases.Docker, req, func(db Database) error { return use(db.URL) })
}

// withDatabase は、provider で使い捨ての DB を用意して use に渡し、use の後に必ず消す。
// 後片付けは、ctx が切れていても（SIGINT・SIGTERM の後も）動くよう、切れない ctx に時間の上限を付けて呼ぶ。
func withDatabase(ctx context.Context, provider DatabaseProvider, req DatabaseRequest, use func(Database) error) error {
	db, err := provider.Provide(ctx, req)
	if err != nil {
		return fmt.Errorf("provide database: %w", err)
	}

	useErr := use(db)

	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()

	if err := db.Release(releaseCtx); err != nil {
		return errors.Join(useErr, fmt.Errorf("release database: %w", err))
	}

	return useErr
}
