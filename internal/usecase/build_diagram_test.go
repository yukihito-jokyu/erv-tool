package usecase_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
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

	// order_items.order_id は外部キーが無く、列名から orders.id を指すと推定される。
	items := table(3, "order_items", "注文の明細", column(1, "id", "bigint"), column(2, "order_id", "bigint"))
	items.Constraints = []domain.ConstraintParams{pk("order_items_pkey")}

	db := newFakeDB()
	db.schemas = []domain.SchemaParams{
		{Tables: []domain.TableParams{customers, orders, items}},
		{Tables: []domain.TableParams{customers, changedOrders, items}},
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
			Key:     `"public"."orders" "fk_orders_customer_id"`,
			Columns: []string{"customer_id"}, ColumnLabels: []string{"customer_id"}, Table: `"public"."customers"`,
			ReferencedColumns: []string{"id"}, ReferencedColumnLabels: []string{"id"},
			Referencing: "many", Referenced: "zeroOrOne", State: "confirmed",
			Detail: &usecase.RelationDetailOutput{
				Inference:   "列名 customer_id から customers を指すと推定",
				Grounds:     []string{"外部キーの制約 fk_orders_customer_id"},
				Since:       "1",
				RecordNotes: []string{"最後の版に外部キーの制約があるので、除外にはできません"},
			},
		},
	}
	want := []usecase.DiagramTableOutput{
		{
			ID:      `"public"."orders"`,
			Schema:  "public",
			Name:    "orders",
			Label:   "orders",
			Comment: "注文",
			Kind:    "table",
			Status:  "changed",
			Columns: []usecase.DiagramColumnOutput{
				{Name: "id", Type: "bigint", PrimaryKey: true, InKeys: true},
				{Name: "customer_id", Type: "bigint", ForeignKey: true, InKeys: true},
				{Name: "amount", Type: "bigint", Change: "changed", TypeBefore: "integer", InKeys: true},
			},
			AddedIndexes: []usecase.DiagramIndexOutput{
				{Name: "ix_orders_amount", Keys: []string{"amount", "lower(x)"}},
			},
			IndexChanged: true,
			ForeignKeys:  ordersFK,
			Constraints:  2,
			Changes: []usecase.ChangeOutput{
				{
					Kind:          "column_type_changed",
					Table:         "public.orders",
					TableSchema:   "public",
					TableName:     "orders",
					Name:          "amount",
					Label:         "orders.amount",
					QualifiedName: "public.orders.amount",
					Before:        "integer",
					After:         "bigint",
				},
				{
					Kind:          "index_added",
					Table:         "public.orders",
					TableSchema:   "public",
					TableName:     "orders",
					Name:          "ix_orders_amount",
					Label:         "orders.ix_orders_amount",
					QualifiedName: "public.orders.ix_orders_amount",
				},
			},
		},
		{
			ID:          `"public"."customers"`,
			Schema:      "public",
			Name:        "customers",
			Label:       "customers",
			Comment:     "取引先",
			Kind:        "table",
			Status:      "neighbor",
			Columns:     []usecase.DiagramColumnOutput{{Name: "id", Type: "bigint", PrimaryKey: true, InKeys: true}},
			Constraints: 1,
		},
		{
			ID: `"public"."order_items"`, Schema: "public", Name: "order_items", Label: "order_items", Comment: "注文の明細",
			Kind:   "table",
			Status: "neighbor",
			Columns: []usecase.DiagramColumnOutput{
				{Name: "id", Type: "bigint", PrimaryKey: true, InKeys: true},
				{Name: "order_id", Type: "bigint", InKeys: true},
			},
			ForeignKeys: []usecase.ForeignKeyOutput{{
				Key:     `"public"."order_items" ("order_id") "public"."orders" ("id")`,
				Columns: []string{"order_id"}, ColumnLabels: []string{"order_id"}, Table: `"public"."orders"`,
				ReferencedColumns: []string{"id"}, ReferencedColumnLabels: []string{"id"},
				Referencing: "many", Referenced: "zeroOrOne", State: "inferred",
				Detail: &usecase.RelationDetailOutput{Inference: "列名 order_id から orders を指すと推定", Since: "1"},
			}},
			Constraints: 1,
		},
	}

	if len(got.Versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(got.Versions))
	}

	gotRequests := takeRequests(got.Versions[1].Diagram)
	wantRequests := []string{
		"confirm: orders.customer_id → customers.id",
		"confirm: order_items.order_id → orders.id",
		"exclude: order_items.order_id → orders.id",
	}

	if !slices.Equal(gotRequests, wantRequests) {
		t.Errorf("requests =\n%s\nwant\n%s", strings.Join(gotRequests, "\n"), strings.Join(wantRequests, "\n"))
	}

	if !reflect.DeepEqual(got.Versions[1].Diagram, want) {
		t.Errorf("diagram = %+v, want %+v", got.Versions[1].Diagram, want)
	}

	wantSummaries := [][2]any{{"tablesAdded", 3}, {"tablesChanged", 1}}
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
			file: "V2__fn.sql",
			objects: []usecase.ChangeOutput{{
				Kind: "function_added", Name: "public.set_updated_at()",
				Label: "public.set_updated_at()", QualifiedName: "public.set_updated_at()",
			}},
		},
	}

	wantTriggers := []usecase.TriggerOutput{{Name: "trg_users", Label: "users.trg_users"}}
	if d := got.Versions[0].Diagram; len(d) != 1 || !reflect.DeepEqual(d[0].Triggers, wantTriggers) {
		t.Errorf("versions[0] diagram = %+v, want users with trigger trg_users", d)
	}

	for i, w := range want {
		v := got.Versions[i]
		if v.File != w.file || v.Description != w.description || !reflect.DeepEqual(v.ObjectChanges, w.objects) {
			t.Errorf("versions[%d] = (%q, %q, %+v), want %+v", i, v.File, v.Description, v.ObjectChanges, w)
		}
	}
}

// TestBuildUsecaseBuildFullDiagram は、ER 図「全体」に出す、版で変わっていないテーブルと、全部の版を通した帯と枠を確かめる。
func TestBuildUsecaseBuildFullDiagram(t *testing.T) {
	t.Parallel()

	column := func(number int, name string) domain.ColumnParams {
		return domain.ColumnParams{Number: number, Name: name, Type: "bigint"}
	}
	table := func(id uint32, kind domain.TableKind, name string, columns ...domain.ColumnParams) domain.TableParams {
		return domain.TableParams{ID: id, Namespace: "public", Name: name, Kind: kind, Columns: columns}
	}

	customers := table(1, domain.TableKindTable, "customers", column(1, "id"))
	orders := table(2, domain.TableKindTable, "orders", column(1, "id"), column(2, "customer_id"), column(3, "amount"))
	tenants := table(3, domain.TableKindTable, "tenants", column(1, "id"), column(2, "name"))
	totals := table(4, domain.TableKindView, "order_totals", column(1, "customer_id"), column(2, "total"))
	totals.Definition = "SELECT customer_id, sum(amount) AS total FROM orders GROUP BY customer_id"

	changedOrders := orders
	changedOrders.Columns = append(slices.Clone(orders.Columns), column(4, "note"))

	db := newFakeDB()
	db.schemas = []domain.SchemaParams{
		{Tables: []domain.TableParams{customers, orders, tenants}},
		{Tables: []domain.TableParams{customers, changedOrders, tenants, totals}},
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres",
		DatabaseURL: "postgres://erv:" + password + "@db.example.com/app", OutputDir: "out",
		TableGroups: []domain.TableGroupParams{{Name: "取引先", Tables: []string{"customers"}}},
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	writer := &fakeWriter{}
	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1", "2")}},
		usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
		writer,
		db.now,
	)

	got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	var unchanged []string

	for _, v := range got.Versions {
		var names []string
		for _, d := range v.Unchanged {
			names = append(names, d.Status+" "+d.Kind+" "+d.Name)
		}

		unchanged = append(unchanged, strings.Join(names, ", "))
	}

	if want := []string{"", "unchanged table customers, unchanged table tenants"}; !slices.Equal(unchanged, want) {
		t.Errorf("unchanged = %q, want %q", unchanged, want)
	}

	if kind := got.Versions[1].Diagram[0]; kind.Name != "order_totals" || kind.Kind != "view" {
		t.Errorf("diagram[0] = %s %s, want the view order_totals", kind.Kind, kind.Name)
	}

	wantGroups := []usecase.DiagramGroupOutput{
		{Name: "取引先", Tables: []usecase.DiagramSlotOutput{
			{ID: `"public"."customers"`, KeyRows: 1, AllRows: 1, KeyRowsNoTenant: 1, AllRowsNoTenant: 1},
		}},
		{Name: "未分類", Tables: []usecase.DiagramSlotOutput{
			// 主キーと変更は、1 版目は足したのですべての列（3）、2 版目は足した列と「ほか 3 列」（2）。
			{ID: `"public"."orders"`, KeyRows: 3, AllRows: 4, KeyRowsNoTenant: 3, AllRowsNoTenant: 4},
			// 1 版目は足したのですべての列（2）。2 版目は「ほか 2 列」の 1 行だけなので、最大は 2。
			{ID: `"public"."tenants"`, KeyRows: 2, AllRows: 2, KeyRowsNoTenant: 2, AllRowsNoTenant: 2},
			{ID: `"public"."order_totals"`, KeyRows: 2, AllRows: 2, KeyRowsNoTenant: 2, AllRowsNoTenant: 2},
		}},
	}

	if !reflect.DeepEqual(writer.gotGroups, wantGroups) {
		t.Errorf("groups = %+v, want %+v", writer.gotGroups, wantGroups)
	}
}

// TestBuildUsecaseBuildTenantColumns は、設定のテナントの列の型に合う列に印を付け、全体の枠の行の数を、
// テナントの列を出したときと隠したときの両方で出すことを確かめる。
func TestBuildUsecaseBuildTenantColumns(t *testing.T) {
	t.Parallel()

	column := func(number int, name string) domain.ColumnParams {
		return domain.ColumnParams{Number: number, Name: name, Type: "bigint"}
	}
	tenants := domain.TableParams{
		ID:        1,
		Namespace: "public",
		Name:      "tenants",
		Kind:      domain.TableKindTable,
		Columns:   []domain.ColumnParams{column(1, "id")},
		Constraints: []domain.ConstraintParams{{
			Name: "tenants_pkey", Kind: domain.ConstraintKindPrimaryKey, Columns: []string{"id"},
			Definition: "PRIMARY KEY (id)",
		}},
	}
	customers := domain.TableParams{
		ID: 2, Namespace: "public", Name: "customers", Kind: domain.TableKindTable,
		Columns: []domain.ColumnParams{column(1, "id"), column(2, "tenant_id"), column(3, "name")},
		Constraints: []domain.ConstraintParams{
			{
				Name: "customers_pkey", Kind: domain.ConstraintKindPrimaryKey, Columns: []string{"id"},
				Definition: "PRIMARY KEY (id)",
			},
			{
				Name: "fk_customers_tenant_id", Kind: domain.ConstraintKindForeignKey, Columns: []string{"tenant_id"},
				ReferencedNamespace: "public", ReferencedTable: "tenants", ReferencedColumns: []string{"id"},
				Definition: "FOREIGN KEY (tenant_id) REFERENCES tenants(id)",
			},
		},
	}
	noted := customers
	noted.Columns = append(slices.Clone(customers.Columns), column(4, "note"))

	db := newFakeDB()
	db.schemas = []domain.SchemaParams{
		{Tables: []domain.TableParams{tenants, customers}},
		{Tables: []domain.TableParams{tenants, noted}},
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres",
		DatabaseURL: "postgres://erv:" + password + "@db.example.com/app", OutputDir: "out",
		TenantColumns: []string{"tenant_id"},
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	writer := &fakeWriter{}
	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1", "2")}},
		usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(&fakeProvider{}, db)},
		writer,
		db.now,
	)

	got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if !writer.gotTenants {
		t.Error("site.TenantColumns = false, want true")
	}

	var tenantCols []string

	for _, d := range got.Versions[1].Diagram {
		for _, c := range d.Columns {
			if c.Tenant {
				tenantCols = append(tenantCols, d.Name+"."+c.Name)
			}
		}
	}

	if want := []string{"customers.tenant_id"}; !slices.Equal(tenantCols, want) {
		t.Errorf("tenant columns = %v, want %v", tenantCols, want)
	}

	wantGroups := []usecase.DiagramGroupOutput{{Name: "未分類", Tables: []usecase.DiagramSlotOutput{
		{ID: `"public"."customers"`, KeyRows: 4, AllRows: 4, KeyRowsNoTenant: 3, AllRowsNoTenant: 4},
		{ID: `"public"."tenants"`, KeyRows: 1, AllRows: 1, KeyRowsNoTenant: 1, AllRowsNoTenant: 1},
	}}}

	if !reflect.DeepEqual(writer.gotGroups, wantGroups) {
		t.Errorf("groups = %+v, want %+v", writer.gotGroups, wantGroups)
	}
}

// 画面と CLI に出す名前は、「.」か引用符の字を含む部分だけを囲み、テーブル・列・トリガーの名前が混ざらないようにする。
func TestBuildUsecaseBuildNameLabels(t *testing.T) {
	t.Parallel()

	column := func(number int, name string) domain.ColumnParams {
		return domain.ColumnParams{Number: number, Name: name, Type: "bigint"}
	}
	dotted := domain.TableParams{
		ID: 1, Namespace: "public", Name: "audit.parent", Kind: domain.TableKindTable,
		Columns: []domain.ColumnParams{column(1, "id"), column(2, "old")},
	}
	parent := domain.TableParams{
		ID: 2, Namespace: "audit", Name: "parent", Kind: domain.TableKindTable,
		Columns: []domain.ColumnParams{column(1, "id")},
	}
	user := domain.TableParams{
		ID: 3, Namespace: "public", Name: "User", Kind: domain.TableKindTable,
		Columns: []domain.ColumnParams{column(1, "id")},
	}

	changed := dotted
	changed.Columns = []domain.ColumnParams{column(1, "id"), column(2, "a.b"), column(3, "p.id")}
	changed.Constraints = []domain.ConstraintParams{{
		Name: "fk", Kind: domain.ConstraintKindForeignKey, Columns: []string{"p.id"},
		ReferencedNamespace: "audit", ReferencedTable: "parent", ReferencedColumns: []string{"id"},
		Definition: `FOREIGN KEY ("p.id") REFERENCES audit.parent(id)`,
	}}
	changed.Triggers = []domain.TriggerParams{{
		Name: "t.g", Definition: `CREATE TRIGGER "t.g" AFTER INSERT ON public."audit.parent" EXECUTE FUNCTION f()`,
	}}

	db := newFakeDB()
	db.schemas = []domain.SchemaParams{
		{Tables: []domain.TableParams{dotted, parent}},
		{Tables: []domain.TableParams{changed, parent, user}},
	}
	db.changes = map[string][]domain.DataChange{"SQL 2": {newDataChange(t, domain.DataChangeInsert, "audit.parent", 1)}}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres", OutputDir: "out",
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1", "2")}},
		usecase.Databases{Docker: &fakeProvider{url: dockerURL(t)}, Dialects: dialects(&fakeProvider{}, db)},
		&fakeWriter{},
		db.now,
	)

	got, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	v := got.Versions[1]

	var changes []string
	for _, c := range v.Changes {
		changes = append(changes, c.Kind+" | "+c.Label+" | "+c.QualifiedName)
	}

	wantChanges := []string{
		`table_added | User | public.User`,
		`column_renamed | "audit.parent".old | public."audit.parent"."a.b"`,
		`column_added | "audit.parent"."p.id" | public."audit.parent"."p.id"`,
		`constraint_added | "audit.parent".fk | public."audit.parent".fk`,
		`trigger_added | "audit.parent"."t.g" | public."audit.parent"."t.g"`,
	}
	if !slices.Equal(changes, wantChanges) {
		t.Errorf("changes =\n%s\nwant\n%s", strings.Join(changes, "\n"), strings.Join(wantChanges, "\n"))
	}

	labels := map[string]usecase.DiagramTableOutput{}
	for _, d := range v.Diagram {
		labels[d.Label] = d
	}

	if _, ok := labels["User"]; !ok {
		t.Errorf("diagram labels = %v, want User", slices.Collect(maps.Keys(labels)))
	}

	wantFK := []usecase.ForeignKeyOutput{{
		Key:     `"public"."audit.parent" "fk"`,
		Columns: []string{"p.id"}, ColumnLabels: []string{`"p.id"`}, Table: `"audit"."parent"`,
		ReferencedColumns: []string{"id"}, ReferencedColumnLabels: []string{"id"},
		Referencing: "many", Referenced: "zeroOrOne", State: "confirmed",
		Detail: &usecase.RelationDetailOutput{
			Inference: "列名からはこの関連を推定していません", Grounds: []string{"外部キーの制約 fk"}, Since: "2",
			RecordNotes: []string{"最後の版に外部キーの制約があるので、除外にはできません"},
		},
	}}

	audit := []usecase.DiagramTableOutput{labels[`"audit.parent"`]}

	wantAudit := []string{`confirm: "audit.parent"."p.id" → audit.parent.id`}
	if got := takeRequests(audit); !slices.Equal(got, wantAudit) {
		t.Errorf("requests = %q, want %q", got, wantAudit)
	}

	if fk := audit[0].ForeignKeys; !reflect.DeepEqual(fk, wantFK) {
		t.Errorf("foreign keys = %+v, want %+v", fk, wantFK)
	}

	wantData := []usecase.DataChangeOutput{{
		Kind: "insert", Table: `public."audit.parent"`, TableSchema: "public", TableName: "audit.parent",
		TableLabel: `"audit.parent"`, Rows: 1,
	}}
	if !reflect.DeepEqual(v.DataChanges, wantData) {
		t.Errorf("data changes = %+v, want %+v", v.DataChanges, wantData)
	}
}

// takeRequests は、tables の線の詳細にある依頼を「<操作>: <依頼文の関連>」の形で取り出し、詳細から除く。
func takeRequests(tables []usecase.DiagramTableOutput) []string {
	var out []string

	for _, tbl := range tables {
		for _, fk := range tbl.ForeignKeys {
			if fk.Detail == nil {
				continue
			}

			for _, q := range fk.Detail.Requests {
				out = append(out, q.Action+": "+requestRelation(q.Text))
			}

			fk.Detail.Requests = nil
		}
	}

	return out
}

// requestRelation は、依頼文 text の「- 関連: 」の行の関連を返す。
func requestRelation(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if relation, ok := strings.CutPrefix(line, "- 関連: "); ok {
			return relation
		}
	}

	return ""
}
