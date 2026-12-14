package usecase_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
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
					Rule: "plural", Reason: "列名 customer_id から customers を指すと推定",
					Grounds: []string{"外部キーの制約 fk_orders_customer_id"}, Since: "1",
				},
			}

			if !reflect.DeepEqual(withoutDisplay(got.Versions[1].Relations), want) {
				t.Errorf("relations = %+v, want %+v", got.Versions[1].Relations, want)
			}

			if len(got.Versions[0].Relations) != 1 || got.Versions[0].Relations[0].State != "confirmed" {
				t.Errorf("relations of version 1 = %+v, want only the foreign key", got.Versions[0].Relations)
			}
		})
	}
}

func TestBuildUsecaseBuildRelationRecords(t *testing.T) {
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
			db := newFakeDB()
			db.schemas = []domain.SchemaParams{recordSchema(ns)}

			records, err := domain.NewRelationRecords([]domain.RelationRecordParams{
				{
					Table: "orders", Column: "billing_ref", ReferencedTable: "invoices", ReferencedColumn: "invoice_no",
					State: "confirmed", Reason: "OrderService で請求書番号から請求書を引く",
				},
				{
					Table: "orders", Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id",
					State: "confirmed", Reason: "OrderService の取引先の取得",
				},
				{
					Table: "contacts", Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id",
					State: "excluded", Reason: "取引先の削除後も残す控えで、参照ではない",
				},
			})
			if err != nil {
				t.Fatalf("NewRelationRecords: %v", err)
			}

			reader := &fakeReader{setting: recordSetting(t, tt.dialect), records: records}

			got, err := recordUsecase(
				reader,
				&fakeProvider{},
				db,
				&fakeWriter{},
				newMigrationsOf(t, oneVersion(), nil),
			).
				Build(t.Context(), usecase.BuildInput{ConfigPath: "/repo/erv.yaml"})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}

			id := func(name string) string { return `"` + ns + `"."` + name + `"` }
			want := []usecase.RelationOutput{
				{
					Table: id("contacts"), Columns: []string{"customer_id"},
					ReferencedTable: id("customers"), ReferencedColumns: []string{"id"},
					State: "excluded", Comparison: "wrong", Rule: "plural",
					Reason: "列名 customer_id から customers を指すと推定", Evidence: "取引先の削除後も残す控えで、参照ではない",
					Grounds: []string{"取引先の削除後も残す控えで、参照ではない"}, Since: "1",
				},
				{
					Table: id("orders"), Columns: []string{"customer_id"},
					ReferencedTable: id("customers"), ReferencedColumns: []string{"id"},
					State: "confirmed", Comparison: "agreed", Constraint: "fk_orders_customer_id",
					Rule: "plural", Reason: "列名 customer_id から customers を指すと推定",
					Evidence: "OrderService の取引先の取得",
					Grounds:  []string{"外部キーの制約 fk_orders_customer_id", "OrderService の取引先の取得"}, Since: "1",
				},
				{
					Table: id("orders"), Columns: []string{"billing_ref"},
					ReferencedTable: id("invoices"), ReferencedColumns: []string{"invoice_no"},
					State: "confirmed", Comparison: "missed", Evidence: "OrderService で請求書番号から請求書を引く",
					Grounds: []string{"OrderService で請求書番号から請求書を引く"}, Since: "1",
				},
			}

			type result struct {
				Relations []usecase.RelationOutput
				Counts    usecase.RelationCountsOutput
				Paths     []string
			}

			gotResult := result{
				withoutDisplay(got.Versions[0].Relations),
				got.Versions[0].RelationCounts,
				reader.gotRecordPaths,
			}
			wantResult := result{
				want,
				usecase.RelationCountsOutput{All: 3, Confirmed: 2, Inferred: 0, Excluded: 1},
				[]string{"/repo/erv-relations.yaml"},
			}

			if !reflect.DeepEqual(gotResult, wantResult) {
				t.Errorf("got %+v, want %+v", gotResult, wantResult)
			}
		})
	}
}

func TestBuildUsecaseBuildRelationDisplay(t *testing.T) {
	t.Parallel()

	schema := recordSchema("sales")
	schema.Tables = append(schema.Tables, domain.TableParams{
		ID: 5, Namespace: "sales", Name: "payments", Kind: domain.TableKindTable,
		Columns: []domain.ColumnParams{{Number: 1, Name: "invoice_id", Type: "bigint"}},
	})
	db := newFakeDB()
	db.schemas = []domain.SchemaParams{schema}

	records, err := domain.NewRelationRecords([]domain.RelationRecordParams{
		{
			Table: "orders", Column: "billing_ref", ReferencedTable: "invoices", ReferencedColumn: "invoice_no",
			State: "confirmed", Reason: "r",
		},
		{
			Table: "contacts", Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id",
			State: "excluded", Reason: "r",
		},
	})
	if err != nil {
		t.Fatalf("NewRelationRecords: %v", err)
	}

	got, err := recordUsecase(
		&fakeReader{setting: recordSetting(t, "postgres"), records: records},
		&fakeProvider{},
		db,
		&fakeWriter{},
		newMigrationsOf(t, oneVersion(), nil),
	).
		Build(t.Context(), usecase.BuildInput{ConfigPath: "/repo/erv.yaml"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	v := got.Versions[0]
	lines := map[string][]string{}

	for _, table := range append(slices.Clone(v.Diagram), v.Unchanged...) {
		for _, fk := range table.ForeignKeys {
			if !fk.Dropped {
				lines[fk.Key] = append(lines[fk.Key], fk.State)
			}
		}
	}

	type display struct {
		Labels string
		Lines  []string
	}

	gotDisplay := make([]display, 0, len(v.Relations))
	for _, r := range v.Relations {
		gotDisplay = append(gotDisplay, display{
			Labels: r.TableLabel + "." + strings.Join(r.ColumnLabels, ",") + " -> " +
				r.ReferencedTableLabel + "." + strings.Join(r.ReferencedColumnLabels, ","),
			Lines: lines[r.Key],
		})
	}

	// 確認済みと推定の関連は、同じ鍵の線が図にちょうど 1 本あり、状態も同じ。除外は図に描かないので、線が無い
	want := []display{
		{Labels: "sales.contacts.customer_id -> sales.customers.id"},
		{Labels: "sales.orders.customer_id -> sales.customers.id", Lines: []string{"confirmed"}},
		{Labels: "sales.orders.billing_ref -> sales.invoices.invoice_no", Lines: []string{"confirmed"}},
		{Labels: "sales.payments.invoice_id -> sales.invoices.id", Lines: []string{"inferred"}},
	}

	if !reflect.DeepEqual(gotDisplay, want) {
		t.Errorf("relations = %+v, want %+v", gotDisplay, want)
	}
}

func TestBuildUsecaseBuildRelationRecordsErrors(t *testing.T) {
	t.Parallel()

	errReadRecords := errors.New("read records failed")

	missing, err := domain.NewRelationRecords([]domain.RelationRecordParams{{
		Table: "orders", Column: "billing_no", ReferencedTable: "invoices", ReferencedColumn: "invoice_no",
		State: "confirmed", Reason: "r",
	}})
	if err != nil {
		t.Fatalf("NewRelationRecords: %v", err)
	}

	tests := []struct {
		name        string
		versions    map[string][]string
		records     domain.RelationRecords
		recordsErr  error
		wantErr     []error
		wantDB      bool
		wantLocates []string
	}{
		{
			name:       "記録ファイルが読めなければ、DB を用意しない",
			recordsErr: errReadRecords,
			wantErr:    []error{errReadRecords},
		},
		{
			name:    "記録の列が最後の版に無ければ、場所を付けて返し、書き出さない",
			records: missing,
			wantErr: []error{errLocated, domain.ErrRelationRecordColumnNotFound},
			wantDB:  true,
			wantLocates: []string{
				"/repo/erv-relations.yaml relations[0].column: " + domain.ErrRelationRecordColumnNotFound.Error(),
			},
		},
		{
			name:     "マイグレーションが無くても、記録を空のスキーマと照らして誤りにする",
			versions: map[string][]string{},
			records:  missing,
			wantErr:  []error{errLocated, domain.ErrRelationRecordTableNotFound},
			wantDB:   true,
			wantLocates: []string{
				"/repo/erv-relations.yaml relations[0].table: " + domain.ErrRelationRecordTableNotFound.Error() + "\n" +
					"relations[0].referencedTable: " + domain.ErrRelationRecordTableNotFound.Error(),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db := newFakeDB()
			db.schemas = []domain.SchemaParams{recordSchema("public")}
			reader := &fakeReader{
				setting: recordSetting(t, "postgres"), records: tt.records, recordsErr: tt.recordsErr,
			}
			server, writer := &fakeProvider{}, &fakeWriter{}

			versions := tt.versions
			if versions == nil {
				versions = oneVersion()
			}

			_, err := recordUsecase(reader, server, db, writer, newMigrationsOf(t, versions, nil)).
				Build(t.Context(), usecase.BuildInput{ConfigPath: "/repo/erv.yaml"})

			if !isAll(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}

			got := []any{len(server.gotCalls) > 0, len(writer.gotPaths), reader.gotRecordLocates}
			if want := []any{tt.wantDB, 0, tt.wantLocates}; !reflect.DeepEqual(got, want) {
				t.Errorf("(database provided, written, locates) = %v, want %v", got, want)
			}
		})
	}
}

// isAll は、err が wants のどれでもあるかを返す。
func isAll(err error, wants []error) bool {
	for _, want := range wants {
		if !errors.Is(err, want) {
			return false
		}
	}

	return true
}

// oneVersion は、版が 1 つのマイグレーションの文を返す。
func oneVersion() map[string][]string {
	return map[string][]string{"1": {"CREATE TABLE customers (id bigint)"}}
}

// recordSchema は、customers・invoices（invoice_no）・contacts（customer_id）・orders（customer_id に外部キー、billing_ref）を
// 持つスキーマを返す。ns はテーブルのスキーマ（MySQL では空）。
func recordSchema(ns string) domain.SchemaParams {
	column := func(number int, name, typ string) domain.ColumnParams {
		return domain.ColumnParams{Number: number, Name: name, Type: typ}
	}
	table := func(id uint32, name string, columns ...domain.ColumnParams) domain.TableParams {
		return domain.TableParams{
			ID: id, Namespace: ns, Name: name, Kind: domain.TableKindTable,
			Columns: append([]domain.ColumnParams{column(1, "id", "bigint")}, columns...),
			Constraints: []domain.ConstraintParams{{
				Name: name + "_pkey", Kind: domain.ConstraintKindPrimaryKey, Columns: []string{"id"},
				Definition: "PRIMARY KEY (id)",
			}},
		}
	}

	orders := table(4, "orders", column(2, "customer_id", "bigint"), column(3, "billing_ref", "text"))
	orders.Constraints = append(orders.Constraints, domain.ConstraintParams{
		Name: "fk_orders_customer_id", Kind: domain.ConstraintKindForeignKey, Columns: []string{"customer_id"},
		ReferencedNamespace: ns, ReferencedTable: "customers", ReferencedColumns: []string{"id"},
		Definition: "FOREIGN KEY (customer_id) REFERENCES customers(id)",
	})

	return domain.SchemaParams{Tables: []domain.TableParams{
		table(1, "contacts", column(2, "customer_id", "bigint")), table(2, "customers"),
		table(3, "invoices", column(2, "invoice_no", "text")), orders,
	}}
}

func recordSetting(t *testing.T, dialect string) domain.BuildSetting {
	t.Helper()

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: dialect,
		DatabaseURL: dialect + "://erv:" + password + "@db.example.com/app", OutputDir: "out",
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	return setting
}

// recordUsecase は、migrations の版（db.schemas のスキーマに順になる）を流す BuildUsecase を返す。server は作業用の DB を作る。
func recordUsecase(
	reader *fakeReader, server *fakeProvider, db *fakeDB, writer *fakeWriter, migrations domain.Migrations,
) *usecase.BuildUsecase {
	return usecase.NewBuildUsecase(
		reader,
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: migrations}},
		usecase.Databases{Docker: &fakeProvider{}, Dialects: dialects(server, db)},
		writer,
		db.now,
	)
}

// withoutDisplay は、relations から画面に出す名前と線の鍵を除いた写しを返す。名前と鍵は TestBuildUsecaseBuildRelationDisplay で見る。
func withoutDisplay(relations []usecase.RelationOutput) []usecase.RelationOutput {
	out := slices.Clone(relations)
	for i := range out {
		out[i].Key, out[i].TableLabel, out[i].ReferencedTableLabel = "", "", ""
		out[i].ColumnLabels, out[i].ReferencedColumnLabels = nil, nil
	}

	return out
}
