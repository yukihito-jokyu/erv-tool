package domain

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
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

// Multiplicity は、外部キーの関連の、一方の端の多重度。
type Multiplicity string

const (
	// MultiplicityMany は、0 以上。
	MultiplicityMany Multiplicity = "many"
	// MultiplicityZeroOrOne は、0 か 1。
	MultiplicityZeroOrOne Multiplicity = "zeroOrOne"
	// MultiplicityOne は、必ず 1。
	MultiplicityOne Multiplicity = "one"
)

// DiffDiagram は、ER 図「差分のみ」に出すテーブル。版で変わったテーブルと、それを外部キーで指すか、それに指されるテーブル。
type DiffDiagram struct {
	tables []DiagramTable
	// relations は、版の関連（Snapshots.Relations の版の分）。UnchangedTables が使う。
	relations []Relation
}

// DiagramTable は、図に出すテーブル 1 つ。
type DiagramTable struct {
	table        Table
	status       DiagramTableStatus
	data         DataSummary
	columns      []DiagramColumn
	addedIndexes []Index
	indexChanged bool
	foreignKeys  []DiagramForeignKey
	relations    []DiagramRelation
	changes      []Change
	// ends は、関連の線が入る列の名前。外部キーに指される列と、版で消えた外部キーの列。
	ends map[string]bool
}

// DiagramForeignKey は、図に出すテーブルの外部キー 1 つと、その両端の多重度。
type DiagramForeignKey struct {
	constraint  Constraint
	referencing Multiplicity
	referenced  Multiplicity
	dropped     bool
	// detail は、ER 図で選んだときに出す詳細。detailed が偽なら持たない（版で消えた外部キーと、消したテーブルの外部キー）。
	detail   RelationDetail
	detailed bool
}

// DiagramRelation は、図に線を描く、外部キーの制約の無い関連 1 つ（関連の記録で確認済みとした関連と、列名からの推定）と、
// その両端の多重度。除外した関連は描かないので持たない。
type DiagramRelation struct {
	relation    Relation
	referencing Multiplicity
	referenced  Multiplicity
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
// 図に出すテーブルを決める。relations は版 after の関連（Snapshots.Relations の版の分）で、外部キーの制約の無い確認済みと
// 推定の関連も線にし、それで関わるテーブルも出す。除外した関連は描かない。
// 並びは、足した・変えた・行だけを変えた・消したテーブル、その後に関わるテーブルの順で、同じ状態の中では名前の順。
func NewDiffDiagram(before, after Schema, diff SchemaDiff, data DataChanges, relations []Relation) DiffDiagram {
	beforeTables := indexBy(before.tables, Table.Name)
	afterTables := indexBy(after.tables, Table.Name)

	shown, changes := changedTables(diff, beforeTables, afterTables)

	for name, summary := range dataByTable(data) {
		_, changed := shown[name]
		if t, ok := afterTables[name]; ok && !changed {
			shown[name] = diagramEntry{table: t, status: DiagramTableData, data: summary}
		}
	}

	links := diagramLinks(relations)

	for _, name := range neighbors(shown, after.tables, beforeTables, links) {
		shown[name] = diagramEntry{table: afterTables[name], status: DiagramTableNeighbor}
	}

	ends := linkEnds(referencedColumns(before.tables, after.tables), links)
	match := newColumnMatch(diff, afterTables)

	tables := make([]DiagramTable, 0, len(shown))
	for name, e := range shown {
		t := newDiagramTable(e, changes[name], beforeTables[name], ends[name])
		if e.status == DiagramTableDropped {
			t.foreignKeys = match.droppedTableForeignKeys(t.foreignKeys)
		} else {
			t.relations = diagramRelations(t.table, links, afterTables)
			t.foreignKeys = withDetails(t.table, t.foreignKeys, relations)
			dropped := match.droppedForeignKeys(t, beforeTables[name])
			t.foreignKeys = append(t.foreignKeys, dropped...)

			for _, fk := range dropped {
				t.ends = markEnds(t.ends, fk.constraint.columns)
			}
		}

		tables = append(tables, t)
	}

	slices.SortFunc(tables, func(a, b DiagramTable) int {
		return cmp.Or(
			cmp.Compare(slices.Index(diagramStatusOrder, a.status), slices.Index(diagramStatusOrder, b.status)),
			a.table.name.compare(b.table.name),
		)
	})

	return DiffDiagram{tables: tables, relations: slices.Clone(relations)}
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

// ForeignKeys は、外部キーを制約の順に返す。消したテーブルでは前の版のもの。ほかのテーブルでは、
// 版で消えた外部キー（Dropped）を後ろに続ける。
func (t DiagramTable) ForeignKeys() []DiagramForeignKey {
	return slices.Clone(t.foreignKeys)
}

// Constraint は、外部キーの制約を返す。
func (f DiagramForeignKey) Constraint() Constraint {
	return f.constraint
}

// Referencing は、指す側の端の多重度を返す。外部キーの列が一意なら 0 か 1、そうでなければ 0 以上。
func (f DiagramForeignKey) Referencing() Multiplicity {
	return f.referencing
}

// Referenced は、指される側の端の多重度を返す。外部キーの列がすべて NOT NULL なら必ず 1、そうでなければ 0 か 1。
func (f DiagramForeignKey) Referenced() Multiplicity {
	return f.referenced
}

// Dropped は、版で消えた外部キー（前の版にあって版に無い）かを返す。
func (f DiagramForeignKey) Dropped() bool {
	return f.dropped
}

// Detail は、ER 図で選んだ外部キーの線の右に出す詳細を返す。版で消えた外部キーと、消したテーブルの外部キーでは ok が偽。
func (f DiagramForeignKey) Detail() (RelationDetail, bool) {
	return f.detail, f.detailed
}

// Relations は、テーブルから出る、外部キーの制約の無い関連の線（関連の記録で確認済みとした関連と、列名からの推定）を、
// Snapshots.Relations の順に返す。消したテーブルでは空。
func (t DiagramTable) Relations() []DiagramRelation {
	return slices.Clone(t.relations)
}

// Relation は、関連を返す。状態は確認済みか推定。
func (r DiagramRelation) Relation() Relation {
	return r.relation
}

// Detail は、ER 図で選んだ関連の線の右に出す詳細を返す。
func (r DiagramRelation) Detail() RelationDetail {
	return r.relation.Detail()
}

// Referencing は、指す側の端の多重度を返す。指す列が一意なら 0 か 1、そうでなければ 0 以上。
func (r DiagramRelation) Referencing() Multiplicity {
	return r.referencing
}

// Referenced は、指される側の端の多重度を返す。指される列が一意なら 0 か 1、そうでなければ 0 以上。
// DB は指す先の行があることを確かめないので、列が NOT NULL でも必ず 1 とは言い切らない（#12。確かめられていない外部キーと同じ）。
func (r DiagramRelation) Referenced() Multiplicity {
	return r.referenced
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

// neighbors は、shown のテーブルが外部キーか links の関連で指すテーブルと、shown のテーブルを外部キーか links の関連で
// 指すテーブルのうち、shown に無く after にあるものを返す。shown のテーブルが前の版の外部キーで指していたもの
// （消したテーブルの外部キーと、版で消えた外部キー）も含める。
func neighbors(
	shown map[TableName]diagramEntry, after []Table, beforeTables map[TableName]Table, links []Relation,
) []TableName {
	inAfter := indexBy(after, Table.Name)
	found := map[TableName]bool{}

	add := func(name TableName) {
		_, in := shown[name]
		if _, ok := inAfter[name]; ok && !in {
			found[name] = true
		}
	}

	for name, e := range shown {
		for _, target := range append(referencedTables(e.table), referencedTables(beforeTables[name])...) {
			add(target)
		}
	}

	for _, t := range after {
		if slices.ContainsFunc(referencedTables(t), func(n TableName) bool { _, ok := shown[n]; return ok }) {
			add(t.name)
		}
	}

	for _, r := range links {
		if _, ok := shown[r.table]; ok {
			add(r.referencedTable)
		}

		if _, ok := shown[r.referencedTable]; ok {
			add(r.table)
		}
	}

	return slices.Collect(maps.Keys(found))
}

// diagramLinks は、relations のうち、外部キーの制約が無く図に線を描くもの（確認済みと推定）を返す。外部キーの関連は
// テーブルの外部キーから描き、除外した関連は描かない。
func diagramLinks(relations []Relation) []Relation {
	return slices.DeleteFunc(slices.Clone(relations), func(r Relation) bool {
		return r.constraint != "" || r.state == RelationExcluded
	})
}

// linkEnds は、ends に、links の両端の列（指す列と指される列）を足して返す。links の列は外部キーの列ではないので、
// 「主キーと変更」でも線の端の行を出すのに使う。
func linkEnds(ends map[TableName]map[string]bool, links []Relation) map[TableName]map[string]bool {
	for _, r := range links {
		ends[r.table] = markEnds(ends[r.table], r.columns)
		ends[r.referencedTable] = markEnds(ends[r.referencedTable], r.referencedColumns)
	}

	return ends
}

// diagramRelations は、links のうちテーブル table から出るものを、両端の多重度を付けて返す。tables は版のテーブルで、
// 指される列が一意かを見るのに使う。
func diagramRelations(table Table, links []Relation, tables map[TableName]Table) []DiagramRelation {
	var out []DiagramRelation

	for _, r := range links {
		if r.table != table.name {
			continue
		}

		d := DiagramRelation{relation: r, referencing: MultiplicityMany, referenced: MultiplicityMany}
		if unique(table, r.columns) {
			d.referencing = MultiplicityZeroOrOne
		}

		if target, ok := tables[r.referencedTable]; ok && unique(target, r.referencedColumns) {
			d.referenced = MultiplicityZeroOrOne
		}

		out = append(out, d)
	}

	return out
}

// unique は、t の列 columns が一意か（主キーか UNIQUE が columns の中に収まるか）を返す。
func unique(t Table, columns []string) bool {
	return slices.ContainsFunc(uniqueKeys(t), func(key []string) bool { return containsAll(columns, key) })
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
// ends は、外部キーに指される列の名前。
func newDiagramTable(e diagramEntry, changes []Change, before Table, ends map[string]bool) DiagramTable {
	t := DiagramTable{table: e.table, status: e.status, data: e.data, changes: slices.Clone(changes)}
	t.addedIndexes, t.indexChanged = indexChanges(e.table, changes)
	t.foreignKeys = diagramForeignKeys(e.table)
	t.ends = maps.Clone(ends)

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

func diagramForeignKeys(table Table) []DiagramForeignKey {
	var out []DiagramForeignKey

	for _, c := range table.constraints {
		if c.kind != ConstraintKindForeignKey {
			continue
		}

		fk := DiagramForeignKey{constraint: c, referencing: MultiplicityMany, referenced: MultiplicityOne}

		// 期間付きの外部キーは、範囲が重なる行を指す。指される行は指す行の複数に指され、指す行は指される行の複数に
		// またがるので、どちらの端も 1 つと言い切らない（#12）。
		if c.period {
			fk.referenced = MultiplicityMany
			out = append(out, fk)

			continue
		}

		if unique(table, c.columns) {
			fk.referencing = MultiplicityZeroOrOne
		}

		// 確かめられていない外部キー（NOT VALID・NOT ENFORCED）は、指す先の行が無い行があり得るので、列が NOT NULL でも
		// 指される側を 1 と言い切らない（#12）。
		if c.unverified {
			fk.referenced = MultiplicityZeroOrOne
		}

		for _, name := range c.columns {
			if col, ok := table.column(name); !ok || !col.notNull {
				fk.referenced = MultiplicityZeroOrOne
			}
		}

		out = append(out, fk)
	}

	return out
}

// columnMatch は、版の違いが結んだ、前の版の列と版の列の対応。列の番号は、MySQL（ORDINAL_POSITION）と版ごとに新しい DB に
// 流す形式では列の位置でしかなく、手前の列を消すとずれる。名前は、名前を変えた列で変わる。どちらでも見ず、違いが名前を変えた
// （ChangeColumnRenamed）か消した（ChangeColumnDropped）とした列を、その変更のとおりに当てる。
type columnMatch struct {
	renamed map[TableName]map[string]string
	dropped map[TableName]map[string]bool
	after   map[TableName]Table
}

// columnEnd は、前の版の列が、版の図でつながる行。gone は、消した列か消したテーブルの列で、行が前の版の名前で出ること。
type columnEnd struct {
	name string
	gone bool
}

func newColumnMatch(diff SchemaDiff, afterTables map[TableName]Table) columnMatch {
	m := columnMatch{
		renamed: map[TableName]map[string]string{}, dropped: map[TableName]map[string]bool{}, after: afterTables,
	}

	for _, c := range diff.changes {
		switch c.kind {
		case ChangeColumnRenamed:
			if m.renamed[c.table] == nil {
				m.renamed[c.table] = map[string]string{}
			}

			m.renamed[c.table][c.before] = c.after

		case ChangeColumnDropped:
			m.dropped[c.table] = markEnds(m.dropped[c.table], []string{c.name})
		default:
		}
	}

	return m
}

// ends は、前の版のテーブル table の列 names が、版の図でつながる行を返す。版の違いから対応が決まらない列
// （親から伝わった名前の変更など）か、行が 1 つに決まらない列があれば ok は偽。
func (m columnMatch) ends(table TableName, names []string) ([]columnEnd, bool) {
	out := make([]columnEnd, 0, len(names))

	for _, name := range names {
		after, inAfter := m.after[table]
		renamed, isRenamed := m.renamed[table][name]
		_, kept := after.column(name)

		switch {
		case !inAfter || m.dropped[table][name]:
			out = append(out, columnEnd{name: name, gone: true})
		case isRenamed && m.dropped[table][renamed]:
			// 消した列の名前に変えた列は、図で同じ名前の行が 2 つになり、線の端の行が決まらない
			return nil, false
		case isRenamed:
			out = append(out, columnEnd{name: renamed})
		case kept:
			out = append(out, columnEnd{name: name})
		default:
			return nil, false
		}
	}

	return out, true
}

// droppedForeignKeys は、前の版のテーブル before の外部キーのうち、図のテーブル t に無いものを、消えた外部キーとして返す。
// 列は、版の図でつながる行の名前に変える。対応の決まらない外部キーは、誤った線を描かないよう返さない（#12）。
// 制約の名前は見ないので、制約や列の名前を変えただけの外部キーは消えたものにしない。
func (m columnMatch) droppedForeignKeys(t DiagramTable, before Table) []DiagramForeignKey {
	live := map[string]bool{}

	for _, fk := range t.foreignKeys {
		c := fk.constraint
		live[linkOf(c.referencedTable, liveEnds(c.columns), liveEnds(c.referencedColumns))] = true
	}

	var out []DiagramForeignKey

	for _, fk := range diagramForeignKeys(before) {
		c := fk.constraint
		own, okOwn := m.ends(before.name, c.columns)
		referenced, okReferenced := m.ends(c.referencedTable, c.referencedColumns)

		if !okOwn || !okReferenced || live[linkOf(c.referencedTable, own, referenced)] {
			continue
		}

		fk.constraint.columns, fk.constraint.referencedColumns = endNames(own), endNames(referenced)
		fk.dropped = true
		out = append(out, fk)
	}

	return out
}

// droppedTableForeignKeys は、消したテーブルの外部キー fks の指される列を、版の図でつながる行の名前に変えて返す。
// 対応の決まらない外部キーは、前の版の名前のままにする。
func (m columnMatch) droppedTableForeignKeys(fks []DiagramForeignKey) []DiagramForeignKey {
	out := slices.Clone(fks)

	for i, fk := range out {
		if referenced, ok := m.ends(fk.constraint.referencedTable, fk.constraint.referencedColumns); ok {
			out[i].constraint.referencedColumns = endNames(referenced)
		}
	}

	return out
}

func liveEnds(names []string) []columnEnd {
	out := make([]columnEnd, 0, len(names))
	for _, name := range names {
		out = append(out, columnEnd{name: name})
	}

	return out
}

func endNames(ends []columnEnd) []string {
	out := make([]string, 0, len(ends))
	for _, e := range ends {
		out = append(out, e.name)
	}

	return out
}

// linkOf は、外部キーが何から何を指すかを、比べられる文字列にする。消した列は、同じ名前で足し直した列と分ける。
func linkOf(target TableName, own, referenced []columnEnd) string {
	key := func(ends []columnEnd) string {
		parts := make([]string, 0, len(ends))
		for _, e := range ends {
			parts = append(parts, strconv.FormatBool(e.gone)+":"+strconv.Quote(e.name))
		}

		return strings.Join(parts, ",")
	}

	return target.Key() + " " + key(own) + " " + key(referenced)
}

// referencedColumns は、schemas のテーブルの外部キーが指す列の名前を、指されるテーブルごとに返す。
func referencedColumns(schemas ...[]Table) map[TableName]map[string]bool {
	out := map[TableName]map[string]bool{}

	for _, tables := range schemas {
		for _, t := range tables {
			for _, c := range t.constraints {
				if c.kind == ConstraintKindForeignKey {
					out[c.referencedTable] = markEnds(out[c.referencedTable], c.referencedColumns)
				}
			}
		}
	}

	return out
}

// markEnds は、ends に names を足して返す。ends が nil なら作る。
func markEnds(ends map[string]bool, names []string) map[string]bool {
	if ends == nil {
		ends = map[string]bool{}
	}

	for _, name := range names {
		ends[name] = true
	}

	return ends
}

func uniqueKeys(table Table) [][]string {
	var out [][]string

	for _, c := range table.constraints {
		if c.kind == ConstraintKindPrimaryKey || c.kind == ConstraintKindUnique {
			out = append(out, c.columns)
		}
	}

	for _, ix := range table.indexes {
		if !ix.unique || ix.partial {
			continue
		}

		columns := make([]string, 0, len(ix.keys))
		for _, k := range ix.keys {
			columns = append(columns, k.column)
		}

		if !slices.Contains(columns, "") {
			out = append(out, columns)
		}
	}

	return out
}

func containsAll(names, key []string) bool {
	return len(key) > 0 && !slices.ContainsFunc(key, func(name string) bool { return !slices.Contains(names, name) })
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
