//go:build docker

package postgres

import (
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// TestSQLFlowRowChange は、examples/postgres の最後の版にデザインの行を入れ、UPDATE と DELETE を段階に分けて流す。
// 段階の行の数と、書き換えた・消した行、結果のカードの変わった列を確かめ、流した後も DB の行が変わっていないことを
// 確かめる。
func TestSQLFlowRowChange(t *testing.T) {
	t.Parallel()

	db := migratedDatabase(t, startServer(t))
	if err := NewSampleRowsWriter().Write(t.Context(), db, designRows(t)); err != nil {
		t.Fatal(err)
	}

	before := queryRows(t, connectT(t, db), "SELECT id, status, billing_ref, updated_at FROM orders ORDER BY id")
	if len(before) != 5 {
		t.Fatalf("orders = %v, want the 5 rows of the design", before)
	}

	tests := []struct {
		name   string
		sql    string
		params []string
		// stages は「種類:集まりごとの行の数」を「/」でつないだもの。
		stages string
		// changed は、結果のカードの書き換えた・消した行の「id 状態 変わった列」。
		changed []string
	}{
		{
			name: "UPDATE の SET と WHERE の $n を振り直し、書き換えた行と変わった列を出す",
			sql: "UPDATE orders o\nSET status = 'billed', billing_ref = $2\nWHERE o.customer_id = $1\n" +
				"  AND o.invoiced_at IS NULL",
			params:  []string{"11", "B-1"},
			stages:  "read:5/filter:2/filter:2/update:2",
			changed: []string{"101 updated status,updated_at,billing_ref", "102 updated status,updated_at,billing_ref"},
		},
		{
			name: "UPDATE … FROM",
			sql: "UPDATE orders o\nSET status = 'billed'\nFROM customers c\nWHERE c.id = o.customer_id\n" +
				"  AND c.tenant_id = $1",
			params: []string{"7"},
			stages: "read:5,3/join:15/filter:4/filter:3/update:3",
			changed: []string{
				"101 updated status,updated_at",
				"102 updated status,updated_at",
				"103 updated status,updated_at",
			},
		},
		{
			name:   "UPDATE … FROM で 1 つの対象の行に相手が 2 つあっても、書き換えるのは 1 回",
			sql:    "UPDATE orders o SET status = 'billed' FROM customers c WHERE c.tenant_id = $1",
			params: []string{"7"},
			stages: "read:5,3/join:15/filter:10/update:5",
			changed: []string{
				"101 updated status,updated_at", "102 updated status,updated_at", "103 updated status,updated_at",
				"104 updated status,updated_at", "105 updated status,updated_at",
			},
		},
		{
			name:    "DELETE",
			sql:     "DELETE FROM orders o WHERE o.id = $1",
			params:  []string{"105"},
			stages:  "read:5/filter:1/delete:1",
			changed: []string{"105 deleted "},
		},
		{
			name:    "DELETE … USING",
			sql:     "DELETE FROM orders o\nUSING customers c\nWHERE c.id = o.customer_id\n  AND c.tenant_id = $1",
			params:  []string{"7"},
			stages:  "read:5,3/join:15/filter:4/filter:3/delete:3",
			changed: []string{"101 deleted ", "102 deleted ", "103 deleted "},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			checkRowChange(t, collectRowChange(t, db, tt.sql, tt.params), tt.stages, tt.changed)

			// 流したものは取り消すので、ほかの SQL を並べて流していても、DB の行は変わらない。
			after := queryRows(t, connectT(t, db), "SELECT id, status, billing_ref, updated_at FROM orders ORDER BY id")
			if !slices.Equal(after, before) {
				t.Errorf("orders after the flow = %v, want them unchanged %v", after, before)
			}
		})
	}
}

func collectRowChange(t *testing.T, db domain.DatabaseURL, sql string, params []string) usecase.SQLFlowOutput {
	t.Helper()

	ps := make([]domain.SQLParam, 0, len(params))
	for _, p := range params {
		ps = append(ps, domain.SQLParamText(p))
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		MigrationsDir: "db/migration", MigrationsFormat: "flyway", Dialect: "postgres", OutputDir: "erv-site",
		SQLFlows: []domain.SQLFlowParams{{Name: "change", Version: "1.0.25", SQL: sql, Params: ps}},
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := usecase.NewSQLFlowUsecase(NewSampleRowsWriter(), NewSQLQueryRunner()).Collect(t.Context(),
		usecase.CollectSQLFlowInput{
			Database: db, Dialect: domain.DialectPostgres, Flow: setting.SQLFlows()[0], Rows: sampleRows(t),
		})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// describeChangedCard は、最後の段階の結果のカードの、書き換えた・消した行を「id 状態 変わった列の名前」にする。
func describeChangedCard(out usecase.SQLFlowOutput) []string {
	cards := out.Stages[len(out.Stages)-1].Cards
	card := cards[len(cards)-1]

	var rows []string

	for _, r := range card.Rows {
		if r.State != "updated" && r.State != "deleted" {
			continue
		}

		names := make([]string, 0, len(r.Changed))
		for _, c := range r.Changed {
			names = append(names, card.Columns[c].Name)
		}

		rows = append(rows, *r.Values[0]+" "+r.State+" "+strings.Join(names, ","))
	}

	return rows
}

func checkRowChange(t *testing.T, out usecase.SQLFlowOutput, wantStages string, wantChanged []string) {
	t.Helper()

	if out.Unsplit != "" {
		t.Fatalf("unsplit: %s", out.Unsplit)
	}

	stages, _, _ := describeShape(out)
	if got := strings.Join(stages, "/"); got != wantStages {
		t.Errorf("stages = %s, want %s", got, wantStages)
	}

	if got := describeChangedCard(out); !slices.Equal(got, wantChanged) {
		t.Errorf("changed rows = %q, want %q", got, wantChanged)
	}

	if out.ResultRowCount != len(wantChanged) {
		t.Errorf("result rows = %d, want %d", out.ResultRowCount, len(wantChanged))
	}
}
