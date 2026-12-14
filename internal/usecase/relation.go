package usecase

import "github.com/yukihito-jokyu/erv-tool/internal/domain"

// RelationOutput は、版のスキーマの関連 1 つ。外部キーの制約か、列名からの推定。
type RelationOutput struct {
	// Table は、指している列のテーブルの DiagramTableOutput.ID。
	Table   string
	Columns []string
	// ReferencedTable は、指されている先のテーブルの DiagramTableOutput.ID。
	ReferencedTable   string
	ReferencedColumns []string
	// State は "confirmed"（確認済み。外部キーの制約がある）か "inferred"（推定）。
	State string
	// Comparison は、確認済みの関連と列名からの推定との比較。"agreed"（一致）か "missed"（漏れ）で、推定では空。
	Comparison string
	// Constraint は、外部キーの制約の名前。推定では空。
	Constraint string
	// Rule は、推定した規則（"table_name"・"plural"・"role_prefix"・"parent"）。推定できなかった確認済みの関連では空。
	Rule string
	// Reason は、推定の理由（「列名 order_id から orders を指すと推定」）。Rule が空なら空。
	Reason string
	// Since は、列を足した版。
	Since string
}

// relationOutputs は、版の関連を結果の形にする。無ければ nil を返す。
func relationOutputs(relations []domain.Relation) []RelationOutput {
	var out []RelationOutput

	for _, r := range relations {
		out = append(out, RelationOutput{
			Table: r.Table().Key(), Columns: r.Columns(),
			ReferencedTable: r.ReferencedTable().Key(), ReferencedColumns: r.ReferencedColumns(),
			State: string(r.State()), Comparison: string(r.Comparison()), Constraint: r.Constraint(),
			Rule: string(r.Rule()), Reason: r.Reason(), Since: r.Since().String(),
		})
	}

	return out
}
