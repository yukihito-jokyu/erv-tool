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
	// Version は、テーブルの形を取るマイグレーションの版。
	Version string
	// SQL は、設定に書いた SQL。Params は $1 から順の値で、nil は NULL。
	SQL    string
	Params []*string
	// ParamMarker は、SQL のパラメータの書き方。$ なら Params は $1 から順の値、? なら SQL に出てくる ? の順の値。
	ParamMarker string
	// Sources は、FROM と JOIN に書いたもの。段階に分けなかったら空。
	Sources []SQLSourceOutput
	// Stages は段階を、SQL が処理する順に並べたもの。
	Stages []SQLStageOutput
	// ResultRowCount は、最後の段階の行の数（SQL の結果の行数）。UPDATE・DELETE を段階に分けたものでは、
	// 書き換えた・消した行の数。分けなかった UPDATE・DELETE と、行を返さない文（RETURNING の無い INSERT・MERGE など）と、
	// SQL を流していないものでは nil。
	ResultRowCount *int
	// Unsplit は、段階に分けず 1 段階で流した理由。分けたら空。
	Unsplit string
	// Parts は、Stages の前に段階に分けた CTE と、UNION・INTERSECT・EXCEPT の腕。無ければ空。
	Parts []SQLFlowPartOutput
}

// SQLSourceOutput は、FROM と JOIN に書いたもの 1 つ。
type SQLSourceOutput struct {
	Relation string
	Alias    string
	Lateral  bool
	// Columns は、SQL が別名を付けて使う列の名前。SQL に出てくる順に並ぶ。
	Columns []string
}

// SQLStageOutput は段階 1 つ。
type SQLStageOutput struct {
	// Kind は read・join・filter・group・having・select・order・combine・update・delete・whole のどれか。
	Kind string
	// Clause は段階の句を、SQL に書いたとおりに持つ（条件の式・JOIN の句など）。読む段階では空。
	Clause string
	// Joined は、結合の段階で付けた FROM の項目の番号（Sources の順）。ほかの段階では -1。
	Joined int
	// Sets は、段階に出る行の集まり。読む段階は FROM の項目ごと、ほかは 1 つ。
	Sets []SQLRowSetOutput
	// Dropped は、この段階で外れた、前の段階の行。
	Dropped []SQLDroppedRowOutput
	// FirstLine・LastLine は、段階の句が SQL の何行目から何行目にあるか（1 から）。
	FirstLine int
	LastLine  int
	// Uses は、条件の段階で、条件が別名を付けて使う FROM の項目の番号。分からなければ空。
	Uses []int
	// Columns は、結合と条件の段階で、句が別名を付けて使う列。分からなければ空。
	Columns []SQLColumnOutput
	// Order は、並べて絞る段階の並べ方と件数。ほかの段階と、読めなかったときは nil。
	Order *SQLOrderOutput
	// Cards は、画面でこの段階に出すテーブルのカード。行は SQLCardRowLimit までにする。
	Cards []SQLCardOutput
}

// SQLOrderOutput は、ORDER BY の並べ方と、LIMIT・OFFSET の値（SQL に書いたとおり。無ければ空）。
type SQLOrderOutput struct {
	Keys   []SQLOrderKeyOutput
	Limit  string
	Offset string
}

// SQLOrderKeyOutput は、ORDER BY の並べ方 1 つ。
type SQLOrderKeyOutput struct {
	Expr string
	Desc bool
}

// SQLCardRowLimit は、画面のカード 1 つに出す行の数の上限。カンマ区切りの結合では行の数が掛け算で増えるため。
const SQLCardRowLimit = 100

// SQLCardOutput は、画面のテーブルのカード 1 つ。
type SQLCardOutput struct {
	// Kind は read（FROM の項目を読んだ行）・part（腕の結果）・middle（途中の段階の行）・result（結果）のどれか。
	Kind string
	// Source は、read のカードで読んだ FROM の項目の番号、part のカードで腕の部分の番号（Parts の順）。ほかでは -1。
	Source  int
	Columns []SQLColumnOutput
	Rows    []SQLCardRowOutput
	// Total は、上限で切る前の行の数。
	Total int
}

// SQLCardRowOutput は、カードの行 1 つ。
type SQLCardRowOutput struct {
	// Values は列の順の値。nil は NULL。
	Values []*string
	// State は plain・matched（条件に合う）・made（途中でできた）・excluded（対象外）・dropped（外れた）・
	// updated（書き換えた）・deleted（消した）のどれか。
	State string
	// Drop・Clause は、外れた行の理由の種類と句。外れていなければ空。
	Drop   string
	Clause string
	// Before は、書き換えた行の、書き換える前の値（列の順。nil は NULL）。Changed は、値が変わった列の番号。
	// 書き換えた行のほかでは空。
	Before  []*string
	Changed []int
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
	return collectSQLFlow(ctx, u.rows, u.queries, in)
}

// collectSQLFlow は、SQLFlowUsecase.Collect の中身。erv build も、版の DB ごとにこれを呼ぶ。
func collectSQLFlow(
	ctx context.Context, rows SampleRowsWriter, queries SQLQueryRunner, in CollectSQLFlowInput,
) (SQLFlowOutput, error) {
	if err := rows.Write(ctx, in.Database, in.Rows); err != nil {
		return SQLFlowOutput{}, fmt.Errorf("sql flow %q: write sample rows: %w", in.Flow.Name(), err)
	}

	session, err := queries.Connect(ctx, in.Database)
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

	return toSQLFlowOutput(in.Flow, in.Dialect, stages), nil
}

func collectStages(ctx context.Context, session SQLQuerySession, in CollectSQLFlowInput) (domain.SQLStages, error) {
	original, err := session.Query(ctx, in.Flow.SQL(), in.Flow.Params())
	if err != nil {
		return domain.SQLStages{}, fmt.Errorf("run sql: %w", err)
	}

	plan := domain.PlanSQLStages(in.Dialect, session.SQLMode, in.Flow.SQL(), in.Flow.Params())
	if !plan.Split() {
		return domain.WholeSQLStages(in.Flow.SQL(), original, plan.Unsplit()), nil
	}

	stages, err := collectPlan(ctx, session, plan, original)

	var unjoined unjoinedError

	switch {
	case errors.Is(err, domain.ErrSQLQueryRejected):
		return domain.WholeSQLStages(in.Flow.SQL(), original, err), nil
	case errors.As(err, &unjoined):
		return domain.WholeSQLStages(in.Flow.SQL(), original, unjoined.err), nil
	case err != nil:
		return domain.SQLStages{}, err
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
			if q.Then() != "" {
				res, then, err := session.QueryThen(ctx, q.SQL(), q.Params(), q.Then())
				if err != nil {
					return nil, fmt.Errorf("stage %d (%s): %w", i+1, stage.Kind(), err)
				}

				got = append(got, res, then)

				continue
			}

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

// flowOutput は、段階を集める前の SQL の動き（名前・版・SQL・パラメータ）を返す。
func flowOutput(flow domain.SQLFlow, dialect domain.Dialect) SQLFlowOutput {
	out := SQLFlowOutput{
		Name: flow.Name(), Version: flow.Version().String(), SQL: flow.SQL(), ParamMarker: dialect.ParamMarker(),
	}

	for _, p := range flow.Params() {
		out.Params = append(out.Params, nullable(p.IsNull(), p.Text()))
	}

	return out
}

func nullable(null bool, text string) *string {
	if null {
		return nil
	}

	return &text
}

func toSQLFlowOutput(flow domain.SQLFlow, dialect domain.Dialect, stages domain.SQLStages) SQLFlowOutput {
	out := flowOutput(flow, dialect)

	if n, ok := stages.ResultRowCount(); ok {
		out.ResultRowCount = &n
	}

	if reason := stages.Unsplit(); reason != nil {
		out.Unsplit = reason.Error()
	}

	out.Sources, out.Stages = stagesOutput(stages)
	out.Parts = partOutputs(stages.Parts())

	return out
}

// stagesOutput は、SELECT 1 つ（本体か部分）の FROM の項目と段階を出力の形にする。
func stagesOutput(stages domain.SQLStages) ([]SQLSourceOutput, []SQLStageOutput) {
	var (
		sources []SQLSourceOutput
		out     []SQLStageOutput
	)

	for _, s := range stages.Sources() {
		sources = append(
			sources,
			SQLSourceOutput{Relation: s.Relation(), Alias: s.Alias(), Lateral: s.Lateral(), Columns: s.Columns()},
		)
	}

	for i, s := range stages.Stages() {
		stage := SQLStageOutput{
			Kind: string(s.Kind()), Clause: s.Clause(), Joined: s.Joined(),
			FirstLine: s.Lines().First(), LastLine: s.Lines().Last(), Uses: s.Uses(),
			Order: orderOutput(s), Cards: cardOutputs(stages.Cards(i, SQLCardRowLimit)),
			Columns: columnOutputs(s.Columns()),
		}

		for _, set := range s.Sets() {
			stage.Sets = append(stage.Sets, toRowSetOutput(set))
		}

		for _, d := range s.Dropped() {
			stage.Dropped = append(stage.Dropped, SQLDroppedRowOutput{
				Stage: d.Stage(), Set: d.Set(), Row: d.Row(), Reason: string(d.Kind()), Clause: d.Clause(),
			})
		}

		out = append(out, stage)
	}

	return sources, out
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

func orderOutput(s domain.SQLStage) *SQLOrderOutput {
	o, ok := s.Order()
	if !ok {
		return nil
	}

	out := &SQLOrderOutput{Limit: o.Limit(), Offset: o.Offset()}
	for _, k := range o.Keys() {
		out.Keys = append(out.Keys, SQLOrderKeyOutput{Expr: k.Expr(), Desc: k.Desc()})
	}

	return out
}

func cardOutputs(cards []domain.SQLCard) []SQLCardOutput {
	out := make([]SQLCardOutput, 0, len(cards))

	for _, c := range cards {
		card := SQLCardOutput{Kind: string(c.Kind()), Source: c.Source(), Total: c.Total()}

		card.Columns = columnOutputs(c.Columns())

		for _, r := range c.Rows() {
			row := SQLCardRowOutput{
				State: string(r.State()), Drop: string(r.Drop()), Clause: r.Clause(), Changed: r.Changed(),
			}
			for _, v := range r.Values() {
				row.Values = append(row.Values, nullable(v.IsNull(), v.Text()))
			}

			for _, v := range r.Before() {
				row.Before = append(row.Before, nullable(v.IsNull(), v.Text()))
			}

			card.Rows = append(card.Rows, row)
		}

		out = append(out, card)
	}

	return out
}

func columnOutputs(columns []domain.SQLColumn) []SQLColumnOutput {
	var out []SQLColumnOutput
	for _, c := range columns {
		out = append(out, SQLColumnOutput{Source: c.Source(), Name: c.Name()})
	}

	return out
}
