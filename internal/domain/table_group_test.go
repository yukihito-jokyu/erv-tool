package domain_test

import (
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewBuildSettingTableGroups(t *testing.T) {
	t.Parallel()

	tooManyTables := make([]string, domain.MaxTableGroupTables+1)
	for i := range tooManyTables {
		tooManyTables[i] = "t"
	}

	many := make([]domain.TableGroupParams, domain.MaxTableGroups+1)
	for i := range many {
		many[i] = domain.TableGroupParams{Name: strings.Repeat("g", i+1), Tables: []string{"t"}}
	}

	tests := []struct {
		name   string
		groups []domain.TableGroupParams
		want   []wantErr
	}{
		{name: "無い", groups: nil},
		{
			name: "デザインの 3 つのグループ",
			groups: []domain.TableGroupParams{
				{Name: "取引先", Tables: []string{"customers", "contacts"}},
				{Name: "注文と請求", Tables: []string{"orders", "order_items", "invoices"}},
				{Name: "商品", Tables: []string{"products", "categories"}},
			},
		},
		{name: "* とスキーマ付きの型", groups: []domain.TableGroupParams{{Name: "a", Tables: []string{"order*", "app.*"}}}},
		{
			name:   "全部の項目が無い",
			groups: []domain.TableGroupParams{{}},
			want: []wantErr{
				{"groups[0].name", domain.ErrSettingValueRequired},
				{"groups[0].tables", domain.ErrSettingValueRequired},
			},
		},
		{
			name: "名前と型の誤り",
			groups: []domain.TableGroupParams{
				{Name: "a\nb", Tables: []string{" ", "x\u200by", strings.Repeat("t", domain.MaxTablePatternLength+1)}},
				{Name: strings.Repeat("名", domain.MaxTableGroupNameLen+1), Tables: []string{"t"}},
				{Name: domain.UnclassifiedGroupName, Tables: []string{"t"}},
			},
			want: []wantErr{
				{"groups[0].name", domain.ErrTableGroupNameHasControlChar},
				{"groups[0].tables[0]", domain.ErrSettingValueRequired},
				{"groups[0].tables[1]", domain.ErrTablePatternHasControlChar},
				{"groups[0].tables[2]", domain.ErrTablePatternTooLong},
				{"groups[1].name", domain.ErrTableGroupNameTooLong},
				{"groups[2].name", domain.ErrTableGroupNameReserved},
			},
		},
		{
			name:   "名前と型が見えない結合文字（U+034F）を含む",
			groups: []domain.TableGroupParams{{Name: "a\u034f", Tables: []string{"x\u034fy"}}},
			want: []wantErr{
				{"groups[0].name", domain.ErrTableGroupNameHasControlChar},
				{"groups[0].tables[0]", domain.ErrTablePatternHasControlChar},
			},
		},
		{
			name: "同じ名前のグループ",
			groups: []domain.TableGroupParams{
				{Name: "a", Tables: []string{"t"}},
				{Name: "a", Tables: []string{"u"}},
			},
			want: []wantErr{{"groups[1].name", domain.ErrTableGroupNameDuplicate}},
		},
		{
			name:   "型が多すぎる",
			groups: []domain.TableGroupParams{{Name: "a", Tables: tooManyTables}},
			want:   []wantErr{{"groups[0].tables", domain.ErrTableGroupTablesTooMany}},
		},
		{name: "グループが多すぎる", groups: many, want: []wantErr{{"groups", domain.ErrTableGroupsTooMany}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			p.TableGroups = tt.groups

			s, err := domain.NewBuildSetting(p)

			assertFieldErrors(t, err, tt.want)

			if err == nil && len(s.TableGroups()) != len(tt.groups) {
				t.Errorf("TableGroups() = %d groups, want %d", len(s.TableGroups()), len(tt.groups))
			}
		})
	}
}
