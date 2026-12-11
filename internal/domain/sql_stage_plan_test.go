package domain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestPlanSQLStages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		sql     string
		kinds   string
		clauses []string
		// reads は、読む段階で流す SQL の数。
		reads int
	}{
		{
			name:  "デザインの SQL は 6 段階で、段階 3 が条件 c.tenant_id = $1",
			sql:   designSQL,
			kinds: "read/join/filter/filter/group/order",
			clauses: []string{
				"", "JOIN customers c ON c.id = o.customer_id", "c.tenant_id = $1", "o.invoiced_at IS NULL", "c.name",
				"ORDER BY total DESC LIMIT 10",
			},
			reads: 2,
		},
		{
			name:    "IS DISTINCT FROM の FROM で句を切らない（#33 の Q23）",
			sql:     "SELECT o.id FROM orders o WHERE o.note IS NOT DISTINCT FROM 'x' AND o.id > 1",
			kinds:   "read/filter/filter/select",
			clauses: []string{"", "o.note IS NOT DISTINCT FROM 'x'", "o.id > 1", "o.id"},
			reads:   1,
		},
		{
			name:    "CASE の中の AND で条件を切らない（Q24）",
			sql:     "SELECT o.id FROM orders o WHERE CASE WHEN o.a AND o.b THEN true ELSE false END AND o.id > 1",
			kinds:   "read/filter/filter/select",
			clauses: []string{"", "CASE WHEN o.a AND o.b THEN true ELSE false END", "o.id > 1", "o.id"},
			reads:   1,
		},
		{
			name:    "括弧の無い OR があれば WHERE 全体で 1 段階（Q31）",
			sql:     "SELECT o.id FROM orders o WHERE o.a = 1 OR o.b = 2 AND o.c = 3",
			kinds:   "read/filter/select",
			clauses: []string{"", "o.a = 1 OR o.b = 2 AND o.c = 3", "o.id"},
			reads:   1,
		},
		{
			name:    "BETWEEN の AND で条件を切らない",
			sql:     "SELECT o.id FROM orders o WHERE o.id BETWEEN 1 AND 3 AND (o.a OR o.b)",
			kinds:   "read/filter/filter/select",
			clauses: []string{"", "o.id BETWEEN 1 AND 3", "(o.a OR o.b)", "o.id"},
			reads:   1,
		},
		{
			name:    "LEFT JOIN の USING とカンマ区切り、別名の無い表",
			sql:     "SELECT * FROM a LEFT OUTER JOIN public.b USING (id), c AS x(p, q)",
			kinds:   "read/join/join/select",
			clauses: []string{"", "LEFT OUTER JOIN public.b USING (id)", "c AS x(p, q)", "*"},
			reads:   3,
		},
		{
			name:    "ON の中の関数 left・right は結合の語にしない",
			sql:     "SELECT a.id FROM a JOIN b ON left(a.name, 1) = right(b.name, 1) LEFT JOIN c ON c.id = a.id",
			kinds:   "read/join/join/select",
			clauses: []string{"", "JOIN b ON left(a.name, 1) = right(b.name, 1)", "LEFT JOIN c ON c.id = a.id", "a.id"},
			reads:   3,
		},
		{
			name: "「.」の直後の語は、結合・句・AND・OR の語にしない",
			sql: "SELECT c.left, x.limit FROM a c JOIN b x ON c.left = x.join" +
				" WHERE c.order = 1 AND x.or = 2 AND x.and IS NULL",
			kinds: "read/join/filter/filter/filter/select",
			clauses: []string{
				"", "JOIN b x ON c.left = x.join", "c.order = 1", "x.or = 2", "x.and IS NULL", "c.left, x.limit",
			},
			reads: 2,
		},
		{
			name:    "「1.」のような数の後の語は、これまでどおり句や AND の語として読む",
			sql:     "SELECT a.id FROM a WHERE a.k = 1. AND a.id > 0 ORDER BY a.id",
			kinds:   "read/filter/filter/select/order",
			clauses: []string{"", "a.k = 1.", "a.id > 0", "a.id", "ORDER BY a.id"},
			reads:   1,
		},
		{
			name:    "LATERAL と書かない関数でも、前の項目の列を使うものは読む段階に出さない",
			sql:     "SELECT d.id, g FROM dso d, generate_series(1, d.id) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, d.id) g", "d.id, g"},
			reads:   1,
		},
		{
			name:    "前の項目の列を使わない関数は、読む段階に出す",
			sql:     "SELECT d.id, g FROM dso d, generate_series(1, 2) g, pg_catalog.unnest(ARRAY[1]) u",
			kinds:   "read/join/join/select",
			clauses: []string{"", "generate_series(1, 2) g", "pg_catalog.unnest(ARRAY[1]) u", "d.id, g"},
			reads:   3,
		},
		{
			name: "LATERAL は読む段階に出さない。副問い合わせと関数",
			sql: "SELECT * FROM (SELECT 1 AS id) s CROSS JOIN LATERAL (SELECT s.id) l" +
				" JOIN generate_series(1, 2) ON true",
			kinds:   "read/join/join/select",
			clauses: []string{"", "CROSS JOIN LATERAL (SELECT s.id) l", "JOIN generate_series(1, 2) ON true", "*"},
			reads:   2,
		},
		{
			name:    "GROUP BY の無い HAVING と WINDOW と OFFSET",
			sql:     "SELECT count(*) OVER w FROM orders WINDOW w AS (ORDER BY id) OFFSET 1 LIMIT 2;",
			kinds:   "read/select/order",
			clauses: []string{"", "count(*) OVER w", "OFFSET 1 LIMIT 2"},
			reads:   1,
		},
		{
			name:    "HAVING",
			sql:     "SELECT o.c, count(*) FROM orders o GROUP BY o.c HAVING count(*) > 1",
			kinds:   "read/group/having",
			clauses: []string{"", "o.c", "count(*) > 1"},
			reads:   1,
		},
		{
			name: "文字列・コメント・引用符の中の語では句を切らない",
			sql: "SELECT 'FROM x WHERE' AS \"WHERE\" FROM orders o -- WHERE a\n" +
				"WHERE o.s = 'a AND b' /* AND */ AND o.t = $$ OR $$",
			kinds:   "read/filter/filter/select",
			clauses: []string{"", "o.s = 'a AND b'", "o.t = $$ OR $$", "'FROM x WHERE' AS \"WHERE\""},
			reads:   1,
		},
		{
			name:    "WITHIN GROUP と FILTER の中の語では句を切らない",
			sql:     "SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY o.a) FILTER (WHERE o.b) FROM orders o",
			kinds:   "read/select",
			clauses: []string{"", "percentile_cont(0.5) WITHIN GROUP (ORDER BY o.a) FILTER (WHERE o.b)"},
			reads:   1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, tt.sql, params(9))
			if plan.Unsplit() != nil {
				t.Fatalf("unsplit: %v", plan.Unsplit())
			}

			var kinds, clauses []string
			for _, s := range plan.Stages() {
				kinds = append(kinds, string(s.Kind()))
				clauses = append(clauses, s.Clause())
			}

			if got := strings.Join(kinds, "/"); got != tt.kinds || !slices.Equal(clauses, tt.clauses) {
				t.Errorf("stages = %s %q, want %s %q", got, clauses, tt.kinds, tt.clauses)
			}

			if got := len(plan.Stages()[0].Queries()); got != tt.reads {
				t.Errorf("read queries = %d, want %d", got, tt.reads)
			}
		})
	}
}

// TestPlanSQLStagesOrderQueries は、並べて絞る段階で流す SQL を確かめる。ORDER BY と LIMIT・OFFSET があれば、
// LIMIT・OFFSET の前の行を取る SQL を先に流す。
func TestPlanSQLStagesOrderQueries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "ORDER BY と LIMIT",
			sql:  designSQL,
			want: []string{strings.TrimSuffix(designSQL, " LIMIT 10;"), strings.TrimSuffix(designSQL, ";")},
		},
		{
			name: "ORDER BY と OFFSET と LIMIT",
			sql:  "SELECT a.id FROM a ORDER BY a.id OFFSET $2 LIMIT $1",
			want: []string{"SELECT a.id FROM a ORDER BY a.id", "SELECT a.id FROM a ORDER BY a.id OFFSET $2 LIMIT $1"},
		},
		{
			name: "ORDER BY だけ",
			sql:  "SELECT a.id FROM a ORDER BY a.id",
			want: []string{"SELECT a.id FROM a ORDER BY a.id"},
		},
		{
			name: "ORDER BY の無い LIMIT",
			sql:  "SELECT a.id FROM a LIMIT 1",
			want: []string{"SELECT a.id FROM a LIMIT 1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stages := domain.PlanSQLStages(domain.DialectPostgres, tt.sql, params(2)).Stages()

			order := stages[len(stages)-1]
			if order.Kind() != domain.SQLStageOrder {
				t.Fatalf("last stage = %s, want order", order.Kind())
			}

			var got []string
			for _, q := range order.Queries() {
				got = append(got, q.SQL())
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("queries = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanSQLStagesUnsplit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect domain.Dialect
		sql     string
		want    string
	}{
		{
			name: "UNION と INTERSECT（Q32）",
			sql:  "SELECT a FROM t UNION SELECT a FROM u INTERSECT SELECT a FROM v",
			want: "UNION",
		},
		{name: "CTE", sql: "WITH x AS (SELECT 1) SELECT * FROM x", want: "not a plain SELECT"},
		{name: "FETCH FIRST", sql: "SELECT a FROM t FETCH FIRST 1 ROWS ONLY", want: "FETCH"},
		{name: "FOR UPDATE", sql: "SELECT a FROM t FOR UPDATE", want: "FOR"},
		{name: "括弧で包んだ結合", sql: "SELECT * FROM a JOIN (b JOIN c ON true) ON true", want: "parenthesized join"},
		{name: "別名の無い副問い合わせ", sql: "SELECT * FROM (SELECT 1)", want: "subquery without alias"},
		{name: "FROM が無い", sql: "SELECT 1", want: "no FROM"},
		{name: "文が 2 つ", sql: "SELECT a FROM t; SELECT b FROM u", want: "more than one statement"},
		{name: "句の順が違う", sql: "SELECT a FROM t LIMIT 1 WHERE a", want: "out of order"},
		{name: "TABLESAMPLE", sql: "SELECT a FROM t TABLESAMPLE SYSTEM (10)", want: "FROM item"},
		{name: "MySQL", dialect: domain.DialectMySQL, sql: "SELECT a FROM t", want: "dialect mysql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dialect := tt.dialect
			if dialect == "" {
				dialect = domain.DialectPostgres
			}

			plan := domain.PlanSQLStages(dialect, tt.sql, nil)

			err := plan.Unsplit()
			if !errors.Is(err, domain.ErrSQLStageUnsupported) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("unsplit = %v, want %v with %q", err, domain.ErrSQLStageUnsupported, tt.want)
			}

			if s := plan.Stages(); len(s) != 1 || s[0].Kind() != domain.SQLStageWhole || len(s[0].Queries()) != 0 {
				t.Errorf("stages = %+v, want one whole stage without queries", s)
			}
		})
	}
}

// TestPlanSQLStagesParams は、段階の SQL に、その SQL で使う $n だけを振り直して渡すことを確かめる。
func TestPlanSQLStagesParams(t *testing.T) {
	t.Parallel()

	sql := "SELECT o.id, $3 AS x FROM orders o WHERE o.a = $2 AND o.b = '$1' AND o.c = $1::int"
	plan := domain.PlanSQLStages(domain.DialectPostgres, sql, params(3))

	tests := []struct {
		stage  int
		where  string
		params []string
	}{
		{stage: 0, where: "FROM orders o", params: nil},
		{stage: 1, where: "WHERE (o.a = $1)", params: []string{"p2"}},
		{stage: 2, where: "WHERE (o.a = $1)\n  AND (o.b = '$1')", params: []string{"p2"}},
		{stage: 3, where: "WHERE (o.a = $2)\n  AND (o.b = '$1')\n  AND (o.c = $1::int)", params: []string{"p1", "p2"}},
		{
			stage:  4,
			where:  "SELECT o.id, $3 AS x FROM orders o WHERE o.a = $2 AND o.b = '$1' AND o.c = $1::int",
			params: []string{"p1", "p2", "p3"},
		},
	}
	for _, tt := range tests {
		q := plan.Stages()[tt.stage].Queries()[0]

		var got []string
		for _, p := range q.Params() {
			got = append(got, p.Text())
		}

		if !strings.HasSuffix(q.SQL(), tt.where) || !slices.Equal(got, tt.params) {
			t.Errorf(
				"stage %d = %q %v, want it to end with %q and params %v",
				tt.stage+1,
				q.SQL(),
				got,
				tt.where,
				tt.params,
			)
		}
	}
}

func params(n int) []domain.SQLParam {
	out := make([]domain.SQLParam, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, domain.SQLParamText("p"+string(rune('0'+i))))
	}

	return out
}
