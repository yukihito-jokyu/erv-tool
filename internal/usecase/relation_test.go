package usecase_test

import (
	"reflect"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

func TestBuildUsecaseBuildRelations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		dialect   string
		namespace string
	}{
		{name: "PostgreSQL", dialect: "postgres", namespace: "public"},
		{name: "MySQL", dialect: "mysql", namespace: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ns := tt.namespace
			column := func(number int, name string) domain.ColumnParams {
				return domain.ColumnParams{Number: number, Name: name, Type: "bigint"}
			}
			table := func(id uint32, name string, columns ...domain.ColumnParams) domain.TableParams {
				return domain.TableParams{
					ID: id, Namespace: ns, Name: name, Kind: domain.TableKindTable,
					Columns: append([]domain.ColumnParams{column(1, "id")}, columns...),
					Constraints: []domain.ConstraintParams{{
						Name: name + "_pkey", Kind: domain.ConstraintKindPrimaryKey, Columns: []string{"id"},
						Definition: "PRIMARY KEY (id)",
					}},
				}
			}

			customers := table(1, "customers")
			orders := table(2, "orders", column(2, "customer_id"))
			orders.Constraints = append(orders.Constraints, domain.ConstraintParams{
				Name: "fk_orders_customer_id", Kind: domain.ConstraintKindForeignKey, Columns: []string{"customer_id"},
				ReferencedNamespace: ns, ReferencedTable: "customers", ReferencedColumns: []string{"id"},
				Definition: "FOREIGN KEY (customer_id) REFERENCES customers(id)",
			})

			db := newFakeDB()
			db.schemas = []domain.SchemaParams{
				{Tables: []domain.TableParams{customers, table(3, "order_items", column(2, "ord")), orders}},
				{Tables: []domain.TableParams{
					table(4, "contacts", column(2, "customer_id")), customers,
					table(3, "order_items", column(2, "order_id")), orders,
				}},
			}

			setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
				BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: tt.dialect,
				DatabaseURL: tt.dialect + "://erv:" + password + "@db.example.com/app", OutputDir: "out",
			})
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			migrations := newMigrationsOf(t, map[string][]string{
				"1": {"CREATE TABLE customers (id bigint)"},
				"2": {"ALTER TABLE order_items RENAME COLUMN ord TO order_id"},
			}, nil)

			u := usecase.NewBuildUsecase(
				&fakeReader{setting: setting},
				usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: migrations}},
				usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
				&fakeWriter{},
				db.now,
			)

			got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}

			id := func(name string) string { return `"` + ns + `"."` + name + `"` }
			want := []usecase.RelationOutput{
				{
					Table: id("contacts"), Columns: []string{"customer_id"},
					ReferencedTable: id("customers"), ReferencedColumns: []string{"id"},
					State: "inferred", Rule: "plural", Reason: "列名 customer_id から customers を指すと推定", Since: "2",
				},
				{
					Table: id("order_items"), Columns: []string{"order_id"},
					ReferencedTable: id("orders"), ReferencedColumns: []string{"id"},
					State: "inferred", Rule: "plural", Reason: "列名 order_id から orders を指すと推定", Since: "1",
				},
				{
					Table: id("orders"), Columns: []string{"customer_id"},
					ReferencedTable: id("customers"), ReferencedColumns: []string{"id"},
					State: "confirmed", Comparison: "agreed", Constraint: "fk_orders_customer_id",
					Rule: "plural", Reason: "列名 customer_id から customers を指すと推定", Since: "1",
				},
			}

			if !reflect.DeepEqual(got.Versions[1].Relations, want) {
				t.Errorf("relations = %+v, want %+v", got.Versions[1].Relations, want)
			}

			if len(got.Versions[0].Relations) != 1 || got.Versions[0].Relations[0].State != "confirmed" {
				t.Errorf("relations of version 1 = %+v, want only the foreign key", got.Versions[0].Relations)
			}
		})
	}
}
