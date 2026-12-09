// Package flyway は、Flyway 形式のマイグレーションのフォルダを読む。
package flyway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// ErrFileName は、.sql のファイルの名前が Flyway の形に合わないことを表す。
var ErrFileName = errors.New("migration: file name must be V<version>__<name>.sql or R__<name>.sql")

// ErrNotDirectory は、マイグレーションのフォルダの値がフォルダでないことを表す。
var ErrNotDirectory = errors.New("migration: not a directory")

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

var _ usecase.MigrationReader = (*Reader)(nil)

// Reader は Flyway 形式のマイグレーションのフォルダを読む。
type Reader struct{}

// NewReader は Reader を作る。
func NewReader() *Reader {
	return &Reader{}
}

// Read は dir の下を（フォルダの中のフォルダも）読み、V<版>__<名前>.sql を版の順に並べて返す。
// 名前は Flyway と同じく、最初の __ で版と名前に分ける。名前は無くてもよい（V1.sql・V1__.sql・R__.sql）。
//   - dir がフォルダでなければ、migrations.dir の *domain.FieldError を返す
//   - シンボリックリンクはたどる。同じフォルダは、別のリンクから着いても1回だけ読む
//   - 拡張子が .sql でないファイル（README など）は読まない。拡張子の大文字と小文字は区別しない
//   - R__<名前>.sql（繰り返しのマイグレーション）は版を持たないので並びに入れない
//   - Flyway のコールバック（afterMigrate.sql・beforeEachMigrate__<名前>.sql など）は版でないので並びに入れない
//   - 「.」で始まる隠しファイル・隠しフォルダは読まない
//
// 形に合わない .sql のファイルや、同じ版の重なりがあれば、全部を *domain.InvalidMigrationsError で返す。
func (*Reader) Read(_ context.Context, dir string) (domain.Migrations, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return domain.Migrations{}, fmt.Errorf("read migrations dir: %w", err)
	}

	if !info.IsDir() {
		return domain.Migrations{}, &domain.FieldError{
			Field: domain.FieldMigrationsDir,
			Err:   fmt.Errorf("%s: %w", dir, ErrNotDirectory),
		}
	}

	s := &scan{visited: map[string]bool{}}
	if err = s.dir(dir); err != nil {
		return domain.Migrations{}, fmt.Errorf("read migrations dir: %w", err)
	}

	migrations, err := domain.NewMigrations(s.ms)

	if ie, ok := errors.AsType[*domain.InvalidMigrationsError](err); ok {
		s.errs = append(s.errs, ie.Errors...)
	}

	if len(s.errs) > 0 {
		slices.SortStableFunc(s.errs, func(a, b *domain.MigrationFileError) int {
			return strings.Compare(a.Files[0], b.Files[0])
		})

		return domain.Migrations{}, &domain.InvalidMigrationsError{Errors: s.errs}
	}

	return migrations, nil
}

// scan は、フォルダをたどって読めた版と誤りをためる。
type scan struct {
	visited map[string]bool
	ms      []domain.Migration
	errs    []*domain.MigrationFileError
}

func (s *scan) dir(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("resolve dir: %w", err)
	}

	if s.visited[resolved] {
		return nil
	}

	s.visited[resolved] = true

	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Errorf("read dir: %w", err)
	}

	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}

		if err := s.entry(filepath.Join(path, e.Name()), e.Name()); err != nil {
			return err
		}
	}

	return nil
}

func (s *scan) entry(path, name string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat: %w", err)
	}

	if info.IsDir() {
		return s.dir(path)
	}

	if !strings.EqualFold(filepath.Ext(name), ".sql") {
		return nil
	}

	m, ok, err := readMigration(path, name)

	var fe *domain.MigrationFileError

	switch {
	case errors.As(err, &fe):
		s.errs = append(s.errs, fe)
	case err != nil:
		return err
	case ok:
		s.ms = append(s.ms, m)
	}

	return nil
}

func readMigration(path, name string) (domain.Migration, bool, error) {
	base, ok := strings.CutSuffix(name, ".sql")
	if !ok {
		return domain.Migration{}, false, &domain.MigrationFileError{Files: []string{path}, Err: ErrFileName}
	}

	if isCallback(base) || isRepeatable(base) {
		return domain.Migration{}, false, nil
	}

	rest, ok := strings.CutPrefix(base, "V")
	if !ok {
		return domain.Migration{}, false, &domain.MigrationFileError{Files: []string{path}, Err: ErrFileName}
	}

	version, description, _ := strings.Cut(rest, "__")

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return domain.Migration{}, false, fmt.Errorf("read migration: %w", err)
	}

	m, err := domain.NewMigration(domain.MigrationParams{
		File:        path,
		Version:     version,
		Name:        description,
		Description: domain.MigrationDescriptionFromSQL(string(data)),
	})
	if err != nil {
		return domain.Migration{}, false, fmt.Errorf("new migration: %w", err)
	}

	return m, true, nil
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
