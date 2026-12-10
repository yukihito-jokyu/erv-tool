//go:build docker

package postgres

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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

	if !strings.Contains(out.Unsplit, "$1::int") || len(out.Stages) != 1 || out.ResultRowCount != 5 {
		t.Errorf("got unsplit %q, %d stages, %d rows; want one stage of 5 rows with the $1::int hint",
			out.Unsplit, len(out.Stages), out.ResultRowCount)
	}

	// 型を書けば、読む・条件・列を選ぶの 3 段階に分けられる。
	out, err = collectSQLFlow(t, db, strings.Replace(untyped, "$1 IS", "$1::bigint IS", 1), "11")
	if err != nil {
		t.Fatal(err)
	}

	if out.Unsplit != "" || len(out.Stages) != 3 || out.ResultRowCount != 5 {
		t.Errorf("typed: got unsplit %q, %d stages, %d rows; want 3 stages of 5 rows", out.Unsplit, len(out.Stages),
			out.ResultRowCount)
	}

	// 元の SQL で型が決まらなければ、誤りとして返す。
	_, err = collectSQLFlow(t, db, "SELECT o.id FROM orders o WHERE $1 IS NULL", "11")
	t.Logf("err: %v", err)

	if !errors.Is(err, domain.ErrSQLParamType) {
		t.Errorf("err = %v, want %v", err, domain.ErrSQLParamType)
	}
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

	if out.ResultRowCount != 2 {
		t.Errorf("result rows = %d, want 2", out.ResultRowCount)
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
