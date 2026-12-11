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

	// ChangeConstraintAdded は、制約の追加。
	ChangeConstraintAdded ChangeKind = "constraint_added"
	// ChangeConstraintDropped は、制約の削除。
	ChangeConstraintDropped ChangeKind = "constraint_dropped"
	// ChangeConstraintChanged は、同じ名前の制約の定義の変更。前後は定義。列の名前の変更だけで変わった定義は含めない。
	ChangeConstraintChanged ChangeKind = "constraint_changed"
	// ChangeIndexAdded は、索引の追加。
	ChangeIndexAdded ChangeKind = "index_added"
	// ChangeIndexDropped は、索引の削除。
	ChangeIndexDropped ChangeKind = "index_dropped"
	// ChangeIndexChanged は、同じ名前の索引の定義の変更。前後は定義。列の名前の変更だけで変わった定義は含めない。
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
	// 前後は「<テーブル>.<列>」で、持つ列が無ければ空。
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

// Before は、変わる前の値を返す。追加と削除では空（親とのつながりの変更では、外した親の名前）。
func (c Change) Before() string {
	return c.before
}

// After は、変わった後の値を返す。追加と削除では空（親とのつながりの変更では、足した親の名前）。
func (c Change) After() string {
	return c.after
}

// SchemaDiff は、ある版と、その 1 つ前の版のスキーマの違い。最初の版は、空のスキーマとの違い。
type SchemaDiff struct {
	version MigrationVersion
	changes []Change
}

// Version は版を返す。
func (d SchemaDiff) Version() MigrationVersion {
	return d.version
}

// Changes は変更を返す。テーブルの名前の順、同じテーブルの中では、テーブルそのもの・親とのつながり・列・制約・索引・
// トリガーの順。パーティションと継承の子が親から受け継いだ列・制約・索引の変更は、親にだけ出し、子には出さない。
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
	tracking columnTracking
	// lex は、制約・索引の定義を字句に分ける。DB の種類ごとに、文字列や名前の引用符の読み方が違う。
	lex func(sql string) []sqlToken
}

// Diffs は、版ごとに、1 つ前の版のスキーマとの違いを返す。版の順に並ぶ。
// format は、スナップショットを取ったマイグレーションの形式で、dialect は流した DB の種類。
// 前の版の上に重ねて流した形式（Cumulative）では、名前を変えた列を削除と追加にしない。PostgreSQL ではテーブルの列を
// 内部の番号で追い、MySQL では版の SQL に書いた名前の変更（NewSnapshotWithColumnRenames）を当てて名前で追う。
// 版ごとに新しい DB に流した形式と、ビューでは、内部の番号は列の位置でしかないので、列を名前で追う。
func (s Snapshots) Diffs(format MigrationFormat, dialect Dialect) []SchemaDiff {
	rules := diffRules{tracking: trackByName, lex: lexPostgres}

	switch {
	case !format.Cumulative():
	case dialect == DialectMySQL:
		rules.tracking = trackByStatedRenames
	default:
		rules.tracking = trackByNumber
	}

	if dialect == DialectMySQL {
		rules.lex = lexMySQL
	}

	diffs := make([]SchemaDiff, 0, len(s.items))

	var before Schema

	for _, snap := range s.items {
		diffs = append(diffs, SchemaDiff{version: snap.version, changes: rules.diffSchemas(before, snap)})
		before = snap.schema
	}

	return diffs
}

func (r diffRules) diffSchemas(before Schema, snap Snapshot) []Change {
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

	for _, name := range names {
		b, inBefore := beforeTables[name]
		a, inAfter := afterTables[name]

		switch {
		case inBefore && inAfter && b.kind == a.kind:
			changes = append(changes, r.diffTable(b, a, renames)...)
		default:
			if inBefore {
				changes = append(changes, Change{kind: ChangeTableDropped, table: name})
			}

			if inAfter {
				changes = append(changes, Change{kind: ChangeTableAdded, table: name})
			}
		}
	}

	changes = append(changes, diffEnums(before.enums, after.enums)...)
	changes = append(changes, diffSequences(before.sequences, after.sequences, changes)...)
	changes = append(changes, diffFunctions(before.functions, after.functions)...)

	return append(changes, diffExtensions(before.extensions, after.extensions)...)
}

// columnRenames は、テーブルごとの、列の前の名前から後の名前への対応。
type columnRenames map[TableName]map[string]string

// ビューは列を名前で追うので含めない。
func renamesOf(before map[TableName]Table, after []Table) columnRenames {
	renames := columnRenames{}

	for _, a := range after {
		b, ok := before[a.name]
		if !ok || b.kind != a.kind || a.kind != TableKindTable {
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

func (r diffRules) diffTable(before, after Table, renames columnRenames) []Change {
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

	changes = append(changes, diffParents(before, after)...)

	// ビューとマテリアライズドビューは、列を変えるときに消して作り直すことが多く、番号が列の位置でしかなくなる。
	// 名前で追い、作り直したビューの列を名前の変更に取り違えないようにする。
	tracksNumber := r.tracking == trackByNumber && after.kind == TableKindTable
	changes = append(changes, columnTracker(name, tracksNumber, own).diff(before.columns, after.columns)...)
	// 制約と索引の定義は列の名前を含むので、前の定義に列の名前の変更を当ててから比べる。外部キーの指す先の列には、
	// 指す先のテーブルの名前の変更を当てる。
	constraints := named(name, Constraint.Name, Constraint.Definition, changeKinds{
		added: ChangeConstraintAdded, dropped: ChangeConstraintDropped, changed: ChangeConstraintChanged,
	}, func(b, a Constraint) bool {
		return r.sameDefinition(b.definition, a.definition, own, renames[b.referencedTable])
	})
	constraints.inherited = Constraint.Inherited
	changes = append(changes, constraints.diff(before.constraints, after.constraints)...)

	indexes := named(name, Index.Name, Index.Definition, changeKinds{
		added: ChangeIndexAdded, dropped: ChangeIndexDropped, changed: ChangeIndexChanged,
	}, func(b, a Index) bool {
		return r.sameDefinition(b.definition, a.definition, own, nil)
	})
	indexes.inherited = Index.Inherited
	changes = append(changes, indexes.diff(before.indexes, after.indexes)...)

	return append(changes, diffTriggers(name, before.triggers, after.triggers)...)
}

func diffTriggers(table TableName, before, after []Trigger) []Change {
	tr := named(table, Trigger.Name, Trigger.Definition, changeKinds{
		added: ChangeTriggerAdded, dropped: ChangeTriggerDropped, changed: ChangeTriggerChanged,
	}, nil)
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

// parentLink は、テーブルと親 1 つのつながり。
type parentLink struct {
	parent TableName
	kind   ParentKind
}

// diffParents は、親とのつながりの変更を返す。つながりの種類が変われば、外したものと足したものの 2 つにする。
func diffParents(before, after Table) []Change {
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

			return Change{kind: kind, table: after.name, before: l.parent.String()}
		},
		added: func(l parentLink) Change {
			kind := ChangeInheritanceAdded
			if l.kind == ParentKindPartition {
				kind = ChangePartitionAttached
			}

			return Change{kind: kind, table: after.name, after: l.parent.String()}
		},
		changed: func(parentLink, parentLink) []Change { return nil },
	}.diff(links(before), links(after))
}

// sameDefinition は、前の定義 before に列の名前の変更を当てると、後の定義 after と同じになるかを返す。
// own はそのテーブルの、referenced は外部キーの指す先のテーブルの、前の名前から後の名前への対応。
// 名前の変更は、括弧の中の、修飾していない名前にだけ当てる。括弧の外は索引とテーブルの名前で、修飾した名前は
// テーブルや関数の名前のため。REFERENCES の後の括弧の中は指す先の列なので、referenced を当てる。
// 名前は引用符を外して比べる。名前を変えると、引用符の要る名前（"user" など）と要らない名前が入れ替わるため。
func (r diffRules) sameDefinition(before, after string, own, referenced map[string]string) bool {
	if len(own) == 0 && len(referenced) == 0 {
		return before == after
	}

	return slices.Equal(definitionWords(r.lex, before, own, referenced), definitionWords(r.lex, after, nil, nil))
}

// definitionWords は、定義を字句に分け、名前は引用符を外して own・referenced の名前の変更を当てたものを返す。
// 名前には、ほかの字句と見分けるため、先頭に NUL を付ける。
func definitionWords(lex func(string) []sqlToken, def string, own, referenced map[string]string) []string {
	toks := lex(def)
	words := make([]string, 0, len(toks))
	scope := renameScope{own: own, referenced: referenced, refDepth: -1}

	for i, t := range toks {
		text := def[t.start:t.end]
		if t.kind != sqlTokenWord && t.kind != sqlTokenQuoted {
			scope.step(t.kind)

			words = append(words, text)

			continue
		}

		scope.afterReferences = scope.afterReferences || t.word == "REFERENCES"

		name := identifierValue(t, text)
		if n, ok := scope.renames()[name]; ok && scope.depth > 0 && !qualifiedAt(toks, i) {
			name = n
		}

		words = append(words, "\x00"+name)
	}

	return words
}

// renameScope は、定義を前から読むときの、括弧の深さと、どのテーブルの名前の変更を当てるか。
type renameScope struct {
	own, referenced map[string]string
	depth           int
	// refDepth は、REFERENCES の後の括弧の深さ。その括弧の中では referenced を当てる。外にいれば -1。
	refDepth        int
	afterReferences bool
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
		inherited: Column.Inherited,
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
	}

	var changes []Change

	for _, p := range pairs {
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

// named は、名前で追うもの（制約・索引・トリガー・拡張）を追うやり方を返す。table はそのテーブル（拡張ではゼロ値）。
// 同じ名前で、same が同じと見ないものを kinds.changed にする。前後は definition。same が nil なら definition を比べる。
func named[T any](
	table TableName, name, definition func(T) string, kinds changeKinds, same func(before, after T) bool,
) tracker[T, string] {
	if same == nil {
		same = func(b, a T) bool { return definition(b) == definition(a) }
	}

	return tracker[T, string]{
		key:     name,
		dropped: func(b T) Change { return Change{kind: kinds.dropped, table: table, name: name(b)} },
		added:   func(a T) Change { return Change{kind: kinds.added, table: table, name: name(a)} },
		changed: func(b, a T) []Change {
			if same(b, a) {
				return nil
			}

			return []Change{
				{kind: kinds.changed, table: table, name: name(a), before: definition(b), after: definition(a)},
			}
		},
	}
}

func diffEnums(before, after []Enum) []Change {
	return tracker[Enum, [2]string]{
		key:     func(e Enum) [2]string { return [2]string{e.namespace, e.name} },
		dropped: func(b Enum) Change { return Change{kind: ChangeEnumDropped, name: qualify(b.namespace, b.name)} },
		added:   func(a Enum) Change { return Change{kind: ChangeEnumAdded, name: qualify(a.namespace, a.name)} },
		changed: func(b, a Enum) []Change {
			if slices.Equal(b.values, a.values) {
				return nil
			}

			return []Change{{
				kind: ChangeEnumValuesChanged, name: qualify(a.namespace, a.name),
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

// diffSequences は、シーケンスの追加・削除と、定義と持つ列の変更を返す。シーケンスはスキーマと名前の組で追う。
// 列が持つシーケンスの追加と削除は、同じ版でその列かテーブルを足す・消すとき（serial や IDENTITY の列、テーブルと一緒に
// 作って消すとき）だけ、tableChanges のその変更に含めて出さない。持つ列の名前が変わっただけのとき（列の名前の変更や、
// テーブルの名前の変更で前のテーブルを消して後のテーブルを足したとき）も、持つ列の変更にしない。
func diffSequences(before, after []Sequence, tableChanges []Change) []Change {
	stated := make(changeSet, len(tableChanges))
	for _, c := range tableChanges {
		stated[c] = true
	}

	withOwner := func(kind, table, column ChangeKind) func(Sequence) Change {
		return func(q Sequence) Change {
			if stated.ownerGoes(q, table, column) {
				return Change{}
			}

			return Change{kind: kind, name: qualify(q.namespace, q.name)}
		}
	}

	changes := tracker[Sequence, [2]string]{
		key:     func(q Sequence) [2]string { return [2]string{q.namespace, q.name} },
		dropped: withOwner(ChangeSequenceDropped, ChangeTableDropped, ChangeColumnDropped),
		added:   withOwner(ChangeSequenceAdded, ChangeTableAdded, ChangeColumnAdded),
		changed: func(b, a Sequence) []Change {
			name := qualify(a.namespace, a.name)

			var changes []Change
			if b.definition != a.definition {
				changes = append(changes, Change{
					kind: ChangeSequenceChanged, name: name, before: b.definition, after: a.definition,
				})
			}

			if b.owner() != a.owner() && !stated.ownerRenamed(b, a) {
				changes = append(changes, Change{
					kind: ChangeSequenceOwnerChanged, name: name, before: b.owner(), after: a.owner(),
				})
			}

			return changes
		},
	}.diff(before, after)

	return slices.DeleteFunc(changes, func(c Change) bool { return c.kind == "" })
}

// changeSet は、同じ版のテーブルと列の変更の集まり。
type changeSet map[Change]bool

// ownerGoes は、シーケンスを持つ列のテーブルか列が、この版で table か column の種類の変更（足す・消す）を受けたかを返す。
func (s changeSet) ownerGoes(q Sequence, table, column ChangeKind) bool {
	if q.ownerColumn == "" {
		return false
	}

	return s[Change{kind: table, table: q.ownerTable}] ||
		s[Change{kind: column, table: q.ownerTable, name: q.ownerColumn}]
}

// ownerRenamed は、シーケンスを持つ列が、テーブルの名前の変更（前のテーブルの削除と後のテーブルの追加）か、列の名前の
// 変更で b から a に変わっただけかを返す。
func (s changeSet) ownerRenamed(b, a Sequence) bool {
	if b.ownerColumn == "" || a.ownerColumn == "" {
		return false
	}

	if s[Change{kind: ChangeTableDropped, table: b.ownerTable}] &&
		s[Change{kind: ChangeTableAdded, table: a.ownerTable}] {
		return true
	}

	renamed := Change{
		kind: ChangeColumnRenamed, table: a.ownerTable, name: a.ownerColumn,
		before: b.ownerColumn, after: a.ownerColumn,
	}

	return b.ownerTable == a.ownerTable && s[renamed]
}

// diffFunctions は、関数の追加・削除と定義の変更を返す。関数はスキーマ・名前・引数の型の組で追う。
// 文字列をつないで合わせると、"a.b".c と a."b.c" が同じになるため。
func diffFunctions(before, after []Function) []Change {
	return tracker[Function, [3]string]{
		key:     func(f Function) [3]string { return [3]string{f.namespace, f.name, f.arguments} },
		dropped: func(b Function) Change { return Change{kind: ChangeFunctionDropped, name: b.signature()} },
		added:   func(a Function) Change { return Change{kind: ChangeFunctionAdded, name: a.signature()} },
		changed: func(b, a Function) []Change {
			if b.definition == a.definition {
				return nil
			}

			return []Change{
				{kind: ChangeFunctionChanged, name: a.signature(), before: b.definition, after: a.definition},
			}
		},
	}.diff(before, after)
}

// diffExtensions は、拡張の追加・削除と、版とスキーマの変更を返す。版とスキーマが両方変われば、変更を 2 つにする。
func diffExtensions(before, after []Extension) []Change {
	tr := named(TableName{}, Extension.Name, Extension.Version, changeKinds{
		added: ChangeExtensionAdded, dropped: ChangeExtensionDropped, changed: ChangeExtensionChanged,
	}, nil)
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
func (f Function) signature() string {
	return qualify(f.namespace, f.name) + "(" + f.arguments + ")"
}

func indexBy[T any, K comparable](items []T, key func(T) K) map[K]T {
	m := make(map[K]T, len(items))
	for _, item := range items {
		m[key(item)] = item
	}

	return m
}
