package domain

import (
	"cmp"
	"maps"
	"slices"
)

// DiagramTableUnchanged は、ER 図「全体」に出す、版で変わっていないテーブル。
const DiagramTableUnchanged DiagramTableStatus = "unchanged"

// DiagramRows は、ER 図の箱に出す列の決め方。
type DiagramRows string

const (
	// DiagramRowsKeys は「主キーと変更」。足したテーブルと消したテーブルはすべての列を出す。ほかは主キー・外部キーと
	// 変わった列だけを出し、残りを「ほか N 列」の 1 行にまとめる。
	DiagramRowsKeys DiagramRows = "keys"
	// DiagramRowsAll は「すべての列」。
	DiagramRowsAll DiagramRows = "all"
)

// UnchangedTables は、after のテーブルのうち shown に無いものを、版で変わっていないテーブルとして名前の順に返す。
// shown と合わせると、ER 図「全体」に出す版のテーブルになる。外部キーの制約の無い関連の線は、shown を作ったときの関連から決める。
func UnchangedTables(after Schema, shown DiffDiagram) []DiagramTable {
	in := map[TableName]bool{}
	for _, t := range shown.tables {
		in[t.table.name] = true
	}

	links := diagramLinks(shown.relations)
	ends := linkEnds(referencedColumns(after.tables), links)
	afterTables := indexBy(after.tables, Table.Name)

	var out []DiagramTable

	for _, t := range after.tables {
		if in[t.name] {
			continue
		}

		out = append(out, DiagramTable{
			table:  t,
			status: DiagramTableUnchanged,
			columns: diagramColumns(t, t.columns, func(Column) DiagramColumn {
				return DiagramColumn{}
			}),
			foreignKeys: withDetails(t, diagramForeignKeys(t), shown.relations),
			relations:   diagramRelations(t, links, afterTables),
			ends:        maps.Clone(ends[t.name]),
		})
	}

	return out
}

// InKeys は、列の表示が「主キーと変更」のとき、列 c を箱に出すかを返す。足したテーブルと消したテーブルはすべての列を、
// ほかは主キー・外部キーと変わった列と、関連の線が入る列（外部キーに指される列、版で消えた外部キーの列、外部キーの制約の無い
// 確認済みと推定の関連の両端の列）を出す。推定の関連を隠しても、その列は出したままにし、箱の高さを変えない。
// 画面はこの答えで列を絞るので、出す列の決まりはここにだけ置く。
func (t DiagramTable) InKeys(c DiagramColumn) bool {
	return t.status == DiagramTableAdded || t.status == DiagramTableDropped ||
		c.primaryKey || c.foreignKey || c.change != DiagramColumnUnchanged || t.ends[c.column.name]
}

// Shows は、列の表示 rows で、列 c を箱に出すかを返す。「主キーと変更」では InKeys の列だけを出す。hidden は「テナントの列」を
// 隠したときのテナントの列の型で、出すときはゼロ値を渡す。hidden.Hides の列は出さない。
func (t DiagramTable) Shows(c DiagramColumn, rows DiagramRows, hidden TenantColumns) bool {
	return (rows == DiagramRowsAll || t.InKeys(c)) && !hidden.Hides(c)
}

// RowCount は、箱に見出しの下の行がいくつあるかを返す。Shows で出す列の行・出さない列をまとめた「ほか N 列」の 1 行・
// 足した索引の行を数える。web/src/diff-layout.ts の visibleRows は、inKeys と tenant で絞った列を同じ形に並べる。
func (t DiagramTable) RowCount(rows DiagramRows, hidden TenantColumns) int {
	shown := 0

	for _, c := range t.columns {
		if t.Shows(c, rows, hidden) {
			shown++
		}
	}

	if shown < len(t.columns) {
		shown++
	}

	return shown + len(t.addedIndexes)
}

// DiagramSlots は、ER 図「全体」の箱の枠。全部の版を通して、どのテーブルをどの帯の何番目に置くかと、
// 箱の行の数の最大（消した版を除く）を決める。画面はこれで箱の場所を決めるので、版を切り替えても箱が動かない。
type DiagramSlots struct {
	groups []SlotGroup
}

// SlotGroup は、帯 1 つ。
type SlotGroup struct {
	name  string
	slots []DiagramSlot
}

// DiagramSlot は、テーブル 1 つの枠。
type DiagramSlot struct {
	table TableName
	rows  map[slotView]int
}

// slotView は、箱に出す列の決め方の 1 つ。tenants は「テナントの列」を出すか。
type slotView struct {
	rows    DiagramRows
	tenants bool
}

var slotViews = []slotView{
	{DiagramRowsKeys, false}, {DiagramRowsKeys, true}, {DiagramRowsAll, false}, {DiagramRowsAll, true},
}

// NewDiagramSlots は、版ごとの図のテーブル versions（版の順。版ごとに、差分のみのテーブルと UnchangedTables を合わせたもの）と、
// テーブルのグループ groups から枠を決める。行の数の最大は、列の表示と、tenants の列を出すか隠すかの組ごとに決める。帯は groups の順で、テーブルの無い帯は省き、どのグループにも合わないテーブルは
// 最後の未分類の帯に入れる。2 つ以上のグループに合うテーブルは、先に書いたグループに入れる。
// 帯の中は、初めて出た版の順、グループに書いた型の順、名前の順に並べる。
func NewDiagramSlots(groups []TableGroup, tenants TenantColumns, versions [][]DiagramTable) DiagramSlots {
	found := map[TableName]*slotEntry{}

	var order []*slotEntry

	for v, tables := range versions {
		for _, t := range tables {
			e, ok := found[t.table.name]
			if !ok {
				e = newSlotEntry(groups, t.table.name, v)
				found[t.table.name] = e
				order = append(order, e)
			}

			e.grow(t, tenants)
		}
	}

	slices.SortFunc(order, func(a, b *slotEntry) int {
		return cmp.Or(
			cmp.Compare(a.group, b.group),
			cmp.Compare(a.first, b.first),
			cmp.Compare(a.pattern, b.pattern),
			a.slot.table.compare(b.slot.table),
		)
	})

	return DiagramSlots{groups: bands(groups, order)}
}

// slotEntry は、枠 1 つと、それを並べる手がかり。group は groups の位置で、未分類は len(groups)。
type slotEntry struct {
	slot    DiagramSlot
	first   int
	group   int
	pattern int
}

// grow は、版のテーブル t の行の数で、枠の行の数の最大を、列の表示と tenants の列を出すか隠すかの組ごとに広げる。
// 全体の図は消した版のテーブルを出さないので、その版の行の数は枠の高さに入れない。
func (e *slotEntry) grow(t DiagramTable, tenants TenantColumns) {
	if t.status == DiagramTableDropped {
		return
	}

	for _, v := range slotViews {
		hidden := tenants
		if v.tenants {
			hidden = TenantColumns{}
		}

		e.slot.rows[v] = max(e.slot.rows[v], t.RowCount(v.rows, hidden))
	}
}

// newSlotEntry は、版 first で初めて出た name の枠を作り、最初に合うグループと型を探す。
func newSlotEntry(groups []TableGroup, name TableName, first int) *slotEntry {
	for g, group := range groups {
		if p, ok := group.match(name); ok {
			return &slotEntry{slot: newDiagramSlot(name), first: first, group: g, pattern: p}
		}
	}

	return &slotEntry{slot: newDiagramSlot(name), first: first, group: len(groups)}
}

func newDiagramSlot(name TableName) DiagramSlot {
	return DiagramSlot{table: name, rows: map[slotView]int{}}
}

// bands は、並べた枠 order を、グループごとの帯に分ける。
func bands(groups []TableGroup, order []*slotEntry) []SlotGroup {
	var out []SlotGroup

	for i, e := range order {
		if i == 0 || order[i-1].group != e.group {
			name := UnclassifiedGroupName
			if e.group < len(groups) {
				name = groups[e.group].name
			}

			out = append(out, SlotGroup{name: name})
		}

		last := &out[len(out)-1]
		last.slots = append(last.slots, e.slot)
	}

	return out
}

// Groups は、帯を並べる順に返す。
func (s DiagramSlots) Groups() []SlotGroup {
	return slices.Clone(s.groups)
}

// Name は、帯の見出しを返す。どのグループにも入らないテーブルの帯は UnclassifiedGroupName。
func (g SlotGroup) Name() string {
	return g.name
}

// Slots は、帯の中の枠を、置く順に返す。
func (g SlotGroup) Slots() []DiagramSlot {
	return slices.Clone(g.slots)
}

// Table は、枠に置くテーブルを返す。
func (s DiagramSlot) Table() TableName {
	return s.table
}

// Rows は、列の表示 rows で、全部の版を通した箱の行の数の最大を返す。tenants は「テナントの列」を出すか。
func (s DiagramSlot) Rows(rows DiagramRows, tenants bool) int {
	return s.rows[slotView{rows: rows, tenants: tenants}]
}
