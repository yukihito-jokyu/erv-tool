package domain

import "errors"

var (
	// ErrMySQLVersion は、MySQL のサーバーの版（SELECT VERSION()）を、主版.副版.修正版 の形で読めないことを表す。
	ErrMySQLVersion = errors.New("mysql version: must start with major.minor.patch, each below 100")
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
	// ErrSQLFlowsTooMany は、SQL の動き（sqlFlows）が MaxSQLFlows より多いことを表す。
	ErrSQLFlowsTooMany = errors.New("build setting: too many sql flows")
	// ErrSQLFlowNameDuplicate は、同じ名前の SQL の動きが2つ以上あることを表す。
	ErrSQLFlowNameDuplicate = errors.New("build setting: sql flow name is duplicated")
	// ErrSQLFlowNameHasControlChar は、SQL の動きの名前が改行などの見えない文字を含むことを表す。
	ErrSQLFlowNameHasControlChar = errors.New(
		"build setting: sql flow name must not contain control or invisible characters",
	)
	// ErrSQLFlowNameTooLong は、SQL の動きの名前が MaxSQLFlowNameLen 文字より長いことを表す。
	ErrSQLFlowNameTooLong = errors.New("build setting: sql flow name is too long")
	// ErrSQLFlowSQLTooLong は、SQL が MaxSQLFlowSQLBytes バイトより長いことを表す。
	ErrSQLFlowSQLTooLong = errors.New("build setting: sql is too long")
	// ErrSQLFlowParamsTooMany は、パラメータが MaxSQLFlowParams より多いことを表す。
	ErrSQLFlowParamsTooMany = errors.New("build setting: too many params")
	// ErrSQLFlowParamCount は、パラメータの数が SQL の $n（MySQL では ?）の数と合わないことを表す。
	ErrSQLFlowParamCount = errors.New("build setting: params must have one value for each placeholder in sql")
	// ErrSQLParamTooLong は、パラメータの値が MaxSQLParamBytes バイトより長いことを表す。
	ErrSQLParamTooLong = errors.New("build setting: param is too long")
	// ErrSQLFlowVersionNotFound は、SQL の動きの版のマイグレーションが無いことを表す。
	ErrSQLFlowVersionNotFound = errors.New("build setting: no migration has the version")
	// ErrTableGroupsTooMany は、テーブルのグループ（groups）が MaxTableGroups より多いことを表す。
	ErrTableGroupsTooMany = errors.New("build setting: too many table groups")
	// ErrTableGroupNameDuplicate は、同じ名前のグループが2つ以上あることを表す。
	ErrTableGroupNameDuplicate = errors.New("build setting: table group name is duplicated")
	// ErrTableGroupNameReserved は、グループの名前が、どのグループにも入らないテーブルの帯の名前（UnclassifiedGroupName）であることを表す。
	ErrTableGroupNameReserved = errors.New("build setting: table group name is reserved")
	// ErrTableGroupNameHasControlChar は、グループの名前が改行などの見えない文字を含むことを表す。
	ErrTableGroupNameHasControlChar = errors.New(
		"build setting: table group name must not contain control or invisible characters",
	)
	// ErrTableGroupNameTooLong は、グループの名前が MaxTableGroupNameLen 文字より長いことを表す。
	ErrTableGroupNameTooLong = errors.New("build setting: table group name is too long")
	// ErrTableGroupTablesTooMany は、グループのテーブルの型が MaxTableGroupTables より多いことを表す。
	ErrTableGroupTablesTooMany = errors.New("build setting: too many tables in a table group")
	// ErrTablePatternHasControlChar は、テーブルの型が改行などの見えない文字を含むことを表す。
	ErrTablePatternHasControlChar = errors.New(
		"build setting: table pattern must not contain control or invisible characters",
	)
	// ErrTablePatternTooLong は、テーブルの型が MaxTablePatternLength 文字より長いことを表す。
	ErrTablePatternTooLong = errors.New("build setting: table pattern is too long")
	// ErrTenantColumnsTooMany は、テナントの列の型（tenantColumns）が MaxTenantColumns より多いことを表す。
	ErrTenantColumnsTooMany = errors.New("build setting: too many tenant columns")
	// ErrColumnPatternHasControlChar は、列の型が改行などの見えない文字を含むことを表す。
	ErrColumnPatternHasControlChar = errors.New(
		"build setting: column pattern must not contain control or invisible characters",
	)
	// ErrColumnPatternTooLong は、列の型が MaxColumnPatternLength 文字より長いことを表す。
	ErrColumnPatternTooLong = errors.New("build setting: column pattern is too long")

	// ErrRelationRecordsTooMany は、関連の記録（relations）が MaxRelationRecords より多いことを表す。
	ErrRelationRecordsTooMany = errors.New("relation record: too many relations")
	// ErrRelationRecordStateInvalid は、記録の状態が confirmed・excluded のどちらでもないことを表す。
	ErrRelationRecordStateInvalid = errors.New("relation record: state must be confirmed or excluded")
	// ErrRelationRecordNameHasControlChar は、記録のスキーマ・テーブル・列の名前が改行などの見えない文字を含むことを表す。
	ErrRelationRecordNameHasControlChar = errors.New(
		"relation record: name must not contain control or invisible characters",
	)
	// ErrRelationRecordNameTooLong は、記録のスキーマ・テーブル・列の名前が MaxRelationRecordNameLen 文字より長いことを表す。
	ErrRelationRecordNameTooLong = errors.New("relation record: name is too long")
	// ErrRelationRecordReasonHasControlChar は、記録の根拠が改行などの見えない文字を含むことを表す。
	ErrRelationRecordReasonHasControlChar = errors.New(
		"relation record: reason must not contain control or invisible characters",
	)
	// ErrRelationRecordReasonTooLong は、記録の根拠が MaxRelationRecordReasonLen 文字より長いことを表す。
	ErrRelationRecordReasonTooLong = errors.New("relation record: reason is too long")
	// ErrRelationRecordTableNotFound は、記録のテーブルが、最後の版のスキーマに無いことを表す。
	ErrRelationRecordTableNotFound = errors.New("relation record: table is not in the schema of the last version")
	// ErrRelationRecordTableAmbiguous は、スキーマを書いていない記録のテーブルの名前が、最後の版の 2 つ以上のスキーマにあることを表す。
	ErrRelationRecordTableAmbiguous = errors.New("relation record: table is in more than one schema")
	// ErrRelationRecordColumnNotFound は、記録の列が、最後の版のスキーマのそのテーブルに無いことを表す。
	ErrRelationRecordColumnNotFound = errors.New("relation record: column is not in the schema of the last version")
	// ErrRelationRecordDuplicate は、同じ列から同じ先への関連の記録が 2 つ以上あることを表す。
	ErrRelationRecordDuplicate = errors.New("relation record: relation is recorded more than once")
	// ErrRelationRecordExcludedForeignKey は、最後の版で外部キーの制約がある関連を、除外と記録したことを表す。
	ErrRelationRecordExcludedForeignKey = errors.New("relation record: relation with a foreign key cannot be excluded")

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
	// ErrMigrationStatementLine は、流す文が始まるファイルの中の行が、文ごとに無いか、1 から 2147483647 までに無いことを表す。
	ErrMigrationStatementLine = errors.New(
		"migration: statement line must be given for each statement, between 1 and 2147483647",
	)
	// ErrMigrationSQLNotUTF8 は、マイグレーションの SQL が UTF-8 でないことを表す。
	ErrMigrationSQLNotUTF8 = errors.New("migration: sql must be UTF-8")

	// ErrSnapshotVersionRequired は、スナップショットに版が無いことを表す。
	ErrSnapshotVersionRequired = errors.New("snapshot: version is required")
	// ErrSnapshotVersionOrder は、スナップショットが版の順に並んでいないか、同じ版が2つ以上あることを表す。
	ErrSnapshotVersionOrder = errors.New("snapshot: versions must be in ascending order without duplicates")
	// ErrDataChangeKindInvalid は、データの変わり方の種類が insert・update・delete・unknown のどれでもないことを表す。
	ErrDataChangeKindInvalid = errors.New("data change: kind must be insert, update, delete or unknown")
	// ErrDataChangeRowsOutOfRange は、変えた行の数が 0 から MaxDataChangeRows の外にあることを表す。
	ErrDataChangeRowsOutOfRange = errors.New("data change: rows must be between 0 and 2^53-1")
	// ErrSampleTablesTooMany は、仮の行を入れるテーブルが MaxSampleTables より多いことを表す。
	ErrSampleTablesTooMany = errors.New("sample rows: too many tables (max 100)")
	// ErrSampleTableDuplicate は、同じテーブルを 2 回書いたことを表す。
	ErrSampleTableDuplicate = errors.New("sample rows: table is duplicated")
	// ErrSampleRowsRequired は、テーブルに仮の行が 1 つも無いことを表す。
	ErrSampleRowsRequired = errors.New("sample rows: table needs at least one row")
	// ErrSampleRowsTooMany は、テーブル 1 つの仮の行が MaxSampleRows より多いことを表す。
	ErrSampleRowsTooMany = errors.New("sample rows: too many rows in a table (max 1000)")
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
	// ErrSQLStageUnsupported は、SQL を段階に分けられない形であることを表す。その SQL は 1 段階で流す。
	ErrSQLStageUnsupported = errors.New("sql stages: cannot split the sql into stages")
	// ErrSQLStageMismatch は、段階の SQL の結果が、元の SQL の結果につながらないことを表す（分け方の誤り）。
	ErrSQLStageMismatch = errors.New("sql stages: the stages do not lead to the result of the sql")
	// ErrSQLQueryResultWidth は、SQL の結果の行の値の数が、列の数と違うことを表す。
	ErrSQLQueryResultWidth = errors.New("sql query: a row must have one value for each column")
	// ErrSQLQueryResultAffected は、文が扱った行の数が、返した行の数より少ないか、上限を超えることを表す。
	ErrSQLQueryResultAffected = errors.New(
		"sql query: affected rows must be between the returned rows and 2147483647")
	// ErrSQLQueryRejected は、DB が SQL を誤りとして断ったことを表す。接続が切れたなどの誤りは含めない。
	ErrSQLQueryRejected = errors.New("sql query: the database rejected the sql")
	// ErrSQLParamType は、DB がパラメータの型を決められなかったことを表す。SQL に $1::int のように型を書くと流せる。
	ErrSQLParamType = errors.New("sql query: the database could not tell the type of a param; write it like $1::int")
	// ErrSchemaNameRequired は、スキーマの中のものの名前が空であることを表す。
	ErrSchemaNameRequired = errors.New("schema: name is required")
	// ErrSchemaNameTooLong は、名前が 64 文字より長いことを表す。
	ErrSchemaNameTooLong = errors.New("schema: name must be at most 64 characters")
	// ErrSchemaNameDuplicate は、同じ所に同じ名前（列では同じ内部の番号）のものが2つ以上あることを表す。
	ErrSchemaNameDuplicate = errors.New("schema: name is duplicated")
	// ErrSchemaNotUTF8 は、名前・コメント・定義などの文字列が UTF-8 でないことを表す。
	ErrSchemaNotUTF8 = errors.New("schema: text must be valid UTF-8")
	// ErrSchemaTableKindInvalid は、テーブルの種類が table・view・materialized_view のどれでもないことを表す。
	ErrSchemaTableKindInvalid = errors.New("schema: table kind must be table, view or materialized_view")
	// ErrSchemaTableHasDefinition は、ビューでないテーブルに定義があることを表す。
	ErrSchemaTableHasDefinition = errors.New("schema: only a view has a definition")
	// ErrSchemaViewDefinitionRequired は、ビューの定義が無いことを表す。
	ErrSchemaViewDefinitionRequired = errors.New("schema: view definition is required")
	// ErrSchemaViewHasKeys は、ビューに制約があるか、マテリアライズドでないビューに索引があることを表す。
	ErrSchemaViewHasKeys = errors.New("schema: a view has no constraints, and only a materialized view has indexes")
	// ErrSchemaParentsInvalid は、親の数がつながりの種類と合わないか（パーティションは 1 つ、継承は 1 つ以上、ほかは無し）、
	// つながりの種類が partition・inheritance のどちらでもないか、テーブルでないものに親があることを表す。
	ErrSchemaParentsInvalid = errors.New(
		"schema: a partition has one parent, an inheriting table has one or more, and others have none",
	)
	// ErrSchemaParentNotFound は、親のテーブルがスキーマに無いか、テーブルでないことを表す。
	ErrSchemaParentNotFound = errors.New("schema: parent table is not found")
	// ErrSchemaParentCycle は、親をたどると自分に戻ることを表す（自分を親にするものを含む）。
	ErrSchemaParentCycle = errors.New("schema: parent tables form a cycle")
	// ErrSchemaParentKindMixed は、同じ親に、パーティションの子と継承の子の両方があることを表す。
	ErrSchemaParentKindMixed = errors.New("schema: a parent has both partitions and inheritance children")
	// ErrSchemaInheritedWithoutParent は、親の無いテーブルに、親から写した列・制約・索引があることを表す。
	ErrSchemaInheritedWithoutParent = errors.New("schema: only a table with parents has inherited items")
	// ErrSchemaColumnNumberOutOfRange は、列の内部の番号が 1 から 32767 の外にあることを表す。
	ErrSchemaColumnNumberOutOfRange = errors.New("schema: column number must be between 1 and 32767")
	// ErrSchemaColumnNumberDuplicate は、1 つのテーブルに同じ内部の番号の列が2つ以上あることを表す。
	ErrSchemaColumnNumberDuplicate = errors.New("schema: column number is duplicated")
	// ErrSchemaColumnTypeRequired は、列の型が無いことを表す。
	ErrSchemaColumnTypeRequired = errors.New("schema: column type is required")
	// ErrSchemaColumnGeneratedWithDefault は、生成列に既定値があることを表す。
	ErrSchemaColumnGeneratedWithDefault = errors.New("schema: generated column has a default")
	// ErrSchemaPartitionsInvalid は、パーティションの分け方とパーティションの有無が合わないか（分け方があればパーティションが
	// 1 つ以上、無ければ無し）、テーブルでないものにパーティションがあることを表す。
	ErrSchemaPartitionsInvalid = errors.New(
		"schema: only a table with a partitioning method has partitions, and it has at least one",
	)
	// ErrSchemaUnloggedNotTable は、テーブルでないもの（ビュー・マテリアライズドビュー）が UNLOGGED であることを表す。
	ErrSchemaUnloggedNotTable = errors.New("schema: only a table is unlogged")
	// ErrSchemaColumnNotFound は、制約や索引が、テーブルに無い列を指していることを表す。
	ErrSchemaColumnNotFound = errors.New("schema: column is not found")
	// ErrSchemaConstraintKindInvalid は、制約の種類が primary_key・unique・foreign_key・check のどれでもないことを表す。
	ErrSchemaConstraintKindInvalid = errors.New(
		"schema: constraint kind must be primary_key, unique, foreign_key or check",
	)
	// ErrSchemaConstraintColumnsRequired は、主キー・UNIQUE・外部キーに列が無いことを表す。
	ErrSchemaConstraintColumnsRequired = errors.New("schema: key constraint needs columns")
	// ErrSchemaForeignKeyColumnsMismatch は、外部キーの列と、指す先の列の数が違うことを表す。
	ErrSchemaForeignKeyColumnsMismatch = errors.New("schema: foreign key must reference as many columns as it has")
	// ErrSchemaReferenceNotForeignKey は、外部キーでない制約に、指す先か PERIOD か、確かめられていない印があることを表す。
	ErrSchemaReferenceNotForeignKey = errors.New("schema: only a foreign key references a table")
	// ErrSchemaIndexColumnsRequired は、索引にキーの列も式も無いことを表す。
	ErrSchemaIndexColumnsRequired = errors.New("schema: index needs columns")
	// ErrSchemaIndexKeyInvalid は、索引のキーが、列と式のどちらか一方だけを持つのでないことを表す。
	ErrSchemaIndexKeyInvalid = errors.New("schema: index key must be either a column or an expression")
	// ErrSchemaDefinitionRequired は、制約・索引・トリガー・関数の定義が無いことを表す。
	ErrSchemaDefinitionRequired = errors.New("schema: definition is required")
	// ErrSchemaTriggerStateInvalid は、トリガーの状態が、空（ENABLE）・disabled・replica・always のどれでもないことを表す。
	ErrSchemaTriggerStateInvalid = errors.New("schema: trigger state must be enabled, disabled, replica or always")
	// ErrSchemaExtensionVersionRequired は、拡張の版が無いことを表す。
	ErrSchemaExtensionVersionRequired = errors.New("schema: extension version is required")
)
