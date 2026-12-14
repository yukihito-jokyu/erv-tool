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
		{
			Columns: []string{"customer_id"}, Table: `"public"."customers"`, ReferencedColumns: []string{"id"},
			Referencing: "many", Referenced: "zeroOrOne",
		},
	}
	want := []usecase.DiagramTableOutput{
		{
			ID:      `"public"."orders"`,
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
			Constraints:  2,
			Changes: []usecase.ChangeOutput{
				{
					Kind:   "column_type_changed",
					Table:  "public.orders",
					Name:   "amount",
					Before: "integer",
					After:  "bigint",
				},
				{Kind: "index_added", Table: "public.orders", Name: "ix_orders_amount"},
			},
		},
		{
			ID: `"public"."customers"`, Schema: "public", Name: "customers", Comment: "取引先", Status: "neighbor",
			Columns:     []usecase.DiagramColumnOutput{{Name: "id", Type: "bigint", PrimaryKey: true}},
			Constraints: 1,
		},
	}

	if len(got.Versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(got.Versions))
	}

	if !reflect.DeepEqual(got.Versions[1].Diagram, want) {
		t.Errorf("diagram = %+v, want %+v", got.Versions[1].Diagram, want)
	}

	wantSummaries := [][2]any{{"tablesAdded", 2}, {"tablesChanged", 1}}
	for i, w := range wantSummaries {
		v := got.Versions[i]
		if v.SchemaSummary != w[0] || v.SummaryTables != w[1] {
			t.Errorf("versions[%d] summary = (%q, %d), want %v", i, v.SchemaSummary, v.SummaryTables, w)
		}
	}
}

func TestBuildUsecaseBuildDiagramKeepsDottedNamesApart(t *testing.T) {
	t.Parallel()

	table := func(id uint32, namespace, name, comment string) domain.TableParams {
		return domain.TableParams{
			ID: id, Namespace: namespace, Name: name, Kind: domain.TableKindTable, Comment: comment,
			Columns: []domain.ColumnParams{{Number: 1, Name: "id", Type: "bigint"}},
		}
	}

	child := table(1, "a", "b.c", "参照元")
	parent := table(2, "a.b", "c", "参照先")
	child.Constraints = []domain.ConstraintParams{{
		Name: "child_fkey", Kind: domain.ConstraintKindForeignKey, Columns: []string{"id"},
		ReferencedNamespace: "a.b", ReferencedTable: "c", ReferencedColumns: []string{"id"},
		Definition: `FOREIGN KEY (id) REFERENCES "a.b".c (id)`,
	}}

	db := newFakeDB()
	db.schemas = []domain.SchemaParams{{}, {Tables: []domain.TableParams{child, parent}}}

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

	ids := map[string]string{}
	for _, d := range got.Versions[1].Diagram {
		ids[d.Comment] = d.ID
	}

	if len(ids) != 2 || ids["参照元"] == ids["参照先"] {
		t.Fatalf("IDs = %v, want 2 different IDs", ids)
	}

	for _, d := range got.Versions[1].Diagram {
		if d.Comment == "参照元" && (len(d.ForeignKeys) != 1 || d.ForeignKeys[0].Table != ids["参照先"]) {
			t.Errorf("foreign keys = %+v, want one to %q", d.ForeignKeys, ids["参照先"])
		}
	}
}

func TestBuildUsecaseBuildDescriptionAndObjectChanges(t *testing.T) {
	t.Parallel()

	users := domain.TableParams{
		ID: 1, Namespace: "public", Name: "users", Kind: domain.TableKindTable,
		Columns:  []domain.ColumnParams{{Number: 1, Name: "id", Type: "bigint"}},
		Triggers: []domain.TriggerParams{{Name: "trg_users", Definition: "CREATE TRIGGER trg_users ..."}},
	}
	setUpdatedAt := domain.FunctionParams{
		Namespace: "public", Name: "set_updated_at", Definition: "CREATE FUNCTION public.set_updated_at() ...",
	}

	db := newFakeDB()
	db.schemas = []domain.SchemaParams{
		{Tables: []domain.TableParams{users}},
		{Tables: []domain.TableParams{users}, Functions: []domain.FunctionParams{setUpdatedAt}},
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres",
		DatabaseURL: "postgres://erv:" + password + "@db.example.com/app", OutputDir: "out",
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	var ms []domain.Migration

	for _, p := range []domain.MigrationParams{
		{File: "/repo/db/V1__users.sql", Version: "1", Description: "users を作る。", Statements: []string{"SQL 1"}},
		{File: "/repo/db/V2__fn.sql", Version: "2", Statements: []string{"SQL 2"}},
	} {
		m, mErr := domain.NewMigration(p)
		if mErr != nil {
			t.Fatalf("NewMigration: %v", mErr)
		}

		ms = append(ms, m)
	}

	migrations, err := domain.NewMigrations(ms)
	if err != nil {
		t.Fatalf("NewMigrations: %v", err)
	}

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

	type version struct {
		file, description string
		objects           []usecase.ChangeOutput
	}

	want := []version{
		{file: "V1__users.sql", description: "users を作る。"},
		{
			file:    "V2__fn.sql",
			objects: []usecase.ChangeOutput{{Kind: "function_added", Name: "public.set_updated_at()"}},
		},
	}

	if d := got.Versions[0].Diagram; len(d) != 1 || !reflect.DeepEqual(d[0].Triggers, []string{"trg_users"}) {
		t.Errorf("versions[0] diagram = %+v, want users with trigger trg_users", d)
	}

	for i, w := range want {
		v := got.Versions[i]
		if v.File != w.file || v.Description != w.description || !reflect.DeepEqual(v.ObjectChanges, w.objects) {
			t.Errorf("versions[%d] = (%q, %q, %+v), want %+v", i, v.File, v.Description, v.ObjectChanges, w)
		}
	}
}
