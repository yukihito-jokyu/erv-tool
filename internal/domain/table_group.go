package domain

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// テーブルのグループの数と長さの上限。
const (
	MaxTableGroups        = 100
	MaxTableGroupNameLen  = 100
	MaxTableGroupTables   = 1000
	MaxTablePatternLength = 200
)

// UnclassifiedGroupName は、どのグループにも入らないテーブルの帯の名前。設定のグループには使えない。
const UnclassifiedGroupName = "未分類"

// FieldTableGroups は、ER 図「全体」のテーブルのグループの列の項目名。
const FieldTableGroups = "groups"

// テーブルのグループの1つの中の項目名。
const (
	TableGroupKeyName   = "name"
	TableGroupKeyTables = "tables"
)

// FieldTableGroupItem は、groups の i 番目（0 から数える）の項目名を返す。
func FieldTableGroupItem(i int) string {
	return FieldTableGroups + "[" + strconv.Itoa(i) + "]"
}

// FieldTableGroup は、groups の i 番目の key の項目名を返す（groups[0].name など）。
func FieldTableGroup(i int, key string) string {
	return FieldTableGroupItem(i) + "." + key
}

// FieldTableGroupTable は、groups の i 番目の tables の j 番目の項目名を返す。
func FieldTableGroupTable(i, j int) string {
	return FieldTableGroup(i, TableGroupKeyTables) + "[" + strconv.Itoa(j) + "]"
}

// TableGroupParams は、テーブルのグループの1つを作る値。
type TableGroupParams struct {
	Name   string
	Tables []string
}

// TableGroup は、ER 図「全体」で 1 つの帯にまとめるテーブル。tables はテーブルの名前の型で、* は 0 文字以上の何にでも合う。
// 型は、テーブルの名前か「<スキーマ>.<名前>」に合えば、そのテーブルを指す。
type TableGroup struct {
	name     string
	patterns []string
}

// Name は、グループの名前（帯の見出し）を返す。
func (g TableGroup) Name() string {
	return g.name
}

// match は、name に合う最初の型の位置を返す。どれにも合わなければ ok は偽。
func (g TableGroup) match(name TableName) (int, bool) {
	for i, p := range g.patterns {
		if wildcardMatch(p, name.name) || (name.namespace != "" && wildcardMatch(p, name.namespace+"."+name.name)) {
			return i, true
		}
	}

	return 0, false
}

// wildcardMatch は、* だけを特別に読む型 pattern が s の全体に合うかを返す。
func wildcardMatch(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}

	first, last := parts[0], parts[len(parts)-1]
	if !strings.HasPrefix(s, first) || !strings.HasSuffix(s[len(first):], last) {
		return false
	}

	rest := s[len(first) : len(s)-len(last)]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(rest, p)
		if i < 0 {
			return false
		}

		rest = rest[i+len(p):]
	}

	return true
}

// newTableGroups は、テーブルのグループを検証して作る。誤りは項目ごとの *FieldError で全部返す。
func newTableGroups(ps []TableGroupParams) ([]TableGroup, []error) {
	if len(ps) > MaxTableGroups {
		return nil, []error{&FieldError{Field: FieldTableGroups, Err: ErrTableGroupsTooMany}}
	}

	var errs []error

	groups := make([]TableGroup, 0, len(ps))
	names := map[string]bool{}

	for i, p := range ps {
		add := func(field string, err error) {
			errs = append(errs, &FieldError{Field: field, Err: err})
		}
		nameField := FieldTableGroup(i, TableGroupKeyName)

		switch {
		case strings.TrimSpace(p.Name) == "":
			add(nameField, ErrSettingValueRequired)
		case strings.ContainsFunc(p.Name, isInvisible):
			add(nameField, ErrTableGroupNameHasControlChar)
		case utf8.RuneCountInString(p.Name) > MaxTableGroupNameLen:
			add(nameField, ErrTableGroupNameTooLong)
		case p.Name == UnclassifiedGroupName:
			add(nameField, ErrTableGroupNameReserved)
		case names[p.Name]:
			add(nameField, ErrTableGroupNameDuplicate)
		}

		names[p.Name] = true

		switch tablesField := FieldTableGroup(i, TableGroupKeyTables); {
		case len(p.Tables) == 0:
			add(tablesField, ErrSettingValueRequired)
		case len(p.Tables) > MaxTableGroupTables:
			add(tablesField, ErrTableGroupTablesTooMany)
		}

		for j, t := range p.Tables {
			switch {
			case strings.TrimSpace(t) == "":
				add(FieldTableGroupTable(i, j), ErrSettingValueRequired)
			case strings.ContainsFunc(t, isInvisible):
				add(FieldTableGroupTable(i, j), ErrTablePatternHasControlChar)
			case utf8.RuneCountInString(t) > MaxTablePatternLength:
				add(FieldTableGroupTable(i, j), ErrTablePatternTooLong)
			}
		}

		groups = append(groups, TableGroup{name: p.Name, patterns: append([]string(nil), p.Tables...)})
	}

	return groups, errs
}
