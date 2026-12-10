package domain_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewSampleRows(t *testing.T) {
	t.Parallel()

	row := []domain.SampleCellParams{cell("id", "1")}

	manyTables := make([]domain.SampleTableParams, domain.MaxSampleTables+1)
	for i := range manyTables {
		manyTables[i] = table("t"+strconv.Itoa(i), row)
	}

	manyCells := make([]domain.SampleCellParams, domain.MaxSampleCells+1)
	for i := range manyCells {
		manyCells[i] = cell("c"+strconv.Itoa(i), "1")
	}

	tests := []struct {
		name    string
		params  domain.SampleRowsParams
		wantErr error
	}{
		{name: "テーブルが無い", params: domain.SampleRowsParams{}},
		{name: "スキーマ付きのテーブル", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			{Namespace: "public", Name: "orders", Rows: [][]domain.SampleCellParams{row}},
		}}},
		{name: "NULL の値", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", []domain.SampleCellParams{{Column: "customer_id", Value: domain.SampleNull()}}),
		}}},
		{name: "上限ちょうどのテーブル", params: domain.SampleRowsParams{Tables: manyTables[:domain.MaxSampleTables]}},
		{name: "上限ちょうどの列", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("t", manyCells[:domain.MaxSampleCells]),
		}}},
		{name: "上限ちょうどの名前と値", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table(strings.Repeat("名", domain.MaxSampleNameLength),
				[]domain.SampleCellParams{cell("v", strings.Repeat("x", domain.MaxSampleValueBytes))}),
		}}},
		{
			name:    "テーブルが多すぎる",
			params:  domain.SampleRowsParams{Tables: manyTables},
			wantErr: domain.ErrSampleTablesTooMany,
		},
		{name: "同じテーブルを 2 回書く", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", row), table("orders", row),
		}}, wantErr: domain.ErrSampleTableDuplicate},
		{name: "スキーマ付きで同じテーブルを 2 回書く", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			{Namespace: "a", Name: "b", Rows: [][]domain.SampleCellParams{row}},
			{Namespace: "a", Name: "b", Rows: [][]domain.SampleCellParams{row}},
		}}, wantErr: domain.ErrSampleTableDuplicate},
		{name: "スキーマ a のテーブル b と、名前が a.b のテーブル", params: domain.SampleRowsParams{
			Tables: []domain.SampleTableParams{
				{Namespace: "a", Name: "b", Rows: [][]domain.SampleCellParams{row}}, table("a.b", row),
			},
		}},
		{name: "テーブルの名前が空", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("", row),
		}}, wantErr: domain.ErrSampleNameRequired},
		{name: "テーブルの名前が長すぎる", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table(strings.Repeat("t", domain.MaxSampleNameLength+1), row),
		}}, wantErr: domain.ErrSampleNameInvalid},
		{name: "スキーマの名前が NUL を含む", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			{Namespace: "a\x00", Name: "orders", Rows: [][]domain.SampleCellParams{row}},
		}}, wantErr: domain.ErrSampleNameInvalid},
		{name: "行が無い", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders"),
		}}, wantErr: domain.ErrSampleRowsRequired},
		{name: "行が多すぎる", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			{Name: "orders", Rows: slices.Repeat([][]domain.SampleCellParams{row}, domain.MaxSampleRows+1)},
		}}, wantErr: domain.ErrSampleRowsTooMany},
		{name: "列の無い行", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", []domain.SampleCellParams{}),
		}}, wantErr: domain.ErrSampleCellsRequired},
		{name: "列が多すぎる", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("t", manyCells),
		}}, wantErr: domain.ErrSampleCellsTooMany},
		{name: "1 行に同じ列を 2 回書く", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", []domain.SampleCellParams{cell("id", "1"), cell("id", "2")}),
		}}, wantErr: domain.ErrSampleColumnDuplicate},
		{name: "列の名前が空", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", []domain.SampleCellParams{cell("", "1")}),
		}}, wantErr: domain.ErrSampleNameRequired},
		{name: "値が長すぎる", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", []domain.SampleCellParams{cell("v", strings.Repeat("x", domain.MaxSampleValueBytes+1))}),
		}}, wantErr: domain.ErrSampleValueTooLong},
		{name: "値が NUL を含む", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", []domain.SampleCellParams{cell("v", "a\x00b")}),
		}}, wantErr: domain.ErrSampleValueInvalid},
		{name: "値が UTF-8 でない", params: domain.SampleRowsParams{Tables: []domain.SampleTableParams{
			table("orders", []domain.SampleCellParams{cell("v", "\xff")}),
		}}, wantErr: domain.ErrSampleValueInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewSampleRows(tt.params)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err == nil && len(got.Tables()) != len(tt.params.Tables) {
				t.Errorf("len(Tables()) = %d, want %d", len(got.Tables()), len(tt.params.Tables))
			}
		})
	}
}

func TestNewSampleRowsErrorNamesTheRow(t *testing.T) {
	t.Parallel()

	_, err := domain.NewSampleRows(domain.SampleRowsParams{Tables: []domain.SampleTableParams{
		{Namespace: "sales", Name: "orders", Rows: [][]domain.SampleCellParams{
			{cell("id", "101")},
			{cell("id", "102"), cell("id", "103")},
		}},
	}})

	if want := "sales.orders row 2"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to contain %q", err, want)
	}
}

func TestSampleRowsKeepsWrittenOrder(t *testing.T) {
	t.Parallel()

	rows, err := domain.NewSampleRows(domain.SampleRowsParams{Tables: []domain.SampleTableParams{
		table("orders",
			[]domain.SampleCellParams{cell("id", "104"), {Column: "customer_id", Value: domain.SampleNull()}},
			[]domain.SampleCellParams{cell("id", "101"), cell("customer_id", "11")}),
		table("customers", []domain.SampleCellParams{cell("id", "11"), cell("name", "青葉商事")}),
	}})
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, tb := range rows.Tables() {
		for _, r := range tb.Rows() {
			for _, c := range r.Cells() {
				v := c.Value().Text()
				if c.Value().IsNull() {
					v = "NULL"
				}

				got = append(got, tb.QualifiedName()+"."+c.Column()+"="+v)
			}
		}
	}

	want := []string{
		"orders.id=104", "orders.customer_id=NULL",
		"orders.id=101", "orders.customer_id=11",
		"customers.id=11", "customers.name=青葉商事",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func cell(column, text string) domain.SampleCellParams {
	return domain.SampleCellParams{Column: column, Value: domain.SampleText(text)}
}

func table(name string, rows ...[]domain.SampleCellParams) domain.SampleTableParams {
	return domain.SampleTableParams{Name: name, Rows: rows}
}
