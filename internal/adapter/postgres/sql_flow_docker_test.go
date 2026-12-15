//go:build docker

package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// exampleSQL は、examples/postgres/erv.yaml の sqlFlows[0].sql（デザイン「SQL の動き」の SQL）。
const exampleSQL = `SELECT c.name, SUM(o.amount) AS total
FROM orders o
JOIN customers c ON c.id = o.customer_id
WHERE c.tenant_id = $1
  AND o.invoiced_at IS NULL
GROUP BY c.name
ORDER BY total DESC LIMIT 10;
`

// TestSQLFlowDesign は、examples/postgres の最後の版にデザインの行を入れ、デザインの SQL を段階ごとに流す。
// 段階 3 の行と外れた理由、最後の段階の行数がデザインと同じになることを確かめる。
func TestSQLFlowDesign(t *testing.T) {
	t.Parallel()

	checkExampleSQL(t)

	server := startServer(t)

	t.Run("superuser", func(t *testing.T) {
		t.Parallel()
		checkSQLFlowDesign(t, migratedDatabase(t, server))
	})
	t.Run("superuser でない作業用の DB の持ち主（database.url の形）", func(t *testing.T) {
		t.Parallel()
		checkSQLFlowDesign(t, migratedDatabase(t, appUser(t, server)))
	})
}

// TestSQLFlowParamType は、段階の SQL でパラメータの型が決まらないときの扱いを確かめる。
func TestSQLFlowParamType(t *testing.T) {
	t.Parallel()

	db := migratedDatabase(t, startServer(t))

	// 元の SQL は、先に読む SELECT の列の o.customer_id = $1 から $1 の型が決まる。
	// 条件の段階の SQL は SELECT の列を持たず、$1 IS NOT NULL だけでは型が決まらないので、1 段階に落とす。
	const untyped = "SELECT o.id, o.customer_id = $1 AS mine FROM orders o WHERE $1 IS NOT NULL"

	out, err := collectSQLFlow(t, db, untyped, "11")
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("unsplit: %s", out.Unsplit)

	if !strings.Contains(out.Unsplit, "$1::int") || len(out.Stages) != 1 || rowCount(out) != 5 {
		t.Errorf("got unsplit %q, %d stages, %d rows; want one stage of 5 rows with the $1::int hint",
			out.Unsplit, len(out.Stages), rowCount(out))
	}

	// 型を書けば、読む・条件・列を選ぶの 3 段階に分けられる。
	out, err = collectSQLFlow(t, db, strings.Replace(untyped, "$1 IS", "$1::bigint IS", 1), "11")
	if err != nil {
		t.Fatal(err)
	}

	if out.Unsplit != "" || len(out.Stages) != 3 || rowCount(out) != 5 {
		t.Errorf("typed: got unsplit %q, %d stages, %d rows; want 3 stages of 5 rows", out.Unsplit, len(out.Stages),
			rowCount(out))
	}

	// 元の SQL で型が決まらなければ、誤りとして返す。
	_, err = collectSQLFlow(t, db, "SELECT o.id FROM orders o WHERE $1 IS NULL", "11")
	t.Logf("err: %v", err)

	if !errors.Is(err, domain.ErrSQLParamType) {
		t.Errorf("err = %v, want %v", err, domain.ErrSQLParamType)
	}
}

// shapeFlowSetup は、TestSQLFlowShapes の表と行。a は (id, k)、b は id だけ。
// dup は全く同じ値の行を 2 つ、allnull は全部の列が NULL の行を持つ。dso は k が 2 の行を 2 つ持ち、
// ORDER BY の無い DISTINCT ON (k) が先に入れた (2, 3) を選ぶ。log_call は呼ぶたびに audit に行を足す。
const shapeFlowSetup = "CREATE TABLE a (id int, k int); CREATE TABLE b (id int);" +
	"INSERT INTO a VALUES (1, 1), (2, 1), (3, 2); INSERT INTO b VALUES (1), (4);" +
	"CREATE TABLE dup (id int, k int); INSERT INTO dup VALUES (1, 1), (1, 1), (2, 2);" +
	"CREATE TABLE allnull (id int, k int); INSERT INTO allnull VALUES (1, 1), (NULL, NULL);" +
	"CREATE TABLE dso (k int, id int); INSERT INTO dso VALUES (1, 1), (2, 3), (2, 4);" +
	"CREATE TABLE audit (id int);" +
	`CREATE TABLE kw ("left" int, "join" int, "limit" int); INSERT INTO kw VALUES (1, 1, 1), (2, 3, 0);` +
	"CREATE FUNCTION log_call(x int) RETURNS int LANGUAGE sql AS $$ INSERT INTO audit VALUES (x); SELECT x $$"

// orderedAggSetup は、ORDER BY を付けると計画が変わり、string_agg と sum(float8) の値が変わる表。
// enable_sort を切ると、ORDER BY の無い GROUP BY は表を順に読む HashAggregate、ORDER BY のあるものは
// (k, s DESC) の索引を読む GroupAggregate になり、まとまりの中の行の順が逆になる。
// rightJoinSetup は、UPDATE・DELETE の対象 rt と、0 行の ra、1 行の rb。
const rightJoinSetup = "CREATE TABLE rt (id int PRIMARY KEY, v text); CREATE TABLE ra (id int PRIMARY KEY);" +
	"CREATE TABLE rb (id int PRIMARY KEY, label text);" +
	"INSERT INTO rt VALUES (1, 'old'), (2, 'stay'); INSERT INTO rb VALUES (1, 'new')"

const orderedAggSetup = "CREATE TABLE ag (id int, k int, s text, v float8);" +
	"INSERT INTO ag VALUES (1, 1, 'a', 1e16), (2, 1, 'b', -1e16), (3, 1, 'c', 1), (4, 2, 'd', 0.5);" +
	"CREATE INDEX ag_k_s ON ag (k, s DESC);" +
	"DO $$ BEGIN EXECUTE format('ALTER DATABASE %I SET enable_sort = off', current_database()); END $$"

// distinctAggSetup は、ORDER BY を付けると計画が変わり、SELECT DISTINCT の前の string_agg の値と、
// 同じ値の重なり方が変わる表。enable_sort を切ると、ORDER BY のあるものは (k, g, s DESC) の索引を読む。
const distinctAggSetup = "CREATE TABLE dg (k int, g int, s text);" +
	"INSERT INTO dg VALUES (1, 1, 'a'), (1, 1, 'b'), (1, 2, 'a,b'), (1, 3, 'e'), (1, 3, 'f'), (1, 4, 'f,e');" +
	"CREATE INDEX dg_k_g_s ON dg (k, g, s DESC);" +
	"DO $$ BEGIN EXECUTE format('ALTER DATABASE %I SET enable_sort = off', current_database()); END $$"

// TestSQLFlowShapes は、デザインの例に無い形も PostgreSQL で段階に分けて流せることを確かめる。
// stages は段階の種類と、行の集まりごとの行の数。dropped は外れた行を「最初の列の値 理由」にして並べたもの
// （ORDER BY の無い段階の行の順は決まらないため）。whole は 1 段階に落とすか。sourceRows は、段階ごとの行の SourceRows を
// 並べたもので、空なら比べない。
func TestSQLFlowShapes(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	tests := []struct {
		name       string
		sql        string
		stages     string
		dropped    string
		whole      bool
		sourceRows string
		setup      string
		values     string
		// count は、結果の行数。-1 なら行数もカードも出さない。空なら比べない。reason は、1 段階に落とした理由に含む言葉。
		count  string
		reason string
		// parts は、本体の前に分けた部分ごとの「種類 名前 段階の種類:集まりごとの行の数/…」を「 | 」でつないだもの。
		parts string
	}{
		{
			name:    "LEFT JOIN は相手の無い右の行だけを外す",
			sql:     "SELECT a.id, b.id FROM a LEFT JOIN b ON b.id = a.id",
			stages:  "read:3,2/join:3/select:3",
			dropped: "4 no-partner",
		},
		{
			name:   "FULL JOIN はどちらも外さない",
			sql:    "SELECT * FROM a FULL JOIN b ON b.id = a.id",
			stages: "read:3,2/join:4/select:4",
		},
		{
			name:    "カンマ区切りとスキーマ付きの別名の無い表",
			sql:     "SELECT * FROM public.a, b WHERE a.id = b.id",
			stages:  "read:3,2/join:6/filter:1/select:1",
			dropped: "1 condition, 2 condition, 2 condition, 3 condition, 3 condition",
		},
		{
			name: "LATERAL と別名の無い関数",
			sql: "SELECT a.id, l.v, generate_series FROM a CROSS JOIN LATERAL (SELECT a.id * 10 AS v) l" +
				" JOIN generate_series(1, 2) ON generate_series = a.k",
			stages:  "read:3,2/join:3/join:3/select:3",
			dropped: "",
		},
		{
			name:    "VALUES の副問い合わせ",
			sql:     "SELECT v.x FROM (VALUES (1), (2)) AS v(x) WHERE v.x > 1",
			stages:  "read:2/filter:1/select:1",
			dropped: "1 condition",
		},
		{
			name:    "HAVING で外れたまとまり",
			sql:     "SELECT a.k, count(*) FROM a GROUP BY a.k HAVING count(*) > 1 ORDER BY a.k",
			stages:  "read:3/group:2/having:1/order:1",
			dropped: "2 having",
		},
		{
			name:    "LIMIT で外れた行",
			sql:     "SELECT a.id FROM a ORDER BY a.id LIMIT 1",
			stages:  "read:3/select:3/order:1",
			dropped: "2 outside-limit, 3 outside-limit",
		},
		{
			name:    "ORDER BY の無い LIMIT で外れた行",
			sql:     "SELECT 1 AS x FROM a LIMIT 1",
			stages:  "read:3/select:3/order:1",
			dropped: "1 outside-limit, 1 outside-limit",
		},
		{
			name:   "DISTINCT ON で、並べ替えの段階に前の段階に無い行が出るなら 1 段階に落とす",
			sql:    "SELECT DISTINCT ON (a.k) a.k, a.id FROM a ORDER BY a.k, a.id DESC",
			stages: "whole:2",
			whole:  true,
		},
		{
			name:   "DISTINCT ON で、LIMIT の前の行が前の段階の行と違うなら 1 段階に落とす",
			sql:    "SELECT DISTINCT ON (d.k) d.k, d.id FROM dso d ORDER BY d.k, d.id DESC LIMIT 1",
			stages: "whole:1",
			whole:  true,
		},
		{
			name:    "DISTINCT ON でも、LIMIT の前の行が前の段階の行と同じなら分ける",
			sql:     "SELECT DISTINCT ON (d.k) d.k, d.id FROM dso d ORDER BY d.k, d.id LIMIT 1",
			stages:  "read:3/select:2/order:1",
			dropped: "2 outside-limit",
		},
		{
			name:    "元の SQL が呼んだ関数の変更は、段階の SQL に見えない",
			sql:     "SELECT a.id, log_call(a.id) FROM a LEFT JOIN audit au ON au.id = a.id",
			stages:  "read:3,0/join:3/select:3",
			dropped: "",
		},
		{
			name:       "全く同じ値の行は、出てくる順に別の行を指す",
			sql:        "SELECT d.id FROM dup d JOIN b ON b.id = d.id",
			stages:     "read:3,2/join:2/select:2",
			dropped:    "2 no-partner, 4 no-partner",
			sourceRows: "read:[0 -1] [1 -1] [2 -1],[-1 0] [-1 1]/join:[0 0] [1 0]/select:",
		},
		{
			name:    "ON の中の関数 left・right は結合の語にしない",
			sql:     "SELECT a.id FROM a JOIN b ON left(a.id::text, 1) = right(b.id::text, 1)",
			stages:  "read:3,2/join:1/select:1",
			dropped: "2 no-partner, 3 no-partner, 4 no-partner",
		},
		{
			name:       "全部の列が NULL の行も、読む段階では自分の行を指す",
			sql:        "SELECT n.id FROM allnull n LEFT JOIN b ON b.id = n.id",
			stages:     "read:2,2/join:2/select:2",
			dropped:    "4 no-partner",
			sourceRows: "read:[0 -1] [1 -1],[-1 0] [-1 1]/join:[0 0] [1 -1]/select:",
		},
		{
			name:       "INNER JOIN の ON で使われた、全部の列が NULL の行は、結合の段階でも自分の行を指す",
			sql:        "SELECT n.id, b.id FROM allnull n JOIN b ON n.id IS NULL",
			stages:     "read:2,2/join:2/select:2",
			dropped:    "1 no-partner",
			sourceRows: "read:[0 -1] [1 -1],[-1 0] [-1 1]/join:[1 0] [1 1]/select:",
		},
		{
			name:    "LEFT JOIN で相手の無い、全部の列が NULL の右の行は外れた理由に載せる",
			sql:     "SELECT a.id FROM a LEFT JOIN allnull n ON n.id = a.id",
			stages:  "read:3,2/join:3/select:3",
			dropped: "NULL no-partner",
		},
		{
			name:    "RIGHT JOIN で相手の無い、全部の列が NULL の左の行は外れた理由に載せる",
			sql:     "SELECT b.id FROM allnull n RIGHT JOIN b ON b.id = n.id",
			stages:  "read:2,2/join:2/select:2",
			dropped: "NULL no-partner",
		},
		{
			name:       "関数の値が NULL の行は、NULL で埋めた側と見分けられないので、どの行も指さず外しもしない",
			sql:        "SELECT a.id, g FROM a LEFT JOIN nullif(1, 1) g ON g = a.id",
			stages:     "read:3,1/join:3/select:3",
			dropped:    "",
			sourceRows: "read:[0 -1] [1 -1] [2 -1],[-1 0]/join:[0 -1] [1 -1] [2 -1]/select:",
		},
		{
			name:       "全部の列が NULL の行も、INNER JOIN で相手が無ければ外れた理由に載せる",
			sql:        "SELECT n.id FROM allnull n JOIN b ON b.id = n.id",
			stages:     "read:2,2/join:1/select:1",
			dropped:    "4 no-partner, NULL no-partner",
			sourceRows: "read:[0 -1] [1 -1],[-1 0] [-1 1]/join:[0 0]/select:",
		},
		{
			name:   "行の順で値が変わる集約は、ORDER BY で計画が変わっても、LIMIT が無ければ分ける（#88）",
			sql:    "SELECT ag.k, string_agg(ag.s, ','), sum(ag.v) FROM ag GROUP BY ag.k ORDER BY ag.k",
			setup:  orderedAggSetup,
			stages: "read:4/group:2/order:2",
			values: "group:1|a,b,c|1 2|d|0.5/order:1|c,b,a|0 2|d|0.5",
		},
		{
			name:   "行の順で値が変わる集約で、LIMIT があれば 1 段階に落とす（#88 の範囲の外）",
			sql:    "SELECT ag.k, string_agg(ag.s, ','), sum(ag.v) FROM ag GROUP BY ag.k ORDER BY ag.k LIMIT 1",
			setup:  orderedAggSetup,
			stages: "whole:1",
			whole:  true,
		},
		{
			name:   "GROUP BY でも、DISTINCT ON で並べ替えの段階の行が変われば 1 段階に落とす",
			sql:    "SELECT DISTINCT ON (d.k) d.k, d.id FROM dso d GROUP BY d.k, d.id ORDER BY d.k, d.id DESC",
			stages: "whole:2",
			whole:  true,
		},
		{
			name:   "GROUP BY でも、SELECT DISTINCT で並べ替えの段階の行が変われば 1 段階に落とす（まとまりと行の対応が変わる）",
			sql:    "SELECT DISTINCT dg.k, string_agg(dg.s, ',') AS x FROM dg GROUP BY dg.k, dg.g ORDER BY dg.k",
			setup:  distinctAggSetup,
			stages: "whole:3",
			whole:  true,
		},
		{
			name:    "「.」の直後の left・join・limit は、結合や句の語にしない（#88）",
			sql:     "SELECT c.left FROM kw c JOIN kw x ON c.left = x.join WHERE c.limit > 0",
			stages:  "read:2,2/join:1/filter:1/select:1",
			dropped: "2 no-partner, 2 no-partner",
		},
		{
			name:    "LATERAL と書かない関数が前の項目の列を使うなら、読む段階に出さずに分ける（#88）",
			sql:     "SELECT d.k, g FROM dso d, generate_series(1, d.id) g",
			setup:   "INSERT INTO dso VALUES (3, 0)",
			stages:  "read:4/join:8/select:8",
			dropped: "3 no-partner",
		},
		{
			name: "引数の副問い合わせの中で同じ別名を定めた関数は、前の項目を使わないので読む段階に出す",
			sql: "SELECT d.id, g FROM dso d" +
				" JOIN generate_series(1, (SELECT max(d.id) + 1 FROM dso d)) g ON g = d.id",
			stages:  "read:3,5/join:3/select:3",
			dropped: "2 no-partner, 5 no-partner",
		},
		{
			name: "関数の名前の前置きが前の項目の別名と同じ綴りでも、前の項目を使わないので読む段階に出す",
			sql:  "SELECT s.id, f FROM a s JOIN s.fn(5) f ON f = s.id",
			setup: "CREATE SCHEMA s;" +
				" CREATE FUNCTION s.fn(n int) RETURNS SETOF int LANGUAGE sql AS $$ SELECT generate_series(1, n) $$",
			stages:  "read:3,5/join:3/select:3",
			dropped: "4 no-partner, 5 no-partner",
		},
		{
			name:    "引用符の別名と引用符の無い「別名.」は、同じ名前として照らす",
			sql:     `SELECT "d".k, g FROM dso "d", generate_series(1, d.id) g`,
			stages:  "read:3/join:8/select:8",
			dropped: "",
		},
		{
			name:    "3 つつないだ名前の先頭が前の項目の別名と同じ綴りでも、前の項目を使わないので読む段階に出す（#107）",
			sql:     `SELECT s.id, g FROM a s, generate_series(1, (SELECT max(s."left".id) FROM s."left")) g`,
			setup:   `CREATE SCHEMA s; CREATE TABLE s."left" (id int); INSERT INTO s."left" VALUES (1), (2)`,
			stages:  "read:3,2/join:6/select:6",
			dropped: "",
		},
		{
			name:    "別名の無い schema.table の列を 3 つつないだ名前で使う関数は、読む段階に出さずに分ける（#107）",
			sql:     "SELECT dso.k, g FROM public.dso, generate_series(1, public.dso.id) g",
			stages:  "read:3/join:8/select:8",
			dropped: "",
		},
		{
			name: "副問い合わせの FROM で同じ別名が定まる前の項目から前の項目の列を使えば、読む段階に出さない（#107）",
			sql: "SELECT d.k, g FROM dso d," +
				" generate_series(1, (SELECT max(x) FROM generate_series(1, d.id) x, a d)) g",
			stages:  "read:3/join:8/select:8",
			dropped: "",
		},
		{
			name:    "U&\"…\" の別名も、前の項目の別名として照らす（#107）",
			sql:     `SELECT U&"d".k, g FROM dso U&"d", generate_series(1, d.id) g`,
			stages:  "read:3/join:8/select:8",
			dropped: "",
		},
		{
			name:    "副問い合わせの FROM の ONLY (表) の列は、前の項目の列にしないので読む段階に出す（#107）",
			sql:     "SELECT lt.id, g FROM s.lt, generate_series(1, (SELECT max(s.lt.id) FROM ONLY (s.lt))) g",
			setup:   "CREATE SCHEMA s; CREATE TABLE s.lt (id int); INSERT INTO s.lt VALUES (1), (2)",
			stages:  "read:2,2/join:4/select:4",
			dropped: "",
		},
		{
			name: "集合演算の末尾の LIMIT の「別名.列」は前の項目の列なので、読む段階に出さない（#107）",
			sql: "SELECT t.id, g FROM a t," +
				" generate_series(1, (SELECT 1 UNION ALL SELECT 2 FROM a t LIMIT t.id - t.id + 1)) g",
			stages:  "read:3/join:3/select:3",
			dropped: "",
		},
		{
			name: "WITH の後の TABLE の名前は表の名前なので、読む段階に出す（#107）",
			sql: "SELECT s.id, g FROM a s," +
				" generate_series(1, (SELECT count(*) FROM (WITH w AS (SELECT 1) TABLE s.lt) q)::int) g",
			setup:   "CREATE SCHEMA s; CREATE TABLE s.lt (id int); INSERT INTO s.lt VALUES (1), (2)",
			stages:  "read:3,2/join:6/select:6",
			dropped: "",
		},
		{
			name: "TABLE の後ろの LIMIT の「別名.列」は前の項目の列なので、読む段階に出さない（#107）",
			sql: "SELECT t.id, g FROM a t," +
				" generate_series(1, (SELECT count(*) FROM (TABLE a LIMIT t.id) q)::int) g",
			stages:  "read:3/join:6/select:6",
			dropped: "",
		},
		{
			name: "WITH の後の TABLE の後ろの OFFSET の「別名.列」も前の項目の列なので、読む段階に出さない（#107）",
			sql: "SELECT t.id, g FROM a t," +
				" generate_series(1, (SELECT count(*) FROM (WITH w AS (SELECT 1) TABLE a OFFSET t.id) q)::int) g",
			stages:  "read:3/join:3/select:3",
			dropped: "3 no-partner",
		},
		{
			name: "先頭の腕を括弧で囲んだ集合演算の後ろの腕で定めた別名は、前の項目の列にしないので読む段階に出す（#107）",
			sql: "SELECT t.id, g FROM a t," +
				" generate_series(1, ((SELECT 1 ORDER BY 1 LIMIT 1) UNION ALL SELECT max(t.k) FROM a t LIMIT 1)) g",
			stages:  "read:3,1/join:3/select:3",
			dropped: "",
		},
		{
			name: "RETURNING の後ろの型の名前は前の項目の列にしないので、読む段階に出す（#107）",
			sql: "SELECT pg_catalog.id, g FROM a pg_catalog," +
				` generate_series(1, json_value('{"n":2}', '$.n' RETURNING pg_catalog.int4)) g`,
			stages:  "read:3,2/join:6/select:6",
			dropped: "",
		},
		{
			name: "JSON_TABLE の COLUMNS (…) の型の名前は前の項目の列にしないので、読む段階に出す（#107）",
			sql: "SELECT pg_catalog.id, jt.n FROM a pg_catalog," +
				` json_table('{"n":1}', '$' COLUMNS (n pg_catalog.int4 PATH '$.n')) jt`,
			stages:  "read:3,1/join:3/select:3",
			dropped: "",
		},
		{
			name: "カンマの後ろの JOIN の ON は、カンマの前の項目を引かず前の項目の列を使うので、読む段階に出さない（#107）",
			sql: "SELECT t.id, g FROM a t," +
				" generate_series(1, (SELECT max(x.id) FROM a t, a x JOIN b y ON y.id = t.id)) g",
			stages:  "read:3/join:3/select:3",
			dropped: "2 no-partner, 3 no-partner",
		},
		{
			name: "スキーマを書かない表の中から引く「schema.table.列」は、外の同じ表を指すので読む段階に出さない（#107）",
			sql: "SELECT lt.id, g FROM s.lt," +
				" generate_series(1, (SELECT count(*) FROM lt WHERE lt.id = s.lt.id)::int) g",
			setup: "CREATE SCHEMA s; CREATE TABLE s.lt (id int); INSERT INTO s.lt VALUES (1), (2);" +
				" CREATE TABLE lt (id int); INSERT INTO lt VALUES (1)",
			stages:  "read:2/join:1/select:1",
			dropped: "2 no-partner",
		},
		{
			name:   "(t).列 の裸の t は引かないので、関数を単独で読む SQL を DB が断り、誤った行を出さずに 1 段階に落とす（#107）",
			sql:    "SELECT t.id, g FROM a t, generate_series(1, (t).id) g",
			stages: "whole:6",
			whole:  true,
			count:  "6",
			reason: "stage 1 (read)",
		},
		{
			name:   "関数の引数の裸の t も引かないので、DB が断り、誤った行を出さずに 1 段階に落とす（#107）",
			sql:    "SELECT t.id, g FROM a t, generate_series(1, (row_to_json(t)->>'k')::int) g",
			stages: "whole:4",
			whole:  true,
			count:  "4",
			reason: "stage 1 (read)",
		},
		{
			name: "EXTRACT の FROM の前のフィールドは行全体ではないので、関数を読む段階に出す（#107）",
			sql: `SELECT "year".id, g FROM a "year",` +
				` generate_series(1, extract(year FROM DATE '0003-01-01')::int) g`,
			stages:  "read:3,3/join:9/select:9",
			dropped: "",
		},
		{
			name: "名前付き引数の名前は列ではないので、関数を読む段階に出す（#107）",
			sql: `SELECT s.month, g FROM a AS s (month), generate_series(1, make_date(year => 2000,` +
				` month => 1, day => 3) - DATE '2000-01-01') g`,
			stages:  "read:3,2/join:6/select:6",
			dropped: "",
		},
		{
			name: "2 語の型の名前の後ろの語は行全体ではないので、関数を読む段階に出す（#107）",
			sql: `SELECT "precision".id, g FROM a "precision",` +
				` generate_series(1, CAST(3 AS double precision)::int) g`,
			stages:  "read:3,3/join:9/select:9",
			dropped: "",
		},
		{
			name: "副問い合わせの ORDER BY の出力列の別名は行全体ではないので、関数を読む段階に出す（#107）",
			sql: `SELECT t.id, g FROM a t,` +
				` generate_series(1, (SELECT x.id AS t FROM a x ORDER BY 1, t DESC LIMIT 1)) g`,
			stages:  "read:3,1/join:3/select:3",
			dropped: "",
		},
		{
			name: "WINDOW と OVER の窓の名前は行全体ではないので、関数を読む段階に出す（#107）",
			sql: `SELECT w.id, g FROM a w, generate_series(1, (SELECT row_number() OVER w +` +
				` row_number() OVER (w) FROM a x WINDOW w AS () LIMIT 1)::int) g`,
			stages:  "read:3,2/join:6/select:6",
			dropped: "",
		},
		{
			name:    "列の別名を付けた表の「別名.列」は前の項目の列なので、読む段階に出さない（#107）",
			sql:     "SELECT t.x, g FROM a AS t (x, y), generate_series(1, t.y) g",
			stages:  "read:3/join:4/select:4",
			dropped: "",
		},
		{
			name:    "先頭の腕を括弧で囲んだ集合演算の副問い合わせも、FROM の項目として分ける（#107）",
			sql:     "SELECT q.n FROM ((SELECT 1 AS n) UNION ALL SELECT 2) q WHERE q.n > 1",
			stages:  "read:2/filter:1/select:1",
			dropped: "1 condition",
		},
		{
			name:       "FROM の項目が 1 つなら、絞り込んだ後の全部 NULL の行も元の行を指す（#88）",
			sql:        "SELECT n.id FROM allnull n WHERE n.id IS NULL",
			stages:     "read:2/filter:1/select:1",
			dropped:    "1 condition",
			sourceRows: "read:[0] [1]/filter:[1]/select:",
		},
		{
			name:   "LATERAL の副問い合わせだけを読むなら、1 段階に落とす（#104）",
			sql:    "SELECT q.id FROM LATERAL (SELECT n.id FROM allnull n) q WHERE q.id IS NULL",
			stages: "whole:1",
			whole:  true,
		},
		{
			name:   "LATERAL の関数だけを読むなら、1 段階に落とす（#104）",
			sql:    "SELECT g FROM LATERAL generate_series(1, 3) g WHERE g > 1",
			stages: "whole:2",
			whole:  true,
		},
		{
			name:   "LATERAL の関数だけを読み WHERE が無くても、1 段階に落とす（#104）",
			sql:    "SELECT g FROM LATERAL generate_series(1, 3) g ORDER BY g",
			stages: "whole:3",
			whole:  true,
		},
		{
			name:   "先頭が LATERAL でも、読める項目があれば分ける（#104）",
			sql:    "SELECT q.v, a.id FROM LATERAL (SELECT 1 AS v) q CROSS JOIN a",
			stages: "read:3/join:3/select:3",
		},
		{
			name:   "流すたびに条件の結果が変わり、元の UPDATE と書き換えた行の数が合わなければ 1 段階に落とす（#38）",
			sql:    "UPDATE sq SET v = 9 WHERE nextval('s') > 1",
			setup:  "CREATE SEQUENCE s; CREATE TABLE sq (v int); INSERT INTO sq VALUES (0)",
			stages: "whole:0",
			whole:  true,
		},
		{
			name:   "全く同じ値の行の一部だけを書き換えたら、どの行か見分けられないので 1 段階に落とす（#38）",
			sql:    "UPDATE dup d SET k = 9 WHERE d.ctid = '(0,2)'::tid",
			stages: "whole:0",
			whole:  true,
		},
		{
			name:   "全く同じ値の行の一部だけを消したら、どの行か見分けられないので 1 段階に落とす（#38）",
			sql:    "DELETE FROM dup d WHERE d.ctid = '(0,1)'::tid",
			stages: "whole:0",
			whole:  true,
		},
		{
			name:   "行を返してもコマンドタグに行の数の無い SHOW は、1 段階で行を出す（#38）",
			sql:    "SHOW server_version",
			stages: "whole:1",
			whole:  true,
			count:  "1",
		},
		{
			name:   "RETURNING の無い INSERT は行を返さないので、入れた行があっても行数を 0 と言い切らない（#12）",
			sql:    "INSERT INTO b VALUES (7), (8)",
			stages: "whole:0",
			whole:  true,
			count:  "-1",
		},
		{
			name:   "RETURNING の無い MERGE は行を返さないので、行数を 0 と言い切らない（#12）",
			sql:    "MERGE INTO b USING a ON a.id = b.id WHEN NOT MATCHED THEN INSERT VALUES (a.id)",
			stages: "whole:0",
			whole:  true,
			count:  "-1",
		},
		{
			name:   "RETURNING のある INSERT は、返した行を出す",
			sql:    "INSERT INTO b VALUES (7), (8) RETURNING id",
			stages: "whole:2",
			whole:  true,
			count:  "2",
		},
		{
			name:   "行を返してもコマンドタグに行の数の無い EXPLAIN は、1 段階で行を出す（#38）",
			sql:    "EXPLAIN SELECT 1",
			stages: "whole:1",
			whole:  true,
		},
		{
			name:   "UPDATE … FROM の RIGHT JOIN は、対象と JOIN の木の手前の項目を先に結合できないので 1 段階に落とす（#38）",
			setup:  rightJoinSetup,
			sql:    "UPDATE rt SET v = rb.label FROM ra RIGHT JOIN rb ON ra.id = rb.id WHERE rt.id = rb.id",
			stages: "whole:0",
			whole:  true,
			count:  "-1",
			reason: "RIGHT JOIN",
		},
		{
			name:   "DELETE … USING の RIGHT JOIN も 1 段階に落とす（#38）",
			setup:  rightJoinSetup,
			sql:    "DELETE FROM rt USING ra RIGHT JOIN rb ON ra.id = rb.id WHERE rt.id = rb.id",
			stages: "whole:0",
			whole:  true,
			count:  "-1",
			reason: "RIGHT JOIN",
		},
		{
			name:    "UPDATE … FROM の LEFT JOIN は、手前の項目が 0 行なら対象の行を結合の相手が無いとして外す（#38）",
			setup:   rightJoinSetup,
			sql:     "UPDATE rt SET v = 'x' FROM ra LEFT JOIN rb ON rb.id = ra.id WHERE rt.id = ra.id",
			stages:  "read:2,0,1/join:0/join:0/filter:0/update:0",
			dropped: "1 no-partner, 1 no-partner, 2 no-partner",
			count:   "0",
		},
		{
			name: "自己参照の外部キーの ON DELETE CASCADE が対象にしなかった行も消すなら 1 段階に落とす（#38）",
			setup: "CREATE TABLE nodes (id int PRIMARY KEY, parent_id int REFERENCES nodes (id) ON DELETE CASCADE);" +
				"INSERT INTO nodes VALUES (1, NULL), (2, 1), (3, NULL)",
			sql:    "DELETE FROM nodes n WHERE n.id = 1",
			stages: "whole:0",
			whole:  true,
			count:  "-1",
			reason: "after the change",
		},
		{
			name: "自己参照の外部キーの ON UPDATE CASCADE が対象にしなかった行も書き換えるなら 1 段階に落とす（#38）",
			setup: "CREATE TABLE nodes (id int PRIMARY KEY, parent_id int REFERENCES nodes (id) ON UPDATE CASCADE);" +
				"INSERT INTO nodes VALUES (1, NULL), (2, 1)",
			sql:    "UPDATE nodes n SET id = 10 WHERE n.id = 1",
			stages: "whole:0",
			whole:  true,
			count:  "-1",
			reason: "after the change",
		},
		{
			name: "AFTER のトリガーが対象にしなかった行も書き換えるなら 1 段階に落とす（#38）",
			setup: "CREATE TABLE items (id int PRIMARY KEY, v text);" +
				"CREATE FUNCTION propagate_v() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN " +
				"IF NEW.id = 1 THEN UPDATE items SET v = NEW.v WHERE id = 2; END IF; RETURN NULL; END $$;" +
				"CREATE TRIGGER propagate AFTER UPDATE ON items FOR EACH ROW EXECUTE FUNCTION propagate_v();" +
				"INSERT INTO items VALUES (1, 'a'), (2, 'a')",
			sql:    "UPDATE items i SET v = 'b' WHERE i.id = 1",
			stages: "whole:0",
			whole:  true,
			count:  "-1",
			reason: "after the change",
		},
		{
			name: "別の表への ON DELETE CASCADE は対象の表を変えないので分ける（#38）",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE chi (pid int REFERENCES par (id) ON DELETE CASCADE);" +
				"INSERT INTO par VALUES (1), (2); INSERT INTO chi VALUES (1)",
			sql:     "DELETE FROM par p WHERE p.id = 1",
			stages:  "read:2/filter:1/delete:1",
			dropped: "2 condition",
			count:   "1",
		},
		{
			name:   "UNION ALL の腕をそれぞれ分け、腕の行を全部残して合わせる（#82）",
			sql:    "SELECT a.id FROM a WHERE a.k = 1 UNION ALL SELECT b.id FROM b",
			parts:  "arm  read:3/filter:2/select:2 | arm  read:2/select:2",
			stages: "combine:4",
			values: "combine:1 1 2 4",
			count:  "4",
		},
		{
			name:    "末尾の ORDER BY・LIMIT は、合わせた後に全体を並べて絞る（#82）",
			sql:     "SELECT a.id FROM a UNION SELECT b.id FROM b ORDER BY 1 DESC LIMIT 2",
			parts:   "arm  read:3/select:3 | arm  read:2/select:2",
			stages:  "combine:4/order:2",
			dropped: "1 outside-limit, 2 outside-limit",
			values:  "combine:1 2 3 4/order:3 4",
			count:   "2",
		},
		{
			name:   "INTERSECT は両方の腕にある行だけを残す（#82）",
			sql:    "SELECT a.id FROM a INTERSECT SELECT b.id FROM b",
			parts:  "arm  read:3/select:3 | arm  read:2/select:2",
			stages: "combine:1",
			values: "combine:1",
		},
		{
			name:   "EXCEPT は右の腕にある行を除く（#82）",
			sql:    "SELECT a.id FROM a EXCEPT SELECT b.id FROM b",
			parts:  "arm  read:3/select:3 | arm  read:2/select:2",
			stages: "combine:2",
			values: "combine:2 3",
		},
		{
			name:   "INTERSECT を UNION より先に合わせる（#33 の Q32、#82）",
			sql:    "SELECT b.id FROM b UNION SELECT a.id FROM a INTERSECT SELECT a.k FROM a",
			parts:  "arm  read:2/select:2 | arm  read:3/select:3 | arm  read:3/select:3",
			stages: "combine:3",
			values: "combine:1 2 4",
		},
		{
			name: "CTE を本体の前に分け、本体は CTE を表として読む（#82）",
			sql: "WITH r AS (SELECT a.id, a.k FROM a WHERE a.k = 1)\n" +
				"SELECT r.id, b.id FROM r JOIN b ON b.id = r.id",
			parts:   "cte r read:3/filter:2/select:2",
			stages:  "read:2,2/join:1/select:1",
			dropped: "2 no-partner, 4 no-partner",
			count:   "1",
		},
		{
			name: "本体が UNION の CTE は、CTE の後に腕を分ける（#82）",
			sql: "WITH r AS (SELECT a.id FROM a)\n" +
				"SELECT r.id FROM r WHERE r.id > 1 UNION SELECT b.id FROM b",
			parts:  "cte r read:3/select:3 | arm  read:3/filter:2/select:2 | arm  read:2/select:2",
			stages: "combine:4",
			values: "combine:1 2 3 4",
		},
		{
			name: "再帰の CTE は 1 段階に落とす（#82）",
			sql: "WITH RECURSIVE r (n) AS (SELECT 1 UNION ALL SELECT r.n + 1 FROM r WHERE r.n < 3)" +
				" SELECT r.n FROM r",
			stages: "whole:3",
			whole:  true,
			reason: "RECURSIVE",
		},
		{
			name:   "データを変える CTE は 1 段階に落とす（#82）",
			sql:    "WITH d AS (DELETE FROM b RETURNING id) SELECT d.id FROM d",
			stages: "whole:2",
			whole:  true,
			reason: "not a query",
		},
		{
			name:   "腕の LIMIT は、単独で流して同じ行を選ぶと言い切れないので 1 段階に落とす（#82）",
			sql:    "(SELECT a.id FROM a LIMIT 1) UNION SELECT b.id FROM b",
			stages: "whole:2",
			whole:  true,
			reason: "LIMIT in parentheses",
		},
		{
			name:   "流すたびに値の変わる CTE は、最後の段階の行が SQL の結果と合わないので 1 段階に落とす（#82）",
			sql:    "WITH r AS (SELECT a.id, random() AS x FROM a) SELECT r.id, r.x FROM r",
			stages: "whole:3",
			whole:  true,
		},
		{
			name:   "ASCII でない字を U& で書いた CTE の名前は、本体の読んだ行と照らせないので 1 段階に落とす（#82）",
			sql:    `WITH U&"\00E9" AS (SELECT a.id FROM a) SELECT "é".id FROM "é"`,
			stages: "whole:3",
			whole:  true,
			reason: "name",
		},
		{
			name: "CTE の中の WITH は、前の CTE と 1 つの WITH にまとめて流す（#82）",
			sql: "WITH r AS (SELECT a.id FROM a),\n" +
				"s AS (WITH q AS (SELECT r.id FROM r WHERE r.id > 1) SELECT q.id FROM q)\n" +
				"SELECT s.id FROM s",
			parts:  "cte r read:3/select:3 | cte s read:2/select:2",
			stages: "read:2/select:2",
			count:  "2",
		},
		{
			name:    "括弧で包んだ集合演算の外の ORDER BY・LIMIT は、合わせた後に全体を並べて絞る（#82）",
			sql:     "(SELECT a.id FROM a UNION ALL SELECT b.id FROM b) ORDER BY id DESC LIMIT 3",
			parts:   "arm  read:3/select:3 | arm  read:2/select:2",
			stages:  "combine:5/order:3",
			dropped: "1 outside-limit, 1 outside-limit",
			values:  "combine:1 1 2 3 4/order:2 3 4",
			count:   "3",
		},
		{
			name:    "括弧の中の ORDER BY と括弧の外の LIMIT は、括弧の外に書いたものと同じに全体を並べて絞る（#82）",
			sql:     "(SELECT a.id FROM a UNION ALL SELECT b.id FROM b ORDER BY id DESC) LIMIT 3",
			parts:   "arm  read:3/select:3 | arm  read:2/select:2",
			stages:  "combine:5/order:3",
			dropped: "1 outside-limit, 1 outside-limit",
			values:  "combine:1 1 2 3 4/order:2 3 4",
			count:   "3",
		},
		{
			name:   "CTE を派生表の中で読むと、読んだ行を CTE の行と照らせないので 1 段階に落とす（#82、#12）",
			sql:    "WITH r AS (SELECT a.id FROM a) SELECT q.id FROM (SELECT r.id FROM r) AS q",
			stages: "whole:3",
			whole:  true,
			reason: "cannot be checked",
		},
		{
			name: "腕の列の型が合わせた列の型と違えば、腕の値の集まりがたまたま合っても 1 段階に落とす（#82）",
			sql: "SELECT 0.1::float4 AS v FROM b UNION SELECT 0.1::float8 FROM b" +
				" UNION SELECT 0.1::float4::float8 FROM b",
			stages: "whole:2",
			whole:  true,
			reason: "column 1 is float4 alone but float8",
		},
		{
			name: "text の腕を char に合わせて末尾の空白が消える形も、型が違うので 1 段階に落とす（#82）",
			sql: "SELECT 'x'::char(3) AS v FROM b UNION SELECT 'x'::text FROM b" +
				" UNION SELECT 'x  '::text FROM b",
			stages: "whole:1",
			whole:  true,
			reason: "arm 2: column 1 is text alone but bpchar",
		},
		{
			name:   "腕の列の型が合わせた列の型と同じなら分ける（#82）",
			sql:    "SELECT 0.1::float8 AS v FROM b UNION SELECT 0.2::float8 FROM b",
			parts:  "arm  read:2/select:2 | arm  read:2/select:2",
			stages: "combine:2",
			values: "combine:0.1 0.2",
		},
		{
			name:   "型修飾子だけが違う腕は、合わせても値が変わらないので分ける（#82）",
			sql:    "SELECT 'x'::varchar(3) AS v FROM b UNION ALL SELECT 'xy'::varchar(5) FROM b",
			parts:  "arm  read:2/select:2 | arm  read:2/select:2",
			stages: "combine:4",
		},
		{
			name: "CTE と同じ名前の列を、腕の中の関数の引数に書いても分ける（#82）",
			sql: "WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x" +
				" UNION ALL SELECT abs(r) FROM t",
			setup:  "CREATE TABLE t (id int, r int); INSERT INTO t VALUES (1, -100), (5, 500)",
			parts:  "cte r read:3/select:3 | arm  read:3/select:3 | arm  read:2/select:2",
			stages: "combine:5",
			values: "combine:1 100 2 3 500",
		},
		{
			name: "CTE と同じ名前の関数を、腕の中で呼んでも分ける（#82）",
			sql: "WITH r AS (SELECT a.id FROM a) SELECT x.id FROM r x" +
				" UNION ALL SELECT b.id + coalesce(r(), 0) FROM b",
			setup:  "CREATE FUNCTION r() RETURNS int LANGUAGE sql AS $$ SELECT 40 $$",
			parts:  "cte r read:3/select:3 | arm  read:3/select:3 | arm  read:2/select:2",
			stages: "combine:5",
			values: "combine:1 2 3 41 44",
		},
		{
			name: "副問い合わせの中の、ASCII でない字を U& で書いた列の別名は、表を読まないので分ける（#82）",
			sql: "WITH c AS (SELECT a.id FROM a) SELECT x.id FROM c x" +
				` WHERE x.id IN (SELECT q.v FROM (SELECT 2 AS U&"\00E9v") q(v))`,
			parts:   "cte c read:3/select:3",
			stages:  "read:3/filter:1/select:1",
			dropped: "1 condition, 3 condition",
		},
		{
			name: "副問い合わせの中で、CTE の名前を引用符で囲んで読むと 1 段階に落とす（#82、#12）",
			sql: "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b" +
				` WHERE b.id IN (SELECT "r".id FROM "r")`,
			stages: "whole:1",
			whole:  true,
			reason: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、別名 by の後ろのカンマの後で CTE を読むと 1 段階に落とす（#82、#12）",
			sql: "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b" +
				" WHERE EXISTS (SELECT 1 FROM a by, r)",
			stages: "whole:2",
			whole:  true,
			reason: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、別名 AS values の後ろのカンマの後で CTE を読むと 1 段階に落とす（#82、#12）",
			sql: "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b" +
				" WHERE EXISTS (SELECT 1 FROM a AS values, r)",
			stages: "whole:2",
			whole:  true,
			reason: "cannot be checked",
		},
		{
			name: "副問い合わせの中で、別名 by と別名を付けた CTE の後ろのカンマの後で CTE を読むと 1 段階に落とす（#82、#12）",
			sql: "WITH r AS (SELECT a.id FROM a) SELECT b.id FROM b" +
				" WHERE EXISTS (SELECT 1 FROM a by, r AS z)",
			stages: "whole:2",
			whole:  true,
			reason: "cannot be checked",
		},
		{
			name:   "腕の値がすべて NULL の列は、型を比べずに分ける（#82）",
			sql:    "SELECT a.id, a.k FROM a UNION ALL SELECT b.id, NULL FROM b",
			parts:  "arm  read:3/select:3 | arm  read:2/select:2",
			stages: "combine:5",
			values: "combine:1|1 1|NULL 2|1 3|2 4|NULL",
		},
		{
			name:   "text の腕を varchar の列に合わせても、値が変わらないので分ける（#82）",
			sql:    "SELECT v.name FROM v UNION ALL SELECT 'other' || b.id FROM b",
			setup:  "CREATE TABLE v (name varchar(20)); INSERT INTO v VALUES ('alice'), ('b  ')",
			parts:  "arm  read:2/select:2 | arm  read:2/select:2",
			stages: "combine:4",
			values: "combine:alice b   other1 other4",
		},
		{
			name:   "text の定数の腕を varchar の列に合わせても、値が変わらないので分ける（#82）",
			sql:    "SELECT v.name FROM v UNION ALL SELECT 'other' FROM b WHERE b.id = 1",
			setup:  "CREATE TABLE v (name varchar(20)); INSERT INTO v VALUES ('alice'), ('b  ')",
			parts:  "arm  read:2/select:2 | arm  read:2/filter:1/select:1",
			stages: "combine:3",
			values: "combine:alice b   other",
		},
		{
			name:   "int4 の腕を int8 の列に合わせても、値が変わらないので分ける（#82）",
			sql:    "SELECT w.big FROM w UNION ALL SELECT a.id FROM a",
			setup:  "CREATE TABLE w (big bigint); INSERT INTO w VALUES (9223372036854775807)",
			parts:  "arm  read:1/select:1 | arm  read:3/select:3",
			stages: "combine:4",
			values: "combine:1 2 3 9223372036854775807",
		},
		{
			name:   "int2 の腕を int4 の列に合わせても、値が変わらないので分ける（#82）",
			sql:    "SELECT (-32768)::int2 AS v FROM b UNION ALL SELECT a.id FROM a",
			parts:  "arm  read:2/select:2 | arm  read:3/select:3",
			stages: "combine:5",
			values: "combine:-32768 -32768 1 2 3",
		},
		{
			name:   "int4 の腕を numeric に合わせると 1 段階に落とす（#82）",
			sql:    "SELECT 1.5::numeric AS v FROM b UNION ALL SELECT a.id FROM a",
			stages: "whole:5",
			whole:  true,
			reason: "column 1 is int4 alone but numeric",
		},
		{
			name:   "date の腕を timestamp に合わせると 1 段階に落とす（#82）",
			sql:    "SELECT '2026-01-01'::date AS v FROM b UNION ALL SELECT '2026-01-02 10:00'::timestamp FROM b",
			stages: "whole:4",
			whole:  true,
			reason: "column 1 is date alone but timestamp",
		},
		{
			name:    "全く同じ値の行を全部、同じ値に書き換えるなら分ける（#38）",
			sql:     "UPDATE dup d SET k = 9 WHERE d.id = 1",
			stages:  "read:3/filter:2/update:2",
			dropped: "2 condition",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db := provide(t, server).URL
			execSQL(t, connectT(t, db), shapeFlowSetup+";"+tt.setup)

			out := collectShape(t, db, tt.sql)

			stages, dropped, refs := describeShape(out)

			t.Logf("stages %v dropped %v source rows %v unsplit %q", stages, dropped, refs, out.Unsplit)

			if strings.Join(stages, "/") != tt.stages || strings.Join(dropped, ", ") != tt.dropped ||
				(out.Unsplit != "") != tt.whole {
				t.Errorf("got %v %v %q, want %s %s whole %v", stages, dropped, out.Unsplit, tt.stages, tt.dropped,
					tt.whole)
			}

			checkShapeDetails(t, out, refs, shapeDetails{sourceRows: tt.sourceRows, values: tt.values, parts: tt.parts})

			checkShapeCount(t, out, tt.count)
			checkUnsplitReason(t, out, tt.reason)
		})
	}
}

// TestSQLQueryRunnerSession は、断られた SQL の後も同じ接続で流せることと、ctx が切れた誤りを断られた誤りにしないことを確かめる。
func TestSQLQueryRunnerSession(t *testing.T) {
	t.Parallel()

	db := provide(t, startServer(t)).URL

	session, err := NewSQLQueryRunner().Connect(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := session.Close(context.WithoutCancel(t.Context())); closeErr != nil {
			t.Error(closeErr)
		}
	})

	_, err = session.Query(t.Context(), "SELECT * FROM no_such_table", nil)
	if !errors.Is(err, domain.ErrSQLQueryRejected) {
		t.Errorf("err = %v, want %v", err, domain.ErrSQLQueryRejected)
	}

	res, err := session.Query(t.Context(), "SELECT 1 AS one", nil)
	if err != nil || len(res.Rows()) != 1 {
		t.Errorf("after rejection: %v %v, want one row", res, err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = session.Query(canceled, "SELECT 1", nil)
	if err == nil || errors.Is(err, domain.ErrSQLQueryRejected) {
		t.Errorf("canceled: err = %v, want an error that is not %v", err, domain.ErrSQLQueryRejected)
	}
}

// describeShape は、TestSQLFlowShapes で比べる形にする。stages は「種類:集まりごとの行の数」、dropped は
// 「最初の列の値 理由」を並べたもの、refs は「種類:集まりごとの行の SourceRows」。
func describeShape(out usecase.SQLFlowOutput) ([]string, []string, []string) {
	var stages, dropped, refs []string

	for _, s := range out.Stages {
		counts := make([]string, 0, len(s.Sets))
		setRefs := make([]string, 0, len(s.Sets))

		for _, set := range s.Sets {
			counts = append(counts, strconv.Itoa(len(set.Rows)))
			setRefs = append(setRefs, sortedSourceRows(set))
		}

		stages = append(stages, s.Kind+":"+strings.Join(counts, ","))
		refs = append(refs, s.Kind+":"+strings.Join(setRefs, ","))

		for _, d := range s.Dropped {
			row := out.Stages[d.Stage].Sets[d.Set].Rows[d.Row]

			first := "NULL"
			if row.Values[0] != nil {
				first = *row.Values[0]
			}

			dropped = append(dropped, first+" "+d.Reason)
		}
	}

	slices.Sort(dropped)

	return stages, dropped, refs
}

// shapeDetails は、TestSQLFlowShapes の、段階の種類と行の数のほかに比べるもの。
type shapeDetails struct {
	sourceRows string
	values     string
	parts      string
}

// checkShapeDetails は、TestSQLFlowShapes の、SourceRows・まとめる段階などの値・部分を確かめる。空のものは比べない
// （parts は空でも比べる）。
func checkShapeDetails(t *testing.T, out usecase.SQLFlowOutput, refs []string, want shapeDetails) {
	t.Helper()

	sourceRows, values, parts := want.sourceRows, want.values, want.parts

	if sourceRows != "" && strings.Join(refs, "/") != sourceRows {
		t.Errorf("source rows = %s, want %s", strings.Join(refs, "/"), sourceRows)
	}

	if got := describeValues(out); values != "" && got != values {
		t.Errorf("values = %s, want %s", got, values)
	}

	if got := strings.Join(describeShapeParts(out.Parts), " | "); got != parts {
		t.Errorf("parts = %s, want %s", got, parts)
	}
}

// describeShapeParts は、部分ごとに「種類 名前 段階の種類:集まりごとの行の数/…」にする。
func describeShapeParts(parts []usecase.SQLFlowPartOutput) []string {
	out := make([]string, 0, len(parts))

	for _, p := range parts {
		stages, _, _ := describeShape(usecase.SQLFlowOutput{Stages: p.Stages})
		out = append(out, p.Kind+" "+p.Name+" "+strings.Join(stages, "/"))
	}

	return out
}

// sortedSourceRows は、行の SourceRows を並べてつなぐ。ORDER BY の無い段階の行の順は決まらないため。
func sortedSourceRows(set usecase.SQLRowSetOutput) string {
	var rows []string

	for _, r := range set.Rows {
		if r.SourceRows != nil {
			rows = append(rows, fmt.Sprint(r.SourceRows))
		}
	}

	slices.Sort(rows)

	return strings.Join(rows, " ")
}

func describeValues(out usecase.SQLFlowOutput) string {
	var stages []string

	for _, s := range out.Stages {
		if s.Kind != "group" && s.Kind != "order" && s.Kind != "combine" {
			continue
		}

		var rows []string

		for _, r := range s.Sets[0].Rows {
			values := make([]string, 0, len(r.Values))
			for _, v := range r.Values {
				if v == nil {
					values = append(values, "NULL")
				} else {
					values = append(values, *v)
				}
			}

			rows = append(rows, strings.Join(values, "|"))
		}

		slices.Sort(rows)

		stages = append(stages, s.Kind+":"+strings.Join(rows, " "))
	}

	return strings.Join(stages, "/")
}

func collectShape(t *testing.T, db domain.DatabaseURL, sql string) usecase.SQLFlowOutput {
	t.Helper()

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		MigrationsDir: "db/migration", MigrationsFormat: "flyway", Dialect: "postgres", OutputDir: "erv-site",
		SQLFlows: []domain.SQLFlowParams{{Name: "shape", Version: "1", SQL: sql}},
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := usecase.NewSQLFlowUsecase(NewSampleRowsWriter(), NewSQLQueryRunner()).Collect(t.Context(),
		usecase.CollectSQLFlowInput{
			Database: db, Dialect: domain.DialectPostgres, Flow: setting.SQLFlows()[0], Rows: sampleRows(t),
		})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// sqlFlowStep は、段階 1 つの見たいもの。rows は段階の行を cols の列だけ「,」でつないだもの、
// dropped は外れた行を「<その行の cols の値> <理由> <句>」にしたもの（外れた行の集まりに無い列は飛ばす）。
type sqlFlowStep struct {
	kind    string
	clause  string
	cols    []string
	rows    []string
	dropped []string
}

func checkSQLFlowDesign(t *testing.T, db domain.DatabaseURL) {
	t.Helper()

	out, err := collectSQLFlow(t, db, exampleSQL, "7")
	if err != nil {
		t.Fatal(err)
	}

	if out.Unsplit != "" {
		t.Fatalf("unsplit: %s", out.Unsplit)
	}

	idCols := []string{"o.id", "c.id", "c.tenant_id"}
	want := []sqlFlowStep{
		{kind: "read", cols: []string{"o.id", "o.customer_id"}, rows: []string{
			"101,11", "102,11", "103,12", "104,14", "105,13",
		}},
		{
			kind: "join", clause: "JOIN customers c ON c.id = o.customer_id", cols: idCols,
			rows:    []string{"101,11,7", "102,11,7", "103,12,7", "105,13,9"},
			dropped: []string{"104 no-partner JOIN customers c ON c.id = o.customer_id"},
		},
		{
			kind: "filter", clause: "c.tenant_id = $1", cols: idCols,
			rows:    []string{"101,11,7", "102,11,7", "103,12,7"},
			dropped: []string{"105,13,9 condition c.tenant_id = $1"},
		},
		{
			kind:   "filter",
			clause: "o.invoiced_at IS NULL",
			cols:   idCols,
			rows:   []string{"101,11,7", "102,11,7", "103,12,7"},
		},
		{kind: "group", clause: "c.name", cols: []string{"name", "total"}, rows: []string{"北星工業,4200", "青葉商事,20500"}},
		{
			kind: "order", clause: "ORDER BY total DESC LIMIT 10", cols: []string{"name", "total"},
			rows: []string{"青葉商事,20500", "北星工業,4200"},
		},
	}

	if len(out.Stages) != len(want) {
		t.Fatalf("stages = %d, want %d: %+v", len(out.Stages), len(want), out.Stages)
	}

	for i, w := range want {
		checkStep(t, out, i, w)
	}

	if rowCount(out) != 2 {
		t.Errorf("result rows = %d, want 2", rowCount(out))
	}

	// 段階 3 で残る行の元になった取引先は 11 と 12 だけ。13（南風物産）は、デザインのとおり対象外になる。
	if got := usedSourceRows(out, 2, 1); !slices.Equal(got, []string{"11", "12"}) {
		t.Errorf("customers used at stage 3 = %v, want [11 12]", got)
	}
}

// checkExampleSQL は、exampleSQL が examples/postgres/erv.yaml に書いた SQL と同じかを確かめる。
func checkExampleSQL(t *testing.T) {
	t.Helper()

	yaml, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "postgres", "erv.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	indented := "    sql: |\n      " + strings.ReplaceAll(strings.TrimSuffix(exampleSQL, "\n"), "\n", "\n      ") + "\n"
	if !strings.Contains(string(yaml), indented) {
		t.Fatalf("examples/postgres/erv.yaml does not have the sql:\n%s", indented)
	}
}

func collectSQLFlow(t *testing.T, db domain.DatabaseURL, sql, param string) (usecase.SQLFlowOutput, error) {
	t.Helper()

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		MigrationsDir: "db/migration", MigrationsFormat: "flyway", Dialect: "postgres", OutputDir: "erv-site",
		SQLFlows: []domain.SQLFlowParams{{
			Name: "未請求の注文を取引先ごとに集計する", Version: "1.0.25", SQL: sql,
			Params: []domain.SQLParam{domain.SQLParamText(param)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 仮の行は 1 回だけ入れる。同じ DB で 2 回目からは、入れる行を空にする。
	rows := designRows(t)
	if n := queryRows(t, connectT(t, db), "SELECT count(*) FROM orders"); !slices.Equal(n, []string{"(0)"}) {
		rows = sampleRows(t)
	}

	return usecase.NewSQLFlowUsecase(NewSampleRowsWriter(), NewSQLQueryRunner()).Collect(t.Context(),
		usecase.CollectSQLFlowInput{
			Database: db, Dialect: domain.DialectPostgres, Flow: setting.SQLFlows()[0], Rows: rows,
		})
}

func checkStep(t *testing.T, out usecase.SQLFlowOutput, i int, w sqlFlowStep) {
	t.Helper()

	s := out.Stages[i]
	set := s.Sets[0]

	var rows []string
	for _, r := range set.Rows {
		rows = append(rows, pick(out, set, r, w.cols))
	}

	// ORDER BY の無い段階の行の順は決まらないので、並べてから比べる。
	if s.Kind != "order" {
		slices.Sort(rows)
	}

	var dropped []string

	for _, d := range s.Dropped {
		from := out.Stages[d.Stage].Sets[d.Set]
		dropped = append(dropped, pick(out, from, from.Rows[d.Row], w.cols)+" "+d.Reason+" "+d.Clause)
	}

	t.Logf("段階 %d %s %q: %v 外れた行: %v", i+1, s.Kind, s.Clause, rows, dropped)

	if s.Kind != w.kind || s.Clause != w.clause || !slices.Equal(rows, w.rows) || !slices.Equal(dropped, w.dropped) {
		t.Errorf("stage %d = %s %q %v %v, want %s %q %v %v", i+1, s.Kind, s.Clause, rows, dropped,
			w.kind, w.clause, w.rows, w.dropped)
	}
}

// pick は、行の cols の列の値を「,」でつなぐ。列は「別名.列」か、SELECT の列の名前で指す。
// 列が行の集まりに無ければ（読む段階で c の列を指すなど）、飛ばす。
func pick(out usecase.SQLFlowOutput, set usecase.SQLRowSetOutput, r usecase.SQLRowOutput, cols []string) string {
	var vals []string

	for _, want := range cols {
		for i, c := range set.Columns {
			name := c.Name
			if c.Source >= 0 {
				name = out.Sources[c.Source].Alias + "." + c.Name
			}

			if name == want && r.Values[i] != nil {
				vals = append(vals, *r.Values[i])
			}
		}
	}

	return strings.Join(vals, ",")
}

// usedSourceRows は、段階 stage の行の元になった、FROM の項目 source の読む段階の行の id を返す。
func usedSourceRows(out usecase.SQLFlowOutput, stage, source int) []string {
	read := out.Stages[0].Sets[slices.IndexFunc(out.Stages[0].Sets, func(s usecase.SQLRowSetOutput) bool {
		return s.Source == source
	})]

	var ids []string

	for _, r := range out.Stages[stage].Sets[0].Rows {
		n := r.SourceRows[source]
		if n < 0 {
			continue
		}

		if id := *read.Rows[n].Values[0]; !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}

	slices.Sort(ids)

	return ids
}

// checkShapeCount は、結果の行数が count かを確かめる。count が -1 なら、行数もカードも出さないこと。空なら比べない。
// checkUnsplitReason は、1 段階に落とした理由が reason を含むことを確かめる。reason が空なら何でもよい。
func checkUnsplitReason(t *testing.T, out usecase.SQLFlowOutput, reason string) {
	t.Helper()

	if !strings.Contains(out.Unsplit, reason) {
		t.Errorf("unsplit = %q, want it to contain %q", out.Unsplit, reason)
	}
}

func checkShapeCount(t *testing.T, out usecase.SQLFlowOutput, count string) {
	t.Helper()

	if got := strconv.Itoa(rowCount(out)); count != "" && got != count {
		t.Errorf("result rows = %s, want %s", got, count)
	}

	if cards := out.Stages[len(out.Stages)-1].Cards; count == "-1" && len(cards) != 0 {
		t.Errorf("cards = %v, want none", cards)
	}
}

// rowCount は結果の行数。行数を出さなければ -1。
func rowCount(out usecase.SQLFlowOutput) int {
	if out.ResultRowCount == nil {
		return -1
	}

	return *out.ResultRowCount
}
