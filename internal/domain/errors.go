package domain

import "errors"

var (
	// ErrSettingValueRequired は、必須の項目の値が無いことを表す。
	ErrSettingValueRequired = errors.New("build setting: value is required")
	// ErrSettingPathNotRelative は、フォルダの値が相対パスでないことを表す。
	ErrSettingPathNotRelative = errors.New("build setting: path must be relative")
	// ErrUnsupportedMigrationFormat は、マイグレーションの形式が対応していないことを表す。
	ErrUnsupportedMigrationFormat = errors.New("build setting: unsupported migration format")
	// ErrUnsupportedDialect は、DB の種類が対応していないことを表す。
	ErrUnsupportedDialect = errors.New("build setting: unsupported dialect")
)
