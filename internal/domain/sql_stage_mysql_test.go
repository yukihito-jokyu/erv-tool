package domain_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// designMySQLSQL は、デザインの SQL を MySQL のパラメータ（?）で書いたもの。
const designMySQLSQL = "SELECT c.name, SUM(o.amount) AS total\n" +
	"FROM orders o\n" +
	"JOIN customers c ON c.id = o.customer_id\n" +
	"WHERE c.tenant_id = ?\n" +
	"  AND o.invoiced_at IS NULL\n" +
	"GROUP BY c.name\n" +
	"ORDER BY total DESC LIMIT 10;"

func TestPlanSQLStagesMySQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		sql     string
		kinds   string
		clauses []string
	}{
		{
			name:  "デザインの SQL は PostgreSQL と同じ 6 段階で、句は ? のまま",
			sql:   designMySQLSQL,
			kinds: "read/join/filter/filter/group/order",
			clauses: []string{
				"", "JOIN customers c ON c.id = o.customer_id", "c.tenant_id = ?", "o.invoiced_at IS NULL", "c.name",
				"ORDER BY total DESC LIMIT 10",
			},
		},
		{
			name:    "|| は OR なので、WHERE 全体で 1 段階",
			sql:     "SELECT o.id FROM orders o WHERE o.a = 1 || o.b = 2 AND o.c = 3",
			kinds:   "read/filter/select",
			clauses: []string{"", "o.a = 1 || o.b = 2 AND o.c = 3", "o.id"},
		},
		{
			name:    "XOR も AND より弱いので、WHERE 全体で 1 段階",
			sql:     "SELECT o.id FROM orders o WHERE o.a = 1 XOR o.b = 2 AND o.c = 3",
			kinds:   "read/filter/select",
			clauses: []string{"", "o.a = 1 XOR o.b = 2 AND o.c = 3", "o.id"},
		},
		{
			name:    "&& は AND と同じ強さなので、AND でだけ切る",
			sql:     "SELECT o.id FROM orders o WHERE o.a = 1 && o.b = 2 AND o.c = 3",
			kinds:   "read/filter/filter/select",
			clauses: []string{"", "o.a = 1 && o.b = 2", "o.c = 3", "o.id"},
		},
		{
			name: "` の名前・# のコメント・\\ を含む文字列・\" の文字列",
			sql: "SELECT `o`.`id` FROM `orders` AS `o` # o AND x\n" +
				"WHERE `o`.`note` = 'it\\'s AND' AND o.status = \"a AND b\"",
			kinds:   "read/filter/filter/select",
			clauses: []string{"", "`o`.`note` = 'it\\'s AND'", "o.status = \"a AND b\"", "`o`.`id`"},
		},
		{
			name:    "空白の無い =? も ? として読む",
			sql:     "SELECT o.id FROM orders o WHERE o.id=?",
			kinds:   "read/filter/select",
			clauses: []string{"", "o.id=?", "o.id"},
		},
		{
			name:    "JSON_TABLE は前の項目の列を使うので、読む段階に出さない",
			sql:     "SELECT o.id, j.v FROM orders o, JSON_TABLE(o.tags, '$[*]' COLUMNS (v INT PATH '$')) AS j",
			kinds:   "read/join/select",
			clauses: []string{"", "JSON_TABLE(o.tags, '$[*]' COLUMNS (v INT PATH '$')) AS j", "o.id, j.v"},
		},
		{
			name: "#・-- ・/* */ のコメントの中の /*! と /*+ は、ただの文字",
			sql: "SELECT o.id FROM orders AS o # ? and /*! are comment text\n" +
				"WHERE o.id = ? -- /*+ BKA(o) */\n  AND o.a = 1 /* /*! STRAIGHT_JOIN */",
			kinds:   "read/filter/filter/select",
			clauses: []string{"", "o.id = ?", "o.a = 1", "o.id"},
		},
		{
			name:    "/*+ は SELECT の直後でなければ、ただのコメント",
			sql:     "SELECT o.id /*+ SET_VAR(div_precision_increment = 0) */ FROM orders o WHERE o.a / 3 > 0.3",
			kinds:   "read/filter/select",
			clauses: []string{"", "o.a / 3 > 0.3", "o.id"},
		},
		{
			name:    "SELECT と /*+ の間にコメントがあれば、/*+ はただのコメント",
			sql:     "SELECT # x\n/*+ SET_VAR(div_precision_increment = 0) */ o.id FROM orders o WHERE o.a / 3 > 0.3",
			kinds:   "read/filter/select",
			clauses: []string{"", "o.a / 3 > 0.3", "o.id"},
		},
		{
			name:    "GROUP BY … WITH ROLLUP はまとめる段階の句に含める",
			sql:     "SELECT o.status, COUNT(*) FROM orders o GROUP BY o.status WITH ROLLUP",
			kinds:   "read/group",
			clauses: []string{"", "o.status WITH ROLLUP"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, tt.sql, params(1))
			if err := plan.Unsplit(); err != nil {
				t.Fatalf("unsplit = %v", err)
			}

			kinds, clauses := describeMySQLPlan(t, plan, tt.sql)
			if kinds != tt.kinds || !slices.Equal(clauses, tt.clauses) {
				t.Errorf("stages = %s %q, want %s %q", kinds, clauses, tt.kinds, tt.clauses)
			}
		})
	}
}

// MySQL は FROM の項目の名前を ` を外して比べるので、` の有無が違っても同じ項目の列とする。PostgreSQL は "O" と O を
// 別の名前とする。
func TestPlanSQLStagesMySQLUses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect domain.Dialect
		sql     string
		// want は、段階ごとの「種類 行 使う項目 並べ方」（describePlanned）。
		want []string
	}{
		{
			name:    "` で囲んで定めた別名を、引用符を付けずに使う",
			dialect: domain.DialectMySQL,
			sql:     "SELECT O.id FROM orders AS `O` WHERE O.amount > 0",
			want:    []string{"read 1-1 [] -", "filter 1-1 [0] -", "select 1-1 [] -"},
		},
		{
			name:    "引用符を付けずに定めた別名を、` で囲んで使う",
			dialect: domain.DialectMySQL,
			sql:     "SELECT o.id FROM orders AS o WHERE `o`.amount > 0",
			want:    []string{"read 1-1 [] -", "filter 1-1 [0] -", "select 1-1 [] -"},
		},
		{
			name:    "` で囲んで定めた大文字の別名を、` で囲んで使う",
			dialect: domain.DialectMySQL,
			sql:     "SELECT `O`.id FROM orders AS `O` WHERE `O`.amount > 0",
			want:    []string{"read 1-1 [] -", "filter 1-1 [0] -", "select 1-1 [] -"},
		},
		{
			name:    "PostgreSQL の \"O\" と O は別の名前",
			dialect: domain.DialectPostgres,
			sql:     "SELECT 1 FROM orders AS \"O\" WHERE O.amount > 0",
			want:    []string{"read 1-1 [] -", "filter 1-1 [] -", "select 1-1 [] -"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(tt.dialect, domain.SQLMode{}, tt.sql, nil)
			if got := describePlanned(plan); !slices.Equal(got, tt.want) {
				t.Errorf("stages = %q, want %q", got, tt.want)
			}
		})
	}
}

// 区切りの列は、MySQL に行全体が NULL かを見る書き方が無いので、項目が 2 つ以上でも NULL にする。
func TestPlanSQLStagesMySQLSeparator(t *testing.T) {
	t.Parallel()

	plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, designMySQLSQL, params(1))

	join := plan.Stages()[1].Queries()[0].SQL()
	want := "SELECT o.*, NULL AS \"erv:end\", c.*, NULL AS \"erv:end\"\n" +
		"FROM orders o\nJOIN customers c ON c.id = o.customer_id"

	if join != want {
		t.Errorf("join sql = %q, want %q", join, want)
	}
}

// ? は出てくる順に値を当てる。段階の SQL には、その SQL に入った ? の値を、入った順に渡す。
func TestPlanSQLStagesMySQLParams(t *testing.T) {
	t.Parallel()

	sql := "SELECT o.id, ? AS x FROM orders o WHERE o.a = ? AND o.b = '?' AND o.c = ? AND o.d = \"?\" " +
		"ORDER BY o.id LIMIT ?"
	plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, sql, params(4))

	if err := plan.Unsplit(); err != nil {
		t.Fatalf("unsplit = %v", err)
	}

	tests := []struct {
		stage  int
		query  int
		suffix string
		params []string
	}{
		{stage: 0, suffix: "FROM orders o", params: nil},
		{stage: 1, suffix: "WHERE (o.a = ?)", params: []string{"p2"}},
		{stage: 2, suffix: "WHERE (o.a = ?)\n  AND (o.b = '?')", params: []string{"p2"}},
		{stage: 3, suffix: "WHERE (o.a = ?)\n  AND (o.b = '?')\n  AND (o.c = ?)", params: []string{"p2", "p3"}},
		{stage: 4, suffix: "AND (o.c = ?)\n  AND (o.d = \"?\")", params: []string{"p2", "p3"}},
		{
			stage:  5,
			suffix: "SELECT o.id, ? AS x FROM orders o WHERE o.a = ? AND o.b = '?' AND o.c = ? AND o.d = \"?\"",
			params: []string{"p1", "p2", "p3"},
		},
		{
			stage: 6, suffix: "AND o.d = \"?\" ORDER BY o.id",
			params: []string{"p1", "p2", "p3"},
		},
		{stage: 6, query: 1, suffix: sql, params: []string{"p1", "p2", "p3", "p4"}},
	}
	for _, tt := range tests {
		q := plan.Stages()[tt.stage].Queries()[tt.query]

		var got []string
		for _, p := range q.Params() {
			got = append(got, p.Text())
		}

		if !strings.HasSuffix(q.SQL(), tt.suffix) || !slices.Equal(got, tt.params) {
			t.Errorf("stage %d query %d = %q %v, want it to end with %q and params %v",
				tt.stage+1, tt.query+1, q.SQL(), got, tt.suffix, tt.params)
		}
	}

	if got := plan.Stages()[5].Clause(); got != "o.id, ? AS x" {
		t.Errorf("select clause = %q, want ? as written", got)
	}

	if got := plan.Stages()[6].Clause(); got != "ORDER BY o.id LIMIT ?" {
		t.Errorf("order clause = %q, want ? as written", got)
	}
}

func TestPlanSQLStagesMySQLUnsplit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want string
	}{
		{name: "実行コメント", sql: "SELECT /*! STRAIGHT_JOIN */ o.id FROM orders o", want: "executable comment"},
		{name: "$ で始まる名前", sql: "SELECT $1 FROM orders o", want: "name starting with $"},
		{name: "FULL は別名で、FULL JOIN は無い", sql: "SELECT o.id FROM orders o FULL JOIN customers c ON true", want: "FULL"},
		{name: "LOCK IN SHARE MODE", sql: "SELECT o.id FROM orders o LOCK IN SHARE MODE", want: "LOCK"},
		{name: "FOR UPDATE", sql: "SELECT o.id FROM orders o FOR UPDATE", want: "FOR"},
		{name: "INTO", sql: "SELECT o.id FROM orders o INTO @x", want: "INTO"},
		{name: "DISTINCTROW", sql: "SELECT DISTINCTROW o.id FROM orders o", want: "DISTINCTROW"},
		{
			name: "SELECT の後の修飾",
			sql:  "SELECT DISTINCT SQL_CALC_FOUND_ROWS o.id FROM orders o",
			want: "SQL_CALC_FOUND_ROWS",
		},
		{
			name: "STRAIGHT_JOIN",
			sql:  "SELECT o.id FROM orders o STRAIGHT_JOIN customers c ON true",
			want: "STRAIGHT_JOIN",
		},
		{name: "索引のヒント", sql: "SELECT o.id FROM orders o USE INDEX (PRIMARY)", want: "USE"},
		{name: "PARTITION", sql: "SELECT o.id FROM orders PARTITION (p0) o", want: "PARTITION"},
		{
			name: "大文字と小文字だけが違う別名",
			sql:  "SELECT o.id FROM orders o JOIN orders O ON O.id = o.id",
			want: "aliases",
		},
		{
			name: "` で囲んだ別名と引用符の無い別名で、大文字と小文字だけが違う",
			sql:  "SELECT o.id, `O`.id FROM orders AS o JOIN orders AS `O` ON o.id < `O`.id",
			want: "aliases o that differ only in case",
		},
		{
			name: "` で囲んだ別名どうしで、大文字と小文字だけが違う",
			sql:  "SELECT `o`.id, `O`.id FROM orders AS `o` JOIN orders AS `O` ON `o`.id < `O`.id",
			want: "aliases o that differ only in case",
		},
		{
			name: "副問い合わせの中の別名が、外の別名と大文字と小文字だけ違う",
			sql:  "SELECT O.id FROM orders AS O WHERE EXISTS (SELECT 1 FROM customers AS o WHERE o.id = O.customer_id)",
			want: "aliases o that differ only in case",
		},
		{
			name: "副問い合わせの中の別名の無い表の名前が、外の別名と大文字と小文字だけ違う",
			sql: "SELECT Customers.id FROM orders AS Customers\n" +
				"WHERE EXISTS (SELECT 1 FROM customers WHERE customers.id = Customers.customer_id)",
			want: "aliases customers that differ only in case",
		},
		{
			name: "派生表の中の別名が、外の別名と大文字と小文字だけ違う",
			sql:  "SELECT O.id FROM orders AS O JOIN (SELECT o.id FROM customers AS o) AS d ON d.id = O.customer_id",
			want: "aliases o that differ only in case",
		},
		{
			name: "UPDATE の条件の副問い合わせの中の別名が、対象の別名と大文字と小文字だけ違う",
			sql: "UPDATE orders AS O SET status = 'x'\n" +
				"WHERE EXISTS (SELECT 1 FROM customers AS o WHERE o.id = O.customer_id)",
			want: "aliases o that differ only in case",
		},
		{
			name: "SELECT の最適化のヒント",
			sql:  "SELECT /*+ SET_VAR(div_precision_increment = 0) */ o.id FROM orders o WHERE o.a / 3 > 0.3",
			want: "optimizer hint",
		},
		{
			name: "副問い合わせの SELECT の最適化のヒント",
			sql:  "SELECT o.id FROM (SELECT\n  /*+ NO_MERGE() */ id FROM orders) AS o",
			want: "optimizer hint",
		},
		{name: "UPDATE の最適化のヒント", sql: "UPDATE /*+ NO_MERGE() */ orders SET status = 'x'", want: "optimizer hint"},
		{name: "DELETE の最適化のヒント", sql: "DELETE /*+ NO_MERGE() */ FROM orders", want: "optimizer hint"},
		{
			name: "版の番号で飛ばす実行コメント",
			sql:  "SELECT o.id FROM orders o /*!99999 WHERE o.id = 1 */",
			want: "executable comment",
		},
		{name: "文が 2 つ", sql: "SELECT o.id FROM orders o; SELECT 1 FROM orders", want: "more than one statement"},
		{name: "WITH", sql: "WITH x AS (SELECT 1 AS n) SELECT n FROM x", want: "not a plain SELECT"},
		{name: "INSERT", sql: "INSERT INTO orders (id) VALUES (?)", want: "not a plain SELECT"},
		{
			name: "複数の表の UPDATE",
			sql:  "UPDATE orders o JOIN customers c ON c.id = o.customer_id SET o.status = 'x'",
			want: "FROM item",
		},
		{
			name: "UPDATE の ORDER BY と LIMIT",
			sql:  "UPDATE orders SET status = 'x' ORDER BY id LIMIT 1",
			want: "ORDER BY or LIMIT",
		},
		{name: "DELETE の LIMIT", sql: "DELETE FROM orders WHERE id > 1 LIMIT 1", want: "ORDER BY or LIMIT"},
		{name: "UPDATE の修飾", sql: "UPDATE LOW_PRIORITY orders SET status = 'x'", want: "LOW_PRIORITY"},
		{name: "DELETE の修飾", sql: "DELETE IGNORE FROM orders", want: "IGNORE"},
		{name: "複数の表の DELETE", sql: "DELETE o FROM orders o JOIN customers c ON true", want: "not a plain DELETE"},
		{
			name: "USING の DELETE は消す表と結合の表の並び",
			sql:  "DELETE FROM orders USING orders JOIN customers c ON c.id = orders.customer_id",
			want: "multi-table",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, tt.sql, params(1))

			err := plan.Unsplit()
			if !errors.Is(err, domain.ErrSQLStageUnsupported) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("unsplit = %v, want %v with %q", err, domain.ErrSQLStageUnsupported, tt.want)
			}

			if len(plan.Stages()) != 1 || plan.Stages()[0].Kind() != domain.SQLStageWhole {
				t.Errorf("stages = %d, want 1 whole stage", len(plan.Stages()))
			}
		})
	}
}

// 字句の読み方を変える sql_mode（ANSI_QUOTES・NO_BACKSLASH_ESCAPES）の接続では、読み方の変わる文字を含む SQL を 1 段階に
// 落とす。含まない SQL と、ほかの sql_mode は分ける。
func TestPlanSQLStagesMySQLSQLMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode string
		sql  string
		// want は、1 段階に落とした理由に含む文字。空なら分ける。
		want string
	}{
		{
			name: "NO_BACKSLASH_ESCAPES の \\", mode: "STRICT_TRANS_TABLES,NO_BACKSLASH_ESCAPES",
			sql:  `SELECT o.id FROM orders o WHERE o.note = 'a\' OR o.id = 1 /* ' */ AND o.k = 1`,
			want: "sql_mode NO_BACKSLASH_ESCAPES",
		},
		{
			name: "ANSI_QUOTES の \"", mode: "ANSI_QUOTES",
			sql: `SELECT "o".id FROM orders o WHERE "o".k = 1`, want: "sql_mode ANSI_QUOTES",
		},
		{
			name: "ANSI は ANSI_QUOTES を含む", mode: "ansi",
			sql: `SELECT o.id FROM orders o WHERE o.note = "x"`, want: "sql_mode ANSI_QUOTES",
		},
		{name: "ANSI_QUOTES でも \" が無ければ分ける", mode: "ANSI_QUOTES", sql: "SELECT o.id FROM orders o WHERE o.k = 'x'"},
		{
			name: "NO_BACKSLASH_ESCAPES でも \\ が無ければ分ける", mode: "NO_BACKSLASH_ESCAPES",
			sql: `SELECT o.id FROM orders o WHERE o.k = "x"`,
		},
		{
			name: "既定の sql_mode の \" と \\", mode: "ONLY_FULL_GROUP_BY,STRICT_TRANS_TABLES",
			sql: `SELECT o.id FROM orders o WHERE o.note = "a\"" AND o.k = 1`,
		},
		{name: "PIPES_AS_CONCAT", mode: "PIPES_AS_CONCAT", sql: "SELECT o.id FROM orders o WHERE o.a || 'x' = 'yx'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectMySQL, domain.NewSQLMode(tt.mode), tt.sql, nil)

			err := plan.Unsplit()
			if tt.want == "" {
				if err != nil {
					t.Fatalf("unsplit = %v, want split", err)
				}

				return
			}

			if !errors.Is(err, domain.ErrSQLStageUnsupported) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("unsplit = %v, want %v with %q", err, domain.ErrSQLStageUnsupported, tt.want)
			}
		})
	}
}

// MySQL の UPDATE の SET の左辺の「別名.列」「表.列」は、対象の列を指す（PostgreSQL の SET s.x の s は列で、x はフィールド）。
func TestCollectSQLStagesMySQLSetColumns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
	}{
		{name: "別名で修飾した列", sql: "UPDATE orders o SET o.status = 'billed' WHERE o.customer_id = ?"},
		{name: "表の名前で修飾した列", sql: "UPDATE orders SET `orders`.status = 'billed' WHERE orders.customer_id = ?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, tt.sql, params(1))
			if err := plan.Unsplit(); err != nil {
				t.Fatalf("unsplit = %v", err)
			}

			stages, err := domain.CollectSQLStages(plan, command(t, 2), [][]domain.SQLQueryResult{
				{result(t, targetCols, read(targetRows...)...)},
				{result(t, targetCols, read(targetRows[:2]...)...)},
				{
					result(t, mysqlKeyCols, mysqlKeyRow),
					command(t, 2),
					result(t, targetCols, read(slices.Concat(billedRows("101", "102"), targetRows[2:])...)...),
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			if got := stages.Sources()[0].Columns(); !slices.Equal(got, []string{"customer_id", "status"}) {
				t.Errorf("used columns = %q, want [customer_id status]", got)
			}

			if changed := stageColumns(stages.Stages()[2]); !slices.Equal(changed, []string{"0.status"}) {
				t.Errorf("update columns = %q, want [0.status]", changed)
			}
		})
	}
}

const mysqlBillSQL = "UPDATE orders o\nSET status = ?, billing_ref = ?\n" +
	"WHERE o.customer_id = ?\n  AND o.status = 'placed'"

// UPDATE・DELETE は、RETURNING を足さず、文の後に同じ savepoint の中で対象を読み直す。UPDATE は前と後の行を主キーで
// 合わせるので、先に主キーの列を読む。
func TestPlanSQLStagesMySQLRowChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		sql     string
		kinds   string
		clauses []string
		// queries は、書き換える・消す段階で流す SQL とパラメータ。
		queries []string
		params  []string
		then    string
	}{
		{
			name:    "UPDATE",
			sql:     mysqlBillSQL,
			kinds:   "read/filter/filter/update",
			clauses: []string{"", "o.customer_id = ?", "o.status = 'placed'", "status = ?, billing_ref = ?"},
			queries: []string{"SHOW KEYS FROM orders WHERE Key_name = 'PRIMARY'", mysqlBillSQL},
			params:  []string{"p1", "p2", "p3"},
			then:    "SELECT o.*, NULL AS \"erv:end\"\nFROM orders o",
		},
		{
			name:    "DELETE",
			sql:     "DELETE FROM `orders` WHERE `orders`.customer_id = ?;",
			kinds:   "read/filter/delete",
			clauses: []string{"", "`orders`.customer_id = ?", ""},
			queries: []string{"DELETE FROM `orders` WHERE `orders`.customer_id = ?"},
			params:  []string{"p1"},
			then:    "SELECT `orders`.*, NULL AS \"erv:end\"\nFROM `orders`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, tt.sql, params(3))
			if err := plan.Unsplit(); err != nil {
				t.Fatalf("unsplit = %v", err)
			}

			kinds, clauses := describeMySQLPlan(t, plan, tt.sql)
			if kinds != tt.kinds || !slices.Equal(clauses, tt.clauses) {
				t.Errorf("stages = %s %q, want %s %q", kinds, clauses, tt.kinds, tt.clauses)
			}

			sqls, ps, then := describeLastQueries(plan)
			if !slices.Equal(sqls, tt.queries) || !slices.Equal(ps, tt.params) || then != tt.then {
				t.Errorf("queries = %q %v then %q, want %q %v then %q", sqls, ps, then, tt.queries, tt.params, tt.then)
			}
		})
	}
}

// MySQL の結合の段階は、値が全部 NULL の項目を、外部結合で NULL で埋めた側か全部の列が NULL の行か見分けられないので、
// どの行も指さず、見分けられないものとする。値のある項目は、読む段階の行を指す。
func TestCollectSQLStagesMySQLOuterJoin(t *testing.T) {
	t.Parallel()

	sql := "SELECT o.id FROM orders o LEFT JOIN customers c ON c.id = o.customer_id"
	plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, sql, nil)

	o := []string{"101|11|NULL", "104|14|NULL"}
	c := []string{"11|青葉商事|7", "13|南風物産|9"}
	results := [][]domain.SQLQueryResult{
		{result(t, ordersCols, read(o...)...), result(t, customersCols, read(c...)...)},
		{result(t, joinedCols, o[0]+"|NULL|"+c[0]+"|NULL", o[1]+"|NULL|NULL|NULL|NULL|NULL")},
		{result(t, []string{"id"}, "101", "104")},
	}

	stages, err := domain.CollectSQLStages(plan, result(t, []string{"id"}, "101", "104"), results)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"[[0 -1] [1 -1]] [[-1 0] [-1 1]]",
		"[[0 0] [1 -1]] × [0/1/1 13 no-partner LEFT JOIN customers c ON c.id = o.customer_id]",
		"[[] []]",
	}
	if got := describeSourceRows(stages); !slices.Equal(got, want) {
		t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// 取引先 13 は、どの行にも残らないので結合の相手が無い。注文 104 の取引先の側は見分けられないので、
	// 取引先のカードに対象外を付けない。
	want = []string{"read 101 104", "read 11 13×no-partner", "middle 101* 104*"}
	if got := describeCards(stages.Cards(1, 10)); !slices.Equal(got, want) {
		t.Errorf("cards = %q, want %q", got, want)
	}
}

// MySQL の値が全部 NULL の項目を「見分けられない」とするのは、外部結合で NULL で埋めうる項目だけ。外部結合の無い項目の
// 全部の列が NULL の行は、読む段階の行を指す。PostgreSQL は区切りの列で見分けるので、変わらない。
// 表 t は列 v だけで、行は NULL と 4。表 u も列 v だけで、行は NULL。
func TestCollectSQLStagesMySQLAllNullRows(t *testing.T) {
	t.Parallel()

	vCols := []string{"v", "erv:end"}
	both := slices.Concat(vCols, vCols)

	tests := []struct {
		name    string
		dialect domain.Dialect
		sql     string
		// results は、段階ごとの結果と、元の SQL の結果。
		results func(t *testing.T) ([][]domain.SQLQueryResult, domain.SQLQueryResult)
		// stages は describeSourceRows の形。cards は最後の段階のカード（describeCards の形）。
		stages []string
		cards  []string
	}{
		{
			name:    "MySQL の 1 つの表の DELETE で、全部の列が NULL の行を消す",
			dialect: domain.DialectMySQL,
			sql:     "DELETE FROM t WHERE t.v IS NULL",
			results: func(t *testing.T) ([][]domain.SQLQueryResult, domain.SQLQueryResult) {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, vCols, "NULL|NULL", "4|NULL")},
					{result(t, vCols, "NULL|NULL")},
					{command(t, 1), result(t, vCols, "4|NULL")},
				}, command(t, 1)
			},
			stages: []string{"[[0] [1]]", "[[0]] × [0/0/1 4 condition t.v IS NULL]", "[[0]]"},
			cards:  []string{"read NULL! 4-", "result NULL! 4"},
		},
		{
			name:    "PostgreSQL の 1 つの表の DELETE で、全部の列が NULL の行を消す",
			dialect: domain.DialectPostgres,
			sql:     "DELETE FROM t WHERE t.v IS NULL",
			results: func(t *testing.T) ([][]domain.SQLQueryResult, domain.SQLQueryResult) {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, vCols, "NULL|NULL", "4|NULL")},
					{result(t, vCols, "NULL|NULL")},
					{result(t, vCols, "NULL|NULL"), result(t, vCols, "4|NULL")},
				}, command(t, 1)
			},
			stages: []string{"[[0] [1]]", "[[0]] × [0/0/1 4 condition t.v IS NULL]", "[[0]]"},
			cards:  []string{"read NULL! 4-", "result NULL! 4"},
		},
		{
			name:    "MySQL の内部結合の、全部の列が NULL の行",
			dialect: domain.DialectMySQL,
			sql:     "SELECT t.v FROM t JOIN u ON true",
			results: func(t *testing.T) ([][]domain.SQLQueryResult, domain.SQLQueryResult) {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, vCols, "NULL|NULL", "4|NULL"), result(t, vCols, "NULL|NULL")},
					{result(t, both, "NULL|NULL|NULL|NULL", "4|NULL|NULL|NULL")},
					{result(t, []string{"v"}, "NULL", "4")},
				}, result(t, []string{"v"}, "NULL", "4")
			},
			stages: []string{"[[0 -1] [1 -1]] [[-1 0]]", "[[0 0] [1 0]]", "[[] []]"},
			cards:  []string{"read NULL 4", "read NULL", "result NULL 4"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(tt.dialect, domain.SQLMode{}, tt.sql, nil)
			if err := plan.Unsplit(); err != nil {
				t.Fatalf("unsplit = %v", err)
			}

			results, original := tt.results(t)

			stages, err := domain.CollectSQLStages(plan, original, results)
			if err != nil {
				t.Fatal(err)
			}

			if got := describeSourceRows(stages); !slices.Equal(got, tt.stages) {
				t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.stages, "\n"))
			}

			last := len(stages.Stages()) - 1
			if got := describeCards(stages.Cards(last, 10)); !slices.Equal(got, tt.cards) {
				t.Errorf("cards = %q, want %q", got, tt.cards)
			}
		})
	}
}

var (
	mysqlKeyCols = []string{"Table", "Non_unique", "Key_name", "Seq_in_index", "Column_name"}
	mysqlKeyRow  = "orders|0|PRIMARY|1|id"
)

func TestCollectSQLStagesMySQLRowChange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		sql     string
		results func(t *testing.T) [][]domain.SQLQueryResult
		cards   []string
		changed string
	}{
		{
			name: "UPDATE は、読み直した表の行を主キーで読む行に合わせる",
			sql:  "UPDATE orders o SET status = 'billed' WHERE o.customer_id = ?",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, targetCols, read(targetRows...)...)},
					{result(t, targetCols, read(targetRows[:2]...)...)},
					{
						result(t, mysqlKeyCols, mysqlKeyRow),
						command(t, 2),
						result(t, targetCols, read(slices.Concat(billedRows("101", "102"), targetRows[2:])...)...),
					},
				}
			},
			cards:   []string{"read 101^ 102^ 103- 105-", "result 101^ 102^ 103 105"},
			changed: "101:2 102:2",
		},
		{
			name: "読み直した表の行の順が違っても、主キーで合わせる",
			sql:  "UPDATE orders o SET status = 'billed' WHERE o.customer_id = ?",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				after := slices.Concat(targetRows[2:], billedRows("101", "102"))
				slices.Reverse(after)

				return [][]domain.SQLQueryResult{
					{result(t, targetCols, read(targetRows...)...)},
					{result(t, targetCols, read(targetRows[:2]...)...)},
					{result(t, mysqlKeyCols, mysqlKeyRow), command(t, 2), result(t, targetCols, read(after...)...)},
				}
			},
			cards:   []string{"read 101^ 102^ 103- 105-", "result 101^ 102^ 103 105"},
			changed: "101:2 102:2",
		},
		{
			name: "DELETE は、読み直した表が読む行から消した行を除いたものと同じかを確かめる",
			sql:  "DELETE FROM orders o WHERE o.customer_id = ?",
			results: func(t *testing.T) [][]domain.SQLQueryResult {
				t.Helper()

				return [][]domain.SQLQueryResult{
					{result(t, targetCols, read(targetRows...)...)},
					{result(t, targetCols, read(targetRows[:2]...)...)},
					{command(t, 2), result(t, targetCols, read(targetRows[2:]...)...)},
				}
			},
			cards: []string{"read 101! 102! 103- 105-", "result 101! 102! 103 105"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, tt.sql, params(1))

			stages, err := domain.CollectSQLStages(plan, command(t, 2), tt.results(t))
			if err != nil {
				t.Fatal(err)
			}

			checkChangedCards(t, stages, tt.cards, tt.changed)
		})
	}
}

func TestCollectSQLStagesMySQLRowChangeMismatch(t *testing.T) {
	t.Parallel()

	const (
		update = "UPDATE orders o SET status = 'billed' WHERE o.customer_id = ?"
		remove = "DELETE FROM orders o WHERE o.customer_id = ?"
	)

	tests := []struct {
		name string
		sql  string
		// change は、書き換える・消す段階の結果。
		change func(t *testing.T) []domain.SQLQueryResult
		want   string
	}{
		{
			name: "主キーの無い表の UPDATE",
			sql:  update,
			change: func(t *testing.T) []domain.SQLQueryResult {
				t.Helper()

				return []domain.SQLQueryResult{
					result(t, mysqlKeyCols), command(t, 2),
					result(t, targetCols, read(slices.Concat(billedRows("101", "102"), targetRows[2:])...)...),
				}
			},
			want: "no primary key",
		},
		{
			name: "主キーを書き換えた UPDATE",
			sql:  update,
			change: func(t *testing.T) []domain.SQLQueryResult {
				t.Helper()

				return []domain.SQLQueryResult{
					result(t, mysqlKeyCols, mysqlKeyRow), command(t, 2),
					result(t, targetCols, read("201|11|billed", "202|11|billed", targetRows[2], targetRows[3])...),
				}
			},
			want: "primary key",
		},
		{
			name: "対象にしなかった行も変わった UPDATE（トリガー）",
			sql:  update,
			change: func(t *testing.T) []domain.SQLQueryResult {
				t.Helper()

				return []domain.SQLQueryResult{
					result(t, mysqlKeyCols, mysqlKeyRow), command(t, 2),
					result(t, targetCols, read(slices.Concat(billedRows("101", "102", "103"), targetRows[3:])...)...),
				}
			},
			want: "rows the sql did not target",
		},
		{
			name: "対象にしなかった行も消えた DELETE（自己参照の CASCADE）",
			sql:  remove,
			change: func(t *testing.T) []domain.SQLQueryResult {
				t.Helper()

				return []domain.SQLQueryResult{command(t, 2), result(t, targetCols, read(targetRows[3])...)}
			},
			want: "differs from the changed rows",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, tt.sql, params(1))
			results := [][]domain.SQLQueryResult{
				{result(t, targetCols, read(targetRows...)...)},
				{result(t, targetCols, read(targetRows[:2]...)...)},
				tt.change(t),
			}

			_, err := domain.CollectSQLStages(plan, command(t, 2), results)
			if !errors.Is(err, domain.ErrSQLStageMismatch) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %v with %q", err, domain.ErrSQLStageMismatch, tt.want)
			}
		})
	}
}

// 同じ値の行の一部だけを消した DELETE は、どの行を消したか見分けられないので 1 段階に落とす。
func TestCollectSQLStagesMySQLDeleteIdentical(t *testing.T) {
	t.Parallel()

	rows := []string{"1|1|a", "1|1|a", "2|2|b"}
	plan := domain.PlanSQLStages(domain.DialectMySQL, domain.SQLMode{}, "DELETE FROM orders WHERE id = 1", nil)
	results := [][]domain.SQLQueryResult{
		{result(t, targetCols, read(rows...)...)},
		{result(t, targetCols, read(rows[0])...)},
		{command(t, 1), result(t, targetCols, read(rows[1:]...)...)},
	}

	_, err := domain.CollectSQLStages(plan, command(t, 1), results)
	if !errors.Is(err, domain.ErrSQLStageMismatch) || !strings.Contains(err.Error(), "identical") {
		t.Fatalf("err = %v, want %v about identical rows", err, domain.ErrSQLStageMismatch)
	}
}

// describeMySQLPlan は、段階の種類を「/」でつないだものと、段階の句を返す。段階の SQL に、元の SQL に無い PostgreSQL の
// 書き方（行全体の IS DISTINCT FROM と $n）があれば誤りにする。
func describeMySQLPlan(t *testing.T, plan domain.SQLStagePlan, sql string) (string, []string) {
	t.Helper()

	var kinds, clauses []string

	for _, s := range plan.Stages() {
		kinds = append(kinds, string(s.Kind()))
		clauses = append(clauses, s.Clause())

		for _, q := range s.Queries() {
			if strings.Contains(q.SQL(), "IS DISTINCT FROM") ||
				strings.Contains(q.SQL(), "$") && !strings.Contains(sql, "$") {
				t.Errorf("stage %s sql = %q, want no PostgreSQL syntax", s.Kind(), q.SQL())
			}
		}
	}

	return strings.Join(kinds, "/"), clauses
}

// describeLastQueries は、最後の段階で流す SQL と、最後の SQL のパラメータと、その後に流す SQL を返す。
func describeLastQueries(plan domain.SQLStagePlan) ([]string, []string, string) {
	stages := plan.Stages()
	queries := stages[len(stages)-1].Queries()

	var sqls []string
	for _, q := range queries {
		sqls = append(sqls, q.SQL())
	}

	last := queries[len(queries)-1]

	var ps []string
	for _, p := range last.Params() {
		ps = append(ps, p.Text())
	}

	return sqls, ps, last.Then()
}

// stageColumns は、段階 st の句が使う列を「項目.列」で返す。
func stageColumns(st domain.SQLStage) []string {
	var cols []string
	for _, c := range st.Columns() {
		cols = append(cols, fmt.Sprintf("%d.%s", c.Source(), c.Name()))
	}

	return cols
}
