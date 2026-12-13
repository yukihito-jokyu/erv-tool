package domain

// SchemaSummary は、版の一覧の要約に出す、版のスキーマの変わり方。
type SchemaSummary string

const (
	// SchemaSummaryNone は、スキーマを変えていないこと。
	SchemaSummaryNone SchemaSummary = ""
	// SchemaSummaryTablesAdded は、テーブルを足しただけのこと（「+N テーブル」）。列挙型・関数なども一緒に足してよい。
	SchemaSummaryTablesAdded SchemaSummary = "tablesAdded"
	// SchemaSummaryTablesDropped は、テーブルを消しただけのこと（「−N テーブル」）。列挙型・関数なども一緒に消してよい。
	SchemaSummaryTablesDropped SchemaSummary = "tablesDropped"
	// SchemaSummaryIndexes は、テーブルを足しも消しもせず、索引だけを変えたこと（「索引の変更」）。
	SchemaSummaryIndexes SchemaSummary = "indexes"
	// SchemaSummaryTypes は、テーブルを足しも消しもせず、列の型だけを変えたこと（「型変更」）。
	SchemaSummaryTypes SchemaSummary = "types"
	// SchemaSummaryOthers は、列挙型・シーケンス・関数・拡張を変え、テーブルを足しただけでも消しただけでもないこと（「関数などの変更」）。
	SchemaSummaryOthers SchemaSummary = "others"
	// SchemaSummaryTablesChanged は、ほかのどれにも当たらないテーブルの変更（「N テーブル変更」）。
	SchemaSummaryTablesChanged SchemaSummary = "tablesChanged"
)

// VersionSummary は、版の一覧に出す、版の要約。
type VersionSummary struct {
	schema SchemaSummary
	tables int
	data   DataSummary
}

// NewVersionSummary は、版のスキーマの違い diff と、版の文が変えた行 data から、版の要約を決める。
// テーブルは、変更の数ではなく、変わったテーブルの数で数える。同じ名前を消して足したもの（テーブルからビューなど）は、
// 足したテーブルにする（NewDiffDiagram と同じ）。スキーマの変わり方は、次の順で最初に当たるものにする。
//  1. 変更が無い：SchemaSummaryNone
//  2. テーブルを足しただけ：SchemaSummaryTablesAdded
//  3. テーブルを消しただけ：SchemaSummaryTablesDropped
//  4. 列挙型・シーケンス・関数・拡張を変えた：SchemaSummaryOthers
//  5. 足しも消しもせず、変えたテーブルの変更が索引だけ：SchemaSummaryIndexes
//  6. 足しも消しもせず、変えたテーブルの変更が列の型だけ：SchemaSummaryTypes
//  7. ほか：SchemaSummaryTablesChanged
//
// 2 では列挙型・関数なども一緒に足してよく、3 では一緒に消してよい。データの変わり方は、スキーマの変わり方とは別に持つ。
func NewVersionSummary(diff SchemaDiff, data DataChanges) VersionSummary {
	added := map[TableName]bool{}
	dropped := map[TableName]bool{}
	changed := map[TableName]bool{}
	others := otherChanges{}
	onlyIndexes, onlyTypes := true, true

	for _, c := range diff.changes {
		if c.table.isZero() {
			others.record(c.kind)

			continue
		}

		switch c.kind {
		case ChangeTableAdded:
			added[c.table] = true
		case ChangeTableDropped:
			dropped[c.table] = true
		default:
			changed[c.table] = true
			onlyIndexes = onlyIndexes && isIndexChange(c.kind)
			onlyTypes = onlyTypes && c.kind == ChangeColumnTypeChanged
		}
	}

	for name := range added {
		delete(dropped, name)
		delete(changed, name)
	}

	for name := range dropped {
		delete(changed, name)
	}

	tables := len(added) + len(dropped) + len(changed)

	var schema SchemaSummary

	switch {
	case tables == 0 && !others.any():
		schema = SchemaSummaryNone
	case len(added) > 0 && len(dropped) == 0 && len(changed) == 0 && !others.dropped && !others.changed:
		schema = SchemaSummaryTablesAdded
	case len(dropped) > 0 && len(added) == 0 && len(changed) == 0 && !others.added && !others.changed:
		schema = SchemaSummaryTablesDropped
	case others.any():
		schema = SchemaSummaryOthers
	case len(added) == 0 && len(dropped) == 0 && onlyIndexes:
		schema = SchemaSummaryIndexes
	case len(added) == 0 && len(dropped) == 0 && onlyTypes:
		schema = SchemaSummaryTypes
	default:
		schema = SchemaSummaryTablesChanged
	}

	return VersionSummary{schema: schema, tables: tables, data: data.Summary()}
}

// otherChanges は、列挙型・シーケンス・関数・拡張の変更の向き。
type otherChanges struct {
	added, dropped, changed bool
}

func (o *otherChanges) record(kind ChangeKind) {
	switch kind {
	case ChangeEnumAdded, ChangeSequenceAdded, ChangeFunctionAdded, ChangeExtensionAdded:
		o.added = true
	case ChangeEnumDropped, ChangeSequenceDropped, ChangeFunctionDropped, ChangeExtensionDropped:
		o.dropped = true
	default:
		o.changed = true
	}
}

func (o *otherChanges) any() bool {
	return o.added || o.dropped || o.changed
}

func isIndexChange(kind ChangeKind) bool {
	return kind == ChangeIndexAdded || kind == ChangeIndexDropped || kind == ChangeIndexChanged
}

// Schema は、スキーマの変わり方を返す。
func (s VersionSummary) Schema() SchemaSummary {
	return s.schema
}

// Tables は、足した・消した・変えたテーブルの数を返す。
func (s VersionSummary) Tables() int {
	return s.tables
}

// Data は、データの変わり方を返す。
func (s VersionSummary) Data() DataSummary {
	return s.data
}
