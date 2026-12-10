// Package migrationfs は、マイグレーションのフォルダを、形式（Flyway・golang-migrate・goose・Liquibase・Prisma）ごとの決まりで読む。
package migrationfs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// ErrNotDirectory は、マイグレーションのフォルダの値がフォルダでないことを表す。
var ErrNotDirectory = errors.New("migration: not a directory")

// ErrUnreadable は、マイグレーションのフォルダやその中のファイルが読めないことを表す。
var ErrUnreadable = errors.New("migration: cannot read")

// ErrNotRegularFile は、読む候補の名前のものが普通のファイルでない（FIFO など）ことを表す。
var ErrNotRegularFile = errors.New("migration: not a regular file")

// ErrVersionDirLink は、版のフォルダ（Prisma の migrations/<名前>）がシンボリックリンクであることを表す。
var ErrVersionDirLink = errors.New("migration: a version folder must not be a symbolic link")

var _ usecase.MigrationReader = (*Reader)(nil)

// Reader は、1つの形式のマイグレーションのフォルダを読む。形式ごとのコンストラクタで作る。
type Reader struct {
	format format
}

// format は、形式ごとの読み方の違い。
type format struct {
	// recursive なら、フォルダの中のフォルダも読む。
	recursive bool
	// candidate は、名前から、読む候補（版のファイルか、誤りとして知らせるファイル）かを返す。
	candidate func(name string) bool
	// parseName は、候補の名前から版と名前を取る。版を持たないもの（Flyway の R__ など）は ok が偽。
	parseName func(name string) (fn fileName, ok bool, err error)
	// versions は、ファイルの中身から版を取る。1つのファイルが複数の版を持ってもよい。
	// dialect は流す先の DB の種類で、DB ごとに流すものを選ぶ形式（Liquibase）だけが使う。
	versions func(fn fileName, sql string, dialect domain.Dialect) ([]fileVersion, error)
	// ordinal があれば、版はファイルの名前から取らず、ファイルのパスを ordinal で比べた順とファイルの中の順に 1 から振る。
	ordinal func(a, b string) int
	// versionDir があれば、dir の直下のフォルダを1つの版とし、中の versionDir の名前のファイルを読む。
	// candidate と parseName はフォルダの名前に当て、直下のファイルは読まない。版のフォルダへのリンクは誤りにする。
	versionDir string
	// lock があれば、フォルダの中の lock.name の名前のファイルを、Read の src.Dialect と食い違わないか確かめる。
	// ファイルが無ければ確かめない。フォルダの中を読む形式（recursive）には使わない。
	lock *lockFile
}

// lockFile は、dir の直下にある、形式の設定のファイル（Prisma の migration_lock.toml）。
type lockFile struct {
	name  string
	check func(content string, dialect domain.Dialect) error
}

type fileName struct {
	version string
	name    string
}

type fileVersion struct {
	version     string
	name        string
	description string
	statements  []string
	// lines は、statements の文ごとの、ファイルの中で文が始まる行。無ければ、どの文も 1 行目から。
	lines []int
	// inTransaction は、流すときに、文の全部を 1 つのトランザクションで囲むこと。
	inTransaction bool
}

// oneVersion は、ファイル全体を1つの版として読む versions を作る。版と名前はファイルの名前から取る。
// descriptionSQL は中身から説明（先頭のコメント）を取る部分を返し、statements は中身から、流す先の DB の種類 dialect に
// 流す文と、文が始まるファイルの中の行と、1 つのトランザクションで囲むかを、fileVersion の statements・lines・inTransaction に入れて返す。
func oneVersion(
	descriptionSQL func(sql string) string,
	statements func(sql string, dialect domain.Dialect) (fileVersion, error),
) func(fn fileName, sql string, dialect domain.Dialect) ([]fileVersion, error) {
	return func(fn fileName, sql string, dialect domain.Dialect) ([]fileVersion, error) {
		description, err := domain.MigrationDescriptionFromSQL(descriptionSQL(sql))
		if err != nil {
			return nil, err
		}

		v, err := statements(sql, dialect)
		if err != nil {
			return nil, err
		}

		v.version, v.name, v.description = fn.version, fn.name, description

		return []fileVersion{v}, nil
	}
}

func wholeFile(sql string) string {
	return sql
}

func wholeFileStatement(sql string, _ domain.Dialect) (fileVersion, error) {
	return fileVersion{statements: []string{sql}}, nil
}

// Read は src.Dir のフォルダを読み、版のファイルを版の順に並べて返す。src.Dialect は流す先の DB の種類。
//   - src.Dir が無い・フォルダでなければ、migrations.dir の *domain.FieldError を返す。フォルダへのリンクならたどる
//   - 「.」で始まる隠しファイル・隠しフォルダは読まない
//   - 候補の名前のものが普通のファイルでない（FIFO など）なら、開かずにそのファイルの誤りとして返す
//
// 形に合わないファイル、読めないファイルやフォルダ（切れたリンクも）、同じ版の重なりがあれば、
// 全部を *domain.InvalidMigrationsError で返す。権限で dir の中を読めないときも、dir の誤りとしてここに入る。
func (r *Reader) Read(ctx context.Context, src usecase.MigrationSource) (domain.Migrations, error) {
	dir := src.Dir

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

	s := &scan{format: r.format, dialect: src.Dialect}
	if err = s.dir(ctx, dir, info); err != nil {
		return domain.Migrations{}, fmt.Errorf("read migrations dir: %w", err)
	}

	migrations, err := domain.NewMigrations(s.migrations())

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
	format  format
	dialect domain.Dialect
	visited []os.FileInfo
	files   []readFile
	errs    []*domain.MigrationFileError
}

type readFile struct {
	path     string
	versions []fileVersion
}

// dir は、info を os.Stat で得たフォルダ path の中を読む。止めるよう ctx で求められたときだけ誤りを返す。
// 読めないものは s.errs にためる。
// 読んだフォルダは os.SameFile（デバイスと inode）で見分けるので、リンクの綴りが大文字と小文字や NFC と NFD で
// 違っても、同じフォルダは1回だけ読む。
func (s *scan) dir(ctx context.Context, path string, info os.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled: %w", err)
	}

	if slices.ContainsFunc(s.visited, func(v os.FileInfo) bool { return os.SameFile(v, info) }) {
		return nil
	}

	s.visited = append(s.visited, info)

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
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled: %w", err)
		}

		if strings.HasPrefix(e.Name(), ".") {
			continue
		}

		if err := s.entry(ctx, filepath.Join(path, e.Name()), e.Name()); err != nil {
			return err
		}
	}

	return nil
}

// entry は、フォルダの中の1つを読む。中のフォルダを読む形式では、候補でない名前も、フォルダかを見るため stat する。
// そのため切れたリンクは、フォルダだったかもしれないので名前に依らず誤りになる。
func (s *scan) entry(ctx context.Context, path, name string) error {
	if s.format.lock != nil && name == s.format.lock.name {
		s.lockFile(path)

		return nil
	}

	candidate := s.format.candidate(name)
	if !candidate && !s.format.recursive {
		return nil
	}

	info, err := os.Stat(path)

	switch {
	case err != nil:
		s.unreadable(path, err)
	case info.IsDir():
		if s.format.recursive {
			return s.dir(ctx, path, info)
		}

		if candidate && s.format.versionDir != "" {
			s.versionDir(path, name)
		}

	case !candidate || s.format.versionDir != "":
	default:
		s.regularFile(path, name, info)
	}

	return nil
}

// regularFile は、info を os.Stat で得た path が普通のファイルなら読む。
func (s *scan) regularFile(path, name string, info os.FileInfo) {
	if !info.Mode().IsRegular() {
		// FIFO などは開くと止まることがあるので、開かずに誤りにする。
		s.fail(path, ErrNotRegularFile)

		return
	}

	s.file(path, name)
}

// versionDir は、版のフォルダ path の中の、versionDir の名前のファイルを読む。版と名前はフォルダの名前 name から取る。
func (s *scan) versionDir(path, name string) {
	if _, _, err := s.format.parseName(name); err != nil {
		s.fail(path, err)

		return
	}

	link, err := os.Lstat(path)
	if err != nil {
		s.unreadable(path, err)

		return
	}

	if link.Mode()&fs.ModeSymlink != 0 {
		s.fail(path, ErrVersionDirLink)

		return
	}

	file := filepath.Join(path, s.format.versionDir)

	info, err := os.Stat(file)
	if err != nil {
		s.unreadable(file, err)

		return
	}

	s.regularFile(file, name, info)
}

// lockFile は、設定のファイル path を読み、lock.check で確かめる。切れたリンクは誤りにする。
func (s *scan) lockFile(path string) {
	info, err := os.Stat(path)
	if err != nil {
		s.unreadable(path, err)

		return
	}

	if !info.Mode().IsRegular() {
		s.fail(path, ErrNotRegularFile)

		return
	}

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		s.unreadable(path, err)

		return
	}

	if err := s.format.lock.check(string(data), s.dialect); err != nil {
		s.fail(path, err)
	}
}

func (s *scan) file(path, name string) {
	fn, ok, err := s.format.parseName(name)
	if err != nil {
		s.fail(path, err)

		return
	}

	if !ok {
		return
	}

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		s.unreadable(path, err)

		return
	}

	// 先頭の BOM は、説明にも流す文にも入れないよう、形式ごとの読み方に渡す前に除く。
	versions, err := s.format.versions(fn, strings.TrimPrefix(string(data), "\uFEFF"), s.dialect)
	if err != nil {
		s.fail(path, err)

		return
	}

	s.files = append(s.files, readFile{path: path, versions: versions})
}

// migrations は、読めたファイルの版から Migration を作る。版の誤りは、ファイルごとに1つ s.errs にためる。
func (s *scan) migrations() []domain.Migration {
	if s.format.ordinal != nil {
		slices.SortStableFunc(s.files, func(a, b readFile) int { return s.format.ordinal(a.path, b.path) })
	}

	var ms []domain.Migration

	n := 0

	for _, f := range s.files {
		for _, v := range f.versions {
			n++

			version := v.version
			if s.format.ordinal != nil {
				version = strconv.Itoa(n)
			}

			m, err := domain.NewMigration(domain.MigrationParams{
				File:           f.path,
				Version:        version,
				Name:           v.name,
				Description:    v.description,
				Statements:     v.statements,
				StatementLines: v.lines,
				InTransaction:  v.inTransaction,
			})
			if err != nil {
				s.fail(f.path, err)

				break
			}

			ms = append(ms, m)
		}
	}

	return ms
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
