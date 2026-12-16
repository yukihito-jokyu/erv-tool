package domain_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// 結果の列。区切りの列 erv:end で、FROM の項目ごとの列を分ける。項目が 2 つ以上ある結合・条件の段階では、
// 区切りの列は、項目の行があれば 1、外部結合で NULL で埋めた側なら NULL。
var (
	ordersCols    = []string{"id", "customer_id", "invoiced_at", "erv:end"}
	customersCols = []string{"id", "name", "tenant_id", "erv:end"}
	joinedCols    = slices.Concat(ordersCols, customersCols)
	totalCols     = []string{"name", "total"}
)

func TestCollectSQLStagesDesign(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, designSQL, params(1))
	results := designResults(t)

	stages, err := domain.CollectSQLStages(plan, results[5][1], results)
	if err != nil {
		t.Fatal(err)
	}

	got := describe(stages)
	want := []string{
		"read [101 102 103 104 105 106] [11 12 13]",
		"join [101 102 103 105 106] × [0/0/3 104 no-partner JOIN customers c ON c.id = o.customer_id]",
		"filter [101 102 103 106] × [1/0/3 105 condition c.tenant_id = $1]",
		"filter [101 102 103] × [2/0/3 106 condition o.invoiced_at IS NULL]",
		"group [北星工業 青葉商事]",
		"order [青葉商事 北星工業]",
	}

	if !slices.Equal(got, want) {
		t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if n, ok := stages.ResultRowCount(); !ok || n != 2 {
		t.Errorf("result rows = %d, want 2", n)
	}

	var joined []int
	for _, s := range stages.Stages() {
		joined = append(joined, s.Joined())
	}

	if want := []int{-1, 1, -1, -1, -1, -1}; !slices.Equal(joined, want) {
		t.Errorf("joined = %v, want %v", joined, want)
	}

	// 段階 3 で、行の元になった読む段階の行（orders 0〜2・5、customers 0・1）。13（customers の 2）は使われない。
	// 段階 4 で注文 106 が外れても、取引先 11 は 101・102 で残る。
	for stage, want := range map[int]string{2: "[0 0] [1 0] [2 1] [5 0]", 3: "[0 0] [1 0] [2 1]"} {
		var refs []string
		for _, r := range stages.Stages()[stage].Sets()[0].Rows() {
			refs = append(refs, fmt.Sprint(r.SourceRows()))
		}

		if got := strings.Join(refs, " "); got != want {
			t.Errorf("stage %d source rows = %s, want %s", stage+1, got, want)
		}
	}
}

func TestCollectSQLStagesLimitAndOuterJoin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		sql     string
		results func(t *testing.T) [][]domain.SQLQueryResult
		want    []string
	}{
		{
			name: "LIMIT で外れた行は件数の外",
			sql:  "SELECT o.id FROM orders o ORDER BY o.id LIMIT 1",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, []string{"id", "erv:end"}, "2|NULL", "1|NULL")},
					{result(t, []string{"id"}, "2", "1")},
					{result(t, []string{"id"}, "1", "2"), result(t, []string{"id"}, "1")},
				}
			},
			want: []string{"read [2 1]", "select [2 1]", "order [1] × [1/0/0 2 outside-limit ORDER BY o.id LIMIT 1]"},
		},
		{
			name: "ORDER BY の無い LIMIT で外れた行も件数の外",
			sql:  "SELECT o.id FROM orders o LIMIT 1",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, []string{"id", "erv:end"}, "2|NULL", "1|NULL")},
					{result(t, []string{"id"}, "2", "1")},
					{result(t, []string{"id"}, "2")},
				}
			},
			want: []string{"read [2 1]", "select [2 1]", "order [2] × [1/0/1 1 outside-limit LIMIT 1]"},
		},
		{
			name: "INNER JOIN で相手の無い、全部の列が NULL の読む段階の行も外す",
			sql:  "SELECT n.id FROM n JOIN b ON b.id = n.id",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				nCols := []string{"id", "k", "erv:end"}
				bCols := []string{"id", "erv:end"}

				return [][]domain.SQLQueryResult{
					{result(t, nCols, "1|1|NULL", "NULL|NULL|NULL"), result(t, bCols, "1|NULL", "4|NULL")},
					{result(t, slices.Concat(nCols, bCols), "1|1|1|1|1")},
					{result(t, []string{"id"}, "1")},
				}
			},
			want: []string{
				"read [1 NULL] [1 4]",
				"join [1] × [0/0/1 NULL no-partner JOIN b ON b.id = n.id, 0/1/1 4 no-partner JOIN b ON b.id = n.id]",
				"select [1]",
			},
		},
		{
			name: "LEFT JOIN は左の行を外さず、相手の無い右の行だけを外す。外部結合で NULL の項目は使わない",
			sql:  "SELECT a.id FROM a LEFT JOIN b ON b.id = a.id",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"id", "erv:end"}

				return [][]domain.SQLQueryResult{
					{result(t, cols, "1|NULL", "2|NULL"), result(t, cols, "1|NULL", "3|NULL")},
					{result(t, slices.Concat(cols, cols), "1|1|1|1", "2|1|NULL|NULL")},
					{result(t, []string{"id"}, "1", "2")},
				}
			},
			want: []string{
				"read [1 2] [1 3]",
				"join [1 2] × [0/1/1 3 no-partner LEFT JOIN b ON b.id = a.id]",
				"select [1 2]",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)
			results := tt.results(t)
			last := results[len(results)-1][len(results[len(results)-1])-1]

			stages, err := domain.CollectSQLStages(plan, last, results)
			if err != nil {
				t.Fatal(err)
			}

			if got := describe(stages); !slices.Equal(got, tt.want) {
				t.Errorf("stages = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCollectSQLStagesSourceRows(t *testing.T) {
	t.Parallel()

	cols := []string{"id", "erv:end"}

	tests := []struct {
		name    string
		sql     string
		results func(t *testing.T) [][]domain.SQLQueryResult
		// want は describeSourceRows の形。
		want []string
	}{
		{
			name: "全く同じ値の行は、出てくる順に別の行を指す",
			sql:  "SELECT t.id FROM t JOIN u ON u.id = t.id",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, cols, "1|NULL", "1|NULL", "2|NULL"), result(t, cols, "1|NULL")},
					{result(t, slices.Concat(cols, cols), "1|1|1|1", "1|1|1|1")},
					{result(t, []string{"id"}, "1", "1")},
				}
			},
			want: []string{
				"[[0 -1] [1 -1] [2 -1]] [[-1 0]]",
				"[[0 0] [1 0]] × [0/0/2 2 no-partner JOIN u ON u.id = t.id]",
				"[[] []]",
			},
		},
		{
			name: "両方に同じ値の行が 2 つずつあれば、4 つの組を指す",
			sql:  "SELECT t.id FROM t CROSS JOIN u",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, cols, "1|NULL", "1|NULL"), result(t, cols, "5|NULL", "5|NULL")},
					{result(t, slices.Concat(cols, cols),
						"1|1|5|1", "1|1|5|1", "1|1|5|1", "1|1|5|1")},
					{result(t, []string{"id"}, "1", "1", "1", "1")},
				}
			},
			want: []string{
				"[[0 -1] [1 -1]] [[-1 0] [-1 1]]",
				"[[0 0] [1 0] [0 1] [1 1]]",
				"[[] [] [] []]",
			},
		},
		{
			name: "全部の列が NULL の行も、結合の段階で元の行を指す。外部結合で NULL で埋めた側は -1",
			sql:  "SELECT t.id FROM t LEFT JOIN u ON u.id = t.id",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, cols, "1|NULL", "NULL|NULL"), result(t, cols, "1|NULL")},
					{result(t, slices.Concat(cols, cols), "1|1|1|1", "NULL|1|NULL|NULL")},
					{result(t, []string{"id"}, "1", "NULL")},
				}
			},
			want: []string{"[[0 -1] [1 -1]] [[-1 0]]", "[[0 0] [1 -1]]", "[[] []]"},
		},
		{
			name: "FROM の項目が 1 つなら、読む段階より後でも、全部の列が NULL の行は元の行を指す",
			sql:  "SELECT t.id FROM t WHERE t.id IS NULL",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, cols, "1|NULL", "NULL|NULL", "NULL|NULL")},
					{result(t, cols, "NULL|NULL", "NULL|NULL")},
					{result(t, []string{"id"}, "NULL", "NULL")},
				}
			},
			want: []string{
				"[[0] [1] [2]]",
				"[[1] [2]] × [0/0/0 1 condition t.id IS NULL]",
				"[[] []]",
			},
		},
		{
			name: "FULL JOIN で値が同じでも、どちらの項目の行があるかが違う行は、別々に数える",
			sql:  "SELECT t.id FROM t FULL JOIN u ON u.id = t.id",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, cols, "NULL|NULL", "NULL|NULL"), result(t, cols, "NULL|NULL")},
					{result(t, slices.Concat(cols, cols), "NULL|1|NULL|NULL", "NULL|NULL|NULL|1", "NULL|1|NULL|NULL")},
					{result(t, []string{"id"}, "NULL", "NULL", "NULL")},
				}
			},
			want: []string{"[[0 -1] [1 -1]] [[-1 0]]", "[[0 -1] [-1 0] [1 -1]]", "[[] [] []]"},
		},
		{
			name: "全部の列が NULL の同じ値の行も、出てくる順に別の行を指す",
			sql:  "SELECT t.id FROM t CROSS JOIN u",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, cols, "NULL|NULL", "NULL|NULL"), result(t, cols, "5|NULL")},
					{result(t, slices.Concat(cols, cols), "NULL|1|5|1", "NULL|1|5|1")},
					{result(t, []string{"id"}, "NULL", "NULL")},
				}
			},
			want: []string{"[[0 -1] [1 -1]] [[-1 0]]", "[[0 0] [1 0]]", "[[] []]"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			results := tt.results(t)

			stages, err := domain.CollectSQLStages(
				domain.PlanSQLStages(
					domain.DialectPostgres,
					domain.SQLMode{},
					tt.sql,
					nil,
				),
				results[len(results)-1][0],
				results,
			)
			if err != nil {
				t.Fatal(err)
			}

			got := describeSourceRows(stages)
			if !slices.Equal(got, tt.want) {
				t.Errorf("source rows =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestCollectSQLStagesOrderedGroups(t *testing.T) {
	t.Parallel()

	readCols := []string{"k", "s", "erv:end"}
	aggCols := []string{"k", "string_agg"}

	tests := []struct {
		name    string
		sql     string
		results func(t *testing.T) [][]domain.SQLQueryResult
		want    []string
	}{
		{
			name: "LIMIT の無い GROUP BY … ORDER BY は、行の数が同じなら分ける",
			sql:  "SELECT g.k, string_agg(g.s, ',') FROM g GROUP BY g.k ORDER BY g.k",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, readCols, "2|a|NULL", "1|c|NULL", "2|b|NULL")},
					{result(t, aggCols, "2|a,b", "1|c")},
					{result(t, aggCols, "1|c", "2|b,a")},
				}
			},
			want: []string{"read [2 1 2]", "group [2 1]", "order [1 2]"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			results := tt.results(t)

			stages, err := domain.CollectSQLStages(
				domain.PlanSQLStages(
					domain.DialectPostgres,
					domain.SQLMode{},
					tt.sql,
					nil,
				),
				results[len(results)-1][0],
				results,
			)
			if err != nil {
				t.Fatal(err)
			}

			if got := describe(stages); !slices.Equal(got, tt.want) {
				t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestCollectSQLStagesMismatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// sql と results は、空ならデザインの SQL と designResults。
		sql      string
		results  func(t *testing.T) [][]domain.SQLQueryResult
		change   func(results [][]domain.SQLQueryResult) [][]domain.SQLQueryResult
		original func(results [][]domain.SQLQueryResult) domain.SQLQueryResult
	}{
		{
			name: "最後の段階が元の SQL の結果と違う",
			original: func(r [][]domain.SQLQueryResult) domain.SQLQueryResult {
				return r[4][0] // 並びが違う
			},
		},
		{
			name: "条件の段階に、前の段階に無い行がある",
			change: func(r [][]domain.SQLQueryResult) [][]domain.SQLQueryResult {
				r[3] = r[1]

				return r
			},
		},
		{
			name: "段階の数が違う",
			change: func(r [][]domain.SQLQueryResult) [][]domain.SQLQueryResult {
				return r[:5]
			},
		},
		{
			name: "区切りの列の数が違う",
			change: func(r [][]domain.SQLQueryResult) [][]domain.SQLQueryResult {
				r[1] = r[4]

				return r
			},
		},
		{
			name: "LIMIT の無い並べ替えの段階に、前の段階に無い行がある（DISTINCT ON）",
			sql:  "SELECT DISTINCT ON (a.k) a.k, a.id FROM a ORDER BY a.k, a.id DESC",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"k", "id"}

				return [][]domain.SQLQueryResult{
					{result(t, []string{"id", "k", "erv:end"}, "1|1|NULL", "2|1|NULL", "3|2|NULL")},
					{result(t, cols, "1|1", "2|3")},
					{result(t, cols, "1|2", "2|3")},
				}
			},
		},
		{
			name: "LIMIT の前の並べ替えた行が、前の段階の行と違う（DISTINCT ON と LIMIT）",
			sql:  "SELECT DISTINCT ON (d.k) d.k, d.id FROM dso d ORDER BY d.k, d.id DESC LIMIT 1",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"k", "id"}

				return [][]domain.SQLQueryResult{
					{result(t, []string{"k", "id", "erv:end"}, "1|1|NULL", "2|3|NULL", "2|4|NULL")},
					{result(t, cols, "1|1", "2|3")},
					{result(t, cols, "1|1", "2|4"), result(t, cols, "1|1")},
				}
			},
		},
		{
			name: "GROUP BY でも、LIMIT の前の並べ替えた行の値が前の段階の行と違えば落とす",
			sql:  "SELECT g.k, string_agg(g.s, ',') FROM g GROUP BY g.k ORDER BY g.k LIMIT 1",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"k", "string_agg"}

				return [][]domain.SQLQueryResult{
					{result(t, []string{"k", "s", "erv:end"}, "2|a|NULL", "1|c|NULL", "2|b|NULL")},
					{result(t, cols, "2|a,b", "1|c")},
					{result(t, cols, "1|c", "2|b,a"), result(t, cols, "1|c")},
				}
			},
		},
		{
			name: "GROUP BY でも、DISTINCT ON があれば、並べ替えの段階の行が前の段階の行と違えば落とす",
			sql:  "SELECT DISTINCT ON (g.k) g.k, count(*) FROM g GROUP BY g.k, g.s ORDER BY g.k, count(*) DESC",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"k", "count"}

				return [][]domain.SQLQueryResult{
					{result(t, []string{"k", "s", "erv:end"}, "2|a|NULL", "2|a|NULL", "2|b|NULL")},
					{result(t, cols, "2|1")},
					{result(t, cols, "2|2")},
				}
			},
		},
		{
			name: "GROUP BY でも、SELECT DISTINCT があれば、並べ替えの段階の行が前の段階の行と違えば落とす（まとまりと行の対応が変わりうる）",
			sql:  "SELECT DISTINCT g.k, string_agg(g.s, ',') FROM g GROUP BY g.k, g.n ORDER BY g.k",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"k", "string_agg"}

				return [][]domain.SQLQueryResult{
					{
						result(
							t,
							[]string{"k", "s", "n", "erv:end"},
							"1|a|1|NULL",
							"1|b|1|NULL",
							"1|e|2|NULL",
							"1|f|2|NULL",
						),
					},
					{result(t, cols, "1|a,b", "1|e,f")},
					{result(t, cols, "1|b,a", "1|f,e")},
				}
			},
		},
		{
			name: "GROUP BY でも、HAVING があれば、並べ替えの段階の行が前の段階の行と違えば落とす（残るまとまりが変わりうる）",
			sql: "SELECT g.k, string_agg(g.s, ',') FROM g GROUP BY g.k" +
				" HAVING string_agg(g.s, ',') LIKE 'b%' ORDER BY g.k",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"k", "string_agg"}

				return [][]domain.SQLQueryResult{
					{result(t, []string{"k", "s", "erv:end"}, "2|a|NULL", "1|c|NULL", "2|b|NULL", "1|b|NULL")},
					{result(t, cols, "2|b,a", "1|c,b")},
					{result(t, cols, "2|b,a")},
					{result(t, cols, "1|b,c")},
				}
			},
		},
		{
			name: "GROUP BY でも、並べ替えの段階の行の数が前の段階と違えば落とす",
			sql:  "SELECT g.k, string_agg(g.s, ',') FROM g GROUP BY g.k ORDER BY g.k",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"k", "string_agg"}

				return [][]domain.SQLQueryResult{
					{result(t, []string{"k", "s", "erv:end"}, "2|a|NULL", "1|c|NULL", "2|b|NULL")},
					{result(t, cols, "2|a,b", "1|c")},
					{result(t, cols, "1|c", "2|b,a", "3|d")},
				}
			},
		},
		{
			name: "最初の結合の結果の同じ値の行が、読む段階の行の組の数より多い（まだ付けない項目がある）",
			sql:  "SELECT t.id FROM t JOIN u ON u.id = t.id LEFT JOIN v ON v.id = t.id",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"id", "erv:end"}

				return [][]domain.SQLQueryResult{
					{result(t, cols, "1|NULL"), result(t, cols, "1|NULL"), result(t, cols, "9|NULL")},
					{result(t, slices.Concat(cols, cols), "1|1|1|1", "1|1|1|1")},
					{result(t, slices.Concat(cols, cols, cols), "1|1|1|1|NULL|NULL", "1|1|1|1|NULL|NULL")},
					{result(t, []string{"id"}, "1", "1")},
				}
			},
		},
		{
			name: "結合の結果の同じ値の行が、読む段階の行の組の数より多い",
			sql:  "SELECT t.id FROM t JOIN u ON u.id = t.id",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				cols := []string{"id", "erv:end"}

				return [][]domain.SQLQueryResult{
					{result(t, cols, "1|NULL"), result(t, cols, "1|NULL")},
					{result(t, slices.Concat(cols, cols), "1|1|1|1", "1|1|1|1")},
					{result(t, []string{"id"}, "1", "1")},
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sql, ps, results := designSQL, params(1), designResults(t)
			if tt.sql != "" {
				sql, ps, results = tt.sql, nil, tt.results(t)
			}

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, ps)
			last := results[len(results)-1]
			original := last[len(last)-1]

			if tt.original != nil {
				original = tt.original(results)
			}

			if tt.change != nil {
				results = tt.change(results)
			}

			_, err := domain.CollectSQLStages(plan, original, results)
			if !errors.Is(err, domain.ErrSQLStageMismatch) {
				t.Errorf("err = %v, want %v", err, domain.ErrSQLStageMismatch)
			}
		})
	}
}

func TestCollectSQLStagesUnsplit(t *testing.T) {
	t.Parallel()

	sql := "SELECT a FROM t FETCH FIRST 2 ROWS ONLY"
	original := result(t, []string{"a"}, "1", "NULL")

	stages, err := domain.CollectSQLStages(
		domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, nil),
		original,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !errors.Is(stages.Unsplit(), domain.ErrSQLStageUnsupported) {
		t.Errorf("unsplit = %v, want %v", stages.Unsplit(), domain.ErrSQLStageUnsupported)
	}

	if got := describe(stages); !slices.Equal(got, []string{"whole [1 NULL]"}) || stages.Stages()[0].Clause() != sql {
		t.Errorf("stages = %q, clause %q", got, stages.Stages()[0].Clause())
	}

	if n, ok := stages.ResultRowCount(); !ok || n != 2 {
		t.Errorf("result rows = %d, want 2", n)
	}
}

func TestNewSQLQueryResult(t *testing.T) {
	t.Parallel()

	_, err := domain.NewSQLQueryResult([]string{"a", "b"}, [][]domain.SQLValue{{domain.SQLValueText("1")}})
	if !errors.Is(err, domain.ErrSQLQueryResultWidth) {
		t.Errorf("err = %v, want %v", err, domain.ErrSQLQueryResultWidth)
	}
}

func TestNewSQLCommandResult(t *testing.T) {
	t.Parallel()

	one := [][]domain.SQLValue{{domain.SQLValueText("1")}}

	tests := []struct {
		name     string
		rows     [][]domain.SQLValue
		affected int64
		want     error
	}{
		{name: "返した行の数と同じ", rows: one, affected: 1},
		{name: "行を返さない UPDATE", affected: 3},
		{name: "上限", affected: 2147483647},
		{name: "返した行の数より少ない（SHOW・EXPLAIN はコマンドタグに数が無く 0）", rows: one, affected: 0},
		{name: "負", affected: -1, want: domain.ErrSQLQueryResultAffected},
		{name: "上限を超える", affected: 2147483648, want: domain.ErrSQLQueryResultAffected},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.NewSQLCommandResult([]string{"a"}, tt.rows, tt.affected); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

// designResults は、デザインの行に注文 106（取引先 11、請求済み）を足した行で、デザインの SQL の段階を流した結果。
// 106 は段階 4 で外れるが、取引先 11 は注文 101・102 で残る。
func designResults(t *testing.T) [][]domain.SQLQueryResult {
	t.Helper()

	o := func(id, customer, invoiced string) string { return id + "|" + customer + "|" + invoiced }
	c := map[string]string{"11": "11|青葉商事|7", "12": "12|北星工業|7", "13": "13|南風物産|9"}
	orders := []string{
		o("101", "11", "NULL"), o("102", "11", "NULL"), o("103", "12", "NULL"),
		o("104", "14", "NULL"), o("105", "13", "NULL"), o("106", "11", "2026-11-30"),
	}
	joined := func(ids ...int) []string {
		var rows []string

		for _, i := range ids {
			customer := strings.Split(orders[i], "|")[1]
			rows = append(rows, orders[i]+"|1|"+c[customer]+"|1")
		}

		return rows
	}
	totals := []string{"青葉商事|20500", "北星工業|4200"}

	return [][]domain.SQLQueryResult{
		{result(t, ordersCols, read(orders...)...), result(t, customersCols, read(c["11"], c["12"], c["13"])...)},
		{result(t, joinedCols, joined(0, 1, 2, 4, 5)...)},
		{result(t, joinedCols, joined(0, 1, 2, 5)...)},
		{result(t, joinedCols, joined(0, 1, 2)...)},
		{result(t, totalCols, totals[1], totals[0])},
		{result(t, totalCols, totals...), result(t, totalCols, totals...)},
	}
}

// read は、読む段階の行に、区切りの列の NULL を足す。
func read(rows ...string) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r+"|NULL")
	}

	return out
}

// result は、「|」で区切った値の行から SQLQueryResult を作る。NULL は NULL にする。列の型はどれも int4 にする。
func result(t *testing.T, columns []string, rows ...string) domain.SQLQueryResult {
	t.Helper()

	values := make([][]domain.SQLValue, 0, len(rows))

	for _, r := range rows {
		var row []domain.SQLValue

		for v := range strings.SplitSeq(r, "|") {
			if v == "NULL" {
				row = append(row, domain.SQLValueNull())
			} else {
				row = append(row, domain.SQLValueText(v))
			}
		}

		values = append(values, row)
	}

	types := make([]string, 0, len(columns))
	for range columns {
		types = append(types, "int4")
	}

	res, err := domain.NewSQLTypedResult(columns, types, values, int64(len(values)))
	if err != nil {
		t.Fatal(err)
	}

	return res
}

// describe は、段階ごとに「種類 [集まりごとの行の最初の値] × [外れた行]」を返す。外れた行は「段階/集まり/行 最初の値 理由 句」。
func describe(stages domain.SQLStages) []string {
	all := stages.Stages()
	out := make([]string, 0, len(all))

	for _, s := range all {
		parts := []string{string(s.Kind())}

		for _, set := range s.Sets() {
			var firsts []string
			for _, r := range set.Rows() {
				firsts = append(firsts, text(r.Values()[0]))
			}

			parts = append(parts, "["+strings.Join(firsts, " ")+"]")
		}

		if d := s.Dropped(); len(d) > 0 {
			var drops []string

			for _, x := range d {
				row := all[x.Stage()].Sets()[x.Set()].Rows()[x.Row()]
				drops = append(drops, fmt.Sprintf("%d/%d/%d %s %s %s",
					x.Stage(), x.Set(), x.Row(), text(row.Values()[0]), x.Kind(), x.Clause()))
			}

			parts = append(parts, "× ["+strings.Join(drops, ", ")+"]")
		}

		out = append(out, strings.Join(parts, " "))
	}

	return out
}

func text(v domain.SQLValue) string {
	if v.IsNull() {
		return "NULL"
	}

	return v.Text()
}

// describeSourceRows は、段階ごとに、行の集まりごとの行の SourceRows を返す。外れた行があれば describe の形で続ける。
func describeSourceRows(stages domain.SQLStages) []string {
	described := describe(stages)
	out := make([]string, 0, len(described))

	for i, s := range stages.Stages() {
		var sets []string

		for _, set := range s.Sets() {
			var refs []string
			for _, r := range set.Rows() {
				refs = append(refs, fmt.Sprint(r.SourceRows()))
			}

			sets = append(sets, "["+strings.Join(refs, " ")+"]")
		}

		line := strings.Join(sets, " ")
		if _, drops, ok := strings.Cut(described[i], " × "); ok {
			line += " × " + drops
		}

		out = append(out, line)
	}

	return out
}
