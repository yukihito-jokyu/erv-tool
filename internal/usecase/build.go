package usecase

import (
	"context"
	"errors"
	"fmt"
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
	VersionCount   int
	OutputPath     string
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

// DatabaseProviders は、使い捨ての DB の用意のしかたごとの実装。
type DatabaseProviders struct {
	// Docker は、Docker でコンテナを立てる。設定に接続先が無いときに使う。
	Docker DatabaseProvider
	// Server は、渡された接続先に作業用の DB を作る。
	Server DatabaseProvider
}

// releaseTimeout は、使い捨ての DB の後片付けを待つ時間の上限。
const releaseTimeout = 30 * time.Second

// BuildUsecase は設定とマイグレーションを読み、サイトを書き出す。
type BuildUsecase struct {
	reader     SettingReader
	migrations MigrationReaders
	databases  DatabaseProviders
	schemas    SchemaReader
	writer     SiteWriter
}

// NewBuildUsecase は BuildUsecase を作る。
func NewBuildUsecase(
	reader SettingReader, migrations MigrationReaders, databases DatabaseProviders, schemas SchemaReader,
	writer SiteWriter,
) *BuildUsecase {
	return &BuildUsecase{reader: reader, migrations: migrations, databases: databases, schemas: schemas, writer: writer}
}

// Build は設定とマイグレーションを読み、サイトを書き出す。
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

	// 使い捨ての DB は #10 でマイグレーションを流すのに使い、版ごとに流した後にスキーマを読む。
	// 今は、流す前の DB のスキーマを読めることだけを確かめる。
	err = u.withDatabase(ctx, setting, func(db Database) error {
		if _, readErr := u.schemas.Read(ctx, db.URL); readErr != nil {
			return fmt.Errorf("read schema: %w", readErr)
		}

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
		VersionCount:   migrations.Len(),
		OutputPath:     setting.OutputPath(),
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

// withDatabase は、使い捨ての DB を用意して use に渡し、use の後に必ず消す。
// 後片付けは、ctx が切れていても（SIGINT・SIGTERM の後も）動くよう、切れない ctx に時間の上限を付けて呼ぶ。
func (u *BuildUsecase) withDatabase(ctx context.Context, setting domain.BuildSetting, use func(Database) error) error {
	provider := u.databases.Server
	if setting.UsesDocker() {
		provider = u.databases.Docker
	}

	db, err := provider.Provide(ctx, DatabaseRequest{
		Dialect: setting.Dialect(),
		Version: setting.DatabaseVersion(),
		URL:     setting.DatabaseURL(),
	})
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
