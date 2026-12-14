package usecase_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// flowWriter は、書き出すサイトの SQL の動きを記録する。
type flowWriter struct {
	flows []usecase.SQLFlowOutput
}

func (f *flowWriter) Write(_ context.Context, site usecase.Site) error {
	f.flows = site.SQLFlows

	return nil
}

func TestBuildUsecaseBuildSQLFlows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect string
		// version は、設定に書く SQL の動きの版。マイグレーションの版は 1・2・3。
		version string
		// withQueries は、DB の種類に SQL の動きを流す実装を渡すか。
		withQueries bool
		// wantFlowDB は、SQL の動きの DB に流した文。wantRowsURLs は仮の行を入れた DB。
		wantFlowDB   []string
		wantRowsURLs []string
		want         string
	}{
		{
			name:         "版までマイグレーションを流した別の DB に仮の行を入れ、段階を集める",
			dialect:      "postgres",
			version:      "2",
			withQueries:  true,
			wantFlowDB:   []string{"SQL 1", "SQL 2"},
			wantRowsURLs: []string{"postgres://127.0.0.1:5432/work2"},
			want:         "q 2 [7] whole 1-2 result [1 2] unsplit=true",
		},
		{
			name:    "SQL の動きを流す実装の無い DB の種類では、段階に分けなかった理由だけを出す",
			dialect: "mysql",
			version: "2",
			want:    "q 2 [7]  unsplit=true",
		},
		{
			name:         "版をマイグレーションと違う書き方で書いても、マイグレーションの版の書き方で出す",
			dialect:      "postgres",
			version:      "2.0",
			withQueries:  true,
			wantFlowDB:   []string{"SQL 1", "SQL 2"},
			wantRowsURLs: []string{"postgres://127.0.0.1:5432/work2"},
			want:         "q 2 [7] whole 1-2 result [1 2] unsplit=true",
		},
		{
			name:    "SQL の動きを流す実装の無い DB の種類でも、マイグレーションの版の書き方で出す",
			dialect: "mysql",
			version: "02",
			want:    "q 2 [7]  unsplit=true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db, rows, flows := buildSQLFlows(t, tt.dialect, tt.version, tt.withQueries)

			if tt.withQueries {
				assertCalls(t, "flow db", db.executed["postgres://127.0.0.1:5432/work2"], tt.wantFlowDB)
			}

			assertCalls(t, "rows urls", rows.urls, tt.wantRowsURLs)

			if len(flows) != 1 {
				t.Fatalf("flows = %d, want 1", len(flows))
			}

			if got := describeFlow(flows[0]); got != tt.want {
				t.Errorf("flow = %q, want %q", got, tt.want)
			}
		})
	}
}

// panicQueries は、SQL の動きを流そうとすると panic する。
type panicQueries struct{}

func (panicQueries) Connect(context.Context, domain.DatabaseURL) (usecase.SQLQuerySession, error) {
	panic("sql flow")
}

func TestBuildUsecaseBuildSQLFlowsReleasesOnPanic(t *testing.T) {
	t.Parallel()

	b := newFlowBuild(t, "postgres", "2", panicQueries{})

	func() {
		defer func() {
			if r := recover(); r != "sql flow" {
				t.Errorf("recover() = %v, want the panic of the SQL flow", r)
			}
		}()

		if _, err := b.usecase.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"}); err != nil {
			t.Errorf("err = %v, want the panic of the SQL flow", err)
		}
	}()

	assertCount(t, "released work databases", b.server.released, len(b.server.gotCalls))
	assertCount(t, "released docker servers", b.docker.released, len(b.docker.gotCalls))
}

// buildSQLFlows は、版 1〜3 のマイグレーションと、版 version の SQL の動き 1 つで erv build を流し、書き出した SQL の動きを返す。
// withQueries なら、PostgreSQL に SQL の動きを流す実装（仮の行を記録し、元の SQL に 2 行を返す）を渡す。
func buildSQLFlows(
	t *testing.T, dialect, version string, withQueries bool,
) (*fakeDB, *fakeRowsWriter, []usecase.SQLFlowOutput) {
	t.Helper()

	var queries usecase.SQLQueryRunner
	if withQueries {
		queries = &fakeQueryRunner{answers: []answer{{res: queryResult(t, []string{"n"}, "1", "2")}}}
	}

	b := newFlowBuild(t, dialect, version, queries)

	if _, err := b.usecase.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"}); err != nil {
		t.Fatalf("err = %v", err)
	}

	return b.db, b.rows, b.writer.flows
}

// flowBuild は、SQL の動きのある erv build と、その偽物の部品。
type flowBuild struct {
	usecase *usecase.BuildUsecase
	db      *fakeDB
	rows    *fakeRowsWriter
	writer  *flowWriter
	// docker は Docker で立てるサーバー、server はその上の作業用の DB を用意する。
	docker, server *fakeProvider
}

// newFlowBuild は、版 1〜3 のマイグレーションと、版 version の SQL の動き 1 つの erv build を作る。
// queries があれば、PostgreSQL に SQL の動きを流す実装として、仮の行を記録するものと一緒に渡す。
func newFlowBuild(t *testing.T, dialect, version string, queries usecase.SQLQueryRunner) flowBuild {
	t.Helper()

	sql := "SELECT 1 WHERE $1 IS NOT NULL\nUNION SELECT 2"
	if dialect == "mysql" {
		sql = "SELECT 1 WHERE ? IS NOT NULL"
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: dialect,
		OutputDir: "erv-site",
		SQLFlows: []domain.SQLFlowParams{{
			Name: "q", Version: version, SQL: sql, Params: []domain.SQLParam{domain.SQLParamText("7")},
		}},
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	b := flowBuild{
		db: newFakeDB(), rows: &fakeRowsWriter{}, writer: &flowWriter{},
		docker: &fakeProvider{url: dockerURL(t)}, server: &fakeProvider{},
	}
	dbs := dialects(b.server, b.db)

	if queries != nil {
		d := dbs[domain.DialectPostgres]
		d.SampleRows = b.rows
		d.Queries = queries
		dbs[domain.DialectPostgres] = d
	}

	b.usecase = usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1", "2", "3")}},
		usecase.Databases{Docker: b.docker, Dialects: dbs},
		b.writer,
		b.db.now,
	)

	return b
}

// describeFlow は「名前 版 [パラメータ] 段階の種類 行 カードの種類 [最初の列の値] unsplit=<理由があるか>」を返す。
func describeFlow(f usecase.SQLFlowOutput) string {
	params := make([]string, 0, len(f.Params))
	for _, p := range f.Params {
		params = append(params, *p)
	}

	var stages strings.Builder

	for _, s := range f.Stages {
		fmt.Fprintf(&stages, "%s %d-%d", s.Kind, s.FirstLine, s.LastLine)

		for _, c := range s.Cards {
			var firsts []string
			for _, r := range c.Rows {
				firsts = append(firsts, *r.Values[0])
			}

			fmt.Fprintf(&stages, " %s %v", c.Kind, firsts)
		}
	}

	return fmt.Sprintf("%s %s %v %s unsplit=%v", f.Name, f.Version, params, stages.String(), f.Unsplit != "")
}
