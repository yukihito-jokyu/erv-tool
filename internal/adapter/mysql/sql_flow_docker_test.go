//go:build docker

package mysql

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

// exampleSQL は、examples/mysql/erv.yaml の sqlFlows[0].sql（デザイン「SQL の動き」の SQL を ? で書いたもの）。
const exampleSQL = `SELECT c.name, SUM(o.amount) AS total
FROM orders o
JOIN customers c ON c.id = o.customer_id
WHERE c.tenant_id = ?
  AND o.invoiced_at IS NULL
GROUP BY c.name
ORDER BY total DESC LIMIT 10;
`

// TestSQLFlowDesign は、examples/mysql の最後の版にデザインの行を入れ、デザインの SQL を段階ごとに流す。
// 段階 3 の行と外れた理由、最後の段階の行数が、PostgreSQL（#36）と同じになることを確かめる。
func TestSQLFlowDesign(t *testing.T) {
	t.Parallel()

	yaml, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "mysql", "erv.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	indented := "    sql: |\n      " + strings.ReplaceAll(strings.TrimSuffix(exampleSQL, "\n"), "\n", "\n      ") + "\n"
	if !strings.Contains(string(yaml), indented) {
		t.Fatalf("examples/mysql/erv.yaml does not have the sql:\n%s", indented)
	}

	db := designDatabase(t)

	out := collectFlow(t, db, exampleSQL, "7")
	if out.Unsplit != "" {
		t.Fatalf("unsplit: %s", out.Unsplit)
	}

	want := []string{
		"read 101,11 102,11 103,12 104,14 105,13 | 11,7 12,7 13,9",
		"join 101,11 102,11 103,12 105,13 × 104 no-partner JOIN customers c ON c.id = o.customer_id",
		"filter 101,11 102,11 103,12 × 105 condition c.tenant_id = ?",
		"filter 101,11 102,11 103,12",
		"group 北星工業,4200 青葉商事,20500",
		"order 青葉商事,20500 北星工業,4200",
	}
	if got := describeFlow(out); !slices.Equal(got, want) {
		t.Errorf("stages =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if flowRowCount(out) != 2 {
		t.Errorf("result rows = %d, want 2", flowRowCount(out))
	}

	// 段階 3 で残る行の元になった取引先は 11 と 12 で、条件に合う行になる。13（南風物産）は、デザインのとおり対象外になる。
	if got := cardStates(out, 2, "read", 1); got != "11:matched 12:matched 13:excluded" {
		t.Errorf("customers card at stage 3 = %q, want 13 excluded", got)
	}
}

// TestSampleRowsWriterKeepsForeignKeys は、外部キーの相手が無い仮の行（注文 104 の取引先 14）も入り、入れた後の
// 書き込みは外部キーを確かめることを確かめる。
func TestSampleRowsWriterKeepsForeignKeys(t *testing.T) {
	t.Parallel()

	db := designDatabase(t)

	if got := queryString(t, db, "SELECT GROUP_CONCAT(id ORDER BY id) FROM orders"); got != "101,102,103,104,105" {
		t.Errorf("orders = %s, want the 5 rows of the design", got)
	}

	conn, err := open(db)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = conn.Close() }()

	_, err = conn.ExecContext(t.Context(),
		"INSERT INTO orders (id, customer_id, status, amount, ordered_at) VALUES (106, 15, 'placed', 1, NOW())")
	if err == nil || !strings.Contains(err.Error(), "1452") {
		t.Errorf("insert an order without a customer after the sample rows: %v, want error 1452", err)
	}
}

// TestSQLFlowShapes は、MySQL の書き方の形を段階に分けて流せるか、1 段階に落とすかを確かめる。
// 表は a (id, k) に (1,1)・(2,1)・(3,2)、b (id) に 1・4。
func TestSQLFlowShapes(t *testing.T) {
	t.Parallel()

	db := workDatabase(t)
	execAll(t, db,
		"CREATE TABLE a (id int PRIMARY KEY, k int)", "CREATE TABLE b (id int PRIMARY KEY)",
		"INSERT INTO a VALUES (1, 1), (2, 1), (3, 2)", "INSERT INTO b VALUES (1), (4)",
	)

	tests := []struct {
		name   string
		sql    string
		params []string
		// stages は「種類:集まりごとの行の数」を「/」でつないだもの。unsplit は 1 段階に落とした理由に含む文字。
		// uses は、2 つ目の段階の条件が使う FROM の項目の番号。columns は、最初の FROM の項目で SQL が別名を付けて使う列。
		// 空なら確かめない。
		stages  string
		unsplit string
		uses    string
		columns string
	}{
		{
			name:   "? を条件ごとに当てる",
			sql:    "SELECT a.id FROM a WHERE a.k = ? AND a.id > ?",
			params: []string{"1", "1"},
			stages: "read:3/filter:2/filter:1/select:1",
		},
		{
			name:   "LIMIT ? も流せる（パラメータを SQL に埋め込まない）",
			sql:    "SELECT a.id FROM a ORDER BY a.id DESC LIMIT ?",
			params: []string{"2"},
			stages: "read:3/select:3/order:2",
		},
		{
			name:   "\" の文字列の中の ? はパラメータにしない（既定の sql_mode では \" は文字列）",
			sql:    "SELECT a.id FROM a WHERE CONCAT(a.k, \"?\") = \"1?\" AND a.id > ?",
			params: []string{"1"},
			stages: "read:3/filter:2/filter:1/select:1",
		},
		{name: "LEFT JOIN", sql: "SELECT a.id FROM a LEFT JOIN b ON b.id = a.id", stages: "read:3,2/join:3/select:3"},
		{
			name:   "|| は OR",
			sql:    "SELECT a.id FROM a WHERE a.k = 2 || a.id = 1 AND a.k = 1",
			stages: "read:3/filter:2/select:2",
		},
		{name: "FULL は別名", sql: "SELECT FULL.id FROM a FULL JOIN b ON b.id = FULL.id", unsplit: "FULL"},
		{
			name:   "` で囲んで定めた別名を、引用符を付けずに使う",
			sql:    "SELECT O.id FROM a AS `O` WHERE O.k = 1",
			stages: "read:3/filter:2/select:2",
			uses:   "[0]",
		},
		{
			name:    "副問い合わせの中で定めた同じ別名は、外の項目を隠す（a.n は外の a の列ではない）",
			sql:     "SELECT a.id FROM a WHERE a.k IN (SELECT a.n FROM (SELECT id AS n FROM b) AS a)",
			stages:  "read:3/filter:2/select:2",
			columns: "[id k]",
		},
		{
			name:    "` で囲んで定めた別名を、相関する副問い合わせの中で使う",
			sql:     "SELECT O.id FROM a AS `O` WHERE EXISTS (SELECT 1 FROM b WHERE b.id = `O`.k)",
			stages:  "read:3/filter:2/select:2",
			columns: "[id k]",
		},
		{
			name:    "` で囲んだ別名と引用符の無い別名で、大文字と小文字だけが違う",
			sql:     "SELECT o.id, `O`.id FROM a AS o JOIN a AS `O` ON o.id < `O`.id",
			unsplit: "aliases o that differ only in case",
		},
		{
			name:    "副問い合わせの中の別名が、外の別名と大文字と小文字だけ違う",
			sql:     "SELECT O.id FROM a AS O WHERE EXISTS (SELECT 1 FROM b AS o WHERE o.id = O.k)",
			unsplit: "aliases o that differ only in case",
		},
		{
			name:    "副問い合わせの中の別名の無い表の名前が、外の別名と大文字と小文字だけ違う",
			sql:     "SELECT B.id FROM a AS B WHERE EXISTS (SELECT 1 FROM b WHERE b.id = B.k)",
			unsplit: "aliases b that differ only in case",
		},
		{
			name:    "別名で修飾した列を SET で書き換える（o は列でなく項目の別名）",
			sql:     "UPDATE a o SET o.k = 5 WHERE o.id = ?",
			params:  []string{"2"},
			stages:  "read:3/filter:1/update:1",
			columns: "[id k]",
		},
		{
			name:   "# のコメントの中の ? と /*! は、ただの文字",
			sql:    "SELECT a.id FROM a # ? and /*! are comment text\nWHERE a.id = ?",
			params: []string{"2"},
			stages: "read:3/filter:1/select:1",
		},
		{
			name:    "SELECT の直後の最適化のヒントは、条件の値を変えうる",
			sql:     "SELECT /*+ SET_VAR(div_precision_increment = 0) */ a.id FROM a WHERE a.k / 3 > 0.3",
			unsplit: "optimizer hint",
		},
		{
			name: "段階の SQL を DB が断る形は 1 段階に落とす（FROM DUAL は読めない）", sql: "SELECT 1 AS one FROM DUAL",
			unsplit: "rejected",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := collectFlow(t, db, tt.sql, tt.params...)
			if !strings.Contains(out.Unsplit, tt.unsplit) || (tt.unsplit == "") != (out.Unsplit == "") {
				t.Fatalf("unsplit = %q, want %q", out.Unsplit, tt.unsplit)
			}

			if got := strings.Join(flowCounts(out), "/"); tt.stages != "" && got != tt.stages {
				t.Errorf("stages = %s, want %s", got, tt.stages)
			}

			checkUsesAndColumns(t, out, tt.uses, tt.columns)
		})
	}
}

// TestSQLFlowSQLMode は、字句の読み方を変える sql_mode の DB では、その文字（ANSI_QUOTES の "、NO_BACKSLASH_ESCAPES の \）を
// 含む SQL を 1 段階に落とし、含まない SQL と、字句の読み方を変えない sql_mode は今までどおり分けることを確かめる。
func TestSQLFlowSQLMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mode    string
		sql     string
		stages  string
		unsplit string
	}{
		{
			name: "NO_BACKSLASH_ESCAPES では \\ は文字列を閉じる前のただの文字", mode: "NO_BACKSLASH_ESCAPES",
			sql:     `SELECT a.id FROM a WHERE a.name = 'a\' OR a.id = 1 /* ' */ AND a.k = 1`,
			unsplit: "sql_mode NO_BACKSLASH_ESCAPES",
		},
		{
			name: "ANSI_QUOTES では \" は名前を囲む", mode: "ANSI_QUOTES",
			sql:     `SELECT "a".id FROM a WHERE "a".k = 1`,
			unsplit: "sql_mode ANSI_QUOTES",
		},
		{
			name: "ANSI は ANSI_QUOTES を含む", mode: "ANSI",
			sql:     `SELECT a.id FROM a WHERE "c\" = 1 OR a.id = 1 /* " */ AND a.k = 1`,
			unsplit: "sql_mode ANSI_QUOTES",
		},
		{
			name: "ANSI_QUOTES でも \" の無い SQL は分ける", mode: "ANSI_QUOTES",
			sql:    "SELECT a.id FROM a WHERE a.k = 1 AND a.id > 1",
			stages: "read:2/filter:2/filter:1/select:1",
		},
		{
			name: "PIPES_AS_CONCAT の || は文字をつなぐ。OR と同じく条件を分けない", mode: "PIPES_AS_CONCAT",
			sql:    "SELECT a.id FROM a WHERE a.name = 'x' || 'y' AND a.k = 1",
			stages: "read:2/filter:1/select:1",
		},
		{
			// HIGH_NOT_PRECEDENCE では (NOT a.k) BETWEEN 2 AND 3 で、どの行も合わない（既定なら 2 行とも合う）。段階の SQL も
			// 同じ接続で流すので、同じ読み方になる。
			name: "HIGH_NOT_PRECEDENCE でも、段階の条件は元の SQL と同じに読む", mode: "HIGH_NOT_PRECEDENCE",
			sql:    "SELECT a.id FROM a WHERE NOT a.k BETWEEN 2 AND 3 AND a.id > 0",
			stages: "read:2/filter:0/filter:0/select:0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			work := workDatabase(t)
			execAll(t, work,
				"CREATE TABLE a (id int PRIMARY KEY, name varchar(20), k int, `c\\` int)",
				"INSERT INTO a VALUES (1, 'x', 1, 0), (2, 'xy', 1, 1)",
			)

			db, err := domain.NewDatabaseURL(domain.DialectMySQL, work.Reveal()+"?sql_mode=%27"+tt.mode+"%27")
			if err != nil {
				t.Fatal(err)
			}

			out := collectFlow(t, db, tt.sql)
			if !strings.Contains(out.Unsplit, tt.unsplit) || (tt.unsplit == "") != (out.Unsplit == "") {
				t.Fatalf("unsplit = %q, want %q", out.Unsplit, tt.unsplit)
			}

			if got := strings.Join(flowCounts(out), "/"); tt.stages != "" && got != tt.stages {
				t.Errorf("stages = %s, want %s", got, tt.stages)
			}
		})
	}
}

// TestSQLFlowRowChange は、RETURNING の無い MySQL で、UPDATE・DELETE を、流した後に読み直した表と照らして段階に分け、
// 照らせないものは 1 段階に落とすことを確かめる。流したものは取り消し、DB の行は変わらない。
func TestSQLFlowRowChange(t *testing.T) {
	t.Parallel()

	const ordersNow = "SELECT GROUP_CONCAT(CONCAT_WS(':', id, status, updated_at) ORDER BY id) FROM orders"

	tests := []struct {
		name    string
		sql     string
		params  []string
		stages  string
		changed []string
		unsplit string
	}{
		{
			name:    "UPDATE は、主キーで前と後の行を合わせ、変わった列を出す",
			sql:     "UPDATE orders o\nSET status = ?\nWHERE o.customer_id = ?\n  AND o.invoiced_at IS NULL",
			params:  []string{"billed", "11"},
			stages:  "read:5/filter:2/filter:2/update:2",
			changed: []string{"101 updated status", "102 updated status"},
		},
		{
			name:    "UPDATE の SET の列を、別名で修飾して書く",
			sql:     "UPDATE orders o SET o.status = 'billed' WHERE o.id = ?",
			params:  []string{"102"},
			stages:  "read:5/filter:1/update:1",
			changed: []string{"102 updated status"},
		},
		{
			name:    "DELETE",
			sql:     "DELETE FROM orders WHERE orders.id = ?",
			params:  []string{"105"},
			stages:  "read:5/filter:1/delete:1",
			changed: []string{"105 deleted "},
		},
		{
			name:    "外部結合の無い DELETE で、全部の列が NULL の行を消す",
			sql:     "DELETE FROM nulls WHERE nulls.v IS NULL",
			stages:  "read:2/filter:1/delete:1",
			changed: []string{"NULL deleted "},
		},
		{name: "主キーの無い表の UPDATE", sql: "UPDATE nopk SET v = 'c' WHERE id = 1", unsplit: "no primary key"},
		{name: "自己参照の CASCADE で別の行も消える DELETE", sql: "DELETE FROM tree WHERE id = 1", unsplit: "differs"},
		{
			name:    "複数の表の UPDATE",
			sql:     "UPDATE orders o JOIN customers c ON c.id = o.customer_id SET o.status = 'x'",
			unsplit: "FROM item",
		},
		{name: "LIMIT の付いた DELETE", sql: "DELETE FROM orders ORDER BY id LIMIT 1", unsplit: "ORDER BY or LIMIT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// 同じ行を並べて書き換えると、DB が取引をデッドロックとして戻すので、DB を分ける。
			db := designDatabase(t)
			execAll(t, db,
				"CREATE TABLE nopk (id int, v text)", "INSERT INTO nopk VALUES (1, 'a'), (2, 'b')",
				"CREATE TABLE tree (id int PRIMARY KEY, parent_id int, "+
					"FOREIGN KEY (parent_id) REFERENCES tree (id) ON DELETE CASCADE)",
				"INSERT INTO tree VALUES (1, NULL), (2, 1), (3, NULL)",
				"CREATE TABLE nulls (v int)", "INSERT INTO nulls VALUES (NULL), (4)",
			)

			before := queryString(t, db, ordersNow)

			out := collectFlow(t, db, tt.sql, tt.params...)
			checkFlowChange(t, out, tt.unsplit, tt.stages, tt.changed)

			// 流したものは取り消すので、DB の行は変わらない。
			if after := queryString(t, db, ordersNow); after != before {
				t.Errorf("orders after the flow = %s, want them unchanged %s", after, before)
			}
		})
	}
}

// TestSQLFlowNotRolledBack は、取り消せない表（MyISAM）の変更は、後の SQL に見えるので、段階を出さずに誤りにすることを
// 確かめる。
func TestSQLFlowNotRolledBack(t *testing.T) {
	t.Parallel()

	db := workDatabase(t)
	execAll(t, db, "CREATE TABLE plain (id int PRIMARY KEY, v int) ENGINE = MyISAM", "INSERT INTO plain VALUES (1, 1)")

	_, err := collectFlowErr(t, db, "UPDATE plain SET v = 2")
	if !errors.Is(err, ErrSQLQueryNotRolledBack) {
		t.Errorf("err = %v, want %v", err, ErrSQLQueryNotRolledBack)
	}
}

func TestSQLQueryRunnerSession(t *testing.T) {
	t.Parallel()

	db := workDatabase(t)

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

	_, err = session.Query(t.Context(), "SELECT 1; SELECT 2", nil)
	if !errors.Is(err, domain.ErrSQLQueryRejected) {
		t.Errorf("two statements: err = %v, want %v", err, domain.ErrSQLQueryRejected)
	}

	res, err := session.Query(t.Context(), "SELECT ? AS one", []domain.SQLParam{domain.SQLParamText("1")})
	if err != nil || len(res.Rows()) != 1 || res.Columns()[0] != "one" {
		t.Errorf("after rejection: %v %v, want one row", res, err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = session.Query(canceled, "SELECT 1", nil)
	if err == nil || errors.Is(err, domain.ErrSQLQueryRejected) {
		t.Errorf("canceled: err = %v, want an error that is not %v", err, domain.ErrSQLQueryRejected)
	}
}

// designDatabase は、作業用の DB に examples/mysql のマイグレーションを版の順に全部流し、デザインの行を入れる。
func designDatabase(t *testing.T) domain.DatabaseURL {
	t.Helper()

	db := workDatabase(t)

	// 版の数字の桁はどのファイルも同じなので、名前の順が版の順になる。
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "examples", "mysql", "db", "migration", "V*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations: %v %v", files, err)
	}

	slices.Sort(files)

	for _, f := range files {
		sql, readErr := os.ReadFile(f)
		if readErr != nil {
			t.Fatal(readErr)
		}

		execAll(t, db, string(sql))
	}

	order := func(id, customer, amount, day string) []domain.SampleCellParams {
		return flowCells("id", id, "customer_id", customer, "status", "placed", "amount", amount,
			"ordered_at", "2026-11-"+day)
	}

	rows, err := domain.NewSampleRows(domain.SampleRowsParams{Tables: []domain.SampleTableParams{
		{Name: "orders", Rows: [][]domain.SampleCellParams{
			order("101", "11", "12000", "01"), order("102", "11", "8500", "02"), order("103", "12", "4200", "03"),
			order("104", "14", "3000", "04"), order("105", "13", "9900", "05"),
		}},
		{Name: "customers", Rows: [][]domain.SampleCellParams{
			flowCells("id", "11", "tenant_id", "7", "code", "C11", "name", "青葉商事"),
			flowCells("id", "12", "tenant_id", "7", "code", "C12", "name", "北星工業"),
			flowCells("id", "13", "tenant_id", "9", "code", "C13", "name", "南風物産"),
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if err := NewSampleRowsWriter().Write(t.Context(), db, rows); err != nil {
		t.Fatal(err)
	}

	return db
}

func flowCells(kv ...string) []domain.SampleCellParams {
	out := make([]domain.SampleCellParams, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, domain.SampleCellParams{Column: kv[i], Value: domain.SampleText(kv[i+1])})
	}

	return out
}

// collectFlow は、db で sql を params で流し、段階ごとの行を集める。仮の行は入れない。
func collectFlow(t *testing.T, db domain.DatabaseURL, sql string, params ...string) usecase.SQLFlowOutput {
	t.Helper()

	out, err := collectFlowErr(t, db, sql, params...)
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func collectFlowErr(t *testing.T, db domain.DatabaseURL, sql string, params ...string) (usecase.SQLFlowOutput, error) {
	t.Helper()

	ps := make([]domain.SQLParam, 0, len(params))
	for _, p := range params {
		ps = append(ps, domain.SQLParamText(p))
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		MigrationsDir: "db/migration", MigrationsFormat: "flyway", Dialect: "mysql", OutputDir: "erv-site",
		SQLFlows: []domain.SQLFlowParams{{Name: "flow", Version: "1.0.25", SQL: sql, Params: ps}},
	})
	if err != nil {
		t.Fatal(err)
	}

	empty, err := domain.NewSampleRows(domain.SampleRowsParams{})
	if err != nil {
		t.Fatal(err)
	}

	return usecase.NewSQLFlowUsecase(NewSampleRowsWriter(), NewSQLQueryRunner()).Collect(t.Context(),
		usecase.CollectSQLFlowInput{
			Database: db,
			Dialect:  domain.DialectMySQL,
			Flow:     setting.SQLFlows()[0],
			Rows:     empty,
		})
}

// describeFlow は、段階ごとに「種類 行… [| 次の集まりの行…] [× 外れた行の最初の 2 列 理由 句]」を返す。行は最初の 2 列を
// 「,」でつなぎ、ORDER BY の無い段階では並べ替える。
func describeFlow(out usecase.SQLFlowOutput) []string {
	var stages []string

	for _, s := range out.Stages {
		sets := make([]string, 0, len(s.Sets))

		for _, set := range s.Sets {
			rows := make([]string, 0, len(set.Rows))
			for _, r := range set.Rows {
				rows = append(rows, firstTwo(r))
			}

			if s.Kind != "order" {
				slices.Sort(rows)
			}

			sets = append(sets, strings.Join(rows, " "))
		}

		parts := []string{s.Kind + " " + strings.Join(sets, " | ")}

		for _, d := range s.Dropped {
			parts = append(parts, *out.Stages[d.Stage].Sets[d.Set].Rows[d.Row].Values[0]+" "+d.Reason+" "+d.Clause)
		}

		stages = append(stages, strings.Join(parts, " × "))
	}

	return stages
}

func firstTwo(r usecase.SQLRowOutput) string {
	var vals []string

	for _, v := range r.Values[:min(2, len(r.Values))] {
		if v == nil {
			vals = append(vals, "NULL")
		} else {
			vals = append(vals, *v)
		}
	}

	return strings.Join(vals, ",")
}

// flowCounts は、段階ごとの「種類:集まりごとの行の数」。
func flowCounts(out usecase.SQLFlowOutput) []string {
	var stages []string

	for _, s := range out.Stages {
		counts := make([]string, 0, len(s.Sets))
		for _, set := range s.Sets {
			counts = append(counts, strconv.Itoa(len(set.Rows)))
		}

		stages = append(stages, s.Kind+":"+strings.Join(counts, ","))
	}

	return stages
}

// cardStates は、段階 stage の kind のカードのうち source の項目のものの行を、「最初の列[:状態]」で並べる。状態が plain なら省く。
func cardStates(out usecase.SQLFlowOutput, stage int, kind string, source int) string {
	for _, c := range out.Stages[stage].Cards {
		if c.Kind != kind || c.Source != source {
			continue
		}

		rows := make([]string, 0, len(c.Rows))

		for _, r := range c.Rows {
			row := *r.Values[0]
			if r.State != "plain" {
				row += ":" + r.State
			}

			rows = append(rows, row)
		}

		return strings.Join(rows, " ")
	}

	return fmt.Sprintf("no %s card for source %d", kind, source)
}

// changedCard は、最後の段階の結果のカードの、書き換えた・消した行を「id 状態 変わった列の名前」にする。
// 時刻の列（トリガーが書き換える updated_at）は、同じ秒に入れた行では変わらないので除く。
func changedCard(out usecase.SQLFlowOutput) []string {
	cards := out.Stages[len(out.Stages)-1].Cards
	card := cards[len(cards)-1]

	var rows []string

	for _, r := range card.Rows {
		if r.State != "updated" && r.State != "deleted" {
			continue
		}

		names := make([]string, 0, len(r.Changed))

		for _, c := range r.Changed {
			if name := card.Columns[c].Name; name != "updated_at" {
				names = append(names, name)
			}
		}

		first := "NULL"
		if r.Values[0] != nil {
			first = *r.Values[0]
		}

		rows = append(rows, first+" "+r.State+" "+strings.Join(names, ","))
	}

	return rows
}

func flowRowCount(out usecase.SQLFlowOutput) int {
	if out.ResultRowCount == nil {
		return -1
	}

	return *out.ResultRowCount
}

// checkFlowChange は、UPDATE・DELETE の SQL の動き out を確かめる。unsplit が空でなければ、1 段階に落とした理由に
// unsplit を含み、行数を出さないこと。空なら、段階の行の数が stages、結果のカードの書き換えた・消した行が changed で、
// 行数がその数であること。
func checkFlowChange(t *testing.T, out usecase.SQLFlowOutput, unsplit, stages string, changed []string) {
	t.Helper()

	if !strings.Contains(out.Unsplit, unsplit) || (unsplit == "") != (out.Unsplit == "") {
		t.Fatalf("unsplit = %q, want %q", out.Unsplit, unsplit)
	}

	if unsplit != "" {
		if out.ResultRowCount != nil {
			t.Errorf("result rows = %d, want none for a change that is not split", *out.ResultRowCount)
		}

		return
	}

	if got := strings.Join(flowCounts(out), "/"); got != stages {
		t.Errorf("stages = %s, want %s", got, stages)
	}

	if got := changedCard(out); !slices.Equal(got, changed) {
		t.Errorf("changed rows = %q, want %q", got, changed)
	}

	if flowRowCount(out) != len(changed) {
		t.Errorf("result rows = %d, want %d", flowRowCount(out), len(changed))
	}
}

// checkUsesAndColumns は、2 つ目の段階の条件が使う FROM の項目の番号 uses と、最初の FROM の項目で使う列 columns を
// 確かめる。空なら確かめない。
func checkUsesAndColumns(t *testing.T, out usecase.SQLFlowOutput, uses, columns string) {
	t.Helper()

	if uses != "" && fmt.Sprint(out.Stages[1].Uses) != uses {
		t.Errorf("uses = %v, want %s", out.Stages[1].Uses, uses)
	}

	if columns != "" && fmt.Sprint(out.Sources[0].Columns) != columns {
		t.Errorf("columns = %v, want %s", out.Sources[0].Columns, columns)
	}
}
