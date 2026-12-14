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

func relationOutputs(relations []domain.Relation) []RelationOutput {
	var out []RelationOutput

	for _, r := range relations {
		out = append(out, RelationOutput{
			Table: r.Table().Key(), Columns: r.Columns(),
			ReferencedTable: r.ReferencedTable().Key(), ReferencedColumns: r.ReferencedColumns(),
			State: string(r.State()), Comparison: string(r.Comparison()), Constraint: r.Constraint(),
			Rule: string(r.Rule()), Reason: r.Reason(), Evidence: r.Evidence(), Since: r.Since().String(),
		})
	}

	return out
}
