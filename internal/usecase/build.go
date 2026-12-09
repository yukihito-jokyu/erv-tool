package usecase

import (
	"context"
	"fmt"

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

// BuildUsecase は設定とマイグレーションを読み、サイトを書き出す。
type BuildUsecase struct {
	reader     SettingReader
	migrations MigrationReaders
	writer     SiteWriter
}

// NewBuildUsecase は BuildUsecase を作る。
func NewBuildUsecase(reader SettingReader, migrations MigrationReaders, writer SiteWriter) *BuildUsecase {
	return &BuildUsecase{reader: reader, migrations: migrations, writer: writer}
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

	if err := u.writer.Write(ctx, setting.OutputPath()); err != nil {
		return BuildOutput{}, fmt.Errorf("write site: %w", err)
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
