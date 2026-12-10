package domain_test

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

var categories = domain.TableNameParams{Namespace: "public", Name: "categories"}

func TestNewDataChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		params    domain.DataChangeParams
		wantTable string
		wantRows  int64
		wantErr   error
	}{
		{
			name:      "テーブルと行数を持つ",
			params:    domain.DataChangeParams{Kind: domain.DataChangeUpdate, Table: categories, Rows: 4},
			wantTable: "public.categories", wantRows: 4,
		},
		{
			name:     "テーブルが分からなければゼロ値",
			params:   domain.DataChangeParams{Kind: domain.DataChangeInsert, Rows: 3},
			wantRows: 3,
		},
		{
			name:      "行数が分からなければ 0",
			params:    domain.DataChangeParams{Kind: domain.DataChangeDelete, Table: categories},
			wantTable: "public.categories",
		},
		{
			name:     "行数の上限ちょうどは受け付ける",
			params:   domain.DataChangeParams{Kind: domain.DataChangeInsert, Rows: domain.MaxDataChangeRows},
			wantRows: domain.MaxDataChangeRows,
		},
		{name: "数えられない文", params: domain.DataChangeParams{Kind: domain.DataChangeUnknown}},
		{
			name:    "種類が無ければ誤り",
			params:  domain.DataChangeParams{Table: categories, Rows: 1},
			wantErr: domain.ErrDataChangeKindInvalid,
		},
		{
			name:    "知らない種類は誤り",
			params:  domain.DataChangeParams{Kind: "merge", Rows: 1},
			wantErr: domain.ErrDataChangeKindInvalid,
		},
		{
			name:    "行数が負なら誤り",
			params:  domain.DataChangeParams{Kind: domain.DataChangeInsert, Rows: -1},
			wantErr: domain.ErrDataChangeRowsOutOfRange,
		},
		{
			name:    "行数が上限を超えれば誤り",
			params:  domain.DataChangeParams{Kind: domain.DataChangeInsert, Rows: domain.MaxDataChangeRows + 1},
			wantErr: domain.ErrDataChangeRowsOutOfRange,
		},
		{
			name:      "足したか直したかが分からない文（ON CONFLICT DO UPDATE）は、テーブルと行数を持てる",
			params:    domain.DataChangeParams{Kind: domain.DataChangeUnknown, Table: categories, Rows: 2},
			wantTable: "public.categories",
			wantRows:  2,
		},
		{
			name: "テーブルの名前が空なら誤り",
			params: domain.DataChangeParams{
				Kind: domain.DataChangeInsert, Table: domain.TableNameParams{Namespace: "public"}, Rows: 1,
			},
			wantErr: domain.ErrSchemaNameRequired,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewDataChange(tt.params)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err != nil {
				return
			}

			if gotTable := tableText(got); gotTable != tt.wantTable {
				t.Errorf("table = %q, want %q", gotTable, tt.wantTable)
			}

			rows, ok := got.Rows()
			if rows != tt.wantRows || ok != (tt.wantRows > 0) {
				t.Errorf("rows = %d, %v, want %d", rows, ok, tt.wantRows)
			}
		})
	}
}

func TestNewDataChanges(t *testing.T) {
	t.Parallel()

	tenants := domain.TableNameParams{Namespace: "public", Name: "tenants"}

	tests := []struct {
		name        string
		items       []domain.DataChangeParams
		want        []string
		wantSummary domain.DataSummary
		wantErr     error
	}{
		{name: "何も無ければ変わらない", wantSummary: domain.DataSummaryNone},
		{
			name:        "足しただけならデータ投入",
			items:       []domain.DataChangeParams{{Kind: domain.DataChangeInsert, Table: categories, Rows: 4}},
			want:        []string{"insert public.categories 4"},
			wantSummary: domain.DataSummaryInsert,
		},
		{
			name: "同じ種類とテーブルは行数を足し、並びは最初に出た順",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeInsert, Table: tenants, Rows: 1},
				{Kind: domain.DataChangeInsert, Table: categories, Rows: 2},
				{Kind: domain.DataChangeInsert, Table: tenants, Rows: 3},
			},
			want:        []string{"insert public.tenants 4", "insert public.categories 2"},
			wantSummary: domain.DataSummaryInsert,
		},
		{
			name: "足して変えればデータ更新",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeInsert, Table: categories, Rows: 1},
				{Kind: domain.DataChangeUpdate, Table: categories, Rows: 4},
			},
			want:        []string{"insert public.categories 1", "update public.categories 4"},
			wantSummary: domain.DataSummaryUpdate,
		},
		{
			name:        "消しただけでもデータ更新",
			items:       []domain.DataChangeParams{{Kind: domain.DataChangeDelete, Table: categories, Rows: 1}},
			want:        []string{"delete public.categories 1"},
			wantSummary: domain.DataSummaryUpdate,
		},
		{
			name: "行数の分からないものがあれば、まとめた行数も分からない",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeDelete, Table: categories, Rows: 2},
				{Kind: domain.DataChangeDelete, Table: categories},
				{Kind: domain.DataChangeDelete, Table: categories, Rows: 3},
			},
			want:        []string{"delete public.categories ?"},
			wantSummary: domain.DataSummaryUpdate,
		},
		{
			name: "テーブルの分からないものは、分からないものどうしでまとめる",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeInsert, Rows: 1},
				{Kind: domain.DataChangeInsert, Table: categories, Rows: 1},
				{Kind: domain.DataChangeInsert, Rows: 2},
			},
			want:        []string{"insert ? 3", "insert public.categories 1"},
			wantSummary: domain.DataSummaryInsert,
		},
		{
			name:        "数えられない文だけなら不明",
			items:       []domain.DataChangeParams{{Kind: domain.DataChangeUnknown}, {Kind: domain.DataChangeUnknown}},
			want:        []string{"unknown ? ?"},
			wantSummary: domain.DataSummaryUnknown,
		},
		{
			name: "数えられない文も、テーブルごとに行数を足し、分からない行数があれば分からないものにする",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeUnknown, Table: categories, Rows: 2},
				{Kind: domain.DataChangeUnknown, Rows: 1},
				{Kind: domain.DataChangeUnknown, Table: categories, Rows: 3},
				{Kind: domain.DataChangeUnknown},
			},
			want:        []string{"unknown public.categories 5", "unknown ? ?"},
			wantSummary: domain.DataSummaryUnknown,
		},
		{
			name: "足したものがあっても、分からないものがあれば不明",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeInsert, Table: categories, Rows: 1},
				{Kind: domain.DataChangeUnknown},
			},
			want:        []string{"insert public.categories 1", "unknown ? ?"},
			wantSummary: domain.DataSummaryUnknown,
		},
		{
			name: "分からないものがあっても、消したものがあればデータ更新",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeUnknown},
				{Kind: domain.DataChangeInsert, Table: categories, Rows: 1},
				{Kind: domain.DataChangeDelete, Table: categories, Rows: 1},
			},
			want:        []string{"unknown ? ?", "insert public.categories 1", "delete public.categories 1"},
			wantSummary: domain.DataSummaryUpdate,
		},
		{
			name: "足した行数が上限ちょうどなら受け付ける",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeInsert, Table: categories, Rows: domain.MaxDataChangeRows - 1},
				{Kind: domain.DataChangeInsert, Table: categories, Rows: 1},
			},
			want:        []string{fmt.Sprintf("insert public.categories %d", domain.MaxDataChangeRows)},
			wantSummary: domain.DataSummaryInsert,
		},
		{
			name: "足した行数が上限を超えれば誤り",
			items: []domain.DataChangeParams{
				{Kind: domain.DataChangeInsert, Table: categories, Rows: domain.MaxDataChangeRows},
				{Kind: domain.DataChangeInsert, Table: categories, Rows: 1},
			},
			wantErr: domain.ErrDataChangeRowsOutOfRange,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewDataChanges(mustDataChanges(t, tt.items))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err != nil {
				return
			}

			if gotTexts := changeTexts(got); !slices.Equal(gotTexts, tt.want) {
				t.Errorf("changes = %q, want %q", gotTexts, tt.want)
			}

			if got.Summary() != tt.wantSummary {
				t.Errorf("summary = %q, want %q", got.Summary(), tt.wantSummary)
			}
		})
	}
}

func TestNewDataChangesRejectsZeroValue(t *testing.T) {
	t.Parallel()

	if _, err := domain.NewDataChanges([]domain.DataChange{{}}); !errors.Is(err, domain.ErrDataChangeKindInvalid) {
		t.Errorf("err = %v, want %v", err, domain.ErrDataChangeKindInvalid)
	}
}

func mustDataChanges(t *testing.T, params []domain.DataChangeParams) []domain.DataChange {
	t.Helper()

	items := make([]domain.DataChange, 0, len(params))

	for _, p := range params {
		c, err := domain.NewDataChange(p)
		if err != nil {
			t.Fatalf("NewDataChange: %v", err)
		}

		items = append(items, c)
	}

	return items
}

func changeTexts(changes domain.DataChanges) []string {
	texts := make([]string, 0, len(changes.All()))
	for _, c := range changes.All() {
		texts = append(texts, changeText(c))
	}

	return texts
}

func tableText(c domain.DataChange) string {
	name, ok := c.Table()
	if !ok {
		return ""
	}

	return name.String()
}

func changeText(c domain.DataChange) string {
	table := tableText(c)
	if table == "" {
		table = "?"
	}

	rows := "?"
	if n, ok := c.Rows(); ok {
		rows = strconv.FormatInt(n, 10)
	}

	return fmt.Sprintf("%s %s %s", c.Kind(), table, rows)
}
