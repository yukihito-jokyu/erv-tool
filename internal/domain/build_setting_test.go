package domain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewBuildSetting(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		modify func(p *domain.BuildSettingParams)
		want   []domain.FieldError
	}{
		{name: "正しい値", modify: func(*domain.BuildSettingParams) {}},
		{name: "mysql", modify: func(p *domain.BuildSettingParams) { p.Dialect = "mysql" }},
		{name: "golang-migrate", modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "golang-migrate" }},
		{name: "goose", modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "goose" }},
		{name: "liquibase", modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "liquibase" }},
		{name: "prisma", modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "prisma" }},
		{name: "接続先あり", modify: func(p *domain.BuildSettingParams) { p.DatabaseURL = "postgres://localhost/db" }},
		{name: "declarative", modify: declarative("schema.sql", "db", ".", "../shared/schema.sql")},
		{
			name:   "declarative でスキーマのパスが無い",
			modify: declarative(),
			want:   []domain.FieldError{{Field: domain.FieldMigrationsPaths, Err: domain.ErrSettingValueRequired}},
		},
		{
			name:   "declarative でスキーマのパスに誤りがある",
			modify: declarative("schema.sql", " ", "/abs/schema.sql", "db\nschema.sql"),
			want: []domain.FieldError{
				{Field: "migrations.paths[1]", Err: domain.ErrSettingValueRequired},
				{Field: "migrations.paths[2]", Err: domain.ErrSettingPathNotRelative},
				{Field: "migrations.paths[3]", Err: domain.ErrSettingPathHasControlChar},
			},
		},
		{
			name: "形式が対応外ならスキーマのパスを確かめない",
			modify: func(p *domain.BuildSettingParams) {
				p.MigrationsFormat = "rails"
				p.MigrationsPaths = []string{"/abs"}
			},
			want: []domain.FieldError{
				{Field: domain.FieldMigrationsFormat, Err: domain.ErrUnsupportedMigrationFormat},
			},
		},
		{
			name:   "declarative でない形式にスキーマのパスがある",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsPaths = []string{"schema.sql"} },
			want: []domain.FieldError{
				{Field: domain.FieldMigrationsPaths, Err: domain.ErrSettingPathsNotDeclarative},
			},
		},
		{
			name:   "マイグレーションのフォルダが空",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsDir = "" },
			want:   []domain.FieldError{{Field: domain.FieldMigrationsDir, Err: domain.ErrSettingValueRequired}},
		},
		{
			name:   "出力先が空白だけ",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "  " },
			want:   []domain.FieldError{{Field: domain.FieldOutputDir, Err: domain.ErrSettingValueRequired}},
		},
		{
			name:   "マイグレーションのフォルダが改行だけ",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsDir = "\n" },
			want:   []domain.FieldError{{Field: domain.FieldMigrationsDir, Err: domain.ErrSettingValueRequired}},
		},
		{
			name:   "出力先が改行を含む",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "a\nb" },
			want:   []domain.FieldError{{Field: domain.FieldOutputDir, Err: domain.ErrSettingPathHasControlChar}},
		},
		{
			name:   "マイグレーションのフォルダが制御文字を含む",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsDir = "db\tmigration" },
			want: []domain.FieldError{
				{Field: domain.FieldMigrationsDir, Err: domain.ErrSettingPathHasControlChar},
			},
		},
		{
			name:   "出力先が行の区切り（U+2028）を含む",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "a\u2028b" },
			want:   []domain.FieldError{{Field: domain.FieldOutputDir, Err: domain.ErrSettingPathHasControlChar}},
		},
		{
			name:   "出力先が段落の区切り（U+2029）を含む",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "a\u2029b" },
			want:   []domain.FieldError{{Field: domain.FieldOutputDir, Err: domain.ErrSettingPathHasControlChar}},
		},
		{
			name:   "マイグレーションのフォルダがゼロ幅空白を含む",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsDir = "db\u200bmigration" },
			want: []domain.FieldError{
				{Field: domain.FieldMigrationsDir, Err: domain.ErrSettingPathHasControlChar},
			},
		},
		{
			name:   "マイグレーションのフォルダがゼロ幅空白だけ",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsDir = "\u200b" },
			want: []domain.FieldError{
				{Field: domain.FieldMigrationsDir, Err: domain.ErrSettingPathHasControlChar},
			},
		},
		{
			name:   "出力先が見えない結合文字（U+034F）を含む",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "site\u034f" },
			want:   []domain.FieldError{{Field: domain.FieldOutputDir, Err: domain.ErrSettingPathHasControlChar}},
		},
		{
			name:   "出力先が行の区切りだけ",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "\u2028" },
			want:   []domain.FieldError{{Field: domain.FieldOutputDir, Err: domain.ErrSettingValueRequired}},
		},
		{
			name:   "出力先が日本語を含む",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "出力 先" },
		},
		{
			name:   "出力先が絶対パス",
			modify: func(p *domain.BuildSettingParams) { p.OutputDir = "/tmp/site" },
			want:   []domain.FieldError{{Field: domain.FieldOutputDir, Err: domain.ErrSettingPathNotRelative}},
		},
		{
			name:   "形式が対応外",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "rails" },
			want: []domain.FieldError{
				{Field: domain.FieldMigrationsFormat, Err: domain.ErrUnsupportedMigrationFormat},
			},
		},
		{
			name:   "形式が空",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "" },
			want:   []domain.FieldError{{Field: domain.FieldMigrationsFormat, Err: domain.ErrSettingValueRequired}},
		},
		{
			name:   "DB の種類が対応外",
			modify: func(p *domain.BuildSettingParams) { p.Dialect = "oracle" },
			want:   []domain.FieldError{{Field: domain.FieldDatabaseDialect, Err: domain.ErrUnsupportedDialect}},
		},
		{name: "接続先の scheme が postgresql", modify: func(p *domain.BuildSettingParams) {
			p.DatabaseURL = "postgresql://erv:secret@localhost:5432/db?sslmode=disable"
		}},
		{name: "版が tag", modify: func(p *domain.BuildSettingParams) { p.DatabaseVersion = "17" }},
		{
			name:   "版が 128 文字",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseVersion = strings.Repeat("1", 128) },
		},
		{
			name:   "接続先の scheme が DB の種類と合わない",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseURL = "mysql://localhost/db" },
			want:   []domain.FieldError{{Field: domain.FieldDatabaseURL, Err: domain.ErrDatabaseURLInvalid}},
		},
		{
			name:   "接続先にホストが無い",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseURL = "postgres:///db" },
			want:   []domain.FieldError{{Field: domain.FieldDatabaseURL, Err: domain.ErrDatabaseURLInvalid}},
		},
		{
			name:   "接続先が URL の形でない",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseURL = "host=localhost password=secret" },
			want:   []domain.FieldError{{Field: domain.FieldDatabaseURL, Err: domain.ErrDatabaseURLInvalid}},
		},
		{
			name: "DB の種類が対応外なら接続先を確かめない",
			modify: func(p *domain.BuildSettingParams) {
				p.Dialect = "oracle"
				p.DatabaseURL = "oracle://localhost/db"
			},
			want: []domain.FieldError{{Field: domain.FieldDatabaseDialect, Err: domain.ErrUnsupportedDialect}},
		},
		{
			name: "接続先と版を両方書く",
			modify: func(p *domain.BuildSettingParams) {
				p.DatabaseURL = "postgres://localhost/db"
				p.DatabaseVersion = "17"
			},
			want: []domain.FieldError{{Field: domain.FieldDatabaseVersion, Err: domain.ErrSettingVersionWithURL}},
		},
		{
			name:   "版が tag の文法に合わない",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseVersion = "18:latest" },
			want:   []domain.FieldError{{Field: domain.FieldDatabaseVersion, Err: domain.ErrSettingVersionInvalid}},
		},
		{
			name:   "版が 128 文字を超える",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseVersion = strings.Repeat("1", 129) },
			want:   []domain.FieldError{{Field: domain.FieldDatabaseVersion, Err: domain.ErrSettingVersionInvalid}},
		},
		{
			name:   "版が - で始まる",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseVersion = "-17" },
			want:   []domain.FieldError{{Field: domain.FieldDatabaseVersion, Err: domain.ErrSettingVersionInvalid}},
		},
		{
			name:   "誤りを全部返す",
			modify: func(p *domain.BuildSettingParams) { *p = domain.BuildSettingParams{BaseDir: "/repo"} },
			want: []domain.FieldError{
				{Field: domain.FieldMigrationsDir, Err: domain.ErrSettingValueRequired},
				{Field: domain.FieldMigrationsFormat, Err: domain.ErrSettingValueRequired},
				{Field: domain.FieldDatabaseDialect, Err: domain.ErrSettingValueRequired},
				{Field: domain.FieldOutputDir, Err: domain.ErrSettingValueRequired},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			tt.modify(&p)

			_, err := domain.NewBuildSetting(p)
			if got := fieldErrors(t, err); !slices.Equal(got, tt.want) {
				t.Errorf("errors = %v, want %v", got, tt.want)
			}

			for _, w := range tt.want {
				if !errors.Is(err, w.Err) {
					t.Errorf("errors.Is(err, %v) = false", w.Err)
				}
			}
		})
	}
}

func TestBuildSettingAccessors(t *testing.T) {
	t.Parallel()

	type view struct {
		MigrationsPath string
		Format         domain.MigrationFormat
		Dialect        domain.Dialect
		DatabaseURL    string
		Version        string
		UsesDocker     bool
		OutputPath     string
	}

	tests := []struct {
		name   string
		modify func(p *domain.BuildSettingParams)
		want   view
	}{
		{
			name:   "接続先なし",
			modify: func(*domain.BuildSettingParams) {},
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatFlyway,
				Dialect:        domain.DialectPostgres,
				Version:        domain.DefaultPostgresVersion,
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name:   "golang-migrate",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "golang-migrate" },
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatGolangMigrate,
				Dialect:        domain.DialectPostgres,
				Version:        domain.DefaultPostgresVersion,
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name:   "goose",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "goose" },
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatGoose,
				Dialect:        domain.DialectPostgres,
				Version:        domain.DefaultPostgresVersion,
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name:   "liquibase",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "liquibase" },
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatLiquibase,
				Dialect:        domain.DialectPostgres,
				Version:        domain.DefaultPostgresVersion,
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name:   "declarative",
			modify: declarative("schema.sql"),
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatDeclarative,
				Dialect:        domain.DialectPostgres,
				Version:        domain.DefaultPostgresVersion,
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name:   "prisma",
			modify: func(p *domain.BuildSettingParams) { p.MigrationsFormat = "prisma" },
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatPrisma,
				Dialect:        domain.DialectPostgres,
				Version:        domain.DefaultPostgresVersion,
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name: "接続先あり・mysql",
			modify: func(p *domain.BuildSettingParams) {
				p.Dialect = "mysql"
				p.DatabaseURL = "mysql://erv:secret@localhost/db"
			},
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatFlyway,
				Dialect:        domain.DialectMySQL,
				DatabaseURL:    "mysql://localhost/db",
				UsesDocker:     false,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name:   "版を選ぶ",
			modify: func(p *domain.BuildSettingParams) { p.DatabaseVersion = "17.12-alpine3.24" },
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatFlyway,
				Dialect:        domain.DialectPostgres,
				Version:        "17.12-alpine3.24",
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
		{
			name:   "mysql の既定の版",
			modify: func(p *domain.BuildSettingParams) { p.Dialect = "mysql" },
			want: view{
				MigrationsPath: "/repo/db/migration",
				Format:         domain.MigrationFormatFlyway,
				Dialect:        domain.DialectMySQL,
				Version:        domain.DefaultMySQLVersion,
				UsesDocker:     true,
				OutputPath:     "/repo/erv-site",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			tt.modify(&p)

			s, err := domain.NewBuildSetting(p)
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			got := view{
				MigrationsPath: s.MigrationsPath(),
				Format:         s.MigrationsFormat(),
				Dialect:        s.Dialect(),
				DatabaseURL:    s.DatabaseURL().String(),
				Version:        s.DatabaseVersion(),
				UsesDocker:     s.UsesDocker(),
				OutputPath:     s.OutputPath(),
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestBuildSettingMigrationsPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		modify func(p *domain.BuildSettingParams)
		want   []string
	}{
		{name: "flyway", modify: func(*domain.BuildSettingParams) {}, want: nil},
		{name: "declarative", modify: declarative("schema.sql", "db"), want: []string{"schema.sql", "db"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			tt.modify(&p)

			s, err := domain.NewBuildSetting(p)
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := s.MigrationsPaths(); !slices.Equal(got, tt.want) {
				t.Errorf("MigrationsPaths() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildSettingMigrationsPathsIsACopy(t *testing.T) {
	t.Parallel()

	p := validParams()
	declarative("schema.sql", "db")(&p)

	s, err := domain.NewBuildSetting(p)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	p.MigrationsPaths[0] = "changed"
	s.MigrationsPaths()[1] = "changed"

	if got, want := s.MigrationsPaths(), []string{"schema.sql", "db"}; !slices.Equal(got, want) {
		t.Errorf("MigrationsPaths() = %q, want %q", got, want)
	}
}

// declarative は、形式を declarative にし、スキーマのパスを paths にする。
func TestMigrationFormatCumulative(t *testing.T) {
	t.Parallel()

	tests := []struct {
		format domain.MigrationFormat
		want   bool
	}{
		{format: domain.MigrationFormatFlyway, want: true},
		{format: domain.MigrationFormatGolangMigrate, want: true},
		{format: domain.MigrationFormatGoose, want: true},
		{format: domain.MigrationFormatLiquibase, want: true},
		{format: domain.MigrationFormatPrisma, want: true},
		{format: domain.MigrationFormatDeclarative, want: false},
	}
	for _, tt := range tests {
		t.Run(string(tt.format), func(t *testing.T) {
			t.Parallel()

			if got := tt.format.Cumulative(); got != tt.want {
				t.Errorf("Cumulative() = %v, want %v", got, tt.want)
			}
		})
	}
}

func declarative(paths ...string) func(p *domain.BuildSettingParams) {
	return func(p *domain.BuildSettingParams) {
		p.MigrationsFormat = "declarative"
		p.MigrationsPaths = paths
	}
}

func validParams() domain.BuildSettingParams {
	return domain.BuildSettingParams{
		BaseDir:          "/repo",
		MigrationsDir:    "db/migration",
		MigrationsFormat: "flyway",
		Dialect:          "postgres",
		DatabaseURL:      "",
		OutputDir:        "erv-site",
	}
}

func fieldErrors(t *testing.T, err error) []domain.FieldError {
	t.Helper()

	if err == nil {
		return nil
	}

	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) {
		t.Fatalf("err = %v, want joined errors", err)
	}

	var got []domain.FieldError

	for _, e := range joined.Unwrap() {
		var fe *domain.FieldError
		if !errors.As(e, &fe) {
			t.Fatalf("err = %v, want *domain.FieldError", e)
		}

		got = append(got, *fe)
	}

	return got
}
