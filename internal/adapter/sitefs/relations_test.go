package sitefs

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// リレーション定義の画面（#31）は、最後の版の関連と状態ごとの数を持つ。
func TestWriterWriteRelations(t *testing.T) {
	t.Parallel()

	line := func(key string, dropped bool) usecase.ForeignKeyOutput {
		return usecase.ForeignKeyOutput{Key: key, Dropped: dropped, State: "confirmed"}
	}
	relation := func(key, state string) usecase.RelationOutput {
		return usecase.RelationOutput{
			Key: key, TableLabel: "orders", ColumnLabels: []string{"customer_id"},
			ReferencedTableLabel: "customers", ReferencedColumnLabels: []string{"id"},
			TableName: "orders", ReferencedTableName: "customers",
			State: state, Since: "1.0.2",
		}
	}
	recorded := relation("fk", "confirmed")
	recorded.Comparison, recorded.Grounds = "agreed", []string{"外部キーの制約 fk", "OrderService"}
	excluded := relation("ex", "excluded")
	excluded.Comparison, excluded.Since = "wrong", ""

	vs := []usecase.VersionOutput{
		{Version: "1.0.1", Relations: []usecase.RelationOutput{relation("old", "inferred")}},
		{
			Version: "1.0.2",
			Diagram: []usecase.DiagramTableOutput{
				{ID: "a", ForeignKeys: []usecase.ForeignKeyOutput{line("fk", false), line("gone", true)}},
			},
			Unchanged: []usecase.DiagramTableOutput{
				{ID: "b", ForeignKeys: []usecase.ForeignKeyOutput{line("in", false)}},
			},
			Relations: []usecase.RelationOutput{
				recorded, relation("in", "inferred"), excluded, relation("gone", "confirmed"),
			},
			RelationCounts: usecase.RelationCountsOutput{All: 4, Confirmed: 2, Inferred: 1, Excluded: 1},
		},
	}
	row := func(key, state, comparison, grounds, since string, drawn bool) string {
		return `{"key":"` + key + `","tableLabel":"orders","columnLabels":["customer_id"],` +
			`"referencedTableLabel":"customers","referencedColumnLabels":["id"],` +
			`"tableName":"orders","referencedTableName":"customers","state":"` + state +
			`","comparison":"` + comparison + `","grounds":` + grounds + `,"since":"` + since +
			`","drawn":` + strconv.FormatBool(drawn) + `}`
	}
	wantRelations := `[` +
		row("fk", "confirmed", "agreed", `["外部キーの制約 fk","OrderService"]`, "1.0.2", true) + `,` +
		row("in", "inferred", "", `[]`, "1.0.2", true) + `,` +
		row("ex", "excluded", "wrong", `[]`, "", false) + `,` +
		row("gone", "confirmed", "", `[]`, "1.0.2", false) + `]`

	tests := []struct {
		name       string
		versions   []usecase.VersionOutput
		wantRows   string
		wantCounts string
	}{
		{
			name:       "最後の版の関連を並びのまま出し、最後の版の ER 図に描く線があるかを付ける",
			versions:   vs,
			wantRows:   wantRelations,
			wantCounts: `{"all":4,"confirmed":2,"inferred":1,"excluded":1}`,
		},
		{
			name:       "版が無ければ関連を省き、数は 0",
			wantRows:   ``,
			wantCounts: `{"all":0,"confirmed":0,"inferred":0,"excluded":0}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := write(t, tt.versions)
			page := filepath.Join(out, "relations.html")

			if got := rawField(t, page, "relations"); got != tt.wantRows {
				t.Errorf("relations = %s, want %s", got, tt.wantRows)
			}

			if got := rawField(t, page, "relationCounts"); got != tt.wantCounts {
				t.Errorf("relationCounts = %s, want %s", got, tt.wantCounts)
			}

			for _, name := range []string{"index.html", "history.html", "sql-flow.html"} {
				if got := rawField(t, filepath.Join(out, name), "relations"); got != "" {
					t.Errorf("%s: relations = %s, want omitted", name, got)
				}
			}
		})
	}
}
