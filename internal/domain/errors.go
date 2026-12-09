package domain

import "errors"

var (
	// ErrSettingValueRequired は、必須の項目の値が無いことを表す。
	ErrSettingValueRequired = errors.New("build setting: value is required")
	// ErrSettingPathNotRelative は、フォルダの値が相対パスでないことを表す。
	ErrSettingPathNotRelative = errors.New("build setting: path must be relative")
	// ErrSettingPathHasControlChar は、フォルダの値が改行などの制御文字や、ゼロ幅空白・行の区切りなどの見えない文字を含むことを表す。
	ErrSettingPathHasControlChar = errors.New("build setting: path must not contain control or invisible characters")
	// ErrUnsupportedMigrationFormat は、マイグレーションの形式が対応していないことを表す。
	ErrUnsupportedMigrationFormat = errors.New("build setting: unsupported migration format")
	// ErrSettingPathsNotDeclarative は、宣言型でない形式に、スキーマのパス（migrations.paths）を書いたことを表す。
	ErrSettingPathsNotDeclarative = errors.New("build setting: paths are only for the declarative format")
	// ErrUnsupportedDialect は、DB の種類が対応していないことを表す。
	ErrUnsupportedDialect = errors.New("build setting: unsupported dialect")

	// ErrMigrationFileRequired は、マイグレーションのファイルのパスが無いことを表す。
	ErrMigrationFileRequired = errors.New("migration: file is required")
	// ErrMigrationVersionInvalid は、版が「.」か「_」で区切った数でないことを表す。
	ErrMigrationVersionInvalid = errors.New("migration: version must be numbers separated by . or _")
	// ErrMigrationVersionTooLarge は、版の部分の数が大きすぎることを表す。
	ErrMigrationVersionTooLarge = errors.New("migration: version part must be at most 18446744073709551615")
	// ErrMigrationVersionDuplicate は、同じ版のマイグレーションが2つ以上あることを表す。
	ErrMigrationVersionDuplicate = errors.New("migration: version is duplicated")
	// ErrMigrationSQLNotUTF8 は、マイグレーションの SQL が UTF-8 でないことを表す。
	ErrMigrationSQLNotUTF8 = errors.New("migration: sql must be UTF-8")
)
