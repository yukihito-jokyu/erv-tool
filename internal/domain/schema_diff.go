package domain

import (
	"slices"
	"strconv"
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
	// ChangeIndexAdded は、索引の追加。
	ChangeIndexAdded ChangeKind = "index_added"
	// ChangeIndexDropped は、索引の削除。
	ChangeIndexDropped ChangeKind = "index_dropped"
	// ChangeTriggerAdded は、トリガーの追加。
	ChangeTriggerAdded ChangeKind = "trigger_added"
	// ChangeTriggerDropped は、トリガーの削除。
	ChangeTriggerDropped ChangeKind = "trigger_dropped"
	// ChangeTriggerChanged は、トリガーの定義の変更。前後は定義。
	ChangeTriggerChanged ChangeKind = "trigger_changed"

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
)

const (
	notNullText  = "NOT NULL"
	nullableText = "NULL"
)

// Change は、隣り合う版のスキーマの変更 1 つ。
type Change struct {
	kind ChangeKind
	// table は、変わったもののテーブル。関数と拡張ではゼロ値。
	table TableName
	// name は、変わったものの名前。列・制約・索引・トリガーと拡張はその名前、関数は「<スキーマ>.<名前>(<引数の型>)」。
	// テーブルそのものの変更では空。列の名前の変更などでは、後の名前。
	name   string
	before string
	after  string
}

// Kind は変更の種類を返す。
func (c Change) Kind() ChangeKind {
	return c.kind
}

// Table は、変わったもののテーブルを返す。関数と拡張ではゼロ値。
func (c Change) Table() TableName {
	return c.table
}

// Name は、変わったものの名前を返す。テーブルそのものの変更では空。名前の変更では後の名前。
func (c Change) Name() string {
	return c.name
}

// Before は、変わる前の値を返す。追加と削除では空。
func (c Change) Before() string {
	return c.before
}

// After は、変わった後の値を返す。追加と削除では空。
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

// Changes は変更を返す。テーブルの名前の順、同じテーブルの中では、テーブルそのもの・列・制約・索引・トリガーの順。
// テーブルの後に、関数、拡張の順に並ぶ。
func (d SchemaDiff) Changes() []Change {
	return slices.Clone(d.changes)
}

// Diffs は、版ごとに、1 つ前の版のスキーマとの違いを返す。版の順に並ぶ。
// format は、スナップショットを取ったマイグレーションの形式。前の版の上に重ねて流した形式（Cumulative）では、
// テーブルの列を内部の番号で追い、名前を変えた列を削除と追加にしない。版ごとに新しい DB に流した形式と、ビューでは、
// 内部の番号は列の位置でしかないので、列を名前で追う。
func (s Snapshots) Diffs(format MigrationFormat) []SchemaDiff {
	byNumber := format.Cumulative()
	diffs := make([]SchemaDiff, 0, len(s.items))

	var before Schema

	for _, snap := range s.items {
		diffs = append(diffs, SchemaDiff{version: snap.version, changes: diffSchemas(before, snap.schema, byNumber)})
		before = snap.schema
	}

	return diffs
}

// diffSchemas は、before から after への変更を返す。byNumber なら列を内部の番号で、そうでなければ名前で追う。
func diffSchemas(before, after Schema, byNumber bool) []Change {
	var changes []Change

	beforeTables := indexBy(before.tables, Table.Name)
	afterTables := indexBy(after.tables, Table.Name)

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
			changes = append(changes, diffTable(b, a, byNumber)...)
		default:
			if inBefore {
				changes = append(changes, Change{kind: ChangeTableDropped, table: name})
			}

			if inAfter {
				changes = append(changes, Change{kind: ChangeTableAdded, table: name})
			}
		}
	}

	changes = append(changes, diffFunctions(before.functions, after.functions)...)

	return append(changes, diffExtensions(before.extensions, after.extensions)...)
}

func diffTable(before, after Table, byNumber bool) []Change {
	name := after.name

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

	// ビューとマテリアライズドビューは、列を変えるときに消して作り直すことが多く、番号が列の位置でしかなくなる。
	// 名前で追い、作り直したビューの列を名前の変更に取り違えないようにする。
	tracksNumber := byNumber && after.kind == TableKindTable
	changes = append(changes, columnTracker(name, tracksNumber).diff(before.columns, after.columns)...)
	changes = append(changes, named(name, Constraint.Name, nil, changeKinds{
		added: ChangeConstraintAdded, dropped: ChangeConstraintDropped,
	}).diff(before.constraints, after.constraints)...)
	changes = append(changes, named(name, Index.Name, nil, changeKinds{
		added: ChangeIndexAdded, dropped: ChangeIndexDropped,
	}).diff(before.indexes, after.indexes)...)

	return append(changes, named(name, Trigger.Name, Trigger.Definition, changeKinds{
		added: ChangeTriggerAdded, dropped: ChangeTriggerDropped, changed: ChangeTriggerChanged,
	}).diff(before.triggers, after.triggers)...)
}

// tracker は、前後の版で同じものを key で合わせ、変更にするやり方。
type tracker[T any, K comparable] struct {
	key     func(T) K
	dropped func(T) Change
	added   func(T) Change
	// changed は、前と後の両方にあるものの変更を返す。変わっていなければ空。
	changed func(before, after T) []Change
}

// diff は、before にだけあるものを削除に、after にだけあるものを追加に、両方にあるものを changed で変更にする。
// 削除を before の順に、その後に、追加と変更を after の順に並べる。
func (tr tracker[T, K]) diff(before, after []T) []Change {
	beforeByKey := indexBy(before, tr.key)
	afterByKey := indexBy(after, tr.key)

	var changes []Change

	for _, b := range before {
		if _, ok := afterByKey[tr.key(b)]; !ok {
			changes = append(changes, tr.dropped(b))
		}
	}

	for _, a := range after {
		if b, ok := beforeByKey[tr.key(a)]; ok {
			changes = append(changes, tr.changed(b, a)...)
		} else {
			changes = append(changes, tr.added(a))
		}
	}

	return changes
}

// columnTracker は、列を追うやり方を返す。byNumber なら内部の番号で、そうでなければ名前で合わせる。
// 消した列を前の番号の順に、その後に、後の列の番号の順に、追加と変わったところを並べる。
func columnTracker(table TableName, byNumber bool) tracker[Column, string] {
	key := Column.Name
	if byNumber {
		key = func(c Column) string { return strconv.Itoa(c.number) }
	}

	return tracker[Column, string]{
		key:     key,
		dropped: func(b Column) Change { return Change{kind: ChangeColumnDropped, table: table, name: b.name} },
		added:   func(a Column) Change { return Change{kind: ChangeColumnAdded, table: table, name: a.name} },
		changed: func(b, a Column) []Change { return diffColumn(table, b, a) },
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
// definition があれば、同じ名前で definition の違うものを kinds.changed にする。
// 制約と索引は定義を比べない。定義は列の名前を含むので、列の名前を変えただけで変わって見えるため。
func named[T any](table TableName, name, definition func(T) string, kinds changeKinds) tracker[T, string] {
	return tracker[T, string]{
		key:     name,
		dropped: func(b T) Change { return Change{kind: kinds.dropped, table: table, name: name(b)} },
		added:   func(a T) Change { return Change{kind: kinds.added, table: table, name: name(a)} },
		changed: func(b, a T) []Change {
			if definition == nil || definition(b) == definition(a) {
				return nil
			}

			return []Change{
				{kind: kinds.changed, table: table, name: name(a), before: definition(b), after: definition(a)},
			}
		},
	}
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

// diffExtensions は、拡張の追加・削除と版の変更を返す。
func diffExtensions(before, after []Extension) []Change {
	return named(TableName{}, Extension.Name, Extension.Version, changeKinds{
		added: ChangeExtensionAdded, dropped: ChangeExtensionDropped, changed: ChangeExtensionChanged,
	}).diff(before, after)
}

// signature は「<スキーマ>.<名前>(<引数の型>)」を返す。同じ名前で引数の違う関数を見分ける。
func (f Function) signature() string {
	return f.namespace + "." + f.name + "(" + f.arguments + ")"
}

func indexBy[T any, K comparable](items []T, key func(T) K) map[K]T {
	m := make(map[K]T, len(items))
	for _, item := range items {
		m[key(item)] = item
	}

	return m
}
