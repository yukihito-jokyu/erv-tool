package usecase_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	errWriteRows = errors.New("write rows failed")
	errLost      = errors.New("connection lost")
	errRejected  = fmt.Errorf("%w: syntax error", domain.ErrSQLQueryRejected)
)

// flowSQL は、読む・条件・列を選ぶの 3 段階に分かれる SQL。
const flowSQL = "SELECT o.id FROM orders o WHERE o.id > $1"

type fakeRowsWriter struct {
	err  error
	urls []string
}

func (f *fakeRowsWriter) Write(_ context.Context, url domain.DatabaseURL, _ domain.SampleRows) error {
	f.urls = append(f.urls, url.String())

	return f.err
}

// fakeQueryRunner は、流された SQL の順に、answers を 1 つずつ返す。
type fakeQueryRunner struct {
	connectErr error
	closeErr   error
	sqlMode    domain.SQLMode
	answers    []answer
	// queries は、流された SQL とパラメータを「<SQL> <パラメータ>」の形で持つ。
	queries []string
	closed  bool
}

type answer struct {
	res domain.SQLQueryResult
	err error
}

func (f *fakeQueryRunner) Connect(_ context.Context, _ domain.DatabaseURL) (usecase.SQLQuerySession, error) {
	if f.connectErr != nil {
		return usecase.SQLQuerySession{}, f.connectErr
	}

	query := func(_ context.Context, sql string, params []domain.SQLParam) (domain.SQLQueryResult, error) {
		var ps []string
		for _, p := range params {
			ps = append(ps, p.Text())
		}

		f.queries = append(f.queries, sql+" "+fmt.Sprint(ps))

		if len(f.answers) == 0 {
			return domain.SQLQueryResult{}, errLost
		}

		a := f.answers[0]
		f.answers = f.answers[1:]

		return a.res, a.err
	}

	return usecase.SQLQuerySession{
		Query: query,
		// QueryThen は、sql と then に、answers を 1 つずつ返す。sql が誤りなら then は流さない。
		QueryThen: func(
			ctx context.Context, sql string, params []domain.SQLParam, then string,
		) (domain.SQLQueryResult, domain.SQLQueryResult, error) {
			res, err := query(ctx, sql, params)
			if err != nil {
				return domain.SQLQueryResult{}, domain.SQLQueryResult{}, err
			}

			after, err := query(ctx, then, nil)

			return res, after, err
		},
		Close: func(_ context.Context) error {
			f.closed = true

			return f.closeErr
		},
		SQLMode: f.sqlMode,
	}, nil
}

func TestSQLFlowUsecaseCollect(t *testing.T) {
	t.Parallel()

	ids := func(t *testing.T, ids ...string) domain.SQLQueryResult {
		t.Helper()

		return queryResult(t, []string{"id"}, ids...)
	}
	parts := func(t *testing.T, ids ...string) domain.SQLQueryResult {
		t.Helper()

		var rows []string
		for _, id := range ids {
			rows = append(rows, id+"|NULL")
		}

		return queryResult(t, []string{"id", "erv:end"}, rows...)
	}

	tests := []struct {
		name    string
		sql     string
		answers func(t *testing.T) []answer
		// want は「段階の種類:行の数」を並べたもの。
		want        string
		wantDropped string
		wantUnsplit error
		wantQueries int
		// wantLast は、最後の段階の行の値。NULL は NULL と書く。空なら比べない。
		wantLast string
	}{
		{
			name: "段階に分けて流し、外れた行と理由を集める",
			sql:  flowSQL,
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{
					{res: ids(t, "2", "3")},
					{res: parts(t, "1", "2", "3")},
					{res: parts(t, "2", "3")},
					{res: ids(t, "2", "3")},
				}
			},
			want: "read:3 filter:2 select:2", wantDropped: "0/0/0 condition o.id > $1", wantQueries: 4,
		},
		{
			name: "NULL の値は nil にし、文字の値と分ける",
			sql:  flowSQL,
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{
					{res: ids(t, "NULL", "3")},
					{res: parts(t, "1", "NULL", "3")},
					{res: parts(t, "NULL", "3")},
					{res: ids(t, "NULL", "3")},
				}
			},
			want: "read:3 filter:2 select:2", wantDropped: "0/0/0 condition o.id > $1", wantQueries: 4,
			wantLast: "NULL 3",
		},
		{
			name: "段階の SQL を DB が断ったら、元の SQL の結果を 1 段階にする",
			sql:  flowSQL,
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{{res: ids(t, "2", "3")}, {res: parts(t, "1", "2", "3")}, {err: errRejected}}
			},
			want: "whole:2", wantUnsplit: domain.ErrSQLQueryRejected, wantQueries: 3,
		},
		{
			name: "段階の行が元の SQL の結果につながらなければ、1 段階にする",
			sql:  flowSQL,
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{
					{res: ids(t, "2", "3")},
					{res: parts(t, "1", "2", "3")},
					{res: parts(t, "2", "3")},
					{res: ids(t, "3")},
				}
			},
			want: "whole:2", wantUnsplit: domain.ErrSQLStageMismatch, wantQueries: 4,
		},
		{
			name: "分けられない形は、元の SQL だけを流して 1 段階にする",
			sql:  "SELECT 1 AS id UNION SELECT 2",
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{{res: ids(t, "1", "2")}}
			},
			want: "whole:2", wantUnsplit: domain.ErrSQLStageUnsupported, wantQueries: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			writer := &fakeRowsWriter{}
			runner := &fakeQueryRunner{answers: tt.answers(t)}

			out, err := usecase.NewSQLFlowUsecase(writer, runner).Collect(t.Context(), flowInput(t, tt.sql))
			if err != nil {
				t.Fatal(err)
			}

			checkCollected(t, out, tt.want, tt.wantDropped, tt.wantUnsplit)
			checkLastValues(t, out, tt.wantLast)

			if out.Name != "q" || out.ResultRowCount == nil || *out.ResultRowCount != 2 ||
				len(runner.queries) != tt.wantQueries || !runner.closed {
				t.Errorf("name %q, %v result rows, queries %q, closed %v", out.Name, out.ResultRowCount, runner.queries,
					runner.closed)
			}

			if !slices.Equal(writer.urls, []string{"postgres://db/erv_work"}) {
				t.Errorf("rows written to %v", writer.urls)
			}
		})
	}
}

// TestSQLFlowUsecaseCollectParams は、元の SQL には全部の値を、段階の SQL には使う値だけを振り直して渡すことを確かめる。
func TestSQLFlowUsecaseCollectParams(t *testing.T) {
	t.Parallel()

	idRow := queryResult(t, []string{"id"}, "6")
	partRow := queryResult(t, []string{"id", "erv:end"}, "6|NULL")
	runner := &fakeQueryRunner{answers: []answer{{res: idRow}, {res: partRow}, {res: partRow}, {res: idRow}}}

	uc := usecase.NewSQLFlowUsecase(&fakeRowsWriter{}, runner)

	out, err := uc.Collect(t.Context(), flowInput(t, flowSQL))
	if err != nil {
		t.Fatal(err)
	}

	parts := "SELECT o.*, NULL AS \"erv:end\"\nFROM orders o"
	want := []string{
		flowSQL + " [5]",
		parts + " []",
		parts + "\nWHERE (o.id > $1) [5]",
		flowSQL + " [5]",
	}

	if !slices.Equal(runner.queries, want) || out.ParamMarker != "$" {
		t.Errorf("queries = %q, marker %q; want %q, $", runner.queries, out.ParamMarker, want)
	}
}

// MySQL は、パラメータを ? で書き、段階の SQL にも ? のまま、その SQL に入った ? の値を渡す。画面には ? の書き方を渡す。
// TestSQLFlowUsecaseCollectMySQL は、MySQL の SQL を段階に分けて流し、段階の SQL に、その SQL に入った ? の値だけを渡すことを
// 確かめる。
func TestSQLFlowUsecaseCollectMySQL(t *testing.T) {
	t.Parallel()

	const (
		parts      = "SELECT o.*, NULL AS \"erv:end\"\nFROM orders o"
		commented  = "SELECT o.id FROM orders o # ? and /*! are ordinary comment text\nWHERE o.id > ?"
		deleteNull = "DELETE FROM t WHERE t.v IS NULL"
	)

	tests := []struct {
		name string
		sql  string
		// answers は、流された SQL の順に返す結果。queries は、流された SQL とパラメータ。
		answers func(t *testing.T) []answer
		// want と dropped は checkCollected の形。clause は 2 つ目の段階の句。
		want    string
		dropped string
		clause  string
		queries []string
	}{
		{
			name: "? の値は、条件の段階に渡す",
			sql:  "SELECT o.id FROM orders o WHERE o.id > ?",
			answers: func(t *testing.T) []answer {
				t.Helper()

				return mysqlSelectAnswers(t)
			},
			want:   "read:1 filter:1 select:1",
			clause: "o.id > ?",
			queries: []string{
				"SELECT o.id FROM orders o WHERE o.id > ? [5]", parts + " []", parts + "\nWHERE (o.id > ?) [5]",
				"SELECT o.id FROM orders o WHERE o.id > ? [5]",
			},
		},
		{
			name: "# のコメントの中の ? と /*! は、ただの文字",
			sql:  commented,
			answers: func(t *testing.T) []answer {
				t.Helper()

				return mysqlSelectAnswers(t)
			},
			want:    "read:1 filter:1 select:1",
			clause:  "o.id > ?",
			queries: []string{commented + " [5]", parts + " []", parts + "\nWHERE (o.id > ?) [5]", commented + " [5]"},
		},
		{
			name: "外部結合の無い DELETE で、全部の列が NULL の行を消す",
			sql:  deleteNull,
			answers: func(t *testing.T) []answer {
				t.Helper()

				cols := []string{"v", "erv:end"}

				return []answer{
					{res: commandResult(t, 1)},
					{res: queryResult(t, cols, "NULL|NULL", "4|NULL")},
					{res: queryResult(t, cols, "NULL|NULL")},
					{res: commandResult(t, 1)},
					{res: queryResult(t, cols, "4|NULL")},
				}
			},
			want:    "read:2 filter:1 delete:1",
			dropped: "0/0/1 condition t.v IS NULL",
			clause:  "t.v IS NULL",
			queries: []string{
				deleteNull + " []", "SELECT t.*, NULL AS \"erv:end\"\nFROM t []",
				"SELECT t.*, NULL AS \"erv:end\"\nFROM t\nWHERE (t.v IS NULL) []", deleteNull + " []",
				"SELECT t.*, NULL AS \"erv:end\"\nFROM t []",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runner := &fakeQueryRunner{answers: tt.answers(t)}

			out, err := usecase.NewSQLFlowUsecase(&fakeRowsWriter{}, runner).
				Collect(t.Context(), mysqlFlowInput(t, tt.sql))
			if err != nil {
				t.Fatal(err)
			}

			if out.ParamMarker != "?" {
				t.Errorf("marker = %q, want ?", out.ParamMarker)
			}

			checkCollected(t, out, tt.want, tt.dropped, nil)

			if out.Stages[1].Clause != tt.clause {
				t.Errorf("clause = %q, want %q", out.Stages[1].Clause, tt.clause)
			}

			if !slices.Equal(runner.queries, tt.queries) {
				t.Errorf("queries =\n%s\nwant\n%s", strings.Join(runner.queries, "\n"), strings.Join(tt.queries, "\n"))
			}
		})
	}
}

// TestSQLFlowUsecaseCollectMySQLSQLMode は、接続の sql_mode で読み方の変わる文字を含む SQL を、段階の SQL を流さずに
// 1 段階に落とすことを確かめる。
func TestSQLFlowUsecaseCollectMySQLSQLMode(t *testing.T) {
	t.Parallel()

	const quoted = `SELECT "o".id FROM orders o WHERE "o".id > ?`

	tests := []struct {
		name    string
		mode    string
		unsplit string
		queries []string
	}{
		{
			name: "ANSI_QUOTES の接続では \" を含む SQL を分けない", mode: "ANSI_QUOTES,ONLY_FULL_GROUP_BY",
			unsplit: "sql_mode ANSI_QUOTES", queries: []string{quoted + " [5]"},
		},
		{
			name: "既定の sql_mode の接続では分ける", mode: "ONLY_FULL_GROUP_BY",
			queries: []string{
				quoted + " [5]", "SELECT o.*, NULL AS \"erv:end\"\nFROM orders o []",
				"SELECT o.*, NULL AS \"erv:end\"\nFROM orders o\nWHERE (\"o\".id > ?) [5]", quoted + " [5]",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runner := &fakeQueryRunner{answers: mysqlSelectAnswers(t), sqlMode: domain.NewSQLMode(tt.mode)}

			out, err := usecase.NewSQLFlowUsecase(&fakeRowsWriter{}, runner).
				Collect(t.Context(), mysqlFlowInput(t, quoted))
			if err != nil {
				t.Fatal(err)
			}

			if !strings.Contains(out.Unsplit, tt.unsplit) || (tt.unsplit == "") != (out.Unsplit == "") {
				t.Errorf("unsplit = %q, want %q", out.Unsplit, tt.unsplit)
			}

			if !slices.Equal(runner.queries, tt.queries) {
				t.Errorf("queries =\n%s\nwant\n%s", strings.Join(runner.queries, "\n"), strings.Join(tt.queries, "\n"))
			}
		})
	}
}

// updateSQL は、読む・条件・書き換えるの 3 段階に分かれる UPDATE。
const updateSQL = "UPDATE orders o SET status = 'billed' WHERE o.id > $1"

// TestSQLFlowUsecaseCollectRowChange は、UPDATE の書き換えた行の数・書き換える前の値と変わった列を出すことと、
// 書き換える段階の SQL を DB が断れば（PostgreSQL 17 以前の RETURNING WITH (OLD …)）1 段階に落とすことを確かめる。
func TestSQLFlowUsecaseCollectRowChange(t *testing.T) {
	t.Parallel()

	cols := []string{"id", "status", "erv:end"}
	read := func(t *testing.T) domain.SQLQueryResult {
		t.Helper()

		return queryResult(t, cols, "5|placed|NULL", "6|placed|NULL")
	}

	tests := []struct {
		name string
		// affected は、元の UPDATE が書き換えた行の数。
		affected int64
		last     answer
		// after は、書き換えた後に読み直した表。
		after       []answer
		want        string
		wantDropped string
		wantUnsplit error
		// wantResult は、結果のカードの行ごとの「状態 値 書き換える前の値 変わった列」。
		wantResult []string
		// wantCount は結果の行数。-1 なら行数を出さない。
		wantCount int
	}{
		{
			name: "書き換えた行を出す", affected: 1,
			last:  answer{res: queryResult(t, slices.Concat(cols, cols), "6|placed|NULL|6|billed|NULL")},
			after: []answer{{res: queryResult(t, cols, "6|billed|NULL", "5|placed|NULL")}},
			want:  "read:2 filter:1 update:1", wantDropped: "0/0/0 condition o.id > $1",
			wantResult: []string{"plain [5 placed] [] []", "updated [6 billed] [6 placed] [1]"},
			wantCount:  1,
		},
		{
			name:  "元の UPDATE と、書き換える段階の書き換えた行の数が違えば 1 段階に落とす（流すたびに変わる条件）",
			last:  answer{res: queryResult(t, slices.Concat(cols, cols), "6|placed|NULL|6|billed|NULL")},
			after: []answer{{res: queryResult(t, cols, "5|placed|NULL", "6|billed|NULL")}},
			want:  "whole:0", wantUnsplit: domain.ErrSQLStageMismatch, wantCount: -1,
		},
		{
			name:     "書き換えた後の表で、書き換えなかった行も変わっていれば 1 段階に落とす（AFTER のトリガー・自己参照の CASCADE）",
			affected: 1,
			last:     answer{res: queryResult(t, slices.Concat(cols, cols), "6|placed|NULL|6|billed|NULL")},
			after:    []answer{{res: queryResult(t, cols, "5|billed|NULL", "6|billed|NULL")}},
			want:     "whole:0", wantUnsplit: domain.ErrSQLStageMismatch, wantCount: -1,
		},
		{
			name: "書き換えた後の表を読み直す SQL を DB が断れば 1 段階に落とす", affected: 1,
			last:  answer{res: queryResult(t, slices.Concat(cols, cols), "6|placed|NULL|6|billed|NULL")},
			after: []answer{{err: errRejected}},
			want:  "whole:0", wantUnsplit: domain.ErrSQLQueryRejected, wantCount: -1,
		},
		{
			name: "書き換える段階を DB が断れば 1 段階に落とす", affected: 1,
			last: answer{err: errRejected},
			want: "whole:0", wantUnsplit: domain.ErrSQLQueryRejected, wantCount: -1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runner := &fakeQueryRunner{answers: slices.Concat([]answer{
				{
					res: commandResult(t, tt.affected),
				},
				{res: read(t)},
				{res: queryResult(t, cols, "6|placed|NULL")},
				tt.last,
			}, tt.after)}

			out, err := usecase.NewSQLFlowUsecase(&fakeRowsWriter{}, runner).
				Collect(t.Context(), flowInput(t, updateSQL))
			if err != nil {
				t.Fatal(err)
			}

			checkCollected(t, out, tt.want, tt.wantDropped, tt.wantUnsplit)
			checkRowChangeResult(t, out, tt.wantResult, tt.wantCount)
		})
	}
}

// TestSQLFlowUsecaseCollectNoRows は、段階に分けずに流した、行を返さない文の結果の行数を 0 と言い切らないことを確かめる（#12）。
func TestSQLFlowUsecaseCollectNoRows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		res  func(t *testing.T) domain.SQLQueryResult
		// want は「段階の種類:行の数」。
		want string
		// wantCount は結果の行数。-1 なら行数を出さない。
		wantCount int
		wantCards int
	}{
		{
			name: "RETURNING の無い INSERT は、入れた行があっても行数とカードを出さない",
			sql:  "INSERT INTO orders (id) VALUES (7), (8)",
			res: func(t *testing.T) domain.SQLQueryResult {
				t.Helper()

				return commandResult(t, 2)
			},
			want: "whole:0", wantCount: -1,
		},
		{
			name: "RETURNING のある INSERT は、返した行のカードと行数を出す",
			sql:  "INSERT INTO orders (id) VALUES (7) RETURNING id",
			res: func(t *testing.T) domain.SQLQueryResult {
				t.Helper()

				return queryResult(t, []string{"id"}, "7")
			},
			want: "whole:1", wantCount: 1, wantCards: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runner := &fakeQueryRunner{answers: []answer{{res: tt.res(t)}}}

			out, err := usecase.NewSQLFlowUsecase(&fakeRowsWriter{}, runner).Collect(t.Context(), flowInput(t, tt.sql))
			if err != nil {
				t.Fatal(err)
			}

			checkCollected(t, out, tt.want, "", domain.ErrSQLStageUnsupported)

			if got := out.ResultRowCount; (got == nil) != (tt.wantCount < 0) || got != nil && *got != tt.wantCount {
				t.Errorf("result rows = %v, want %d", got, tt.wantCount)
			}

			if cards := out.Stages[0].Cards; len(cards) != tt.wantCards {
				t.Errorf("cards = %v, want %d", cards, tt.wantCards)
			}
		})
	}
}

func TestSQLFlowUsecaseCollectFails(t *testing.T) {
	t.Parallel()

	ok := func(t *testing.T) domain.SQLQueryResult {
		t.Helper()

		return queryResult(t, []string{"id"}, "2")
	}

	tests := []struct {
		name    string
		writer  *fakeRowsWriter
		runner  func(t *testing.T) *fakeQueryRunner
		wantErr error
	}{
		{
			name:    "仮の行を入れられない",
			writer:  &fakeRowsWriter{err: errWriteRows},
			runner:  func(*testing.T) *fakeQueryRunner { return &fakeQueryRunner{} },
			wantErr: errWriteRows,
		},
		{
			name:    "つなげない",
			runner:  func(*testing.T) *fakeQueryRunner { return &fakeQueryRunner{connectErr: errConnect} },
			wantErr: errConnect,
		},
		{
			name: "元の SQL を DB が断った",
			runner: func(*testing.T) *fakeQueryRunner {
				return &fakeQueryRunner{answers: []answer{{err: errRejected}}}
			},
			wantErr: domain.ErrSQLQueryRejected,
		},
		{
			name: "段階の途中で接続が切れた（断られたのでなければ 1 段階に落とさない）",
			runner: func(t *testing.T) *fakeQueryRunner {
				t.Helper()

				return &fakeQueryRunner{answers: []answer{{res: ok(t)}}}
			},
			wantErr: errLost,
		},
		{
			name: "閉じられない",
			runner: func(t *testing.T) *fakeQueryRunner {
				t.Helper()

				return &fakeQueryRunner{closeErr: errClose, answers: []answer{{res: ok(t)}, {err: errRejected}}}
			},
			wantErr: errClose,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			writer := tt.writer
			if writer == nil {
				writer = &fakeRowsWriter{}
			}

			runner := tt.runner(t)

			_, err := usecase.NewSQLFlowUsecase(writer, runner).Collect(t.Context(), flowInput(t, flowSQL))
			if !errors.Is(err, tt.wantErr) || !strings.Contains(err.Error(), `sql flow "q"`) {
				t.Errorf("err = %v, want %v with the flow name", err, tt.wantErr)
			}

			if !errors.Is(tt.wantErr, errWriteRows) && !errors.Is(tt.wantErr, errConnect) && !runner.closed {
				t.Error("session is not closed")
			}
		})
	}
}

// checkCollected は、段階を「種類:行の数」、外れた行を「段階/集まり/行 理由 句」にして比べる。
func checkCollected(t *testing.T, out usecase.SQLFlowOutput, want, wantDropped string, wantUnsplit error) {
	t.Helper()

	var got, dropped []string

	for _, s := range out.Stages {
		got = append(got, fmt.Sprintf("%s:%d", s.Kind, len(s.Sets[0].Rows)))

		for _, d := range s.Dropped {
			dropped = append(dropped, fmt.Sprintf("%d/%d/%d %s %s", d.Stage, d.Set, d.Row, d.Reason, d.Clause))
		}
	}

	if g := strings.Join(got, " "); g != want || strings.Join(dropped, ", ") != wantDropped {
		t.Errorf("stages = %s, dropped %v; want %s, %s", g, dropped, want, wantDropped)
	}

	if (wantUnsplit == nil) != (out.Unsplit == "") ||
		(wantUnsplit != nil && !strings.Contains(out.Unsplit, wantUnsplit.Error())) {
		t.Errorf("unsplit = %q, want %v", out.Unsplit, wantUnsplit)
	}
}

func flowInput(t *testing.T, sql string) usecase.CollectSQLFlowInput {
	t.Helper()

	url, err := domain.NewDatabaseURL(domain.DialectPostgres, "postgres://db/erv_work")
	if err != nil {
		t.Fatal(err)
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "postgres", OutputDir: "out",
		SQLFlows: []domain.SQLFlowParams{{
			Name: "q", Version: "1", SQL: sql, Params: paramsFor(sql),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return usecase.CollectSQLFlowInput{
		Database: url, Dialect: domain.DialectPostgres, Flow: setting.SQLFlows()[0], Rows: domain.SampleRows{},
	}
}

func paramsFor(sql string) []domain.SQLParam {
	if strings.Contains(sql, "$1") {
		return []domain.SQLParam{domain.SQLParamText("5")}
	}

	return nil
}

// queryResult は、「|」で区切った値の行から SQLQueryResult を作る。NULL は NULL にする。列の型はどれも int4 にする。
func queryResult(t *testing.T, columns []string, rows ...string) domain.SQLQueryResult {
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

// checkLastValues は、最後の段階の行の値を空白でつないで want と比べる。nil は NULL と書く。want が空なら比べない。
func checkLastValues(t *testing.T, out usecase.SQLFlowOutput, want string) {
	t.Helper()

	if want == "" {
		return
	}

	var vals []string

	for _, r := range out.Stages[len(out.Stages)-1].Sets[0].Rows {
		for _, v := range r.Values {
			if v == nil {
				vals = append(vals, "NULL")
			} else {
				vals = append(vals, *v)
			}
		}
	}

	if got := strings.Join(vals, " "); got != want {
		t.Errorf("last stage values = %q, want %q", got, want)
	}
}

// describeResultCard は、段階に分けたときの最後の段階の結果のカードの行を「状態 値 書き換える前の値 変わった列」にする。
func describeResultCard(out usecase.SQLFlowOutput) []string {
	if out.Unsplit != "" {
		return nil
	}

	cards := out.Stages[len(out.Stages)-1].Cards
	texts := func(values []*string) []string {
		out := []string{}
		for _, v := range values {
			out = append(out, *v)
		}

		return out
	}

	var rows []string
	for _, r := range cards[len(cards)-1].Rows {
		rows = append(
			rows,
			fmt.Sprintf("%s %v %v %v", r.State, texts(r.Values), texts(r.Before), append([]int{}, r.Changed...)),
		)
	}

	return rows
}

// checkRowChangeResult は、結果のカードと行数を確かめる。wantCount が -1 なら、段階に分けなかった UPDATE で、
// 結果が書き換えた行ではないので、カードも行数も出さない。
func checkRowChangeResult(t *testing.T, out usecase.SQLFlowOutput, wantResult []string, wantCount int) {
	t.Helper()

	if got := describeResultCard(out); !slices.Equal(got, wantResult) {
		t.Errorf("result card = %q, want %q", got, wantResult)
	}

	if got := out.ResultRowCount; (got == nil) != (wantCount < 0) || got != nil && *got != wantCount {
		t.Errorf("result rows = %v, want %d", got, wantCount)
	}

	if cards := out.Stages[len(out.Stages)-1].Cards; wantCount < 0 && len(cards) != 0 {
		t.Errorf("cards of the unsplit UPDATE = %v, want none", cards)
	}
}

// commandResult は、行を返さず、affected 行を書き換えた UPDATE の結果。
func commandResult(t *testing.T, affected int64) domain.SQLQueryResult {
	t.Helper()

	res, err := domain.NewSQLCommandResult(nil, nil, affected)
	if err != nil {
		t.Fatal(err)
	}

	return res
}

// mysqlSelectAnswers は、SELECT o.id FROM orders o WHERE o.id > ? の、元の SQL・読む・条件・列を選ぶの段階の結果。
func mysqlSelectAnswers(t *testing.T) []answer {
	t.Helper()

	idRow := queryResult(t, []string{"id"}, "6")
	partRow := queryResult(t, []string{"id", "erv:end"}, "6|NULL")

	return []answer{{res: idRow}, {res: partRow}, {res: partRow}, {res: idRow}}
}

// mysqlFlowInput は、MySQL の DB に sql を流す入力。sql に ? があれば、値 5 を渡す。
func mysqlFlowInput(t *testing.T, sql string) usecase.CollectSQLFlowInput {
	t.Helper()

	url, err := domain.NewDatabaseURL(domain.DialectMySQL, "mysql://db/erv_work")
	if err != nil {
		t.Fatal(err)
	}

	var params []domain.SQLParam
	if strings.Contains(sql, "?") {
		params = []domain.SQLParam{domain.SQLParamText("5")}
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: "mysql", OutputDir: "out",
		SQLFlows: []domain.SQLFlowParams{{Name: "q", Version: "1", SQL: sql, Params: params}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return usecase.CollectSQLFlowInput{
		Database: url, Dialect: domain.DialectMySQL, Flow: setting.SQLFlows()[0], Rows: domain.SampleRows{},
	}
}
