package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewBuildSettingTenantColumns(t *testing.T) {
	t.Parallel()

	many := make([]string, domain.MaxTenantColumns+1)
	for i := range many {
		many[i] = "tenant_id"
	}

	tests := []struct {
		name     string
		patterns []string
		any      bool
		want     []wantErr
	}{
		{name: "無い", patterns: nil},
		{name: "列の名前と *", patterns: []string{"tenant_id", "*_tenant_id"}, any: true},
		{
			name:     "型の誤り",
			patterns: []string{" ", "tenant\u200bid", strings.Repeat("c", domain.MaxColumnPatternLength+1)},
			want: []wantErr{
				{"tenantColumns[0]", domain.ErrSettingValueRequired},
				{"tenantColumns[1]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[2]", domain.ErrColumnPatternTooLong},
			},
		},
		{
			name: "Unicode の Default_Ignorable_Code_Point",
			patterns: []string{
				"\u034f", "tenant\u115fid", "\u3164", "tenant\ufe0fid", "tenant\U000e0100id", "tenant\u180bid",
				"tenant\u17b4id", "tenant\ufff0id",
			},
			want: []wantErr{
				{"tenantColumns[0]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[1]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[2]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[3]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[4]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[5]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[6]", domain.ErrColumnPatternHasControlChar},
				{"tenantColumns[7]", domain.ErrColumnPatternHasControlChar},
			},
		},
		{
			name:     "日本語・韓国語と、結合文字を含む名前",
			patterns: []string{"テナント_id", "か\u3099いしゃ_id", "cafe\u0301_id", "테넌트_id", "x\u0303"},
			any:      true,
		},
		{name: "型が多すぎる", patterns: many, want: []wantErr{{"tenantColumns", domain.ErrTenantColumnsTooMany}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			p.TenantColumns = tt.patterns

			s, err := domain.NewBuildSetting(p)

			assertFieldErrors(t, err, tt.want)

			if err == nil && s.TenantColumns().Any() != tt.any {
				t.Errorf("TenantColumns().Any() = %v, want %v", s.TenantColumns().Any(), tt.any)
			}
		})
	}
}

// TestDiagramTableShowsTenantColumns は、テナントの列を隠すと、版で変わっていないテナントの列を箱から外し、
// 「ほか N 列」に数えることを確かめる。版で足したテナントの列は、隠しても出す。
func TestDiagramTableShowsTenantColumns(t *testing.T) {
	t.Parallel()

	tenants := tenantColumns(t, "*tenant_id")
	versions := diagramVersions(t, tenantSchemas()...)

	tests := []struct {
		name    string
		version int
		table   string
		hidden  domain.TenantColumns
		rows    domain.DiagramRows
		want    string
	}{
		{
			name: "関わるテーブルで隠す", version: 0, table: "customers", hidden: tenants, rows: domain.DiagramRowsKeys,
			want: "id +3 = 2",
		},
		{
			name: "関わるテーブルで出す", version: 0, table: "customers", hidden: domain.TenantColumns{},
			rows: domain.DiagramRowsKeys, want: "id tenant_id +2 = 3",
		},
		{
			name: "すべての列で隠す", version: 0, table: "customers", hidden: tenants, rows: domain.DiagramRowsAll,
			want: "id name code +1 = 4",
		},
		{
			name: "すべての列で出す", version: 0, table: "customers", hidden: domain.TenantColumns{},
			rows: domain.DiagramRowsAll, want: "id tenant_id name code = 4",
		},
		{
			name: "足したテーブルで隠す", version: 0, table: "orders", hidden: tenants, rows: domain.DiagramRowsKeys,
			want: "id customer_id +1 = 3",
		},
		{
			name: "版で足したテナントの列は隠しても出す", version: 1, table: "customers", hidden: tenants,
			rows: domain.DiagramRowsKeys, want: "id shop_tenant_id +3 = 3",
		},
		{
			name: "型の無い設定では何も隠さない", version: 0, table: "orders", hidden: tenantColumns(t),
			rows: domain.DiagramRowsAll, want: "id tenant_id customer_id = 3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tbl := findDiagramTable(t, versions[tt.version], tt.table)

			var shown []string

			for _, c := range tbl.Columns() {
				if tbl.Shows(c, tt.rows, tt.hidden) {
					shown = append(shown, c.Column().Name())
				}
			}

			if more := len(tbl.Columns()) - len(shown); more > 0 {
				shown = append(shown, fmt.Sprintf("+%d", more))
			}

			got := fmt.Sprintf("%s = %d", strings.Join(shown, " "), tbl.RowCount(tt.rows, tt.hidden))
			if got != tt.want {
				t.Errorf("shown = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestNewDiagramSlotsTenantRows は、全体の枠の行の数の最大を、列の表示とテナントの列を出すか隠すかの組ごとに決めることを確かめる。
func TestNewDiagramSlotsTenantRows(t *testing.T) {
	t.Parallel()

	slots := domain.NewDiagramSlots(nil, tenantColumns(t, "*tenant_id"), diagramVersions(t, tenantSchemas()...))

	var got []string

	for _, s := range slots.Groups()[0].Slots() {
		got = append(got, fmt.Sprintf("%s keys %d/%d all %d/%d", s.Table().Name(),
			s.Rows(domain.DiagramRowsKeys, false), s.Rows(domain.DiagramRowsKeys, true),
			s.Rows(domain.DiagramRowsAll, false), s.Rows(domain.DiagramRowsAll, true)))
	}

	want := []string{
		"customers keys 3/4 all 5/5",
		"orders keys 3/3 all 3/3",
		"tenants keys 1/1 all 1/1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("slots:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func findDiagramTable(t *testing.T, tables []domain.DiagramTable, name string) domain.DiagramTable {
	t.Helper()

	for _, tbl := range tables {
		if tbl.Table().Name().Name() == name {
			return tbl
		}
	}

	t.Fatalf("no table %q", name)

	return domain.DiagramTable{}
}

// tenantSchemas は、3 つの版のスキーマ。最初の版は、tenants と、tenants を tenant_id で指す customers。
// 次の版で、tenant_id（外部キーでない）を持つ orders を足す。その次の版で、customers に shop_tenant_id を足す。
func tenantSchemas() []domain.SchemaParams {
	tenants := diffTable("tenants", col(1, "id", "bigint"))
	tenants.Constraints = []domain.ConstraintParams{pk("tenants_pkey", "id")}
	customers := diffTable("customers",
		col(1, "id", "bigint"), col(2, "tenant_id", "bigint"), col(3, "name", "text"), col(4, "code", "text"))
	customers.Constraints = []domain.ConstraintParams{
		pk("customers_pkey", "id"), fkTo("fk_customers_tenant_id", "tenant_id", "tenants"),
	}
	orders := diffTable(
		"orders",
		col(1, "id", "bigint"),
		col(2, "tenant_id", "bigint"),
		col(3, "customer_id", "bigint"),
	)
	orders.Constraints = []domain.ConstraintParams{
		pk("orders_pkey", "id"), fkTo("fk_orders_customer_id", "customer_id", "customers"),
	}
	widened := customers
	widened.Columns = append(slices.Clone(customers.Columns), col(5, "shop_tenant_id", "bigint"))

	return []domain.SchemaParams{
		{Tables: []domain.TableParams{tenants, customers}},
		{Tables: []domain.TableParams{tenants, customers, orders}},
		{Tables: []domain.TableParams{tenants, widened, orders}},
	}
}

func tenantColumns(t *testing.T, patterns ...string) domain.TenantColumns {
	t.Helper()

	p := validParams()
	p.TenantColumns = patterns

	s, err := domain.NewBuildSetting(p)
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	return s.TenantColumns()
}
