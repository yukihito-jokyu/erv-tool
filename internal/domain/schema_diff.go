package domain

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// ChangeKind は、隣り合う版のスキーマの変更 1 つの種類。何が（テーブル・列・制約など）どう変わったかの組で表す。
type ChangeKind string

const (
	// ChangeTableAdded は、テーブル（ビューも）の追加。中の列・制約・索引・トリガーは、別の変更にしない。
	ChangeTableAdded ChangeKind = "table_added"
	// ChangeTableDropped は、テーブル（ビューも）の削除。中の列・制約・索引・トリガーは、別の変更にしない。
	ChangeTableDropped ChangeKind = "table_dropped"
	// ChangeTableCommentChanged は、テーブルのコメントの変更。
	ChangeTableCommentChanged ChangeKind = "table_comment_changed"
	// ChangeViewDefinitionChanged は、ビューの定義の変更。
	ChangeViewDefinitionChanged ChangeKind = "view_definition_changed"
	// ChangeTableCollationChanged は、テーブルの既定の照合順序の変更（MySQL）。前後は照合順序。
	ChangeTableCollationChanged ChangeKind = "table_collation_changed"
	// ChangeTablePersistenceChanged は、テーブルの UNLOGGED と LOGGED の間の変更（PostgreSQL の SET UNLOGGED・SET LOGGED）。
	// 前後は LOGGED か UNLOGGED。
	ChangeTablePersistenceChanged ChangeKind = "table_persistence_changed"
	// ChangeTablePartitioningChanged は、MySQL のパーティションの分け方の変更（PARTITION BY・REMOVE PARTITIONING）。
	// 前後は分け方で、パーティションが無ければ空。
	ChangeTablePartitioningChanged ChangeKind = "table_partitioning_changed"
	// ChangePartitionAdded は、MySQL のパーティションの追加（ADD・REORGANIZE PARTITION など）。
	ChangePartitionAdded ChangeKind = "partition_added"
	// ChangePartitionDropped は、MySQL のパーティションの削除（DROP・COALESCE・REORGANIZE PARTITION など）。
	ChangePartitionDropped ChangeKind = "partition_dropped"
	// ChangePartitionChanged は、同じ名前の MySQL のパーティションの範囲の変更（REORGANIZE PARTITION など）。前後は範囲。
	ChangePartitionChanged ChangeKind = "partition_changed"
	// ChangePartitionAttached は、テーブルを親のパーティションにしたこと（ATTACH PARTITION）。後は親の名前。
	ChangePartitionAttached ChangeKind = "partition_attached"
	// ChangePartitionDetached は、テーブルを親のパーティションから外したこと（DETACH PARTITION）。前は親の名前。
	ChangePartitionDetached ChangeKind = "partition_detached"
	// ChangeInheritanceAdded は、テーブルに親を足して継承したこと（INHERIT）。後は親の名前。
	ChangeInheritanceAdded ChangeKind = "inheritance_added"
	// ChangeInheritanceDropped は、テーブルの親を外したこと（NO INHERIT）。前は親の名前。
	ChangeInheritanceDropped ChangeKind = "inheritance_dropped"

	// ChangeColumnAdded は、列の追加。
	ChangeColumnAdded ChangeKind = "column_added"
	// ChangeColumnDropped は、列の削除。
	ChangeColumnDropped ChangeKind = "column_dropped"
	// ChangeColumnRenamed は、列の名前の変更。前後は名前。
	ChangeColumnRenamed ChangeKind = "column_renamed"
	// ChangeColumnTypeChanged は、列の型の変更。前後は型。
	ChangeColumnTypeChanged ChangeKind = "column_type_changed"
	// ChangeColumnNotNullChanged は、列の NOT NULL の有無の変更。前後は NOT NULL か NULL。
	ChangeColumnNotNullChanged ChangeKind = "column_not_null_changed"
	// ChangeColumnDefaultChanged は、列の既定値の変更。前後は既定値の式（無ければ空）。
	ChangeColumnDefaultChanged ChangeKind = "column_default_changed"
	// ChangeColumnCommentChanged は、列のコメントの変更。
	ChangeColumnCommentChanged ChangeKind = "column_comment_changed"
	// ChangeColumnCollationChanged は、文字列の列の照合順序の変更（MySQL）。前後は照合順序。文字列の型と、そうでない型の
	// 間の変更は、型の変更として出るので含めない。
	ChangeColumnCollationChanged ChangeKind = "column_collation_changed"
	// ChangeColumnGenerationChanged は、生成列の式か保存の仕方の変更と、生成列とふつうの列の間の変更（MySQL）。
	// 前後は GENERATED ALWAYS AS (…) STORED などで、生成列でなければ空。
	ChangeColumnGenerationChanged ChangeKind = "column_generation_changed"
	// ChangeColumnExtraChanged は、列のほかの属性の変更（MySQL の AUTO_INCREMENT・ON UPDATE …・INVISIBLE）。
	// 前後は属性を空白でつないだもので、無ければ空。
	ChangeColumnExtraChanged ChangeKind = "column_extra_changed"

	// ChangeConstraintAdded は、制約の追加。
	ChangeConstraintAdded ChangeKind = "constraint_added"
	// ChangeConstraintDropped は、制約の削除。
	ChangeConstraintDropped ChangeKind = "constraint_dropped"
	// ChangeConstraintChanged は、同じ名前の制約の定義の変更。前後は定義。列の名前の変更だけで変わった定義は含めない。
	// 前後の定義の文字列が同じなら、前は、前の定義に列の名前の変更を当てたもの。
	ChangeConstraintChanged ChangeKind = "constraint_changed"
	// ChangeIndexAdded は、索引の追加。
	ChangeIndexAdded ChangeKind = "index_added"
	// ChangeIndexDropped は、索引の削除。
	ChangeIndexDropped ChangeKind = "index_dropped"
	// ChangeIndexChanged は、同じ名前の索引の定義の変更。前後は定義。列の名前の変更だけで変わった定義は含めない。
	// 前後の定義の文字列が同じなら、前は、前の定義に列の名前の変更を当てたもの。
	ChangeIndexChanged ChangeKind = "index_changed"
	// ChangeTriggerAdded は、トリガーの追加。
	ChangeTriggerAdded ChangeKind = "trigger_added"
	// ChangeTriggerDropped は、トリガーの削除。
	ChangeTriggerDropped ChangeKind = "trigger_dropped"
	// ChangeTriggerChanged は、トリガーの定義の変更。前後は定義。
	ChangeTriggerChanged ChangeKind = "trigger_changed"
	// ChangeTriggerStateChanged は、トリガーが動くかどうかの変更（ENABLE・DISABLE TRIGGER）。
	// 前後は ENABLE・DISABLE・ENABLE REPLICA・ENABLE ALWAYS のどれか。
	ChangeTriggerStateChanged ChangeKind = "trigger_state_changed"

	// ChangeEnumAdded は、列挙型の追加。
	ChangeEnumAdded ChangeKind = "enum_added"
	// ChangeEnumDropped は、列挙型の削除。
	ChangeEnumDropped ChangeKind = "enum_dropped"
	// ChangeEnumValuesChanged は、列挙型の値の変更（ADD VALUE・RENAME VALUE）。前後は、値を引用符で囲んで型の中の順に
	// カンマでつないだもの（'a', 'b'）。
	ChangeEnumValuesChanged ChangeKind = "enum_values_changed"

	// ChangeSequenceAdded は、シーケンスの追加。
	ChangeSequenceAdded ChangeKind = "sequence_added"
	// ChangeSequenceDropped は、シーケンスの削除。
	ChangeSequenceDropped ChangeKind = "sequence_dropped"
	// ChangeSequenceChanged は、シーケンスの定義の変更（ALTER SEQUENCE）。前後は定義。今の値の変更は含めない。
	ChangeSequenceChanged ChangeKind = "sequence_changed"
	// ChangeSequenceOwnerChanged は、シーケンスを持つ列の変更（OWNED BY で付け替える・外す・付ける）。
	// 前後は「<テーブル>.<列>」を SQL に書ける形（public."a.b".c など）にしたもので、持つ列が無ければ空。
	ChangeSequenceOwnerChanged ChangeKind = "sequence_owner_changed"

	// ChangeFunctionAdded は、関数の追加。
	ChangeFunctionAdded ChangeKind = "function_added"
	// ChangeFunctionDropped は、関数の削除。
	ChangeFunctionDropped ChangeKind = "function_dropped"
	// ChangeFunctionChanged は、関数の定義の変更。前後は定義。
	ChangeFunctionChanged ChangeKind = "function_changed"

	// ChangeExtensionAdded は、拡張の追加。
	ChangeExtensionAdded ChangeKind = "extension_added"
	// ChangeExtensionDropped は、拡張の削除。
	ChangeExtensionDropped ChangeKind = "extension_dropped"
	// ChangeExtensionChanged は、拡張の版の変更。前後は版。
	ChangeExtensionChanged ChangeKind = "extension_changed"
	// ChangeExtensionSchemaChanged は、拡張を入れたスキーマの変更（ALTER EXTENSION … SET SCHEMA）。前後はスキーマ。
	ChangeExtensionSchemaChanged ChangeKind = "extension_schema_changed"
)

const (
	notNullText  = "NOT NULL"
	nullableText = "NULL"
)

var persistenceSQL = map[bool]string{false: "LOGGED", true: "UNLOGGED"}

// Change は、隣り合う版のスキーマの変更 1 つ。
type Change struct {
	kind ChangeKind
	// table は、変わったもののテーブル。列挙型・シーケンス・関数・拡張ではゼロ値。
	table TableName
	// name は、変わったものの名前。列・制約・索引・トリガーと拡張はその名前、列挙型とシーケンスは「<スキーマ>.<名前>」、
	// 関数は「<スキーマ>.<名前>(<引数の型>)」。
	// テーブルそのものの変更では空。列の名前の変更などでは、後の名前。
	name   string
	before string
	after  string
}

// Kind は変更の種類を返す。
func (c Change) Kind() ChangeKind {
	return c.kind
}

// Table は、変わったもののテーブルを返す。列挙型・シーケンス・関数・拡張ではゼロ値。
func (c Change) Table() TableName {
	return c.table
}

// Name は、変わったものの名前を返す。テーブルそのものの変更では空。名前の変更では後の名前。
func (c Change) Name() string {
	return c.name
}

// Before は、変わる前の値を返す。追加と削除では空（親とのつながりの変更では、外した親の名前を SQL に書ける形
// （public."audit.parent" など）にしたもの）。
func (c Change) Before() string {
	return c.before
}

// After は、変わった後の値を返す。追加と削除では空（親とのつながりの変更では、足した親の名前を Before と同じ形にしたもの）。
func (c Change) After() string {
	return c.after
}

// SchemaDiff は、ある版と、その 1 つ前の版のスキーマの違い。最初の版は、空のスキーマとの違い。
type SchemaDiff struct {
	version MigrationVersion
	changes []Change
	// columns は、前と後の両方にある同じ名前・同じ種類のテーブルの、列の変更。changes と違い、親から伝わった変更も子に持つ。
	columns map[TableName][]Change
	// recreated は、前と後の両方に同じ名前であるが、内部の番号が変わったテーブル。版の中で消して作り直したもの。
	recreated map[TableName]bool
}

// Version は版を返す。
func (d SchemaDiff) Version() MigrationVersion {
	return d.version
}

// Changes は変更を返す。テーブルの名前の順、同じテーブルの中では、テーブルそのもの・親とのつながり・パーティション・列・
// 制約・索引・トリガーの順。パーティションと継承の子の列の変更は、親（前か後の親）に同じ変更があれば、親から伝わったものとして親にだけ
// 出し、子には出さない。子が親から受け継いだ制約・索引の変更は、親にだけ出す。
// テーブルの後に、列挙型、シーケンス、関数、拡張の順に並ぶ。
func (d SchemaDiff) Changes() []Change {
	return slices.Clone(d.changes)
}

type columnTracking int

const (
	trackByName columnTracking = iota
	// trackByNumber は、列を内部の番号（PostgreSQL の attnum）で合わせる。
	trackByNumber
	// trackByStatedRenames は、列を名前で合わせ、版の SQL に書いた名前の変更（Snapshot の renames）を当てる。
	// MySQL には、名前を変えても変わらない列の番号が無いため。
	trackByStatedRenames
)

type diffRules struct {
	nameStyle

	tracking columnTracking
	// lex は、制約・索引の定義を字句に分ける。DB の種類ごとに、文字列や名前の引用符の読み方が違う。
	lex func(sql string) []sqlToken
	// prefixLength は、引用符付きの名前の後ろの括弧を、関数の引数でなく、列の前置きの長さ（MySQL の `c`(10)）と読むか。
	prefixLength bool
}

// Diffs は、版ごとに、1 つ前の版のスキーマとの違いを返す。版の順に並ぶ。
// format は、スナップショットを取ったマイグレーションの形式で、dialect は流した DB の種類。
// 前の版の上に重ねて流した形式（Cumulative）では、名前を変えた列を削除と追加にしない。PostgreSQL ではテーブルの列を
// 内部の番号で追い、MySQL では版の SQL に書いた名前の変更（NewSnapshotWithColumnRenames）を当てて名前で追う。
// 版ごとに新しい DB に流した形式と、ビューでは、内部の番号は列の位置でしかないので、列を名前で追う。
func (s Snapshots) Diffs(format MigrationFormat, dialect Dialect) []SchemaDiff {
	rules := diffRules{tracking: trackByName, lex: lexPostgres, nameStyle: newNameStyle(dialect)}

	switch {
	case !format.Cumulative():
	case dialect == DialectMySQL:
		rules.tracking = trackByStatedRenames
	default:
		rules.tracking = trackByNumber
	}

	if dialect == DialectMySQL {
		rules.lex = func(sql string) []sqlToken { return lexMySQL(sql, MySQLVersion{}) }
		rules.prefixLength = true
	}

	diffs := make([]SchemaDiff, 0, len(s.items))

	var before Schema

	for _, snap := range s.items {
		diffs = append(diffs, rules.diffSchemas(before, snap))
		before = snap.schema
	}

	return diffs
}

func (r diffRules) diffSchemas(before Schema, snap Snapshot) SchemaDiff {
	var changes []Change

	after := snap.schema
	beforeTables := indexBy(before.tables, Table.Name)
	afterTables := indexBy(after.tables, Table.Name)

	var renames columnRenames

	switch r.tracking {
	case trackByNumber:
		renames = renamesOf(beforeTables, after.tables)
	case trackByStatedRenames:
		renames = statedRenames(beforeTables, afterTables, snap.renames)
	case trackByName:
	}

	// テーブルの名前の順に、前と後のテーブルを合わせて見る。種類が変われば（テーブルからビューなど）、削除と追加にする。
	names := make([]TableName, 0, len(before.tables)+len(after.tables))
	for _, t := range before.tables {
		names = append(names, t.name)
	}

	for _, t := range after.tables {
		if _, ok := beforeTables[t.name]; !ok {
			names = append(names, t.name)
		}
	}

	slices.SortFunc(names, TableName.compare)

	columns := r.allColumnChanges(beforeTables, after.tables, renames)

	for _, name := range names {
		b, inBefore := beforeTables[name]
		a, inAfter := afterTables[name]

		switch {
		case inBefore && inAfter && b.kind == a.kind:
			changes = append(changes, r.diffTable(b, a, renames, columns)...)
		default:
			if inBefore {
				changes = append(changes, Change{kind: ChangeTableDropped, table: name})
			}

			if inAfter {
				changes = append(changes, Change{kind: ChangeTableAdded, table: name})
			}
		}
	}

	changes = append(changes, r.diffEnums(before.enums, after.enums)...)
	changes = append(changes, r.diffSequences(before, after)...)
	changes = append(changes, r.diffFunctions(before.functions, after.functions)...)

	changes = append(changes, diffExtensions(before.extensions, after.extensions)...)

	return SchemaDiff{
		version: snap.version, changes: changes, columns: columns.named,
		recreated: r.recreatedTables(beforeTables, after.tables),
	}
}

// columnRenames は、テーブルごとの、列の前の名前から後の名前への対応。
type columnRenames map[TableName]map[string]string

// ビューは列を名前で追うので含めない。消して作り直したテーブル（内部の番号が変わったもの）は、列の番号が列の位置でしか
// ないので含めない。
func renamesOf(before map[TableName]Table, after []Table) columnRenames {
	renames := columnRenames{}

	for _, a := range after {
		b, ok := before[a.name]
		if !ok || b.kind != a.kind || a.kind != TableKindTable || b.id != a.id {
			continue
		}

		if m := renamedColumns(b.columns, a.columns); len(m) > 0 {
			renames[a.name] = m
		}
	}

	return renames
}

// renamedColumns は、内部の番号が同じで名前の違う列の、前の名前から後の名前への対応を返す。
func renamedColumns(before, after []Column) map[string]string {
	names := make(map[int]string, len(before))
	for _, c := range before {
		names[c.number] = c.name
	}

	renames := map[string]string{}

	for _, c := range after {
		if old, ok := names[c.number]; ok && old != c.name {
			renames[old] = c.name
		}
	}

	return renames
}

// statedRenames は、版の SQL に書いた名前の変更 stated のうち、前と後の両方にあるテーブルの、前にある列を後にある列へ
// 変えたものを返す。名前は大文字と小文字を区別せずに合わせ（MySQL の列の名前と同じ）、スキーマの中の名前にする。
// 1 つの列から 2 つの列へ、または 2 つの列から 1 つの列へ合わせることになるものは当てない。ビューは列を名前で追うので含めない。
func statedRenames(before, after map[TableName]Table, stated []ColumnRename) columnRenames {
	renames := columnRenames{}

	for _, s := range stated {
		name := TableName{name: s.table}

		b, inBefore := before[name]
		a, inAfter := after[name]

		if !inBefore || !inAfter || b.kind != TableKindTable || a.kind != TableKindTable {
			continue
		}

		from, okFrom := columnFolded(b.columns, s.from)
		to, okTo := columnFolded(a.columns, s.to)

		m := renames[name]
		if !okFrom || !okTo || from == to || slices.Contains(slices.Collect(maps.Values(m)), to) {
			continue
		}

		if _, ok := m[from]; ok {
			continue
		}

		if m == nil {
			m = map[string]string{}
			renames[name] = m
		}

		m[from] = to
	}

	return renames
}

func columnFolded(columns []Column, name string) (string, bool) {
	i := slices.IndexFunc(columns, func(c Column) bool { return strings.EqualFold(c.name, name) })
	if i < 0 {
		return "", false
	}

	return columns[i].name, true
}

func (r diffRules) diffTable(before, after Table, renames columnRenames, columns allColumnChanges) []Change {
	name := after.name
	own := renames[name]

	var changes []Change

	if before.comment != after.comment {
		changes = append(changes, Change{
			kind: ChangeTableCommentChanged, table: name, before: before.comment, after: after.comment,
		})
	}

	if before.definition != after.definition {
		changes = append(changes, Change{
			kind: ChangeViewDefinitionChanged, table: name, before: before.definition, after: after.definition,
		})
	}

	if before.collation != after.collation {
		changes = append(changes, Change{
			kind: ChangeTableCollationChanged, table: name, before: before.collation, after: after.collation,
		})
	}

	if before.unlogged != after.unlogged {
		changes = append(changes, Change{
			kind: ChangeTablePersistenceChanged, table: name,
			before: persistenceSQL[before.unlogged], after: persistenceSQL[after.unlogged],
		})
	}

	changes = append(changes, r.diffParents(before, after)...)
	changes = append(changes, diffPartitions(before, after)...)
	changes = append(changes, columns.notFromParents(before, after)...)
	// 制約と索引の定義は列の名前を含むので、前の定義に列の名前の変更を当ててから比べる。外部キーの指す先の列には、
	// 指す先のテーブルの名前の変更を当てる。
	constraints := named(name, Constraint.Name, Constraint.Definition, changeKinds{
		added: ChangeConstraintAdded, dropped: ChangeConstraintDropped,
	})
	constraints.changed = func(b, a Constraint) []Change {
		c := Change{kind: ChangeConstraintChanged, table: name, name: a.name, before: b.definition, after: a.definition}

		return r.definitionChange(c, own, renames[b.referencedTable])
	}
	constraints.inherited = Constraint.Inherited
	changes = append(changes, constraints.diff(before.constraints, after.constraints)...)

	indexes := named(name, Index.Name, Index.Definition, changeKinds{
		added: ChangeIndexAdded, dropped: ChangeIndexDropped,
	})
	indexes.changed = func(b, a Index) []Change {
		c := Change{kind: ChangeIndexChanged, table: name, name: a.name, before: b.definition, after: a.definition}

		return r.definitionChange(c, own, nil)
	}
	indexes.inherited = Index.Inherited
	changes = append(changes, indexes.diff(before.indexes, after.indexes)...)

	return append(changes, diffTriggers(name, before.triggers, after.triggers)...)
}

// diffColumns は、テーブルの列の変更を返す。own は、テーブルの列の名前の変更。
// ビューとマテリアライズドビューは、列を変えるときに消して作り直すことが多く、番号が列の位置でしかなくなる。
// 名前で追い、作り直したビューの列を名前の変更に取り違えないようにする。消して作り直したテーブル（内部の番号が変わった
// もの）も、同じ理由で名前で追う。
func (r diffRules) diffColumns(before, after Table, own map[string]string) []Change {
	tracksNumber := r.tracking == trackByNumber && after.kind == TableKindTable && !r.recreated(before, after)

	return columnTracker(after.name, tracksNumber, own).diff(before.columns, after.columns)
}

// recreated は、同じ名前のテーブル before と after が、内部の番号の違う別のテーブルかを返す。テーブルを内部の番号で
// 追うときだけ見分ける。版ごとに新しい DB に流した形式の番号は版をまたいで比べられず、MySQL には番号が無い（0）。
func (r diffRules) recreated(before, after Table) bool {
	return r.tracking == trackByNumber && after.kind == TableKindTable && before.id != after.id
}

// recreatedTables は、前と後の両方に同じ名前・同じ種類であり、内部の番号の変わったテーブルを返す。
func (r diffRules) recreatedTables(before map[TableName]Table, after []Table) map[TableName]bool {
	recreated := map[TableName]bool{}

	for _, a := range after {
		if b, ok := before[a.name]; ok && b.kind == a.kind && r.recreated(b, a) {
			recreated[a.name] = true
		}
	}

	return recreated
}

type allColumnChanges struct {
	// named は、前と後の両方にある同じ名前・同じ種類のテーブルの、列の変更。テーブルの行に出す（#11）。
	named            map[TableName][]Change
	byNonzeroAfterID map[uint32][]Change
	before, after    map[TableName]Table
}

func (r diffRules) allColumnChanges(before map[TableName]Table, after []Table, renames columnRenames) allColumnChanges {
	cs := allColumnChanges{
		named: map[TableName][]Change{}, byNonzeroAfterID: map[uint32][]Change{},
		before: before, after: indexBy(after, Table.Name),
	}

	var beforeIDs map[uint32]Table
	if r.tracking == trackByNumber {
		beforeIDs = indexBy(slices.Collect(maps.Values(before)), func(t Table) uint32 { return t.id })
	}

	for _, a := range after {
		if b, ok := before[a.name]; ok && b.kind == a.kind {
			cs.named[a.name] = r.diffColumns(b, a, renames[a.name])
		}

		if b, ok := beforeIDs[a.id]; ok && b.isSameTableAs(a) && b.kind == a.kind {
			cs.byNonzeroAfterID[a.id] = r.diffColumns(b, a, nil)
		}
	}

	return cs
}

type changeSet map[Change]bool

// notFromParents は、テーブルの列の変更のうち、親（前か後の親）に同じ変更（種類・列の名前・前後が同じ）が無いものを返す。
// 親に同じ変更があるものは、親で変えて子に伝わったもの。受け継いだ列の印ではなく変更で見分けるのは、子だけで変えたもの
// （受け継いだ列の NOT NULL など）と、DETACH・NO INHERIT・ATTACH と同じ版で子の列を変えたものを出し、子が自分でも
// 定義した列に親から伝わったものを出さないため。
func (cs allColumnChanges) notFromParents(before, after Table) []Change {
	fromParents := changeSet{}

	for _, p := range cs.parentsOtherThanItself(before, after) {
		for _, c := range cs.of(p) {
			c.table = TableName{}
			fromParents[c] = true
		}
	}

	return slices.DeleteFunc(slices.Clone(cs.named[after.name]), func(c Change) bool {
		c.table = TableName{}

		return fromParents[c]
	})
}

func (cs allColumnChanges) parentsOtherThanItself(before, after Table) []Table {
	parents := slices.Concat(tablesNamed(before.parents, cs.before), tablesNamed(after.parents, cs.after))

	return slices.DeleteFunc(parents, after.isSameTableAs)
}

func (t Table) isSameTableAs(o Table) bool {
	return t.id != 0 && t.id == o.id
}

func tablesNamed(names []TableName, tables map[TableName]Table) []Table {
	ts := make([]Table, 0, len(names))
	for _, n := range names {
		if t, ok := tables[n]; ok {
			ts = append(ts, t)
		}
	}

	return ts
}

// of は、親 p（前か後の版のテーブル）の列の変更を返す。前と後の両方に同じ ID の表があれば、名前が変わっても、同じ名前の
// 別の表があっても、その ID の表の変更にする（#92 の決め 5）。無ければ、同じ名前の表の変更にする。
func (cs allColumnChanges) of(p Table) []Change {
	if c, ok := cs.byNonzeroAfterID[p.id]; ok {
		return c
	}

	return cs.named[p.name]
}

func diffTriggers(table TableName, before, after []Trigger) []Change {
	tr := named(table, Trigger.Name, Trigger.Definition, changeKinds{
		added: ChangeTriggerAdded, dropped: ChangeTriggerDropped, changed: ChangeTriggerChanged,
	})
	definitionChanged := tr.changed
	tr.changed = func(b, a Trigger) []Change {
		changes := definitionChanged(b, a)
		if b.state != a.state {
			changes = append(changes, Change{
				kind: ChangeTriggerStateChanged, table: table, name: a.name,
				before: triggerStateSQL[b.state], after: triggerStateSQL[a.state],
			})
		}

		return changes
	}

	return tr.diff(before, after)
}

func diffPartitions(before, after Table) []Change {
	var changes []Change

	if before.partitionBy != after.partitionBy {
		changes = append(changes, Change{
			kind: ChangeTablePartitioningChanged, table: after.name,
			before: before.partitionBy, after: after.partitionBy,
		})
	}

	return append(changes, named(after.name, Partition.Name, Partition.Definition, changeKinds{
		added: ChangePartitionAdded, dropped: ChangePartitionDropped, changed: ChangePartitionChanged,
	}).diff(before.partitions, after.partitions)...)
}

// parentLink は、テーブルと親 1 つのつながり。
type parentLink struct {
	parent TableName
	kind   ParentKind
}

// diffParents は、親とのつながりの変更を返す。つながりの種類が変われば、外したものと足したものの 2 つにする。
func (r diffRules) diffParents(before, after Table) []Change {
	links := func(t Table) []parentLink {
		ls := make([]parentLink, 0, len(t.parents))
		for _, p := range t.parents {
			ls = append(ls, parentLink{parent: p, kind: t.parentKind})
		}

		return ls
	}

	return tracker[parentLink, parentLink]{
		key: func(l parentLink) parentLink { return l },
		dropped: func(l parentLink) Change {
			kind := ChangeInheritanceDropped
			if l.kind == ParentKindPartition {
				kind = ChangePartitionDetached
			}

			return Change{kind: kind, table: after.name, before: r.displayName(l.parent.namespace, l.parent.name)}
		},
		added: func(l parentLink) Change {
			kind := ChangeInheritanceAdded
			if l.kind == ParentKindPartition {
				kind = ChangePartitionAttached
			}

			return Change{kind: kind, table: after.name, after: r.displayName(l.parent.namespace, l.parent.name)}
		},
		changed: func(parentLink, parentLink) []Change { return nil },
	}.diff(links(before), links(after))
}

// definitionChange は、同じ名前の制約か索引の、前の定義（c の前）から後の定義（c の後）への変更 c を返す。前の定義に列の名前の変更を
// 当てて後の定義と同じなら、変わっていないので空。own はそのテーブルの、referenced は外部キーの指す先のテーブルの、
// 前の名前から後の名前への対応。名前は引用符を外して比べる。名前を変えると、引用符の要る名前（"user" など）と要らない
// 名前が入れ替わるため。前後の文字列が同じまま変わったもの（名前を変えた列から、前の名前の新しい列に付け替えたもの）は、
// 前に名前の変更を当てた定義を前にして、違いを読めるようにする。
func (r diffRules) definitionChange(c Change, own, referenced map[string]string) []Change {
	if len(own) == 0 && len(referenced) == 0 {
		if c.before == c.after {
			return nil
		}

		return []Change{c}
	}

	b := r.renamedDefinition(c.before, own, referenced)
	if slices.Equal(b.words(), r.renamedDefinition(c.after, nil, nil).words()) {
		return nil
	}

	if c.before == c.after {
		c.before = b.String()
	}

	return []Change{c}
}

type renamedDefinition struct {
	def          string
	toks         []sqlToken
	renamed      map[int]string
	quote        byte
	keyword      func(name string) bool
	prefixLength bool
}

// renamedDefinition は、定義 def の列の名前に当たる字句に、own・referenced の名前の変更を当てる。
// 列の名前に当たるのは、括弧の中か索引の条件（括弧の外の WHERE の後ろ）の、修飾していない名前のうち、次のどれでもないもの。
// REFERENCES の後の括弧の中は指す先の列なので、referenced を当てる。
//   - 引用符の無い名前で、大文字を含むもの。PostgreSQL は定義のキーワードを大文字で書き、引用符の要らない名前は小文字
//     だけなので、キーワード（DESC など）にあたる
//   - 引用符の無い名前で、名前なら引用符で囲むキーワード（小文字で書くリテラルの true・false など）
//   - 後ろが括弧の名前。関数の名前（lower(v)、キーワードと同じ名前の "left"(v, 2) など）か、索引の方式（btree など）。
//     ただし MySQL の引用符付きの名前は、後ろの括弧が前置きの長さ（`c`(10)）なので、列の名前にあたる
//   - XMLELEMENT・XMLPI の NAME の後ろの名前（要素の名前）
//   - :: の後ろの名前（型の名前）、COLLATE の後ろの名前（照合順序）、AS・RETURNING の後ろの名前（型の名前）と、
//     後ろが => の名前（名前付きの引数）
//   - 引用符の無い名前で、前が名前か閉じ括弧（OPERATOR(…) の閉じ括弧を除く）のもの。何語かの型の名前の続き
//     （character varying など）か、演算子クラス
func (r diffRules) renamedDefinition(def string, own, referenced map[string]string) renamedDefinition {
	d := renamedDefinition{
		def: def, toks: r.lex(def), renamed: map[int]string{}, quote: r.quote, keyword: r.keyword,
		prefixLength: r.prefixLength,
	}
	scope := renameScope{own: own, referenced: referenced, refDepth: -1}

	for i, t := range d.toks {
		if t.kind != sqlTokenWord && t.kind != sqlTokenQuoted {
			scope.step(t.kind)

			continue
		}

		scope.afterReferences = scope.afterReferences || t.word == "REFERENCES"
		scope.predicate = scope.predicate || (scope.depth == 0 && t.word == "WHERE")

		if n, ok := scope.renames()[d.value(i)]; ok && scope.inColumns() && d.columnAt(i) {
			d.renamed[i] = n
		}
	}

	return d
}

// String は、名前の変更を当てた定義を返す。当てた名前は、元の字句が引用符付きか、引用符の要る名前なら、引用符で囲む。
func (d renamedDefinition) String() string {
	var b strings.Builder

	last := 0

	for i, t := range d.toks {
		n, ok := d.renamed[i]
		if !ok {
			continue
		}

		if t.kind == sqlTokenQuoted {
			n = quoteName(n, d.def[t.start])
		} else {
			n = sqlIdentifier(n, d.quote, d.keyword)
		}

		b.WriteString(d.def[last:t.start])
		b.WriteString(n)

		last = t.end
	}

	b.WriteString(d.def[last:])

	return b.String()
}

// columnAt は、名前の字句 toks[i] が、列の名前に当たりうるかを返す（renamedDefinition の決まり）。
func (d renamedDefinition) columnAt(i int) bool {
	t := d.toks[i]

	switch prev := d.textAt(i - 1); {
	case qualifiedAt(d.toks, i), prev == "COLLATE", prev == "AS", prev == wordReturning, d.xmlNameAt(i),
		strings.HasSuffix(d.def[:t.start], "::"), strings.HasPrefix(strings.TrimLeft(d.def[t.end:], " "), "=>"):
		return false
	case t.kind == sqlTokenQuoted:
		return d.prefixLength || d.textAt(i+1) != "("
	}

	afterName := false

	if i > 0 {
		prev := d.toks[i-1].kind
		afterName = prev == sqlTokenQuoted || (prev == sqlTokenClose && !d.operatorEndsAt(i-1)) ||
			(prev == sqlTokenWord && !hasUpper(d.textAt(i-1)))
	}

	return !hasUpper(d.textAt(i)) && !d.keyword(d.textAt(i)) && d.textAt(i+1) != "(" && !afterName
}

// xmlNameAt は、toks[i] が XMLELEMENT(NAME x …)・XMLPI(NAME x …) の要素の名前 x かを返す。
func (d renamedDefinition) xmlNameAt(i int) bool {
	name := i - 1
	open := name - 1
	fn := d.textAt(open - 1)

	return d.textAt(name) == "NAME" && d.textAt(open) == "(" && (fn == "XMLELEMENT" || fn == "XMLPI")
}

func (d renamedDefinition) operatorEndsAt(i int) bool {
	open := i - 1
	for open >= 0 && d.toks[open].kind != sqlTokenOpen && d.toks[open].kind != sqlTokenClose {
		open--
	}

	return open >= 0 && d.toks[open].kind == sqlTokenOpen && d.textAt(open-1) == "OPERATOR"
}

func (d renamedDefinition) textAt(i int) string {
	if i < 0 || i >= len(d.toks) {
		return ""
	}

	return d.def[d.toks[i].start:d.toks[i].end]
}

func (d renamedDefinition) value(i int) string {
	return identifierValue(d.toks[i], d.textAt(i))
}

// words は、字句を、名前は引用符を外して名前の変更を当てたものにして返す。名前には、ほかの字句と見分けるため、先頭に NUL を
// 付ける。
func (d renamedDefinition) words() []string {
	words := make([]string, 0, len(d.toks))

	for i, t := range d.toks {
		switch {
		case d.renamed[i] != "":
			words = append(words, "\x00"+d.renamed[i])
		case t.kind == sqlTokenWord || t.kind == sqlTokenQuoted:
			words = append(words, "\x00"+d.value(i))
		default:
			words = append(words, d.textAt(i))
		}
	}

	return words
}

// nameStyle は、DB の種類ごとの名前の書き方。quote は名前を囲む引用符の字、keyword は SQL で引用符の要るキーワードか。
type nameStyle struct {
	quote   byte
	keyword func(name string) bool
}

func newNameStyle(dialect Dialect) nameStyle {
	if dialect == DialectMySQL {
		return nameStyle{quote: '`', keyword: func(string) bool { return false }}
	}

	return nameStyle{quote: '"', keyword: postgresQuotedKeyword}
}

// displayName は、名前の並び（スキーマ・テーブル・列）を、画面と CLI に出す形で「.」でつなぐ。空の名前は飛ばす。
// 「.」か quote を含む名前だけを quote で囲み、中の quote は 2 つ重ねる。大文字・キーワード・空白などは囲まない。
// 囲まない名前には「.」も quote も無いので、つないだ文字列から名前の並びが 1 通りに戻り、別の並びと同じ文字列にならない。
// SQL に書く名前は、この決まりではなく sqlIdentifier で書く。
func (s nameStyle) displayName(names ...string) string {
	q := string(s.quote)
	parts := make([]string, 0, len(names))

	for _, n := range names {
		switch {
		case n == "":
		case strings.Contains(n, ".") || strings.Contains(n, q):
			parts = append(parts, quoteName(n, s.quote))
		default:
			parts = append(parts, n)
		}
	}

	return strings.Join(parts, ".")
}

// DisplayName は、名前の並び（スキーマ・テーブル・列）を、画面と CLI に出す形で「.」でつなぐ。空の名前は飛ばす。
// 「.」かその DB の引用符の字を含む名前だけを引用符で囲むので、名前に「.」があっても別の並びと同じ文字列にならない。
func (d Dialect) DisplayName(names ...string) string {
	return newNameStyle(d).displayName(names...)
}

// DisplayNameInList は、列の並びの名前 1 つを画面に出す形にする。画面は並びを「, 」でつないで出すので、DisplayName が囲む
// 名前に加えて「,」を含む名前も引用符で囲む。囲まない名前には「,」が無いので、つないだ文字列から列の並びが 1 通りに戻る。
func (d Dialect) DisplayNameInList(name string) string {
	s := newNameStyle(d)
	if strings.Contains(name, ",") {
		return quoteName(name, s.quote)
	}

	return s.displayName(name)
}

// owner は、シーケンスを持つ列を「<テーブル>.<列>」で返す。持つ列が無ければ空。
func (r diffRules) owner(q Sequence) string {
	if q.ownerColumn == "" {
		return ""
	}

	return r.displayName(q.ownerTable.namespace, q.ownerTable.name, q.ownerColumn)
}

// sqlIdentifier は、名前を SQL にそのまま書ける形で返す。引用符の要らない名前（plainName で、keyword でないもの）は
// そのまま、ほかは quote で囲む。画面と CLI に出す名前は、この決まりではなく displayName で書く。
func sqlIdentifier(name string, quote byte, keyword func(name string) bool) string {
	if plainName(name) && !keyword(name) {
		return name
	}

	return quoteName(name, quote)
}

// quoteName は、名前を quote で囲む。名前の中の quote は 2 つ重ねる。
func quoteName(name string, quote byte) string {
	q := string(quote)

	return q + strings.ReplaceAll(name, q, q+q) + q
}

func plainName(name string) bool {
	for i, c := range []byte(name) {
		if c != '_' && (c < 'a' || c > 'z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}

	return name != ""
}

func hasUpper(s string) bool {
	return strings.ContainsFunc(s, func(c rune) bool { return c >= 'A' && c <= 'Z' })
}

// renameScope は、定義を前から読むときの、括弧の深さと、どのテーブルの名前の変更を当てるか。
type renameScope struct {
	own, referenced map[string]string
	depth           int
	// refDepth は、REFERENCES の後の括弧の深さ。その括弧の中では referenced を当てる。外にいれば -1。
	refDepth        int
	afterReferences bool
	predicate       bool
}

// step は、名前でない字句 kind を読んで、括弧の深さを進める。
func (s *renameScope) step(kind sqlTokenKind) {
	switch kind {
	case sqlTokenOpen:
		s.depth++

		if s.afterReferences {
			s.refDepth, s.afterReferences = s.depth, false
		}

	case sqlTokenClose:
		if s.depth == s.refDepth {
			s.refDepth = -1
		}

		s.depth--

	default:
	}
}

// inColumns は、列の名前が書かれうるところ（括弧の中か、索引の条件）にいるかを返す。括弧の外のほかの名前は、索引と
// テーブルの名前。
func (s *renameScope) inColumns() bool {
	return s.depth > 0 || s.predicate
}

func (s *renameScope) renames() map[string]string {
	if s.refDepth > 0 {
		return s.referenced
	}

	return s.own
}

// identifierValue は、名前の字句 t（text はその文字列）の、引用符を外した名前を返す。
func identifierValue(t sqlToken, text string) string {
	if t.kind != sqlTokenQuoted || len(text) < 2 {
		return text
	}

	quote := text[:1]

	return strings.ReplaceAll(text[1:len(text)-1], quote+quote, quote)
}

// qualifiedAt は、toks[i] が、点でつないだ名前（public.t など）の一部かを返す。
func qualifiedAt(toks []sqlToken, i int) bool {
	return (i > 0 && toks[i-1].kind == sqlTokenDot) || (i+1 < len(toks) && toks[i+1].kind == sqlTokenDot)
}

// tracker は、前後の版で同じものを key で合わせ、変更にするやり方。
type tracker[T any, K comparable] struct {
	key       func(T) K
	beforeKey func(T) K
	dropped   func(T) Change
	added     func(T) Change
	// changed は、前と後の両方にあるものの変更を返す。変わっていなければ空。
	changed func(before, after T) []Change
	// inherited は、親から受け継いだものかを返す。受け継いだものの変更は親に出るので、子には出さない。nil なら、受け継がない。
	inherited func(T) bool
}

// diff は、before にだけあるものを削除に、after にだけあるものを追加に、両方にあるものを changed で変更にする。
// 削除を before の順に、その後に、追加と変更を after の順に並べる。
// 受け継いだものは、合わせるときには使い、変更にはしない。ATTACH・DETACH では、同じものが自分のものから
// 受け継いだものに（またはその逆に）変わるため、前か後のどちらかで受け継いでいれば、変更にしない。
func (tr tracker[T, K]) diff(before, after []T) []Change {
	beforeKey := tr.key
	if tr.beforeKey != nil {
		beforeKey = tr.beforeKey
	}

	beforeByKey := indexBy(before, beforeKey)
	afterByKey := indexBy(after, tr.key)
	inherited := func(items ...T) bool {
		return tr.inherited != nil && slices.ContainsFunc(items, tr.inherited)
	}

	var changes []Change

	for _, b := range before {
		if _, ok := afterByKey[beforeKey(b)]; !ok && !inherited(b) {
			changes = append(changes, tr.dropped(b))
		}
	}

	for _, a := range after {
		b, ok := beforeByKey[tr.key(a)]

		switch {
		case inherited(a) || (ok && inherited(b)):
		case ok:
			changes = append(changes, tr.changed(b, a)...)
		default:
			changes = append(changes, tr.added(a))
		}
	}

	return changes
}

// columnTracker は、列を追うやり方を返す。byNumber なら内部の番号で、そうでなければ名前で合わせる。
// 名前で合わせるときは、前の列の名前に、テーブルの列の名前の変更 own を当てる。名前の変更で後の名前を取られた前の列は、
// どの後の列とも合わせない（消した列にする）。
// 消した列を前の番号の順に、その後に、後の列の番号の順に、追加と変わったところを並べる。
func columnTracker(table TableName, byNumber bool, own map[string]string) tracker[Column, string] {
	key := Column.Name
	beforeKey := key

	switch {
	case byNumber:
		key = func(c Column) string { return strconv.Itoa(c.number) }
		beforeKey = key
	case len(own) > 0:
		taken := slices.Collect(maps.Values(own))
		beforeKey = func(c Column) string {
			if n, ok := own[c.name]; ok {
				return n
			}

			if slices.Contains(taken, c.name) {
				return "\x00" + c.name
			}

			return c.name
		}
	}

	return tracker[Column, string]{
		key:       key,
		beforeKey: beforeKey,
		dropped:   func(b Column) Change { return Change{kind: ChangeColumnDropped, table: table, name: b.name} },
		added:     func(a Column) Change { return Change{kind: ChangeColumnAdded, table: table, name: a.name} },
		changed:   func(b, a Column) []Change { return diffColumn(table, b, a) },
	}
}

// diffColumn は、同じ列の前と後の違いを返す。名前と型が両方変われば、名前の変更と型の変更の 2 つにする。
func diffColumn(table TableName, before, after Column) []Change {
	pairs := []struct {
		kind          ChangeKind
		before, after string
	}{
		{ChangeColumnRenamed, before.name, after.name},
		{ChangeColumnTypeChanged, before.dataType, after.dataType},
		{ChangeColumnNotNullChanged, notNullString(before.notNull), notNullString(after.notNull)},
		{ChangeColumnDefaultChanged, before.defaultValue, after.defaultValue},
		{ChangeColumnCommentChanged, before.comment, after.comment},
		{ChangeColumnCollationChanged, before.collation, after.collation},
		{ChangeColumnGenerationChanged, before.generation, after.generation},
		{ChangeColumnExtraChanged, before.extra, after.extra},
	}

	var changes []Change

	for _, p := range pairs {
		if p.kind == ChangeColumnCollationChanged && (p.before == "" || p.after == "") {
			continue
		}

		if p.before != p.after {
			changes = append(
				changes,
				Change{kind: p.kind, table: table, name: after.name, before: p.before, after: p.after},
			)
		}
	}

	return changes
}

func notNullString(notNull bool) string {
	if notNull {
		return notNullText
	}

	return nullableText
}

// changeKinds は、追うものの追加・削除・変更の種類。変更を追わないものでは changed は空。
type changeKinds struct {
	added, dropped, changed ChangeKind
}

// named は、名前で追うもの（制約・索引・トリガー・パーティション・拡張）を追うやり方を返す。table はそのテーブル（拡張ではゼロ値）。
// 同じ名前で definition の違うものを kinds.changed にする。前後は definition。
func named[T any](table TableName, name, definition func(T) string, kinds changeKinds) tracker[T, string] {
	return tracker[T, string]{
		key:     name,
		dropped: func(b T) Change { return Change{kind: kinds.dropped, table: table, name: name(b)} },
		added:   func(a T) Change { return Change{kind: kinds.added, table: table, name: name(a)} },
		changed: func(b, a T) []Change {
			if definition(b) == definition(a) {
				return nil
			}

			return []Change{
				{kind: kinds.changed, table: table, name: name(a), before: definition(b), after: definition(a)},
			}
		},
	}
}

func (r diffRules) diffEnums(before, after []Enum) []Change {
	return tracker[Enum, [2]string]{
		key: func(e Enum) [2]string { return [2]string{e.namespace, e.name} },
		dropped: func(b Enum) Change {
			return Change{kind: ChangeEnumDropped, name: r.displayName(b.namespace, b.name)}
		},
		added: func(a Enum) Change { return Change{kind: ChangeEnumAdded, name: r.displayName(a.namespace, a.name)} },
		changed: func(b, a Enum) []Change {
			if slices.Equal(b.values, a.values) {
				return nil
			}

			return []Change{{
				kind: ChangeEnumValuesChanged, name: r.displayName(a.namespace, a.name),
				before: enumValuesText(b.values), after: enumValuesText(a.values),
			}}
		},
	}.diff(before, after)
}

func enumValuesText(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, "'"+strings.ReplaceAll(v, "'", "''")+"'")
	}

	return strings.Join(quoted, ", ")
}

func (r diffRules) diffSequences(before, after Schema) []Change {
	byID := r.tracking == trackByNumber
	from, to := newSequenceSide(before, byID), newSequenceSide(after, byID)

	var changes []Change

	for _, b := range before.sequences {
		a, ok := to.find(b, from)
		if ok && renamedSequence(from, to, b, a) || !ok && !from.bornOrDiedWithOwner(b, to) {
			changes = append(changes, Change{kind: ChangeSequenceDropped, name: r.displayName(b.namespace, b.name)})
		}
	}

	for _, a := range after.sequences {
		b, ok := from.find(a, to)
		if !ok && !to.bornOrDiedWithOwner(a, from) || ok && renamedSequence(from, to, b, a) {
			changes = append(changes, Change{kind: ChangeSequenceAdded, name: r.displayName(a.namespace, a.name)})
		}

		if ok {
			changes = append(changes, r.changedSequence(from, to, b, a)...)
		}
	}

	return changes
}

func (r diffRules) changedSequence(from, to sequenceSide, b, a Sequence) []Change {
	name := r.displayName(a.namespace, a.name)

	var changes []Change
	if b.definition != a.definition {
		changes = append(changes, Change{
			kind: ChangeSequenceChanged, name: name, before: b.definition, after: a.definition,
		})
	}

	if o, _ := from.counterpart(from.owner(b), to); o != to.owner(a) {
		changes = append(changes, Change{
			kind: ChangeSequenceOwnerChanged, name: name, before: r.owner(b), after: r.owner(a),
		})
	}

	return changes
}

func renamedSequence(from, to sequenceSide, b, a Sequence) bool {
	sameName := b.namespace == a.namespace && b.name == a.name

	return !sameName && !movedWithOwnerTable(from, to, b, a)
}

func movedWithOwnerTable(from, to sequenceSide, b, a Sequence) bool {
	o, ownerTableRead := from.counterpart(from.owner(b), to)
	inOwnerSchema := b.namespace == b.ownerTable.namespace && a.namespace == a.ownerTable.namespace

	return b.name == a.name && ownerTableRead && o == to.owner(a) && inOwnerSchema
}

type sequenceOwner struct {
	byID   columnID
	byName columnName
}

type columnName struct {
	table  TableName
	column string
}

type sequenceSide struct {
	byID        bool
	sequenceIDs map[uint32]Sequence
	sequences   map[[2]string]Sequence
	tableIDs    map[uint32]Table
	tables      map[TableName]Table
}

func newSequenceSide(s Schema, byID bool) sequenceSide {
	return sequenceSide{
		byID:        byID,
		sequenceIDs: indexBy(s.sequences, func(q Sequence) uint32 { return q.id }),
		sequences:   indexBy(s.sequences, func(q Sequence) [2]string { return [2]string{q.namespace, q.name} }),
		tableIDs:    indexBy(s.tables, func(t Table) uint32 { return t.id }),
		tables:      indexBy(s.tables, Table.Name),
	}
}

// find は、版 other のシーケンス q を、この版から探す。内部の番号で比べる形式では oid で探す。ただし、持つテーブルを同じ
// 名前で作り直したとき（#11 で同じテーブルとして比べる）に、持つ列とともに同じ名前で作り直したシーケンスは、同じシーケンスに
// する。
func (d sequenceSide) find(q Sequence, other sequenceSide) (Sequence, bool) {
	namesake, named := d.sequences[[2]string{q.namespace, q.name}]
	if !d.byID || q.id == 0 {
		return namesake, named
	}

	if found, ok := d.sequenceIDs[q.id]; ok {
		return found, true
	}

	_, continuing := other.sequenceIDs[namesake.id]
	w := other.owner(q)
	o, ok := other.counterpart(w, d)
	recreatedTable := o.byID.table != w.byID.table

	return namesake, named && !continuing && ok && recreatedTable && o == d.owner(namesake)
}

func (d sequenceSide) owner(q Sequence) sequenceOwner {
	switch {
	case q.ownerColumn == "":
		return sequenceOwner{}
	case d.byID && q.ownerID.table != 0:
		return sequenceOwner{byID: q.ownerID}
	default:
		return sequenceOwner{byName: columnName{table: q.ownerTable, column: q.ownerColumn}}
	}
}

func (d sequenceSide) column(w sequenceOwner) (Table, Column, bool) {
	t, ok := d.tables[w.byName.table]
	match := func(c Column) bool { return c.name == w.byName.column }

	if w.byID != (columnID{}) {
		t, ok = d.tableIDs[w.byID.table]
		match = func(c Column) bool { return c.number == w.byID.number }
	}

	i := slices.IndexFunc(t.columns, match)
	if !ok || i < 0 {
		return Table{}, Column{}, false
	}

	return t, t.columns[i], true
}

// counterpart は、この版の持つ列 w にあたる、版 other の列を返す。内部の番号で比べる形式では、同じ oid のテーブルの同じ
// 番号の列にあたる。テーブルを消して同じ名前で作り直したとき（前後どちらのテーブルの oid も反対側の版に無い）は、テーブルの
// 差分（#11）がテーブルを名前で合わせ、作り直したテーブルの列を名前で追うのに合わせ、同じ名前のテーブルの同じ名前の列に
// あたる。テーブルの種類が変われば、あたる列は無い。
func (d sequenceSide) counterpart(w sequenceOwner, other sequenceSide) (sequenceOwner, bool) {
	here, c, ok := d.column(w)
	if !ok {
		return w, false
	}

	there := w
	if _, kept := other.tableIDs[w.byID.table]; w.byID != (columnID{}) && !kept {
		there = other.recreatedColumn(here, c, d)
	}

	t, _, ok := other.column(there)
	if !ok || t.kind != here.kind {
		return w, false
	}

	return there, true
}

// recreatedColumn は、版 other のテーブル t を消して同じ名前で作り直したこの版のテーブルの、列 c と同じ名前の列を返す。
func (d sequenceSide) recreatedColumn(t Table, c Column, other sequenceSide) sequenceOwner {
	r, ok := d.tables[t.name]
	if _, kept := other.tableIDs[r.id]; !ok || kept {
		return sequenceOwner{}
	}

	i := slices.IndexFunc(r.columns, func(rc Column) bool { return rc.name == c.name })
	if i < 0 {
		return sequenceOwner{}
	}

	return sequenceOwner{byID: columnID{table: r.id, number: r.columns[i].number}}
}

func (d sequenceSide) ownerOnlyHere(q Sequence, other sequenceSide) bool {
	w := d.owner(q)
	_, _, inHere := d.column(w)
	_, inThere := d.counterpart(w, other)

	return inHere && !inThere
}

func (d sequenceSide) bornOrDiedWithOwner(q Sequence, other sequenceSide) bool {
	return d.ownerOnlyHere(q, other) && !d.recreatedWithShownNamesake(q, other)
}

func (d sequenceSide) recreatedWithShownNamesake(q Sequence, other sequenceSide) bool {
	namesake, ok := other.sequences[[2]string{q.namespace, q.name}]
	if !ok {
		return false
	}

	counterpart, continuing := d.find(namesake, other)
	if continuing {
		return renamedSequence(d, other, counterpart, namesake)
	}

	return !other.ownerOnlyHere(namesake, d)
}

// diffFunctions は、関数の追加・削除と定義の変更を返す。関数はスキーマ・名前・引数の型の組で追う。
// 文字列をつないで合わせると、"a.b".c と a."b.c" が同じになるため。
func (r diffRules) diffFunctions(before, after []Function) []Change {
	return tracker[Function, [3]string]{
		key:     func(f Function) [3]string { return [3]string{f.namespace, f.name, f.arguments} },
		dropped: func(b Function) Change { return Change{kind: ChangeFunctionDropped, name: r.signature(b)} },
		added:   func(a Function) Change { return Change{kind: ChangeFunctionAdded, name: r.signature(a)} },
		changed: func(b, a Function) []Change {
			if b.definition == a.definition {
				return nil
			}

			return []Change{
				{kind: ChangeFunctionChanged, name: r.signature(a), before: b.definition, after: a.definition},
			}
		},
	}.diff(before, after)
}

// diffExtensions は、拡張の追加・削除と、版とスキーマの変更を返す。版とスキーマが両方変われば、変更を 2 つにする。
func diffExtensions(before, after []Extension) []Change {
	tr := named(TableName{}, Extension.Name, Extension.Version, changeKinds{
		added: ChangeExtensionAdded, dropped: ChangeExtensionDropped, changed: ChangeExtensionChanged,
	})
	versionChanged := tr.changed
	tr.changed = func(b, a Extension) []Change {
		changes := versionChanged(b, a)
		if b.namespace != a.namespace {
			changes = append(changes, Change{
				kind: ChangeExtensionSchemaChanged, name: a.name, before: b.namespace, after: a.namespace,
			})
		}

		return changes
	}

	return tr.diff(before, after)
}

// signature は「<スキーマ>.<名前>(<引数の型>)」を返す。同じ名前で引数の違う関数を見分ける。スキーマが空なら名前から始める。
// スキーマと名前は displayName で書く。
func (r diffRules) signature(f Function) string {
	return r.displayName(f.namespace, f.name) + "(" + f.arguments + ")"
}

func indexBy[T any, K comparable](items []T, key func(T) K) map[K]T {
	m := make(map[K]T, len(items))
	for _, item := range items {
		m[key(item)] = item
	}

	return m
}
