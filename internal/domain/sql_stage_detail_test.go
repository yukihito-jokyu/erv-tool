package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestPlanSQLStagesDetail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		// want は、段階ごとの「種類 行 使う項目 並べ方」。
		want []string
		// used は、項目ごとの「別名:使う列」。columns は、段階ごとの句が使う列（「項目.列」）。used が nil なら確かめない。
		used    []string
		columns []string
	}{
		{
			name: "デザインの SQL",
			sql:  designSQL,
			want: []string{
				"read 2-3 [] -", "join 3-3 [] -", "filter 4-4 [1] -", "filter 5-5 [0] -", "group 6-6 [] -",
				"order 7-7 [] total desc/10/",
			},
		},
		{
			name: "別名の無い表と、別名を付けない列と、副問い合わせのある条件",
			sql: "SELECT a.id\nFROM a, b\nWHERE a.id = b.id AND k = 1\n" +
				"  AND EXISTS (SELECT 1 FROM b x WHERE x.id = a.id)\nORDER BY a.id, b.id DESC OFFSET 1",
			want: []string{
				"read 2-2 [] -", "join 2-2 [] -", "filter 3-3 [0 1] -", "filter 3-3 [] -", "filter 4-4 [] -",
				"select 1-1 [] -", "order 5-5 [] a.id asc,b.id desc//1",
			},
		},
		{
			name: "WITH で始まる副問い合わせと、括弧を重ねた副問い合わせの中の別名を、外の項目と取り違えない",
			sql: "SELECT a.id FROM a\nWHERE EXISTS (WITH x(id) AS (VALUES (20)) SELECT 1 FROM x a WHERE a.id = 20)\n" +
				"  AND EXISTS (((WITH x(id) AS (VALUES (1)) TABLE x)) EXCEPT SELECT a.id FROM b a)",
			want: []string{"read 1-1 [] -", "filter 2-2 [] -", "filter 3-3 [] -", "select 1-1 [] -"},
		},
		{
			name: "角括弧・文字列・引用符の名前の中のカンマで並べ方を分けない",
			sql:  `SELECT t.id FROM t ORDER BY ARRAY[[t.id, -t.id]] DESC, t."a,b" || ',', t.k`,
			want: []string{
				"read 1-1 [] -", "select 1-1 [] -",
				`order 1-1 [] ARRAY[[t.id, -t.id]] desc,t."a,b" || ',' asc,t.k asc//`,
			},
		},
		{
			name: "LIMIT ALL・LIMIT NULL・OFFSET NULL は、上限なし・読み飛ばしなしにする",
			sql:  "SELECT t.id FROM t ORDER BY t.id LIMIT ALL OFFSET NULL",
			want: []string{"read 1-1 [] -", "select 1-1 [] -", "order 1-1 [] t.id asc//"},
		},
		{
			name: "LIMIT NULL の後の OFFSET は件数にする",
			sql:  "SELECT t.id FROM t ORDER BY t.id LIMIT null OFFSET 2",
			want: []string{"read 1-1 [] -", "select 1-1 [] -", "order 1-1 [] t.id asc//2"},
		},
		{
			name: "数でない LIMIT は読まない",
			sql:  "SELECT t.id FROM t ORDER BY t.id LIMIT $1",
			want: []string{"read 1-1 [] -", "select 1-1 [] -", "order 1-1 [] ?"},
		},
		{
			name: "数でない OFFSET は読まない",
			sql:  "SELECT t.id FROM t ORDER BY t.id OFFSET (SELECT 1)",
			want: []string{"read 1-1 [] -", "select 1-1 [] -", "order 1-1 [] ?"},
		},
		{
			name: "NULLS のある並べ方は読まない",
			sql:  "SELECT a.id FROM a ORDER BY a.id NULLS FIRST LIMIT 2",
			want: []string{"read 1-1 [] -", "select 1-1 [] -", "order 1-1 [] ?"},
		},
		{
			name: "副問い合わせを JOIN しても、ON の句が使う列を拾う",
			sql: "SELECT o.id, s.name\nFROM orders o\n" +
				"JOIN (SELECT id, customer_id, name FROM customers) s ON s.customer_id = o.customer_id",
			want:    []string{"read 2-3 [] -", "join 3-3 [] -", "select 1-1 [] -"},
			used:    []string{"o:id,customer_id", "s:name,customer_id"},
			columns: []string{"", "1.customer_id,0.customer_id", ""},
		},
		{
			name:    "FROM の関数の引数が使う列は、結合の段階の列にする",
			sql:     "SELECT o.id, g\nFROM orders o\nJOIN LATERAL generate_series(1, o.n) g ON true",
			want:    []string{"read 2-3 [] -", "join 3-3 [] -", "select 1-1 [] -"},
			used:    []string{"o:id,n", "g:"},
			columns: []string{"", "0.n", ""},
		},
		{
			name:    "スキーマ名が別の項目の別名と同じでも、表の名前を列と読まない",
			sql:     "SELECT o.id, c.id\nFROM orders o\nJOIN o.customers c ON c.id = 1",
			want:    []string{"read 2-3 [] -", "join 3-3 [] -", "select 1-1 [] -"},
			used:    []string{"o:id", "c:id"},
			columns: []string{"", "1.id", ""},
		},
		{
			name: "カンマで並べた項目と ONLY の後のスキーマ名も、別名の列と読まない",
			sql:  "SELECT o.id\nFROM orders o, ONLY o.items i, o.notes\nWHERE i.id = o.id",
			want: []string{
				"read 2-2 [] -", "join 2-2 [] -", "join 2-2 [] -", "filter 3-3 [0 1] -", "select 1-1 [] -",
			},
			used:    []string{"o:id", "i:id", ":"},
			columns: []string{"", "", "", "1.id,0.id", ""},
		},
		{
			name:    "3 つつないだ schema.table.列は、別名の無い項目の列にする（#107）",
			sql:     "SELECT public.orders.id\nFROM public.orders\nWHERE public.orders.status = 'placed'",
			want:    []string{"read 2-2 [] -", "filter 3-3 [0] -", "select 1-1 [] -"},
			used:    []string{":id,status"},
			columns: []string{"", "0.status", ""},
		},
		{
			name: "型付きの文字列・CAST の型・列の定義の型の名前は、別名と同じ綴りでも列にしない（#107）",
			sql: "SELECT pg_catalog.id, g.n\nFROM lt pg_catalog, json_to_record('{}') AS g(n pg_catalog.int4)\n" +
				"WHERE pg_catalog.id = pg_catalog.int8 '101' AND pg_catalog.id = CAST('1' AS pg_catalog.int8)",
			want: []string{
				"read 2-2 [] -", "join 2-2 [] -", "filter 3-3 [0] -", "filter 3-3 [0] -", "select 1-1 [] -",
			},
			used:    []string{"pg_catalog:id", "g:n"},
			columns: []string{"", "", "0.id", "0.id", ""},
		},
		{
			name: "副問い合わせの FROM の名前と、副問い合わせの中で定めた同じ別名の列は、外の項目の列にしない（#107）",
			sql: "SELECT o.id\nFROM orders o\nWHERE EXISTS (SELECT 1 FROM o.items i WHERE i.id = o.id)\n" +
				"  AND EXISTS (SELECT 1 FROM items o WHERE o.order_id = 1)",
			want:    []string{"read 2-2 [] -", "filter 3-3 [] -", "filter 4-4 [] -", "select 1-1 [] -"},
			used:    []string{"o:id"},
			columns: []string{"", "", "", ""},
		},
		{
			name: "FROM を読めない副問い合わせの中の「別名.列」は、外の項目の列にしない（#107）",
			sql: "SELECT o.id\nFROM orders o\n" +
				"WHERE EXISTS (SELECT 1 FROM items o TABLESAMPLE BERNOULLI (100) WHERE o.order_id = 1)",
			want:    []string{"read 2-2 [] -", "filter 3-3 [] -", "select 1-1 [] -"},
			used:    []string{"o:id"},
			columns: []string{"", "", ""},
		},
		{
			name: "WITH の後の TABLE の名前は、別名と同じ綴りでも列にしない（#107）",
			sql: "SELECT s.id\nFROM lt s\n" +
				"WHERE EXISTS (SELECT 1 FROM (WITH w AS (SELECT 1) TABLE s.lt) q WHERE q.id = 1)",
			want:    []string{"read 2-2 [] -", "filter 3-3 [] -", "select 1-1 [] -"},
			used:    []string{"s:id"},
			columns: []string{"", "", ""},
		},
		{
			name: "先頭の腕を括弧で囲んだ集合演算の、後ろの腕で定めた別名の列は使う列にしない（#107）",
			sql: "SELECT o.id\nFROM orders o\n" +
				"WHERE EXISTS ((SELECT 1) UNION ALL SELECT 1 FROM items o WHERE o.order_id = 1)",
			want:    []string{"read 2-2 [] -", "filter 3-3 [] -", "select 1-1 [] -"},
			used:    []string{"o:id"},
			columns: []string{"", "", ""},
		},
		{
			name: "RETURNING の後ろの型の名前は、別名と同じ綴りでも使う列・条件の列にしない（#107）",
			sql: "SELECT o.id\nFROM orders o, dso pg_catalog\n" +
				`WHERE o.id = json_value('{"n":101}', '$.n' RETURNING pg_catalog.int8)`,
			want:    []string{"read 2-2 [] -", "join 2-2 [] -", "filter 3-3 [0] -", "select 1-1 [] -"},
			used:    []string{"o:id", "pg_catalog:"},
			columns: []string{"", "", "0.id", ""},
		},
		{
			name: "外の同じ表を指しうる「schema.table.列」は、使う列にしない（#107）",
			sql: "SELECT lt.id\nFROM s.lt\n" +
				"WHERE EXISTS (SELECT 1 FROM lt WHERE lt.id = s.lt.id)",
			want:    []string{"read 2-2 [] -", "filter 3-3 [] -", "select 1-1 [] -"},
			used:    []string{":id"},
			columns: []string{"", "", ""},
		},
		{
			name: "表の名前の columns の後ろのカンマの後の「別名.列」は、COLUMNS の並びの型にしない（#107）",
			sql:  "SELECT c.a\nFROM information_schema.columns c\nORDER BY c.a, CASE c.b WHEN 1 THEN 0 END",
			want: []string{
				"read 2-2 [] -", "select 1-1 [] -", "order 3-3 [] c.a asc,CASE c.b WHEN 1 THEN 0 END asc//",
			},
			used:    []string{"c:a,b"},
			columns: []string{"", "", ""},
		},
		{
			name:    "表に付けた列の別名は元の表の列に戻せないので、使う列・条件の列にしない（#107）",
			sql:     "SELECT o.id\nFROM orders AS o (a, b)\nWHERE o.b = 'placed'",
			want:    []string{"read 2-2 [] -", "filter 3-3 [] -", "select 1-1 [] -"},
			used:    []string{"o:id"},
			columns: []string{"", "", ""},
		},
		{
			name: "列の別名の並びに無い列は、元の表の列なので使う列・条件の列にする（#107）",
			sql:  "SELECT o.a\nFROM orders AS o (a)\nWHERE o.a = 1 AND o.status = 'placed'",
			want: []string{
				"read 2-2 [] -", "filter 3-3 [] -", "filter 3-3 [0] -", "select 1-1 [] -",
			},
			used:    []string{"o:status"},
			columns: []string{"", "", "0.status", ""},
		},
		{
			name: "分けない SQL は前後の空白を除いた行",
			sql:  "\nSELECT 1\nUNION SELECT 2\n",
			want: []string{"whole 2-3 [] -"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, tt.sql, params(1))

			if got := describePlanned(plan); !slices.Equal(got, tt.want) {
				t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}

			if tt.used == nil {
				return
			}

			if used, columns := describeColumns(t, plan); !slices.Equal(used, tt.used) ||
				!slices.Equal(columns, tt.columns) {
				t.Errorf("used columns = %q, clause columns = %q, want %q, %q", used, columns, tt.used, tt.columns)
			}
		})
	}
}

func TestSQLStagesCards(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(domain.DialectPostgres, designSQL, params(1))
	results := designResults(t)

	stages, err := domain.CollectSQLStages(plan, results[5][1], results)
	if err != nil {
		t.Fatal(err)
	}

	// カードごとに「種類 行…」。行は最初の値に、条件に合うなら +、途中でできたなら *、対象外なら -、
	// 外れたなら ×理由 を付ける。
	tests := []struct {
		stage int
		limit int
		want  []string
	}{
		{0, 10, []string{"read 101 102 103 104 105 106", "read 11 12 13"}},
		{1, 10, []string{
			"read 101 102 103 104×no-partner 105 106", "read 11 12 13",
			"middle 101* 102* 103* 105* 106*",
		}},
		{2, 10, []string{
			"read 101 102 103 104×no-partner 105- 106", "read 11+ 12+ 13-",
			"middle 101+ 102+ 103+ 106+ 105×condition",
		}},
		{3, 10, []string{
			"read 101+ 102+ 103+ 104×no-partner 105- 106-", "read 11 12 13-",
			"middle 101+ 102+ 103+ 106×condition",
		}},
		{4, 10, []string{
			"read 101 102 103 104×no-partner 105- 106-", "read 11 12 13-", "middle 北星工業* 青葉商事*",
		}},
		{5, 10, []string{
			"read 101 102 103 104×no-partner 105- 106-", "read 11 12 13-", "result 青葉商事 北星工業",
		}},
		{2, 2, []string{"read 101 102 (6)", "read 11+ 12+ (3)", "middle 101+ 102+ (5)"}},
	}

	for _, tt := range tests {
		got := describeCards(stages.Cards(tt.stage, tt.limit))
		if !slices.Equal(got, tt.want) {
			t.Errorf("stage %d limit %d cards =\n%s\nwant\n%s",
				tt.stage+1, tt.limit, strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
		}
	}

	var used []string
	for _, src := range stages.Sources() {
		used = append(used, src.Alias()+":"+strings.Join(src.Columns(), ","))
	}

	if want := []string{"o:amount,customer_id,invoiced_at", "c:name,id,tenant_id"}; !slices.Equal(used, want) {
		t.Errorf("used columns = %v, want %v", used, want)
	}

	var clauseColumns []string

	for _, st := range stages.Stages() {
		var cols []string
		for _, c := range st.Columns() {
			cols = append(cols, fmt.Sprintf("%d.%s", c.Source(), c.Name()))
		}

		clauseColumns = append(clauseColumns, strings.Join(cols, ","))
	}

	if want := []string{"", "1.id,0.customer_id", "1.tenant_id", "0.invoiced_at", "", ""}; !slices.Equal(
		clauseColumns, want) {
		t.Errorf("clause columns = %q, want %q", clauseColumns, want)
	}

	card := stages.Cards(2, 10)[2]
	dropped := card.Rows()[4]

	if dropped.Clause() != "c.tenant_id = $1" || len(dropped.Values()) != len(card.Columns()) {
		t.Errorf("dropped row = %q with %d values, want the condition and %d values",
			dropped.Clause(), len(dropped.Values()), len(card.Columns()))
	}
}

// 結合した後の結合で外れた行は、前の段階の行の値を、カードの列にそろえて出す。
func TestSQLStagesCardsAlignDroppedRows(t *testing.T) {
	t.Parallel()

	sql := "SELECT a.id FROM a JOIN b ON b.id = a.id JOIN c ON c.id = b.id"
	plan := domain.PlanSQLStages(domain.DialectPostgres, sql, nil)
	aCols, bCols, cCols := []string{"id", "erv:end"}, []string{"id", "erv:end"}, []string{"id", "erv:end"}
	results := [][]domain.SQLQueryResult{
		{result(t, aCols, "1|NULL", "2|NULL"), result(t, bCols, "1|NULL", "2|NULL"), result(t, cCols, "1|NULL")},
		{result(t, slices.Concat(aCols, bCols), "1|1|1|1", "2|1|2|1")},
		{result(t, slices.Concat(aCols, bCols, cCols), "1|1|1|1|1|1")},
		{result(t, []string{"id"}, "1")},
	}

	stages, err := domain.CollectSQLStages(plan, results[3][0], results)
	if err != nil {
		t.Fatal(err)
	}

	got := describeCards(stages.Cards(2, 10))
	want := []string{"read 1 2-", "read 1 2-", "read 1", "middle 1* 2×no-partner"}

	if !slices.Equal(got, want) {
		t.Errorf("cards =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	last := stages.Cards(2, 10)[3].Rows()[1].Values()
	if !last[2].IsNull() || last[1].Text() != "2" {
		t.Errorf("dropped values = %v, want b.id 2 and NULL for c.id", last)
	}
}

// 全部の列が NULL の行も、ほかの行と同じに、使われたか・外れたかを決める。外部結合で NULL で埋めた側と
// 見分けられない行（関数の行）は、対象外にしない。
func TestSQLStagesCardsAllNullRows(t *testing.T) {
	t.Parallel()

	aCols, bCols, gCols := []string{"v", "erv:end"}, []string{"id", "erv:end"}, []string{"g", "erv:end"}

	tests := []struct {
		name    string
		sql     string
		results func(t *testing.T) [][]domain.SQLQueryResult
		// stage は、カードを見る段階。0 なら結合の段階（1）。
		stage int
		// want は、段階 stage のカード（describeCards の形）。
		want []string
	}{
		{
			name: "INNER JOIN の ON で使われた、全部の列が NULL の行は対象外にしない",
			sql:  "SELECT a.v, b.id FROM a JOIN b ON a.v IS NULL",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, aCols, "NULL|NULL"), result(t, bCols, "1|NULL")},
					{result(t, slices.Concat(aCols, bCols), "NULL|1|1|1")},
					{result(t, []string{"v", "id"}, "NULL|1")},
				}
			},
			want: []string{"read NULL", "read 1", "middle NULL*"},
		},
		{
			name: "LEFT JOIN で相手の無い、全部の列が NULL の右の行は外れた行にする",
			sql:  "SELECT a.v FROM a LEFT JOIN b ON b.id = a.v",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, aCols, "1|NULL", "2|NULL"), result(t, bCols, "1|NULL", "NULL|NULL")},
					{result(t, slices.Concat(aCols, bCols), "1|1|1|1", "2|1|NULL|NULL")},
					{result(t, []string{"v"}, "1", "2")},
				}
			},
			want: []string{"read 1 2", "read 1 NULL×no-partner", "middle 1* 2*"},
		},
		{
			name: "RIGHT JOIN で相手の無い、全部の列が NULL の左の行は外れた行にする",
			sql:  "SELECT b.id FROM a RIGHT JOIN b ON b.id = a.v",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, aCols, "1|NULL", "NULL|NULL"), result(t, bCols, "1|NULL", "2|NULL")},
					{result(t, slices.Concat(aCols, bCols), "1|1|1|1", "NULL|NULL|2|1")},
					{result(t, []string{"id"}, "1", "2")},
				}
			},
			want: []string{"read 1 NULL×no-partner", "read 1 2", "middle 1* NULL*"},
		},
		{
			name: "関数の全部の列が NULL の行は、NULL で埋めた側と見分けられないので対象外にしない",
			sql:  "SELECT a.v, g FROM a LEFT JOIN nullif(1, 1) g ON true",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, aCols, "1|NULL"), result(t, gCols, "NULL|NULL")},
					{result(t, slices.Concat(aCols, gCols), "1|1|NULL|NULL")},
					{result(t, []string{"v", "g"}, "1|NULL")},
				}
			},
			want: []string{"read 1", "read NULL", "middle 1*"},
		},
		{
			name: "見分けられない関数の項目の行は、条件の段階で条件に合うとも対象外とも言い切らない",
			sql: "SELECT a.v, g.n FROM a LEFT JOIN generate_series(1, 3) AS g(n) ON g.n = a.v" +
				" WHERE g.n IS DISTINCT FROM 2",
			stage: 2,
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				nCols := []string{"n", "erv:end"}

				return [][]domain.SQLQueryResult{
					{result(t, aCols, "1|NULL", "2|NULL", "4|NULL"), result(t, nCols, "1|NULL", "2|NULL", "3|NULL")},
					{result(t, slices.Concat(aCols, nCols), "1|1|1|1", "2|1|2|1", "4|1|NULL|NULL")},
					{result(t, slices.Concat(aCols, nCols), "1|1|1|1", "4|1|NULL|NULL")},
					{result(t, []string{"v", "n"}, "1|1", "4|NULL")},
				}
			},
			want: []string{"read 1 2- 4", "read 1 2 3×no-partner", "middle 1+ 4+ 2×condition"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			results := tt.results(t)
			plan := domain.PlanSQLStages(domain.DialectPostgres, tt.sql, nil)

			stages, err := domain.CollectSQLStages(plan, results[len(results)-1][0], results)
			if err != nil {
				t.Fatal(err)
			}

			if got := describeCards(stages.Cards(max(tt.stage, 1), 10)); !slices.Equal(got, tt.want) {
				t.Errorf("cards =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// 結合の無い SQL の条件の段階のカード。条件で外れた行は段階の行のカードに出し、読む行のカードでは対象外にする。
// 型の名前（::schema.type・CAST(x AS schema.type)）のスキーマは、項目の別名と同じ名前でも列の別名と読まない。
func TestSQLStagesCardsFilterWithoutJoin(t *testing.T) {
	t.Parallel()

	cols := []string{"id", "erv:end"}

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "最初の条件で外れた行は、段階の行のカードに出し、読む行のカードでは対象外にする",
			sql:  "SELECT o.id FROM orders o WHERE o.id = 101",
			want: []string{"read 101+ 102-", "middle 101+ 102×condition"},
		},
		{
			name: ":: の後の型のスキーマは、項目の別名と同じ名前でも条件が使う項目にしない",
			sql:  "SELECT pg_catalog.id FROM orders AS pg_catalog WHERE id::pg_catalog.int8 = 101",
			want: []string{"read 101 102-", "middle 101+ 102×condition"},
		},
		{
			name: "CAST の AS の後の型のスキーマは、項目の別名と同じ名前でも条件が使う項目にしない",
			sql:  "SELECT pg_catalog.id FROM orders AS pg_catalog WHERE CAST(id AS pg_catalog.int8) = 101",
			want: []string{"read 101 102-", "middle 101+ 102×condition"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			results := [][]domain.SQLQueryResult{
				{result(t, cols, "101|NULL", "102|NULL")},
				{result(t, cols, "101|NULL")},
				{result(t, []string{"id"}, "101")},
			}
			plan := domain.PlanSQLStages(domain.DialectPostgres, tt.sql, nil)

			stages, err := domain.CollectSQLStages(plan, results[2][0], results)
			if err != nil {
				t.Fatal(err)
			}

			if got := describeCards(stages.Cards(1, 10)); !slices.Equal(got, tt.want) {
				t.Errorf("cards =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func describeCards(cards []domain.SQLCard) []string {
	marks := map[domain.SQLRowState]string{
		domain.SQLRowPlain: "", domain.SQLRowMatched: "+", domain.SQLRowMade: "*", domain.SQLRowExcluded: "-",
		domain.SQLRowDropped: "",
	}
	out := make([]string, 0, len(cards))

	for _, c := range cards {
		parts := []string{string(c.Kind())}

		for _, r := range c.Rows() {
			mark := marks[r.State()]
			if r.State() == domain.SQLRowDropped {
				mark = "×" + string(r.Drop())
			}

			parts = append(parts, text(r.Values()[0])+mark)
		}

		if c.Total() != len(c.Rows()) {
			parts = append(parts, fmt.Sprintf("(%d)", c.Total()))
		}

		out = append(out, strings.Join(parts, " "))
	}

	return out
}

func describeOrder(o domain.SQLOrder) string {
	keys := make([]string, 0, len(o.Keys()))
	for _, k := range o.Keys() {
		dir := "asc"
		if k.Desc() {
			dir = "desc"
		}

		keys = append(keys, k.Expr()+" "+dir)
	}

	return strings.Join(keys, ",") + "/" + o.Limit() + "/" + o.Offset()
}

// describeColumns は、どの段階の SQL も 0 行を返したものとして段階を集め、項目ごとの「別名:使う列」と、段階ごとの
// 句が使う列（「項目.列」）を返す。項目の列の区切りは、SQL の区切りの列の数だけ置く。
func describeColumns(t *testing.T, plan domain.SQLStagePlan) ([]string, []string) {
	t.Helper()

	results := make([][]domain.SQLQueryResult, 0, len(plan.Stages()))
	for _, s := range plan.Stages() {
		var set []domain.SQLQueryResult
		for _, q := range s.Queries() {
			set = append(set, result(t, slices.Repeat([]string{"erv:end"}, strings.Count(q.SQL(), `"erv:end"`))))
		}

		results = append(results, set)
	}

	stages, err := domain.CollectSQLStages(plan, result(t, nil), results)
	if err != nil {
		t.Fatal(err)
	}

	var used, columns []string
	for _, src := range stages.Sources() {
		used = append(used, src.Alias()+":"+strings.Join(src.Columns(), ","))
	}

	for _, st := range stages.Stages() {
		var cols []string
		for _, c := range st.Columns() {
			cols = append(cols, fmt.Sprintf("%d.%s", c.Source(), c.Name()))
		}

		columns = append(columns, strings.Join(cols, ","))
	}

	return used, columns
}

// describePlanned は、段階ごとの「種類 行 使う項目 並べ方」を返す。
func describePlanned(plan domain.SQLStagePlan) []string {
	var got []string

	for _, s := range plan.Stages() {
		order := "-"
		if o, ok := s.Order(); !ok && s.Kind() == domain.SQLStageOrder {
			order = "?"
		} else if ok {
			order = describeOrder(o)
		}

		got = append(got, fmt.Sprintf("%s %d-%d %v %s",
			s.Kind(), s.Lines().First(), s.Lines().Last(), s.Uses(), order))
	}

	return got
}
