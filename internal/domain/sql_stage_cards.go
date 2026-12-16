package domain

import "slices"

// SQLCardKind は、SQL の動きの画面で、段階 1 つに出すテーブルのカードの種類。
type SQLCardKind string

const (
	// SQLCardRead は、FROM の項目 1 つを読んだ行のカード。
	SQLCardRead SQLCardKind = "read"
	// SQLCardMiddle は、途中の段階の行のカード。
	SQLCardMiddle SQLCardKind = "middle"
	// SQLCardResult は、最後の段階の行（SQL の結果）のカード。UPDATE・DELETE では、対象の書き換えた後のテーブル。
	SQLCardResult SQLCardKind = "result"
)

// SQLRowState は、カードの行 1 つの状態。
type SQLRowState string

const (
	// SQLRowPlain は、印を付けない行。
	SQLRowPlain SQLRowState = "plain"
	// SQLRowMatched は、条件に合う行。条件の段階で残った行と、その条件が使う読む段階の行。
	SQLRowMatched SQLRowState = "matched"
	// SQLRowMade は、途中でできた行（結合した行・まとめた行・列を選んだ行）。
	SQLRowMade SQLRowState = "made"
	// SQLRowExcluded は、対象外の行。読む段階の行のうち、今の段階の行がどれも元にしていないもの。
	SQLRowExcluded SQLRowState = "excluded"
	// SQLRowDropped は、この段階までに外れた行。
	SQLRowDropped SQLRowState = "dropped"
)

// SQLCardRow は、カードの行 1 つ。
type SQLCardRow struct {
	values []SQLValue
	state  SQLRowState
	drop   SQLDropKind
	clause string
	// before と changed は、書き換えた行の、書き換える前の値と、値が変わった列の番号。
	before  []SQLValue
	changed []int
}

// Before は、書き換えた行の、書き換える前の値を列の順に返す。ほかの行では空。
func (r SQLCardRow) Before() []SQLValue {
	return slices.Clone(r.before)
}

// Changed は、書き換えた行で、値が変わった列の番号を返す。ほかの行では空。
func (r SQLCardRow) Changed() []int {
	return slices.Clone(r.changed)
}

// Values は、カードの列の順の値を返す。外れた行で、カードの列を前の段階の行が持たなければ NULL にする。
func (r SQLCardRow) Values() []SQLValue {
	return slices.Clone(r.values)
}

// State は行の状態を返す。
func (r SQLCardRow) State() SQLRowState {
	return r.state
}

// Drop は、外れた行の理由の種類を返す。外れていなければ空。
func (r SQLCardRow) Drop() SQLDropKind {
	return r.drop
}

// Clause は、外れた行の理由の句を返す。外れていなければ空。
func (r SQLCardRow) Clause() string {
	return r.clause
}

// SQLCard は、段階 1 つに出すテーブルのカード 1 つ。
type SQLCard struct {
	kind    SQLCardKind
	source  int
	columns []SQLColumn
	rows    []SQLCardRow
	total   int
}

// Kind はカードの種類を返す。
func (c SQLCard) Kind() SQLCardKind {
	return c.kind
}

// Source は、読む行のカードで読んだ FROM の項目の番号を返す。ほかのカードでは -1。
func (c SQLCard) Source() int {
	return c.source
}

// Columns はカードの列を返す。
func (c SQLCard) Columns() []SQLColumn {
	return slices.Clone(c.columns)
}

// Rows はカードに出す行を返す。行の数は Cards に渡した上限までにする。
func (c SQLCard) Rows() []SQLCardRow {
	return slices.Clone(c.rows)
}

// Total は、上限で切る前の行の数を返す。
func (c SQLCard) Total() int {
	return c.total
}

// Cards は、段階 i（0 から）で画面に出すカードを返す。読む段階のある SQL では、FROM の項目ごとの読む行のカードを先に置き、
// 途中の段階なら段階の行のカードを、最後の段階なら結果のカードを続ける。カードの行は limit までにする。
//
// 読む行のカードの行は、段階 i までの結合で相手が無くて外れたら「外れた」、段階 i の行（列を選ぶ前の最後の段階の行）がどれも元に
// していなければ「対象外」、段階 i が条件でその条件がその項目を使えば「条件に合う」にする。段階 i の行がその項目の
// どの行を元にしたか見分けられないときは、対象外とも条件に合うとも言い切らない。
// 段階の行のカードでは、条件の段階で残った行を「条件に合う」、ほかの段階の行を「途中でできた」にし、
// 段階 i で外れた前の段階の行（結合の相手が無くて外れた読む段階の行を除く）を後ろに足す。
// 書き換える・消す段階では、対象の読む行のカードの書き換えた・消した行を「書き換えた」「消した」にし（値は書き換える前のまま）、
// 結果のカードを対象の書き換えた後のテーブルにする（changedTableCard）。
// 段階に分けなかった UPDATE・DELETE では、元の文の結果が書き換えた・消した行ではないので、カードを出さない。
// 行を返さない文（RETURNING の無い INSERT・MERGE など）も、結果の行が無いのは返さないからなので、カードを出さない。
func (s SQLStages) Cards(i, limit int) []SQLCard {
	if i < 0 || i >= len(s.stages) || s.uncounted {
		return nil
	}

	var cards []SQLCard

	if s.stages[0].kind == SQLStageRead {
		for set := range s.stages[0].sets {
			cards = append(cards, s.readCard(i, set, limit))
		}
	}

	if s.stages[i].kind == SQLStageCombine {
		cards = append(cards, s.partCards(limit)...)
	}

	if i == 0 && len(s.stages) > 1 && s.stages[0].kind == SQLStageRead {
		return cards
	}

	if k := s.stages[i].kind; k == SQLStageUpdate || k == SQLStageDelete {
		return append(cards, s.changedTableCard(i, limit))
	}

	kind := SQLCardMiddle
	if i == len(s.stages)-1 && !s.inner {
		kind = SQLCardResult
	}

	return append(cards, s.stageCard(i, kind, limit))
}

func (s SQLStages) readCard(i, setIndex, limit int) SQLCard {
	set := s.stages[0].sets[setIndex]
	card := SQLCard{kind: SQLCardRead, source: set.source, columns: set.Columns(), total: len(set.rows)}

	dropped := map[int]SQLDroppedRow{}

	for _, st := range s.stages[1 : i+1] {
		for _, d := range st.dropped {
			if d.stage == 0 && d.set == setIndex && d.kind == SQLDropNoPartner {
				dropped[d.row] = d
			}
		}
	}

	referenced, traced := s.referencedReadRows(i, set.source)
	matches := s.stages[i].kind == SQLStageFilter && slices.Contains(s.stages[i].Uses(), set.source)
	changed := s.changedReadRows(i, set.source)

	for r, row := range set.rows[:min(len(set.rows), limit)] {
		out := SQLCardRow{values: row.Values(), state: SQLRowPlain}

		switch d, ok := dropped[r]; {
		case ok:
			out.state, out.drop, out.clause = SQLRowDropped, d.kind, d.clause
		case changed[r] != "":
			out.state = changed[r]
		case !traced:
		case !referenced[r]:
			out.state = SQLRowExcluded
		case matches:
			out.state = SQLRowMatched
		}

		card.rows = append(card.rows, out)
	}

	return card
}

// referencedReadRows は、段階 i までで行を FROM の項目の行につなげる最後の段階（結合か条件）の行が、
// 項目 source の読む段階の何行目を元にしているかを返す。そのような段階が無いか、その段階が項目 source をまだ結合して
// いないか、項目 source のどの行を元にしたか見分けられない行があれば false。
func (s SQLStages) referencedReadRows(i, source int) (map[int]bool, bool) {
	for j := i; j > 0; j-- {
		st := s.stages[j]
		if st.kind != SQLStageJoin && st.kind != SQLStageFilter {
			continue
		}

		// まだ結合していない項目の行は、どの行にも指されないが、対象外ではない。
		if !slices.ContainsFunc(st.sets[0].columns, func(c SQLColumn) bool { return c.source == source }) {
			return nil, false
		}

		return st.sets[0].readRowsOf(source)
	}

	return nil, false
}

// readRowsOf は、行の集まりの行が、FROM の項目 source の読む段階の何行目を元にしているかを返す。
// どの行を元にしたか見分けられない行があれば false。
func (s SQLRowSet) readRowsOf(source int) (map[int]bool, bool) {
	refs := map[int]bool{}

	for _, row := range s.rows {
		if source < len(row.unknown) && row.unknown[source] {
			return nil, false
		}

		if source < len(row.sourceRows) && row.sourceRows[source] >= 0 {
			refs[row.sourceRows[source]] = true
		}
	}

	return refs, true
}

func (s SQLStages) stageCard(i int, kind SQLCardKind, limit int) SQLCard {
	st := s.stages[i]
	set := st.sets[0]

	state := SQLRowMade

	switch {
	case kind == SQLCardResult:
		state = SQLRowPlain
	case st.kind == SQLStageFilter || st.kind == SQLStageHaving:
		state = SQLRowMatched
	}

	card := SQLCard{kind: kind, source: -1, columns: set.Columns(), total: len(set.rows)}

	for _, row := range set.rows {
		card.rows = append(card.rows, SQLCardRow{values: row.Values(), state: state})
	}

	for _, d := range st.dropped {
		if d.stage == 0 && d.kind == SQLDropNoPartner && s.stages[0].kind == SQLStageRead {
			continue
		}

		prev := s.stages[d.stage].sets[d.set]
		card.total++
		card.rows = append(card.rows, SQLCardRow{
			values: alignValues(set.columns, prev.columns, prev.rows[d.row].values),
			state:  SQLRowDropped,
			drop:   d.kind,
			clause: d.clause,
		})
	}

	card.rows = card.rows[:min(len(card.rows), limit)]

	return card
}

// alignValues は、列 from の値 values を、列 to の順に並べ直す。同じ項目の同じ名前の列が無ければ NULL にする。
// 列が同じなら、名前の重なる列（SELECT の a.id, b.id）も、並びのまま渡す。
func alignValues(to, from []SQLColumn, values []SQLValue) []SQLValue {
	if slices.Equal(to, from) {
		return slices.Clone(values)
	}

	out := make([]SQLValue, len(to))
	for k, c := range to {
		out[k] = SQLValueNull()

		if j := slices.Index(from, c); j >= 0 {
			out[k] = values[j]
		}
	}

	return out
}
