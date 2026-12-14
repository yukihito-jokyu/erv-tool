package settingfile

import (
	"go.yaml.in/yaml/v3"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

var tableGroupKeys = []string{domain.TableGroupKeyName, domain.TableGroupKeyTables}

// walkTableGroups は、ER 図「全体」のテーブルのグループの列を読む。項目が無いか null なら、グループは無い。
func (w *walker) walkTableGroups(k, v *yaml.Node) {
	w.walkMappingList(tableGroupList, k, v, func(n int) {
		w.tableGroups = make([]domain.TableGroupParams, n)
	}, w.walkTableGroup)
}

var tableGroupList = mappingList{
	field: domain.FieldTableGroups,
	keys:  tableGroupKeys,
	item:  domain.FieldTableGroupItem,
	key:   domain.FieldTableGroup,
}

func (w *walker) walkTableGroup(i int, item *yaml.Node) {
	nameField := domain.FieldTableGroup(i, domain.TableGroupKeyName)
	tables := leaf{
		key:   domain.TableGroupKeyTables,
		field: domain.FieldTableGroup(i, domain.TableGroupKeyTables),
		item:  func(j int) string { return domain.FieldTableGroupTable(i, j) },
	}
	written := map[string]bool{}

	w.eachPair(item, domain.FieldTableGroupItem(i), func(key string, k, v *yaml.Node) bool {
		switch key {
		case domain.TableGroupKeyName:
			w.walkLeafNullAtKey(nameField, k, v)
		case domain.TableGroupKeyTables:
			w.walkListLeafNullAtKey(tables, k, v)
		default:
			return false
		}

		written[key] = true

		return true
	})

	w.skipMergedKeys(tableGroupList, i, item, written)

	w.tableGroups[i] = domain.TableGroupParams{Name: w.values[nameField], Tables: w.lists[tables.field]}
}
