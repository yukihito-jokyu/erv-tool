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
	// ErrUnsupportedDialect は、DB の種類が対応していないことを表す。
	ErrUnsupportedDialect = errors.New("build setting: unsupported dialect")
)
