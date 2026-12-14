package domain

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// テナントの列の型の数と長さの上限。
const (
	MaxTenantColumns       = 100
	MaxColumnPatternLength = 200
)

// FieldTenantColumns は、テナントの列の型の列の項目名。
const FieldTenantColumns = "tenantColumns"

// FieldTenantColumn は、tenantColumns の i 番目（0 から数える）の項目名を返す。
func FieldTenantColumn(i int) string {
	return FieldTenantColumns + "[" + strconv.Itoa(i) + "]"
}

// TenantColumns は、ER 図のヘッダの「テナントの列」で出す・隠すを切り替える列の、名前の型。* は 0 文字以上の何にでも合う。
// 型は列の名前の全体に合えば、どのテーブルのその列も指す。型が無ければ、テナントの列は無い。
type TenantColumns struct {
	patterns []string
}

// newTenantColumns は、テナントの列の型を検証して作る。誤りは項目ごとの *FieldError で全部返す。
func newTenantColumns(patterns []string) (TenantColumns, []error) {
	if len(patterns) > MaxTenantColumns {
		return TenantColumns{}, []error{&FieldError{Field: FieldTenantColumns, Err: ErrTenantColumnsTooMany}}
	}

	var errs []error

	for i, p := range patterns {
		add := func(err error) {
			errs = append(errs, &FieldError{Field: FieldTenantColumn(i), Err: err})
		}

		switch {
		case strings.TrimSpace(p) == "":
			add(ErrSettingValueRequired)
		case strings.ContainsFunc(p, isInvisible):
			add(ErrColumnPatternHasControlChar)
		case utf8.RuneCountInString(p) > MaxColumnPatternLength:
			add(ErrColumnPatternTooLong)
		}
	}

	return TenantColumns{patterns: slices.Clone(patterns)}, errs
}

// Any は、テナントの列の型が 1 つでもあるかを返す。無ければ、画面に「テナントの列」の切り替えを出さない。
func (tc TenantColumns) Any() bool {
	return len(tc.patterns) > 0
}

// Hides は、「テナントの列」を隠したとき、列 c を箱から外すかを返す。名前が型に合い、版で変わっていない列だけを外す。
// 版で足した・変えた・消したテナントの列は、隠しても出したままにし、差分を見落とさないようにする。
func (tc TenantColumns) Hides(c DiagramColumn) bool {
	if c.change != DiagramColumnUnchanged {
		return false
	}

	return slices.ContainsFunc(tc.patterns, func(p string) bool { return wildcardMatch(p, c.column.name) })
}
