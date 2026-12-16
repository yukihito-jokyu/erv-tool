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
			name: "関数の名前の前置きと、引数の中の関数の名前の前置きは、前の項目の別名と同じ綴りでも列にしない",
			sql: "SELECT s.id, f FROM lt s, s.fn(2) f, pg_catalog.generate_series(1, 5) pg_catalog," +
				" generate_series(1, s.abs(-5)) h",
			kinds: "read/join/join/join/select",
			clauses: []string{
				"",
				"s.fn(2) f",
				"pg_catalog.generate_series(1, 5) pg_catalog",
				"generate_series(1, s.abs(-5)) h",
				"s.id, f",
			},
			reads: 4,
		},
		{
			name:    "引数の副問い合わせの中で同じ別名を定めた列は、前の項目の列にしない",
			sql:     "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(t.n) + 1 FROM lt t)) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(t.n) + 1 FROM lt t)) g", "t.id, g"},
			reads:   2,
		},
		{
			name:    "WITH で始まる引数の副問い合わせの中で同じ別名を定めた列も、前の項目の列にしない",
			sql:     "SELECT t.id, g FROM lt t, generate_series(1, (WITH x AS (TABLE lt) SELECT max(t.n) FROM x t)) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (WITH x AS (TABLE lt) SELECT max(t.n) FROM x t)) g", "t.id, g"},
			reads:   2,
		},
		{
			name:    "引数の副問い合わせの中から前の項目の列を使えば、読む段階に出さない",
			sql:     "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(x.n) FROM lt x WHERE x.id = t.id)) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(x.n) FROM lt x WHERE x.id = t.id)) g", "t.id, g"},
			reads:   1,
		},
		{
			name:    "引用符の別名と引用符の無い別名は、引用符を解いた名前で照らす（\"d\" と d）",
			sql:     `SELECT "d".k, g FROM dso "d", generate_series(1, d.id) g`,
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, d.id) g", `"d".k, g`},
			reads:   1,
		},
		{
			name:    "引用符の無い別名と引用符の別名は、引用符を解いた名前で照らす（d と \"d\"）",
			sql:     `SELECT d.k, g FROM dso d, generate_series(1, "d".id) g`,
			kinds:   "read/join/select",
			clauses: []string{"", `generate_series(1, "d".id) g`, "d.k, g"},
			reads:   1,
		},
		{
			name:    "大文字と小文字の違う引用符の別名（\"D\" と \"d\"）は別の名前",
			sql:     `SELECT "D".k, g FROM dso "D", generate_series(1, "d".id) g`,
			kinds:   "read/join/select",
			clauses: []string{"", `generate_series(1, "d".id) g`, `"D".k, g`},
			reads:   2,
		},
		{
			name:    "スキーマ付きで別名の無い表は、表の名前で照らす",
			sql:     "SELECT dso.k, g FROM public.dso, generate_series(1, dso.id) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, dso.id) g", "dso.k, g"},
			reads:   1,
		},
		{
			name:    "U&\"…\" の名前の「.」の直後の語も、結合や句の語にしない",
			sql:     `SELECT U&"c".left FROM kw c JOIN kw x ON U&"c".left = x.join WHERE U&"c".limit > 0`,
			kinds:   "read/join/filter/select",
			clauses: []string{"", `JOIN kw x ON U&"c".left = x.join`, `U&"c".limit > 0`, `U&"c".left`},
			reads:   2,
		},
		{
			name:    "3 つつないだ名前（schema.table.列）の先頭は、前の項目の別名と同じ綴りでも別名と照らさない（#107）",
			sql:     "SELECT s.id, g FROM lt s, generate_series(1, (SELECT max(s.\"left\".id) FROM s.\"left\")) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(s.\"left\".id) FROM s.\"left\")) g", "s.id, g"},
			reads:   2,
		},
		{
			name: "3 つつないだ名前は、副問い合わせの中の別名の無い schema.table の列と読む（#107）",
			sql: "SELECT public.k, g FROM dso public, generate_series(1, (SELECT max(public.dso.id) FROM " +
				"public.dso)) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(public.dso.id) FROM public.dso)) g", "public.k, g"},
			reads:   2,
		},
		{
			name: "演算子・U&\"…\" の関数・型付きの文字列・COLLATE の名前の前置きは、前の項目の別名と照らさない（#107）",
			sql: "SELECT pg_catalog.id, g FROM lt pg_catalog, generate_series(1, 2 OPERATOR(pg_catalog.+) 1) g, " +
				"generate_series(1, pg_catalog.U&\"abs\"(-3)) h, generate_series(1, pg_catalog.int4 '3') i, " +
				"generate_series(1, length('a' COLLATE pg_catalog.\"C\")) j",
			kinds: "read/join/join/join/join/select",
			clauses: []string{
				"",
				"generate_series(1, 2 OPERATOR(pg_catalog.+) 1) g",
				"generate_series(1, pg_catalog.U&\"abs\"(-3)) h",
				"generate_series(1, pg_catalog.int4 '3') i",
				"generate_series(1, length('a' COLLATE pg_catalog.\"C\")) j",
				"pg_catalog.id, g",
			},
			reads: 5,
		},
		{
			name: "UNION ALL の腕の中で同じ別名を定めた列は、前の項目の列にしない（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(t.n) FROM lt t UNION ALL SELECT 1 " +
				"LIMIT 1)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(t.n) FROM lt t UNION ALL SELECT 1 LIMIT 1)) g",
				"t.id, g",
			},
			reads: 2,
		},
		{
			name:  "UNION ALL の別の腕から前の項目の列を使えば、読む段階に出さない（#107）",
			sql:   "SELECT t.id, g FROM lt t, generate_series(1, (SELECT 1 FROM lt t UNION ALL SELECT t.id LIMIT 1)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT 1 FROM lt t UNION ALL SELECT t.id LIMIT 1)) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name:  "集合演算の末尾の LIMIT は腕の FROM の別名を引かず、前の項目の列を使う（#107）",
			sql:   "SELECT t.id, g FROM lt t, generate_series(1, (SELECT 1 UNION ALL SELECT 2 FROM lt t LIMIT t.id)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT 1 UNION ALL SELECT 2 FROM lt t LIMIT t.id)) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name: "括弧で囲んだ腕の中の LIMIT は、その腕の FROM の別名を引く（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT 1 UNION ALL (SELECT 2 FROM lt t LIMIT " +
				"t.id))) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT 1 UNION ALL (SELECT 2 FROM lt t LIMIT t.id))) g",
				"t.id, g",
			},
			reads: 2,
		},
		{
			name:    "副問い合わせの FROM の ONLY (表) も表として読み、その列を前の項目の列にしない（#107）",
			sql:     "SELECT s.lt.id, g FROM s.lt, generate_series(1, (SELECT max(s.lt.id) FROM ONLY (s.lt))) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(s.lt.id) FROM ONLY (s.lt))) g", "s.lt.id, g"},
			reads:   2,
		},
		{
			name: "WITH の後の TABLE の名前は表の名前で、前の項目の列にしない（#107）",
			sql: "SELECT s.id, g FROM lt s, generate_series(1, (SELECT max(q.id) FROM (WITH w AS (SELECT 1) " +
				"TABLE s.lt) q)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(q.id) FROM (WITH w AS (SELECT 1) TABLE s.lt) q)) g",
				"s.id, g",
			},
			reads: 2,
		},
		{
			name: "WITH の後の VALUES の中の「別名.列」は、前の項目の列にする（#107）",
			sql: "SELECT s.id, g FROM lt s, generate_series(1, (SELECT max(q.x) FROM (WITH w AS (SELECT 1) " +
				"VALUES (s.id)) q(x))) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(q.x) FROM (WITH w AS (SELECT 1) VALUES (s.id)) q(x))) g",
				"s.id, g",
			},
			reads: 1,
		},
		{
			name: "TABLE の後ろの LIMIT の「別名.列」は前の項目の列なので、読む段階に出さない（#107）",
			sql: "SELECT s.id, g FROM lt s, generate_series(1, (SELECT count(*) FROM (TABLE lt LIMIT s.id) q)::int) " +
				"g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT count(*) FROM (TABLE lt LIMIT s.id) q)::int) g",
				"s.id, g",
			},
			reads: 1,
		},
		{
			name: "WITH の後の TABLE の後ろの LIMIT の「別名.列」も、前の項目の列にする（#107）",
			sql: "SELECT s.id, g FROM lt s, generate_series(1, (SELECT count(*) FROM (WITH w AS (SELECT 1) TABLE lt " +
				"LIMIT s.id) q)::int) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT count(*) FROM (WITH w AS (SELECT 1) TABLE lt LIMIT s.id) q)::int) g",
				"s.id, g",
			},
			reads: 1,
		},
		{
			name: "TABLE の後ろの OFFSET の「別名.列」は前の項目の列なので、読む段階に出さない（#107）",
			sql: "SELECT s.id, g FROM lt s, generate_series(1, (SELECT count(*) FROM (TABLE lt OFFSET s.id) q)::int) " +
				"g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT count(*) FROM (TABLE lt OFFSET s.id) q)::int) g",
				"s.id, g",
			},
			reads: 1,
		},
		{
			name: "TABLE の後ろの ORDER BY の「表.列」は、TABLE の表の列で、前の項目の列にしない（#107）",
			sql: "SELECT lt.id, g FROM lt, generate_series(1, (SELECT count(*) FROM (TABLE lt ORDER BY lt.id) " +
				"q)::int) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT count(*) FROM (TABLE lt ORDER BY lt.id) q)::int) g",
				"lt.id, g",
			},
			reads: 2,
		},
		{
			name: "先頭の腕を括弧で囲んだ集合演算の、後ろの腕で定めた別名は、前の項目の列にしない（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, ((SELECT 1 ORDER BY 1 LIMIT 1) UNION ALL " +
				"SELECT max(t.n) FROM lt t LIMIT 1)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, ((SELECT 1 ORDER BY 1 LIMIT 1) UNION ALL SELECT max(t.n) FROM lt t LIMIT 1)) g",
				"t.id, g",
			},
			reads: 2,
		},
		{
			name: "FROM の中の、先頭の腕を括弧で囲んだ集合演算で定めた別名は、前の項目の列にしない（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(q.n) FROM ((SELECT 1 AS n) UNION ALL " +
				"SELECT t.n FROM lt t) q)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(q.n) FROM ((SELECT 1 AS n) UNION ALL SELECT t.n FROM lt t) q)) g",
				"t.id, g",
			},
			reads: 2,
		},
		{
			name: "RETURNING の後ろの型の名前は、別名と同じ綴りでも前の項目の列にしない（#107）",
			sql: `SELECT pg_catalog.id, g FROM lt pg_catalog, generate_series(1, json_value('{"n":2}', '$.n' ` +
				`RETURNING pg_catalog.int4)) g`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, json_value('{"n":2}', '$.n' RETURNING pg_catalog.int4)) g`,
				"pg_catalog.id, g",
			},
			reads: 2,
		},
		{
			name: "XMLTABLE の COLUMNS の型の名前は、前の項目の列にしない（#107）",
			sql: "SELECT pg_catalog.id, xt.n FROM lt pg_catalog, xmltable('/x' PASSING ('<x>1</x>'::xml) " +
				"COLUMNS n pg_catalog.int4 PATH '.') xt",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"xmltable('/x' PASSING ('<x>1</x>'::xml) COLUMNS n pg_catalog.int4 PATH '.') xt",
				"pg_catalog.id, xt.n",
			},
			reads: 2,
		},
		{
			name: "JSON_TABLE の COLUMNS (…) の型の名前は、前の項目の列にしない（#107）",
			sql: `SELECT pg_catalog.id, jt.n FROM lt pg_catalog, json_table('{"n":1}', '$' COLUMNS (m int, ` +
				`n pg_catalog.int4 PATH '$.n')) jt`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`json_table('{"n":1}', '$' COLUMNS (m int, n pg_catalog.int4 PATH '$.n')) jt`,
				"pg_catalog.id, jt.n",
			},
			reads: 2,
		},
		{
			name: "XMLTABLE の COLUMNS の DEFAULT の「別名.列」は、前の項目の列にする（#107）",
			sql: "SELECT t.id, xt.n FROM lt t, xmltable('/x' PASSING ('<x/>'::xml) COLUMNS n int PATH 'y' " +
				"DEFAULT t.n) xt",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"xmltable('/x' PASSING ('<x/>'::xml) COLUMNS n int PATH 'y' DEFAULT t.n) xt",
				"t.id, xt.n",
			},
			reads: 1,
		},
		{
			name: "カンマの後ろの JOIN の ON からは、カンマの前の項目を引かず、前の項目の列にする（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(a.n) FROM lt t, lt a JOIN lt b " +
				"ON b.id = t.id)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(a.n) FROM lt t, lt a JOIN lt b ON b.id = t.id)) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name: "スキーマを書かない表の中から引く「schema.table.列」は、外の同じ表を指しうるので前の項目の列にする（#107）",
			sql: "SELECT lt.id, g FROM s.lt, generate_series(1, (SELECT lt.n FROM lt WHERE lt.id = s.lt.id " +
				"LIMIT 1)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT lt.n FROM lt WHERE lt.id = s.lt.id LIMIT 1)) g",
				"lt.id, g",
			},
			reads: 1,
		},
		{
			name:    "括弧の結合の中で同じ別名を定めた列は、前の項目の列にしない（#107）",
			sql:     "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(t.n) FROM (lt t JOIN lt u ON true))) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(t.n) FROM (lt t JOIN lt u ON true))) g", "t.id, g"},
			reads:   2,
		},
		{
			name: "括弧の結合のある副問い合わせから前の項目の列を使えば、読む段階に出さない（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(x.n) FROM (lt x JOIN lt u ON true) " +
				"WHERE x.id = t.id)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(x.n) FROM (lt x JOIN lt u ON true) WHERE x.id = t.id)) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name:    "副問い合わせの中の U&\"…\" の別名も、同じ別名として照らす（#107）",
			sql:     "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(t.n) FROM lt U&\"t\")) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(t.n) FROM lt U&\"t\")) g", "t.id, g"},
			reads:   2,
		},
		{
			name:    "別名の無い schema.table は、3 つつないだ列の名前で照らす（#107）",
			sql:     "SELECT dso.k, g FROM public.dso, generate_series(1, public.dso.id) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, public.dso.id) g", "dso.k, g"},
			reads:   1,
		},
		{
			name:    "スキーマの無い表は、どのスキーマの表か分からないので、3 つつないだ列の名前と照らさない（#107）",
			sql:     "SELECT dso.k, g FROM dso, generate_series(1, public.dso.id) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, public.dso.id) g", "dso.k, g"},
			reads:   2,
		},
		{
			name:  "U&\"…\" の「別名.」も、解いた名前で照らす（#107）",
			sql:   "SELECT d.k, g FROM dso d, generate_series(1, U&\"d\".id) g, generate_series(1, U&\"\\0064\".id) h",
			kinds: "read/join/join/select",
			clauses: []string{
				"",
				"generate_series(1, U&\"d\".id) g",
				"generate_series(1, U&\"\\0064\".id) h",
				"d.k, g",
			},
			reads: 1,
		},
		{
			name: "副問い合わせの FROM で同じ別名が定まる前の項目の引数からは、前の項目の列を使う（#107）",
			sql: "SELECT t.id, g FROM lt t," +
				" generate_series(1, (SELECT max(x) FROM generate_series(1, t.id) x, lt t)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(x) FROM generate_series(1, t.id) x, lt t)) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name: "副問い合わせの FROM で同じ別名が定まる前の JOIN の ON からは、前の項目の列を使う（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(a.n) FROM lt a JOIN lt b ON b.id = " +
				"t.id JOIN lt t ON true)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(a.n) FROM lt a JOIN lt b ON b.id = t.id JOIN lt t ON true)) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name:    "副問い合わせの FROM の LATERAL でない副問い合わせからは、同じ FROM の別名が見えず、前の項目の列を使う（#107）",
			sql:     "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(q.id) FROM (SELECT t.id) q, lt t)) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, (SELECT max(q.id) FROM (SELECT t.id) q, lt t)) g", "t.id, g"},
			reads:   1,
		},
		{
			name: "WITH の副問い合わせからは、同じ問い合わせの FROM の別名が見えず、前の項目の列を使う（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (WITH w AS (SELECT t.id) SELECT max(w.id) FROM w, " +
				"lt t)) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (WITH w AS (SELECT t.id) SELECT max(w.id) FROM w, lt t)) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name: "別名の無い副問い合わせと FETCH のある副問い合わせからも、前の項目の列を使う",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(x) FROM (SELECT t.id AS x))) g, " +
				"generate_series(1, (SELECT x.n FROM lt x WHERE x.id = t.id FETCH FIRST 1 ROW ONLY)) h",
			kinds: "read/join/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(x) FROM (SELECT t.id AS x))) g",
				"generate_series(1, (SELECT x.n FROM lt x WHERE x.id = t.id FETCH FIRST 1 ROW ONLY)) h",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name: "括弧の結合の中の ON からは、その後で定める別名を引かず、前の項目の列を使う（#107）",
			sql: "SELECT t.id, g FROM lt t," +
				" generate_series(1, (SELECT max(a.n) FROM (lt a JOIN lt b ON b.id = t.id JOIN lt t ON true))) g",
			kinds: "read/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(a.n) FROM (lt a JOIN lt b ON b.id = t.id JOIN lt t ON true))) g",
				"t.id, g",
			},
			reads: 1,
		},
		{
			name: "行全体を表す裸の別名（(t).列・関数の引数の t）は引かないので、関数を単独で読む段階に出す（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (t).id) g," +
				" generate_series(1, length(row_to_json(t)::text)) h",
			kinds: "read/join/join/select",
			clauses: []string{
				"",
				"generate_series(1, (t).id) g",
				"generate_series(1, length(row_to_json(t)::text)) h",
				"t.id, g",
			},
			reads: 3,
		},
		{
			name: "副問い合わせの中の列の別名と WITH の名前は、前の項目の別名と同じ綴りでも前の項目にしない（#107）",
			sql: "SELECT t.id, g FROM lt t, generate_series(1, (SELECT max(t) FROM lt AS x (t))) g," +
				" generate_series(1, (WITH t AS (SELECT 5 n) SELECT count(*) FROM t)::int) h",
			kinds: "read/join/join/select",
			clauses: []string{
				"",
				"generate_series(1, (SELECT max(t) FROM lt AS x (t))) g",
				"generate_series(1, (WITH t AS (SELECT 5 n) SELECT count(*) FROM t)::int) h",
				"t.id, g",
			},
			reads: 3,
		},
		{
			name: "EXTRACT の FROM の前のフィールドは、前の項目の名前と同じ綴りでも行全体にしないので、読む段階に出す（#107）",
			sql: `SELECT "year".n, g.n FROM (VALUES (1)) AS "year" (n),` +
				` generate_series(1, extract(year FROM DATE '0003-01-01')::int) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, extract(year FROM DATE '0003-01-01')::int) AS g (n)`,
				`"year".n, g.n`,
			},
			reads: 2,
		},
		{
			name: "名前付き引数の名前は、前の項目の列の別名と同じ綴りでも列にしないので、読む段階に出す（#107）",
			sql: `SELECT s.month, g.n FROM (VALUES (1)) AS s (month),` +
				` generate_series(1, make_date(year => 2000, month => 1, day => 3) - DATE '2000-01-01') AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, make_date(year => 2000, month => 1, day => 3) - DATE '2000-01-01') AS g (n)`,
				`s.month, g.n`,
			},
			reads: 2,
		},
		{
			name: "2 語の型の名前の後ろの語は、前の項目の名前と同じ綴りでも行全体にしないので、読む段階に出す（#107）",
			sql: `SELECT "precision".n, g.n FROM (VALUES (1)) AS "precision" (n),` +
				` generate_series(1, CAST(3 AS double precision)::int) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, CAST(3 AS double precision)::int) AS g (n)`,
				`"precision".n, g.n`,
			},
			reads: 2,
		},
		{
			name: "ORDER BY の出力列の別名は、前の項目の名前と同じ綴りでも行全体にしないので、読む段階に出す（#107）",
			sql: `SELECT t.n, g.n FROM (VALUES (1)) AS t (n),` +
				` generate_series(1, (SELECT x.n AS t FROM (VALUES (3)) AS x (n) ORDER BY 1, t DESC LIMIT 1)) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT x.n AS t FROM (VALUES (3)) AS x (n) ORDER BY 1, t DESC LIMIT 1)) AS g (n)`,
				`t.n, g.n`,
			},
			reads: 2,
		},
		{
			name: "WINDOW と OVER の窓の名前は、前の項目の名前と同じ綴りでも行全体にしないので、読む段階に出す（#107）",
			sql: `SELECT w.n, g.n FROM (VALUES (1)) AS w (n),` +
				` generate_series(1, (SELECT row_number() OVER w + row_number() OVER (w) FROM (VALUES` +
				` (1)) AS x (n) WINDOW w AS ())::int) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT row_number() OVER w + row_number() OVER (w) FROM (VALUES` +
					` (1)) AS x (n) WINDOW w AS ())::int) AS g (n)`,
				`w.n, g.n`,
			},
			reads: 2,
		},
		{
			name: "値の式でない位置の名前は、前の項目の列の別名と同じ綴りでも列にしないので、読む段階に出す（#107）",
			sql: `SELECT s.year, g.n FROM (VALUES (1, 2, 3, 4)) AS s (year, precision, w, t),` +
				` generate_series(1, extract(year FROM DATE '0003-01-01')::int + CAST(3 AS double precision)::int` +
				` + (SELECT row_number() OVER w FROM (VALUES (1)) AS x (n) WINDOW w AS ())::int` +
				` + (SELECT x.n AS t FROM (VALUES (3)) AS x (n) ORDER BY t LIMIT 1)) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, extract(year FROM DATE '0003-01-01')::int + CAST(3 AS double precision)::int` +
					` + (SELECT row_number() OVER w FROM (VALUES (1)) AS x (n) WINDOW w AS ())::int` +
					` + (SELECT x.n AS t FROM (VALUES (3)) AS x (n) ORDER BY t LIMIT 1)) AS g (n)`,
				`s.year, g.n`,
			},
			reads: 2,
		},
		{
			name: "名前付き引数の名前は、前の項目の名前と同じ綴りでも行全体にしないので、読む段階に出す（#107）",
			sql: `SELECT month.n, g.n FROM (VALUES (1)) AS month (n),` +
				` generate_series(1, make_date(year => 2000, month => 1, day => 3) - DATE '2000-01-01') AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, make_date(year => 2000, month => 1, day => 3) - DATE '2000-01-01') AS g (n)`,
				`month.n, g.n`,
			},
			reads: 2,
		},
		{
			name:  "列の別名の並びにある裸の列は引かないので、関数を単独で読む段階に出す（#107）",
			sql:   `SELECT s.y, g.n FROM (VALUES (1)) AS s (y), generate_series(1, y + 1) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, y + 1) AS g (n)`,
				`s.y, g.n`,
			},
			reads: 2,
		},
		{
			name: "GROUP BY・窓の ORDER BY・ORDER BY の裸の列は引かないので、関数を単独で読む段階に出す（#107）",
			sql: `SELECT s.y, g.n FROM (VALUES (1)) AS s (y),` +
				` generate_series(1, (SELECT count(*) FROM (VALUES (1)) AS x (n) GROUP BY y)::int` +
				` + (SELECT row_number() OVER (ORDER BY y) FROM (VALUES (1)) AS x (n))::int` +
				` + (SELECT row_number() OVER w FROM (VALUES (1)) AS x (n) WINDOW w AS (ORDER BY y))::int` +
				` + (SELECT x.n FROM (VALUES (1)) AS x (n) ORDER BY y LIMIT 1)) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT count(*) FROM (VALUES (1)) AS x (n) GROUP BY y)::int` +
					` + (SELECT row_number() OVER (ORDER BY y) FROM (VALUES (1)) AS x (n))::int` +
					` + (SELECT row_number() OVER w FROM (VALUES (1)) AS x (n) WINDOW w AS (ORDER BY y))::int` +
					` + (SELECT x.n FROM (VALUES (1)) AS x (n) ORDER BY y LIMIT 1)) AS g (n)`,
				`s.y, g.n`,
			},
			reads: 2,
		},
		{
			name: "キーワードの LAST・ROWS・WITHOUT・END・NULL は、前の項目と同じ綴りでも引かないので、関数を単独で読む段階に出す（#107）",
			sql: `SELECT "null".last, g.n FROM (VALUES (1, 2, 3, 4)) AS "null" (last, rows, without, "end"),` +
				` generate_series(1, (SELECT x.n FROM (VALUES (2)) AS x (n) ORDER BY x.n NULLS LAST LIMIT 1)` +
				` + (SELECT count(*) OVER (ORDER BY x.n ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)` +
				` FROM (VALUES (1)) AS x (n))::int` +
				` + extract(year FROM CAST('0002-01-01' AS timestamp without time zone))::int` +
				` + CASE WHEN true THEN 2 ELSE 1 END + coalesce(null, 2) + coalesce(null::int, 2)) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT x.n FROM (VALUES (2)) AS x (n) ORDER BY x.n NULLS LAST LIMIT 1)` +
					` + (SELECT count(*) OVER (ORDER BY x.n ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)` +
					` FROM (VALUES (1)) AS x (n))::int` +
					` + extract(year FROM CAST('0002-01-01' AS timestamp without time zone))::int` +
					` + CASE WHEN true THEN 2 ELSE 1 END + coalesce(null, 2) + coalesce(null::int, 2)) AS g (n)`,
				`"null".last, g.n`,
			},
			reads: 2,
		},
		{
			name: "GROUP BY の出力列の別名は、前の項目の列の別名と同じ綴りでも引かないので、関数を単独で読む段階に出す（#107）",
			sql: `SELECT s.y, g.n FROM (VALUES (10)) AS s (y),` +
				` generate_series(1, (SELECT x.n % 2 AS y FROM (VALUES (1), (2)) AS x (n)` +
				` GROUP BY y ORDER BY 1 DESC LIMIT 1)::int) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT x.n % 2 AS y FROM (VALUES (1), (2)) AS x (n)` +
					` GROUP BY y ORDER BY 1 DESC LIMIT 1)::int) AS g (n)`,
				`s.y, g.n`,
			},
			reads: 2,
		},
		{
			name: "ORDER BY の関数の既定の出力列の名前は、前の項目の列の別名と同じ綴りでも引かないので、関数を単独で読む段階に出す（#107）",
			sql: `SELECT s.length, g.n FROM (VALUES (99)) AS s (length),` +
				` generate_series(1, (SELECT length('ab') FROM (VALUES (1)) AS x (n)` +
				` ORDER BY length LIMIT 1)) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT length('ab') FROM (VALUES (1)) AS x (n)` +
					` ORDER BY length LIMIT 1)) AS g (n)`,
				`s.length, g.n`,
			},
			reads: 2,
		},
		{
			name: "読めない FROM の列の別名は、前の項目の名前と同じ綴りでも引かないので、関数を単独で読む段階に出す（#107）",
			sql: `SELECT t.id, g.n FROM lt t,` +
				` generate_series(1, (SELECT count(*) FROM ROWS FROM (generate_series(1, 2)) AS x (t))::int` +
				` + (SELECT count(*) FROM lt AS x (t) TABLESAMPLE SYSTEM (100))::int) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT count(*) FROM ROWS FROM (generate_series(1, 2)) AS x (t))::int` +
					` + (SELECT count(*) FROM lt AS x (t) TABLESAMPLE SYSTEM (100))::int) AS g (n)`,
				`t.id, g.n`,
			},
			reads: 2,
		},
		{
			name: "内の副問い合わせと CTE の列は、前の項目の列の別名と同じ綴りでも引かないので、関数を単独で読む段階に出す（#107）",
			sql: `SELECT s.n, g.n FROM (VALUES (1)) AS s (n),` +
				` generate_series(1, (SELECT n FROM (SELECT 2 AS n) AS c)` +
				` + (WITH c (n) AS (SELECT 2) SELECT n FROM c)) AS g (n)`,
			kinds: "read/join/select",
			clauses: []string{
				"",
				`generate_series(1, (SELECT n FROM (SELECT 2 AS n) AS c)` +
					` + (WITH c (n) AS (SELECT 2) SELECT n FROM c)) AS g (n)`,
				`s.n, g.n`,
			},
			reads: 2,
		},
		{
			name:    "列の別名を付けた表の「別名.列」も、前の項目の列なので読む段階に出さない（#107）",
			sql:     "SELECT t.a, g FROM lt AS t (a, b), generate_series(1, t.a) g",
			kinds:   "read/join/select",
			clauses: []string{"", "generate_series(1, t.a) g", "t.a, g"},
			reads:   1,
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
			name:    "先頭が LATERAL でも、読める項目が 1 つあれば分ける（#104）",
			sql:     "SELECT q.id FROM LATERAL (SELECT 1 AS id) q CROSS JOIN orders o",
			kinds:   "read/join/select",
			clauses: []string{"", "CROSS JOIN orders o", "q.id"},
			reads:   1,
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

			plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, params(9))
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

			stages := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, tt.sql, params(2)).Stages()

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
		{name: "FROM の無い腕のある UNION", sql: "SELECT 1 UNION SELECT a FROM u", want: "no FROM"},
		{name: "再帰の CTE", sql: "WITH RECURSIVE x AS (SELECT 1) SELECT * FROM x", want: "WITH RECURSIVE"},
		{name: "FETCH FIRST", sql: "SELECT a FROM t FETCH FIRST 1 ROWS ONLY", want: "FETCH"},
		{name: "FOR UPDATE", sql: "SELECT a FROM t FOR UPDATE", want: "FOR"},
		{name: "括弧で包んだ結合", sql: "SELECT * FROM a JOIN (b JOIN c ON true) ON true", want: "parenthesized join"},
		{name: "別名の無い副問い合わせ", sql: "SELECT * FROM (SELECT 1)", want: "subquery without alias"},
		{name: "FROM が無い", sql: "SELECT 1", want: "no FROM"},
		{name: "文が 2 つ", sql: "SELECT a FROM t; SELECT b FROM u", want: "more than one statement"},
		{name: "句の順が違う", sql: "SELECT a FROM t LIMIT 1 WHERE a", want: "out of order"},
		{name: "TABLESAMPLE", sql: "SELECT a FROM t TABLESAMPLE SYSTEM (10)", want: "FROM item"},
		{name: "WITH の後ろが名前と「.」で続く数", sql: "WITH 00000000000 A.0.0", want: ": WITH"},
		{name: "WITH の中の a.b.c の形の名前", sql: "WITH r AS (SELECT t.a.b FROM t) SELECT 1", want: "no FROM"},
		{
			name: "LATERAL の副問い合わせだけを読む（#104）",
			sql:  "SELECT q.id FROM LATERAL (SELECT n.id FROM an n) q WHERE q.id IS NULL",
			want: "no FROM item can be read alone",
		},
		{
			name: "LATERAL の関数だけを読む（#104）",
			sql:  "SELECT g FROM LATERAL generate_series(1, 3) g WHERE g > 1",
			want: "no FROM item can be read alone",
		},
		{
			name: "LATERAL の関数だけを読み、WHERE が無い（#104）",
			sql:  "SELECT g FROM LATERAL generate_series(1, 3) g ORDER BY g",
			want: "no FROM item can be read alone",
		},
		{
			name: "LATERAL の項目が 2 つで、読める項目が無い（#104）",
			sql:  "SELECT h FROM LATERAL generate_series(1, 3) g, LATERAL generate_series(1, g) h",
			want: "no FROM item can be read alone",
		},
		{
			name:    "SQL の動きを流せない DB の種類",
			dialect: domain.Dialect("oracle"),
			sql:     "SELECT a FROM t",
			want:    "dialect oracle",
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
	plan := domain.PlanSQLStages(domain.DialectPostgres, domain.SQLMode{}, sql, params(3))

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
