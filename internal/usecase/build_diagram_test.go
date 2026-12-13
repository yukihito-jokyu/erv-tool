package usecase_test

import (
	"reflect"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

func TestBuildUsecaseBuildDiagram(t *testing.T) {
	t.Parallel()

	fk := func(name, column, table string) domain.ConstraintParams {
		return domain.ConstraintParams{
			Name: name, Kind: domain.ConstraintKindForeignKey, Columns: []string{column},
			ReferencedNamespace: "public", ReferencedTable: table, ReferencedColumns: []string{"id"},
			Definition: "FOREIGN KEY (" + column + ") REFERENCES " + table + "(id)",
		}
	}
	pk := func(name string) domain.ConstraintParams {
		return domain.ConstraintParams{
			Name: name, Kind: domain.ConstraintKindPrimaryKey, Columns: []string{"id"}, Definition: "PRIMARY KEY (id)",
		}
	}
	column := func(number int, name, typ string) domain.ColumnParams {
		return domain.ColumnParams{Number: number, Name: name, Type: typ}
	}
	table := func(id uint32, name, comment string, columns ...domain.ColumnParams) domain.TableParams {
		return domain.TableParams{
			ID: id, Namespace: "public", Name: name, Kind: domain.TableKindTable, Comment: comment, Columns: columns,
		}
	}

	customers := table(1, "customers", "取引先", column(1, "id", "bigint"))
	customers.Constraints = []domain.ConstraintParams{pk("customers_pkey")}

	orders := table(2, "orders", "注文", column(1, "id", "bigint"), column(2, "customer_id", "bigint"),
		column(3, "amount", "integer"))
	orders.Constraints = []domain.ConstraintParams{
		pk("orders_pkey"),
		fk("fk_orders_customer_id", "customer_id", "customers"),
	}

	changedOrders := orders
	changedOrders.Columns = []domain.ColumnParams{
		column(1, "id", "bigint"), column(2, "customer_id", "bigint"), column(3, "amount", "bigint"),
	}
	changedOrders.Indexes = []domain.IndexParams{{
		Name: "ix_orders_amount", Keys: []domain.IndexKeyParams{{Column: "amount"}, {Expression: "lower(x)"}},
		Definition: "CREATE INDEX ix_orders_amount ON public.orders USING btree (amount, lower(x))",
	}}

	db := newFakeDB()
	db.schemas = []domain.SchemaParams{
		{Tables: []domain.TableParams{customers, orders}},
		{Tables: []domain.TableParams{customers, changedOrders}},
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres",
		DatabaseURL: "postgres://erv:" + password + "@db.example.com/app", OutputDir: "out",
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1", "2")}},
		usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
		&fakeWriter{},
		db.now,
	)

	got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	ordersFK := []usecase.ForeignKeyOutput{
		{Columns: []string{"customer_id"}, Table: "public.customers", ReferencedColumns: []string{"id"}},
	}
	want := []usecase.DiagramTableOutput{
		{
			ID:      "public.orders",
			Schema:  "public",
			Name:    "orders",
			Comment: "注文",
			Status:  "changed",
			Columns: []usecase.DiagramColumnOutput{
				{Name: "id", Type: "bigint", PrimaryKey: true},
				{Name: "customer_id", Type: "bigint", ForeignKey: true},
				{Name: "amount", Type: "bigint", Change: "changed", TypeBefore: "integer"},
			},
			AddedIndexes: []usecase.DiagramIndexOutput{
				{Name: "ix_orders_amount", Keys: []string{"amount", "lower(x)"}},
			},
			IndexChanged: true,
			ForeignKeys:  ordersFK,
		},
		{
			ID: "public.customers", Schema: "public", Name: "customers", Comment: "取引先", Status: "neighbor",
			Columns: []usecase.DiagramColumnOutput{{Name: "id", Type: "bigint", PrimaryKey: true}},
		},
	}

	if len(got.Versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(got.Versions))
	}

	if !reflect.DeepEqual(got.Versions[1].Diagram, want) {
		t.Errorf("diagram = %+v, want %+v", got.Versions[1].Diagram, want)
	}
}
