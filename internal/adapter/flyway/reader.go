// Package flyway は、Flyway 形式のマイグレーションのフォルダを読む。
package flyway

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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

// ErrUnreadable は、マイグレーションのフォルダの中のファイルやフォルダが読めないことを表す。
var ErrUnreadable = errors.New("migration: cannot read")

// ErrNotRegularFile は、.sql の名前のものが普通のファイルでない（FIFO など）ことを表す。
var ErrNotRegularFile = errors.New("migration: not a regular file")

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
//   - dir が無い・読めない・フォルダでなければ、migrations.dir の *domain.FieldError を返す
//   - シンボリックリンクはたどる。同じフォルダは、別のリンクから着いても1回だけ読む
//   - 拡張子が .sql でないファイル（README など）は読まない。.SQL など大文字を含む拡張子のファイルは、読まずに名前の誤りとして返す
//   - R__<名前>.sql（繰り返しのマイグレーション）は版を持たないので並びに入れない
//   - Flyway のコールバック（afterMigrate.sql・beforeEachMigrate__<名前>.sql など）は版でないので並びに入れない
//   - 「.」で始まる隠しファイル・隠しフォルダは読まない
//   - 拡張子が .sql でも普通のファイルでないもの（FIFO など）は、開かずにそのファイルの誤りとして返す
//
// 形に合わない .sql のファイル、読めないファイルやフォルダ（切れたリンクも）、同じ版の重なりがあれば、
// 全部を *domain.InvalidMigrationsError で返す。
func (*Reader) Read(ctx context.Context, dir string) (domain.Migrations, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return domain.Migrations{}, &domain.FieldError{
			Field: domain.FieldMigrationsDir,
			Err:   fmt.Errorf("%s: %w: %w", dir, ErrUnreadable, withoutPath(err)),
		}
	}

	if !info.IsDir() {
		return domain.Migrations{}, &domain.FieldError{
			Field: domain.FieldMigrationsDir,
			Err:   fmt.Errorf("%s: %w", dir, ErrNotDirectory),
		}
	}

	s := &scan{visited: map[string]bool{}}
	if err = s.dir(ctx, dir); err != nil {
		return domain.Migrations{}, fmt.Errorf("read migrations dir: %w", err)
	}

	migrations, err := domain.NewMigrations(s.ms)

	ie, ok := errors.AsType[*domain.InvalidMigrationsError](err)

	switch {
	case ok:
		s.errs = append(s.errs, ie.Errors...)
	case err != nil:
		return domain.Migrations{}, fmt.Errorf("new migrations: %w", err)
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

// dir は path の中を読む。止めるよう ctx で求められたときだけ誤りを返す。読めないものは s.errs にためる。
func (s *scan) dir(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled: %w", err)
	}

	resolved, err := realDir(path)
	if err != nil {
		s.unreadable(path, err)

		return nil
	}

	if s.visited[resolved] {
		return nil
	}

	s.visited[resolved] = true

	entries, err := os.ReadDir(path)
	if err != nil {
		s.unreadable(path, err)

		return nil
	}

	// 中の名前は読めても辿れない（x の無い）フォルダは、子ごとでなくフォルダの誤り1つにする。
	// lstat は子そのものの権限を見ないので、権限で断られるのはフォルダを辿れないときだけ。
	if len(entries) > 0 {
		if _, err := os.Lstat(filepath.Join(path, entries[0].Name())); errors.Is(err, fs.ErrPermission) {
			s.unreadable(path, err)

			return nil
		}
	}

	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}

		if err := s.entry(ctx, filepath.Join(path, e.Name()), e.Name()); err != nil {
			return err
		}
	}

	return nil
}

func (s *scan) entry(ctx context.Context, path, name string) error {
	info, err := os.Stat(path)

	switch {
	case err != nil:
		s.unreadable(path, err)
	case info.IsDir():
		return s.dir(ctx, path)
	case !strings.EqualFold(filepath.Ext(name), ".sql"):
	case !info.Mode().IsRegular():
		// FIFO などは開くと止まることがあるので、開かずに誤りにする。
		s.fail(path, ErrNotRegularFile)
	default:
		s.file(path, name)
	}

	return nil
}

func (s *scan) file(path, name string) {
	base, ok := strings.CutSuffix(name, ".sql")
	if !ok {
		s.fail(path, ErrFileName)

		return
	}

	if isCallback(base) || isRepeatable(base) {
		return
	}

	rest, ok := strings.CutPrefix(base, "V")
	if !ok {
		s.fail(path, ErrFileName)

		return
	}

	version, description, _ := strings.Cut(rest, "__")

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		s.unreadable(path, err)

		return
	}

	sqlDescription, err := domain.MigrationDescriptionFromSQL(string(data))
	if err != nil {
		s.fail(path, err)

		return
	}

	m, err := domain.NewMigration(domain.MigrationParams{
		File:        path,
		Version:     version,
		Name:        description,
		Description: sqlDescription,
	})
	if err != nil {
		s.fail(path, err)

		return
	}

	s.ms = append(s.ms, m)
}

// realDir は、path の実体の絶対パスを返す。相対パスと絶対パスのリンクで同じフォルダに着いても、同じ値になる。
// 先に絶対パスにするのは、今いるフォルダがリンク（macOS の /tmp など）でも実体まで解くため。
func realDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("abs: %w", err)
	}

	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve: %w", err)
	}

	return resolved, nil
}

// unreadable は、読めなかった理由を path の誤りとしてためる。理由に入っているパスは誤りの頭と重なるので除く。
func (s *scan) unreadable(path string, err error) {
	s.fail(path, fmt.Errorf("%w: %w", ErrUnreadable, withoutPath(err)))
}

// withoutPath は、*fs.PathError ならパスを除いた理由だけを返す。
func withoutPath(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}

	return err
}

func (s *scan) fail(path string, err error) {
	if fe, ok := errors.AsType[*domain.MigrationFileError](err); ok {
		s.errs = append(s.errs, fe)

		return
	}

	s.errs = append(s.errs, &domain.MigrationFileError{Files: []string{path}, Err: err})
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
