// Package sitefs は、書き出すサイトをファイルとして置く。
package sitefs

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var errVersionFileName = errors.New("sitefs: version is not a safe file name")

var versionPattern = regexp.MustCompile(`^\d+(?:[._]\d+)*$`)

const (
	dirPerm  = 0o750
	filePerm = 0o644
)

// site は、どのサイトにも同じものを置くファイル。assets は web/ を Vite で作ったもの（task web:build）、
// fonts は PlemolJP の公式の配布物とその使用許諾。
//
//go:embed site
var site embed.FS

// page は、画面の HTML の雛形。画面のデータは JSON で埋め、assets/erv.js が読んで描く。
// file:// で開けるよう、ES モジュールではなく普通の script で読む（#15）。
// html/template は application/json の script の中の値を JSON にし、< などを < にするので、値が script を閉じない。
var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="ja">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} | erv</title>
<link rel="stylesheet" href="fonts/fonts.css">
<link rel="stylesheet" href="assets/erv.css">
</head>
<body>
<div id="root"></div>
<script id="erv-data" type="application/json">{{.Data}}</script>
<script src="assets/erv.js"></script>
</body>
</html>
`))

var _ usecase.SiteWriter = (*Writer)(nil)

// Writer はサイトを書き出す。
type Writer struct{}

// pageData は、1 つの画面の HTML に埋めるデータ。web/src/page-data.ts の PageData と同じ形。
type pageData struct {
	Screen  string `json:"screen"`
	Version string `json:"version,omitempty"`
	Prev    string `json:"prev,omitempty"`
	Next    string `json:"next,omitempty"`
	Links   links  `json:"links"`
	// Diagram は、ER 図「差分のみ」に出すテーブル。無ければ省く。
	Diagram []diagramTable `json:"diagram,omitempty"`
	// Versions は、版の一覧に出す全部の版。古い順に並ぶ。ER 図の画面だけが持ち、版が無ければ省く。
	Versions []versionItem `json:"versions,omitempty"`
	// Panel は、右の版の説明のパネルに出すもの。版の ER 図の画面だけが持ち、版が無ければ省く。
	Panel *panel `json:"panel,omitempty"`
	// Unchanged は、ER 図「全体」に Diagram と合わせて出す、版で変わっていないテーブル。無ければ省く。
	Unchanged []diagramTable `json:"unchanged,omitempty"`
	// Groups は、ER 図「全体」の帯と枠。全部の版の画面が同じものを持つ。無ければ省く。
	Groups []diagramGroup `json:"groups,omitempty"`
	// TenantColumns は、設定にテナントの列の型があるか。版の ER 図の画面だけが持ち、無ければ省く。
	TenantColumns bool `json:"tenantColumns,omitempty"`
	// History は、変更履歴に出す全部の版。古い順に並ぶ。変更履歴の画面だけが持ち、版が無ければ省く。
	History []historyVersion `json:"history,omitempty"`
	// SQLFlows は、SQL の動きの画面に出す SQL。設定に書いた順に並ぶ。SQL の動きの画面だけが持ち、無ければ省く。
	SQLFlows []sqlFlow `json:"sqlFlows,omitempty"`
	// Relations・RelationCounts は、リレーション定義の画面に出す最後の版の関連と状態ごとの数。その画面だけが持ち、関連が無ければ Relations を省く。
	Relations      []relationRow   `json:"relations,omitempty"`
	RelationCounts *relationCounts `json:"relationCounts,omitempty"`
}

// historyVersion は、web/src/page-data.ts の HistoryVersion と同じ形。配列は空でも null にしない。
type historyVersion struct {
	Version     string          `json:"version"`
	Href        string          `json:"href"`
	Description string          `json:"description"`
	Changes     []historyChange `json:"changes"`
	Data        []historyData   `json:"data"`
}

// historyChange は、web/src/page-data.ts の HistoryChange と同じ形。Schema・Table は変わったもののテーブルで、
// テーブルに属さないもの（列挙型・シーケンス・関数・拡張）では空。Label は画面に出す変わったもの。
type historyChange struct {
	Kind   string `json:"kind"`
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Name   string `json:"name"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// historyData は、web/src/page-data.ts の HistoryData と同じ形。TableLabel は画面に出すテーブルの名前。
// テーブルが分からなければ Schema・Table・TableLabel は空、行数が分からなければ Rows は null。
type historyData struct {
	Kind       string `json:"kind"`
	Schema     string `json:"schema"`
	Table      string `json:"table"`
	TableLabel string `json:"tableLabel"`
	Rows       *int64 `json:"rows"`
}

// diagramGroup は、web/src/page-data.ts の DiagramGroup と同じ形。
type diagramGroup struct {
	Name   string        `json:"name"`
	Tables []diagramSlot `json:"tables"`
}

type diagramSlot struct {
	ID              string `json:"id"`
	KeyRows         int    `json:"keyRows"`
	AllRows         int    `json:"allRows"`
	KeyRowsNoTenant int    `json:"keyRowsNoTenant"`
	AllRowsNoTenant int    `json:"allRowsNoTenant"`
}

// panel は、web/src/page-data.ts の Panel と同じ形。テーブルごとの変更は diagram の changes にある。
type panel struct {
	File        string `json:"file"`
	Description string `json:"description"`
	// ObjectChanges は、テーブルに属さないもの（列挙型・シーケンス・関数・拡張）の変更。空でも null にしない。
	ObjectChanges []change `json:"objectChanges"`
}

// change は、web/src/page-data.ts の Change と同じ形。
type change struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// versionItem は、web/src/page-data.ts の VersionItem と同じ形。
type versionItem struct {
	Version string  `json:"version"`
	Href    string  `json:"href"`
	Summary summary `json:"summary"`
}

type summary struct {
	Schema string `json:"schema"`
	Tables int    `json:"tables"`
	Data   string `json:"data"`
}

// diagramTable は、web/src/page-data.ts の DiagramTable と同じ形。配列は空でも null にしない。
type diagramTable struct {
	ID           string          `json:"id"`
	Schema       string          `json:"schema"`
	Name         string          `json:"name"`
	Label        string          `json:"label"`
	Comment      string          `json:"comment"`
	Kind         string          `json:"kind"`
	Status       string          `json:"status"`
	Data         string          `json:"data"`
	Columns      []diagramColumn `json:"columns"`
	AddedIndexes []diagramIndex  `json:"addedIndexes"`
	IndexChanged bool            `json:"indexChanged"`
	ForeignKeys  []foreignKey    `json:"foreignKeys"`
	Constraints  int             `json:"constraints"`
	Triggers     []trigger       `json:"triggers"`
	Changes      []change        `json:"changes"`
}

type diagramColumn struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	PrimaryKey bool   `json:"primaryKey"`
	ForeignKey bool   `json:"foreignKey"`
	Change     string `json:"change"`
	TypeBefore string `json:"typeBefore"`
	InKeys     bool   `json:"inKeys"`
	Tenant     bool   `json:"tenant"`
}

type diagramIndex struct {
	Name string   `json:"name"`
	Keys []string `json:"keys"`
}

type trigger struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

type foreignKey struct {
	// Key は、線の関連の鍵（usecase.ForeignKeyOutput.Key）。リレーション定義の画面の行から、ER 図で選ぶ線を探すのに使う。
	Key                    string   `json:"key"`
	Columns                []string `json:"columns"`
	ColumnLabels           []string `json:"columnLabels"`
	Table                  string   `json:"table"`
	ReferencedColumns      []string `json:"referencedColumns"`
	ReferencedColumnLabels []string `json:"referencedColumnLabels"`
	Referencing            string   `json:"referencing"`
	Referenced             string   `json:"referenced"`
	Dropped                bool     `json:"dropped"`
	// InFull は、ER 図「全体」にこの線を描くか（drawnInFull）。
	InFull bool   `json:"inFull"`
	State  string `json:"state"`
	// Detail は、ER 図で線を選んだときに出す詳細（#29）。詳細を出さない線（版で消えた外部キーなど）では省く。
	Detail *relationDetail `json:"detail,omitempty"`
}

type relationDetail struct {
	Inference string   `json:"inference"`
	Grounds   []string `json:"grounds"`
	Since     string   `json:"since"`
	// Requests は、「確認済みにする」「除外する」でコピーする依頼文（#30）。頼めない操作は含まない。
	Requests    []recordRequest `json:"requests"`
	RecordNotes []string        `json:"recordNotes"`
}

type recordRequest struct {
	Action string `json:"action"`
	Text   string `json:"text"`
}

type links struct {
	ER        string `json:"er"`
	Relations string `json:"relations"`
	History   string `json:"history"`
	SQLFlow   string `json:"sqlFlow"`
}

type file struct {
	name  string
	title string
	data  pageData
}

var siteLinks = links{
	ER:        "index.html",
	Relations: "relations.html",
	History:   "history.html",
	SQLFlow:   "sql-flow.html",
}

// NewWriter は Writer を作る。
func NewWriter() *Writer {
	return &Writer{}
}

// Write は site.OutputPath に、画面の HTML と、画面が読む JS・CSS・フォントを書き出す。
// 同じ名前のファイルは上書きし、ほかのファイルには触れない。
func (*Writer) Write(_ context.Context, s usecase.Site) error {
	pages, err := files(s)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(s.OutputPath, dirPerm); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	if err := copyStatic(s.OutputPath); err != nil {
		return err
	}

	for _, f := range pages {
		b, err := render(f)
		if err != nil {
			return err
		}

		if err := writeFile(filepath.Join(s.OutputPath, f.name), b); err != nil {
			return err
		}
	}

	return nil
}

func erFileName(version string) (string, error) {
	if !versionPattern.MatchString(version) {
		return "", fmt.Errorf("%w: %q", errVersionFileName, version)
	}

	return "er-" + version + ".html", nil
}

func files(site usecase.Site) ([]file, error) {
	versions, tenantColumns := site.Versions, site.TenantColumns

	names := make([]string, len(versions))
	for i, v := range versions {
		name, err := erFileName(v.Version)
		if err != nil {
			return nil, err
		}

		names[i] = name
	}

	erFiles := make(map[string]string, len(versions))
	for i, v := range versions {
		erFiles[v.Version] = names[i]
	}

	list := make([]versionItem, 0, len(versions))
	for i, v := range versions {
		list = append(list, versionItem{
			Version: v.Version, Href: names[i],
			Summary: summary{Schema: v.SchemaSummary, Tables: v.SummaryTables, Data: v.DataSummary},
		})
	}

	bands := groups(site.Groups)

	erPage := func(i int) pageData {
		full := fullTableIDs(versions[i])

		d := pageData{
			Screen:   "er",
			Version:  versions[i].Version,
			Links:    siteLinks,
			Diagram:  diagram(versions[i].Diagram, full),
			Versions: list,
			Panel: &panel{
				File:          versions[i].File,
				Description:   versions[i].Description,
				ObjectChanges: changes(versions[i].ObjectChanges),
			},
			Unchanged:     diagram(versions[i].Unchanged, full),
			Groups:        bands,
			TenantColumns: tenantColumns,
		}
		if i > 0 {
			d.Prev = names[i-1]
		}

		if i < len(versions)-1 {
			d.Next = names[i+1]
		}

		return d
	}

	out := make([]file, 0, len(versions))
	for i, v := range versions {
		out = append(out, file{name: names[i], title: "ER 図 " + v.Version, data: erPage(i)})
	}

	index := file{name: siteLinks.ER, title: "ER 図", data: pageData{Screen: "er", Links: siteLinks}}
	if last := len(versions) - 1; last >= 0 {
		index = file{name: siteLinks.ER, title: "ER 図 " + versions[last].Version, data: erPage(last)}
	}

	return append(out,
		index,
		file{name: siteLinks.Relations, title: "リレーション定義", data: relationsPage(versions)},
		file{name: siteLinks.History, title: "変更履歴", data: pageData{
			Screen: "history", Links: siteLinks, History: history(versions, names),
		}},
		file{name: siteLinks.SQLFlow, title: "SQL の動き", data: pageData{
			Screen: "sqlFlow", Links: siteLinks, SQLFlows: sqlFlows(site.SQLFlows, erFiles),
		}},
	), nil
}

// history は、変更履歴に出す版を古い順に並べる。names は版ごとの ER 図のファイル。
func history(versions []usecase.VersionOutput, names []string) []historyVersion {
	out := make([]historyVersion, 0, len(versions))

	for i, v := range versions {
		h := historyVersion{
			Version: v.Version, Href: names[i], Description: v.Description,
			Changes: make([]historyChange, 0, len(v.Changes)),
			Data:    make([]historyData, 0, len(v.DataChanges)),
		}

		for _, c := range v.Changes {
			h.Changes = append(h.Changes, historyChange{
				Kind: c.Kind, Schema: c.TableSchema, Table: c.TableName, Name: c.Name, Label: c.Label,
				Before: c.Before, After: c.After,
			})
		}

		for _, d := range v.DataChanges {
			row := historyData{Kind: d.Kind, Schema: d.TableSchema, Table: d.TableName, TableLabel: d.TableLabel}
			if d.Rows > 0 {
				row.Rows = &d.Rows
			}

			h.Data = append(h.Data, row)
		}

		out = append(out, h)
	}

	return out
}

func groups(gs []usecase.DiagramGroupOutput) []diagramGroup {
	out := make([]diagramGroup, 0, len(gs))

	for _, g := range gs {
		d := diagramGroup{Name: g.Name, Tables: make([]diagramSlot, 0, len(g.Tables))}
		for _, s := range g.Tables {
			d.Tables = append(d.Tables, diagramSlot{
				ID: s.ID, KeyRows: s.KeyRows, AllRows: s.AllRows,
				KeyRowsNoTenant: s.KeyRowsNoTenant, AllRowsNoTenant: s.AllRowsNoTenant,
			})
		}

		out = append(out, d)
	}

	return out
}

// diagram は、tables を画面のデータにする。full は版の fullTableIDs で、線を全体に描くか（drawnInFull）を決めるのに使う。
func diagram(tables []usecase.DiagramTableOutput, full map[string]bool) []diagramTable {
	out := make([]diagramTable, 0, len(tables))

	for _, t := range tables {
		d := diagramTable{
			ID:           t.ID,
			Schema:       t.Schema,
			Name:         t.Name,
			Label:        t.Label,
			Comment:      t.Comment,
			Kind:         t.Kind,
			Status:       t.Status,
			Data:         t.Data,
			Columns:      make([]diagramColumn, 0, len(t.Columns)),
			AddedIndexes: make([]diagramIndex, 0, len(t.AddedIndexes)),
			IndexChanged: t.IndexChanged,
			ForeignKeys:  make([]foreignKey, 0, len(t.ForeignKeys)),
			Constraints:  t.Constraints,
			Triggers:     make([]trigger, 0, len(t.Triggers)),
			Changes:      changes(t.Changes),
		}

		for _, c := range t.Columns {
			d.Columns = append(d.Columns, diagramColumn(c))
		}

		for _, tr := range t.Triggers {
			d.Triggers = append(d.Triggers, trigger(tr))
		}

		for _, ix := range t.AddedIndexes {
			d.AddedIndexes = append(d.AddedIndexes, diagramIndex{Name: ix.Name, Keys: nonNil(ix.Keys)})
		}

		for _, fk := range t.ForeignKeys {
			d.ForeignKeys = append(d.ForeignKeys, foreignKey{
				Key:                    fk.Key,
				Columns:                nonNil(fk.Columns),
				ColumnLabels:           nonNil(fk.ColumnLabels),
				Table:                  fk.Table,
				ReferencedColumns:      nonNil(fk.ReferencedColumns),
				ReferencedColumnLabels: nonNil(fk.ReferencedColumnLabels),
				Referencing:            fk.Referencing,
				Referenced:             fk.Referenced,
				Dropped:                fk.Dropped,
				InFull:                 drawnInFull(full, t, fk),
				State:                  fk.State,
				Detail:                 newRelationDetail(fk.Detail),
			})
		}

		out = append(out, d)
	}

	return out
}

func changes(cs []usecase.ChangeOutput) []change {
	out := make([]change, 0, len(cs))
	for _, c := range cs {
		out = append(out, change{Kind: c.Kind, Name: c.Name, Label: c.Label, Before: c.Before, After: c.After})
	}

	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}

// copyStatic は、埋め込んだ site の中身を out に写す。os.CopyFS は既にあるファイルを上書きしないので、自分で写す。
func copyStatic(out string) error {
	err := fs.WalkDir(site, "site", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, relErr := filepath.Rel("site", filepath.FromSlash(name))
		if relErr != nil {
			return fmt.Errorf("static %s: %w", name, relErr)
		}

		dst := filepath.Join(out, rel)
		if d.IsDir() {
			if mkErr := os.MkdirAll(dst, dirPerm); mkErr != nil {
				return fmt.Errorf("create %s: %w", dst, mkErr)
			}

			return nil
		}

		b, readErr := site.ReadFile(name)
		if readErr != nil {
			return fmt.Errorf("static %s: %w", name, readErr)
		}

		return writeFile(dst, b)
	})
	if err != nil {
		return fmt.Errorf("copy static files: %w", err)
	}

	return nil
}

func render(f file) ([]byte, error) {
	var buf bytes.Buffer

	err := page.Execute(&buf, struct {
		Title string
		Data  pageData
	}{Title: f.title, Data: f.data})
	if err != nil {
		return nil, fmt.Errorf("render %s: %w", f.name, err)
	}

	return buf.Bytes(), nil
}

func writeFile(name string, b []byte) error {
	if err := os.WriteFile(name, b, filePerm); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

func newRelationDetail(d *usecase.RelationDetailOutput) *relationDetail {
	if d == nil {
		return nil
	}

	requests := make([]recordRequest, 0, len(d.Requests))
	for _, q := range d.Requests {
		requests = append(requests, recordRequest(q))
	}

	return &relationDetail{
		Inference: d.Inference, Grounds: nonNil(d.Grounds), Since: d.Since,
		Requests: requests, RecordNotes: nonNil(d.RecordNotes),
	}
}
