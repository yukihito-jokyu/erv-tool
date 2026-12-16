package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewDiffDiagram(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		before domain.SchemaParams
		after  domain.SchemaParams
		data   []domain.DataChangeParams
		// want は、図のテーブルを 1 行ずつ「<状態> <名前> <コメント>」と、その列・索引を字下げして書いたもの。
		want []string
	}{
		{
			name:   "V1_0_22：追加・変更・削除のテーブルと、それらが指すテーブル",
			before: diagramV21(),
			after:  diagramV22(),
			want: []string{
				"added public.invoices 請求書",
				"  PK id bigint",
				"  invoice_no text",
				"  FK customer_id bigint",
				"  IX+ ix_invoices_customer_id (customer_id)",
				"changed public.orders 注文 index_changed",
				"  PK id bigint",
				"  FK customer_id bigint",
				"  status text",
				"  changed amount integer -> bigint",
				"  added invoiced_at timestamp with time zone",
				"  IX+ ix_orders_invoiced_at (invoiced_at)",
				"dropped public.legacy_bills 旧請求(廃止)",
				"  PK id bigint",
				"  FK customer_id bigint",
				"  amount integer",
				"neighbor public.customers 取引先",
				"  PK id bigint",
				"  name text",
				"neighbor public.order_items 注文の明細",
				"  PK id bigint",
				"  FK order_id bigint",
			},
		},
		{
			name:   "変わったテーブルを指すテーブルも出す。どれとも関わらないテーブルは出さない",
			before: diagramV21(),
			after: func() domain.SchemaParams {
				p := diagramV21()
				p.Tables[3].Columns = append(p.Tables[3].Columns, col(9, "note", "text"))

				return p
			}(),
			want: []string{
				"changed public.orders 注文",
				"  PK id bigint",
				"  FK customer_id bigint",
				"  status text",
				"  amount integer",
				"  added note text",
				"neighbor public.customers 取引先",
				"  PK id bigint",
				"  name text",
				"neighbor public.order_items 注文の明細",
				"  PK id bigint",
				"  FK order_id bigint",
			},
		},
		{
			name:   "消した列は後ろに、名前を変えた列は変更にする",
			before: diagramV21(),
			after: func() domain.SchemaParams {
				p := diagramV21()
				p.Tables[3].Columns = []domain.ColumnParams{
					col(1, "id", "bigint"), col(2, "customer_id", "bigint"), col(3, "state", "text"),
				}

				return p
			}(),
			want: []string{
				"changed public.orders 注文",
				"  PK id bigint",
				"  FK customer_id bigint",
				"  changed state text",
				"  dropped amount integer",
				"neighbor public.customers 取引先",
				"  PK id bigint",
				"  name text",
				"neighbor public.order_items 注文の明細",
				"  PK id bigint",
				"  FK order_id bigint",
			},
		},
		{
			name:   "行を足しただけのテーブルはデータ投入、変えたテーブルはデータ更新",
			before: diagramV21(),
			after:  diagramV21(),
			data: []domain.DataChangeParams{
				{
					Kind:  domain.DataChangeInsert,
					Table: domain.TableNameParams{Namespace: "public", Name: "customers"},
					Rows:  2,
				},
				{
					Kind:  domain.DataChangeUpdate,
					Table: domain.TableNameParams{Namespace: "public", Name: "order_items"},
					Rows:  1,
				},
				{Kind: domain.DataChangeInsert, Rows: 1},
			},
			want: []string{
				"data:insert public.customers 取引先",
				"  PK id bigint",
				"  name text",
				"data:update public.order_items 注文の明細",
				"  PK id bigint",
				"  FK order_id bigint",
				"neighbor public.legacy_bills 旧請求(廃止)",
				"  PK id bigint",
				"  FK customer_id bigint",
				"  amount integer",
				"neighbor public.orders 注文",
				"  PK id bigint",
				"  FK customer_id bigint",
				"  status text",
				"  amount integer",
			},
		},
		{
			name:   "変更の無い版は空",
			before: diagramV21(),
			after:  diagramV21(),
			want:   nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before := mustSnapshot(t, "1.0.1", tt.before)
			after := mustSnapshot(t, "1.0.2", tt.after)

			snapshots, err := domain.NewSnapshots([]domain.Snapshot{before, after})
			if err != nil {
				t.Fatalf("NewSnapshots: %v", err)
			}

			diff := snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)[1]
			got := describeDiagram(
				domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, diagramData(t, tt.data), nil),
			)

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("diagram:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestDiagramTableChanges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		before, after domain.SchemaParams
		// want は、図のテーブルごとに「<テーブル>: <種類> <名前> (<前> -> <後>)」を、変更の順に書いたもの。前後が空なら括弧を省く。
		want []string
	}{
		{
			name:   "V1_0_22：テーブルごとの変更を持ち、関わるだけのテーブルは持たない",
			before: diagramV21(),
			after:  diagramV22(),
			want: []string{
				"public.invoices: table_added",
				"public.orders: column_type_changed amount (integer -> bigint)",
				"public.orders: column_added invoiced_at",
				"public.orders: index_added ix_orders_invoiced_at",
				"public.legacy_bills: table_dropped",
			},
		},
		{
			name:   "名前の変更は前後の名前を持つ",
			before: diagramV21(),
			after: func() domain.SchemaParams {
				p := diagramV21()
				p.Tables[3].Columns[2] = col(3, "state", "text")

				return p
			}(),
			want: []string{"public.orders: column_renamed state (status -> state)"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before := mustSnapshot(t, "1.0.1", tt.before)
			after := mustSnapshot(t, "1.0.2", tt.after)

			snapshots, err := domain.NewSnapshots([]domain.Snapshot{before, after})
			if err != nil {
				t.Fatalf("NewSnapshots: %v", err)
			}

			diff := snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)[1]

			got := describeChanges(
				domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, domain.DataChanges{}, nil),
			)

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("changes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestDiagramTableForeignKeys(t *testing.T) {
	t.Parallel()

	notNull := func(c domain.ColumnParams) domain.ColumnParams {
		c.NotNull = true

		return c
	}
	unique := func(name string, columns ...string) domain.ConstraintParams {
		return domain.ConstraintParams{
			Name: name, Kind: domain.ConstraintKindUnique, Columns: columns,
			Definition: "UNIQUE (" + strings.Join(columns, ", ") + ")",
		}
	}
	plain := []domain.ConstraintParams{pk("items_pkey", "id"), fkTo("fk_items_order", "order_id", "orders")}
	twoColumnFK := domain.ConstraintParams{
		Name: "fk_items_order", Kind: domain.ConstraintKindForeignKey, Columns: []string{"order_id", "line_no"},
		ReferencedNamespace: "public", ReferencedTable: "orders", ReferencedColumns: []string{"id", "line_no"},
		Definition: "FOREIGN KEY (order_id, line_no) REFERENCES orders(id, line_no)",
	}
	periodFK := twoColumnFK
	periodFK.Period = true
	periodFK.Definition = "FOREIGN KEY (order_id, PERIOD line_no) REFERENCES orders(id, PERIOD line_no)"

	tests := []struct {
		name        string
		columns     []domain.ColumnParams
		constraints []domain.ConstraintParams
		indexes     []domain.IndexParams
		// want は、items の外部キーごとの「<列> -> <指す先>: <指す側の多重度>/<指される側の多重度>」。
		want []string
	}{
		{
			name:        "NULL を許し一意でない列は、0 以上と 0 か 1",
			columns:     []domain.ColumnParams{col(1, "id", "bigint"), col(2, "order_id", "bigint")},
			constraints: plain,
			want:        []string{"order_id -> public.orders: many/zeroOrOne"},
		},
		{
			name:        "NOT NULL の列は、指される側が必ず 1",
			columns:     []domain.ColumnParams{col(1, "id", "bigint"), notNull(col(2, "order_id", "bigint"))},
			constraints: plain,
			want:        []string{"order_id -> public.orders: many/one"},
		},
		{
			name:    "UNIQUE の列は、指す側が 0 か 1",
			columns: []domain.ColumnParams{col(1, "id", "bigint"), notNull(col(2, "order_id", "bigint"))},
			constraints: []domain.ConstraintParams{
				pk("items_pkey", "id"), unique("uq_items_order", "order_id"),
				fkTo("fk_items_order", "order_id", "orders"),
			},
			want: []string{"order_id -> public.orders: zeroOrOne/one"},
		},
		{
			name:        "主キーの列は、指す側が 0 か 1",
			columns:     []domain.ColumnParams{notNull(col(1, "id", "bigint"))},
			constraints: []domain.ConstraintParams{pk("items_pkey", "id"), fkTo("fk_items_order", "id", "orders")},
			want:        []string{"id -> public.orders: zeroOrOne/one"},
		},
		{
			name:        "一意の索引の列は、指す側が 0 か 1",
			columns:     []domain.ColumnParams{col(1, "id", "bigint"), col(2, "order_id", "bigint")},
			constraints: plain,
			indexes: []domain.IndexParams{{
				Name: "ux_items_order", Unique: true, Keys: []domain.IndexKeyParams{{Column: "order_id"}},
				Definition: "CREATE UNIQUE INDEX ux_items_order ON public.items USING btree (order_id)",
			}},
			want: []string{"order_id -> public.orders: zeroOrOne/zeroOrOne"},
		},
		{
			name:        "一意の部分索引と、式を含む一意の索引では、一意と言えない",
			columns:     []domain.ColumnParams{col(1, "id", "bigint"), col(2, "order_id", "bigint")},
			constraints: plain,
			indexes: []domain.IndexParams{
				{
					Name: "ux_items_order_live", Unique: true, Partial: true,
					Keys:       []domain.IndexKeyParams{{Column: "order_id"}},
					Definition: "CREATE UNIQUE INDEX ux_items_order_live ON public.items (order_id) WHERE id > 0",
				},
				{
					Name: "ux_items_order_expr", Unique: true,
					Keys:       []domain.IndexKeyParams{{Column: "order_id"}, {Expression: "(id % 2)"}},
					Definition: "CREATE UNIQUE INDEX ux_items_order_expr ON public.items (order_id, (id % 2))",
				},
			},
			want: []string{"order_id -> public.orders: many/zeroOrOne"},
		},
		{
			name: "一意の列が外部キーの列より多いときは、一意と言えない",
			columns: []domain.ColumnParams{
				col(1, "id", "bigint"),
				col(2, "order_id", "bigint"),
				col(3, "kind", "text"),
			},
			constraints: []domain.ConstraintParams{
				pk("items_pkey", "id"), unique("uq_items_order_kind", "order_id", "kind"),
				fkTo("fk_items_order", "order_id", "orders"),
			},
			want: []string{"order_id -> public.orders: many/zeroOrOne"},
		},
		{
			name: "複数列の外部キーは、一部の列が一意なら一意、1 列でも NULL を許せば 0 か 1",
			columns: []domain.ColumnParams{
				notNull(col(1, "id", "bigint")), notNull(col(2, "order_id", "bigint")), col(3, "line_no", "integer"),
			},
			constraints: []domain.ConstraintParams{
				pk("items_pkey", "id"),
				unique("uq_items_order", "order_id"),
				twoColumnFK,
			},
			want: []string{"order_id,line_no -> public.orders: zeroOrOne/zeroOrOne"},
		},
		{
			name: "複数列の外部キーは、すべての列が NOT NULL なら必ず 1",
			columns: []domain.ColumnParams{
				notNull(col(1, "id", "bigint")), notNull(col(2, "order_id", "bigint")),
				notNull(col(3, "line_no", "integer")),
			},
			constraints: []domain.ConstraintParams{pk("items_pkey", "id"), twoColumnFK},
			want:        []string{"order_id,line_no -> public.orders: many/one"},
		},
		{
			name: "期間付きの外部キー（PERIOD）は、主キーの列で NOT NULL でも、両端とも 0 以上",
			columns: []domain.ColumnParams{
				notNull(col(1, "order_id", "int4range")), notNull(col(2, "line_no", "daterange")),
			},
			constraints: []domain.ConstraintParams{
				{
					Name: "items_pkey", Kind: domain.ConstraintKindPrimaryKey, Columns: []string{"order_id", "line_no"},
					Definition: "PRIMARY KEY (order_id, line_no WITHOUT OVERLAPS)",
				},
				periodFK,
			},
			want: []string{"order_id,line_no -> public.orders: many/many"},
		},
		{
			name:    "確かめられていない外部キー（NOT VALID・NOT ENFORCED）は、NOT NULL の列でも、指される側を 0 か 1",
			columns: []domain.ColumnParams{col(1, "id", "bigint"), notNull(col(2, "order_id", "bigint"))},
			constraints: []domain.ConstraintParams{
				pk("items_pkey", "id"),
				{
					Name: "fk_items_order", Kind: domain.ConstraintKindForeignKey, Columns: []string{"order_id"},
					ReferencedNamespace: "public", ReferencedTable: "orders", ReferencedColumns: []string{"id"},
					Unverified: true, Definition: "FOREIGN KEY (order_id) REFERENCES orders(id) NOT VALID",
				},
			},
			want: []string{"order_id -> public.orders: many/zeroOrOne"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := diffTable("items", tt.columns...)
			items.Constraints, items.Indexes = tt.constraints, tt.indexes
			got := describeForeignKeys(t, items)

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("foreign keys:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func describeForeignKeys(t *testing.T, items domain.TableParams) []string {
	t.Helper()

	orders := diffTable("orders", col(1, "id", "bigint"), col(2, "line_no", "integer"))
	orders.Constraints = []domain.ConstraintParams{pk("orders_pkey", "id")}
	before := domain.SchemaParams{Tables: []domain.TableParams{items, orders}}

	items.Columns = append(slices.Clone(items.Columns), col(len(items.Columns)+1, "note", "text"))
	after := domain.SchemaParams{Tables: []domain.TableParams{items, orders}}

	b, a := mustSnapshot(t, "1.0.1", before), mustSnapshot(t, "1.0.2", after)

	snapshots, err := domain.NewSnapshots([]domain.Snapshot{b, a})
	if err != nil {
		t.Fatalf("NewSnapshots: %v", err)
	}

	diff := snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)[1]

	var out []string

	for _, tbl := range domain.NewDiffDiagram(b.Schema(), a.Schema(), diff, domain.DataChanges{}, nil).Tables() {
		if tbl.Table().Name().Name() != "items" {
			continue
		}

		for _, fk := range tbl.ForeignKeys() {
			c := fk.Constraint()
			out = append(out, fmt.Sprintf("%s -> %s: %s/%s", strings.Join(c.Columns(), ","),
				c.ReferencedTable(), fk.Referencing(), fk.Referenced()))
		}
	}

	return out
}

func describeDiagram(d domain.DiffDiagram) []string {
	var out []string

	for _, tbl := range d.Tables() {
		out = append(out, describeTable(tbl))

		for _, c := range tbl.Columns() {
			out = append(out, "  "+describeColumn(c))
		}

		for _, ix := range tbl.AddedIndexes() {
			keys := make([]string, 0, len(ix.Keys()))
			for _, k := range ix.Keys() {
				keys = append(keys, k.Column()+k.Expression())
			}

			out = append(out, fmt.Sprintf("  IX+ %s (%s)", ix.Name(), strings.Join(keys, ", ")))
		}
	}

	return out
}

func describeChanges(d domain.DiffDiagram) []string {
	var out []string

	for _, tbl := range d.Tables() {
		for _, c := range tbl.Changes() {
			line := strings.TrimSpace(fmt.Sprintf("%s: %s %s", tbl.Table().Name(), c.Kind(), c.Name()))
			if c.Before()+c.After() != "" {
				line += fmt.Sprintf(" (%s -> %s)", c.Before(), c.After())
			}

			out = append(out, line)
		}
	}

	return out
}

func describeTable(tbl domain.DiagramTable) string {
	status := string(tbl.Status())
	if tbl.Status() == domain.DiagramTableData {
		status += ":" + string(tbl.Data())
	}

	line := fmt.Sprintf("%s %s %s", status, tbl.Table().Name(), tbl.Table().Comment())
	if tbl.IndexChanged() {
		line += " index_changed"
	}

	return line
}

func describeColumn(c domain.DiagramColumn) string {
	var parts []string

	switch {
	case c.PrimaryKey():
		parts = append(parts, "PK")
	case c.ForeignKey():
		parts = append(parts, "FK")
	}

	if c.Change() != domain.DiagramColumnUnchanged {
		parts = append(parts, string(c.Change()))
	}

	typ := c.Column().Type()
	if before, ok := c.TypeBefore(); ok {
		typ = before + " -> " + typ
	}

	return strings.Join(append(parts, c.Column().Name(), typ), " ")
}

func diagramData(t *testing.T, ps []domain.DataChangeParams) domain.DataChanges {
	t.Helper()

	items := make([]domain.DataChange, 0, len(ps))

	for _, p := range ps {
		c, err := domain.NewDataChange(p)
		if err != nil {
			t.Fatalf("NewDataChange: %v", err)
		}

		items = append(items, c)
	}

	changes, err := domain.NewDataChanges(items)
	if err != nil {
		t.Fatalf("NewDataChanges: %v", err)
	}

	return changes
}

func fkTo(name, column, table string) domain.ConstraintParams {
	return domain.ConstraintParams{
		Name: name, Kind: domain.ConstraintKindForeignKey, Columns: []string{column},
		ReferencedNamespace: "public", ReferencedTable: table, ReferencedColumns: []string{"id"},
		Definition: "FOREIGN KEY (" + column + ") REFERENCES " + table + "(id)",
	}
}

// diagramV21 は、examples の V1_0_21 を流した後を縮めたもの。order_items は orders を、orders と legacy_bills は
// customers を指す。tenants はどれとも関わらない。
func diagramV21() domain.SchemaParams {
	customers := diffTable("customers", col(1, "id", "bigint"), col(2, "name", "text"))
	customers.Comment = "取引先"
	customers.Constraints = []domain.ConstraintParams{pk("customers_pkey", "id")}

	orders := diffTable("orders",
		col(1, "id", "bigint"), col(2, "customer_id", "bigint"), col(3, "status", "text"), col(4, "amount", "integer"))
	orders.Comment = "注文"
	orders.Constraints = []domain.ConstraintParams{
		pk("orders_pkey", "id"), fkTo("fk_orders_customer_id", "customer_id", "customers"),
	}

	items := diffTable("order_items", col(1, "id", "bigint"), col(2, "order_id", "bigint"))
	items.Comment = "注文の明細"
	items.Constraints = []domain.ConstraintParams{
		pk("order_items_pkey", "id"),
		fkTo("fk_order_items_order_id", "order_id", "orders"),
	}

	legacy := diffTable(
		"legacy_bills",
		col(1, "id", "bigint"),
		col(2, "customer_id", "bigint"),
		col(3, "amount", "integer"),
	)
	legacy.Comment = "旧請求(廃止)"
	legacy.Constraints = []domain.ConstraintParams{
		pk("legacy_bills_pkey", "id"), fkTo("fk_legacy_bills_customer_id", "customer_id", "customers"),
	}

	tenants := diffTable("tenants", col(1, "id", "bigint"))
	tenants.Constraints = []domain.ConstraintParams{pk("tenants_pkey", "id")}

	return domain.SchemaParams{Tables: []domain.TableParams{customers, legacy, items, orders, tenants}}
}

// diagramV22 は、diagramV21 に examples の V1_0_22 を流した後を縮めたもの。
func diagramV22() domain.SchemaParams {
	p := diagramV21()
	customers, items, orders, tenants := p.Tables[0], p.Tables[2], p.Tables[3], p.Tables[4]

	orders.Columns = []domain.ColumnParams{
		col(1, "id", "bigint"), col(2, "customer_id", "bigint"), col(3, "status", "text"),
		col(4, "amount", "bigint"), col(9, "invoiced_at", "timestamp with time zone"),
	}
	orders.Indexes = []domain.IndexParams{{
		Name: "ix_orders_invoiced_at", Keys: []domain.IndexKeyParams{{Column: "invoiced_at"}},
		Definition: "CREATE INDEX ix_orders_invoiced_at ON public.orders USING btree (invoiced_at)",
	}}

	invoices := diffTable("invoices",
		col(1, "id", "bigint"), col(2, "invoice_no", "text"), col(3, "customer_id", "bigint"))
	invoices.Comment = "請求書"
	invoices.Constraints = []domain.ConstraintParams{
		pk("pk_invoices", "id"), fkTo("fk_invoices_customer_id", "customer_id", "customers"),
	}
	invoices.Indexes = []domain.IndexParams{{
		Name: "ix_invoices_customer_id", Keys: []domain.IndexKeyParams{{Column: "customer_id"}},
		Definition: "CREATE INDEX ix_invoices_customer_id ON public.invoices USING btree (customer_id)",
	}}

	return domain.SchemaParams{Tables: []domain.TableParams{customers, invoices, items, orders, tenants}}
}
