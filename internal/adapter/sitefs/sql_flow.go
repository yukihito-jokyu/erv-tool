package sitefs

import "github.com/yukihito-jokyu/erv-tool/internal/usecase"

// sqlFlow は、SQL の動きの画面の SQL 1 つ。web/src/sql-flow-data.ts の SqlFlow と同じ形。
type sqlFlow struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// ERHref は、Version の ER 図のファイル。その版の ER 図を書き出していなければ省く。
	ERHref string    `json:"erHref,omitempty"`
	SQL    string    `json:"sql"`
	Params []*string `json:"params"`
	// ParamMarker は、パラメータの書き方（$ か ?）。
	ParamMarker string `json:"paramMarker"`
	// Unsplit は、段階に分けなかった理由。分けたら省く。
	Unsplit string `json:"unsplit,omitempty"`
	// ResultRowCount は結果の行数。行数を言い切れなければ null。
	ResultRowCount *int           `json:"resultRowCount"`
	Sources        []sqlSource    `json:"sources"`
	Stages         []sqlFlowStage `json:"stages"`
	// Parts は、Stages の前に段階に分けた CTE と腕。無ければ省く。
	Parts []sqlFlowPart `json:"parts,omitempty"`
}

// sqlFlowPart は、本体の前に段階に分けた部分 1 つ。web/src/sql-flow-data.ts の SqlPart と同じ形。
type sqlFlowPart struct {
	Kind      string         `json:"kind"`
	Name      string         `json:"name"`
	FirstLine int            `json:"firstLine"`
	LastLine  int            `json:"lastLine"`
	Sources   []sqlSource    `json:"sources"`
	Stages    []sqlFlowStage `json:"stages"`
	Parts     []sqlFlowPart  `json:"parts,omitempty"`
}

type sqlSource struct {
	Relation string `json:"relation"`
	Alias    string `json:"alias"`
	// Columns は、SQL が別名を付けて使う列の名前。
	Columns []string `json:"columns"`
}

type sqlFlowStage struct {
	Kind      string `json:"kind"`
	Clause    string `json:"clause"`
	Joined    int    `json:"joined"`
	FirstLine int    `json:"firstLine"`
	LastLine  int    `json:"lastLine"`
	// Columns は、結合と条件の段階で、句が別名を付けて使う列。
	Columns []sqlColumn `json:"columns"`
	Order   *sqlOrder   `json:"order,omitempty"`
	Cards   []sqlCard   `json:"cards"`
}

type sqlOrder struct {
	Keys   []sqlOrderKey `json:"keys"`
	Limit  string        `json:"limit"`
	Offset string        `json:"offset"`
}

type sqlOrderKey struct {
	Expr string `json:"expr"`
	Desc bool   `json:"desc"`
}

type sqlCard struct {
	Kind    string       `json:"kind"`
	Source  int          `json:"source"`
	Columns []sqlColumn  `json:"columns"`
	Rows    []sqlCardRow `json:"rows"`
	Total   int          `json:"total"`
}

type sqlColumn struct {
	Source int    `json:"source"`
	Name   string `json:"name"`
}

type sqlCardRow struct {
	Values []*string `json:"values"`
	State  string    `json:"state"`
	Drop   string    `json:"drop,omitempty"`
	Clause string    `json:"clause,omitempty"`
	// Before と Changed は、書き換えた行の、書き換える前の値と、値が変わった列の番号。ほかの行では省く。
	Before  []*string `json:"before,omitempty"`
	Changed []int     `json:"changed,omitempty"`
}

// sqlFlows は、SQL の動きを画面のデータにする。erFiles は、版から、その版の ER 図のファイルを引く。
func sqlFlows(flows []usecase.SQLFlowOutput, erFiles map[string]string) []sqlFlow {
	out := make([]sqlFlow, 0, len(flows))

	for _, f := range flows {
		d := sqlFlow{
			Name:           f.Name,
			Version:        f.Version,
			ERHref:         erFiles[f.Version],
			SQL:            f.SQL,
			Params:         nonNil(f.Params),
			ParamMarker:    f.ParamMarker,
			Unsplit:        f.Unsplit,
			ResultRowCount: f.ResultRowCount,
			Sources:        sources(f.Sources),
			Stages:         stages(f.Stages),
			Parts:          parts(f.Parts),
		}

		out = append(out, d)
	}

	return out
}

func sources(ss []usecase.SQLSourceOutput) []sqlSource {
	out := make([]sqlSource, 0, len(ss))
	for _, s := range ss {
		out = append(out, sqlSource{Relation: s.Relation, Alias: s.Alias, Columns: nonNil(s.Columns)})
	}

	return out
}

func stages(ss []usecase.SQLStageOutput) []sqlFlowStage {
	out := make([]sqlFlowStage, 0, len(ss))
	for _, s := range ss {
		out = append(out, sqlFlowStage{
			Kind: s.Kind, Clause: s.Clause, Joined: s.Joined, FirstLine: s.FirstLine, LastLine: s.LastLine,
			Columns: columns(s.Columns), Order: order(s.Order), Cards: cards(s.Cards),
		})
	}

	return out
}

func parts(ps []usecase.SQLFlowPartOutput) []sqlFlowPart {
	if len(ps) == 0 {
		return nil
	}

	out := make([]sqlFlowPart, 0, len(ps))
	for _, p := range ps {
		out = append(out, sqlFlowPart{
			Kind: p.Kind, Name: p.Name, FirstLine: p.FirstLine, LastLine: p.LastLine,
			Sources: sources(p.Sources), Stages: stages(p.Stages), Parts: parts(p.Parts),
		})
	}

	return out
}

func order(o *usecase.SQLOrderOutput) *sqlOrder {
	if o == nil {
		return nil
	}

	out := &sqlOrder{Keys: make([]sqlOrderKey, 0, len(o.Keys)), Limit: o.Limit, Offset: o.Offset}
	for _, k := range o.Keys {
		out.Keys = append(out.Keys, sqlOrderKey{Expr: k.Expr, Desc: k.Desc})
	}

	return out
}

func cards(cs []usecase.SQLCardOutput) []sqlCard {
	out := make([]sqlCard, 0, len(cs))

	for _, c := range cs {
		card := sqlCard{
			Kind: c.Kind, Source: c.Source, Total: c.Total,
			Columns: columns(c.Columns), Rows: make([]sqlCardRow, 0, len(c.Rows)),
		}

		for _, r := range c.Rows {
			card.Rows = append(card.Rows, sqlCardRow{
				Values: nonNil(r.Values), State: r.State, Drop: r.Drop, Clause: r.Clause,
				Before: r.Before, Changed: r.Changed,
			})
		}

		out = append(out, card)
	}

	return out
}

func columns(cs []usecase.SQLColumnOutput) []sqlColumn {
	out := make([]sqlColumn, 0, len(cs))
	for _, c := range cs {
		out = append(out, sqlColumn{Source: c.Source, Name: c.Name})
	}

	return out
}
