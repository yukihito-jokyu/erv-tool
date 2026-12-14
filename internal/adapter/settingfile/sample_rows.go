package settingfile

import (
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// walkRows は、SQL の動きの仮の行（rows）を読む。形は「テーブル: [{列: 値, …}, …]」で、テーブルは書いた順に入れる。
// テーブルは「スキーマ.名前」とも書ける。値は params と同じく、null は NULL、ほかは書いたままの文字列にする。
func (w *walker) walkRows(field string, k, v *yaml.Node) domain.SampleRowsParams {
	w.positions[field] = position{line: k.Line, column: k.Column}

	if isNull(v) || !w.kindOK(field, v, yaml.MappingNode) {
		return domain.SampleRowsParams{}
	}

	var params domain.SampleRowsParams

	// 中の項目の型の誤りは、domain の仮の行の誤り（行が無いなど）に重ねない。
	before := len(w.diagnostics)
	defer func() { w.typeErrored[field] = w.typeErrored[field] || len(w.diagnostics) > before }()

	w.eachPair(v, field, func(table string, tk, tv *yaml.Node) bool {
		tableField := field + "." + table
		w.positions[tableField] = position{line: tk.Line, column: tk.Column}

		namespace, name := "", table
		if before, after, ok := strings.Cut(table, "."); ok {
			namespace, name = before, after
		}

		t := domain.SampleTableParams{Namespace: namespace, Name: name}

		if w.kindOK(tableField, tv, yaml.SequenceNode) {
			for j, row := range tv.Content {
				t.Rows = append(t.Rows, w.walkRow(tableField+"["+strconv.Itoa(j)+"]", row))
			}
		}

		params.Tables = append(params.Tables, t)

		return true
	})

	return params
}

func (w *walker) walkRow(field string, row *yaml.Node) []domain.SampleCellParams {
	w.positions[field] = position{line: row.Line, column: row.Column}

	if !w.kindOK(field, row, yaml.MappingNode) {
		return nil
	}

	var cells []domain.SampleCellParams

	w.eachPair(row, field, func(column string, _, cv *yaml.Node) bool {
		pos := position{line: cv.Line, column: cv.Column}
		cellField := field + "." + column
		value := domain.SampleNull()

		switch {
		case isNull(cv):
		case isNotFinite(cv):
			w.addTypeError(pos, cellField, ErrParamNotFinite)
		case cv.Kind == yaml.ScalarNode && slices.Contains(paramTags, cv.ShortTag()):
			value = domain.SampleText(cv.Value)
		case cv.Kind == yaml.AliasNode:
			w.addTypeError(pos, cellField, ErrAlias)
		default:
			w.addTypeError(pos, cellField, ErrNotParam)
		}

		cells = append(cells, domain.SampleCellParams{Column: column, Value: value})

		return true
	})

	return cells
}

// kindOK は、v が kind の項目かを返す。違えば型の誤りを足す。
func (w *walker) kindOK(field string, v *yaml.Node, kind yaml.Kind) bool {
	pos := position{line: v.Line, column: v.Column}

	switch {
	case v.Kind == kind:
		return true
	case v.Kind == yaml.AliasNode:
		w.addTypeError(pos, field, ErrAlias)
	case kind == yaml.SequenceNode:
		w.addTypeError(pos, field, ErrNotSequence)
	default:
		w.addTypeError(pos, field, ErrNotMapping)
	}

	return false
}
