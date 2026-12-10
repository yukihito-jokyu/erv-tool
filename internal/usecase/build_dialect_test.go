package usecase_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// fakeSchemas は、読むたびに、schemas の次のテーブルの列を返す SchemaReader の手書きのフェイク。
// テーブルは、スキーマの無い（MySQL の）テーブル t 1 つで、列の番号は位置。
type fakeSchemas struct {
	schemas [][]string
	reads   int
}

func (f *fakeSchemas) Read(context.Context, domain.DatabaseURL) (domain.Schema, error) {
	t := domain.TableParams{Name: "t", Kind: domain.TableKindTable}
	for i, c := range f.schemas[f.reads] {
		t.Columns = append(t.Columns, domain.ColumnParams{Number: i + 1, Name: c, Type: "int"})
	}

	f.reads++

	return domain.NewSchema(domain.SchemaParams{Tables: []domain.TableParams{t}})
}

// TestBuildUsecaseBuildDialects は、DB の種類ごとの実装で流して読み、MySQL では版の SQL に書いた列の名前の変更で列を追い、
// PostgreSQL では列の番号で追うことを確かめる。
func TestBuildUsecaseBuildDialects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect string
		v2      string
		want    []usecase.ChangeOutput
	}{
		{
			name: "MySQL は SQL に書いた名前の変更で追う", dialect: "mysql", v2: "ALTER TABLE t RENAME COLUMN a TO b",
			want: []usecase.ChangeOutput{{Kind: "column_renamed", Table: "t", Name: "b", Before: "a", After: "b"}},
		},
		{
			name: "MySQL は SQL に名前の変更が無ければ、同じ位置の列も削除と追加にする", dialect: "mysql",
			v2: "ALTER TABLE t DROP COLUMN a, ADD COLUMN b int",
			want: []usecase.ChangeOutput{
				{Kind: "column_dropped", Table: "t", Name: "a"},
				{Kind: "column_added", Table: "t", Name: "b"},
			},
		},
		{
			name: "PostgreSQL は列の番号で追う", dialect: "postgres", v2: "ALTER TABLE t DROP COLUMN a, ADD COLUMN b int",
			want: []usecase.ChangeOutput{{Kind: "column_renamed", Table: "t", Name: "b", Before: "a", After: "b"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir:          "/repo",
				MigrationsDir:    "db",
				MigrationsFormat: "flyway",
				Dialect:          tt.dialect,
				OutputDir:        "out",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			db := newFakeDB()
			schemas := &fakeSchemas{schemas: [][]string{{"id", "a"}, {"id", "b"}}}
			// 使わない DB の種類には、誤りを返す実装を置き、選んだ種類の実装だけを使うことを確かめる。
			unused := usecase.DialectDatabases{
				Server: &fakeProvider{provideErr: errProvide}, Runner: &fakeDB{connectErr: errConnect}, Schemas: db,
			}
			dialects := map[domain.Dialect]usecase.DialectDatabases{
				domain.DialectPostgres: unused,
				domain.DialectMySQL:    unused,
			}
			dialects[domain.Dialect(tt.dialect)] = usecase.DialectDatabases{
				Server:  &fakeProvider{},
				Runner:  db,
				Schemas: schemas,
			}

			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrationsOf(t,
					map[string][]string{"1": {"CREATE TABLE t (id int, a int)"}, "2": {tt.v2}}, nil)}},
				usecase.Databases{Docker: &fakeProvider{url: dockerURL(t)}, Dialects: dialects},
				&fakeWriter{},
				db.now,
			)

			out, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}

			if got := out.Versions[1].Changes; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("changes = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestBuildUsecaseBuildUnsupportedDialect は、DB の種類の実装が無ければ、DB を用意せずに誤りを返すことを確かめる。
func TestBuildUsecaseBuildUnsupportedDialect(t *testing.T) {
	t.Parallel()

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "mysql", OutputDir: "out",
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	docker, db := &fakeProvider{}, newFakeDB()
	only := dialects(&fakeProvider{}, db)
	delete(only, domain.DialectMySQL)

	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1")}},
		usecase.Databases{Docker: docker, Dialects: only},
		&fakeWriter{},
		db.now,
	)

	_, err = u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
	if !errors.Is(err, domain.ErrUnsupportedDialect) {
		t.Errorf("err = %v, want %v", err, domain.ErrUnsupportedDialect)
	}

	assertCount(t, "docker provided", len(docker.gotCalls), 0)
}

// dialects は、PostgreSQL と MySQL の両方に、同じ server と db を置く。
func dialects(server usecase.DatabaseProvider, db *fakeDB) map[domain.Dialect]usecase.DialectDatabases {
	d := usecase.DialectDatabases{Server: server, Runner: db, Schemas: db}

	return map[domain.Dialect]usecase.DialectDatabases{domain.DialectPostgres: d, domain.DialectMySQL: d}
}
