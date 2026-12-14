package domain_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewRelationRecords(t *testing.T) {
	t.Parallel()

	many := make([]domain.RelationRecordParams, domain.MaxRelationRecords+1)
	for i := range many {
		many[i] = record("orders", "customer_id", "customers", "id", "confirmed")
	}

	tests := []struct {
		name    string
		records []domain.RelationRecordParams
		want    []wantErr
	}{
		{name: "無い", records: nil},
		{
			name: "確認済みと除外、スキーマ付き",
			records: []domain.RelationRecordParams{
				record("orders", "billing_ref", "invoices", "invoice_no", "confirmed"),
				{
					Schema: "public", Table: "audit_logs", Column: "target_id", ReferencedSchema: "public",
					ReferencedTable: "targets", ReferencedColumn: "id", State: "excluded",
					Reason: "種類ごとに別テーブルを指すため参照ではない",
				},
			},
		},
		{
			name:    "欠けた項目",
			records: []domain.RelationRecordParams{{Schema: "public", ReferencedSchema: " "}},
			want: []wantErr{
				{"relations[0].table", domain.ErrSettingValueRequired},
				{"relations[0].column", domain.ErrSettingValueRequired},
				{"relations[0].referencedSchema", domain.ErrSettingValueRequired},
				{"relations[0].referencedTable", domain.ErrSettingValueRequired},
				{"relations[0].referencedColumn", domain.ErrSettingValueRequired},
				{"relations[0].state", domain.ErrSettingValueRequired},
				{"relations[0].reason", domain.ErrSettingValueRequired},
			},
		},
		{
			name: "状態は確認済みか除外だけ",
			records: []domain.RelationRecordParams{
				record("orders", "customer_id", "customers", "id", "inferred"),
				record("orders", "customer_id", "customers", "id", "Confirmed"),
			},
			want: []wantErr{
				{"relations[0].state", domain.ErrRelationRecordStateInvalid},
				{"relations[1].state", domain.ErrRelationRecordStateInvalid},
			},
		},
		{
			name: "見えない文字と長すぎる値",
			records: []domain.RelationRecordParams{
				{
					Table: "orders\n", Column: strings.Repeat("c", domain.MaxRelationRecordNameLen+1),
					ReferencedTable: "customers", ReferencedColumn: "id\u200b", State: "confirmed",
					Reason: strings.Repeat("理", domain.MaxRelationRecordReasonLen+1),
				},
				{
					Table: "orders", Column: strings.Repeat("c", domain.MaxRelationRecordNameLen),
					ReferencedTable: "customers", ReferencedColumn: "id", State: "confirmed", Reason: "a\tb",
				},
			},
			want: []wantErr{
				{"relations[0].table", domain.ErrRelationRecordNameHasControlChar},
				{"relations[0].column", domain.ErrRelationRecordNameTooLong},
				{"relations[0].referencedColumn", domain.ErrRelationRecordNameHasControlChar},
				{"relations[0].reason", domain.ErrRelationRecordReasonTooLong},
				{"relations[1].reason", domain.ErrRelationRecordReasonHasControlChar},
			},
		},
		{
			name:    "多すぎる",
			records: many,
			want:    []wantErr{{"relations", domain.ErrRelationRecordsTooMany}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.NewRelationRecords(tt.records)
			assertFieldErrors(t, err, tt.want)
		})
	}
}

func TestRelationRecordsCheck(t *testing.T) {
	t.Parallel()

	keyedIn := func(namespace, name string, columns ...domain.ColumnParams) domain.TableParams {
		p := diffTable(name, append([]domain.ColumnParams{col(1, "id", "bigint")}, columns...)...)
		p.Namespace = namespace
		p.Constraints = []domain.ConstraintParams{pk(name+"_pkey", "id")}

		return p
	}
	keyed := func(name string, columns ...domain.ColumnParams) domain.TableParams {
		return keyedIn("public", name, columns...)
	}
	base := domain.SchemaParams{Tables: []domain.TableParams{
		keyed("customers"),
		keyed("invoices", col(2, "invoice_no", "text")),
		keyed("orders", col(2, "customer_id", "bigint"), col(3, "billing_ref", "text")),
	}}
	withFK := func() domain.SchemaParams {
		orders := keyed("orders", col(2, "customer_id", "bigint"))
		orders.Constraints = append(orders.Constraints, fkTo("fk_orders_customer_id", "customer_id", "customers"))

		return domain.SchemaParams{Tables: []domain.TableParams{keyed("customers"), orders}}
	}
	inSchema := func(schema string, p domain.RelationRecordParams) domain.RelationRecordParams {
		p.Schema, p.ReferencedSchema = schema, schema

		return p
	}

	tests := []struct {
		name    string
		schema  domain.SchemaParams
		records []domain.RelationRecordParams
		want    []wantErr
	}{
		{
			name:   "どれもスキーマにある",
			schema: base,
			records: []domain.RelationRecordParams{
				record("orders", "billing_ref", "invoices", "invoice_no", "confirmed"),
				record("orders", "customer_id", "customers", "id", "confirmed"),
				inSchema("public", record("orders", "customer_id", "invoices", "id", "excluded")),
			},
		},
		{
			name:   "無いテーブルと列",
			schema: base,
			records: []domain.RelationRecordParams{
				record("order", "customer_id", "customers", "id", "confirmed"),
				record("orders", "customerid", "customers", "id", "confirmed"),
				record("orders", "billing_ref", "invoice", "invoice_no", "confirmed"),
				record("orders", "billing_ref", "invoices", "no", "confirmed"),
				inSchema("sales", record("orders", "customer_id", "customers", "id", "confirmed")),
			},
			want: []wantErr{
				{"relations[0].table", domain.ErrRelationRecordTableNotFound},
				{"relations[1].column", domain.ErrRelationRecordColumnNotFound},
				{"relations[2].referencedTable", domain.ErrRelationRecordTableNotFound},
				{"relations[3].referencedColumn", domain.ErrRelationRecordColumnNotFound},
				{"relations[4].table", domain.ErrRelationRecordTableNotFound},
				{"relations[4].referencedTable", domain.ErrRelationRecordTableNotFound},
			},
		},
		{
			name: "同じ名前のテーブルが 2 つのスキーマにあれば、スキーマを書かないと決まらない",
			schema: domain.SchemaParams{Tables: []domain.TableParams{
				keyed("customers"), keyedIn("sales", "customers"), keyed("orders", col(2, "customer_id", "bigint")),
			}},
			records: []domain.RelationRecordParams{
				record("orders", "customer_id", "customers", "id", "confirmed"),
				{
					Table: "orders", Column: "customer_id", ReferencedSchema: "sales", ReferencedTable: "customers",
					ReferencedColumn: "id", State: "confirmed", Reason: "r",
				},
			},
			want: []wantErr{{"relations[0].referencedTable", domain.ErrRelationRecordTableAmbiguous}},
		},
		{
			name: "MySQL の名前（スキーマが空）は大文字と小文字を区別して照らす",
			schema: domain.SchemaParams{Tables: []domain.TableParams{
				keyedIn("", "Customers"), keyedIn("", "OrderItem", col(2, "customerId", "bigint")),
			}},
			records: []domain.RelationRecordParams{
				record("OrderItem", "customerId", "Customers", "id", "confirmed"),
				record("orderitem", "customerId", "Customers", "id", "confirmed"),
				record("OrderItem", "customerid", "Customers", "id", "confirmed"),
			},
			want: []wantErr{
				{"relations[1].table", domain.ErrRelationRecordTableNotFound},
				{"relations[2].column", domain.ErrRelationRecordColumnNotFound},
			},
		},
		{
			name:   "同じ関連の記録は 1 つだけ（スキーマを書いたものと書かないものも同じ）",
			schema: base,
			records: []domain.RelationRecordParams{
				record("orders", "customer_id", "customers", "id", "confirmed"),
				inSchema("public", record("orders", "customer_id", "customers", "id", "excluded")),
			},
			want: []wantErr{{"relations[1]", domain.ErrRelationRecordDuplicate}},
		},
		{
			name:    "外部キーのある関連は除外にできない",
			schema:  withFK(),
			records: []domain.RelationRecordParams{record("orders", "customer_id", "customers", "id", "excluded")},
			want:    []wantErr{{"relations[0].state", domain.ErrRelationRecordExcludedForeignKey}},
		},
		{
			name:   "重なった記録でも、外部キーのある関連の除外を誤りにする（誤りは全部返す）",
			schema: withFK(),
			records: []domain.RelationRecordParams{
				record("orders", "customer_id", "customers", "id", "confirmed"),
				record("orders", "customer_id", "customers", "id", "excluded"),
			},
			want: []wantErr{
				{"relations[1]", domain.ErrRelationRecordDuplicate},
				{"relations[1].state", domain.ErrRelationRecordExcludedForeignKey},
			},
		},
		{
			name:    "外部キーのある関連を確認済みにして根拠を足せる",
			schema:  withFK(),
			records: []domain.RelationRecordParams{record("orders", "customer_id", "customers", "id", "confirmed")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema, err := domain.NewSchema(tt.schema)
			if err != nil {
				t.Fatalf("NewSchema: %v", err)
			}

			assertFieldErrors(t, mustRelationRecords(t, tt.records...).Check(schema), tt.want)
		})
	}
}

func TestSnapshotsRelationsRecords(t *testing.T) {
	t.Parallel()

	keyed := func(name, typ string, columns ...domain.ColumnParams) domain.TableParams {
		p := diffTable(name, append([]domain.ColumnParams{col(1, "id", typ)}, columns...)...)
		p.Constraints = []domain.ConstraintParams{pk(name+"_pkey", "id")}

		return p
	}
	example := func() domain.SchemaParams {
		orders := keyed("orders", "bigint", col(2, "customer_id", "bigint"), col(3, "billing_ref", "text"))
		orders.Constraints = append(orders.Constraints, fkTo("fk_orders_customer_id", "customer_id", "customers"))

		return domain.SchemaParams{Tables: []domain.TableParams{
			keyed("audit_logs", "bigint", col(2, "target_type", "text"), col(3, "target_id", "bigint")),
			keyed("contacts", "bigint", col(2, "customer_id", "bigint")),
			keyed("customers", "bigint"),
			keyed("invoices", "bigint", col(2, "invoice_no", "text")),
			orders,
			keyed("targets", "bigint"),
		}}
	}

	tests := []struct {
		name    string
		dialect domain.Dialect
		schema  domain.SchemaParams
		records []domain.RelationRecordParams
		want    []string
	}{
		{
			name:   "記録が無ければ #26 のまま",
			schema: example(),
			want: []string{
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name:    "外部キーの関連を確認済みと記録すれば、根拠が付く",
			schema:  example(),
			records: []domain.RelationRecordParams{record("orders", "customer_id", "customers", "id", "confirmed")},
			want: []string{
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定 根拠:orders.customer_id の根拠",
			},
		},
		{
			name:    "推定と同じ先を確認済みにすれば一致で、推定の行は出ない",
			schema:  example(),
			records: []domain.RelationRecordParams{record("contacts", "customer_id", "customers", "id", "confirmed")},
			want: []string{
				"contacts.customer_id -> customers.id confirmed agreed plural 列名 customer_id から customers を指すと推定 " +
					"根拠:contacts.customer_id の根拠",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name:   "推定できない関連を確認済みにすれば漏れ",
			schema: example(),
			records: []domain.RelationRecordParams{
				record("orders", "billing_ref", "invoices", "invoice_no", "confirmed"),
			},
			want: []string{
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
				"orders.billing_ref -> invoices.invoice_no confirmed missed 根拠:orders.billing_ref の根拠",
			},
		},
		{
			name:    "推定と別の先を確認済みにすれば漏れで、その列の推定の行は出ない",
			schema:  example(),
			records: []domain.RelationRecordParams{record("contacts", "customer_id", "targets", "id", "confirmed")},
			want: []string{
				"contacts.customer_id -> targets.id confirmed missed 根拠:contacts.customer_id の根拠",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name:    "推定した関連を除外すれば誤りで、推定の行は出ない",
			schema:  example(),
			records: []domain.RelationRecordParams{record("contacts", "customer_id", "customers", "id", "excluded")},
			want: []string{
				"contacts.customer_id -> customers.id excluded wrong plural 列名 customer_id から customers を指すと推定 " +
					"根拠:contacts.customer_id の根拠",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name:    "推定していない関連の除外は比べない（#12。推定の誤りとは言えない）",
			schema:  example(),
			records: []domain.RelationRecordParams{record("audit_logs", "target_id", "targets", "id", "excluded")},
			want: []string{
				"audit_logs.target_id -> targets.id excluded 根拠:audit_logs.target_id の根拠",
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name:    "推定と別の先を除外しても、推定の行は残る",
			schema:  example(),
			records: []domain.RelationRecordParams{record("contacts", "customer_id", "targets", "id", "excluded")},
			want: []string{
				"contacts.customer_id -> targets.id excluded 根拠:contacts.customer_id の根拠",
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name:   "同じ列で、推定の先を除外し、別の先を確認済みにする",
			schema: example(),
			records: []domain.RelationRecordParams{
				record("contacts", "customer_id", "customers", "id", "excluded"),
				record("contacts", "customer_id", "targets", "id", "confirmed"),
			},
			want: []string{
				"contacts.customer_id -> targets.id confirmed missed 根拠:contacts.customer_id の根拠",
				"contacts.customer_id -> customers.id excluded wrong plural 列名 customer_id から customers を指すと推定 " +
					"根拠:contacts.customer_id の根拠",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name: "ビューの列の記録は、erv が出さない推定と比べない（#12）",
			schema: func() domain.SchemaParams {
				p := example()
				p.Tables = append(p.Tables, view("contact_view", "SELECT customer_id FROM contacts",
					col(1, "customer_id", "bigint")))

				return p
			}(),
			records: []domain.RelationRecordParams{
				record("contact_view", "customer_id", "customers", "id", "excluded"),
			},
			want: []string{
				"contact_view.customer_id -> customers.id excluded 根拠:contact_view.customer_id の根拠",
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name: "ビューとパーティションの子の列の確認済みの記録も、erv が出さない推定と比べない（#12）",
			schema: func() domain.SchemaParams {
				p := example()
				part := keyed("contacts_2026", "bigint", domain.ColumnParams{
					Number: 2, Name: "customer_id", Type: "bigint", Inherited: true,
				})
				part.Parents = []domain.TableNameParams{{Namespace: "public", Name: "contacts"}}
				part.ParentKind = domain.ParentKindPartition
				p.Tables = append(p.Tables, part, view("contact_view", "SELECT customer_id FROM contacts",
					col(1, "customer_id", "bigint")))

				return p
			}(),
			records: []domain.RelationRecordParams{
				record("contact_view", "customer_id", "customers", "id", "confirmed"),
				record("contacts_2026", "customer_id", "customers", "id", "confirmed"),
			},
			want: []string{
				"contact_view.customer_id -> customers.id confirmed 根拠:contact_view.customer_id の根拠",
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"contacts_2026.customer_id -> customers.id confirmed 根拠:contacts_2026.customer_id の根拠",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name:   "継承の子の、親から受け継いだ列の外部キーと記録も、erv が出さない推定と比べない（#12）",
			schema: inheritedChild(example(), true),
			records: []domain.RelationRecordParams{
				record("special_contacts", "customer_id", "customers", "id", "confirmed"),
			},
			want: []string{
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
				"special_contacts.customer_id -> customers.id confirmed fk_special_contacts_customer_id " +
					"根拠:special_contacts.customer_id の根拠",
			},
		},
		{
			name:   "継承の子の、親から受け継いだ列の記録だけの確認済みも、推定と比べない（#12）",
			schema: inheritedChild(example(), false),
			records: []domain.RelationRecordParams{
				record("special_contacts", "customer_id", "customers", "id", "confirmed"),
			},
			want: []string{
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
				"special_contacts.customer_id -> customers.id confirmed 根拠:special_contacts.customer_id の根拠",
			},
		},
		{
			name: "同じ列から同じ先への外部キーが 2 つあれば、どちらにも記録の根拠を付ける",
			schema: func() domain.SchemaParams {
				p := example()
				for i := range p.Tables {
					if p.Tables[i].Name == "orders" {
						p.Tables[i].Constraints = append(p.Tables[i].Constraints,
							fkTo("fk_orders_customer_id_2", "customer_id", "customers"))
					}
				}

				return p
			}(),
			records: []domain.RelationRecordParams{record("orders", "customer_id", "customers", "id", "confirmed")},
			want: []string{
				"contacts.customer_id -> customers.id inferred plural 列名 customer_id から customers を指すと推定",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定 根拠:orders.customer_id の根拠",
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id_2 plural " +
					"列名 customer_id から customers を指すと推定 根拠:orders.customer_id の根拠",
			},
		},
		{
			name:    "MySQL の名前（スキーマが空、camelCase）",
			dialect: domain.DialectMySQL,
			schema: func() domain.SchemaParams {
				customers := keyed("Customers", "bigint unsigned")
				customers.Namespace = ""
				items := keyed("OrderItem", "bigint unsigned", col(2, "customerId", "bigint unsigned"))
				items.Namespace = ""

				return domain.SchemaParams{Tables: []domain.TableParams{customers, items}}
			}(),
			records: []domain.RelationRecordParams{
				record("OrderItem", "customerId", "Customers", "id", "confirmed"),
			},
			want: []string{
				"OrderItem.customerId -> Customers.id confirmed agreed plural 列名 customerId から Customers を指すと推定 " +
					"根拠:OrderItem.customerId の根拠",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dialect := tt.dialect
			if dialect == "" {
				dialect = domain.DialectPostgres
			}

			snapshots := mustSnapshots(t, []domain.SchemaParams{tt.schema})
			relations := snapshots.Relations(
				snapshots.Diffs(domain.MigrationFormatFlyway, dialect), mustRelationRecords(t, tt.records...),
			)

			got := make([]string, 0, len(relations[0]))
			for _, r := range relations[0] {
				got = append(got, describeRelation(r))
			}

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("relations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestSnapshotsRelationsRecordsByVersion(t *testing.T) {
	t.Parallel()

	keyedIn := func(namespace, name string, columns ...domain.ColumnParams) domain.TableParams {
		p := diffTable(name, append([]domain.ColumnParams{col(1, "id", "bigint")}, columns...)...)
		p.Namespace = namespace
		p.Constraints = []domain.ConstraintParams{pk(name+"_pkey", "id")}

		return p
	}
	keyed := func(name string, columns ...domain.ColumnParams) domain.TableParams {
		return keyedIn("public", name, columns...)
	}
	billing := col(2, "billing_ref", "text")
	invoices := keyed("invoices", col(2, "invoice_no", "text"))

	billingRecord := record("orders", "billing_ref", "invoices", "invoice_no", "confirmed")
	tests := []struct {
		name     string
		versions [][]domain.TableParams
		records  []domain.RelationRecordParams
		want     []string
	}{
		{
			name: "両端のテーブルと列がある版から出る",
			versions: [][]domain.TableParams{
				{keyed("orders")},
				{keyed("orders", billing)},
				{invoices, keyed("orders", billing)},
			},
			records: []domain.RelationRecordParams{billingRecord},
			want: []string{
				"1.0.1:",
				"1.0.2:",
				"1.0.3: public: orders.billing_ref -> invoices.invoice_no confirmed missed " +
					"根拠:orders.billing_ref の根拠 since 1.0.2",
			},
		},
		{
			name: "スキーマを省いた記録は、前の版でも、最後の版で決まったスキーマのテーブルにだけ付く（#12）",
			versions: [][]domain.TableParams{
				{invoices, keyedIn("archive", "orders", billing)},
				{invoices, keyedIn("archive", "orders", billing), keyed("orders", billing)},
				{invoices, keyed("orders", billing)},
			},
			records: []domain.RelationRecordParams{billingRecord},
			want: []string{
				"1.0.1:",
				"1.0.2: public: orders.billing_ref -> invoices.invoice_no confirmed missed " +
					"根拠:orders.billing_ref の根拠 since 1.0.2",
				"1.0.3: public: orders.billing_ref -> invoices.invoice_no confirmed missed " +
					"根拠:orders.billing_ref の根拠 since 1.0.2",
			},
		},
		{
			name: "パーティションの子が親から写した外部キーのある版では、除外の記録を使わない（#12）",
			versions: [][]domain.TableParams{
				partitioned(true),
				partitioned(false),
			},
			records: []domain.RelationRecordParams{record("orders_2025", "client_ref", "customers", "id", "excluded")},
			want: []string{
				"1.0.1: public: orders.client_ref -> customers.id confirmed missed fk_orders_client_ref since 1.0.1",
				"1.0.2: public: orders_2025.client_ref -> customers.id excluded " +
					"根拠:orders_2025.client_ref の根拠 since 1.0.1",
			},
		},
		{
			name: "パーティションの子が親から写した外部キーと同じ確認済みの記録は、子に記録だけの行を作らない（#12）",
			versions: [][]domain.TableParams{
				partitioned(true),
				partitioned(false),
			},
			records: []domain.RelationRecordParams{record("orders_2025", "client_ref", "customers", "id", "confirmed")},
			want: []string{
				"1.0.1: public: orders.client_ref -> customers.id confirmed missed fk_orders_client_ref since 1.0.1",
				"1.0.2: public: orders_2025.client_ref -> customers.id confirmed " +
					"根拠:orders_2025.client_ref の根拠 since 1.0.1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			params := make([]domain.SchemaParams, 0, len(tt.versions))
			for _, tables := range tt.versions {
				params = append(params, domain.SchemaParams{Tables: tables})
			}

			snapshots := mustSnapshots(t, params)
			relations := snapshots.Relations(
				snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres),
				mustRelationRecords(t, tt.records...),
			)

			got := make([]string, 0, len(relations))
			for i, rs := range relations {
				parts := []string{snapshots.All()[i].Version().String() + ":"}
				for _, r := range rs {
					parts = append(parts, r.Table().Namespace()+": "+describeRelation(r)+" since "+r.Since().String())
				}

				got = append(got, strings.Join(parts, " "))
			}

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("relations by version:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestCountRelations(t *testing.T) {
	t.Parallel()

	keyed := func(name string, columns ...domain.ColumnParams) domain.TableParams {
		p := diffTable(name, append([]domain.ColumnParams{col(1, "id", "bigint")}, columns...)...)
		p.Constraints = []domain.ConstraintParams{pk(name+"_pkey", "id")}

		return p
	}
	orders := keyed("orders", col(2, "customer_id", "bigint"), col(3, "billing_ref", "text"))
	orders.Constraints = append(orders.Constraints, fkTo("fk_orders_customer_id", "customer_id", "customers"))

	snapshots := mustSnapshots(t, []domain.SchemaParams{{Tables: []domain.TableParams{
		keyed("contacts", col(2, "customer_id", "bigint")),
		keyed("customers"),
		keyed("invoices", col(2, "invoice_no", "text")),
		keyed("items", col(2, "order_id", "bigint"), col(3, "invoice_id", "bigint")),
		orders,
	}}})
	records := mustRelationRecords(t,
		record("orders", "billing_ref", "invoices", "invoice_no", "confirmed"),
		record("items", "invoice_id", "invoices", "id", "excluded"),
	)

	relations := snapshots.Relations(snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres), records)
	counts := domain.CountRelations(relations[0])

	got := []int{counts.All(), counts.Confirmed(), counts.Inferred(), counts.Excluded()}
	if want := []int{5, 2, 2, 1}; !slices.Equal(got, want) {
		t.Errorf("counts (all, confirmed, inferred, excluded) = %v, want %v", got, want)
	}

	if empty := domain.CountRelations(nil); empty.All() != 0 {
		t.Errorf("counts of no relations = %d, want 0", empty.All())
	}
}

// record は、table.column が referenced.referencedColumn を指すと記録した関連の値。
func record(table, column, referenced, referencedColumn, state string) domain.RelationRecordParams {
	return domain.RelationRecordParams{
		Table: table, Column: column, ReferencedTable: referenced, ReferencedColumn: referencedColumn,
		State: state, Reason: table + "." + column + " の根拠",
	}
}

func mustRelationRecords(t *testing.T, ps ...domain.RelationRecordParams) domain.RelationRecords {
	t.Helper()

	records, err := domain.NewRelationRecords(ps)
	if err != nil {
		t.Fatalf("NewRelationRecords: %v", err)
	}

	return records
}

// inheritedChild は、schema に、contacts を継承する special_contacts（親から受け継いだ customer_id）を足す。
// withForeignKey なら、子が自分で customer_id に customers を指す外部キーを持つ（継承では外部キーは受け継がない）。
func inheritedChild(schema domain.SchemaParams, withForeignKey bool) domain.SchemaParams {
	child := diffTable("special_contacts", domain.ColumnParams{Number: 1, Name: "id", Type: "bigint", Inherited: true},
		domain.ColumnParams{Number: 2, Name: "customer_id", Type: "bigint", Inherited: true})
	child.Parents = []domain.TableNameParams{{Namespace: "public", Name: "contacts"}}
	child.ParentKind = domain.ParentKindInheritance

	if withForeignKey {
		child.Constraints = []domain.ConstraintParams{
			fkTo("fk_special_contacts_customer_id", "customer_id", "customers"),
		}
	}

	schema.Tables = append(schema.Tables, child)

	return schema
}

// partitioned は、customers と、パーティションの親 orders（client_ref）と子 orders_2025 を返す。
// withForeignKey なら、orders の client_ref に customers を指す外部キーを付け、子には親から写した外部キーを付ける。
func partitioned(withForeignKey bool) []domain.TableParams {
	keyed := func(name string, columns ...domain.ColumnParams) domain.TableParams {
		p := diffTable(name, append([]domain.ColumnParams{col(1, "id", "bigint")}, columns...)...)
		p.Constraints = []domain.ConstraintParams{pk(name+"_pkey", "id")}

		return p
	}
	orders := keyed("orders", col(2, "client_ref", "bigint"))
	part := diffTable("orders_2025", domain.ColumnParams{Number: 1, Name: "id", Type: "bigint", Inherited: true},
		domain.ColumnParams{Number: 2, Name: "client_ref", Type: "bigint", Inherited: true})
	part.Parents = []domain.TableNameParams{{Namespace: "public", Name: "orders"}}
	part.ParentKind = domain.ParentKindPartition

	if withForeignKey {
		fk := fkTo("fk_orders_client_ref", "client_ref", "customers")
		orders.Constraints = append(orders.Constraints, fk)
		fk.Inherited = true
		part.Constraints = []domain.ConstraintParams{fk}
	}

	return []domain.TableParams{keyed("customers"), orders, part}
}
