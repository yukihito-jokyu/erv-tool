package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestUnchangedTables(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		before, after domain.SchemaParams
		want          []string
	}{
		{
			name:   "V1_0_22：差分のみに出ないテーブルだけを、変わっていないテーブルにする",
			before: diagramV21(),
			after:  diagramV22(),
			want:   []string{"unchanged public.tenants ", "  PK id bigint"},
		},
		{
			name:   "変更の無い版は全部のテーブル",
			before: diagramV21(),
			after:  diagramV21(),
			want: []string{
				"unchanged public.customers 取引先", "  PK id bigint", "  name text",
				"unchanged public.legacy_bills 旧請求(廃止)",
				"  PK id bigint", "  FK customer_id bigint", "  amount integer",
				"unchanged public.order_items 注文の明細", "  PK id bigint", "  FK order_id bigint",
				"unchanged public.orders 注文",
				"  PK id bigint", "  FK customer_id bigint", "  status text", "  amount integer",
				"unchanged public.tenants ", "  PK id bigint",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before, after, diff := diagramPair(t, tt.before, tt.after)
			shown := domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, domain.DataChanges{}, nil)

			var got []string

			for _, tbl := range domain.UnchangedTables(after.Schema(), shown) {
				got = append(got, describeTable(tbl))
				for _, c := range tbl.Columns() {
					got = append(got, "  "+describeColumn(c))
				}
			}

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("tables:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestDiagramTableRowCount(t *testing.T) {
	t.Parallel()

	v21, v22, diff := diagramPair(t, diagramV21(), diagramV22())
	changed := domain.NewDiffDiagram(v21.Schema(), v22.Schema(), diff, domain.DataChanges{}, nil).Tables()
	_, same, sameDiff := diagramPair(t, diagramV22(), diagramV22())
	unchanged := domain.UnchangedTables(same.Schema(), domain.NewDiffDiagram(v22.Schema(), same.Schema(), sameDiff,
		domain.DataChanges{}, nil))

	tables := map[string]domain.DiagramTable{}
	for _, tbl := range append(changed, unchanged...) {
		tables[string(tbl.Status())+" "+tbl.Table().Name().Name()] = tbl
	}

	tests := []struct {
		table     string
		inKeys    []string
		keys, all int
	}{
		// 足したテーブルは、主キーと変更でもすべての列を出す。足した索引も 1 行。
		{table: "added invoices", inKeys: []string{"id", "invoice_no", "customer_id"}, keys: 4, all: 4},
		// 主キー・外部キー・変わった 2 列、「ほか 1 列」（status）、足した索引。
		{table: "changed orders", inKeys: []string{"id", "customer_id", "amount", "invoiced_at"}, keys: 6, all: 6},
		{table: "dropped legacy_bills", inKeys: []string{"id", "customer_id", "amount"}, keys: 3, all: 3},
		// 主キーと「ほか 1 列」（name）。
		{table: "neighbor customers", inKeys: []string{"id"}, keys: 2, all: 2},
		// 主キー・外部キーと「ほか 3 列」の 1 行。
		{table: "unchanged orders", inKeys: []string{"id", "customer_id"}, keys: 3, all: 5},
		// 隠す列が無ければ「ほか N 列」の行は無い。
		{table: "unchanged order_items", inKeys: []string{"id", "order_id"}, keys: 2, all: 2},
	}

	for _, tt := range tests {
		t.Run(tt.table, func(t *testing.T) {
			t.Parallel()

			tbl, ok := tables[tt.table]
			if !ok {
				t.Fatalf("no table %q", tt.table)
			}

			if inKeys := inKeysColumns(tbl); !slices.Equal(inKeys, tt.inKeys) {
				t.Errorf("InKeys = %v, want %v", inKeys, tt.inKeys)
			}

			if got := tbl.RowCount(domain.DiagramRowsKeys, domain.TenantColumns{}); got != tt.keys {
				t.Errorf("RowCount(keys) = %d, want %d", got, tt.keys)
			}

			if got := tbl.RowCount(domain.DiagramRowsAll, domain.TenantColumns{}); got != tt.all {
				t.Errorf("RowCount(all) = %d, want %d", got, tt.all)
			}
		})
	}
}

func TestNewDiagramSlots(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		groups []domain.TableGroupParams
		// want は、枠を帯の順に「<帯>: <テーブル> <主キーと変更の行数>/<すべての列の行数>」と書いたもの。
		want []string
	}{
		{
			name: "グループに書いた型の順に並べ、後から足したテーブルは後ろに置く。どれにも合わないものは未分類",
			groups: []domain.TableGroupParams{
				{Name: "取引先", Tables: []string{"customers"}},
				{Name: "注文と請求", Tables: []string{"orders", "order_items", "invoices", "legacy_*"}},
			},
			want: []string{
				"取引先: customers 2/2",
				"注文と請求: orders 6/6",
				"注文と請求: order_items 2/2",
				"注文と請求: legacy_bills 3/3",
				"注文と請求: invoices 4/4",
				"未分類: tenants 1/1",
			},
		},
		{
			name:   "グループが無ければ、全部を未分類に、初めて出た版と名前の順に置く",
			groups: nil,
			want: []string{
				"未分類: customers 2/2",
				"未分類: legacy_bills 3/3",
				"未分類: order_items 2/2",
				"未分類: orders 6/6",
				"未分類: tenants 1/1",
				"未分類: invoices 4/4",
			},
		},
		{
			name: "2 つに合うテーブルは先のグループに入れ、テーブルの無いグループは省く。スキーマ付きの型にも合う",
			groups: []domain.TableGroupParams{
				{Name: "無し", Tables: []string{"nothing"}},
				{Name: "A", Tables: []string{"public.tenants", "custom*s"}},
				{Name: "B", Tables: []string{"customers", "*"}},
			},
			want: []string{
				"A: tenants 1/1",
				"A: customers 2/2",
				"B: legacy_bills 3/3",
				"B: order_items 2/2",
				"B: orders 6/6",
				"B: invoices 4/4",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			p.TableGroups = tt.groups

			setting, err := domain.NewBuildSetting(p)
			if err != nil {
				t.Fatalf("NewBuildSetting: %v", err)
			}

			slots := domain.NewDiagramSlots(setting.TableGroups(), domain.TenantColumns{}, diagramVersions(t,
				domain.SchemaParams{}, diagramV21(), diagramV22(), diagramV22()))

			var got []string

			for _, g := range slots.Groups() {
				for _, s := range g.Slots() {
					got = append(got, fmt.Sprintf("%s: %s %d/%d", g.Name(), s.Table().Name(),
						s.Rows(domain.DiagramRowsKeys, true), s.Rows(domain.DiagramRowsAll, true)))
				}
			}

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("slots:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// TestNewDiagramSlotsKeepsDroppedTable は、消した後に足し直したテーブルを、同じ 1 つの枠に置くことを確かめる。
func TestNewDiagramSlotsKeepsDroppedTable(t *testing.T) {
	t.Parallel()

	slots := domain.NewDiagramSlots(nil, domain.TenantColumns{}, diagramVersions(t,
		domain.SchemaParams{}, diagramV21(), diagramV22(), diagramV21()))

	var got []string

	for _, g := range slots.Groups() {
		for _, s := range g.Slots() {
			got = append(got, s.Table().Name())
		}
	}

	want := "customers legacy_bills order_items orders tenants invoices"
	if strings.Join(got, " ") != want {
		t.Errorf("slots = %v, want %s", got, want)
	}
}

func TestNewDiagramSlotsIgnoresDroppedRows(t *testing.T) {
	t.Parallel()

	created := diffTable("notes", col(1, "id", "bigint"), col(2, "a", "text"), col(3, "b", "text"))
	created.Constraints = []domain.ConstraintParams{pk("notes_pkey", "id")}
	widened := created
	widened.Columns = append(slices.Clone(created.Columns), col(4, "c", "text"))

	// 作った版は 3 列すべて、列を足した版は id・c と「ほか 2 列」の 3 行。消した版は 4 列すべてを出すが、全体には出さない。
	slots := domain.NewDiagramSlots(nil, domain.TenantColumns{}, diagramVersions(t,
		domain.SchemaParams{},
		domain.SchemaParams{Tables: []domain.TableParams{created}},
		domain.SchemaParams{Tables: []domain.TableParams{widened}},
		domain.SchemaParams{},
	))

	slot := slots.Groups()[0].Slots()[0]

	got := [2]int{slot.Rows(domain.DiagramRowsKeys, true), slot.Rows(domain.DiagramRowsAll, true)}
	if got != [2]int{3, 4} {
		t.Errorf("rows (keys, all) = %v, want [3 4]", got)
	}
}

func diagramPair(
	t *testing.T, before, after domain.SchemaParams,
) (domain.Snapshot, domain.Snapshot, domain.SchemaDiff) {
	t.Helper()

	b, a := mustSnapshot(t, "1.0.1", before), mustSnapshot(t, "1.0.2", after)

	snapshots, err := domain.NewSnapshots([]domain.Snapshot{b, a})
	if err != nil {
		t.Fatalf("NewSnapshots: %v", err)
	}

	return b, a, snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)[1]
}

// diagramVersions は、schemas[0] を版の前の空のスキーマとし、続く版ごとに、差分のみのテーブルと変わっていないテーブルを返す。
func diagramVersions(t *testing.T, schemas ...domain.SchemaParams) [][]domain.DiagramTable {
	t.Helper()

	var out [][]domain.DiagramTable

	for i := 1; i < len(schemas); i++ {
		before, after, diff := diagramPair(t, schemas[i-1], schemas[i])
		shown := domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, domain.DataChanges{}, nil)
		out = append(out, append(shown.Tables(), domain.UnchangedTables(after.Schema(), shown)...))
	}

	return out
}

// inKeysColumns は、列の表示が「主キーと変更」のとき tbl の箱に出す列の名前を返す。
func inKeysColumns(tbl domain.DiagramTable) []string {
	var out []string

	for _, c := range tbl.Columns() {
		if tbl.InKeys(c) {
			out = append(out, c.Column().Name())
		}
	}

	return out
}
