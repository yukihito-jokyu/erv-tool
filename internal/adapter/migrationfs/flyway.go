package migrationfs

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// ErrFlywayFileName は、.sql のファイルの名前が Flyway の形に合わないことを表す。
var ErrFlywayFileName = errors.New("migration: file name must be V<version>__<name>.sql or R__<name>.sql")

// callbackEvents は、Flyway の SQL コールバックの名前（<イベント>.sql か <イベント>__<名前>.sql）に使うイベント。
// Flyway の org.flywaydb.core.api.callback.Event の id と同じ（main 106acda1）。
var callbackEvents = map[string]bool{
	"beforeClean":                    true,
	"afterClean":                     true,
	"afterCleanError":                true,
	"beforeMigrate":                  true,
	"beforeEachMigrate":              true,
	"beforeEachMigrateStatement":     true,
	"afterEachMigrateStatement":      true,
	"afterEachMigrateStatementError": true,
	"afterEachMigrate":               true,
	"afterEachMigrateError":          true,
	"beforeRepeatables":              true,
	"afterVersioned":                 true,
	"afterMigrateApplied":            true,
	"afterMigrate":                   true,
	"afterMigrateError":              true,
	"beforeUndo":                     true,
	"beforeEachUndo":                 true,
	"beforeEachUndoStatement":        true,
	"afterEachUndoStatement":         true,
	"afterEachUndoStatementError":    true,
	"afterEachUndo":                  true,
	"afterEachUndoError":             true,
	"afterUndo":                      true,
	"afterUndoError":                 true,
	"beforeValidate":                 true,
	"afterValidate":                  true,
	"afterValidateError":             true,
	"beforeBaseline":                 true,
	"afterBaseline":                  true,
	"afterBaselineError":             true,
	"beforeRepair":                   true,
	"afterRepair":                    true,
	"afterRepairError":               true,
	"beforeInfo":                     true,
	"afterInfo":                      true,
	"afterInfoError":                 true,
	"afterMigrateOperationFinish":    true,
	"afterInfoOperationFinish":       true,
	"afterCleanOperationFinish":      true,
	"afterValidateOperationFinish":   true,
	"afterUndoOperationFinish":       true,
	"afterRepairOperationFinish":     true,
	"afterBaselineOperationFinish":   true,
	"afterReportGenerated":           true,
	"createSchema":                   true,
	"beforeCreateSchema":             true,
	"beforeConnect":                  true,
	"afterConnect":                   true,
}

// NewFlywayReader は、Flyway 形式のマイグレーションのフォルダを読む Reader を作る。
// Read は dir の下を（フォルダの中のフォルダも）読み、V<版>__<名前>.sql を版の順に並べて返す。
// 名前は Flyway と同じく、最初の __ で版と名前に分ける。名前は無くてもよい（V1.sql・V1__.sql・R__.sql）。
//   - シンボリックリンクはたどる。同じフォルダは、別のリンクから着いても1回だけ読む
//   - 拡張子が .sql でないファイル（README など）は読まない。.SQL など大文字を含む拡張子のファイルは、読まずに名前の誤りとして返す
//   - R__<名前>.sql（繰り返しのマイグレーション）は版を持たないので並びに入れない
//   - Flyway のコールバック（afterMigrate.sql・beforeEachMigrate__<名前>.sql など）は版でないので並びに入れない
//   - 流す先が PostgreSQL なら、Flyway と同じくファイルを文に分けて 1 つずつ流し、版の文の全部を 1 つのトランザクションで囲む。
//     版が自分でトランザクションを開け閉めする（BEGIN・COMMIT などを書いた）なら囲まない。ほかの DB ではファイル全体を 1 つにする
func NewFlywayReader() *Reader {
	return &Reader{format: format{
		recursive: true,
		candidate: func(name string) bool { return strings.EqualFold(filepath.Ext(name), ".sql") },
		parseName: parseFlywayName,
		versions:  oneVersion(wholeFile, flywayStatements),
	}}
}

// flywayStatements は、流す先が PostgreSQL なら sql を文に分け、文と、文が始まるファイルの中の行を返す。
// 文の全部を 1 つのトランザクションで囲んで流す。ただし、版が自分でトランザクションを開け閉めするなら囲まない。
// MySQL では、Flyway と同じく DELIMITER の命令を読み、区切りで問い合わせに分ける（mysqlStatements）。
func flywayStatements(sql string, dialect domain.Dialect) (fileVersion, error) {
	if dialect == domain.DialectMySQL {
		return mysqlStatements(sql), nil
	}

	if dialect != domain.DialectPostgres {
		return wholeFileStatement(sql, dialect)
	}

	split := domain.SplitPostgresSQL(sql)
	v := fileVersion{
		statements:    make([]string, 0, len(split)),
		lines:         make([]int, 0, len(split)),
		inTransaction: !slices.ContainsFunc(split, domain.PostgresStatement.ControlsTransaction),
	}

	for _, s := range split {
		v.statements = append(v.statements, s.SQL())
		v.lines = append(v.lines, s.Line())
	}

	return v, nil
}

// mysqlStatements は、sql を DELIMITER の命令で問い合わせに分ける。DELIMITER が無ければ、ファイルの全体を 1 つの問い合わせにする。
// MySQL は DDL の前後で暗黙に確定するので、トランザクションで囲まない。
func mysqlStatements(sql string) fileVersion {
	var v fileVersion

	for _, s := range domain.SplitMySQLDelimiters(sql) {
		v.statements = append(v.statements, s.SQL())
		v.lines = append(v.lines, s.Line())
	}

	if len(v.statements) == 0 {
		return fileVersion{statements: []string{sql}}
	}

	return v
}

func parseFlywayName(name string) (fileName, bool, error) {
	base, ok := strings.CutSuffix(name, ".sql")
	if !ok {
		return fileName{}, false, ErrFlywayFileName
	}

	if isCallback(base) || isRepeatable(base) {
		return fileName{}, false, nil
	}

	rest, ok := strings.CutPrefix(base, "V")
	if !ok {
		return fileName{}, false, ErrFlywayFileName
	}

	version, description, _ := strings.Cut(rest, "__")

	return fileName{version: version, name: description}, true, nil
}

// isCallback は、拡張子を除いた名前が Flyway の SQL コールバック（<イベント> か <イベント>__<名前>）かを返す。
func isCallback(base string) bool {
	event, _, _ := strings.Cut(base, "__")

	return callbackEvents[event]
}

// isRepeatable は、拡張子を除いた名前が R__<名前> か R（Flyway の繰り返しのマイグレーション）かを返す。
func isRepeatable(base string) bool {
	rest, ok := strings.CutPrefix(base, "R")

	return ok && (rest == "" || strings.HasPrefix(rest, "__"))
}
