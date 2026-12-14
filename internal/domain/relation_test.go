package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestSnapshotsRelationsRules(t *testing.T) {
	t.Parallel()

	keyed := func(name, typ string, columns ...domain.ColumnParams) domain.TableParams {
		p := diffTable(name, append([]domain.ColumnParams{col(1, "id", typ)}, columns...)...)
		p.Constraints = []domain.ConstraintParams{pk(name+"_pkey", "id")}

		return p
	}
	tables := func(ts ...domain.TableParams) domain.SchemaParams {
		return domain.SchemaParams{Tables: ts}
	}
	fkWith := func(table domain.TableParams, fks ...domain.ConstraintParams) domain.TableParams {
		table.Constraints = append(table.Constraints, fks...)

		return table
	}

	tests := []struct {
		name   string
		schema domain.SchemaParams
		want   []string
	}{
		{
			name: "複数形：order_id から orders、category_id から categories、box_id から boxes",
			schema: tables(
				keyed("orders", "bigint"), keyed("categories", "bigint"), keyed("boxes", "bigint"),
				keyed("items", "bigint",
					col(2, "order_id", "bigint"), col(3, "category_id", "bigint"), col(4, "box_id", "bigint")),
			),
			want: []string{
				"items.order_id -> orders.id inferred plural 列名 order_id から orders を指すと推定",
				"items.category_id -> categories.id inferred plural 列名 category_id から categories を指すと推定",
				"items.box_id -> boxes.id inferred plural 列名 box_id から boxes を指すと推定",
			},
		},
		{
			name:   "同じ名前：user_id から user",
			schema: tables(keyed("user", "integer"), keyed("posts", "integer", col(2, "user_id", "integer"))),
			want:   []string{"posts.user_id -> user.id inferred table_name 列名 user_id から user を指すと推定"},
		},
		{
			name: "接頭辞：billing_customer_id から customers、parent_category_id から自分の categories",
			schema: tables(
				keyed("customers", "bigint"),
				keyed("categories", "bigint", col(2, "parent_category_id", "bigint")),
				keyed("orders", "bigint", col(2, "billing_customer_id", "bigint")),
			),
			want: []string{
				"categories.parent_category_id -> categories.id inferred role_prefix " +
					"列名 parent_category_id の category から categories を指すと推定",
				"orders.billing_customer_id -> customers.id inferred role_prefix " +
					"列名 billing_customer_id の customer から customers を指すと推定",
			},
		},
		{
			name:   "自分を指す列：parent_id は parent のテーブルが無ければ自分のテーブル",
			schema: tables(keyed("categories", "bigint", col(2, "parent_id", "bigint"))),
			want: []string{
				"categories.parent_id -> categories.id inferred parent 列名 parent_id から自分のテーブル categories を指すと推定",
			},
		},
		{
			name: "自分を指す列：parents のテーブルがあればそちら",
			schema: tables(
				keyed("parents", "bigint"), keyed("students", "bigint", col(2, "parent_id", "bigint")),
			),
			want: []string{"students.parent_id -> parents.id inferred plural 列名 parent_id から parents を指すと推定"},
		},
		{
			name: "外部キーがあり、推定と同じ先なら、確認済み・一致",
			schema: tables(
				keyed("customers", "bigint"),
				fkWith(keyed("orders", "bigint", col(2, "customer_id", "bigint")),
					fkTo("fk_orders_customer_id", "customer_id", "customers")),
			),
			want: []string{
				"orders.customer_id -> customers.id confirmed agreed fk_orders_customer_id plural " +
					"列名 customer_id から customers を指すと推定",
			},
		},
		{
			name: "列名から推定できない外部キーは、確認済み・漏れ",
			schema: func() domain.SchemaParams {
				invoices := keyed("invoices", "bigint", col(2, "invoice_no", "text"))
				invoices.Constraints = append(invoices.Constraints, domain.ConstraintParams{
					Name: "uq_invoices_invoice_no", Kind: domain.ConstraintKindUnique, Columns: []string{"invoice_no"},
					Definition: "UNIQUE (invoice_no)",
				})
				orders := keyed("orders", "bigint", col(2, "billing_ref", "text"))
				orders.Constraints = append(orders.Constraints, domain.ConstraintParams{
					Name:                "fk_orders_billing_ref",
					Kind:                domain.ConstraintKindForeignKey,
					Columns:             []string{"billing_ref"},
					ReferencedNamespace: "public",
					ReferencedTable:     "invoices",
					ReferencedColumns:   []string{"invoice_no"},
					Definition:          "FOREIGN KEY (billing_ref) REFERENCES invoices(invoice_no)",
				})

				return tables(invoices, orders)
			}(),
			want: []string{"orders.billing_ref -> invoices.invoice_no confirmed missed fk_orders_billing_ref"},
		},
		{
			name: "外部キーが推定と別の先を指せば、確認済み・漏れで、推定は出さない",
			schema: tables(
				keyed("customers", "bigint"), keyed("old_customers", "bigint"),
				fkWith(keyed("orders", "bigint", col(2, "customer_id", "bigint")),
					fkTo("fk_orders_customer_id", "customer_id", "old_customers")),
			),
			want: []string{"orders.customer_id -> old_customers.id confirmed missed fk_orders_customer_id"},
		},
		{
			name: "指す先のテーブルが無い列は推定しない（audit_logs.target_id）",
			schema: tables(
				keyed("audit_logs", "bigint", col(2, "target_id", "bigint")),
			),
		},
		{
			name: "x_type と並ぶ x_id は、種類ごとに別のテーブルを指すので推定しない",
			schema: tables(
				keyed("targets", "bigint"),
				keyed("audit_logs", "bigint", col(2, "target_type", "text"), col(3, "target_id", "bigint")),
			),
		},
		{
			name: "型が違えば推定しない（integer から bigint）",
			schema: tables(
				keyed("orders", "bigint"), keyed("items", "bigint", col(2, "order_id", "integer")),
			),
		},
		{
			name: "合うテーブルが 2 つあれば推定しない（category と categories）",
			schema: tables(
				keyed("category", "bigint"), keyed("categories", "bigint"),
				keyed("products", "bigint", col(2, "category_id", "bigint")),
			),
		},
		{
			name: "合うテーブルの型が違っても、短い語幹の別のテーブルに移らない",
			schema: tables(
				keyed("customers", "bigint"), keyed("billing_customers", "uuid"),
				keyed("orders", "bigint", col(2, "billing_customer_id", "bigint")),
			),
		},
		{
			name: "主キーが 2 列のテーブルは指さない",
			schema: func() domain.SchemaParams {
				orders := diffTable("orders", col(1, "id", "bigint"), col(2, "tenant", "bigint"))
				orders.Constraints = []domain.ConstraintParams{{
					Name: "orders_pkey", Kind: domain.ConstraintKindPrimaryKey, Columns: []string{"tenant", "id"},
					Definition: "PRIMARY KEY (tenant, id)",
				}}

				return tables(orders, keyed("items", "bigint", col(2, "order_id", "bigint")))
			}(),
		},
		{
			name: "主キーが無ければ、1 列の UNIQUE の索引を指す。部分索引は数えない",
			schema: func() domain.SchemaParams {
				orders := diffTable("orders", col(1, "id", "bigint"), col(2, "code", "text"))
				orders.Indexes = []domain.IndexParams{
					{
						Name:       "uq_orders_id",
						Unique:     true,
						Keys:       []domain.IndexKeyParams{{Column: "id"}},
						Definition: "u1",
					},
					{
						Name: "uq_orders_code", Unique: true, Partial: true,
						Keys: []domain.IndexKeyParams{{Column: "code"}}, Definition: "u2",
					},
				}

				return tables(orders, keyed("items", "bigint", col(2, "order_id", "bigint")))
			}(),
			want: []string{"items.order_id -> orders.id inferred plural 列名 order_id から orders を指すと推定"},
		},
		{
			name: "主キーが <単数>_id のテーブル：自分の主キーは自分を指さず、ほかの列からは指す",
			schema: func() domain.SchemaParams {
				users := diffTable("users", col(1, "user_id", "bigint"))
				users.Constraints = []domain.ConstraintParams{pk("users_pkey", "user_id")}
				posts := diffTable("posts", col(1, "post_id", "bigint"), col(2, "user_id", "bigint"))
				posts.Constraints = []domain.ConstraintParams{pk("posts_pkey", "post_id")}

				return tables(posts, users)
			}(),
			want: []string{"posts.user_id -> users.user_id inferred plural 列名 user_id から users を指すと推定"},
		},
		{
			name: "ビュー、パーティションの子、受け継いだ列、別のスキーマのテーブルは、推定の元にも先にもしない",
			schema: func() domain.SchemaParams {
				orders := keyed("orders", "bigint")
				ordersView := view("order_view", "SELECT 1", col(1, "order_id", "bigint"))
				part := keyed("items_2026", "bigint", col(2, "order_id", "bigint"))
				part.Parents = []domain.TableNameParams{{Namespace: "public", Name: "items"}}
				part.ParentKind = domain.ParentKindPartition
				items := keyed("items", "bigint")
				child := keyed("child_items", "bigint", domain.ColumnParams{
					Number: 2, Name: "order_id", Type: "bigint", Inherited: true,
				})
				child.Parents = []domain.TableNameParams{{Namespace: "public", Name: "orders"}}
				child.ParentKind = domain.ParentKindInheritance
				other := keyed("lines", "bigint", col(2, "invoice_id", "bigint"))
				invoices := keyed("invoices", "bigint")
				invoices.Namespace = "billing"
				invoices.Constraints = []domain.ConstraintParams{pk("invoices_pkey", "id")}

				return tables(child, invoices, items, part, other, ordersView, orders)
			}(),
		},
		{
			name: "MySQL：大文字の名前と camelCase の列、bigint unsigned",
			schema: func() domain.SchemaParams {
				customers := diffTable("Customers", col(1, "id", "bigint unsigned"))
				customers.Namespace = ""
				customers.Constraints = []domain.ConstraintParams{pk("PRIMARY", "id")}
				items := diffTable(
					"OrderItem",
					col(1, "id", "bigint unsigned"),
					col(2, "customerId", "bigint unsigned"),
				)
				items.Namespace = ""
				items.Constraints = []domain.ConstraintParams{pk("PRIMARY", "id")}

				return tables(customers, items)
			}(),
			want: []string{
				"OrderItem.customerId -> Customers.id inferred plural 列名 customerId から Customers を指すと推定",
			},
		},
		{
			name: "ピリオドを含む引用符つきの名前は、別のスキーマのテーブルを指さない",
			schema: func() domain.SchemaParams {
				orders := keyed("orders", "bigint")
				orders.Namespace = "public.sales"

				return tables(orders, keyed("items", "bigint", col(2, "sales.order_id", "bigint")))
			}(),
		},
		{
			name: "型の中の文字列が大文字と小文字で違えば推定しない（MySQL の enum、PostgreSQL の引用符つきの型）",
			schema: func() domain.SchemaParams {
				orders := keyed("orders", "enum('OPEN')")
				orders.Namespace = ""
				items := keyed("items", "bigint", col(2, "order_id", "enum('open')"))
				items.Namespace = ""

				return tables(orders, items,
					keyed("tickets", `"Status"`), keyed("lines", "bigint", col(2, "ticket_id", `"STATUS"`)))
			}(),
		},
		{
			name: "_id か Id の後に「_」が続く列は推定しない（order_id_、orderId_）",
			schema: tables(
				keyed("orders", "bigint"),
				keyed("items", "bigint", col(2, "order_id_", "bigint"), col(3, "orderId_", "bigint")),
			),
		},
		{
			name: "パーティションの子にだけ付けた外部キーは確認済みで出し、推定と比べず、子からは推定しない",
			schema: func() domain.SchemaParams {
				items := keyed("items", "bigint", col(2, "order_id", "bigint"))
				part := keyed("items_2026", "bigint", domain.ColumnParams{
					Number: 2, Name: "order_id", Type: "bigint", Inherited: true,
				})
				part.Parents = []domain.TableNameParams{{Namespace: "public", Name: "items"}}
				part.ParentKind = domain.ParentKindPartition
				part.Constraints = append(part.Constraints, fkTo("fk_child_order", "order_id", "orders"))

				return tables(keyed("orders", "bigint"), items, part)
			}(),
			want: []string{
				"items.order_id -> orders.id inferred plural 列名 order_id から orders を指すと推定",
				"items_2026.order_id -> orders.id confirmed fk_child_order",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			snapshots := mustSnapshots(t, []domain.SchemaParams{tt.schema})
			relations := snapshots.Relations(
				snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres),
				domain.RelationRecords{},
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

func TestSnapshotsRelationsSince(t *testing.T) {
	t.Parallel()

	customers := diffTable("customers", col(1, "id", "bigint"))
	customers.Constraints = []domain.ConstraintParams{pk("customers_pkey", "id")}
	orders := func(columns ...domain.ColumnParams) domain.TableParams {
		p := diffTable("orders", append([]domain.ColumnParams{col(1, "id", "bigint")}, columns...)...)
		p.Constraints = []domain.ConstraintParams{pk("orders_pkey", "id")}

		return p
	}
	renamed := func(name string) domain.TableParams {
		p := orders(col(2, "customer_id", "bigint"))
		p.Name = name
		p.Constraints = []domain.ConstraintParams{pk(name+"_pkey", "id")}

		return p
	}
	// withID は、内部の番号（PostgreSQL の oid）が id の、customer_id を持つテーブル name。
	withID := func(id uint32, name string) domain.TableParams {
		p := renamed(name)
		p.ID = id

		return p
	}
	items := func(columns ...domain.ColumnParams) domain.TableParams {
		p := orders(columns...)
		p.ID, p.Name = 10, "items"
		p.Constraints = []domain.ConstraintParams{pk("items_pkey", "id")}

		return p
	}
	// child は、items の子 items_2026 で、column を受け継ぎ、外部キーで customers を指す。kind が空なら親から外した子。
	child := func(kind domain.ParentKind, column domain.ColumnParams) domain.TableParams {
		column.Inherited = kind != ""
		id := domain.ColumnParams{Number: 1, Name: "id", Type: "bigint", Inherited: kind != ""}
		p := diffTable("items_2026", id, column)
		p.ID = 20
		p.Constraints = []domain.ConstraintParams{fkTo("fk_items_2026_customer", column.Name, "customers")}

		if kind != "" {
			p.Parents = []domain.TableNameParams{{Namespace: "public", Name: "items"}}
			p.ParentKind = kind
		}

		return p
	}
	schema := func(ts ...domain.TableParams) domain.SchemaParams { return domain.SchemaParams{Tables: ts} }
	// family は、customers と、列 column を持つ items と、その子 items_2026 のスキーマ。
	family := func(kind domain.ParentKind, column domain.ColumnParams) domain.SchemaParams {
		return schema(customers, items(column), child(kind, column))
	}
	cust := col(2, "cust", "bigint")
	customerID := col(2, "customer_id", "bigint")
	renumbered := col(3, "customer_id", "bigint")

	tests := []struct {
		name    string
		schemas []domain.SchemaParams
		dialect domain.Dialect
		renames map[int][]domain.ColumnRename
		want    []string
	}{
		{
			name: "列を足した版。後の版でも変わらない",
			schemas: []domain.SchemaParams{
				schema(customers, orders()),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
				schema(customers, orders(col(2, "customer_id", "bigint"), col(3, "note", "text"))),
			},
			want: []string{"orders.customer_id 1.0.2"},
		},
		{
			name: "足したテーブルの列は、テーブルを足した版",
			schemas: []domain.SchemaParams{
				schema(customers),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
			},
			want: []string{"orders.customer_id 1.0.2"},
		},
		{
			name: "指す先のテーブルが後からできても、列を足した版",
			schemas: []domain.SchemaParams{
				schema(orders(col(2, "customer_id", "bigint"))),
				schema(orders(col(2, "customer_id", "bigint"))),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
			},
			want: []string{"orders.customer_id 1.0.1"},
		},
		{
			name: "PostgreSQL で名前を変えた列は、前の名前の列を足した版",
			schemas: []domain.SchemaParams{
				schema(customers, orders(col(2, "cust", "bigint"))),
				schema(customers, orders(col(2, "cust", "bigint"))),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
			},
			want: []string{"orders.customer_id 1.0.1"},
		},
		{
			name: "MySQL で名前を変えた列は、版の SQL の名前の変更で追い、前の名前の列を足した版",
			schemas: []domain.SchemaParams{
				schema(customers, orders(col(2, "cust", "bigint"))),
				schema(customers, orders(col(2, "cust", "bigint"))),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
			},
			dialect: domain.DialectMySQL,
			renames: map[int][]domain.ColumnRename{2: {domain.NewColumnRename("orders", "cust", "customer_id")}},
			want:    []string{"orders.customer_id 1.0.1"},
		},
		{
			name: "型を変えた列は、足した版のまま",
			schemas: []domain.SchemaParams{
				schema(customers, orders(col(2, "customer_id", "integer"))),
				schema(customers, orders(col(2, "customer_id", "integer"))),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
			},
			want: []string{"orders.customer_id 1.0.1"},
		},
		{
			name: "消して足し直した列は、足し直した版",
			schemas: []domain.SchemaParams{
				schema(customers, orders(col(2, "customer_id", "bigint"))),
				schema(customers, orders()),
				schema(customers, orders(col(3, "customer_id", "bigint"))),
			},
			want: []string{"orders.customer_id 1.0.3"},
		},
		{
			name: "同じ版で消して足し直した列は、その版",
			schemas: []domain.SchemaParams{
				schema(customers, orders(col(2, "customer_id", "bigint"))),
				schema(customers, orders(col(2, "customer_id", "bigint"))),
				schema(customers, orders(col(3, "customer_id", "bigint"))),
			},
			want: []string{"orders.customer_id 1.0.3"},
		},
		{
			name: "名前を変えたテーブルは、差分で削除と追加になるので、名前を変えた版",
			schemas: []domain.SchemaParams{
				schema(customers, renamed("orders")),
				schema(customers, renamed("orders")),
				schema(customers, renamed("purchases")),
			},
			want: []string{"purchases.customer_id 1.0.3"},
		},
		{
			name: "PostgreSQL で同じ版に消して作り直したテーブル（内部の番号が変わる）の列は、作り直した版",
			schemas: []domain.SchemaParams{
				schema(customers, withID(1, "orders")),
				schema(customers, withID(1, "orders")),
				schema(customers, withID(2, "orders")),
			},
			want: []string{"orders.customer_id 1.0.3"},
		},
		{
			name: "PostgreSQL で同じ版に名前を変え、前の名前で作ったテーブルの列は、作った版",
			schemas: []domain.SchemaParams{
				schema(customers, withID(1, "orders")),
				schema(customers, withID(1, "orders")),
				schema(customers, withID(1, "old_orders"), withID(2, "orders")),
			},
			want: []string{"old_orders.customer_id 1.0.3", "orders.customer_id 1.0.3"},
		},
		{
			name: "MySQL のテーブルは内部の番号が 0 なので、同じ名前のテーブルの列の版を引き継ぐ",
			schemas: []domain.SchemaParams{
				schema(customers, withID(0, "orders")),
				schema(customers, withID(0, "orders")),
				schema(customers, withID(0, "orders")),
			},
			dialect: domain.DialectMySQL,
			want:    []string{"orders.customer_id 1.0.1"},
		},
		{
			name: "パーティションの子の列は、親で名前を変えても、前の名前の列を足した版",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindPartition, cust),
				family(domain.ParentKindPartition, cust),
				family(domain.ParentKindPartition, customerID),
			},
			want: []string{"items.customer_id 1.0.1", "items_2026.customer_id 1.0.1"},
		},
		{
			name: "パーティションの子の列は、親で同じ版に消して足し直すと、その版",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindPartition, customerID),
				family(domain.ParentKindPartition, customerID),
				family(domain.ParentKindPartition, renumbered),
			},
			want: []string{"items.customer_id 1.0.3", "items_2026.customer_id 1.0.3"},
		},
		{
			name: "継承の子の列は、親で名前を変えても、前の名前の列を足した版",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindInheritance, cust),
				family(domain.ParentKindInheritance, cust),
				family(domain.ParentKindInheritance, customerID),
			},
			want: []string{"items.customer_id 1.0.1", "items_2026.customer_id 1.0.1"},
		},
		{
			name: "継承の子の列は、親で同じ版に消して足し直すと、その版",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindInheritance, customerID),
				family(domain.ParentKindInheritance, customerID),
				family(domain.ParentKindInheritance, renumbered),
			},
			want: []string{"items.customer_id 1.0.3", "items_2026.customer_id 1.0.3"},
		},
		{
			name: "同じ版で親で名前を変えてから外した子の列は、前の名前の列を足した版",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindPartition, cust),
				family(domain.ParentKindPartition, cust),
				family("", customerID),
			},
			want: []string{"items.customer_id 1.0.1", "items_2026.customer_id 1.0.1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dialect := tt.dialect
			if dialect == "" {
				dialect = domain.DialectPostgres
			}

			snapshots := renamedSnapshots(t, dialect, tt.schemas, tt.renames)
			relations := snapshots.Relations(
				snapshots.Diffs(domain.MigrationFormatFlyway, dialect),
				domain.RelationRecords{},
			)
			last := relations[len(relations)-1]

			got := make([]string, 0, len(last))
			for _, r := range last {
				got = append(got, r.Table().Name()+"."+strings.Join(r.Columns(), ",")+" "+r.Since().String())
			}

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("since:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestNewestRelationsFirst(t *testing.T) {
	t.Parallel()

	customers := diffTable("customers", col(1, "id", "bigint"))
	customers.Constraints = []domain.ConstraintParams{pk("customers_pkey", "id")}
	table := func(name string, columns ...domain.ColumnParams) domain.TableParams {
		return diffTable(name, append([]domain.ColumnParams{col(1, "id", "bigint")}, columns...)...)
	}
	customerID := col(2, "customer_id", "bigint")
	schema := func(ts ...domain.TableParams) domain.SchemaParams {
		return domain.SchemaParams{Tables: append([]domain.TableParams{customers}, ts...)}
	}

	tests := []struct {
		name     string
		versions []string
		schemas  []domain.SchemaParams
		want     []string
	}{
		{
			name:     "列を足した版の新しい順。版は文字の順でなく版の順で比べ、同じ版の中は元の並び",
			versions: []string{"1.0.9", "1.0.10"},
			schemas: []domain.SchemaParams{
				schema(table("contacts", customerID), table("items", customerID), table("orders")),
				schema(table("contacts", customerID), table("items", customerID), table("orders", customerID)),
			},
			want: []string{"orders 1.0.10", "contacts 1.0.9", "items 1.0.9"},
		},
		{
			name:     "関連が無ければ空",
			versions: []string{"1"},
			schemas:  []domain.SchemaParams{schema()},
			want:     []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := make([]domain.Snapshot, 0, len(tt.schemas))
			for i, p := range tt.schemas {
				items = append(items, mustSnapshot(t, tt.versions[i], p))
			}

			snapshots, err := domain.NewSnapshots(items)
			if err != nil {
				t.Fatalf("NewSnapshots: %v", err)
			}

			all := snapshots.Relations(snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres),
				domain.RelationRecords{})
			got := []string{}

			for _, r := range domain.NewestRelationsFirst(all[len(all)-1]) {
				got = append(got, r.Table().Name()+" "+r.Since().String())
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("relations = %v, want %v", got, tt.want)
			}
		})
	}
}

// renamedSnapshots は、schemas を 1.0.1 からの版のスナップショットにし、renames の版に SQL の列の名前の変更を添える。
// MySQL では、テーブルのスキーマを空にする（MySQL のスキーマの読み手と同じ）。
func renamedSnapshots(
	t *testing.T, dialect domain.Dialect, schemas []domain.SchemaParams, renames map[int][]domain.ColumnRename,
) domain.Snapshots {
	t.Helper()

	items := make([]domain.Snapshot, 0, len(schemas))

	for i, p := range schemas {
		if dialect == domain.DialectMySQL {
			p.Tables = slices.Clone(p.Tables)
			for j := range p.Tables {
				p.Tables[j].Namespace = ""
			}
		}

		s := mustSnapshot(t, fmt.Sprintf("1.0.%d", i+1), p)

		s, err := domain.NewSnapshotWithColumnRenames(s.Version(), s.Schema(), renames[i])
		if err != nil {
			t.Fatalf("NewSnapshotWithColumnRenames: %v", err)
		}

		items = append(items, s)
	}

	snapshots, err := domain.NewSnapshots(items)
	if err != nil {
		t.Fatalf("NewSnapshots: %v", err)
	}

	return snapshots
}

// describeRelation は、関連を「<表>.<列> -> <表>.<列> <状態> [<比較>] [<制約>] [<規則> <理由>] [根拠:<根拠>]」の 1 行にする。
func describeRelation(r domain.Relation) string {
	parts := []string{
		r.Table().Name() + "." + strings.Join(r.Columns(), ","),
		"->",
		r.ReferencedTable().Name() + "." + strings.Join(r.ReferencedColumns(), ","),
		string(r.State()),
	}

	for _, s := range []string{string(r.Comparison()), r.Constraint(), string(r.Rule()), r.Reason()} {
		if s != "" {
			parts = append(parts, s)
		}
	}

	if e := r.Evidence(); e != "" {
		parts = append(parts, "根拠:"+e)
	}

	return strings.Join(parts, " ")
}
