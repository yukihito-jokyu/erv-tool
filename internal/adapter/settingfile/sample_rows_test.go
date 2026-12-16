package settingfile

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

const rowsHead = validYAML + "sqlFlows:\n  - name: q\n    version: \"1\"\n    sql: SELECT 1\n    rows:\n"

func TestReaderReadSQLFlowRows(t *testing.T) {
	t.Parallel()

	yaml := rowsHead +
		"      customers:\n        - {id: 11, name: 青葉商事, tenant_id: 7}\n" +
		"      public.orders:\n        - {id: 101, customer_id: 11, invoiced_at: null, amount: 12000.5}\n"

	got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), yaml))
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	var tables []string

	for _, table := range got.SQLFlows()[0].Rows().Tables() {
		for _, row := range table.Rows() {
			var cells []string

			for _, c := range row.Cells() {
				v := c.Value().Text()
				if c.Value().IsNull() {
					v = "NULL"
				}

				cells = append(cells, c.Column()+"="+v)
			}

			tables = append(tables, table.QualifiedName()+" "+strings.Join(cells, " "))
		}
	}

	want := []string{
		"customers id=11 name=青葉商事 tenant_id=7",
		"public.orders id=101 customer_id=11 invoiced_at=NULL amount=12000.5",
	}
	if !slices.Equal(tables, want) {
		t.Errorf("rows =\n%s\nwant\n%s", strings.Join(tables, "\n"), strings.Join(want, "\n"))
	}
}

func TestReaderReadSQLFlowRowsInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		yaml      string
		wantLines []string
		wantErrs  []error
	}{
		{
			name:      "テーブルの並びでない",
			yaml:      rowsHead + "      - customers\n",
			wantLines: []string{"erv.yaml:14:7: sqlFlows[0].rows: must be a mapping"},
			wantErrs:  []error{ErrNotMapping},
		},
		{
			name: "行の値の型の誤りは、仮の行の誤りに重ねない",
			yaml: rowsHead + "      customers:\n        - {id: [1]}\n        - 2\n",
			wantLines: []string{
				"erv.yaml:15:16: sqlFlows[0].rows.customers[0].id: " +
					"must be a string, number, boolean, timestamp or null",
				"erv.yaml:16:11: sqlFlows[0].rows.customers[1]: must be a mapping",
			},
			wantErrs: []error{ErrNotParam, ErrNotMapping},
		},
		{
			name: "行の無いテーブル",
			yaml: rowsHead + "      customers: []\n",
			wantLines: []string{
				"erv.yaml:13:5: sqlFlows[0].rows: sample rows: table needs at least one row: customers",
			},
			wantErrs: []error{domain.ErrSampleRowsRequired},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			_, err := NewReader().Read(t.Context(), writeFile(t, dir, tt.yaml))

			if got := diagnosticLines(t, err, dir); !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}

			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("errors.Is(err, %v) = false", want)
				}
			}
		})
	}
}
