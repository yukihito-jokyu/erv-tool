package domain

import (
	"cmp"
	"maps"
	"slices"
)

// DiagramTableStatus は、ER 図「差分のみ」に出すテーブルが、版でどう変わったか。
type DiagramTableStatus string

const (
	// DiagramTableAdded は、版で足したテーブル。
	DiagramTableAdded DiagramTableStatus = "added"
	// DiagramTableChanged は、版で列・制約・索引・トリガーなどを変えたテーブル。
	DiagramTableChanged DiagramTableStatus = "changed"
	// DiagramTableData は、スキーマは変えず、行だけを変えたテーブル。
	DiagramTableData DiagramTableStatus = "data"
	// DiagramTableDropped は、版で消したテーブル。列と外部キーは前の版のもの。
	DiagramTableDropped DiagramTableStatus = "dropped"
	// DiagramTableNeighbor は、変わっていないが、変わったテーブルを外部キーで指すか、変わったテーブルに指されるテーブル。
	DiagramTableNeighbor DiagramTableStatus = "neighbor"
)

var diagramStatusOrder = []DiagramTableStatus{
	DiagramTableAdded, DiagramTableChanged, DiagramTableData, DiagramTableDropped, DiagramTableNeighbor,
}

// DiagramColumnChange は、列が版でどう変わったか。
type DiagramColumnChange string

const (
	// DiagramColumnUnchanged は、変わっていない列。足したテーブルと消したテーブルの列もこれにする。
	DiagramColumnUnchanged DiagramColumnChange = ""
	// DiagramColumnAdded は、足した列。
	DiagramColumnAdded DiagramColumnChange = "added"
	// DiagramColumnChanged は、名前・型・NULL・既定値・コメントなどを変えた列。
	DiagramColumnChanged DiagramColumnChange = "changed"
	// DiagramColumnDropped は、消した列。前の版のもの。
	DiagramColumnDropped DiagramColumnChange = "dropped"
)

// DiffDiagram は、ER 図「差分のみ」に出すテーブル。版で変わったテーブルと、それを外部キーで指すか、それに指されるテーブル。
type DiffDiagram struct {
	tables []DiagramTable
}

// DiagramTable は、図に出すテーブル 1 つ。
type DiagramTable struct {
	table        Table
	status       DiagramTableStatus
	data         DataSummary
	columns      []DiagramColumn
	addedIndexes []Index
	indexChanged bool
	changes      []Change
}

// DiagramColumn は、図に出すテーブルの列 1 つ。
type DiagramColumn struct {
	column     Column
	primaryKey bool
	foreignKey bool
	change     DiagramColumnChange
	typeBefore string
}

// NewDiffDiagram は、前の版のスキーマ before、版のスキーマ after、その違い diff と、版の文が変えた行 data から、
// 図に出すテーブルを決める。並びは、足した・変えた・行だけを変えた・消したテーブル、その後に関わるテーブルの順で、
// 同じ状態の中では名前の順。
func NewDiffDiagram(before, after Schema, diff SchemaDiff, data DataChanges) DiffDiagram {
	beforeTables := indexBy(before.tables, Table.Name)
	afterTables := indexBy(after.tables, Table.Name)

	shown, changes := changedTables(diff, beforeTables, afterTables)

	for name, summary := range dataByTable(data) {
		_, changed := shown[name]
		if t, ok := afterTables[name]; ok && !changed {
			shown[name] = diagramEntry{table: t, status: DiagramTableData, data: summary}
		}
	}

	for _, name := range neighbors(shown, after.tables) {
		shown[name] = diagramEntry{table: afterTables[name], status: DiagramTableNeighbor}
	}

	tables := make([]DiagramTable, 0, len(shown))
	for name, e := range shown {
		tables = append(tables, newDiagramTable(e, changes[name], beforeTables[name]))
	}

	slices.SortFunc(tables, func(a, b DiagramTable) int {
		return cmp.Or(
			cmp.Compare(slices.Index(diagramStatusOrder, a.status), slices.Index(diagramStatusOrder, b.status)),
			a.table.name.compare(b.table.name),
		)
	})

	return DiffDiagram{tables: tables}
}

// Tables は、図に出すテーブルを返す。
func (d DiffDiagram) Tables() []DiagramTable {
	return slices.Clone(d.tables)
}

// Table は、テーブルを返す。消したテーブルでは前の版のもの。
func (t DiagramTable) Table() Table {
	return t.table
}

// Status は、版でどう変わったかを返す。
func (t DiagramTable) Status() DiagramTableStatus {
	return t.status
}

// Data は、行だけを変えたテーブル（DiagramTableData）の、行の変わり方を返す。ほかの状態では DataSummaryNone。
func (t DiagramTable) Data() DataSummary {
	return t.data
}

// Columns は、列を返す。テーブルの列の順に並び、その後に消した列が続く。
func (t DiagramTable) Columns() []DiagramColumn {
	return slices.Clone(t.columns)
}

// AddedIndexes は、版で足した索引を返す。足したテーブルでは、そのテーブルの索引すべて。
func (t DiagramTable) AddedIndexes() []Index {
	return slices.Clone(t.addedIndexes)
}

// IndexChanged は、版で索引を足したか、消したか、変えたかを返す。
func (t DiagramTable) IndexChanged() bool {
	return t.indexChanged
}

// Changes は、版でのテーブルのスキーマの変更を、違いの順に返す。行だけを変えたテーブルと関わるだけのテーブルでは空。
func (t DiagramTable) Changes() []Change {
	return slices.Clone(t.changes)
}

// Column は、列を返す。消した列では前の版のもの。
func (c DiagramColumn) Column() Column {
	return c.column
}

// PrimaryKey は、主キーの列かを返す。
func (c DiagramColumn) PrimaryKey() bool {
	return c.primaryKey
}

// ForeignKey は、外部キーの列かを返す。
func (c DiagramColumn) ForeignKey() bool {
	return c.foreignKey
}

// Change は、版でどう変わったかを返す。
func (c DiagramColumn) Change() DiagramColumnChange {
	return c.change
}

// TypeBefore は、版で型を変えた列の、前の型を返す。型を変えていなければ ok は偽。
func (c DiagramColumn) TypeBefore() (string, bool) {
	return c.typeBefore, c.typeBefore != ""
}

type diagramEntry struct {
	table  Table
	status DiagramTableStatus
	data   DataSummary
}

// changedTables は、diff でスキーマが変わったテーブルと、テーブルごとの変更を返す。
// 消したテーブルは前の版のものにする。種類を変えて（テーブルからビューなど）消して足したものは、足したテーブルにする。
func changedTables(
	diff SchemaDiff, beforeTables, afterTables map[TableName]Table,
) (map[TableName]diagramEntry, map[TableName][]Change) {
	shown := map[TableName]diagramEntry{}
	changes := map[TableName][]Change{}

	for _, c := range diff.changes {
		if c.table.isZero() {
			continue
		}

		changes[c.table] = append(changes[c.table], c)

		after, inAfter := afterTables[c.table]
		_, known := shown[c.table]

		switch {
		case c.kind == ChangeTableAdded:
			shown[c.table] = diagramEntry{table: after, status: DiagramTableAdded}
		case c.kind == ChangeTableDropped && !inAfter:
			shown[c.table] = diagramEntry{table: beforeTables[c.table], status: DiagramTableDropped}
		case !known && inAfter:
			shown[c.table] = diagramEntry{table: after, status: DiagramTableChanged}
		}
	}

	return shown, changes
}

// dataByTable は、data をテーブルごとにまとめた DataSummary を返す。テーブルの分からないものは除く。
func dataByTable(data DataChanges) map[TableName]DataSummary {
	items := map[TableName][]DataChange{}

	for _, c := range data.items {
		if !c.table.isZero() {
			items[c.table] = append(items[c.table], c)
		}
	}

	out := make(map[TableName]DataSummary, len(items))
	for name, cs := range items {
		out[name] = DataChanges{items: cs}.Summary()
	}

	return out
}

// neighbors は、shown のテーブルが外部キーで指すテーブルと、shown のテーブルを外部キーで指すテーブルのうち、
// shown に無く after にあるものを返す。消したテーブルが指していたものは、前の版の外部キーで見る。
func neighbors(shown map[TableName]diagramEntry, after []Table) []TableName {
	inAfter := indexBy(after, Table.Name)
	found := map[TableName]bool{}

	add := func(name TableName) {
		_, in := shown[name]
		if _, ok := inAfter[name]; ok && !in {
			found[name] = true
		}
	}

	for _, e := range shown {
		for _, target := range referencedTables(e.table) {
			add(target)
		}
	}

	for _, t := range after {
		if slices.ContainsFunc(referencedTables(t), func(n TableName) bool { _, ok := shown[n]; return ok }) {
			add(t.name)
		}
	}

	return slices.Collect(maps.Keys(found))
}

func referencedTables(t Table) []TableName {
	var out []TableName

	for _, c := range t.constraints {
		if c.kind == ConstraintKindForeignKey {
			out = append(out, c.referencedTable)
		}
	}

	return out
}

// newDiagramTable は、e のテーブルの変更 changes から、列の変わり方と索引の変更を決める。
// before は前の版のテーブル（無ければゼロ値）で、消した列を取り出すのに使う。
func newDiagramTable(e diagramEntry, changes []Change, before Table) DiagramTable {
	t := DiagramTable{table: e.table, status: e.status, data: e.data, changes: slices.Clone(changes)}
	t.addedIndexes, t.indexChanged = indexChanges(e.table, changes)

	if e.status == DiagramTableAdded {
		t.addedIndexes = slices.Clone(e.table.indexes)
	}

	marks := markColumns(changes)
	t.columns = diagramColumns(e.table, e.table.columns, func(col Column) DiagramColumn {
		return DiagramColumn{change: marks.change[col.name], typeBefore: marks.typeBefore[col.name]}
	})

	var dropped []Column

	for _, name := range marks.dropped {
		if col, ok := before.column(name); ok {
			dropped = append(dropped, col)
		}
	}

	t.columns = append(t.columns, diagramColumns(before, dropped, func(Column) DiagramColumn {
		return DiagramColumn{change: DiagramColumnDropped}
	})...)

	return t
}

var indexChangeKinds = []ChangeKind{ChangeIndexAdded, ChangeIndexDropped, ChangeIndexChanged}

// indexChanges は、changes のうち table で足した索引と、索引を足したか消したか変えたかを返す。
func indexChanges(table Table, changes []Change) ([]Index, bool) {
	var (
		added   []Index
		changed bool
	)

	for _, c := range changes {
		changed = changed || slices.Contains(indexChangeKinds, c.kind)

		if ix, ok := findIndex(table, c.name); ok && c.kind == ChangeIndexAdded {
			added = append(added, ix)
		}
	}

	return added, changed
}

// columnMarks は、テーブルの列の変わり方。消した列は dropped に名前だけを持つ。
type columnMarks struct {
	change     map[string]DiagramColumnChange
	typeBefore map[string]string
	dropped    []string
}

// markColumns は、changes から列の変わり方を集める。足した列は、ほかの変更があっても足した列にする。
func markColumns(changes []Change) columnMarks {
	m := columnMarks{change: map[string]DiagramColumnChange{}, typeBefore: map[string]string{}}

	for _, c := range changes {
		change, ok := columnChangeOf(c.kind)

		switch {
		case !ok:
		case change == DiagramColumnDropped:
			m.dropped = append(m.dropped, c.name)
		case m.change[c.name] != DiagramColumnAdded:
			m.change[c.name] = change
		}

		if c.kind == ChangeColumnTypeChanged {
			m.typeBefore[c.name] = c.before
		}
	}

	return m
}

// columnChangeOf は、列の変更の種類を、図の列の変わり方に当てる。列の変更でなければ ok は偽。
func columnChangeOf(kind ChangeKind) (DiagramColumnChange, bool) {
	switch kind {
	case ChangeColumnAdded:
		return DiagramColumnAdded, true
	case ChangeColumnDropped:
		return DiagramColumnDropped, true
	case ChangeColumnRenamed, ChangeColumnTypeChanged, ChangeColumnNotNullChanged, ChangeColumnDefaultChanged,
		ChangeColumnCommentChanged, ChangeColumnCollationChanged, ChangeColumnGenerationChanged,
		ChangeColumnExtraChanged:
		return DiagramColumnChanged, true
	default:
		return DiagramColumnUnchanged, false
	}
}

// diagramColumns は、table の列 columns に、主キーと外部キーの印と、base が返す変わり方を付ける。
func diagramColumns(table Table, columns []Column, base func(Column) DiagramColumn) []DiagramColumn {
	primary, foreign := keyColumns(table, ConstraintKindPrimaryKey), keyColumns(table, ConstraintKindForeignKey)
	out := make([]DiagramColumn, 0, len(columns))

	for _, col := range columns {
		c := base(col)
		c.column, c.primaryKey, c.foreignKey = col, primary[col.name], foreign[col.name]
		out = append(out, c)
	}

	return out
}

// keyColumns は、t の kind の制約に含まれる列の名前を返す。
func keyColumns(t Table, kind ConstraintKind) map[string]bool {
	out := map[string]bool{}

	for _, c := range t.constraints {
		if c.kind != kind {
			continue
		}

		for _, name := range c.columns {
			out[name] = true
		}
	}

	return out
}

func findIndex(t Table, name string) (Index, bool) {
	i := slices.IndexFunc(t.indexes, func(ix Index) bool { return ix.name == name })
	if i < 0 {
		return Index{}, false
	}

	return t.indexes[i], true
}
