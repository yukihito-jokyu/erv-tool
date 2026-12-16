package sitefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	dataPattern = regexp.MustCompile(`(?s)<script id="erv-data" type="application/json">(.*?)</script>`)
	refPattern  = regexp.MustCompile(`(?:href|src)="([^"]*)"|url\("?([^")]*)"?\)`)
)

func TestWriterWritePages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		versions []usecase.VersionOutput
		want     map[string]string
	}{
		{
			name: "版が無ければ index.html だけ",
			want: map[string]string{"index.html": "  "},
		},
		{
			name:     "版が 1 つなら前も次も無い",
			versions: versions("1"),
			want:     map[string]string{"er-1.html": "1  ", "index.html": "1  "},
		},
		{
			name:     "版ごとに前と次の版を指し、最新の版を index.html にも置く",
			versions: versions("1_0_15", "1_0_16", "1_0_22"),
			want: map[string]string{
				"er-1_0_15.html": "1_0_15  er-1_0_16.html",
				"er-1_0_16.html": "1_0_16 er-1_0_15.html er-1_0_22.html",
				"er-1_0_22.html": "1_0_22 er-1_0_16.html ",
				"index.html":     "1_0_22 er-1_0_16.html ",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pages := readPages(t, write(t, tt.versions))

			got := map[string]string{}

			for name, d := range pages {
				if d.Links != siteLinks {
					t.Errorf("%s: links = %+v, want %+v", name, d.Links, siteLinks)
				}

				if d.Screen == "er" {
					got[name] = strings.Join([]string{d.Version, d.Prev, d.Next}, " ")
				}
			}

			if !maps.Equal(got, tt.want) {
				t.Errorf("er pages = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWriterWriteOpensOffline(t *testing.T) {
	t.Parallel()

	root, err := os.OpenRoot(write(t, versions("1", "2")))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = root.Close() })

	refs := slices.Concat(dataRefs(t, root.FS()), fileRefs(t, root.FS()))
	if len(refs) == 0 {
		t.Fatal("no references found")
	}

	for _, r := range refs {
		if strings.Contains(r.to, ":") || strings.HasPrefix(r.to, "/") {
			t.Errorf("%s: %q is not a relative path in the folder", r.from, r.to)

			continue
		}

		target := path.Join(path.Dir(r.from), r.to)
		if info, err := fs.Stat(root.FS(), target); err != nil || info.IsDir() {
			t.Errorf("%s: %q does not point to a file: %v", r.from, r.to, err)
		}
	}
}

func TestWriterWriteFontLicense(t *testing.T) {
	t.Parallel()

	out := write(t, nil)

	tests := []struct {
		file string
		want []string
	}{
		{file: "LICENSE", want: []string{`Reserved Font Name "PlemolJP"`, "SIL OPEN FONT LICENSE Version 1.1"}},
		{file: "LICENSE_IBM-Plex", want: []string{`Reserved Font Name "Plex"`, "SIL OPEN FONT LICENSE Version 1.1"}},
		{file: "LICENSE_Hack", want: []string{"Source Foundry Authors", "MIT License", "Bitstream Vera License"}},
	}
	for _, tt := range tests {
		b, err := os.ReadFile(filepath.Join(out, "fonts", tt.file))
		if err != nil {
			t.Fatalf("read %s: %v", tt.file, err)
		}

		for _, w := range tt.want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s does not contain %q", tt.file, w)
			}
		}
	}
}

func TestWriterWriteOutputDir(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		prepare  func(t *testing.T, out string)
		wantErr  error
		wantKept map[string]string
	}{
		{name: "フォルダが無ければ作る", prepare: func(*testing.T, string) {}},
		{
			name: "前に書き出したファイルは上書きし、ほかのファイルは残す",
			prepare: func(t *testing.T, out string) {
				t.Helper()
				writeFiles(t, out, map[string]string{"index.html": "old", "notes.txt": "old"})
			},
			wantKept: map[string]string{"notes.txt": "old"},
		},
		{
			name: "同じ名前のファイルがあれば誤り",
			prepare: func(t *testing.T, out string) {
				t.Helper()
				writeFiles(t, filepath.Dir(filepath.Dir(out)), map[string]string{"a": ""})
			},
			wantErr: syscall.ENOTDIR,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := filepath.Join(t.TempDir(), "a", "site")
			tt.prepare(t, out)

			err := NewWriter().Write(t.Context(), usecase.Site{OutputPath: out, Versions: versions("1")})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if tt.wantErr != nil {
				return
			}

			if d := readPages(t, out)["index.html"]; d.Version != "1" {
				t.Errorf("index.html version = %q, want 1", d.Version)
			}

			assertFiles(t, out, tt.wantKept)
		})
	}
}

func TestWriterWriteRejectsUnsafeVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
	}{
		{name: "空", version: ""},
		{name: "上のフォルダを指す", version: "../1"},
		{name: "フォルダの区切りを含む", version: "1/2"},
		{name: "区切りが続く", version: "1..2"},
		{name: "数でない", version: "v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := filepath.Join(t.TempDir(), "site")

			err := NewWriter().Write(t.Context(), usecase.Site{OutputPath: out, Versions: versions("1", tt.version)})
			if !errors.Is(err, errVersionFileName) {
				t.Fatalf("err = %v, want %v", err, errVersionFileName)
			}

			if _, statErr := os.Stat(out); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("output dir: stat err = %v, want not exist", statErr)
			}
		})
	}
}

type ref struct {
	from string
	to   string
}

// ER 図の画面のデータの diagram は、web/src/page-data.ts の DiagramTable と同じ形にする。テーブルの中の配列は空でも配列にする。
func TestWriterWriteDiagram(t *testing.T) {
	t.Parallel()

	orders := usecase.DiagramTableOutput{
		ID:      `"public"."orders"`,
		Schema:  "public",
		Name:    "orders",
		Label:   "orders",
		Comment: "注文",
		Kind:    "table",
		Status:  "changed",
		Columns: []usecase.DiagramColumnOutput{
			{Name: "id", Type: "bigint", PrimaryKey: true, InKeys: true},
			{Name: "customer_id", Type: "bigint", ForeignKey: true, InKeys: true},
			{Name: "amount", Type: "bigint", Change: "changed", TypeBefore: "integer", InKeys: true},
		},
		AddedIndexes: []usecase.DiagramIndexOutput{{Name: "ix_orders_amount", Keys: []string{"amount"}}},
		IndexChanged: true,
		ForeignKeys: []usecase.ForeignKeyOutput{
			{
				Key:     "k1",
				Columns: []string{"customer_id"}, ColumnLabels: []string{"customer_id"}, Table: `"public"."customers"`,
				ReferencedColumns: []string{"id"}, ReferencedColumnLabels: []string{"id"},
				Referencing: "zeroOrOne", Referenced: "one", Dropped: true, State: "confirmed",
			},
			{
				Key:     "k2",
				Columns: []string{"invoice_id"}, ColumnLabels: []string{"invoice_id"}, Table: `"public"."invoices"`,
				ReferencedColumns: []string{"id"}, ReferencedColumnLabels: []string{"id"},
				Referencing: "many", Referenced: "zeroOrOne", State: "inferred",
				Detail: &usecase.RelationDetailOutput{
					Inference: "列名 invoice_id から invoices を指すと推定", Since: "1.0.21",
					Requests:    []usecase.RecordRequestOutput{{Action: "confirm", Text: "依頼文"}},
					RecordNotes: []string{"記録ファイルで除外にしてあります"},
				},
			},
		},
		Constraints: 2,
		Triggers:    []usecase.TriggerOutput{{Name: "trg_orders_updated_at", Label: "orders.trg_orders_updated_at"}},
		Changes: []usecase.ChangeOutput{
			{
				Kind: "column_type_changed", Table: "public.orders", Name: "amount", Label: "orders.amount",
				Before: "integer", After: "bigint",
			},
			{Kind: "index_added", Table: "public.orders", Name: "ix_orders_amount", Label: "orders.ix_orders_amount"},
		},
	}
	categories := usecase.DiagramTableOutput{
		ID:     `"public"."categories"`,
		Schema: "public",
		Name:   "categories",
		Label:  "categories",
		Kind:   "view",
		Status: "data",
		Data:   "insert",
	}

	tests := []struct {
		name    string
		diagram []usecase.DiagramTableOutput
		want    string
	}{
		{
			name:    "列・足した索引・関連の線を持つ",
			diagram: []usecase.DiagramTableOutput{orders},
			want: `[{"id":"\"public\".\"orders\"","schema":"public","name":"orders","label":"orders","comment":"注文",` +
				`"kind":"table","status":"changed","data":"",` +
				`"columns":[` +
				`{"name":"id","type":"bigint","primaryKey":true,"foreignKey":false,"change":"","typeBefore":"",` +
				`"inKeys":true,"tenant":false},` +
				`{"name":"customer_id","type":"bigint","primaryKey":false,"foreignKey":true,"change":"",` +
				`"typeBefore":"","inKeys":true,"tenant":false},` +
				`{"name":"amount","type":"bigint","primaryKey":false,"foreignKey":false,"change":"changed",` +
				`"typeBefore":"integer","inKeys":true,"tenant":false}],` +
				`"addedIndexes":[{"name":"ix_orders_amount","keys":["amount"]}],"indexChanged":true,` +
				`"foreignKeys":[{"key":"k1","columns":["customer_id"],"columnLabels":["customer_id"],` +
				`"table":"\"public\".\"customers\"","referencedColumns":["id"],"referencedColumnLabels":["id"],` +
				`"referencing":"zeroOrOne","referenced":"one","dropped":true,"inFull":false,"state":"confirmed"},` +
				`{"key":"k2","columns":["invoice_id"],"columnLabels":["invoice_id"],` +
				`"table":"\"public\".\"invoices\"",` +
				`"referencedColumns":["id"],"referencedColumnLabels":["id"],` +
				`"referencing":"many","referenced":"zeroOrOne","dropped":false,"inFull":false,"state":"inferred",` +
				`"detail":{"inference":"列名 invoice_id から invoices を指すと推定","grounds":[],"since":"1.0.21",` +
				`"requests":[{"action":"confirm","text":"依頼文"}],"recordNotes":["記録ファイルで除外にしてあります"]}}],` +
				`"constraints":2,` +
				`"triggers":[{"name":"trg_orders_updated_at","label":"orders.trg_orders_updated_at"}],` +
				`"changes":[{"kind":"column_type_changed","name":"amount","label":"orders.amount",` +
				`"before":"integer","after":"bigint"},` +
				`{"kind":"index_added","name":"ix_orders_amount","label":"orders.ix_orders_amount",` +
				`"before":"","after":""}]}]`,
		},
		{
			name:    "無い列・索引・外部キーは空の配列にする",
			diagram: []usecase.DiagramTableOutput{categories},
			want: `[{"id":"\"public\".\"categories\"","schema":"public","name":"categories","label":"categories",` +
				`"comment":"",` +
				`"kind":"view","status":"data","data":"insert","columns":[],"addedIndexes":[],"indexChanged":false,` +
				`"foreignKeys":[],"constraints":0,"triggers":[],"changes":[]}]`,
		},
		{
			name: "変わったテーブルが無ければ diagram を省く",
			want: ``,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := write(t, []usecase.VersionOutput{{Version: "1", Diagram: tt.diagram}})

			for _, name := range []string{"er-1.html", "index.html"} {
				if got := rawDiagram(t, filepath.Join(out, name)); got != tt.want {
					t.Errorf("%s: diagram = %s, want %s", name, got, tt.want)
				}

				if got := rawField(t, filepath.Join(out, name), "tenantColumns"); got != "" {
					t.Errorf("%s: tenantColumns = %s, want omitted", name, got)
				}
			}
		})
	}
}

// ER 図の画面のデータの unchanged は版ごとの変わっていないテーブル、groups は全部の版の画面に同じものを置く帯と枠（#21）。
func TestWriterWriteFullDiagram(t *testing.T) {
	t.Parallel()

	tenants := usecase.DiagramTableOutput{
		ID:     `"public"."tenants"`,
		Schema: "public",
		Name:   "tenants",
		Label:  "tenants",
		Kind:   "table",
		Status: "unchanged",
		Columns: []usecase.DiagramColumnOutput{
			{Name: "id", Type: "bigint", PrimaryKey: true, InKeys: true},
			{Name: "tenant_id", Type: "bigint", Tenant: true},
		},
	}
	groups := []usecase.DiagramGroupOutput{
		{Name: "取引先", Tables: []usecase.DiagramSlotOutput{
			{ID: `"public"."customers"`, KeyRows: 3, AllRows: 8, KeyRowsNoTenant: 2, AllRowsNoTenant: 7},
		}},
		{Name: "未分類", Tables: []usecase.DiagramSlotOutput{
			{ID: `"public"."tenants"`, KeyRows: 1, AllRows: 2, KeyRowsNoTenant: 1, AllRowsNoTenant: 2},
		}},
	}

	out := t.TempDir()
	site := usecase.Site{
		OutputPath: out,
		Versions: []usecase.VersionOutput{
			{Version: "1"},
			{Version: "2", Unchanged: []usecase.DiagramTableOutput{tenants}},
		},
		Groups:        groups,
		TenantColumns: true,
	}

	if err := NewWriter().Write(t.Context(), site); err != nil {
		t.Fatalf("Write: %v", err)
	}

	wantGroups := `[{"name":"取引先","tables":[{"id":"\"public\".\"customers\"","keyRows":3,"allRows":8,` +
		`"keyRowsNoTenant":2,"allRowsNoTenant":7}]},` +
		`{"name":"未分類","tables":[{"id":"\"public\".\"tenants\"","keyRows":1,"allRows":2,` +
		`"keyRowsNoTenant":1,"allRowsNoTenant":2}]}]`
	wantTenants := `[{"id":"\"public\".\"tenants\"","schema":"public","name":"tenants","label":"tenants",` +
		`"comment":"","kind":"table",` +
		`"status":"unchanged","data":"","columns":[{"name":"id","type":"bigint","primaryKey":true,` +
		`"foreignKey":false,"change":"","typeBefore":"","inKeys":true,"tenant":false},` +
		`{"name":"tenant_id","type":"bigint","primaryKey":false,"foreignKey":false,"change":"","typeBefore":"",` +
		`"inKeys":false,"tenant":true}],"addedIndexes":[],"indexChanged":false,` +
		`"foreignKeys":[],"constraints":0,"triggers":[],"changes":[]}]`

	tests := []struct {
		page, unchanged string
	}{
		{page: "er-1.html", unchanged: ""},
		{page: "er-2.html", unchanged: wantTenants},
		{page: "index.html", unchanged: wantTenants},
	}
	for _, tt := range tests {
		name := filepath.Join(out, tt.page)
		if got := rawField(t, name, "groups"); got != wantGroups {
			t.Errorf("%s: groups = %s, want %s", tt.page, got, wantGroups)
		}

		if got := rawField(t, name, "unchanged"); got != tt.unchanged {
			t.Errorf("%s: unchanged = %s, want %s", tt.page, got, tt.unchanged)
		}

		if got := rawField(t, name, "tenantColumns"); got != "true" {
			t.Errorf("%s: tenantColumns = %s, want true", tt.page, got)
		}
	}
}

func TestWriterWriteVersionList(t *testing.T) {
	t.Parallel()

	vs := []usecase.VersionOutput{
		{Version: "1_0_15", SchemaSummary: "tablesAdded", SummaryTables: 9},
		{Version: "1_0_16", DataSummary: "insert"},
		{Version: "1_0_24"},
	}
	want := `[{"version":"1_0_15","href":"er-1_0_15.html","summary":{"schema":"tablesAdded","tables":9,"data":""}},` +
		`{"version":"1_0_16","href":"er-1_0_16.html","summary":{"schema":"","tables":0,"data":"insert"}},` +
		`{"version":"1_0_24","href":"er-1_0_24.html","summary":{"schema":"","tables":0,"data":""}}]`

	tests := []struct {
		name     string
		versions []usecase.VersionOutput
		want     map[string]string
	}{
		{
			name:     "ER 図の画面はどれも、全部の版を古い順に、ファイルと要約を付けて持つ",
			versions: vs,
			want: map[string]string{
				"er-1_0_15.html": want, "er-1_0_16.html": want, "er-1_0_24.html": want, "index.html": want,
				"relations.html": "", "history.html": "", "sql-flow.html": "",
			},
		},
		{
			name: "版が無ければ一覧を省く",
			want: map[string]string{"index.html": "", "relations.html": "", "history.html": "", "sql-flow.html": ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := write(t, tt.versions)

			for name, w := range tt.want {
				if got := rawField(t, filepath.Join(out, name), "versions"); got != w {
					t.Errorf("%s: versions = %s, want %s", name, got, w)
				}
			}
		})
	}
}

func TestWriterWritePanel(t *testing.T) {
	t.Parallel()

	vs := []usecase.VersionOutput{
		{
			Version: "1", File: "V1__create_functions.sql", Description: "関数を足す。\n2 行目",
			ObjectChanges: []usecase.ChangeOutput{
				{Kind: "function_added", Name: "public.set_updated_at()", Label: "public.set_updated_at()"},
				{Kind: "extension_changed", Name: "pgcrypto", Label: "pgcrypto", Before: "1.3", After: "1.4"},
			},
		},
		{Version: "2", File: "V2__no_comment.sql"},
	}
	first := `{"file":"V1__create_functions.sql","description":"関数を足す。\n2 行目","objectChanges":[` +
		`{"kind":"function_added","name":"public.set_updated_at()","label":"public.set_updated_at()",` +
		`"before":"","after":""},` +
		`{"kind":"extension_changed","name":"pgcrypto","label":"pgcrypto","before":"1.3","after":"1.4"}]}`
	second := `{"file":"V2__no_comment.sql","description":"","objectChanges":[]}`

	tests := []struct {
		name     string
		versions []usecase.VersionOutput
		want     map[string]string
	}{
		{
			name:     "版の ER 図の画面は、その版のファイル・説明・テーブルに属さない変更を持つ",
			versions: vs,
			want: map[string]string{
				"er-1.html": first, "er-2.html": second, "index.html": second,
				"relations.html": "", "history.html": "", "sql-flow.html": "",
			},
		},
		{
			name: "版が無ければパネルを省く",
			want: map[string]string{"index.html": ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := write(t, tt.versions)

			for name, w := range tt.want {
				if got := rawField(t, filepath.Join(out, name), "panel"); got != w {
					t.Errorf("%s: panel = %s, want %s", name, got, w)
				}
			}
		})
	}
}

// 変更履歴の画面のデータの history は、web/src/page-data.ts の HistoryVersion と同じ形にする。版は古い順に並べ、
// 変更とデータの変更は空でも配列にする。テーブルはスキーマと名前を分けて持ち、分からない行数は null にする。
func TestWriterWriteHistory(t *testing.T) {
	t.Parallel()

	vs := []usecase.VersionOutput{
		{
			Version: "1_0_19", Description: "操作の記録を残せるようにします。",
			Changes: []usecase.ChangeOutput{
				{
					Kind:        "table_added",
					Table:       "public.audit_logs",
					TableSchema: "public",
					TableName:   "audit_logs",
					Label:       "audit_logs",
				},
				{
					Kind: "column_renamed", Table: "public.contacts", TableSchema: "public", TableName: "contacts",
					Name: "phone", Label: "contacts.tel", Before: "tel", After: "phone",
				},
				{
					Kind: "function_changed", Name: "public.set_updated_at()", Label: "public.set_updated_at()",
					Before: "a", After: "b",
				},
			},
		},
		{
			Version: "1_0_20",
			DataChanges: []usecase.DataChangeOutput{
				{
					Kind:        "update",
					Table:       "public.a.b",
					TableSchema: "public",
					TableName:   "a.b",
					TableLabel:  `"a.b"`,
					Rows:        4,
				},
				{Kind: "delete"},
			},
		},
		{Version: "1_0_24"},
	}
	want := `[{"version":"1_0_19","href":"er-1_0_19.html","description":"操作の記録を残せるようにします。",` +
		`"changes":[{"kind":"table_added","schema":"public","table":"audit_logs","name":"","label":"audit_logs",` +
		`"before":"","after":""},` +
		`{"kind":"column_renamed","schema":"public","table":"contacts","name":"phone","label":"contacts.tel",` +
		`"before":"tel","after":"phone"},` +
		`{"kind":"function_changed","schema":"","table":"","name":"public.set_updated_at()",` +
		`"label":"public.set_updated_at()","before":"a","after":"b"}],` +
		`"data":[]},` +
		`{"version":"1_0_20","href":"er-1_0_20.html","description":"","changes":[],` +
		`"data":[{"kind":"update","schema":"public","table":"a.b","tableLabel":"\"a.b\"","rows":4},` +
		`{"kind":"delete","schema":"","table":"","tableLabel":"","rows":null}]},` +
		`{"version":"1_0_24","href":"er-1_0_24.html","description":"","changes":[],"data":[]}]`

	tests := []struct {
		name     string
		versions []usecase.VersionOutput
		want     map[string]string
	}{
		{
			name:     "変更履歴の画面だけが、全部の版の説明と変更を古い順に持つ",
			versions: vs,
			want: map[string]string{
				"history.html": want, "er-1_0_19.html": "", "index.html": "", "relations.html": "", "sql-flow.html": "",
			},
		},
		{
			name: "版が無ければ history を省く",
			want: map[string]string{"history.html": ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := write(t, tt.versions)

			for name, w := range tt.want {
				if got := rawField(t, filepath.Join(out, name), "history"); got != w {
					t.Errorf("%s: history = %s, want %s", name, got, w)
				}
			}
		})
	}
}

func versions(names ...string) []usecase.VersionOutput {
	out := make([]usecase.VersionOutput, 0, len(names))
	for _, n := range names {
		out = append(out, usecase.VersionOutput{Version: n})
	}

	return out
}

func write(t *testing.T, vs []usecase.VersionOutput) string {
	t.Helper()

	out := t.TempDir()
	if err := NewWriter().Write(t.Context(), usecase.Site{OutputPath: out, Versions: vs}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	return out
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	if err := os.MkdirAll(dir, dirPerm); err != nil {
		t.Fatal(err)
	}

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func assertFiles(t *testing.T, dir string, want map[string]string) {
	t.Helper()

	for name, content := range want {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != content {
			t.Errorf("%s = %q, %v, want %q", name, b, err, content)
		}
	}
}

func readPages(t *testing.T, out string) map[string]pageData {
	t.Helper()

	names, err := filepath.Glob(filepath.Join(out, "*.html"))
	if err != nil {
		t.Fatal(err)
	}

	pages := map[string]pageData{}
	for _, name := range names {
		pages[filepath.Base(name)] = readData(t, name)
	}

	for _, want := range []string{"history.html", "index.html", "relations.html", "sql-flow.html"} {
		if _, ok := pages[want]; !ok {
			t.Errorf("pages = %v, want %s", slices.Sorted(maps.Keys(pages)), want)
		}
	}

	return pages
}

func readData(t *testing.T, name string) pageData {
	t.Helper()

	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}

	return parseData(t, name, b)
}

func parseData(t *testing.T, name string, b []byte) pageData {
	t.Helper()

	m := dataPattern.FindSubmatch(b)
	if len(m) != 2 {
		t.Fatalf("%s: no erv-data", name)
	}

	var d pageData
	if err := json.Unmarshal(m[1], &d); err != nil {
		t.Fatalf("%s: erv-data %s: %v", name, m[1], err)
	}

	return d
}

func dataRefs(t *testing.T, fsys fs.FS) []ref {
	t.Helper()

	names, err := fs.Glob(fsys, "*.html")
	if err != nil {
		t.Fatal(err)
	}

	var refs []ref

	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}

		d := parseData(t, name, b)

		targets := []string{d.Links.ER, d.Links.Relations, d.Links.History, d.Links.SQLFlow, d.Prev, d.Next}
		for _, v := range d.Versions {
			targets = append(targets, v.Href)
		}

		for _, v := range d.History {
			targets = append(targets, v.Href)
		}

		for _, to := range targets {
			if to != "" {
				refs = append(refs, ref{from: name, to: to})
			}
		}
	}

	return refs
}

func fileRefs(t *testing.T, fsys fs.FS) []ref {
	t.Helper()

	var refs []ref

	err := fs.WalkDir(fsys, ".", func(name string, _ fs.DirEntry, err error) error {
		if err != nil || (path.Ext(name) != ".html" && path.Ext(name) != ".css") {
			return err
		}

		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}

		for _, m := range refPattern.FindAllStringSubmatch(string(b), -1) {
			refs = append(refs, ref{from: name, to: m[1] + m[2]})
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return refs
}

// rawDiagram は、name の画面のデータの diagram を、書き出したままの JSON で返す。無ければ空。
func rawDiagram(t *testing.T, name string) string {
	t.Helper()

	return rawField(t, name, "diagram")
}

func rawField(t *testing.T, name, key string) string {
	t.Helper()

	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}

	var raw map[string]json.RawMessage

	if err := json.Unmarshal(dataPattern.FindSubmatch(b)[1], &raw); err != nil {
		t.Fatal(err)
	}

	return string(raw[key])
}
