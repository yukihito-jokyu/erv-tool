package sitefs

import (
	"path/filepath"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

func TestWriterWriteSQLFlows(t *testing.T) {
	t.Parallel()

	seven, eleven := "7", "11"
	one := 1
	flow := usecase.SQLFlowOutput{
		Name: "q", Version: "2", SQL: "SELECT c.id\nFROM customers c", Params: []*string{&seven, nil},
		ParamMarker: "$", ResultRowCount: &one,
		Sources: []usecase.SQLSourceOutput{{Relation: "customers", Alias: "c", Columns: []string{"id"}}},
		Stages: []usecase.SQLStageOutput{{
			Kind: "order", Clause: "ORDER BY c.id LIMIT 1", Joined: -1, FirstLine: 2, LastLine: 2,
			Order: &usecase.SQLOrderOutput{Keys: []usecase.SQLOrderKeyOutput{{Expr: "c.id"}}, Limit: "1"},
			Cards: []usecase.SQLCardOutput{{
				Kind: "result", Source: -1, Total: 2,
				Columns: []usecase.SQLColumnOutput{{Source: -1, Name: "id"}},
				Rows: []usecase.SQLCardRowOutput{
					{Values: []*string{&eleven}, State: "plain"},
					{Values: []*string{nil}, State: "dropped", Drop: "outside-limit", Clause: "LIMIT 1"},
				},
			}},
		}},
	}
	unsplit := usecase.SQLFlowOutput{
		Name: "m", Version: "9", SQL: "SELECT 1", ParamMarker: "?", Unsplit: "rejected",
	}
	billed, placed := "billed", "placed"
	update := usecase.SQLFlowOutput{
		Name: "u", Version: "2", SQL: "UPDATE t SET s = 'billed'", ParamMarker: "$", ResultRowCount: &one,
		Stages: []usecase.SQLStageOutput{{
			Kind: "update", Clause: "s = 'billed'", Joined: -1, FirstLine: 1, LastLine: 1,
			Cards: []usecase.SQLCardOutput{{
				Kind: "result", Source: -1, Total: 1, Columns: []usecase.SQLColumnOutput{{Source: 0, Name: "s"}},
				Rows: []usecase.SQLCardRowOutput{
					{Values: []*string{&billed}, State: "updated", Before: []*string{&placed}, Changed: []int{0}},
				},
			}},
		}},
	}

	union := usecase.SQLFlowOutput{
		Name: "n", Version: "2", SQL: "SELECT 1 UNION SELECT 2", ParamMarker: "$", ResultRowCount: &one,
		Stages: []usecase.SQLStageOutput{{Kind: "combine", Clause: "UNION", Joined: -1, FirstLine: 1, LastLine: 1}},
		Parts: []usecase.SQLFlowPartOutput{{
			Kind: "arm", FirstLine: 1, LastLine: 1,
			Stages: []usecase.SQLStageOutput{{Kind: "select", Clause: "1", Joined: -1, FirstLine: 1, LastLine: 1}},
		}},
	}

	tests := []struct {
		name  string
		flows []usecase.SQLFlowOutput
		want  string
	}{
		{
			name:  "書き換えた行は、書き換える前の値と変わった列を持つ",
			flows: []usecase.SQLFlowOutput{update},
			want: `[{"name":"u","version":"2","erHref":"er-2.html","sql":"UPDATE t SET s = 'billed'","params":[],` +
				`"paramMarker":"$","resultRowCount":1,"sources":[],` +
				`"stages":[{"kind":"update","clause":"s = 'billed'","joined":-1,"firstLine":1,"lastLine":1,` +
				`"columns":[],"cards":[{"kind":"result","source":-1,"columns":[{"source":0,"name":"s"}],` +
				`"rows":[{"values":["billed"],"state":"updated","before":["placed"],"changed":[0]}],"total":1}]}]}]`,
		},
		{
			name:  "SQL の動きの画面だけが、段階とカードを持ち、版の ER 図へのリンクを付ける",
			flows: []usecase.SQLFlowOutput{flow, unsplit},
			want: `[{"name":"q","version":"2","erHref":"er-2.html","sql":"SELECT c.id\nFROM customers c",` +
				`"params":["7",null],"paramMarker":"$","resultRowCount":1,` +
				`"sources":[{"relation":"customers","alias":"c","columns":["id"]}],` +
				`"stages":[{"kind":"order","clause":"ORDER BY c.id LIMIT 1","joined":-1,"firstLine":2,` +
				`"lastLine":2,"columns":[],"order":{"keys":[{"expr":"c.id","desc":false}],"limit":"1","offset":""},` +
				`"cards":[{"kind":"result","source":-1,"columns":[{"source":-1,"name":"id"}],` +
				`"rows":[{"values":["11"],"state":"plain"},` +
				`{"values":[null],"state":"dropped","drop":"outside-limit","clause":"LIMIT 1"}],"total":2}]}]},` +
				`{"name":"m","version":"9","sql":"SELECT 1","params":[],"paramMarker":"?","unsplit":"rejected",` +
				`"resultRowCount":null,"sources":[],"stages":[]}]`,
		},
		{
			name:  "CTE と腕は、部分として段階を持つ",
			flows: []usecase.SQLFlowOutput{union},
			want: `[{"name":"n","version":"2","erHref":"er-2.html","sql":"SELECT 1 UNION SELECT 2","params":[],` +
				`"paramMarker":"$","resultRowCount":1,"sources":[],` +
				`"stages":[{"kind":"combine","clause":"UNION","joined":-1,` +
				`"firstLine":1,"lastLine":1,"columns":[],"cards":[]}],` +
				`"parts":[{"kind":"arm","name":"","firstLine":1,"lastLine":1,"sources":[],` +
				`"stages":[{"kind":"select","clause":"1","joined":-1,"firstLine":1,"lastLine":1,"columns":[],` +
				`"cards":[]}]}]}]`,
		},
		{name: "SQL の動きが無ければ省く"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := t.TempDir()
			site := usecase.Site{
				OutputPath: out, Versions: []usecase.VersionOutput{{Version: "1"}, {Version: "2"}}, SQLFlows: tt.flows,
			}

			if err := NewWriter().Write(t.Context(), site); err != nil {
				t.Fatalf("Write: %v", err)
			}

			if got := rawField(t, filepath.Join(out, "sql-flow.html"), "sqlFlows"); got != tt.want {
				t.Errorf("sqlFlows =\n%s\nwant\n%s", got, tt.want)
			}

			if got := rawField(t, filepath.Join(out, "er-2.html"), "sqlFlows"); got != "" {
				t.Errorf("er-2.html sqlFlows = %s, want none", got)
			}
		})
	}
}
