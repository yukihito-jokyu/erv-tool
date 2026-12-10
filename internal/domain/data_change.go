package domain

import (
	"fmt"
	"slices"
)

// DataChangeKind は、版の文がテーブルの行をどう変えたか。
type DataChangeKind string

const (
	// DataChangeInsert は行を足したこと（INSERT・COPY … FROM）。
	DataChangeInsert DataChangeKind = "insert"
	// DataChangeUpdate は行を変えたこと（UPDATE・MERGE）。
	DataChangeUpdate DataChangeKind = "update"
	// DataChangeDelete は行を消したこと（DELETE・TRUNCATE）。
	DataChangeDelete DataChangeKind = "delete"
	// DataChangeUnknown は、行を変えたかを DB が返さない文（DO・CALL）を流したこと。テーブルも行数も持たない。
	DataChangeUnknown DataChangeKind = "unknown"
)

// MaxDataChangeRows は、1 つの DataChange の行数の上限。画面の JavaScript の数で正確に表せる最大の整数（2^53 - 1）。
const MaxDataChangeRows int64 = 1<<53 - 1

// DataChangeParams は、DataChange の値。
type DataChangeParams struct {
	Kind DataChangeKind
	// Table は、行を変えたテーブル。テーブルが分からなければゼロ値。
	Table TableNameParams
	// Rows は、変えた行の数。行数が分からなければ（TRUNCATE など）0。
	Rows int64
}

// DataChange は、版の文が 1 つのテーブルの行を変えたこと。
type DataChange struct {
	kind  DataChangeKind
	table TableName
	rows  int64
}

// NewDataChange は p を DataChange にする。
// 種類が DataChangeKind のどれでもなければ ErrDataChangeKindInvalid を、行数が 0 から MaxDataChangeRows の外なら
// ErrDataChangeRowsOutOfRange を、DataChangeUnknown にテーブルか行数があれば ErrDataChangeUnknownHasDetail を返す。
// テーブルは、スキーマと名前の両方が空ならゼロ値（分からない）にし、そうでなければスキーマと同じく検証する。
func NewDataChange(p DataChangeParams) (DataChange, error) {
	switch p.Kind {
	case DataChangeInsert, DataChangeUpdate, DataChangeDelete, DataChangeUnknown:
	default:
		return DataChange{}, fmt.Errorf("%w: %q", ErrDataChangeKindInvalid, p.Kind)
	}

	if p.Rows < 0 || p.Rows > MaxDataChangeRows {
		return DataChange{}, fmt.Errorf("%w: %d", ErrDataChangeRowsOutOfRange, p.Rows)
	}

	if p.Kind == DataChangeUnknown && (p.Table != TableNameParams{} || p.Rows != 0) {
		return DataChange{}, ErrDataChangeUnknownHasDetail
	}

	c := DataChange{kind: p.Kind, rows: p.Rows}

	if p.Table != (TableNameParams{}) {
		name, err := newTableName(p.Table.Namespace, p.Table.Name)
		if err != nil {
			return DataChange{}, fmt.Errorf("data change: %w", err)
		}

		c.table = name
	}

	return c, nil
}

// Kind は種類を返す。
func (c DataChange) Kind() DataChangeKind {
	return c.kind
}

// Table は行を変えたテーブルを返す。テーブルが分からなければ ok は偽。
func (c DataChange) Table() (TableName, bool) {
	return c.table, !c.table.isZero()
}

// Rows は変えた行の数を返す。行数が分からなければ ok は偽。
func (c DataChange) Rows() (int64, bool) {
	return c.rows, c.rows > 0
}

// DataSummary は、版のデータの変わり方を 1 つにまとめたもの。版の一覧の「データ投入」「データ更新」に使う。
type DataSummary string

const (
	// DataSummaryNone は、行を変えていないこと。
	DataSummaryNone DataSummary = ""
	// DataSummaryInsert は、行を足しただけのこと（データ投入）。
	DataSummaryInsert DataSummary = "insert"
	// DataSummaryUpdate は、行を変えたか消したこと（データ更新）。足してもいてもこちらにする。
	DataSummaryUpdate DataSummary = "update"
	// DataSummaryUnknown は、行を変えたかを数えられない文（DO・CALL）だけがあること。
	DataSummaryUnknown DataSummary = "unknown"
)

// DataChanges は、1 つの版の DataChange を、種類とテーブルの組ごとに 1 つにまとめたもの。並びは最初に出た順。
type DataChanges struct {
	items []DataChange
}

// NewDataChanges は items を、種類とテーブルの組ごとに行数を足して 1 つにまとめる。
// 組の中に行数の分からないものがあれば、まとめた行数も分からないものにする。
// NewDataChange で作っていないもの（ゼロ値）があれば ErrDataChangeKindInvalid を、
// 足した行数が MaxDataChangeRows を超えれば ErrDataChangeRowsOutOfRange を返す。
func NewDataChanges(items []DataChange) (DataChanges, error) {
	// 組は、行数を 0 にした DataChange で表す。
	merged := make([]DataChange, 0, len(items))
	index := make(map[DataChange]int, len(items))
	unknownRows := make(map[DataChange]bool, len(items))

	for _, c := range items {
		if c.kind == "" {
			return DataChanges{}, fmt.Errorf("%w: zero value", ErrDataChangeKindInvalid)
		}

		k := DataChange{kind: c.kind, table: c.table}

		i, ok := index[k]
		if !ok {
			index[k] = len(merged)
			merged = append(merged, c)
			unknownRows[k] = c.kind != DataChangeUnknown && c.rows == 0

			continue
		}

		if c.kind != DataChangeUnknown && c.rows == 0 {
			unknownRows[k] = true
		}

		if c.rows > MaxDataChangeRows-merged[i].rows {
			return DataChanges{}, fmt.Errorf("%w: total of %s exceeds %d",
				ErrDataChangeRowsOutOfRange, c.kind, MaxDataChangeRows)
		}

		merged[i].rows += c.rows
	}

	for k, i := range index {
		if unknownRows[k] {
			merged[i].rows = 0
		}
	}

	return DataChanges{items: merged}, nil
}

// All は、まとめた DataChange を最初に出た順に返す。
func (c DataChanges) All() []DataChange {
	return slices.Clone(c.items)
}

// Summary は版のデータの変わり方を返す。行を変えたか消したものがあれば DataSummaryUpdate、
// 足したものだけなら DataSummaryInsert、数えられない文だけなら DataSummaryUnknown、何も無ければ DataSummaryNone。
func (c DataChanges) Summary() DataSummary {
	summary := DataSummaryNone

	for _, item := range c.items {
		switch item.kind {
		case DataChangeUpdate, DataChangeDelete:
			return DataSummaryUpdate
		case DataChangeInsert:
			summary = DataSummaryInsert
		case DataChangeUnknown:
			if summary == DataSummaryNone {
				summary = DataSummaryUnknown
			}
		}
	}

	return summary
}
