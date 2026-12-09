// Package golangmigrate は、golang-migrate 形式のマイグレーションのフォルダを読む。
package golangmigrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// ErrFileName は、.sql のファイルの名前が golang-migrate の形に合わないか、up のファイルの拡張子が .sql でないことを表す。
var ErrFileName = errors.New("migration: file name must be <version>_<name>.up.sql or <version>_<name>.down.sql")

// ErrNotDirectory は、マイグレーションのフォルダの値がフォルダでないことを表す。
var ErrNotDirectory = errors.New("migration: not a directory")

// ErrUnreadable は、マイグレーションのフォルダやその中のファイルが読めないことを表す。
var ErrUnreadable = errors.New("migration: cannot read")

// ErrNotRegularFile は、up のファイルや .sql の名前のものが普通のファイルでない（FIFO など）ことを表す。
var ErrNotRegularFile = errors.New("migration: not a regular file")

// fileNamePattern は golang-migrate のファイルの名前。golang-migrate の source.Regex（master a746b10）と同じ。
// RE2 の \d は [0-9] だけに当たる。1つ目が版、2つ目が名前、3つ目が向き、4つ目が拡張子。
var fileNamePattern = regexp.MustCompile(`^(\d+)_(.*)\.(down|up)\.(.*)$`)

var _ usecase.MigrationReader = (*Reader)(nil)

// Reader は golang-migrate 形式のマイグレーションのフォルダを読む。
type Reader struct{}

// NewReader は Reader を作る。
func NewReader() *Reader {
	return &Reader{}
}

// Read は dir の直下の <版>_<名前>.up.sql を読み、版の順に並べて返す。
// 名前の分け方は golang-migrate と同じで、版は最初の「_」の前の数、名前は向きの前まで（空でもよい）。
//   - dir が無い・読めない・フォルダでなければ、migrations.dir の *domain.FieldError を返す
//   - golang-migrate と同じく、中のフォルダは読まない。シンボリックリンクはたどる
//   - <版>_<名前>.down.<拡張子> は開かない。down だけで up の無い版は並びに入れない
//   - 形に合わない .sql のファイル（.SQL など大文字を含む拡張子も）と、拡張子が .sql でない up のファイルは名前の誤りとして返す
//   - それ以外のファイル（README など）と、「.」で始まる隠しファイルは読まない
//   - up のファイルでも普通のファイルでないもの（FIFO など）は、開かずにそのファイルの誤りとして返す
//
// 形に合わないファイル、読めないファイル（切れたリンクも）、同じ版の重なりがあれば、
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

	s := &scan{}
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

// scan は、読めた版と誤りをためる。
type scan struct {
	ms   []domain.Migration
	errs []*domain.MigrationFileError
}

// dir は、フォルダ path の直下を読む。止めるよう ctx で求められたときだけ誤りを返す。読めないものは s.errs にためる。
func (s *scan) dir(ctx context.Context, path string) error {
	entries, err := os.ReadDir(path)
	if err != nil {
		s.unreadable(path, err)

		return nil
	}

	// 中の名前は読めても辿れない（x の無い）フォルダは、ファイルごとでなくフォルダの誤り1つにする。
	// lstat は子そのものの権限を見ないので、権限で断られるのはフォルダを辿れないときだけ。
	if len(entries) > 0 {
		if _, err := os.Lstat(filepath.Join(path, entries[0].Name())); errors.Is(err, fs.ErrPermission) {
			s.unreadable(path, err)

			return nil
		}
	}

	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled: %w", err)
		}

		if strings.HasPrefix(e.Name(), ".") {
			continue
		}

		s.entry(filepath.Join(path, e.Name()), e.Name())
	}

	return nil
}

// entry は、名前で読むものを決めてから、読むものだけを stat する。
func (s *scan) entry(path, name string) {
	fn, ok := parseFileName(name)

	switch {
	case ok && fn.direction == "down":
		return
	case !ok && !strings.EqualFold(filepath.Ext(name), ".sql"):
		return
	}

	info, err := os.Stat(path)

	switch {
	case err != nil:
		s.unreadable(path, err)
	case info.IsDir():
	case !info.Mode().IsRegular():
		// FIFO などは開くと止まることがあるので、開かずに誤りにする。
		s.fail(path, ErrNotRegularFile)
	case !ok || fn.ext != "sql":
		s.fail(path, ErrFileName)
	default:
		s.file(path, fn.version, fn.name)
	}
}

func (s *scan) file(path, version, name string) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		s.unreadable(path, err)

		return
	}

	description, err := domain.MigrationDescriptionFromSQL(string(data))
	if err != nil {
		s.fail(path, err)

		return
	}

	m, err := domain.NewMigration(domain.MigrationParams{
		File:        path,
		Version:     version,
		Name:        name,
		Description: description,
	})
	if err != nil {
		s.fail(path, err)

		return
	}

	s.ms = append(s.ms, m)
}

// unreadable は、読めなかった理由を path の誤りとしてためる。理由に入っているパスは誤りの頭と重なるので除く。
func (s *scan) unreadable(path string, err error) {
	s.fail(path, fmt.Errorf("%w: %w", ErrUnreadable, withoutPath(err)))
}

func (s *scan) fail(path string, err error) {
	if fe, ok := errors.AsType[*domain.MigrationFileError](err); ok {
		s.errs = append(s.errs, fe)

		return
	}

	s.errs = append(s.errs, &domain.MigrationFileError{Files: []string{path}, Err: err})
}

// withoutPath は、*fs.PathError ならパスを除いた理由だけを返す。
func withoutPath(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}

	return err
}

// fileName は、golang-migrate の形に合うファイルの名前を分けたもの。
type fileName struct {
	version   string
	name      string
	direction string
	ext       string
}

// parseFileName は name を golang-migrate の形で分ける。形に合わなければ ok は偽。
func parseFileName(name string) (fileName, bool) {
	m := fileNamePattern.FindStringSubmatch(name)
	if len(m) != fileNamePattern.NumSubexp()+1 {
		return fileName{}, false
	}

	return fileName{version: m[1], name: m[2], direction: m[3], ext: m[4]}, true
}
