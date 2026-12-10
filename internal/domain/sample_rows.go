package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// 仮の行の数と長さの上限。
const (
	// MaxSampleTables は、仮の行を入れるテーブルの数の上限。
	MaxSampleTables = 100
	// MaxSampleRows は、テーブル 1 つの仮の行の数の上限。
	MaxSampleRows = 1000
	// MaxSampleCells は、仮の行 1 つの列の数の上限。PostgreSQL のテーブルの列の数の上限と同じ。
	MaxSampleCells = 1600
	// MaxSampleValueBytes は、値 1 つのバイト数の上限。
	MaxSampleValueBytes = 4096
	// MaxSampleNameLength は、テーブル・スキーマ・列の名前の文字数の上限。
	// PostgreSQL は 63 バイト、MySQL は 64 文字までなので、どちらも収まる 64 文字にする。
	MaxSampleNameLength = 64
)

// SampleValue は、仮の行の値 1 つ。NULL か、書いたままの文字列。
// 文字列は DB に型を付けずに渡し、DB が列の型（数・日付など）として読む。
type SampleValue struct {
	text string
	null bool
}

// SampleText は、text を入れる値を返す。
func SampleText(text string) SampleValue {
	return SampleValue{text: text}
}

// SampleNull は、NULL を入れる値を返す。
func SampleNull() SampleValue {
	return SampleValue{null: true}
}

// IsNull は NULL かを返す。
func (v SampleValue) IsNull() bool {
	return v.null
}

// Text は入れる文字列を返す。NULL なら空。
func (v SampleValue) Text() string {
	return v.text
}

// SampleRowsParams は NewSampleRows に渡す値。テーブルは書いた順に入れる。
type SampleRowsParams struct {
	Tables []SampleTableParams
}

// SampleTableParams は、テーブル 1 つの仮の行。
type SampleTableParams struct {
	// Namespace は、テーブルのスキーマ（名前空間）。空なら DB の探す順（search_path）に任せる。
	Namespace string
	Name      string
	// Rows は仮の行。行ごとに、書いた列とその値を並べる。書かない列は DB の既定値になる。
	Rows [][]SampleCellParams
}

// SampleCellParams は、仮の行の列 1 つとその値。
type SampleCellParams struct {
	Column string
	Value  SampleValue
}

// SampleRows は、SQL の動きを見せるために使い捨ての DB に入れる仮の行。
// 外部キーの相手が無い行も、SQL の動き（結合の相手が無い）を見せるために入れてよい。
type SampleRows struct {
	tables []SampleTable
}

// SampleTable は、テーブル 1 つの仮の行。
type SampleTable struct {
	namespace string
	name      string
	rows      []SampleRow
}

// SampleRow は仮の行 1 つ。
type SampleRow struct {
	cells []SampleCell
}

// SampleCell は、仮の行の列 1 つとその値。
type SampleCell struct {
	column string
	value  SampleValue
}

// NewSampleRows は値を検証して SampleRows を作る。誤りには、どのテーブルの何行目（1 から数える）かを付ける。
func NewSampleRows(p SampleRowsParams) (SampleRows, error) {
	if len(p.Tables) > MaxSampleTables {
		return SampleRows{}, ErrSampleTablesTooMany
	}

	tables := make([]SampleTable, 0, len(p.Tables))

	for _, tp := range p.Tables {
		t, err := newSampleTable(tp)
		if err != nil {
			return SampleRows{}, err
		}

		sameTable := func(o SampleTable) bool { return o.namespace == t.namespace && o.name == t.name }
		if slices.ContainsFunc(tables, sameTable) {
			return SampleRows{}, fmt.Errorf("%w: %s", ErrSampleTableDuplicate, t.QualifiedName())
		}

		tables = append(tables, t)
	}

	return SampleRows{tables: tables}, nil
}

func newSampleTable(p SampleTableParams) (SampleTable, error) {
	if p.Namespace != "" {
		if err := validateSampleName(p.Namespace); err != nil {
			return SampleTable{}, fmt.Errorf("%w: schema %q", err, p.Namespace)
		}
	}

	if err := validateSampleName(p.Name); err != nil {
		return SampleTable{}, fmt.Errorf("%w: table %q", err, p.Name)
	}

	t := SampleTable{namespace: p.Namespace, name: p.Name}

	if len(p.Rows) == 0 {
		return SampleTable{}, fmt.Errorf("%w: %s", ErrSampleRowsRequired, t.QualifiedName())
	}

	if len(p.Rows) > MaxSampleRows {
		return SampleTable{}, fmt.Errorf("%w: %s", ErrSampleRowsTooMany, t.QualifiedName())
	}

	t.rows = make([]SampleRow, 0, len(p.Rows))

	for i, cps := range p.Rows {
		row, err := newSampleRow(cps)
		if err != nil {
			return SampleTable{}, fmt.Errorf("%s row %d: %w", t.QualifiedName(), i+1, err)
		}

		t.rows = append(t.rows, row)
	}

	return t, nil
}

func newSampleRow(cps []SampleCellParams) (SampleRow, error) {
	if len(cps) == 0 {
		return SampleRow{}, ErrSampleCellsRequired
	}

	if len(cps) > MaxSampleCells {
		return SampleRow{}, ErrSampleCellsTooMany
	}

	cells := make([]SampleCell, 0, len(cps))

	for _, cp := range cps {
		if err := validateSampleName(cp.Column); err != nil {
			return SampleRow{}, fmt.Errorf("%w: column %q", err, cp.Column)
		}

		if slices.ContainsFunc(cells, func(c SampleCell) bool { return c.column == cp.Column }) {
			return SampleRow{}, fmt.Errorf("%w: %q", ErrSampleColumnDuplicate, cp.Column)
		}

		if err := validateSampleValue(cp.Value); err != nil {
			return SampleRow{}, fmt.Errorf("%w: column %q", err, cp.Column)
		}

		cells = append(cells, SampleCell{column: cp.Column, value: cp.Value})
	}

	return SampleRow{cells: cells}, nil
}

func validateSampleName(name string) error {
	if name == "" {
		return ErrSampleNameRequired
	}

	if !utf8.ValidString(name) || strings.ContainsRune(name, 0) || utf8.RuneCountInString(name) > MaxSampleNameLength {
		return ErrSampleNameInvalid
	}

	return nil
}

func validateSampleValue(v SampleValue) error {
	if len(v.text) > MaxSampleValueBytes {
		return ErrSampleValueTooLong
	}

	// PostgreSQL の文字列は NUL を持てない。
	if !utf8.ValidString(v.text) || strings.ContainsRune(v.text, 0) {
		return ErrSampleValueInvalid
	}

	return nil
}

// Tables は、テーブルを書いた順に返す。
func (r SampleRows) Tables() []SampleTable {
	return slices.Clone(r.tables)
}

// Namespace はスキーマ（名前空間）の名前を返す。書いていなければ空。
func (t SampleTable) Namespace() string {
	return t.namespace
}

// Name はテーブルの名前を返す。
func (t SampleTable) Name() string {
	return t.name
}

// QualifiedName は、スキーマを書いていれば「<スキーマ>.<名前>」を、書いていなければ名前を返す。誤りに出す。
func (t SampleTable) QualifiedName() string {
	if t.namespace == "" {
		return t.name
	}

	return t.namespace + "." + t.name
}

// Rows は仮の行を書いた順に返す。
func (t SampleTable) Rows() []SampleRow {
	return slices.Clone(t.rows)
}

// Cells は、書いた列とその値を書いた順に返す。
func (r SampleRow) Cells() []SampleCell {
	return slices.Clone(r.cells)
}

// Column は列の名前を返す。
func (c SampleCell) Column() string {
	return c.column
}

// Value は値を返す。
func (c SampleCell) Value() SampleValue {
	return c.value
}
