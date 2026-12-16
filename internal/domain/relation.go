package domain

import (
	"maps"
	"slices"
	"strings"
	"unicode"
)

// RelationState は、関連の状態。リレーション定義の画面の「状態」。
type RelationState string

const (
	// RelationConfirmed は「確認済み」。外部キーの制約がある関連と、関連の記録で確認済みとした関連。
	RelationConfirmed RelationState = "confirmed"
	// RelationInferred は「推定」。外部キーの制約も記録も無く、列名から推定した関連。
	RelationInferred RelationState = "inferred"
	// RelationExcluded は「除外」。関連の記録で、参照ではないとした関連。ER 図には描かない。
	RelationExcluded RelationState = "excluded"
)

// RelationComparison は、確認済みか除外の関連と、列名からの推定との比較。リレーション定義の画面の「推定との比較」。
type RelationComparison string

const (
	// RelationNotCompared は、比べていないこと（推定だけの関連と、推定していない関連の除外。画面では「―」）。
	RelationNotCompared RelationComparison = ""
	// RelationAgreed は「一致」。確認済みの関連を、列名からの推定が、同じ列から同じ先を指す。
	RelationAgreed RelationComparison = "agreed"
	// RelationMissed は「漏れ」。確認済みの関連の先を、列名からは推定できない。
	RelationMissed RelationComparison = "missed"
	// RelationWrong は「誤り」。除外した関連を、列名から推定していた。
	RelationWrong RelationComparison = "wrong"
)

// InferenceRule は、列名から関連を推定した規則。
//
// 推定するのは、末尾が _id か Id の列（order_id・orderId）だけ。末尾を除いた語（order）を「語幹」と呼ぶ。
// 指す先は、同じスキーマのテーブルで、主キーが 1 列のもの（主キーが無ければ、部分索引でない UNIQUE が 1 列だけのもの）。
// その列と型が同じでなければ推定しない。テーブルの名前は、大文字と小文字と「_」を区別せずに比べる。
// 誤った先を指すよりは推定しないほうを選び、次の形は推定しない。
//   - 語幹に合うテーブルが 2 つ以上ある（category と categories など）
//   - 語幹に _type を付けた列が同じテーブルにある（target_type と target_id）。種類ごとに別のテーブルを指すため
//   - 合うテーブルの主キーか UNIQUE が 1 列に決まらないか、型が違う。短い語幹に移って探し直さない
//   - ビュー、パーティションの子、親から受け継いだ列、別のスキーマのテーブル
type InferenceRule string

const (
	// InferenceTableName は、語幹と同じ名前のテーブル（user_id → user）。
	InferenceTableName InferenceRule = "table_name"
	// InferencePlural は、語幹の複数形の名前のテーブル（order_id → orders、box_id → boxes、category_id → categories）。
	InferencePlural InferenceRule = "plural"
	// InferenceRolePrefix は、語幹の先頭の語を除いた残りの、同じ名前か複数形の名前のテーブル
	// （billing_customer_id → customers、parent_category_id → categories）。長く残る方から試す。
	InferenceRolePrefix InferenceRule = "role_prefix"
	// InferenceParent は、語幹が parent で、parent・parents のテーブルが無いときの、自分のテーブル（parent_id）。
	InferenceParent InferenceRule = "parent"
)

// Relation は、ある版のスキーマの関連 1 つ。外部キーの制約か、列名からの推定。
type Relation struct {
	table             TableName
	columns           []string
	referencedTable   TableName
	referencedColumns []string
	state             RelationState
	comparison        RelationComparison
	constraint        string
	// rule は、推定した規則。推定でなければ空。確認済みでも、推定と一致すればその規則。
	rule InferenceRule
	// matched は、推定でテーブルに合わせた語（role_prefix の customer など）。
	matched string
	// evidence は、関連の記録に書いた根拠。記録が無ければ空。
	evidence string
	since    MigrationVersion
	// requests と recordNotes は、ER 図で選んだときに頼める記録の依頼と、頼めない操作のわけ（#30）。
	requests    []RecordRequest
	recordNotes []string
}

// Table は、指している列のテーブルを返す。
func (r Relation) Table() TableName {
	return r.table
}

// Columns は、指している列を返す。推定では 1 列。
func (r Relation) Columns() []string {
	return slices.Clone(r.columns)
}

// ReferencedTable は、指されている先のテーブルを返す。
func (r Relation) ReferencedTable() TableName {
	return r.referencedTable
}

// ReferencedColumns は、指されている先の列を返す。
func (r Relation) ReferencedColumns() []string {
	return slices.Clone(r.referencedColumns)
}

// State は状態を返す。
func (r Relation) State() RelationState {
	return r.state
}

// Comparison は、推定との比較を返す。推定だけの関連では RelationNotCompared。
func (r Relation) Comparison() RelationComparison {
	return r.comparison
}

// Constraint は、外部キーの制約の名前を返す。推定では空。
func (r Relation) Constraint() string {
	return r.constraint
}

// Evidence は、関連の記録に書いた根拠（「OrderService の取引先の取得」など）を返す。記録の無い関連では空。
func (r Relation) Evidence() string {
	return r.evidence
}

// Rule は、推定した規則を返す。推定できなかった確認済みの関連では空。
func (r Relation) Rule() InferenceRule {
	return r.rule
}

// Since は、列を足した版を返す。列が 2 つ以上なら、最後に足した列の版。
// 名前や型を変えた列は、足した版のまま。消して足し直した列と、名前を変えたテーブル（差分で削除と追加になる）は、足し直した版。
func (r Relation) Since() MigrationVersion {
	return r.since
}

// Reason は、推定の理由（「列名 order_id から orders を指すと推定」）を返す。推定できなかった関連では空。
func (r Relation) Reason() string {
	if r.rule == "" {
		return ""
	}

	column, target := r.columns[0], r.referencedTable.name

	switch r.rule {
	case InferenceParent:
		return "列名 " + column + " から自分のテーブル " + target + " を指すと推定"
	case InferenceRolePrefix:
		return "列名 " + column + " の " + r.matched + " から " + target + " を指すと推定"
	case InferenceTableName, InferencePlural:
	}

	return "列名 " + column + " から " + target + " を指すと推定"
}

// Relations は、版ごとに、その版のスキーマの関連を返す。版の順に並ぶ。diffs は Snapshots.Diffs の結果で、
// 列を足した版を、列の追加・名前の変更・テーブルの追加から追うのに使う。
// records は関連の記録で、最後の版のスキーマで照らして決まったテーブルに固定し、版ごとに、その版のスキーマに両端の
// テーブルと列がある記録だけを使う。
// 1 つの版の中では、テーブルの名前の順、同じテーブルの中では列の順に並ぶ。1 つの列の中では、外部キー（制約の名前の順）、
// 記録だけの関連（確認済み、除外の順）、推定の順に並ぶ。外部キーは最初の列の位置に並ぶ。
//
// 記録と外部キー・推定は、次のように合わせる。
//   - 外部キーと同じ関連を確認済みと記録すれば、外部キーの関連に記録の根拠を付ける
//   - 記録だけの確認済みは、推定が同じ先なら一致、推定できないか別の先なら漏れ。その列の推定の関連は出さない
//   - 記録だけの除外は、推定が同じ先なら誤りで、推定の関連は出さない。推定していなければ比べない（#12）。
//     推定が別の先なら、推定の関連は残す
//   - 外部キー（パーティションの子が親から写したものを含む）と同じ関連の除外は使わない
//     （最後の版では RelationRecords.Check が誤りにする）
//   - 推定の対象でない列（ビュー・パーティションの子・親から受け継いだ列）の記録と外部キーは、推定と比べない（#12）
func (s Snapshots) Relations(diffs []SchemaDiff, records RelationRecords) [][]Relation {
	out := make([][]Relation, 0, len(s.items))

	var (
		since  columnSince
		last   Schema
		pinned []resolvedRecord
	)

	if len(s.items) > 0 {
		last = s.items[len(s.items)-1].schema
		pinned = records.pinned(last)
	}

	for i, snap := range s.items {
		var diff SchemaDiff
		if i < len(diffs) {
			diff = diffs[i]
		}

		since = since.next(snap, diff)
		relations := relationsOf(snap.schema, since, recordsByColumn(pinned, snap.schema))

		for j, r := range relations {
			relations[j].requests, relations[j].recordNotes = recordRequests(r, last, pinned, len(records.items))
		}

		out = append(out, relations)
	}

	return out
}

// NewestRelationsFirst は、relations を、列を足した版（Since）の新しい順に並べ替えた写しを返す。リレーション定義の画面の並び。
// 同じ版の中は relations の並びのまま。版が分からない関連（Since がゼロ値）は最後に並ぶ。
func NewestRelationsFirst(relations []Relation) []Relation {
	out := slices.Clone(relations)
	slices.SortStableFunc(out, func(a, b Relation) int { return b.since.Compare(a.since) })

	return out
}

// columnSince は、テーブルごとの、列の名前から、その列を足した版への対応。
type columnSince map[TableName]map[string]MigrationVersion

// next は、版 snap の列を足した版を返す。diff は前の版との違い。
// 足したテーブル（同じ版で消して作り直したものを含む）の列と足した列は snap の版にし、名前を変えた列は前の名前の版を
// 引き継ぐ。前の版に同じ名前の列があれば引き継ぎ、無ければ snap の版にする。パーティションと継承の子の列は、親から伝わった変更（差分の表示では親にだけ出すもの）
// でも追う。
func (c columnSince) next(snap Snapshot, diff SchemaDiff) columnSince {
	events := newColumnEvents(diff)
	out := columnSince{}

	for _, t := range snap.schema.tables {
		m := make(map[string]MigrationVersion, len(t.columns))
		for _, col := range t.columns {
			m[col.name] = snap.version

			from, ok := events.carried(t.name, col.name)
			if !ok {
				continue
			}

			if v, found := c[t.name][from]; found {
				m[col.name] = v
			}
		}

		out[t.name] = m
	}

	return out
}

// columnEvents は、版の違いのうち、列を足した版に関わるもの。
type columnEvents struct {
	// tables は、足したテーブルと、消して作り直したテーブル。
	tables map[TableName]bool
	// columns は、足した列。テーブルと列の名前の組。
	columns map[[2]string]bool
	// renamedFrom は、名前を変えた列の、後の名前から前の名前への対応。
	renamedFrom map[[2]string]string
}

func newColumnEvents(diff SchemaDiff) columnEvents {
	e := columnEvents{tables: map[TableName]bool{}, columns: map[[2]string]bool{}, renamedFrom: map[[2]string]string{}}

	for _, ch := range diff.changes {
		if ch.kind == ChangeTableAdded {
			e.tables[ch.table] = true
		}
	}

	maps.Copy(e.tables, diff.recreated)

	for _, changes := range diff.columns {
		for _, ch := range changes {
			switch ch.kind {
			case ChangeColumnAdded:
				e.columns[[2]string{ch.table.Key(), ch.name}] = true
			case ChangeColumnRenamed:
				e.renamedFrom[[2]string{ch.table.Key(), ch.name}] = ch.before
			default:
			}
		}
	}

	return e
}

// carried は、テーブル table の列 name が、前の版のどの名前の列を引き継ぐかを返す。版で足したものなら ok が偽。
func (e columnEvents) carried(table TableName, name string) (string, bool) {
	key := [2]string{table.Key(), name}
	if e.tables[table] || e.columns[key] {
		return "", false
	}

	if from, ok := e.renamedFrom[key]; ok {
		return from, true
	}

	return name, true
}

func relationsOf(schema Schema, since columnSince, records map[TableName]map[string][]resolvedRecord) []Relation {
	byKey := map[[2]string][]Table{}

	for _, t := range schema.tables {
		if relatable(t) {
			k := [2]string{t.name.namespace, tableKey(t.name.name)}
			byKey[k] = append(byKey[k], t)
		}
	}

	var out []Relation

	for _, t := range schema.tables {
		if t.kind == TableKindTable || len(records[t.name]) > 0 {
			out = append(out, tableRelations(t, byKey, since, records[t.name])...)
		}
	}

	return out
}

// tableRelations は、テーブル t の列が指す関連を、列の順に返す。records は t の列ごとの記録。
// 外部キーか確認済みの記録のある列と、パーティションの子には、推定の関連を出さない。
func tableRelations(
	t Table, byKey map[[2]string][]Table, since columnSince, records map[string][]resolvedRecord,
) []Relation {
	var (
		out     []Relation
		covered = map[string]bool{}
		fks     []Constraint
	)

	for _, c := range t.constraints {
		if c.kind != ConstraintKindForeignKey || c.inherited {
			continue
		}

		fks = append(fks, c)
		for _, name := range c.columns {
			covered[name] = true
		}
	}

	for _, col := range t.columns {
		inferred, ok := infer(t, col, byKey)
		// 推定の対象でない列（ビュー・パーティションの子・親から受け継いだ列）では、記録と外部キーを推定と比べない（#12）。
		guess := inference{relation: inferred, ok: ok, compared: inferable(t, col)}
		colFKs := slices.DeleteFunc(slices.Clone(fks), func(c Constraint) bool { return c.columns[0] != col.name })
		// 外部キーのある関連の除外は、どの版でも使わない。外部キーは DB が保証するので、除外と言えない。
		// パーティションの子が親から写した外部キーと同じ確認済みの記録も使わない。関連は親の外部キーの行に出ており、
		// 子に記録だけの行を足すと同じ関連を二重に数える（#12）。
		recs := slices.DeleteFunc(slices.Clone(records[col.name]), func(rec resolvedRecord) bool {
			own := slices.ContainsFunc(colFKs, func(c Constraint) bool { return sameAsForeignKey(c, rec) })
			return t.hasForeignKey(rec) && (rec.state == RelationExcluded || !own)
		})
		fkRelations, rest := foreignKeyRelations(t, colFKs, recs, guess, since)
		out = append(out, fkRelations...)
		hidden := covered[col.name]

		for _, rec := range rest {
			r, hides := recorded(rec, guess, since)
			hidden = hidden || hides

			out = append(out, r)
		}

		if ok && !hidden {
			inferred.since = since[t.name][col.name]
			out = append(out, inferred)
		}
	}

	return out
}

// inference は、1 つの列からの推定。ok が偽なら推定できなかった。compared が偽なら、推定の対象でない列で、記録を比べない。
type inference struct {
	relation Relation
	ok       bool
	compared bool
}

// same は、推定が、指す先 table・columns と同じ先を指すかを返す。
func (g inference) same(table TableName, columns []string) bool {
	return g.ok && g.relation.referencedTable == table && slices.Equal(g.relation.referencedColumns, columns)
}

// foreignKeyRelations は、同じ列から始まる外部キー fks の関連と、それらと同じ関連の記録を除いた残りの記録を返す。
// 外部キーと同じ関連の確認済みの記録は、その根拠を、同じ関連の外部キーのすべての関連に付ける。
func foreignKeyRelations(
	t Table, fks []Constraint, recs []resolvedRecord, guess inference, since columnSince,
) ([]Relation, []resolvedRecord) {
	out := make([]Relation, 0, len(fks))

	for _, c := range fks {
		r := confirmed(t, c, guess, since)

		same := func(rec resolvedRecord) bool { return rec.state == RelationConfirmed && sameAsForeignKey(c, rec) }
		if i := slices.IndexFunc(recs, same); i >= 0 {
			r.evidence = recs[i].reason
		}

		out = append(out, r)
	}

	rest := slices.DeleteFunc(slices.Clone(recs), func(rec resolvedRecord) bool {
		return slices.ContainsFunc(fks, func(c Constraint) bool { return sameAsForeignKey(c, rec) })
	})

	return out, rest
}

// recorded は、外部キーの無い記録 rec の関連を返す。guess は、同じ列からの推定。
// hides は、その列の推定の関連を出さないか（確認済みの記録か、推定と同じ先の除外の記録）。
func recorded(rec resolvedRecord, guess inference, since columnSince) (Relation, bool) {
	r := Relation{
		table: rec.table, columns: []string{rec.column}, referencedTable: rec.refTable,
		referencedColumns: []string{rec.refColumn}, state: rec.state, evidence: rec.reason,
		since: since[rec.table][rec.column],
	}

	same := guess.same(rec.refTable, r.referencedColumns)
	if same {
		r.rule, r.matched = guess.relation.rule, guess.relation.matched
	}

	switch rec.state {
	case RelationConfirmed:
		switch {
		case same:
			r.comparison = RelationAgreed
		case guess.compared:
			r.comparison = RelationMissed
		}

		return r, true

	case RelationExcluded:
		if same {
			r.comparison = RelationWrong
		}

		return r, same

	case RelationInferred:
	}

	return r, false
}

// confirmed は、外部キー c の関連を返す。guess は、c の最初の列からの推定。推定の対象でない列なら、推定と比べない。
func confirmed(t Table, c Constraint, guess inference, since columnSince) Relation {
	r := Relation{
		table: t.name, columns: slices.Clone(c.columns), referencedTable: c.referencedTable,
		referencedColumns: slices.Clone(c.referencedColumns), state: RelationConfirmed,
		constraint: c.name,
	}

	switch {
	case len(c.columns) == 1 && guess.same(c.referencedTable, c.referencedColumns):
		r.comparison, r.rule, r.matched = RelationAgreed, guess.relation.rule, guess.relation.matched
	case guess.compared:
		r.comparison = RelationMissed
	}

	for _, name := range c.columns {
		if v := since[t.name][name]; v.Compare(r.since) > 0 {
			r.since = v
		}
	}

	return r
}

// relatable は、t が推定の元か先になるテーブルか。ビューとパーティションの子は、元にも先にもしない。
func relatable(t Table) bool {
	return t.kind == TableKindTable && t.parentKind != ParentKindPartition
}

// inferable は、テーブル t の列 col が推定の対象か。親から受け継いだ列は、親の列で推定するので対象にしない。
// 推定（infer）と、記録・外部キーを推定と比べるかの両方が、この判定を使う。
func inferable(t Table, col Column) bool {
	return relatable(t) && !col.inherited
}

func tableKey(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "_", ""))
}

// infer は、テーブル t の列 col から、列名で関連を推定する。byKey は、スキーマと tableKey の組からテーブルへの対応。
func infer(t Table, col Column, byKey map[[2]string][]Table) (Relation, bool) {
	words := nameWords(col.name)
	if !inferable(t, col) || len(words) < 2 || words[len(words)-1] != "id" ||
		!strings.HasSuffix(strings.ToLower(col.name), "id") {
		return Relation{}, false
	}

	stem := words[:len(words)-1]

	for _, other := range t.columns {
		if slices.Equal(nameWords(other.name), append(slices.Clone(stem), "type")) {
			return Relation{}, false
		}
	}

	for k := range stem {
		rest := stem[k:]

		target, rule, found := matchTable(t.name.namespace, rest, byKey)
		if !found {
			continue
		}

		if target == nil {
			return Relation{}, false
		}

		if k > 0 {
			rule = InferenceRolePrefix
		}

		return refer(t, col, *target, rule, strings.Join(rest, "_"))
	}

	if slices.Equal(stem, []string{"parent"}) {
		return refer(t, col, t, InferenceParent, "parent")
	}

	return Relation{}, false
}

// matchTable は、語 words に合うテーブルを探す。合うものが無ければ found が偽。2 つ以上あれば target が nil。
func matchTable(namespace string, words []string, byKey map[[2]string][]Table) (*Table, InferenceRule, bool) {
	base := strings.Join(words, "")
	forms := []struct {
		key  string
		rule InferenceRule
	}{{base, InferenceTableName}, {base + "s", InferencePlural}, {base + "es", InferencePlural}}

	if singular, ok := strings.CutSuffix(base, "y"); ok {
		forms = append(forms, struct {
			key  string
			rule InferenceRule
		}{singular + "ies", InferencePlural})
	}

	var (
		hits []Table
		rule InferenceRule
	)

	for _, f := range forms {
		for _, t := range byKey[[2]string{namespace, f.key}] {
			hits = append(hits, t)
			rule = f.rule
		}
	}

	switch len(hits) {
	case 0:
		return nil, "", false
	case 1:
		return &hits[0], rule, true
	default:
		return nil, "", true
	}
}

// refer は、t の列 col が target を指す推定の関連を返す。target の主キーか UNIQUE が 1 列に決まらないか、
// 型が違うか、col 自身を指すなら、推定しない。
func refer(t Table, col Column, target Table, rule InferenceRule, matched string) (Relation, bool) {
	key, ok := singleKey(target)
	if !ok || key.dataType != col.dataType || (target.name == t.name && key.name == col.name) {
		return Relation{}, false
	}

	return Relation{
		table: t.name, columns: []string{col.name}, referencedTable: target.name,
		referencedColumns: []string{key.name}, state: RelationInferred, rule: rule, matched: matched,
	}, true
}

// singleKey は、t の主キーが 1 列ならその列を返す。主キーが無ければ、部分索引でない UNIQUE（制約か索引）が 1 列だけのとき、
// その列を返す。
func singleKey(t Table) (Column, bool) {
	var unique []string

	for _, c := range t.constraints {
		switch {
		case c.kind == ConstraintKindPrimaryKey:
			if len(c.columns) != 1 {
				return Column{}, false
			}

			return t.column(c.columns[0])

		case c.kind == ConstraintKindUnique && len(c.columns) == 1:
			unique = append(unique, c.columns[0])
		default:
		}
	}

	for _, ix := range t.indexes {
		if ix.unique && !ix.partial && len(ix.keys) == 1 && ix.keys[0].column != "" {
			unique = append(unique, ix.keys[0].column)
		}
	}

	slices.Sort(unique)

	unique = slices.Compact(unique)

	if len(unique) != 1 {
		return Column{}, false
	}

	return t.column(unique[0])
}

// nameWords は、列の名前を、「_」と、小文字か数字から大文字への境目で語に分け、小文字にする（billingCustomerId →
// billing, customer, id）。
func nameWords(name string) []string {
	var (
		words []string
		cur   []rune
		prev  rune
	)

	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = nil
		}
	}

	for _, r := range name {
		switch {
		case r == '_':
			flush()
		case unicode.IsUpper(r) && (unicode.IsLower(prev) || unicode.IsDigit(prev)):
			flush()

			cur = append(cur, r)

		default:
			cur = append(cur, r)
		}

		prev = r
	}

	flush()

	return words
}
