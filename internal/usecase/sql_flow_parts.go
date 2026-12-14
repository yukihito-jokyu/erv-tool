package usecase

import (
	"context"
	"fmt"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// SQLFlowPartOutput は、本体の前に段階に分けた部分 1 つ（CTE か、UNION・INTERSECT・EXCEPT の腕）。
type SQLFlowPartOutput struct {
	// Kind は cte か arm。Name は CTE の名前（SQL に書いたとおり）で、腕では空。
	Kind string
	Name string
	// FirstLine・LastLine は、部分が SQL の何行目から何行目にあるか（1 から）。
	FirstLine int
	LastLine  int
	// Sources・Stages は、部分を 1 つの SELECT として分けた FROM の項目と段階。Parts は、部分の中の部分。
	Sources []SQLSourceOutput
	Stages  []SQLStageOutput
	Parts   []SQLFlowPartOutput
}

// unjoinedError は、段階の行が元の SQL の結果につながらないこと（分け方の誤り）。SQL の動きは 1 段階にする。
type unjoinedError struct {
	err error
}

func (e unjoinedError) Error() string {
	return e.err.Error()
}

func (e unjoinedError) Unwrap() error {
	return e.err
}

// collectPlan は、plan の部分を、それぞれ単独で流した結果と段階の SQL で集めてから、plan の段階の SQL を流して集める。
// original は plan を単独で流した結果。
func collectPlan(
	ctx context.Context, session SQLQuerySession, plan domain.SQLStagePlan, original domain.SQLQueryResult,
) (domain.SQLStages, error) {
	planParts := plan.Parts()
	parts := make([]domain.SQLStages, 0, len(planParts))

	for k, p := range planParts {
		q := p.Query()

		alone, err := session.Query(ctx, q.SQL(), q.Params())
		if err != nil {
			return domain.SQLStages{}, fmt.Errorf("part %d: %w", k+1, err)
		}

		st, err := collectPlan(ctx, session, p.Plan(), alone)
		if err != nil {
			return domain.SQLStages{}, fmt.Errorf("part %d: %w", k+1, err)
		}

		parts = append(parts, st)
	}

	results, err := runStages(ctx, session, plan)
	if err != nil {
		return domain.SQLStages{}, err
	}

	stages, err := domain.CollectSQLStageParts(plan, original, results, parts)
	if err != nil {
		return domain.SQLStages{}, unjoinedError{err: err}
	}

	return stages, nil
}

func partOutputs(parts []domain.SQLStagePart) []SQLFlowPartOutput {
	out := make([]SQLFlowPartOutput, 0, len(parts))

	for _, p := range parts {
		o := SQLFlowPartOutput{
			Kind: string(p.Kind()), Name: p.Name(), FirstLine: p.Lines().First(), LastLine: p.Lines().Last(),
			Parts: partOutputs(p.Stages().Parts()),
		}
		o.Sources, o.Stages = stagesOutput(p.Stages())
		out = append(out, o)
	}

	if len(out) == 0 {
		return nil
	}

	return out
}
