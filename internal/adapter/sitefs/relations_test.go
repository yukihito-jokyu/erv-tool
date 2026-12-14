package sitefs

import (
	"maps"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// リレーション定義の画面（#31）は、最後の版の関連と状態ごとの数を持つ。
func TestWriterWriteRelations(t *testing.T) {
	t.Parallel()

	line := func(key, target string, dropped bool) usecase.ForeignKeyOutput {
		return usecase.ForeignKeyOutput{Key: key, Table: target, Dropped: dropped, State: "confirmed"}
	}
	relation := func(key, state string) usecase.RelationOutput {
		return usecase.RelationOutput{
			Key:                    key,
			TableLabel:             "orders",
			ColumnLabels:           []string{"customer_id"},
			ReferencedTableLabel:   "customers",
			ReferencedColumnLabels: []string{"id"},
			TableSchema:            "public",
			TableName:              "orders",
			ReferencedTableSchema:  "billing",
			ReferencedTableName:    "customers",
			State:                  state,
			Since:                  "1.0.2",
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
				{ID: "a", ForeignKeys: []usecase.ForeignKeyOutput{line("fk", "b", false), line("gone", "b", true)}},
			},
			Unchanged: []usecase.DiagramTableOutput{
				{ID: "b", ForeignKeys: []usecase.ForeignKeyOutput{line("in", "a", false)}},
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
			`"tableSchema":"public","tableName":"orders","referencedTableSchema":"billing",` +
			`"referencedTableName":"customers","state":"` + state +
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

// ER 図「全体」に線を描くか（ER 図の線の inFull）と、リレーション定義の画面の行を押せるか（drawn）は、同じ規則で決める。
// 描くのは、消していないテーブルから出て、版で消えておらず、指す先のテーブルが全体にある外部キーだけ。
func TestWriterWriteDrawnInFull(t *testing.T) {
	t.Parallel()

	line := func(key, target string, dropped bool) usecase.ForeignKeyOutput {
		return usecase.ForeignKeyOutput{Key: key, Table: target, Dropped: dropped, State: "confirmed"}
	}
	vs := []usecase.VersionOutput{{
		Version: "1.0.2",
		Diagram: []usecase.DiagramTableOutput{
			{ID: "orders", Status: "changed", ForeignKeys: []usecase.ForeignKeyOutput{
				line("live", "customers", false),
				line("gone", "customers", true),
				line("toDropped", "legacy", false),
				line("toMissing", "nowhere", false),
			}},
			{ID: "legacy", Status: "dropped", ForeignKeys: []usecase.ForeignKeyOutput{
				line("fromDropped", "customers", false),
			}},
		},
		Unchanged: []usecase.DiagramTableOutput{
			{ID: "customers", Status: "unchanged", ForeignKeys: []usecase.ForeignKeyOutput{
				line("toChanged", "orders", false),
			}},
		},
	}}

	want := map[string]bool{
		"live": true, "gone": false, "toDropped": false, "toMissing": false, "fromDropped": false, "toChanged": true,
	}
	for key := range want {
		vs[0].Relations = append(vs[0].Relations, usecase.RelationOutput{Key: key, State: "confirmed"})
	}

	out := write(t, vs)

	er := readData(t, filepath.Join(out, "index.html"))
	inFull := map[string]bool{}

	for _, d := range append(er.Diagram, er.Unchanged...) {
		for _, fk := range d.ForeignKeys {
			inFull[fk.Key] = fk.InFull
		}
	}

	drawn := map[string]bool{}
	for _, r := range readData(t, filepath.Join(out, "relations.html")).Relations {
		drawn[r.Key] = r.Drawn
	}

	if !maps.Equal(inFull, want) {
		t.Errorf("ER 図の線の inFull = %v, want %v", inFull, want)
	}

	if !maps.Equal(drawn, want) {
		t.Errorf("一覧の drawn = %v, want %v", drawn, want)
	}
}
