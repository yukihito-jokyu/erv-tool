package usecase

import (
	"strconv"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// RelationOutput は、版のスキーマの関連 1 つ。外部キーの制約か、列名からの推定。
type RelationOutput struct {
	// Key は、関連を見分ける鍵。ER 図に描く同じ関連の線（ForeignKeyOutput.Key）と同じ値になる。
	Key string
	// Table は、指している列のテーブルの DiagramTableOutput.ID。
	Table   string
	Columns []string
	// ReferencedTable は、指されている先のテーブルの DiagramTableOutput.ID。
	ReferencedTable   string
	ReferencedColumns []string
	// TableLabel・ReferencedTableLabel は、画面に出すテーブルの名前（DiagramTableOutput.Label と同じ決まり）。
	// ColumnLabels・ReferencedColumnLabels は、画面に出す列の名前（domain.Dialect.DisplayNameInList）。
	TableLabel             string
	ColumnLabels           []string
	ReferencedTableLabel   string
	ReferencedColumnLabels []string
	// TableSchema・TableName・ReferencedTableSchema・ReferencedTableName は、テーブルの実際のスキーマと名前。スキーマの無い
	// DB（MySQL）ではスキーマが空。
	TableSchema           string
	TableName             string
	ReferencedTableSchema string
	ReferencedTableName   string
	// State は "confirmed"（確認済み。外部キーの制約か、記録で確認済みとした）・"inferred"（推定）・
	// "excluded"（除外。記録で参照ではないとした）のどれか。
	State string
	// Comparison は、確認済みか除外の関連と列名からの推定との比較。"agreed"（一致）・"missed"（漏れ）・
	// "wrong"（誤り。除外した関連を推定していた）のどれかで、推定と、推定していない関連の除外では空。
	Comparison string
	// Constraint は、外部キーの制約の名前。推定では空。
	Constraint string
	// Rule は、推定した規則（"table_name"・"plural"・"role_prefix"・"parent"）。推定できなかった確認済みの関連では空。
	Rule string
	// Reason は、推定の理由（「列名 order_id から orders を指すと推定」）。Rule が空なら空。
	Reason string
	// Evidence は、関連の記録に書いた根拠。記録の無い関連では空。
	Evidence string
	// Grounds は、確かめた根拠（domain.RelationDetail.Grounds）。外部キーの制約と、記録の根拠の順。無ければ nil（推定）。
	Grounds []string
	// Since は、列を足した版。
	Since string
}

// RelationCountsOutput は、1 つの版の関連の、状態ごとの数。All は Confirmed・Inferred・Excluded の合計。
type RelationCountsOutput struct {
	All       int
	Confirmed int
	Inferred  int
	Excluded  int
}

func relationCountsOutput(relations []domain.Relation) RelationCountsOutput {
	c := domain.CountRelations(relations)

	return RelationCountsOutput{All: c.All(), Confirmed: c.Confirmed(), Inferred: c.Inferred(), Excluded: c.Excluded()}
}

// relationOutputs は、relations を列を足した版の新しい順（domain.NewestRelationsFirst）に並べて返す。
func relationOutputs(relations []domain.Relation, dialect domain.Dialect) []RelationOutput {
	var out []RelationOutput

	for _, r := range domain.NewestRelationsFirst(relations) {
		o := RelationOutput{
			Key:   relationKey(r.Table(), r.Constraint(), r.Columns(), r.ReferencedTable(), r.ReferencedColumns()),
			Table: r.Table().Key(), Columns: r.Columns(),
			ReferencedTable: r.ReferencedTable().Key(), ReferencedColumns: r.ReferencedColumns(),
			TableLabel: r.Table().Label(dialect), ColumnLabels: displayNames(dialect, r.Columns()),
			ReferencedTableLabel:   r.ReferencedTable().Label(dialect),
			ReferencedColumnLabels: displayNames(dialect, r.ReferencedColumns()),
			TableSchema:            r.Table().Namespace(), TableName: r.Table().Name(),
			ReferencedTableSchema: r.ReferencedTable().Namespace(), ReferencedTableName: r.ReferencedTable().Name(),
			State: string(r.State()), Comparison: string(r.Comparison()), Constraint: r.Constraint(),
			Rule: string(r.Rule()), Reason: r.Reason(), Evidence: r.Evidence(), Since: r.Since().String(),
		}
		if grounds := r.Detail().Grounds(); len(grounds) > 0 {
			o.Grounds = grounds
		}

		out = append(out, o)
	}

	return out
}

// relationKey は、関連の鍵を返す。外部キーの制約の関連は、テーブルと制約の名前で見分ける（同じ列の組に制約が 2 つあっても
// 分かれる）。制約の無い関連（記録と推定）は、両端のテーブルと列で見分ける。名前は引用符で囲むので、別の関連と同じ鍵にならない。
func relationKey(
	table domain.TableName,
	constraint string,
	columns []string,
	referenced domain.TableName,
	referencedColumns []string,
) string {
	if constraint != "" {
		return table.Key() + " " + strconv.Quote(constraint)
	}

	return table.Key() + " " + quoteAll(columns) + " " + referenced.Key() + " " + quoteAll(referencedColumns)
}

func quoteAll(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		quoted = append(quoted, strconv.Quote(n))
	}

	return "(" + strings.Join(quoted, ",") + ")"
}
