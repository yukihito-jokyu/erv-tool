package domain

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 関連の記録の数と長さの上限。
const (
	MaxRelationRecords         = 10000
	MaxRelationRecordNameLen   = 200
	MaxRelationRecordReasonLen = 1000
)

// FieldRelationRecords は、関連の記録ファイルの、関連の記録の列の項目名。
const FieldRelationRecords = "relations"

// 関連の記録 1 つの中の項目名。
const (
	RelationRecordKeySchema           = "schema"
	RelationRecordKeyTable            = "table"
	RelationRecordKeyColumn           = "column"
	RelationRecordKeyReferencedSchema = "referencedSchema"
	RelationRecordKeyReferencedTable  = "referencedTable"
	RelationRecordKeyReferencedColumn = "referencedColumn"
	RelationRecordKeyState            = "state"
	RelationRecordKeyReason           = "reason"
)

// RelationRecordKeys は、関連の記録 1 つの中の項目名を、書く順に並べたもの。
var RelationRecordKeys = []string{
	RelationRecordKeySchema, RelationRecordKeyTable, RelationRecordKeyColumn,
	RelationRecordKeyReferencedSchema, RelationRecordKeyReferencedTable, RelationRecordKeyReferencedColumn,
	RelationRecordKeyState, RelationRecordKeyReason,
}

// FieldRelationRecordItem は、relations の i 番目（0 から数える）の項目名を返す。
func FieldRelationRecordItem(i int) string {
	return FieldRelationRecords + "[" + strconv.Itoa(i) + "]"
}

// FieldRelationRecord は、relations の i 番目の key の項目名を返す（relations[0].table など）。
func FieldRelationRecord(i int, key string) string {
	return FieldRelationRecordItem(i) + "." + key
}

// RelationRecordParams は、関連の記録 1 つを作る値。Schema と ReferencedSchema は省いてよい。
type RelationRecordParams struct {
	Schema           string
	Table            string
	Column           string
	ReferencedSchema string
	ReferencedTable  string
	ReferencedColumn string
	State            string
	Reason           string
}

// recordEnd は、記録の片方の端（スキーマ・テーブル・列）。schema が空なら、どのスキーマのテーブルにも合う。
type recordEnd struct {
	schema string
	table  string
	column string
}

// relationRecord は、記録した関連 1 つ。人か AI がコードを調べて、確認済みか除外と決めたもの。
type relationRecord struct {
	from   recordEnd
	to     recordEnd
	state  RelationState
	reason string
}

// RelationRecords は、対象のリポジトリの関連の記録ファイルに書いた関連。書いた順に並ぶ。
type RelationRecords struct {
	items []relationRecord
}

// NewRelationRecords は、関連の記録を検証して作る。誤りは項目ごとの *FieldError を errors.Join でまとめて、全部返す。
// スキーマと照らす検証（テーブルや列があるか）は Check で行う。
func NewRelationRecords(ps []RelationRecordParams) (RelationRecords, error) {
	if err := checkRelationRecordsCount(len(ps)); err != nil {
		return RelationRecords{}, errors.Join(&FieldError{Field: FieldRelationRecords, Err: err})
	}

	var errs []error

	items := make([]relationRecord, 0, len(ps))

	for i, p := range ps {
		add := func(key string, err error) {
			errs = append(errs, &FieldError{Field: FieldRelationRecord(i, key), Err: err})
		}

		names := []struct {
			key      string
			value    string
			optional bool
		}{
			{RelationRecordKeySchema, p.Schema, true},
			{RelationRecordKeyTable, p.Table, false},
			{RelationRecordKeyColumn, p.Column, false},
			{RelationRecordKeyReferencedSchema, p.ReferencedSchema, true},
			{RelationRecordKeyReferencedTable, p.ReferencedTable, false},
			{RelationRecordKeyReferencedColumn, p.ReferencedColumn, false},
		}

		for _, n := range names {
			switch {
			case n.optional && n.value == "":
			case strings.TrimSpace(n.value) == "":
				add(n.key, ErrSettingValueRequired)
			case strings.ContainsFunc(n.value, isInvisible):
				add(n.key, ErrRelationRecordNameHasControlChar)
			case utf8.RuneCountInString(n.value) > MaxRelationRecordNameLen:
				add(n.key, ErrRelationRecordNameTooLong)
			}
		}

		switch RelationState(p.State) {
		case RelationConfirmed, RelationExcluded:
		case "":
			add(RelationRecordKeyState, ErrSettingValueRequired)
		default:
			add(RelationRecordKeyState, ErrRelationRecordStateInvalid)
		}

		switch {
		case strings.TrimSpace(p.Reason) == "":
			add(RelationRecordKeyReason, ErrSettingValueRequired)
		case strings.ContainsFunc(p.Reason, isInvisible):
			add(RelationRecordKeyReason, ErrRelationRecordReasonHasControlChar)
		case utf8.RuneCountInString(p.Reason) > MaxRelationRecordReasonLen:
			add(RelationRecordKeyReason, ErrRelationRecordReasonTooLong)
		}

		items = append(items, relationRecord{
			from:  recordEnd{schema: p.Schema, table: p.Table, column: p.Column},
			to:    recordEnd{schema: p.ReferencedSchema, table: p.ReferencedTable, column: p.ReferencedColumn},
			state: RelationState(p.State), reason: p.Reason,
		})
	}

	if err := errors.Join(errs...); err != nil {
		return RelationRecords{}, err
	}

	return RelationRecords{items: items}, nil
}

// RelationCounts は、1 つの版の関連の、状態ごとの数。リレーション定義の画面の「すべて・確認済み・推定・除外」。
type RelationCounts struct {
	confirmed int
	inferred  int
	excluded  int
}

// CountRelations は、関連を状態ごとに数える。
func CountRelations(relations []Relation) RelationCounts {
	var c RelationCounts

	for _, r := range relations {
		switch r.state {
		case RelationConfirmed:
			c.confirmed++
		case RelationInferred:
			c.inferred++
		case RelationExcluded:
			c.excluded++
		}
	}

	return c
}

// All は、すべての関連の数（確認済み・推定・除外の合計）を返す。
func (c RelationCounts) All() int {
	return c.confirmed + c.inferred + c.excluded
}

// Confirmed は、確認済みの関連の数を返す。
func (c RelationCounts) Confirmed() int {
	return c.confirmed
}

// Inferred は、推定の関連の数を返す。
func (c RelationCounts) Inferred() int {
	return c.inferred
}

// Excluded は、除外した関連の数を返す。
func (c RelationCounts) Excluded() int {
	return c.excluded
}

// resolvedRecord は、ある版のスキーマのテーブルと列に合わせた記録。
type resolvedRecord struct {
	table     TableName
	column    string
	refTable  TableName
	refColumn string
	state     RelationState
	reason    string
}

func (r resolvedRecord) key() [4]string {
	return [4]string{r.table.Key(), r.column, r.refTable.Key(), r.refColumn}
}

// endError は、記録の端がスキーマのテーブルと列に合わないわけ。key は誤りに付ける項目名（table・column など）。
type endError struct {
	key string
	err error
}

// resolveEnd は、記録の端 e を schema のテーブルに合わせる。名前は大文字と小文字を区別して比べる。
func resolveEnd(schema Schema, e recordEnd, tableKey, columnKey string) (Table, *endError) {
	var hits []Table

	for _, t := range schema.tables {
		if t.name.name == e.table && (e.schema == "" || t.name.namespace == e.schema) {
			hits = append(hits, t)
		}
	}

	switch len(hits) {
	case 0:
		return Table{}, &endError{key: tableKey, err: ErrRelationRecordTableNotFound}
	case 1:
	default:
		return Table{}, &endError{key: tableKey, err: ErrRelationRecordTableAmbiguous}
	}

	if _, ok := hits[0].column(e.column); !ok {
		return Table{}, &endError{key: columnKey, err: ErrRelationRecordColumnNotFound}
	}

	return hits[0], nil
}

// resolve は、記録 r を schema に合わせる。合わなければ、合わない端のわけを返す（両端とも合わなければ両方）。
func (r relationRecord) resolve(schema Schema) (resolvedRecord, []endError) {
	from, fromErr := resolveEnd(schema, r.from, RelationRecordKeyTable, RelationRecordKeyColumn)
	to, toErr := resolveEnd(schema, r.to, RelationRecordKeyReferencedTable, RelationRecordKeyReferencedColumn)

	var errs []endError

	for _, e := range []*endError{fromErr, toErr} {
		if e != nil {
			errs = append(errs, *e)
		}
	}

	if len(errs) > 0 {
		return resolvedRecord{}, errs
	}

	return resolvedRecord{
		table: from.name, column: r.from.column, refTable: to.name, refColumn: r.to.column,
		state: r.state, reason: r.reason,
	}, nil
}

// Check は、記録を schema（最後の版のスキーマ）と照らす。記録は今のコードを調べて書くので、最後の版と照らす。
// 次のものを、項目ごとの *FieldError を errors.Join でまとめて、全部返す。
//   - テーブルか列が無い。スキーマを書かずに、同じ名前のテーブルが 2 つ以上のスキーマにある
//   - 同じ列から同じ先への記録が 2 つ以上ある（スキーマを書いたものと書かないものも、同じテーブルなら同じ）
//   - 外部キーの制約がある関連を除外と記録した。外部キーは DB が保証するので、除外と言えない
func (rs RelationRecords) Check(schema Schema) error {
	var errs []error

	seen := map[[4]string]bool{}

	for i, r := range rs.items {
		resolved, endErrs := r.resolve(schema)
		for _, e := range endErrs {
			errs = append(errs, &FieldError{Field: FieldRelationRecord(i, e.key), Err: e.err})
		}

		if len(endErrs) > 0 {
			continue
		}

		if seen[resolved.key()] {
			errs = append(errs, &FieldError{Field: FieldRelationRecordItem(i), Err: ErrRelationRecordDuplicate})
		}

		seen[resolved.key()] = true

		if r.state == RelationExcluded && hasForeignKey(schema, resolved) {
			errs = append(errs, &FieldError{
				Field: FieldRelationRecord(i, RelationRecordKeyState), Err: ErrRelationRecordExcludedForeignKey,
			})
		}
	}

	return errors.Join(errs...)
}

// hasForeignKey は、schema の記録 r のテーブルに、r と同じ 1 列から同じ先への外部キーがあるかを返す。
func hasForeignKey(schema Schema, r resolvedRecord) bool {
	return slices.ContainsFunc(schema.tables, func(t Table) bool { return t.name == r.table && t.hasForeignKey(r) })
}

// hasForeignKey は、t に、記録 r と同じ 1 列から同じ先への外部キーがあるかを返す。パーティションの子が親から
// 写した外部キーも数える。最後の版の Check と、版ごとの関連（除外の記録を使わない）の両方が、この判定を使う。
func (t Table) hasForeignKey(r resolvedRecord) bool {
	return slices.ContainsFunc(t.constraints, func(c Constraint) bool { return sameAsForeignKey(c, r) })
}

// sameAsForeignKey は、制約 c が、記録 r と同じ 1 列から同じ先への外部キーかを返す。
func sameAsForeignKey(c Constraint, r resolvedRecord) bool {
	return c.kind == ConstraintKindForeignKey && slices.Equal(c.columns, []string{r.column}) &&
		c.referencedTable == r.refTable && slices.Equal(c.referencedColumns, []string{r.refColumn})
}

// pinned は、記録を schema（最後の版のスキーマ）のテーブルと列に合わせる。合わない記録と、重なった記録は落とす。
// 記録は最後の版で照らして決まったテーブルに固定し、前の版でもそのテーブルにだけ付ける。スキーマを省いた記録を版ごとに
// 合わせ直すと、前の版にある別のスキーマの同じ名前のテーブルに付き、記録していない関連を出すため（#12）。
func (rs RelationRecords) pinned(schema Schema) []resolvedRecord {
	out := make([]resolvedRecord, 0, len(rs.items))
	seen := map[[4]string]bool{}

	for _, r := range rs.items {
		resolved, errs := r.resolve(schema)
		if len(errs) > 0 || seen[resolved.key()] {
			continue
		}

		seen[resolved.key()] = true

		out = append(out, resolved)
	}

	return out
}

// recordsByColumn は、pinned で固定した記録 records のうち、両端のテーブルと列が schema にあるもの（後の版でできた
// テーブルの記録などを除く）を、テーブルと列ごとにまとめる。同じ列の中では、確認済み、除外の順、その中では指す先の名前の順に並ぶ。
func recordsByColumn(records []resolvedRecord, schema Schema) map[TableName]map[string][]resolvedRecord {
	tables := make(map[TableName]Table, len(schema.tables))
	for _, t := range schema.tables {
		tables[t.name] = t
	}

	has := func(name TableName, column string) bool {
		t, ok := tables[name]
		if !ok {
			return false
		}

		_, ok = t.column(column)

		return ok
	}

	out := map[TableName]map[string][]resolvedRecord{}

	for _, r := range records {
		if !has(r.table, r.column) || !has(r.refTable, r.refColumn) {
			continue
		}

		if out[r.table] == nil {
			out[r.table] = map[string][]resolvedRecord{}
		}

		out[r.table][r.column] = append(out[r.table][r.column], r)
	}

	for _, columns := range out {
		for _, recs := range columns {
			slices.SortStableFunc(recs, func(a, b resolvedRecord) int {
				return cmp.Or(
					cmp.Compare(stateOrder(a.state), stateOrder(b.state)),
					a.refTable.compare(b.refTable), cmp.Compare(a.refColumn, b.refColumn),
				)
			})
		}
	}

	return out
}

func stateOrder(s RelationState) int {
	if s == RelationConfirmed {
		return 0
	}

	return 1
}

// checkRelationRecordsCount は、記録ファイルの関連の記録の数 n が上限を超えていないかを確かめる。
func checkRelationRecordsCount(n int) error {
	if n > MaxRelationRecords {
		return ErrRelationRecordsTooMany
	}

	return nil
}
