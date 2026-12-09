// Package flyway は、Flyway 形式のマイグレーションのフォルダを読む。
package flyway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// ErrFileName は、.sql のファイルの名前が Flyway の形に合わないことを表す。
var ErrFileName = errors.New("migration: file name must be V<version>__<name>.sql or R__<name>.sql")

// ErrNotDirectory は、マイグレーションのフォルダの値がフォルダでないことを表す。
var ErrNotDirectory = errors.New("migration: not a directory")

var (
	versioned  = regexp.MustCompile(`^V(.*?)__(.+)\.sql$`)
	repeatable = regexp.MustCompile(`^R__.+\.sql$`)
)

var _ usecase.MigrationReader = (*Reader)(nil)

// Reader は Flyway 形式のマイグレーションのフォルダを読む。
type Reader struct{}

// NewReader は Reader を作る。
func NewReader() *Reader {
	return &Reader{}
}

// Read は dir の下を（フォルダの中のフォルダも）読み、V<版>__<名前>.sql を版の順に並べて返す。
//   - dir がフォルダでなければ（シンボリックリンクはたどる）、migrations.dir の *domain.FieldError を返す
//   - 拡張子が .sql でないファイル（README など）は読まない。拡張子の大文字と小文字は区別しない
//   - R__<名前>.sql（繰り返しのマイグレーション）は版を持たないので並びに入れない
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

	s := &scan{}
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
	ms   []domain.Migration
	errs []*domain.MigrationFileError
}

func (s *scan) dir(path string) error {
	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Errorf("read dir: %w", err)
	}

	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}

		child := filepath.Join(path, e.Name())

		if e.IsDir() {
			if err := s.dir(child); err != nil {
				return err
			}

			continue
		}

		if !strings.EqualFold(filepath.Ext(e.Name()), ".sql") {
			continue
		}

		m, ok, err := readMigration(child, e.Name())

		var fe *domain.MigrationFileError

		switch {
		case errors.As(err, &fe):
			s.errs = append(s.errs, fe)
		case err != nil:
			return err
		case ok:
			s.ms = append(s.ms, m)
		}
	}

	return nil
}

func readMigration(path, name string) (domain.Migration, bool, error) {
	if repeatable.MatchString(name) {
		return domain.Migration{}, false, nil
	}

	match := versioned.FindStringSubmatch(name)
	if match == nil {
		return domain.Migration{}, false, &domain.MigrationFileError{Files: []string{path}, Err: ErrFileName}
	}

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return domain.Migration{}, false, fmt.Errorf("read migration: %w", err)
	}

	m, err := domain.NewMigration(domain.MigrationParams{
		File:        path,
		Version:     match[1],
		Name:        match[2],
		Description: domain.MigrationDescriptionFromSQL(string(data)),
	})
	if err != nil {
		return domain.Migration{}, false, fmt.Errorf("new migration: %w", err)
	}

	return m, true, nil
}
