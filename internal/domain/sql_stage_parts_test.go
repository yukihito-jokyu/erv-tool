package domain_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestPlanSQLStagesParts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
		// clause は、部分の外の最初の段階の句。
		clause string
	}{
		{
			name:   "UNION ALL の腕を、それぞれ段階に分け、最後に合わせる",
			sql:    "SELECT a.id FROM a WHERE a.k = 1\nUNION ALL\nSELECT b.id FROM b",
			want:   []string{"arm  1-1:read/filter/select", "arm  3-3:read/select", "- combine"},
			clause: "UNION ALL",
		},
		{
			name:   "末尾の ORDER BY・LIMIT は、最後の腕でなく全体にかかる",
			sql:    "SELECT a.id FROM a UNION SELECT b.id FROM b\nORDER BY 1 LIMIT 2",
			want:   []string{"arm  1-1:read/select", "arm  1-1:read/select", "- combine/order"},
			clause: "UNION",
		},
		{
			name: "INTERSECT と EXCEPT を混ぜても、腕を並べて 1 つの段階で合わせる（#33 の Q32）",
			sql: "SELECT a.id FROM a UNION SELECT b.id FROM b INTERSECT SELECT c.id FROM c " +
				"EXCEPT ALL SELECT d.id FROM d",
			want: []string{
				"arm  1-1:read/select", "arm  1-1:read/select", "arm  1-1:read/select", "arm  1-1:read/select",
				"- combine",
			},
			clause: "UNION, INTERSECT, EXCEPT ALL",
		},
		{
			name:   "括弧で包んだ腕は、括弧の中を分ける",
			sql:    "(SELECT a.id FROM a ORDER BY a.id) UNION ALL (SELECT b.id FROM b)",
			want:   []string{"arm  1-1:read/select/order", "arm  1-1:read/select", "- combine"},
			clause: "UNION ALL",
		},
		{
			name: "括弧の中の集合演算は、腕の中の部分にする",
			sql:  "(SELECT a.id FROM a EXCEPT SELECT b.id FROM b) UNION ALL SELECT c.id FROM c",
			want: []string{
				"arm  1-1:combine", "> arm  1-1:read/select", "> arm  1-1:read/select", "arm  1-1:read/select",
				"- combine",
			},
			clause: "UNION ALL",
		},
		{
			name:   "CTE を本体の前に分け、本体は CTE を表として読む",
			sql:    "WITH r AS (\n  SELECT a.id, a.k FROM a WHERE a.k = 1\n)\nSELECT r.id FROM r JOIN b ON b.id = r.id",
			want:   []string{"cte r 2-2:read/filter/select", "- read/join/select"},
			clause: "",
		},
		{
			name: "CTE は MATERIALIZED と列の名前を書いても分け、後の CTE は前の CTE を読める",
			sql: "WITH r (x) AS NOT MATERIALIZED (SELECT a.id FROM a), s AS MATERIALIZED (SELECT r.x FROM r)\n" +
				"SELECT s.x FROM s",
			want:   []string{"cte r 1-1:read/select", "cte s 1-1:read/select", "- read/select"},
			clause: "",
		},
		{
			name: "本体が UNION なら、CTE の後に腕を置く",
			sql:  "WITH r AS (SELECT a.id FROM a)\nSELECT r.id FROM r\nUNION\nSELECT b.id FROM b",
			want: []string{
				"cte r 1-1:read/select", "arm  2-2:read/select", "arm  4-4:read/select", "- combine",
			},
			clause: "UNION",
		},
		{
			name:   "括弧で包んだ集合演算の外の ORDER BY・LIMIT は、括弧を外して全体を並べて絞る",
			sql:    "(SELECT a.id FROM a UNION ALL SELECT b.id FROM b)\nORDER BY id LIMIT 2",
			want:   []string{"arm  1-1:read/select", "arm  1-1:read/select", "- combine/order"},
			clause: "UNION ALL",
		},
		{
			name:   "括弧の中の集合演算の ORDER BY と括弧の外の LIMIT は、1 つの段階で全体を並べて絞る",
			sql:    "(SELECT a.id FROM a UNION ALL SELECT b.id FROM b\nORDER BY id) LIMIT 2",
			want:   []string{"arm  1-1:read/select", "arm  1-1:read/select", "- combine/order"},
			clause: "UNION ALL",
		},
		{
			name: "CTE を FROM の項目そのものとして読み、副問い合わせの中では列だけを引くなら分ける",
			sql: "WITH r AS (SELECT a.id FROM a)\n" +
				"SELECT r.id FROM r WHERE EXISTS (SELECT 1 FROM b WHERE b.id = r.id)",
			want:   []string{"cte r 1-1:read/select", "- read/filter/select"},
			clause: "",
		},
		{
			name: "CTE の中の WITH は、その CTE の中の部分にする",
			sql: "WITH r AS (SELECT a.id FROM a), s AS (WITH q AS (SELECT r.id FROM r) SELECT q.id FROM q)\n" +
				"SELECT s.id FROM s",
			want: []string{
				"cte r 1-1:read/select", "cte s 1-1:read/select", "> cte q 1-1:read/select", "- read/select",
			},
			clause: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)
			if !plan.Split() {
				t.Fatalf("unsplit: %v", plan.Unsplit())
			}

			if got := describePlan(plan); !slices.Equal(got, tt.want) {
				t.Errorf("plan = %q, want %q", got, tt.want)
			}

			if got := plan.Stages()[0].Clause(); got != tt.clause {
				t.Errorf("clause = %q, want %q", got, tt.clause)
			}
		})
	}
}

// TestPlanSQLStagesPartQueries は、部分を単独で流す SQL と、部分と本体の段階の SQL に、前の CTE を付けることを確かめる。
func TestPlanSQLStagesPartQueries(t *testing.T) {
	t.Parallel()

	sql := "WITH r AS (SELECT a.id FROM a WHERE a.k = $2), s AS (SELECT r.id FROM r)\n" +
		"SELECT s.id FROM s WHERE s.id > $1 UNION ALL SELECT b.id FROM b ORDER BY 1 LIMIT 1"
	plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, params(2))

	if !plan.Split() {
		t.Fatalf("unsplit: %v", plan.Unsplit())
	}

	query := func(q domain.SQLStageSQL) string {
		ps := make([]string, 0, len(q.Params()))
		for _, p := range q.Params() {
			ps = append(ps, p.Text())
		}

		return strings.Join(strings.Fields(q.SQL()), " ") + " " + fmt.Sprint(ps)
	}

	var got []string
	for _, p := range plan.Parts() {
		got = append(got, query(p.Query()))
	}

	for _, s := range plan.Stages() {
		for _, q := range s.Queries() {
			got = append(got, query(q))
		}
	}

	with := func(n string) string {
		return "WITH r AS (SELECT a.id FROM a WHERE a.k = $" + n + "), s AS (SELECT r.id FROM r) "
	}
	arm := with("2") + "SELECT s.id FROM s WHERE s.id > $1"
	want := []string{
		"SELECT a.id FROM a WHERE a.k = $1 [p2]",
		"WITH r AS (SELECT a.id FROM a WHERE a.k = $1) SELECT r.id FROM r [p2]",
		arm + " [p1 p2]",
		with("1") + "SELECT b.id FROM b [p2]",
		arm + " UNION ALL SELECT b.id FROM b [p1 p2]",
		arm + " UNION ALL SELECT b.id FROM b ORDER BY 1 [p1 p2]",
		arm + " UNION ALL SELECT b.id FROM b ORDER BY 1 LIMIT 1 [p1 p2]",
	}

	if !slices.Equal(got, want) {
		t.Errorf("queries =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	first := plan.Parts()[2].Plan().Stages()
	if q := query(first[1].Queries()[0]); !strings.HasPrefix(q, "WITH r AS") || !strings.HasSuffix(q, "[p1 p2]") {
		t.Errorf("filter of the first arm = %q, want the ctes before it", q)
	}

	if o, ok := plan.Stages()[1].Order(); !ok || o.Limit() != "1" {
		t.Errorf("order = %+v %v, want LIMIT 1", o, ok)
	}
}

// TestPlanSQLStagesPartQueriesNested は、部分が WITH で始まるときと、括弧で包んだ集合演算の、部分と段階の SQL を確かめる。
func TestPlanSQLStagesPartQueriesNested(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		// want は、部分を単独で流す SQL を書いた順に並べ、続けて部分の外の段階の SQL を並べたもの。
		want []string
	}{
		{
			name: "CTE の中の WITH は、前の CTE と 1 つの WITH にまとめて流す",
			sql: "WITH r AS (SELECT a.id FROM a), s AS (WITH q AS (SELECT r.id FROM r) SELECT q.id FROM q)\n" +
				"SELECT s.id FROM s",
			want: []string{
				"SELECT a.id FROM a",
				"WITH r AS (SELECT a.id FROM a) , q AS (SELECT r.id FROM r) SELECT q.id FROM q",
				"WITH r AS (SELECT a.id FROM a), s AS (WITH q AS (SELECT r.id FROM r) SELECT q.id FROM q) " +
					"SELECT s.*, NULL AS \"erv:end\" FROM s",
				"WITH r AS (SELECT a.id FROM a), s AS (WITH q AS (SELECT r.id FROM r) SELECT q.id FROM q) " +
					"SELECT s.id FROM s",
			},
		},
		{
			name: "前の CTE が無ければ、CTE の中の WITH をそのまま流す",
			sql:  "WITH s AS (WITH q AS (SELECT a.id FROM a) SELECT q.id FROM q) SELECT s.id FROM s",
			want: []string{
				"WITH q AS (SELECT a.id FROM a) SELECT q.id FROM q",
				"WITH s AS (WITH q AS (SELECT a.id FROM a) SELECT q.id FROM q) SELECT s.*, NULL AS \"erv:end\" FROM s",
				"WITH s AS (WITH q AS (SELECT a.id FROM a) SELECT q.id FROM q) SELECT s.id FROM s",
			},
		},
		{
			name: "括弧で包んだ集合演算は、括弧の中で合わせ、括弧の外の句で全体を並べて絞る",
			sql:  "(SELECT a.id FROM a UNION ALL SELECT b.id FROM b) ORDER BY id LIMIT 2",
			want: []string{
				"SELECT a.id FROM a",
				"SELECT b.id FROM b",
				"SELECT a.id FROM a UNION ALL SELECT b.id FROM b",
				"(SELECT a.id FROM a UNION ALL SELECT b.id FROM b) ORDER BY id",
				"(SELECT a.id FROM a UNION ALL SELECT b.id FROM b) ORDER BY id LIMIT 2",
			},
		},
		{
			name: "括弧の中の ORDER BY と括弧の外の LIMIT は、括弧を閉じたところまでで並べ、全体で絞る",
			sql:  "(SELECT a.id FROM a UNION ALL SELECT b.id FROM b ORDER BY id) LIMIT 2",
			want: []string{
				"SELECT a.id FROM a",
				"SELECT b.id FROM b",
				"SELECT a.id FROM a UNION ALL SELECT b.id FROM b",
				"(SELECT a.id FROM a UNION ALL SELECT b.id FROM b ORDER BY id)",
				"(SELECT a.id FROM a UNION ALL SELECT b.id FROM b ORDER BY id) LIMIT 2",
			},
		},
		{
			name: "CTE の後の、括弧の中の ORDER BY と括弧の外の LIMIT・OFFSET にも、前の CTE を付ける",
			sql: "WITH r AS (SELECT a.id FROM a)\n" +
				"(SELECT r.id FROM r UNION ALL SELECT b.id FROM b ORDER BY id) LIMIT 2 OFFSET 1",
			want: []string{
				"SELECT a.id FROM a",
				"WITH r AS (SELECT a.id FROM a) SELECT r.id FROM r",
				"WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b",
				"WITH r AS (SELECT a.id FROM a) SELECT r.id FROM r UNION ALL SELECT b.id FROM b",
				"WITH r AS (SELECT a.id FROM a) (SELECT r.id FROM r UNION ALL SELECT b.id FROM b ORDER BY id)",
				"WITH r AS (SELECT a.id FROM a) (SELECT r.id FROM r UNION ALL SELECT b.id FROM b ORDER BY id) " +
					"LIMIT 2 OFFSET 1",
			},
		},
		{
			name: "CTE の本体の、括弧で包んだ集合演算にも、前の CTE を付ける",
			sql: "WITH r AS (SELECT a.id FROM a)\n" +
				"(SELECT r.id FROM r UNION ALL SELECT b.id FROM b) ORDER BY id LIMIT 2",
			want: []string{
				"SELECT a.id FROM a",
				"WITH r AS (SELECT a.id FROM a) SELECT r.id FROM r",
				"WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b",
				"WITH r AS (SELECT a.id FROM a) SELECT r.id FROM r UNION ALL SELECT b.id FROM b",
				"WITH r AS (SELECT a.id FROM a) (SELECT r.id FROM r UNION ALL SELECT b.id FROM b) ORDER BY id",
				"WITH r AS (SELECT a.id FROM a) (SELECT r.id FROM r UNION ALL SELECT b.id FROM b) ORDER BY id LIMIT 2",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)
			if !plan.Split() {
				t.Fatalf("unsplit: %v", plan.Unsplit())
			}

			if got := planQueryTexts(plan); !slices.Equal(got, tt.want) {
				t.Errorf("queries =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestPlanSQLStagesPartsUnsplit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want string
	}{
		{name: "再帰の CTE", sql: "WITH RECURSIVE r AS (SELECT 1 AS n) SELECT r.n FROM r", want: "RECURSIVE"},
		{
			name: "データを変える CTE",
			sql:  "WITH d AS (DELETE FROM a RETURNING id) SELECT d.id FROM d",
			want: "not a query",
		},
		{
			name: "腕に LIMIT がある",
			sql:  "(SELECT a.id FROM a LIMIT 1) UNION SELECT b.id FROM b",
			want: "LIMIT",
		},
		{name: "分けられない腕", sql: "SELECT 1 UNION SELECT b.id FROM b", want: "no FROM"},
		{name: "末尾の FETCH", sql: "SELECT a.id FROM a UNION SELECT b.id FROM b FETCH FIRST 1 ROWS ONLY", want: "FETCH"},
		{name: "CTE の本体が UPDATE", sql: "WITH r AS (SELECT a.id FROM a) UPDATE a SET k = 1", want: "not a plain SELECT"},
		{
			name: "ASCII でない字を U& で書いた CTE の名前は、本体の読む表と照らせない（#12）",
			sql:  `WITH U&"\00E9" AS (SELECT a.id FROM a) SELECT 0 AS id FROM "é"`,
			want: "name",
		},
		{
			name: "CTE があるときに、ASCII でない字を U& で書いた表を読む（#12）",
			sql:  `WITH "é" AS (SELECT a.id FROM a) SELECT 0 AS id FROM U&"\00E9"`,
			want: "name",
		},
		{
			name: "CTE の中の WITH が、前の CTE と同じ名前を定める",
			sql: "WITH r AS (SELECT a.id FROM a), s AS (WITH r AS (SELECT b.id FROM b) SELECT r.id FROM r) " +
				"SELECT s.id FROM s",
			want: "shadows",
		},
		{
			name: "前の CTE があるときに、CTE の本体が括弧で包んだ WITH",
			sql: "WITH r AS (SELECT a.id FROM a), s AS ((WITH q AS (SELECT r.id FROM r) SELECT q.id FROM q)) " +
				"SELECT s.id FROM s",
			want: "WITH in parentheses",
		},
		{
			name: "CTE があるときに、腕が括弧で包んだ WITH",
			sql: "WITH r AS (SELECT a.id FROM a) SELECT r.id FROM r " +
				"UNION (WITH q AS (SELECT b.id FROM b) SELECT q.id FROM q)",
			want: "WITH in parentheses",
		},
		{
			name: "括弧の中の集合演算に ORDER BY・LIMIT があり、括弧の外にもある",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1 LIMIT 1) ORDER BY 1",
			want: "parenthesized",
		},
		{
			name: "括弧の中の集合演算に ORDER BY があり、括弧の外にもある",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1) ORDER BY 1",
			want: "parenthesized",
		},
		{
			name: "括弧の中の集合演算に LIMIT があり、括弧の外にもある",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b LIMIT 1) LIMIT 1",
			want: "parenthesized",
		},
		{
			name: "括弧の中の集合演算に LIMIT があり、括弧の外に OFFSET がある",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b LIMIT 1) OFFSET 1",
			want: "parenthesized",
		},
		{
			name: "括弧の中の集合演算に LIMIT があり、括弧の外に ORDER BY がある",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b LIMIT 1) ORDER BY 1",
			want: "parenthesized",
		},
		{
			name: "括弧の中の集合演算に ORDER BY と LIMIT があり、括弧の外に OFFSET がある",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1 LIMIT 1) OFFSET 1",
			want: "parenthesized",
		},
		{
			name: "括弧を重ねた集合演算の ORDER BY と、括弧の外の LIMIT",
			sql:  "((SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1)) LIMIT 1",
			want: "parenthesized",
		},
		{
			name: "本体が CTE を派生表の中で読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT q.id FROM (SELECT r.id FROM r) AS q",
			want: "cannot be checked",
		},
		{
			name: "本体が CTE を LATERAL の中で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT b.id, l.id FROM b CROSS JOIN LATERAL (SELECT r.id FROM r WHERE r.id = b.id) l",
			want: "cannot be checked",
		},
		{
			name: "本体が CTE を選ぶ列の副問い合わせの中で読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT b.id, (SELECT max(r.id) FROM r) AS m FROM b",
			want: "cannot be checked",
		},
		{
			name: "本体が CTE を WHERE の IN の中で読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE b.id IN (SELECT r.id FROM r)",
			want: "cannot be checked",
		},
		{
			name: "括弧の中で TABLE と書いて CTE を読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE b.id IN (TABLE r)",
			want: "cannot be checked",
		},
		{
			name: "後の CTE が前の CTE を副問い合わせの中で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a), s AS (SELECT b.id FROM b WHERE EXISTS (SELECT 1 FROM r)) " +
				"SELECT s.id FROM s",
			want: "cannot be checked",
		},
		{
			name: "腕が CTE を副問い合わせの中で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT b.id FROM b WHERE b.id IN (SELECT r.id FROM r) UNION SELECT a.id FROM a",
			want: "cannot be checked",
		},
		{
			name: "集合演算の末尾の句が CTE を副問い合わせの中で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT a.id FROM a UNION SELECT b.id FROM b LIMIT (SELECT count(*) FROM r)",
			want: "cannot be checked",
		},
		{
			name: "括弧で包んだ集合演算の外の句が CTE を副問い合わせの中で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"(SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1) LIMIT (SELECT count(*) FROM r)",
			want: "cannot be checked",
		},
		{
			name: "CTE があるときに、ASCII でない字を U& で書いた名前を副問い合わせの中で読む（#12）",
			sql:  `WITH "é" AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE b.id IN (SELECT 0 FROM U&"\00E9")`,
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、CTE の名前を引用符で囲んで読む（#12）",
			sql:  `WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE b.id IN (SELECT "r".id FROM "r")`,
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、CTE の名前を U& で書いて読む（#12）",
			sql:  `WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE b.id IN (SELECT 0 FROM U&"\0072")`,
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、CTE を JOIN で読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE EXISTS (SELECT 1 FROM a JOIN r ON true)",
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、CTE を JOIN の ON の後ろのカンマの後で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT b.id FROM b WHERE EXISTS (SELECT 1 FROM a JOIN b c ON c.id = a.id, r)",
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、CTE を括弧で包んだ JOIN の中で読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE EXISTS (SELECT 1 FROM (r CROSS JOIN a))",
			want: "cannot be checked",
		},
		{
			name: "ARRAY の中で TABLE と書いて CTE を読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT b.id, ARRAY(TABLE r) AS ids FROM b",
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中の WITH で CTE と同じ名前を定めると、どこを読むのかを決めない（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT b.id FROM b WHERE b.id IN (WITH r AS (SELECT 1 AS id) SELECT 1)",
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、CTE を JOIN の USING の後ろのカンマの後で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT b.id FROM b WHERE EXISTS (SELECT 1 FROM a JOIN b c USING (id), r)",
			want: "cannot be checked",
		},
		{
			name: "ARRAY の中の副問い合わせの FROM のカンマの後で CTE を読む（#12）",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT b.id, ARRAY(SELECT 1 FROM a, r) AS ids FROM b",
			want: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、CTE を FROM ONLY の後ろの括弧の JOIN の中で読む（#12）",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT b.id FROM b WHERE EXISTS (SELECT 1 FROM ONLY (r CROSS JOIN a))",
			want: "cannot be checked",
		},
		{
			name: "括弧で包んだ集合演算の外の FETCH",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b) FETCH FIRST 1 ROWS ONLY",
			want: "FETCH",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)

			err := plan.Unsplit()
			if !errors.Is(err, domain.ErrSQLStageUnsupported) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("unsplit = %v, want %v with %q", err, domain.ErrSQLStageUnsupported, tt.want)
			}

			if len(plan.Parts()) != 0 {
				t.Errorf("parts = %d, want none", len(plan.Parts()))
			}
		})
	}
}

// 句の始まりの語（BY・VALUES・WHERE など）と同じ綴りの名前が、FROM の項目の別名・表の名前・引用符で囲んだ別名に
// あっても、その後ろのカンマの後で CTE を表として読むことを見落とさず、1 段階に落とす（#12）。予約語は別名に
// 書けないので、引用符で囲んだ別名と、スキーマを付けた表の名前の形にする。
func TestPlanSQLStagesPartsCTEAfterKeywordName(t *testing.T) {
	t.Parallel()

	var froms []string

	for _, word := range []string{
		"by", "values", "partition", "from", "join", "table", "only", "lateral", "select", "where", "having",
		"limit", "offset", "fetch", "window", "on", "using", "with", "union", "intersect", "except", "returning",
		"order", "group",
	} {
		froms = append(froms, `a AS "`+word+`", r`, "s."+word+", r", "s."+word+" x, r")
	}

	// PostgreSQL の非予約語の BY・VALUES・PARTITION は、そのまま別名や表の名前に書ける。
	froms = append(froms,
		"a by, r", "a AS by, r", "a by, r AS z", "a AS values, r", "a AS values, r AS z", "a partition, r",
		"partition by, r", "s.order by, r", "s.group by, r", "by.t, r", "values.t, r", "a AS values(v), r",
		"a CROSS JOIN b AS by, r")

	for _, from := range froms {
		t.Run(from, func(t *testing.T) {
			t.Parallel()

			sql := "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b WHERE EXISTS (SELECT 1 FROM " + from + ")"
			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, nil)

			err := plan.Unsplit()
			if !errors.Is(err, domain.ErrSQLStageUnsupported) || !strings.Contains(err.Error(), "cannot be checked") {
				t.Fatalf("unsplit = %v, want %v with %q", err, domain.ErrSQLStageUnsupported, "cannot be checked")
			}
		})
	}
}

// 括弧の中で CTE と同じ名前を書いても、表として読む位置（FROM・JOIN の項目、TABLE の後ろ）でなければ、CTE を読まないので分ける。
func TestPlanSQLStagesPartsCTENameNotRead(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
	}{
		{
			name: "関数の引数",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x UNION ALL SELECT abs(r) FROM t",
		},
		{
			name: "集約の引数",
			sql:  "WITH total AS (SELECT o.id FROM o) SELECT x.id FROM total x UNION ALL SELECT sum(total) FROM o",
		},
		{
			name: "関数の名前",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x UNION ALL SELECT t.id + coalesce(r(), 0) FROM t",
		},
		{
			name: "副問い合わせの WHERE の列",
			sql:  `WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x WHERE EXISTS (SELECT 1 FROM t WHERE "r" > 0)`,
		},
		{
			name: "派生表の列の別名",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT x.id FROM r x WHERE x.id IN (SELECT q.r FROM (SELECT 5) q(r))",
		},
		{
			name: "副問い合わせの中の、ASCII でない字を U& で書いた列の別名",
			sql: "WITH c AS (SELECT t.id FROM t) " +
				`SELECT x.id FROM c x WHERE x.id IN (SELECT q.v FROM (SELECT 5 AS U&"\00E9v") q(v))`,
		},
		{
			name: "副問い合わせの ORDER BY の列",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x WHERE EXISTS (SELECT 1 FROM t ORDER BY r)",
		},
		{
			name: "副問い合わせの GROUP BY の列",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x WHERE EXISTS (SELECT 1 FROM t GROUP BY r)",
		},
		{
			name: "別名 by の後ろの WHERE の列",
			sql:  "WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x WHERE EXISTS (SELECT 1 FROM t by WHERE r > 0)",
		},
		{
			name: "窓の PARTITION BY",
			sql: "WITH r AS (SELECT a.id FROM a) " +
				"SELECT x.id, (SELECT max(t.id) OVER (PARTITION BY r) FROM t) FROM r x",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)
			if !plan.Split() {
				t.Errorf("unsplit: %v", plan.Unsplit())
			}
		})
	}
}

func TestCollectSQLStageParts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sql      string
		arms     [][]string
		combined []string
		// want は、部分の外の段階を describe したもの。空なら ErrSQLStageMismatch を待つ。
		want []string
	}{
		{
			name: "UNION ALL は腕の行をすべて残す", sql: "SELECT a.id FROM a UNION ALL SELECT b.id FROM b",
			arms: [][]string{{"1", "1"}, {"1", "2"}}, combined: []string{"1", "1", "1", "2"},
			want: []string{"combine [1 1 1 2]"},
		},
		{
			name: "UNION は重なる行を 1 つにする", sql: "SELECT a.id FROM a UNION SELECT b.id FROM b",
			arms: [][]string{{"1", "1"}, {"1", "2"}}, combined: []string{"2", "1"},
			want: []string{"combine [2 1]"},
		},
		{
			name: "EXCEPT ALL は右の数だけ引く", sql: "SELECT a.id FROM a EXCEPT ALL SELECT b.id FROM b",
			arms: [][]string{{"1", "1", "2"}, {"1"}}, combined: []string{"1", "2"},
			want: []string{"combine [1 2]"},
		},
		{
			name: "INTERSECT は UNION より先に合わせる（#33 の Q32）",
			sql:  "SELECT a.id FROM a UNION SELECT b.id FROM b INTERSECT SELECT c.id FROM c",
			arms: [][]string{{"1"}, {"2", "3"}, {"3"}}, combined: []string{"1", "3"},
			want: []string{"combine [1 3]"},
		},
		{
			name: "左から順に合わせたものと比べ、優先順位を取り違えていれば合わない",
			sql:  "SELECT a.id FROM a UNION SELECT b.id FROM b INTERSECT SELECT c.id FROM c",
			arms: [][]string{{"1"}, {"2", "3"}, {"3"}}, combined: []string{"3"},
		},
		{
			name: "腕の行から合わせたものが、合わせる段階の行と違えば合わない",
			sql:  "SELECT a.id FROM a UNION SELECT b.id FROM b",
			arms: [][]string{{"1"}, {"2"}}, combined: []string{"1", "2", "3"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil)
			combined := result(t, []string{"id"}, tt.combined...)

			stages, err := collectParts(t, plan, tt.arms, combined, []domain.SQLQueryResult{combined})
			if tt.want == nil {
				if !errors.Is(err, domain.ErrSQLStageMismatch) {
					t.Fatalf("err = %v, want %v", err, domain.ErrSQLStageMismatch)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			checkCombined(t, stages, tt.want, tt.arms)
		})
	}
}

// TestCollectSQLStagePartsOrder は、集合演算の全体を並べて絞る段階で、LIMIT の外の行を外れた行にすることを確かめる。
// 括弧の中の ORDER BY と括弧の外の LIMIT は、PostgreSQL では括弧の外に書いたものと同じ 1 つの句になる。
func TestCollectSQLStagePartsOrder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
	}{
		{name: "末尾の ORDER BY・LIMIT", sql: "SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1 DESC LIMIT 2"},
		{
			name: "括弧の中の ORDER BY と括弧の外の LIMIT",
			sql:  "(SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1 DESC) LIMIT 2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			checkPartsOrder(t, domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, nil))
		})
	}
}

func TestCollectSQLStagePartsTypes(t *testing.T) {
	t.Parallel()

	const sql = "SELECT a.id FROM a UNION SELECT b.id FROM b UNION SELECT c.id FROM c"

	// 腕の値は、PostgreSQL が float4 の 0.1 を float8 に直すと 0.10000000149011612 になる形（PR #155 の指摘）。
	// 腕 1 を単独で流した値 0.1 と、合わせた値は違うが、腕の値の集まりと合わせた値の集まりはたまたま同じになる。
	arms := [][]string{{"0.1"}, {"0.1"}, {"0.10000000149011612"}}

	tests := []struct {
		name string
		// types は、腕ごとの、単独で流した結果の列の型。空なら型が分からない。合わせた結果の列の型は float8。
		types []string
		want  []string
	}{
		{
			name: "腕の列の型が合わせた列の型と同じなら分ける", types: []string{"float8", "float8", "float8"},
			want: []string{"combine [0.1 0.10000000149011612]"},
		},
		{
			name:  "単独で流した腕の列の型が合わせた列の型と違えば、値の集まりが同じでも合わない",
			types: []string{"float4", "float8", "float8"},
		},
		{
			name: "腕の列の型が分からなければ合わない", types: []string{"", "float8", "float8"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, nil)
			combined := retyped(t, result(t, []string{"id"}, "0.1", "0.10000000149011612"), "float8")

			stages, err := domain.CollectSQLStageParts(plan, combined, [][]domain.SQLQueryResult{{combined}},
				typedArms(t, plan, arms, tt.types))
			if tt.want == nil {
				if !errors.Is(err, domain.ErrSQLStageMismatch) {
					t.Fatalf("err = %v, want %v", err, domain.ErrSQLStageMismatch)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got := describe(stages); !slices.Equal(got, tt.want) {
				t.Errorf("stages = %q, want %q", got, tt.want)
			}
		})
	}
}

// 腕の列の型が合わせた列の型と違っても、値の文字が変わらないと言い切れる組と、腕の値がすべて NULL の列は比べない。
func TestCollectSQLStagePartsWidened(t *testing.T) {
	t.Parallel()

	const sql = "SELECT a.id FROM a UNION ALL SELECT b.id FROM b"

	tests := []struct {
		name string
		// arms と types は、腕ごとの値と、単独で流した結果の列の型。combined は、合わせた結果の列の型。
		arms     [][]string
		types    []string
		combined string
		split    bool
	}{
		{
			name:     "int4 を int8 に広げる",
			arms:     [][]string{{"1"}, {"9"}},
			types:    []string{"int4", "int8"},
			combined: "int8",
			split:    true,
		},
		{
			name:     "int2 を int4 に広げる",
			arms:     [][]string{{"1"}, {"9"}},
			types:    []string{"int2", "int4"},
			combined: "int4",
			split:    true,
		},
		{
			name:     "int2 を int8 に広げる",
			arms:     [][]string{{"1"}, {"9"}},
			types:    []string{"int2", "int8"},
			combined: "int8",
			split:    true,
		},
		{
			name:     "text を varchar に合わせる",
			arms:     [][]string{{"x"}, {"y"}},
			types:    []string{"varchar", "text"},
			combined: "varchar",
			split:    true,
		},
		{
			name:     "varchar を text に合わせる",
			arms:     [][]string{{"x"}, {"y"}},
			types:    []string{"varchar", "text"},
			combined: "text",
			split:    true,
		},
		{
			name:     "腕の値がすべて NULL の列",
			arms:     [][]string{{"1"}, {"NULL"}},
			types:    []string{"int4", "text"},
			combined: "int4",
			split:    true,
		},
		{
			name:     "腕の値に NULL でないものがある列",
			arms:     [][]string{{"1"}, {"NULL", "2"}},
			types:    []string{"int4", "text"},
			combined: "int4",
		},
		{name: "int8 を int4 に狭める", arms: [][]string{{"1"}, {"9"}}, types: []string{"int4", "int8"}, combined: "int4"},
		{
			name:     "int4 を numeric に合わせる",
			arms:     [][]string{{"1"}, {"9"}},
			types:    []string{"int4", "numeric"},
			combined: "numeric",
		},
		{
			name:     "text を bpchar に合わせる",
			arms:     [][]string{{"x"}, {"y"}},
			types:    []string{"bpchar", "text"},
			combined: "bpchar",
		},
		{
			name:     "date を timestamp に合わせる",
			arms:     [][]string{{"1"}, {"9"}},
			types:    []string{"date", "timestamp"},
			combined: "timestamp",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, nil)
			combined := retyped(t, result(t, []string{"id"}, slices.Concat(tt.arms...)...), tt.combined)

			_, err := domain.CollectSQLStageParts(plan, combined, [][]domain.SQLQueryResult{{combined}},
				typedArms(t, plan, tt.arms, tt.types))
			if tt.split && err != nil {
				t.Fatal(err)
			}

			if !tt.split && !errors.Is(err, domain.ErrSQLStageMismatch) {
				t.Fatalf("err = %v, want %v", err, domain.ErrSQLStageMismatch)
			}
		})
	}
}

func TestCollectSQLStagePartsCTE(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(
		domain.DialectPostgres,
		domain.SQLMode{},
		"WITH r AS (SELECT a.id FROM a) SELECT r.id FROM r",
		nil,
	)

	tests := []struct {
		name string
		// read は、本体の読む段階で r を読んだ行。CTE の行は 1・2。
		read []string
		err  error
	}{
		{name: "本体が読んだ CTE の行が、CTE の最後の段階の行と同じ", read: []string{"2", "1"}},
		{name: "本体が読んだ CTE の行が、CTE の最後の段階の行と違えば合わない", read: []string{"1"}, err: domain.ErrSQLStageMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body, original := armResults(t, tt.read...)

			stages, err := collectParts(t, plan, [][]string{{"1", "2"}}, original, body...)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}

			if err == nil && (len(stages.Parts()) != 1 || stages.Parts()[0].Name() != "r" ||
				stages.Parts()[0].Kind() != domain.SQLPartCTE) {
				t.Errorf("parts = %+v, want the cte r", stages.Parts())
			}
		})
	}
}

func TestCollectSQLStagePartsUnsplitPart(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(
		domain.DialectPostgres,
		domain.SQLMode{},
		"SELECT a.id FROM a UNION ALL SELECT b.id FROM b",
		nil,
	)
	whole := domain.WholeSQLStages("SELECT a.id FROM a", result(t, []string{"id"}, "1"), domain.ErrSQLStageUnsupported)
	_, alone := armResults(t, "2")
	results, _ := armResults(t, "2")

	arm, err := domain.CollectSQLStageParts(plan.Parts()[1].Plan(), alone, results, nil)
	if err != nil {
		t.Fatal(err)
	}

	combined := result(t, []string{"id"}, "1", "2")

	_, err = domain.CollectSQLStageParts(plan, combined, [][]domain.SQLQueryResult{{combined}},
		[]domain.SQLStages{whole, arm})
	if !errors.Is(err, domain.ErrSQLStageMismatch) {
		t.Errorf("err = %v, want %v", err, domain.ErrSQLStageMismatch)
	}
}

func TestSQLStagesCardsCombine(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(
		domain.DialectPostgres,
		domain.SQLMode{},
		"SELECT a.id FROM a UNION SELECT b.id FROM b",
		nil,
	)
	combined := result(t, []string{"id"}, "1", "2")

	stages, err := collectParts(t, plan, [][]string{{"1", "1"}, {"2"}}, combined, []domain.SQLQueryResult{combined})
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, c := range stages.Cards(0, 100) {
		var rows []string
		for _, r := range c.Rows() {
			rows = append(rows, text(r.Values()[0])+" "+string(r.State()))
		}

		got = append(got, fmt.Sprintf("%s %d %v", c.Kind(), c.Source(), rows))
	}

	want := []string{"part 0 [1 plain 1 plain]", "part 1 [2 plain]", "result -1 [1 plain 2 plain]"}
	if !slices.Equal(got, want) {
		t.Errorf("cards = %q, want %q", got, want)
	}
}

func TestSQLStagesCardsPartLast(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(
		domain.DialectPostgres,
		domain.SQLMode{},
		"SELECT a.id FROM a UNION SELECT b.id FROM b",
		nil,
	)
	combined := result(t, []string{"id"}, "1", "2")

	stages, err := collectParts(t, plan, [][]string{{"1"}, {"2"}}, combined, []domain.SQLQueryResult{combined})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		arm  domain.SQLStages
		want []domain.SQLCardKind
	}{
		{
			name: "腕の最後の段階の行は、SQL の結果ではないので途中のカードにする", arm: stages.Parts()[0].Stages(),
			want: []domain.SQLCardKind{domain.SQLCardRead, domain.SQLCardMiddle},
		},
		{
			name: "2 つ目の腕も同じ", arm: stages.Parts()[1].Stages(),
			want: []domain.SQLCardKind{domain.SQLCardRead, domain.SQLCardMiddle},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			last := len(tt.arm.Stages()) - 1

			var got []domain.SQLCardKind
			for _, c := range tt.arm.Cards(last, 100) {
				got = append(got, c.Kind())
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("cards = %q, want %q", got, tt.want)
			}
		})
	}
}

// describePlan は、段階に分けたものを「部分の種類 名前 行:段階の種類/…」の並びにする。部分の中の部分は、前に「>」を付けて続ける。
// 最後は、部分の外の段階（UNION なら合わせる段階、CTE なら本体の段階）を「- 段階の種類/…」で置く。
func describePlan(plan domain.SQLStagePlan) []string {
	var out []string

	for _, p := range plan.Parts() {
		out = append(out, fmt.Sprintf("%s %s %d-%d:%s", p.Kind(), p.Name(), p.Lines().First(), p.Lines().Last(),
			plannedKinds(p.Plan())))

		for _, inner := range describePlan(p.Plan()) {
			if !strings.HasPrefix(inner, "- ") {
				out = append(out, "> "+inner)
			}
		}
	}

	return append(out, "- "+plannedKinds(plan))
}

func plannedKinds(plan domain.SQLStagePlan) string {
	kinds := make([]string, 0, len(plan.Stages()))
	for _, s := range plan.Stages() {
		kinds = append(kinds, string(s.Kind()))
	}

	return strings.Join(kinds, "/")
}

// armResults は、「SELECT x.id FROM x」の腕の段階（読む・列を選ぶ）を、値 ids で流した結果と、腕を単独で流した結果。
func armResults(t *testing.T, ids ...string) ([][]domain.SQLQueryResult, domain.SQLQueryResult) {
	t.Helper()

	return [][]domain.SQLQueryResult{
		{result(t, []string{"id", "erv:end"}, read(ids...)...)},
		{result(t, []string{"id"}, ids...)},
	}, result(t, []string{"id"}, ids...)
}

// collectParts は、plan の部分ごとに、腕の結果 arms を CollectSQLStageParts で集め、部分の外を combine と rest で集める。
func collectParts(
	t *testing.T, plan domain.SQLStagePlan, arms [][]string, original domain.SQLQueryResult,
	rest ...[]domain.SQLQueryResult,
) (domain.SQLStages, error) {
	t.Helper()

	planParts := plan.Parts()
	if len(planParts) != len(arms) {
		t.Fatalf("parts = %d, want %d", len(planParts), len(arms))
	}

	parts := make([]domain.SQLStages, 0, len(arms))

	for k, p := range planParts {
		results, alone := armResults(t, arms[min(k, len(arms)-1)]...)

		st, err := domain.CollectSQLStageParts(p.Plan(), alone, results, nil)
		if err != nil {
			t.Fatalf("part %d: %v", k, err)
		}

		parts = append(parts, st)
	}

	return domain.CollectSQLStageParts(plan, original, rest, parts)
}

// checkCombined は、部分の外の段階が want で、2 つ目の腕の列を選ぶ段階の行が arms[1] であることを確かめる。
func checkCombined(t *testing.T, stages domain.SQLStages, want []string, arms [][]string) {
	t.Helper()

	if got := describe(stages); !slices.Equal(got, want) {
		t.Errorf("stages = %q, want %q", got, want)
	}

	parts := stages.Parts()
	if len(parts) != len(arms) || describe(parts[1].Stages())[1] != "select ["+strings.Join(arms[1], " ")+"]" {
		t.Errorf("parts = %+v", parts)
	}
}

// planQueryTexts は、部分を単独で流す SQL と、部分の外の段階の SQL を、空白を詰めて並べる。
func planQueryTexts(plan domain.SQLStagePlan) []string {
	var out []string
	for _, p := range plan.Parts() {
		out = append(out, strings.Join(strings.Fields(p.Query().SQL()), " "))
	}

	for _, s := range plan.Stages() {
		for _, q := range s.Queries() {
			out = append(out, strings.Join(strings.Fields(q.SQL()), " "))
		}
	}

	return out
}

// typedArms は、plan の腕ごとに、腕の値 arms を、単独で流した結果の列の型を types にして集める。
func typedArms(t *testing.T, plan domain.SQLStagePlan, arms [][]string, types []string) []domain.SQLStages {
	t.Helper()

	parts := make([]domain.SQLStages, 0, len(arms))

	for k, p := range plan.Parts() {
		results, alone := armResults(t, arms[k]...)

		st, err := domain.CollectSQLStageParts(p.Plan(), retyped(t, alone, types[k]), results, nil)
		if err != nil {
			t.Fatalf("part %d: %v", k, err)
		}

		parts = append(parts, st)
	}

	return parts
}

// retyped は、res の列の型をどれも typ にしたものを返す。typ が空なら、型が分からないものにする。
func retyped(t *testing.T, res domain.SQLQueryResult, typ string) domain.SQLQueryResult {
	t.Helper()

	var types []string

	if typ != "" {
		for range res.Columns() {
			types = append(types, typ)
		}
	}

	out, err := domain.NewSQLTypedResult(res.Columns(), types, res.Rows(), int64(len(res.Rows())))
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// checkPartsOrder は、腕が [1 2] と [3] の plan を、合わせて [1 3 2]、並べて [3 2 1]、LIMIT 2 で [3 2] として集めると、
// 1 の行を LIMIT の外の行にし、結果を 2 行にすることを確かめる。
func checkPartsOrder(t *testing.T, plan domain.SQLStagePlan) {
	t.Helper()

	if !plan.Split() {
		t.Fatalf("unsplit: %v", plan.Unsplit())
	}

	combined := result(t, []string{"id"}, "1", "3", "2")
	sorted := result(t, []string{"id"}, "3", "2", "1")
	limited := result(t, []string{"id"}, "3", "2")

	stages, err := collectParts(t, plan, [][]string{{"1", "2"}, {"3"}}, limited,
		[]domain.SQLQueryResult{combined}, []domain.SQLQueryResult{sorted, limited})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"combine [1 3 2]", "order [3 2] × [0/0/0 1 outside-limit ORDER BY 1 DESC LIMIT 2]"}
	if got := describe(stages); !slices.Equal(got, want) {
		t.Errorf("stages = %q, want %q", got, want)
	}

	if n, ok := stages.ResultRowCount(); !ok || n != 2 {
		t.Errorf("result rows = %d %v, want 2", n, ok)
	}

	if o, ok := plan.Stages()[1].Order(); !ok || o.Limit() != "2" {
		t.Errorf("order = %+v %v, want LIMIT 2", o, ok)
	}
}
