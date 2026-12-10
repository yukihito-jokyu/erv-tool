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
	// ErrSettingVersionInvalid は、DB の版が Docker のイメージの tag の形でないことを表す。
	ErrSettingVersionInvalid = errors.New("build setting: version must be an image tag")
	// ErrSettingVersionWithURL は、接続先（database.url）と版（database.version）を両方書いたことを表す。
	// 版は Docker で立てるときにだけ使う。
	ErrSettingVersionWithURL = errors.New("build setting: version is only used without url")

	// ErrDatabaseURLInvalid は、接続先が DB の種類の scheme を持つ URL でないことを表す。
	ErrDatabaseURLInvalid = errors.New("database url: must be a URL with the scheme of the dialect and a host")
	// ErrDatabaseURLNameInQuery は、接続先の DB 名を問い合わせの dbname・database で選んでいることを表す。
	// pgx はパスより問い合わせの DB 名を優先するので、作業用の DB の名前に替えた接続先が別の DB を指してしまう。
	ErrDatabaseURLNameInQuery = errors.New("database url: the database name must be in the path, not in the query")
	// ErrDatabaseOwnerNamespaceInvalid は、持ち主の名前空間の印が長すぎるか、英数字・-・_・. 以外の文字を含むことを表す。
	ErrDatabaseOwnerNamespaceInvalid = errors.New(
		"database owner: namespace must be up to 253 letters, digits, '-', '_' or '.'",
	)
	// ErrDatabaseOwnerPIDOutOfRange は、持ち主のプロセス番号が 1 から 2147483647 の外にあることを表す。
	ErrDatabaseOwnerPIDOutOfRange = errors.New("database owner: pid must be between 1 and 2147483647")
	// ErrDatabaseOwnerInvalid は、持ち主が「<名前空間>:<プロセス番号>」の形でないことを表す。
	ErrDatabaseOwnerInvalid = errors.New("database owner: must be <namespace>:<pid>")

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

	// ErrSampleTablesTooMany は、仮の行を入れるテーブルが MaxSampleTables より多いことを表す。
	ErrSampleTablesTooMany = errors.New("sample rows: too many tables (max 100)")
	// ErrSampleTableDuplicate は、同じテーブルを 2 回書いたことを表す。
	ErrSampleTableDuplicate = errors.New("sample rows: table is duplicated")
	// ErrSampleRowsRequired は、テーブルに仮の行が 1 つも無いことを表す。
	ErrSampleRowsRequired = errors.New("sample rows: table needs at least one row")
	// ErrSampleRowsTooMany は、テーブル 1 つの仮の行が MaxSampleRows より多いことを表す。
	ErrSampleRowsTooMany = errors.New("sample rows: too many rows in a table (max 1000)")
	// ErrSampleCellsRequired は、仮の行に列が 1 つも無いことを表す。
	ErrSampleCellsRequired = errors.New("sample rows: row needs at least one column")
	// ErrSampleCellsTooMany は、仮の行 1 つの列が MaxSampleCells より多いことを表す。
	ErrSampleCellsTooMany = errors.New("sample rows: too many columns in a row (max 1600)")
	// ErrSampleColumnDuplicate は、仮の行 1 つに同じ列を 2 回書いたことを表す。
	ErrSampleColumnDuplicate = errors.New("sample rows: column is duplicated in a row")
	// ErrSampleNameRequired は、テーブル・スキーマ・列の名前が空であることを表す。
	ErrSampleNameRequired = errors.New("sample rows: name is required")
	// ErrSampleNameInvalid は、名前が UTF-8 でないか、NUL を含むか、MaxSampleNameLength 文字より長いことを表す。
	ErrSampleNameInvalid = errors.New("sample rows: name must be UTF-8 without NUL and up to 64 characters")
	// ErrSampleValueTooLong は、値が MaxSampleValueBytes バイトより長いことを表す。
	ErrSampleValueTooLong = errors.New("sample rows: value must be up to 4096 bytes")
	// ErrSampleValueInvalid は、値が UTF-8 でないか、NUL を含むことを表す。
	ErrSampleValueInvalid = errors.New("sample rows: value must be UTF-8 without NUL")
)
