package sitefs

import (
	"slices"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// relationRow は、リレーション定義の画面（#31）の関連 1 つ。web/src/relations-data.ts の RelationRow と同じ形。
// 配列は空でも null にしない。
type relationRow struct {
	Key                    string   `json:"key"`
	TableLabel             string   `json:"tableLabel"`
	ColumnLabels           []string `json:"columnLabels"`
	ReferencedTableLabel   string   `json:"referencedTableLabel"`
	ReferencedColumnLabels []string `json:"referencedColumnLabels"`
	// TableSchema・TableName・ReferencedTableSchema・ReferencedTableName は、テーブルの実際のスキーマと名前。テーブル名で
	// 絞るとき、表示の名前と一緒に、実際の名前と「<スキーマ>.<名前>」を探す。
	TableSchema           string   `json:"tableSchema"`
	TableName             string   `json:"tableName"`
	ReferencedTableSchema string   `json:"referencedTableSchema"`
	ReferencedTableName   string   `json:"referencedTableName"`
	State                 string   `json:"state"`
	Comparison            string   `json:"comparison"`
	Grounds               []string `json:"grounds"`
	Since                 string   `json:"since"`
	// Drawn は、最後の版の ER 図「全体」に、同じ鍵の線を描くか。行を押して ER 図で選べるのは描く関連だけ。
	Drawn bool `json:"drawn"`
}

// relationCounts は、web/src/relations-data.ts の RelationCounts と同じ形。
type relationCounts struct {
	All       int `json:"all"`
	Confirmed int `json:"confirmed"`
	Inferred  int `json:"inferred"`
	Excluded  int `json:"excluded"`
}

// relationsPage は、リレーション定義の画面のデータ。最後の版の関連を、usecase の並び（列を足した版の新しい順）のまま出す。
// 関連が無ければ relations を省き、数は 0 で出す。
// 記録は最後の版のスキーマと照らし（#27）、ER 図の index.html も最後の版なので、最後の版にそろえる。
func relationsPage(versions []usecase.VersionOutput) pageData {
	d := pageData{Screen: "relations", Links: siteLinks, RelationCounts: &relationCounts{}}
	if len(versions) == 0 {
		return d
	}

	last := versions[len(versions)-1]
	d.RelationCounts = &relationCounts{
		All: last.RelationCounts.All, Confirmed: last.RelationCounts.Confirmed,
		Inferred: last.RelationCounts.Inferred, Excluded: last.RelationCounts.Excluded,
	}
	drawn := drawnKeys(last)

	for _, r := range last.Relations {
		d.Relations = append(d.Relations, relationRow{
			Key: r.Key, TableLabel: r.TableLabel, ColumnLabels: nonNil(r.ColumnLabels),
			ReferencedTableLabel: r.ReferencedTableLabel, ReferencedColumnLabels: nonNil(r.ReferencedColumnLabels),
			TableName: r.TableName, ReferencedTableName: r.ReferencedTableName,
			State: r.State, Comparison: r.Comparison, Grounds: nonNil(r.Grounds), Since: r.Since,
			Drawn: r.State != "excluded" && drawn[r.Key],
		})
	}

	return d
}

// drawnKeys は、版 v の ER 図「全体」に描く線の鍵を返す。全体は版で消したテーブルと、版で消えた外部キーを描かない。
func drawnKeys(v usecase.VersionOutput) map[string]bool {
	out := map[string]bool{}

	for _, t := range slices.Concat(v.Diagram, v.Unchanged) {
		if t.Status == "dropped" {
			continue
		}

		for _, fk := range t.ForeignKeys {
			if !fk.Dropped {
				out[fk.Key] = true
			}
		}
	}

	return out
}
