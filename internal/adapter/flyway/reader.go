// Package flyway は、Flyway 形式のマイグレーションのフォルダを読む。
package flyway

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

// ErrFileName は、.sql のファイルの名前が Flyway の形に合わないことを表す。
var ErrFileName = errors.New("migration: file name must be V<version>__<name>.sql or R__<name>.sql")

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
//   - 拡張子が .sql でないファイル（README など）は読まない。拡張子の大文字と小文字は区別しない
//   - R__<名前>.sql（繰り返しのマイグレーション）は版を持たないので並びに入れない
//   - 「.」で始まる隠しファイル・隠しフォルダは読まない
//
// 形に合わない .sql のファイルや、同じ版の重なりがあれば、全部を *domain.InvalidMigrationsError で返す。
func (*Reader) Read(_ context.Context, dir string) (domain.Migrations, error) {
	var (
		ms   []domain.Migration
		errs []*domain.MigrationFileError
	)

	walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if skip, ret := skipEntry(dir, path, d); skip {
			return ret
		}

		m, ok, err := readMigration(path, d.Name())

		var fe *domain.MigrationFileError

		switch {
		case errors.As(err, &fe):
			errs = append(errs, fe)
		case err != nil:
			return err
		case ok:
			ms = append(ms, m)
		}

		return nil
	})
	if walkErr != nil {
		return domain.Migrations{}, fmt.Errorf("read migrations dir: %w", walkErr)
	}

	migrations, err := domain.NewMigrations(ms)

	if ie, ok := errors.AsType[*domain.InvalidMigrationsError](err); ok {
		errs = append(errs, ie.Errors...)
	}

	if len(errs) > 0 {
		slices.SortStableFunc(errs, func(a, b *domain.MigrationFileError) int {
			return strings.Compare(a.Files[0], b.Files[0])
		})

		return domain.Migrations{}, &domain.InvalidMigrationsError{Errors: errs}
	}

	return migrations, nil
}

// skipEntry は、読まないものかを返す。読まないなら、WalkDir に返す値も返す。
func skipEntry(root, path string, d fs.DirEntry) (bool, error) {
	if path != root && strings.HasPrefix(d.Name(), ".") {
		if d.IsDir() {
			return true, fs.SkipDir
		}

		return true, nil
	}

	return d.IsDir() || !strings.EqualFold(filepath.Ext(d.Name()), ".sql"), nil
}

// readMigration は .sql のファイルを読む。版の無い繰り返しのマイグレーションなら ok に false を返す。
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
