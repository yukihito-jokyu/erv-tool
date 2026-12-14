package domain_test

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

const (
	billSQL = "UPDATE orders o\n" +
		"SET status = 'billed', billing_ref = $2\n" +
		"FROM customers c\n" +
		"WHERE c.id = o.customer_id\n" +
		"  AND c.tenant_id = $1"
	updateReturning = `RETURNING WITH (OLD AS "erv:old", NEW AS "erv:new") "erv:old".*, NULL AS "erv:end", ` +
		`"erv:new".*, NULL AS "erv:end"`
)

func TestPlanSQLStagesRowChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		sql       string
		statement domain.SQLStatementKind
		// stages は、段階ごとの「種類 行 句」。
		stages []string
		// last は、最後の段階の SQL と、その SQL に渡すパラメータ。
		last       string
		lastParams []string
		// columns は、最後の段階の列（「項目.列」）。used は、項目ごとの「別名:使う列」。
		columns string
		used    []string
	}{
		{
			name:      "UPDATE … FROM は、対象と FROM の項目を読み、カンマ区切りの結合・条件・書き換えるに分ける",
			sql:       billSQL,
			statement: domain.SQLStatementUpdate,
			stages: []string{
				"read 1-3 ", "join 3-3 customers c", "filter 4-4 c.id = o.customer_id", "filter 5-5 c.tenant_id = $1",
				"update 2-2 status = 'billed', billing_ref = $2",
			},
			last:       billSQL + "\n" + updateReturning,
			lastParams: []string{"p1", "p2"},
			columns:    "0.status,0.billing_ref",
			used:       []string{"o:customer_id,status,billing_ref", "c:id,tenant_id"},
		},
		{
			name:       "別名の無いスキーマ付きの対象と、最後の「;」、括弧で書き換える列",
			sql:        "UPDATE public.orders SET (status, \"Note\") = ('x', NULL) WHERE id = 1;",
			statement:  domain.SQLStatementUpdate,
			stages:     []string{"read 1-1 ", "filter 1-1 id = 1", `update 1-1 (status, "Note") = ('x', NULL)`},
			last:       "UPDATE public.orders SET (status, \"Note\") = ('x', NULL) WHERE id = 1\n" + updateReturning,
			lastParams: nil,
			columns:    "0.status,0.Note",
			used:       []string{":status,Note"},
		},
		{
			name:      "SET の IS DISTINCT FROM の FROM で句を切らない",
			sql:       "UPDATE orders SET flag = a IS DISTINCT FROM b",
			statement: domain.SQLStatementUpdate,
			stages:    []string{"read 1-1 ", "update 1-1 flag = a IS DISTINCT FROM b"},
			last:      "UPDATE orders SET flag = a IS DISTINCT FROM b\n" + updateReturning,
			columns:   "0.flag",
			used:      []string{":flag"},
		},
		{
			name: "DELETE … USING の中の JOIN … USING は、USING の句にしない",
			sql: "DELETE FROM orders o\nUSING customers c JOIN tenants t USING (tenant_id)\n" +
				"WHERE c.id = o.customer_id",
			statement: domain.SQLStatementDelete,
			stages: []string{
				"read 1-2 ", "join 2-2 customers c", "join 2-2 JOIN tenants t USING (tenant_id)",
				"filter 3-3 c.id = o.customer_id", "delete 1-1 ",
			},
			last: "DELETE FROM orders o\nUSING customers c JOIN tenants t USING (tenant_id)\n" +
				"WHERE c.id = o.customer_id\nRETURNING o.*, NULL AS \"erv:end\"",
			used: []string{"o:customer_id", "c:id", "t:"},
		},
		{
			name:      "SET の左辺の「名前.フィールド」は対象の列のフィールドなので、FROM の同じ名前の項目の列にせず、右辺は引く",
			sql:       "UPDATE ut SET s.x = s.y FROM s WHERE ut.id = s.id",
			statement: domain.SQLStatementUpdate,
			stages:    []string{"read 1-1 ", "join 1-1 s", "filter 1-1 ut.id = s.id", "update 1-1 s.x = s.y"},
			last:      "UPDATE ut SET s.x = s.y FROM s WHERE ut.id = s.id\n" + updateReturning,
			columns:   "0.s",
			used:      []string{":id,s", ":y,id"},
		},
		{
			name:      "SET の左辺の添字の「別名.列」は、FROM の項目の列として引く",
			sql:       "UPDATE ut SET arr[s.i] = s.y FROM s WHERE ut.id = s.id",
			statement: domain.SQLStatementUpdate,
			stages:    []string{"read 1-1 ", "join 1-1 s", "filter 1-1 ut.id = s.id", "update 1-1 arr[s.i] = s.y"},
			last:      "UPDATE ut SET arr[s.i] = s.y FROM s WHERE ut.id = s.id\n" + updateReturning,
			columns:   "0.arr",
			used:      []string{":id,arr", ":i,y,id"},
		},
		{
			name:       "WHERE だけの DELETE",
			sql:        "DELETE FROM ONLY orders WHERE orders.id = $1",
			statement:  domain.SQLStatementDelete,
			stages:     []string{"read 1-1 ", "filter 1-1 orders.id = $1", "delete 1-1 "},
			last:       "DELETE FROM ONLY orders WHERE orders.id = $1\nRETURNING orders.*, NULL AS \"erv:end\"",
			lastParams: []string{"p1"},
			used:       []string{":id"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, params(2))
			if err := plan.Unsplit(); err != nil {
				t.Fatalf("unsplit: %v", err)
			}

			got, last, ps := describeRowChangePlan(plan)
			if plan.Statement() != tt.statement {
				t.Errorf("statement = %s, want %s", plan.Statement(), tt.statement)
			}

			if !slices.Equal(got, tt.stages) {
				t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.stages, "\n"))
			}

			if last != tt.last || !slices.Equal(ps, tt.lastParams) {
				t.Errorf("last sql = %q %v,\nwant %q %v", last, ps, tt.last, tt.lastParams)
			}

			checkUsedColumns(t, plan, tt.columns, tt.used)
		})
	}
}

// 結合の段階の SQL は、対象と FROM の項目をカンマで並べ、条件の段階の SQL は、FROM の全部に WHERE を足す。
func TestPlanSQLStagesRowChangeQueries(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, billSQL, params(2))
	mark := func(ref string) string {
		return "CASE WHEN (" + ref + ".*) IS DISTINCT FROM NULL THEN 1 END AS \"erv:end\""
	}
	cols := "SELECT o.*, " + mark("o") + ", c.*, " + mark("c")
	want := []string{
		"SELECT o.*, NULL AS \"erv:end\"\nFROM orders o",
		"SELECT c.*, NULL AS \"erv:end\"\nFROM customers c",
		cols + "\nFROM orders o, customers c",
		cols + "\nFROM orders o, customers c\nWHERE (c.id = o.customer_id)",
		cols + "\nFROM orders o, customers c\nWHERE (c.id = o.customer_id)\n  AND (c.tenant_id = $1)",
	}

	var got []string

	for _, s := range plan.Stages()[:4] {
		for _, q := range s.Queries() {
			got = append(got, q.SQL())
		}
	}

	if !slices.Equal(got, want) {
		t.Errorf("queries =\n%s\nwant\n%s", strings.Join(got, "\n--\n"), strings.Join(want, "\n--\n"))
	}
}

func TestPlanSQLStagesRowChangeUnsplit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		dialect   domain.Dialect
		sql       string
		want      string
		statement domain.SQLStatementKind
	}{
		{
			name: "利用者の RETURNING", sql: "UPDATE orders SET a = 1 RETURNING *",
			want: "RETURNING", statement: domain.SQLStatementUpdate,
		},
		{
			name: "WITH で始まる UPDATE", sql: "WITH x AS (SELECT 1) UPDATE orders SET a = 1",
			want: "not a plain SELECT", statement: domain.SQLStatementUpdate,
		},
		{
			name: "WITH で始まる DELETE", sql: "WITH x AS (SELECT 1) DELETE FROM orders",
			want: "not a plain SELECT", statement: domain.SQLStatementDelete,
		},
		{
			name: "WHERE CURRENT OF", sql: "DELETE FROM orders WHERE CURRENT OF c",
			want: "WHERE CURRENT OF", statement: domain.SQLStatementDelete,
		},
		{
			name: "文が 2 つ", sql: "DELETE FROM a; DELETE FROM b",
			want: "more than one statement", statement: domain.SQLStatementDelete,
		},
		{
			name: "SQL の動きを流せない DB の種類", dialect: domain.Dialect("oracle"), sql: "UPDATE a SET b = 1",
			want: "dialect oracle", statement: domain.SQLStatementUpdate,
		},
		{
			name: "INSERT", sql: "INSERT INTO a VALUES (1)",
			want: "not a plain SELECT", statement: domain.SQLStatementOther,
		},
		{
			name: "WITH で始まる SELECT", sql: "WITH x AS (UPDATE a SET b = 1 RETURNING *) SELECT * FROM x",
			want: "not a plain SELECT", statement: domain.SQLStatementSelect,
		},
		{
			name: "括弧で始まる SELECT", sql: "(SELECT 1) UNION (SELECT 2)",
			want: "not a plain SELECT", statement: domain.SQLStatementSelect,
		},
		{
			name: "CTE の名前が update の SELECT", sql: "WITH update AS (SELECT 42 AS n) SELECT n FROM update",
			want: "not a plain SELECT", statement: domain.SQLStatementSelect,
		},
		{
			name: "2 つ目の CTE の名前が delete の SELECT",
			sql:  "WITH a AS (SELECT 1), delete AS (SELECT 2) SELECT * FROM delete",
			want: "not a plain SELECT", statement: domain.SQLStatementSelect,
		},
		{
			name: "列の名前を付けた再帰の CTE の名前が update の SELECT",
			sql: "WITH RECURSIVE update(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM update WHERE n < 3) " +
				"SELECT n FROM update",
			want: "not a plain SELECT", statement: domain.SQLStatementSelect,
		},
		{
			name: "MATERIALIZED の CTE の名前が update で、本体が括弧で始まる SELECT",
			sql:  "WITH update AS NOT MATERIALIZED (SELECT 1 AS n) (SELECT n FROM update)",
			want: "not a plain SELECT", statement: domain.SQLStatementSelect,
		},
		{
			name: "SEARCH の後の SET は UPDATE の SET でない",
			sql: "WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM t WHERE n < 3) " +
				"SEARCH DEPTH FIRST BY n SET ord SELECT n FROM t",
			want: "not a plain SELECT", statement: domain.SQLStatementSelect,
		},
		{
			name: "CYCLE の後に本体の DELETE",
			sql: "WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM t WHERE n < 3) " +
				"CYCLE n SET looped USING path DELETE FROM orders",
			want: "not a plain SELECT", statement: domain.SQLStatementDelete,
		},
		{
			name: "CTE の名前が insert の UPDATE", sql: "WITH insert AS (SELECT 1) UPDATE orders SET a = 1",
			want: "not a plain SELECT", statement: domain.SQLStatementUpdate,
		},
		{
			name: "CTE の後に本体が無い", sql: "WITH update AS (SELECT 1)",
			want: "not a plain SELECT", statement: domain.SQLStatementOther,
		},
		{
			name: "UPDATE … FROM の RIGHT JOIN は、JOIN がカンマより先に結び付くので、対象との結合の段階を作れない",
			sql:  "UPDATE t SET v = b.label FROM a RIGHT JOIN b ON a.id = b.id WHERE t.id = b.id",
			want: "RIGHT JOIN", statement: domain.SQLStatementUpdate,
		},
		{
			name: "DELETE … USING の、先頭でない木の FULL OUTER JOIN",
			sql:  "DELETE FROM t USING x, a FULL OUTER JOIN b ON a.id = b.id WHERE t.id = b.id",
			want: "FULL JOIN", statement: domain.SQLStatementDelete,
		},
		{
			name: "NATURAL RIGHT JOIN", sql: "UPDATE t SET v = 1 FROM a NATURAL RIGHT JOIN b WHERE t.id = b.id",
			want: "RIGHT JOIN", statement: domain.SQLStatementUpdate,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dialect := tt.dialect
			if dialect == "" {
				dialect = domain.DialectPostgres
			}

			plan := domain.PlanSQLStages(dialect, domain.SQLMode{}, tt.sql, nil)

			err := plan.Unsplit()
			if !errors.Is(err, domain.ErrSQLStageUnsupported) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("unsplit = %v, want %v with %q", err, domain.ErrSQLStageUnsupported, tt.want)
			}

			if plan.Statement() != tt.statement {
				t.Errorf("statement = %s, want %s", plan.Statement(), tt.statement)
			}
		})
	}
}

var (
	targetCols   = []string{"id", "customer_id", "status", "erv:end"}
	customerCols = []string{"id", "tenant_id", "erv:end"}
	targetRows   = []string{"101|11|placed", "102|11|placed", "103|12|placed", "105|13|placed"}
	customerRows = []string{"11|7", "12|7", "13|9"}
)

func TestCollectSQLStagesRowChange(t *testing.T) {
	t.Parallel()

	joined := slices.Concat(targetCols, customerCols)
	both := slices.Concat(targetCols, targetCols)

	tests := []struct {
		name    string
		sql     string
		results func(t *testing.T) [][]domain.SQLQueryResult
		// stages は describeSourceRows の形。cards は、最後の段階のカード（describeCards の形）。
		stages []string
		cards  []string
		// changed は、結果のカードの書き換えた行の「書き換える前の値の最初の列:変わった列」。
		changed string
	}{
		{
			name: "UPDATE … FROM は、書き換えた行を条件の段階の行と照らし合わせる",
			sql:  billSQL,
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					readBoth(t),
					{result(t, joined, pairs([]int{0, 1, 2, 3}, []int{0, 1, 2})...)},
					{result(t, joined, slices.Concat(
						pairs([]int{0, 1}, []int{0}), pairs([]int{2}, []int{1}), pairs([]int{3}, []int{2}))...)},
					{result(t, joined, slices.Concat(pairs([]int{0, 1}, []int{0}), pairs([]int{2}, []int{1}))...)},
					{
						result(t, both, bill("101", "102", "103")...),
						result(t, targetCols, read(append(billedRows("101", "102", "103"), targetRows[3])...)...),
					},
				}
			},
			stages: []string{
				"[[0 -1] [1 -1] [2 -1] [3 -1]] [[-1 0] [-1 1] [-1 2]]",
				"[[0 0] [0 1] [0 2] [1 0] [1 1] [1 2] [2 0] [2 1] [2 2] [3 0] [3 1] [3 2]]",
				"[[0 0] [1 0] [2 1] [3 2]] × [1/0/1 101 condition c.id = o.customer_id, " +
					"1/0/2 101 condition c.id = o.customer_id, 1/0/4 102 condition c.id = o.customer_id, " +
					"1/0/5 102 condition c.id = o.customer_id, 1/0/6 103 condition c.id = o.customer_id, " +
					"1/0/8 103 condition c.id = o.customer_id, 1/0/9 105 condition c.id = o.customer_id, " +
					"1/0/10 105 condition c.id = o.customer_id]",
				"[[0 0] [1 0] [2 1]] × [2/0/3 105 condition c.tenant_id = $1]",
				"[[0 -1] [1 -1] [2 -1]]",
			},
			cards:   []string{"read 101^ 102^ 103^ 105-", "read 11 12 13-", "result 101^ 102^ 103^ 105"},
			changed: "101:2 102:2 103:2",
		},
		{
			name: "FROM の相手が 2 つある対象の行も、書き換えるのは 1 回",
			sql:  "UPDATE orders o SET status = 'billed' FROM customers c WHERE c.tenant_id = 7",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					readBoth(t),
					{result(t, joined, pairs([]int{0, 1, 2, 3}, []int{0, 1, 2})...)},
					{result(t, joined, pairs([]int{0, 1, 2, 3}, []int{0, 1})...)},
					{
						result(t, both, bill("101", "102", "103", "105")...),
						result(t, targetCols, read(billedRows("101", "102", "103", "105")...)...),
					},
				}
			},
			cards:   []string{"read 101^ 102^ 103^ 105^", "read 11 12 13-", "result 101^ 102^ 103^ 105^"},
			changed: "101:2 102:2 103:2 105:2",
		},
		{
			name: "DELETE は、消した行を読む行のカードと結果のカードに残す",
			sql:  "DELETE FROM orders o WHERE o.customer_id = 11",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, targetCols, read(targetRows...)...)},
					{result(t, targetCols, read(targetRows[:2]...)...)},
					{
						result(t, targetCols, returned(targetRows[:2]...)...),
						result(t, targetCols, read(targetRows[2:]...)...),
					},
				}
			},
			stages: []string{
				"[[0] [1] [2] [3]]",
				"[[0] [1]] × [0/0/2 103 condition o.customer_id = 11, 0/0/3 105 condition o.customer_id = 11]",
				"[[0] [1]]",
			},
			cards: []string{"read 101! 102! 103- 105-", "result 101! 102! 103 105"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, params(2))
			results := tt.results(t)
			changed := len(results[len(results)-1][0].Rows())

			stages, err := domain.CollectSQLStages(plan, command(t, changed), results)
			if err != nil {
				t.Fatal(err)
			}

			if got := describeSourceRows(stages); tt.stages != nil && !slices.Equal(got, tt.stages) {
				t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.stages, "\n"))
			}

			checkChangedCards(t, stages, tt.cards, tt.changed)
		})
	}
}

// 書き換えた行の値が書き換える前と違う列だけを、変わった列にする。書き換えた後のカードの値は書き換えた後の値。
func TestSQLStagesCardsUpdatedValues(t *testing.T) {
	t.Parallel()

	sql := "UPDATE orders o SET status = o.status, customer_id = 12 WHERE o.id = 101"
	plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, nil)
	results := [][]domain.SQLQueryResult{
		{result(t, targetCols, read(targetRows...)...)},
		{result(t, targetCols, read(targetRows[0])...)},
		{
			result(t, slices.Concat(targetCols, targetCols), returned("101|11|placed>101|12|placed")...),
			result(t, targetCols, read(slices.Concat([]string{"101|12|placed"}, targetRows[1:])...)...),
		},
	}

	stages, err := domain.CollectSQLStages(plan, command(t, 1), results)
	if err != nil {
		t.Fatal(err)
	}

	row := stages.Cards(2, 10)[1].Rows()[0]

	var after, before []string
	for _, v := range row.Values() {
		after = append(after, text(v))
	}

	for _, v := range row.Before() {
		before = append(before, text(v))
	}

	if want := []string{"101", "12", "placed"}; !slices.Equal(after, want) ||
		!slices.Equal(before, []string{"101", "11", "placed"}) || !slices.Equal(row.Changed(), []int{1}) {
		t.Errorf("row = %v before %v changed %v, want %v before [101 11 placed] changed [1]",
			after, before, row.Changed(), want)
	}
}

func TestCollectSQLStagesRowChangeMismatch(t *testing.T) {
	t.Parallel()

	sql := "UPDATE orders o SET status = 'billed' WHERE o.customer_id = 11"
	both := slices.Concat(targetCols, targetCols)
	billed := func(r string) string { return r + ">" + strings.Replace(r, "placed", "billed", 1) }

	tests := []struct {
		name     string
		columns  []string
		returned []string
	}{
		{name: "条件の段階の行より少ない", columns: both, returned: returned(billed(targetRows[0]))},
		{
			name: "条件の段階に無い行を書き換えた", columns: both,
			returned: returned(billed(targetRows[0]), billed(targetRows[1]), billed(targetRows[2])),
		},
		{
			name: "読む段階に無い行", columns: both,
			returned: returned(billed(targetRows[0]), billed("102|11|draft")),
		},
		{
			name: "同じ行を 2 回書き換えた", columns: both,
			returned: returned(billed(targetRows[0]), billed(targetRows[0])),
		},
		{name: "区切りが足りない", columns: targetCols, returned: returned(targetRows[0], targetRows[1])},
		{
			name: "列が対象と違う", columns: slices.Concat(targetCols, []string{"x", "erv:end"}),
			returned: returned(targetRows[0]+">1", targetRows[1]+">1"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, nil)
			results := [][]domain.SQLQueryResult{
				{result(t, targetCols, read(targetRows...)...)},
				{result(t, targetCols, read(targetRows[:2]...)...)},
				{result(t, tt.columns, tt.returned...), result(t, targetCols, read(targetRows...)...)},
			}

			if _, err := domain.CollectSQLStages(plan, command(t, len(tt.returned)), results); !errors.Is(
				err, domain.ErrSQLStageMismatch) {
				t.Errorf("err = %v, want %v", err, domain.ErrSQLStageMismatch)
			}
		})
	}
}

// 書き換えた行の数が、元の UPDATE が書き換えた行の数と違えば、段階の SQL を流し直して結果が変わったので、誤りにする。
func TestCollectSQLStagesRowChangeCount(t *testing.T) {
	t.Parallel()

	sql := "UPDATE orders o SET status = 'billed' WHERE nextval('s') > 1"
	results := [][]domain.SQLQueryResult{
		{result(t, targetCols, read(targetRows[0])...)},
		{result(t, targetCols, read(targetRows[0])...)},
		{
			result(t, slices.Concat(targetCols, targetCols), bill("101")...),
			result(t, targetCols, read(billedRows("101")...)...),
		},
	}

	tests := []struct {
		name     string
		affected int
		want     error
	}{
		{name: "元の UPDATE は 0 行を書き換えた", affected: 0, want: domain.ErrSQLStageMismatch},
		{name: "元の UPDATE も 1 行を書き換えた", affected: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, nil)
			if _, err := domain.CollectSQLStages(plan, command(t, tt.affected), results); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

// 全く同じ値の対象の行は、一部だけを書き換えた・消したか、別々の値に書き換えたなら、どの行か見分けられないので誤りにする。
// 全部を同じ値に書き換えたなら、どの行でも同じなので分ける。
func TestCollectSQLStagesRowChangeIdentical(t *testing.T) {
	t.Parallel()

	cols := []string{"v", "erv:end"}
	both := slices.Concat(cols, cols)

	tests := []struct {
		name     string
		sql      string
		filtered []string
		columns  []string
		returned []string
		// after は、書き換えた・消した後に読み直した表。cards は、最後の段階のカード。nil なら ErrSQLStageMismatch。
		after []string
		cards []string
	}{
		{
			name: "一部だけを書き換えた", sql: "UPDATE t SET v = 9 WHERE t.ctid = '(0,2)'::tid",
			filtered: read("0"), columns: both, returned: returned("0>9"), after: read("0", "9"),
		},
		{
			name: "一部だけを消した", sql: "DELETE FROM t WHERE t.ctid = '(0,1)'::tid",
			filtered: read("0"), columns: cols, returned: returned("0"), after: read("0"),
		},
		{
			name: "全部を別々の値に書き換えた", sql: "UPDATE t SET v = nextval('s') WHERE t.v = 0",
			filtered: read("0", "0"), columns: both, returned: returned("0>8", "0>9"), after: read("8", "9"),
		},
		{
			name: "全部を同じ値に書き換えた", sql: "UPDATE t SET v = 9 WHERE t.v = 0",
			filtered: read("0", "0"), columns: both, returned: returned("0>9", "0>9"), after: read("9", "9"),
			cards: []string{"read 0^ 0^", "result 9^ 9^"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)
			results := [][]domain.SQLQueryResult{
				{result(t, cols, read("0", "0")...)},
				{result(t, cols, tt.filtered...)},
				{result(t, tt.columns, tt.returned...), result(t, cols, tt.after...)},
			}

			stages, err := domain.CollectSQLStages(plan, command(t, len(tt.returned)), results)
			if tt.cards == nil {
				if !errors.Is(err, domain.ErrSQLStageMismatch) {
					t.Errorf("err = %v, want %v", err, domain.ErrSQLStageMismatch)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got := describeCards(stages.Cards(2, 10)); !slices.Equal(got, tt.cards) {
				t.Errorf("cards = %q, want %q", got, tt.cards)
			}
		})
	}
}

// 書き換えた・消した後に読み直した対象の表が、読む行から消した行を除き、書き換えた行を後の値にした表と違えば、
// 文が直に対象にしなかった行（自己参照の外部キーの CASCADE・AFTER のトリガー）も変わったので、誤りにする（#12）。
// 行の順は比べない。
func TestCollectSQLStagesRowChangeAfterTable(t *testing.T) {
	t.Parallel()

	both := slices.Concat(targetCols, targetCols)

	tests := []struct {
		name     string
		sql      string
		filtered []string
		columns  []string
		returned []string
		// after は、読み直した表の結果。nil なら読み直しの結果が無い。
		after []domain.SQLQueryResult
		want  error
	}{
		{
			name: "書き換えた後の表が合う（行の順は違う）", sql: "UPDATE orders o SET status = 'billed' WHERE o.id = 101",
			filtered: read(targetRows[0]), columns: both, returned: bill("101"),
			after: []domain.SQLQueryResult{
				result(t, targetCols, read(slices.Concat(targetRows[1:], billedRows("101"))...)...),
			},
		},
		{
			name: "自己参照の CASCADE で、対象にしなかった行も消えた", sql: "DELETE FROM orders o WHERE o.id = 101",
			filtered: read(targetRows[0]), columns: targetCols, returned: returned(targetRows[0]),
			after: []domain.SQLQueryResult{result(t, targetCols, read(targetRows[2:]...)...)},
			want:  domain.ErrSQLStageMismatch,
		},
		{
			name: "AFTER のトリガーが、対象にしなかった行も書き換えた", sql: "UPDATE orders o SET status = 'billed' WHERE o.id = 101",
			filtered: read(targetRows[0]), columns: both, returned: bill("101"),
			after: []domain.SQLQueryResult{
				result(t, targetCols, read(slices.Concat(billedRows("101", "102"), targetRows[2:])...)...),
			},
			want: domain.ErrSQLStageMismatch,
		},
		{
			name: "読み直した表の列が対象と違う", sql: "DELETE FROM orders o WHERE o.id = 101",
			filtered: read(targetRows[0]), columns: targetCols, returned: returned(targetRows[0]),
			after: []domain.SQLQueryResult{result(t, customerCols, read(customerRows...)...)},
			want:  domain.ErrSQLStageMismatch,
		},
		{
			name: "読み直した表が無い", sql: "DELETE FROM orders o WHERE o.id = 101",
			filtered: read(targetRows[0]), columns: targetCols, returned: returned(targetRows[0]),
			want: domain.ErrSQLStageMismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)
			results := [][]domain.SQLQueryResult{
				{result(t, targetCols, read(targetRows...)...)},
				{result(t, targetCols, tt.filtered...)},
				slices.Concat([]domain.SQLQueryResult{result(t, tt.columns, tt.returned...)}, tt.after),
			}

			if _, err := domain.CollectSQLStages(plan, command(t, 1), results); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

// 段階に分けなかった UPDATE・DELETE の元の文の結果は、書き換えた・消した行ではないので、カードも行数も出さない。
// 行を返さない INSERT・MERGE も、結果の行が無いのは行を返さないからなので、カードも行数も出さない（#12）。
// 文の種類は WITH の本体で決めるので、CTE の名前が update の SELECT は、結果のカードと行数を出す。
func TestWholeSQLStagesRowChange(t *testing.T) {
	t.Parallel()

	n := []string{"n"}

	tests := []struct {
		name string
		sql  string
		// cols は、元の SQL の結果の列。行を返さない文（RETURNING の無い INSERT など）では nil。
		cols  []string
		rows  []string
		cards []string
		count int
	}{
		{name: "UPDATE", sql: "UPDATE orders SET a = 1 RETURNING *", cols: n, rows: []string{"1"}, count: -1},
		{name: "WITH で始まる DELETE", sql: "WITH x AS (SELECT 1) DELETE FROM orders", count: -1},
		{
			name: "CTE の名前が update の SELECT", sql: "WITH update AS (SELECT 42 AS n) SELECT n FROM update",
			cols: n, rows: []string{"42"}, cards: []string{"result 42"}, count: 1,
		},
		{name: "行を返さない INSERT", sql: "INSERT INTO orders (id) VALUES (1), (2)", count: -1},
		{
			name:  "行を返さない MERGE",
			sql:   "MERGE INTO orders o USING src s ON o.id = s.id WHEN NOT MATCHED THEN INSERT VALUES (s.id)",
			count: -1,
		},
		{
			name: "RETURNING のある INSERT は、返した行を出す", sql: "INSERT INTO orders (id) VALUES (1) RETURNING id",
			cols: n, rows: []string{"1"}, cards: []string{"result 1"}, count: 1,
		},
		{
			name: "行を返す SHOW", sql: "SHOW server_version",
			cols: n, rows: []string{"18.7"}, cards: []string{"result 18.7"}, count: 1,
		},
		{
			name: "行の無い SELECT は 0 行", sql: "SELECT 1 AS n WHERE false UNION SELECT 2 WHERE false",
			cols: n, cards: []string{"result"}, count: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)

			stages, err := domain.CollectSQLStages(plan, result(t, tt.cols, tt.rows...), nil)
			if err != nil {
				t.Fatal(err)
			}

			if got := describeCards(stages.Cards(0, 10)); !slices.Equal(got, tt.cards) {
				t.Errorf("cards = %q, want %q", got, tt.cards)
			}

			n, ok := stages.ResultRowCount()
			if ok != (tt.count >= 0) || ok && n != tt.count {
				t.Errorf("result rows = %d %v, want %d", n, ok, tt.count)
			}
		})
	}
}

// describeChanged は、カードの書き換えた行ごとに「書き換える前の値の最初の列:変わった列の番号」を返す。
func describeChanged(card domain.SQLCard) string {
	var out []string

	for _, r := range card.Rows() {
		if r.State() != domain.SQLRowUpdated {
			if len(r.Before()) > 0 || len(r.Changed()) > 0 {
				out = append(out, "unexpected before")
			}

			continue
		}

		changed := make([]string, 0, len(r.Changed()))
		for _, c := range r.Changed() {
			changed = append(changed, strconv.Itoa(c))
		}

		out = append(out, text(r.Before()[0])+":"+strings.Join(changed, ","))
	}

	return strings.Join(out, " ")
}

// pairs は、対象の行 orders と取引先の行 customers の組を、結合の段階の行（区切りの列は 1）にする。
func pairs(orders, customers []int) []string {
	var out []string

	for _, o := range orders {
		for _, c := range customers {
			out = append(out, targetRows[o]+"|1|"+customerRows[c]+"|1")
		}
	}

	return out
}

// returned は、RETURNING の行。UPDATE なら書き換える前と後の行、DELETE なら書き換える前の行に、区切りの列を足す。
func returned(rows ...string) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, strings.ReplaceAll(r, ">", "|NULL|")+"|NULL")
	}

	return out
}

// describeRowChangePlan は、段階ごとの「種類 行 句」と、最後の段階の SQL とパラメータを返す。
func describeRowChangePlan(plan domain.SQLStagePlan) ([]string, string, []string) {
	stages := plan.Stages()

	got := make([]string, 0, len(stages))
	for _, s := range stages {
		got = append(got, fmt.Sprintf("%s %d-%d %s", s.Kind(), s.Lines().First(), s.Lines().Last(), s.Clause()))
	}

	q := stages[len(stages)-1].Queries()[0]

	var ps []string
	for _, p := range q.Params() {
		ps = append(ps, p.Text())
	}

	return got, q.SQL(), ps
}

// readBoth は、対象の orders と customers を読む段階の結果。
func readBoth(t *testing.T) []domain.SQLQueryResult {
	t.Helper()

	return []domain.SQLQueryResult{
		result(t, targetCols, read(targetRows...)...), result(t, customerCols, read(customerRows...)...),
	}
}

// bill は、id の注文の状態を billed に書き換えた RETURNING の行を返す。
func bill(ids ...string) []string {
	var rows []string

	for _, r := range targetRows {
		if slices.Contains(ids, r[:3]) {
			rows = append(rows, r+">"+strings.Replace(r, "placed", "billed", 1))
		}
	}

	return returned(rows...)
}

// billedRows は、targetRows を読む順に並べ、id の注文の状態を billed に書き換えた行を返す。ほかの id の行は除く。
func billedRows(ids ...string) []string {
	var rows []string

	for _, r := range targetRows {
		if slices.Contains(ids, r[:3]) {
			rows = append(rows, strings.Replace(r, "placed", "billed", 1))
		}
	}

	return rows
}

// checkChangedCards は、最後の段階の行の数が結果の行数になることと、最後の段階のカードを確かめる。
func checkChangedCards(t *testing.T, stages domain.SQLStages, want []string, changed string) {
	t.Helper()

	last := len(stages.Stages()) - 1

	n := len(stages.Stages()[last].Sets()[0].Rows())
	if got, ok := stages.ResultRowCount(); !ok || got != n {
		t.Errorf("result rows = %d %v, want %d", got, ok, n)
	}

	cards := stages.Cards(last, 10)
	if got := describeCards(cards); !slices.Equal(got, want) {
		t.Errorf("cards =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if got := describeChanged(cards[len(cards)-1]); got != changed {
		t.Errorf("changed = %q, want %q", got, changed)
	}
}

// checkUsedColumns は、最後の段階の列（「項目.列」）と、項目ごとの「別名:使う列」を確かめる。
func checkUsedColumns(t *testing.T, plan domain.SQLStagePlan, wantColumns string, wantUsed []string) {
	t.Helper()

	used, columns := describeColumns(t, plan)
	if columns[len(columns)-1] != wantColumns || !slices.Equal(used, wantUsed) {
		t.Errorf("columns = %q, used = %q; want %q, %q", columns[len(columns)-1], used, wantColumns, wantUsed)
	}
}

// command は、行を返さず、affected 行を書き換えた・消した UPDATE・DELETE の結果。
func command(t *testing.T, affected int) domain.SQLQueryResult {
	t.Helper()

	res, err := domain.NewSQLCommandResult(nil, nil, int64(affected))
	if err != nil {
		t.Fatal(err)
	}

	return res
}
