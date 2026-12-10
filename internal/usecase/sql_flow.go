package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// CollectSQLFlowInput は、SQL の動き 1 つの段階ごとの行を集めるのに渡す値。
type CollectSQLFlowInput struct {
	// Database は、SQL の動きの版（Flow.Version）までマイグレーションを流した作業用の DB。
	// 仮の行を入れるので、SQL の動きごとに別の DB を渡す。
	Database domain.DatabaseURL
	Dialect  domain.Dialect
	Flow     domain.SQLFlow
	// Rows は、SQL を流す前に Database に入れる仮の行。
	Rows domain.SampleRows
}

// SQLFlowOutput は、SQL の動き 1 つの段階ごとの行。
type SQLFlowOutput struct {
	Name string
	// Sources は、FROM と JOIN に書いたもの。段階に分けなかったら空。
	Sources []SQLSourceOutput
	// Stages は段階を、SQL が処理する順に並べたもの。
	Stages []SQLStageOutput
	// ResultRowCount は、最後の段階の行の数（SQL の結果の行数）。
	ResultRowCount int
	// Unsplit は、段階に分けず 1 段階で流した理由。分けたら空。
	Unsplit string
}

// SQLSourceOutput は、FROM と JOIN に書いたもの 1 つ。
type SQLSourceOutput struct {
	Relation string
	Alias    string
	Lateral  bool
}

// SQLStageOutput は段階 1 つ。
type SQLStageOutput struct {
	// Kind は read・join・filter・group・having・select・order・whole のどれか。
	Kind string
	// Clause は段階の句を、SQL に書いたとおりに持つ（条件の式・JOIN の句など）。読む段階では空。
	Clause string
	// Joined は、結合の段階で付けた FROM の項目の番号（Sources の順）。ほかの段階では -1。
	Joined int
	// Sets は、段階に出る行の集まり。読む段階は FROM の項目ごと、ほかは 1 つ。
	Sets []SQLRowSetOutput
	// Dropped は、この段階で外れた、前の段階の行。
	Dropped []SQLDroppedRowOutput
}

// SQLRowSetOutput は行の集まり 1 つ。
type SQLRowSetOutput struct {
	// Source は、読む段階で読んだ FROM の項目の番号（Sources の順）。ほかの段階では -1。
	Source  int
	Columns []SQLColumnOutput
	Rows    []SQLRowOutput
}

// SQLColumnOutput は列 1 つ。
type SQLColumnOutput struct {
	// Source は、列を持つ FROM の項目の番号。SELECT の列なら -1。
	Source int
	Name   string
}

// SQLRowOutput は行 1 つ。
type SQLRowOutput struct {
	// Values は列の順の値。nil は NULL。
	Values []*string
	// SourceRows は、FROM の項目ごとの、元になった読む段階の行の番号。無ければ -1。SELECT の列の行では空。
	SourceRows []int
}

// SQLDroppedRowOutput は、外れた行 1 つ。Stage・Set・Row で、前の段階の行を指す。
type SQLDroppedRowOutput struct {
	Stage int
	Set   int
	Row   int
	// Reason は no-partner（結合の相手が無い）・condition・having・outside-limit（件数の外）のどれか。
	Reason string
	// Clause は、外れた理由の句（条件の式・JOIN の句）を、SQL に書いたとおりに持つ。
	Clause string
}

// SQLFlowUsecase は、SQL の動きの SELECT を段階に分けて流し、段階ごとの行と外れた行を集める。
type SQLFlowUsecase struct {
	rows    SampleRowsWriter
	queries SQLQueryRunner
}

// NewSQLFlowUsecase は SQLFlowUsecase を作る。
func NewSQLFlowUsecase(rows SampleRowsWriter, queries SQLQueryRunner) *SQLFlowUsecase {
	return &SQLFlowUsecase{rows: rows, queries: queries}
}

// Collect は、仮の行を入れ、SQL を段階に分けて流し、段階ごとの行を集める。
// 段階の SQL を DB が断ったか、段階の行が元の SQL の結果につながらなければ、分けずに 1 段階にし、理由を Unsplit に書く。
// 元の SQL を DB が断ったときと、接続が切れたなどの誤りは、誤りとして返す。
func (u *SQLFlowUsecase) Collect(ctx context.Context, in CollectSQLFlowInput) (SQLFlowOutput, error) {
	if err := u.rows.Write(ctx, in.Database, in.Rows); err != nil {
		return SQLFlowOutput{}, fmt.Errorf("sql flow %q: write sample rows: %w", in.Flow.Name(), err)
	}

	session, err := u.queries.Connect(ctx, in.Database)
	if err != nil {
		return SQLFlowOutput{}, fmt.Errorf("sql flow %q: %w", in.Flow.Name(), err)
	}

	stages, err := collectStages(ctx, session, in)

	if closeErr := session.Close(context.WithoutCancel(ctx)); closeErr != nil {
		err = errors.Join(err, closeErr)
	}

	if err != nil {
		return SQLFlowOutput{}, fmt.Errorf("sql flow %q: %w", in.Flow.Name(), err)
	}

	return toSQLFlowOutput(in.Flow.Name(), stages), nil
}

func collectStages(ctx context.Context, session SQLQuerySession, in CollectSQLFlowInput) (domain.SQLStages, error) {
	original, err := session.Query(ctx, in.Flow.SQL(), in.Flow.Params())
	if err != nil {
		return domain.SQLStages{}, fmt.Errorf("run sql: %w", err)
	}

	plan := domain.PlanSQLStages(in.Dialect, in.Flow.SQL(), in.Flow.Params())
	if !plan.Split() {
		return domain.WholeSQLStages(in.Flow.SQL(), original, plan.Unsplit()), nil
	}

	results, err := runStages(ctx, session, plan)

	switch {
	case errors.Is(err, domain.ErrSQLQueryRejected):
		return domain.WholeSQLStages(in.Flow.SQL(), original, err), nil
	case err != nil:
		return domain.SQLStages{}, err
	}

	stages, err := domain.CollectSQLStages(plan, original, results)
	if err != nil {
		return domain.WholeSQLStages(in.Flow.SQL(), original, err), nil
	}

	return stages, nil
}

// runStages は、段階の SQL を順に流す。最初に失敗したところで止める。
func runStages(
	ctx context.Context,
	session SQLQuerySession,
	plan domain.SQLStagePlan,
) ([][]domain.SQLQueryResult, error) {
	stages := plan.Stages()
	results := make([][]domain.SQLQueryResult, 0, len(stages))

	for i, stage := range stages {
		queries := stage.Queries()
		got := make([]domain.SQLQueryResult, 0, len(queries))

		for _, q := range queries {
			res, err := session.Query(ctx, q.SQL(), q.Params())
			if err != nil {
				return nil, fmt.Errorf("stage %d (%s): %w", i+1, stage.Kind(), err)
			}

			got = append(got, res)
		}

		results = append(results, got)
	}

	return results, nil
}

func toSQLFlowOutput(name string, stages domain.SQLStages) SQLFlowOutput {
	out := SQLFlowOutput{Name: name, ResultRowCount: stages.ResultRowCount()}
	if reason := stages.Unsplit(); reason != nil {
		out.Unsplit = reason.Error()
	}

	for _, s := range stages.Sources() {
		out.Sources = append(
			out.Sources,
			SQLSourceOutput{Relation: s.Relation(), Alias: s.Alias(), Lateral: s.Lateral()},
		)
	}

	for _, s := range stages.Stages() {
		stage := SQLStageOutput{Kind: string(s.Kind()), Clause: s.Clause(), Joined: s.Joined()}

		for _, set := range s.Sets() {
			stage.Sets = append(stage.Sets, toRowSetOutput(set))
		}

		for _, d := range s.Dropped() {
			stage.Dropped = append(stage.Dropped, SQLDroppedRowOutput{
				Stage: d.Stage(), Set: d.Set(), Row: d.Row(), Reason: string(d.Kind()), Clause: d.Clause(),
			})
		}

		out.Stages = append(out.Stages, stage)
	}

	return out
}

func toRowSetOutput(set domain.SQLRowSet) SQLRowSetOutput {
	out := SQLRowSetOutput{Source: set.Source()}

	for _, c := range set.Columns() {
		out.Columns = append(out.Columns, SQLColumnOutput{Source: c.Source(), Name: c.Name()})
	}

	for _, r := range set.Rows() {
		row := SQLRowOutput{SourceRows: r.SourceRows()}

		for _, v := range r.Values() {
			if v.IsNull() {
				row.Values = append(row.Values, nil)

				continue
			}

			text := v.Text()
			row.Values = append(row.Values, &text)
		}

		out.Rows = append(out.Rows, row)
	}

	return out
}
