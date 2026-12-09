package domain

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode"
)

// 設定の項目名。誤りがどの項目にあるかを示すのに使う。
const (
	FieldMigrationsDir    = "migrations.dir"
	FieldMigrationsFormat = "migrations.format"
	FieldDatabaseDialect  = "database.dialect"
	FieldDatabaseURL      = "database.url"
	FieldOutputDir        = "output.dir"
)

// MigrationFormat はマイグレーションの形式。
type MigrationFormat string

// 対応するマイグレーションの形式。
const (
	MigrationFormatFlyway        MigrationFormat = "flyway"
	MigrationFormatGolangMigrate MigrationFormat = "golang-migrate"
	MigrationFormatGoose         MigrationFormat = "goose"
	MigrationFormatLiquibase     MigrationFormat = "liquibase"
	MigrationFormatPrisma        MigrationFormat = "prisma"
)

// Dialect は DB の種類。
type Dialect string

// 対応する DB の種類。
const (
	DialectPostgres Dialect = "postgres"
	DialectMySQL    Dialect = "mysql"
)

// FieldError は、設定のどの項目が誤りかを示すエラー。
type FieldError struct {
	Field string
	Err   error
}

// Error は項目名と誤りを返す。
func (e *FieldError) Error() string {
	return e.Field + ": " + e.Err.Error()
}

// Unwrap は誤りの種類を返す。
func (e *FieldError) Unwrap() error {
	return e.Err
}

// BuildSettingParams は NewBuildSetting に渡す値。
type BuildSettingParams struct {
	BaseDir          string
	MigrationsDir    string
	MigrationsFormat string
	Dialect          string
	DatabaseURL      string
	OutputDir        string
}

// BuildSetting は erv build の設定。フォルダは BaseDir からの相対パスで持つ。
type BuildSetting struct {
	baseDir          string
	migrationsDir    string
	migrationsFormat MigrationFormat
	dialect          Dialect
	databaseURL      string
	outputDir        string
}

// NewBuildSetting は値を検証して BuildSetting を作る。
// 誤りは項目ごとの *FieldError を errors.Join でまとめて、見つかったものを全部返す。
func NewBuildSetting(p BuildSettingParams) (BuildSetting, error) {
	errs := []error{
		validateRelativeDir(FieldMigrationsDir, p.MigrationsDir),
		validateMigrationFormat(p.MigrationsFormat),
		validateDialect(p.Dialect),
		validateRelativeDir(FieldOutputDir, p.OutputDir),
	}
	if err := errors.Join(errs...); err != nil {
		return BuildSetting{}, err
	}

	return BuildSetting{
		baseDir:          p.BaseDir,
		migrationsDir:    p.MigrationsDir,
		migrationsFormat: MigrationFormat(p.MigrationsFormat),
		dialect:          Dialect(p.Dialect),
		databaseURL:      p.DatabaseURL,
		outputDir:        p.OutputDir,
	}, nil
}

// MigrationsPath はマイグレーションのフォルダのパスを返す。
func (s BuildSetting) MigrationsPath() string {
	return filepath.Join(s.baseDir, s.migrationsDir)
}

// MigrationsFormat はマイグレーションの形式を返す。
func (s BuildSetting) MigrationsFormat() MigrationFormat {
	return s.migrationsFormat
}

// Dialect は DB の種類を返す。
func (s BuildSetting) Dialect() Dialect {
	return s.dialect
}

// DatabaseURL は既にある DB の接続先を返す。空なら Docker で立てる。
func (s BuildSetting) DatabaseURL() string {
	return s.databaseURL
}

// UsesDocker は、DB を Docker で立てるかどうかを返す。
func (s BuildSetting) UsesDocker() bool {
	return s.databaseURL == ""
}

// OutputPath は書き出す先のフォルダのパスを返す。
func (s BuildSetting) OutputPath() string {
	return filepath.Join(s.baseDir, s.outputDir)
}

func validateRelativeDir(field, dir string) error {
	switch {
	case strings.TrimSpace(dir) == "":
		return &FieldError{Field: field, Err: ErrSettingValueRequired}
	case strings.ContainsFunc(dir, isInvisible):
		return &FieldError{Field: field, Err: ErrSettingPathHasControlChar}
	case filepath.IsAbs(dir):
		return &FieldError{Field: field, Err: ErrSettingPathNotRelative}
	default:
		return nil
	}
}

// isInvisible は、制御文字（Cc）・ゼロ幅空白などの書式文字（Cf）・行と段落の区切り（Zl・Zp）かを返す。
// どれも画面では見えないか改行に見え、パスに入ると出力やフォルダの名前が読めなくなる。
func isInvisible(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
}

func validateMigrationFormat(format string) error {
	switch MigrationFormat(format) {
	case MigrationFormatFlyway, MigrationFormatGolangMigrate, MigrationFormatGoose, MigrationFormatLiquibase,
		MigrationFormatPrisma:
		return nil
	default:
		if format == "" {
			return &FieldError{Field: FieldMigrationsFormat, Err: ErrSettingValueRequired}
		}

		return &FieldError{Field: FieldMigrationsFormat, Err: ErrUnsupportedMigrationFormat}
	}
}

func validateDialect(dialect string) error {
	switch Dialect(dialect) {
	case DialectPostgres, DialectMySQL:
		return nil
	default:
		if dialect == "" {
			return &FieldError{Field: FieldDatabaseDialect, Err: ErrSettingValueRequired}
		}

		return &FieldError{Field: FieldDatabaseDialect, Err: ErrUnsupportedDialect}
	}
}
