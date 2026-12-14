package domain

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// 設定の項目名。誤りがどの項目にあるかを示すのに使う。
const (
	FieldMigrationsDir    = "migrations.dir"
	FieldMigrationsFormat = "migrations.format"
	FieldMigrationsPaths  = "migrations.paths"
	FieldDatabaseDialect  = "database.dialect"
	FieldDatabaseURL      = "database.url"
	FieldDatabaseVersion  = "database.version"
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
	// MigrationFormatDeclarative は、完成形のスキーマを git のリポジトリに置く宣言型。版は git の履歴から作る。
	MigrationFormatDeclarative MigrationFormat = "declarative"
)

// Cumulative は、版の SQL を前の版の上に重ねて流すかを返す。
// 宣言型の版の SQL は前の版に足すものでなくスキーマの全体なので、版ごとに新しい DB に流す。
func (f MigrationFormat) Cumulative() bool {
	return f != MigrationFormatDeclarative
}

// Dialect は DB の種類。
type Dialect string

// 対応する DB の種類。
const (
	DialectPostgres Dialect = "postgres"
	DialectMySQL    Dialect = "mysql"
)

// imageTag は Docker のイメージの tag の文法。
var imageTag = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// FieldMigrationsPath は、migrations.paths の i 番目（0 から数える）の項目名を返す。
func FieldMigrationsPath(i int) string {
	return FieldMigrationsPaths + "[" + strconv.Itoa(i) + "]"
}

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
	MigrationsPaths  []string
	Dialect          string
	DatabaseURL      string
	DatabaseVersion  string
	OutputDir        string
	SQLFlows         []SQLFlowParams
	TableGroups      []TableGroupParams
	TenantColumns    []string
}

// BuildSetting は erv build の設定。フォルダは BaseDir からの相対パスで持つ。
type BuildSetting struct {
	baseDir          string
	migrationsDir    string
	migrationsFormat MigrationFormat
	migrationsPaths  []string
	dialect          Dialect
	databaseURL      DatabaseURL
	databaseVersion  string
	outputDir        string
	sqlFlows         []SQLFlow
	tableGroups      []TableGroup
	tenantColumns    TenantColumns
}

// NewBuildSetting は値を検証して BuildSetting を作る。
// 誤りは項目ごとの *FieldError を errors.Join でまとめて、見つかったものを全部返す。
func NewBuildSetting(p BuildSettingParams) (BuildSetting, error) {
	errs := []error{
		validateRelativeDir(FieldMigrationsDir, p.MigrationsDir),
		validateMigrationFormat(p.MigrationsFormat),
	}
	errs = append(errs, validateMigrationsPaths(MigrationFormat(p.MigrationsFormat), p.MigrationsPaths)...)
	databaseURL, urlErr := parseDatabaseURL(p.Dialect, p.DatabaseURL)
	errs = append(errs,
		validateDialect(p.Dialect),
		urlErr,
		validateDatabaseVersion(p.DatabaseVersion, p.DatabaseURL),
		validateRelativeDir(FieldOutputDir, p.OutputDir),
	)
	sqlFlows, flowErrs := newSQLFlows(Dialect(p.Dialect), p.SQLFlows)
	errs = append(errs, flowErrs...)
	tableGroups, groupErrs := newTableGroups(p.TableGroups)
	errs = append(errs, groupErrs...)
	tenantColumns, tenantErrs := newTenantColumns(p.TenantColumns)
	errs = append(errs, tenantErrs...)

	if err := errors.Join(errs...); err != nil {
		return BuildSetting{}, err
	}

	version := p.DatabaseVersion
	if version == "" && databaseURL.IsZero() {
		version = defaultVersion(Dialect(p.Dialect))
	}

	return BuildSetting{
		baseDir:          p.BaseDir,
		migrationsDir:    p.MigrationsDir,
		migrationsFormat: MigrationFormat(p.MigrationsFormat),
		migrationsPaths:  slices.Clone(p.MigrationsPaths),
		dialect:          Dialect(p.Dialect),
		databaseURL:      databaseURL,
		databaseVersion:  version,
		outputDir:        p.OutputDir,
		sqlFlows:         sqlFlows,
		tableGroups:      tableGroups,
		tenantColumns:    tenantColumns,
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

// MigrationsPaths は、宣言型（declarative）のスキーマのパスを返す。MigrationsPath のフォルダからの相対パス。
// ほかの形式では空。
func (s BuildSetting) MigrationsPaths() []string {
	return slices.Clone(s.migrationsPaths)
}

// Dialect は DB の種類を返す。
func (s BuildSetting) Dialect() Dialect {
	return s.dialect
}

// DatabaseURL は既にある DB の接続先を返す。無ければ（IsZero）Docker で立てる。
func (s BuildSetting) DatabaseURL() DatabaseURL {
	return s.databaseURL
}

// DatabaseVersion は、Docker で立てる DB の版（公式イメージの tag）を返す。
// 書いていなければ DB の種類の既定の版を返す。接続先を渡したときは空。
func (s BuildSetting) DatabaseVersion() string {
	return s.databaseVersion
}

// UsesDocker は、DB を Docker で立てるかどうかを返す。
func (s BuildSetting) UsesDocker() bool {
	return s.databaseURL.IsZero()
}

// OutputPath は書き出す先のフォルダのパスを返す。
func (s BuildSetting) OutputPath() string {
	return filepath.Join(s.baseDir, s.outputDir)
}

// RelationRecordsFile は、関連の記録ファイルの名前。設定ファイルと同じフォルダに置く。
const RelationRecordsFile = "erv-relations.yaml"

// RelationRecordsPath は、関連の記録ファイルのパス（設定ファイルと同じフォルダの RelationRecordsFile）を返す。
func (s BuildSetting) RelationRecordsPath() string {
	return filepath.Join(s.baseDir, RelationRecordsFile)
}

// SQLFlows は、段階ごとの行を見たい SQL を、設定に書いた順に返す。
func (s BuildSetting) SQLFlows() []SQLFlow {
	return slices.Clone(s.sqlFlows)
}

// TableGroups は、ER 図「全体」のテーブルのグループを、設定に書いた順に返す。帯もこの順に並ぶ。
func (s BuildSetting) TableGroups() []TableGroup {
	return slices.Clone(s.tableGroups)
}

// TenantColumns は、ER 図で出す・隠すを切り替えるテナントの列の型を返す。
func (s BuildSetting) TenantColumns() TenantColumns {
	return s.tenantColumns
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

// isInvisible は、制御文字（Cc）・行と段落の区切り（Zl・Zp）と、Unicode の Default_Ignorable_Code_Point のうち
// 異体字セレクタ（Variation_Selector）を除いたもの（Other_Default_Ignorable_Code_Point・Cf）かを返す。
// U+034F（見えない結合文字）・ハングルの埋め字などは、画面では見えないか改行に見え、名前やパスに入ると、見た目が同じでも別の名前になる。
// 異体字セレクタ（絵文字の U+FE0F・漢字の IVS・モンゴル文字の U+180B〜180D・180F）は、前の見える字の形を選ぶだけで値を見えなくしないので通す。
func isInvisible(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp,
		unicode.Other_Default_Ignorable_Code_Point)
}

func validateMigrationFormat(format string) error {
	switch MigrationFormat(format) {
	case MigrationFormatFlyway, MigrationFormatGolangMigrate, MigrationFormatGoose, MigrationFormatLiquibase,
		MigrationFormatPrisma, MigrationFormatDeclarative:
		return nil
	default:
		if format == "" {
			return &FieldError{Field: FieldMigrationsFormat, Err: ErrSettingValueRequired}
		}

		return &FieldError{Field: FieldMigrationsFormat, Err: ErrUnsupportedMigrationFormat}
	}
}

// validateMigrationsPaths は、宣言型のスキーマのパスを確かめる。宣言型では1つ以上要り、どれも相対パス。
// ほかの形式では書けない。形式が誤りなら、どちらか決められないので確かめない。パスが今の作業ツリーにあるかは見ない（名前を変える前のパスも、履歴を読むのに要る）。
func validateMigrationsPaths(format MigrationFormat, paths []string) []error {
	switch {
	case validateMigrationFormat(string(format)) != nil:
		return nil
	case format != MigrationFormatDeclarative && len(paths) > 0:
		return []error{&FieldError{Field: FieldMigrationsPaths, Err: ErrSettingPathsNotDeclarative}}
	case format != MigrationFormatDeclarative:
		return nil
	case len(paths) == 0:
		return []error{&FieldError{Field: FieldMigrationsPaths, Err: ErrSettingValueRequired}}
	}

	errs := make([]error, 0, len(paths))
	for i, p := range paths {
		errs = append(errs, validateRelativeDir(FieldMigrationsPath(i), p))
	}

	return errs
}

// parseDatabaseURL は、接続先を読む。空なら Docker で立てるので誤りにしない。
// DB の種類が誤りなら、どの scheme か決められないので確かめない。
func parseDatabaseURL(dialect, raw string) (DatabaseURL, error) {
	if _, supported := databaseURLSchemes[Dialect(dialect)]; raw == "" || !supported {
		return DatabaseURL{}, nil
	}

	u, err := NewDatabaseURL(Dialect(dialect), raw)
	if err != nil {
		return DatabaseURL{}, &FieldError{Field: FieldDatabaseURL, Err: err}
	}

	return u, nil
}

// validateDatabaseVersion は、版が Docker のイメージの tag の文法（英数字・_ で始まり、英数字・_・.・- が 128 文字まで）かを確かめる。
// 版は Docker で立てるときにだけ使うので、接続先と一緒には書けない。
func validateDatabaseVersion(version, url string) error {
	switch {
	case version == "":
		return nil
	case url != "":
		return &FieldError{Field: FieldDatabaseVersion, Err: ErrSettingVersionWithURL}
	case !imageTag.MatchString(version):
		return &FieldError{Field: FieldDatabaseVersion, Err: ErrSettingVersionInvalid}
	default:
		return nil
	}
}

func defaultVersion(dialect Dialect) string {
	switch dialect {
	case DialectPostgres:
		return DefaultPostgresVersion
	case DialectMySQL:
		return DefaultMySQLVersion
	default:
		return ""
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
