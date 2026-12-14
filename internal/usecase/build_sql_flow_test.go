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
			withQueries:  true,
			wantFlowDB:   []string{"SQL 1", "SQL 2"},
			wantRowsURLs: []string{"postgres://127.0.0.1:5432/work2"},
			want:         "q 2 [7] whole 1-2 result [1 2] unsplit=true",
		},
		{
			name:    "SQL の動きを流す実装の無い DB の種類では、段階に分けなかった理由だけを出す",
			dialect: "mysql",
			want:    "q 2 [7]  unsplit=true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db, rows, flows := buildSQLFlows(t, tt.dialect, tt.withQueries)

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

// buildSQLFlows は、版 1〜3 のマイグレーションと、版 2 の SQL の動き 1 つで erv build を流し、書き出した SQL の動きを返す。
// withQueries なら、PostgreSQL に SQL の動きを流す実装（仮の行を記録し、元の SQL に 2 行を返す）を渡す。
func buildSQLFlows(t *testing.T, dialect string, withQueries bool) (*fakeDB, *fakeRowsWriter, []usecase.SQLFlowOutput) {
	t.Helper()

	sql := "SELECT 1 WHERE $1 IS NOT NULL\nUNION SELECT 2"
	if dialect == "mysql" {
		sql = "SELECT 1 WHERE ? IS NOT NULL"
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir: "/repo", MigrationsDir: "db", MigrationsFormat: "flyway", Dialect: dialect,
		OutputDir: "erv-site",
		SQLFlows: []domain.SQLFlowParams{{
			Name: "q", Version: "2", SQL: sql, Params: []domain.SQLParam{domain.SQLParamText("7")},
		}},
	})
	if err != nil {
		t.Fatalf("NewBuildSetting: %v", err)
	}

	db, rows := newFakeDB(), &fakeRowsWriter{}
	dbs := dialects(&fakeProvider{}, db)

	if withQueries {
		d := dbs[domain.DialectPostgres]
		d.SampleRows = rows
		d.Queries = &fakeQueryRunner{answers: []answer{{res: queryResult(t, []string{"n"}, "1", "2")}}}
		dbs[domain.DialectPostgres] = d
	}

	writer := &flowWriter{}
	u := usecase.NewBuildUsecase(
		&fakeReader{setting: setting},
		usecase.MigrationReaders{Flyway: &fakeMigrationReader{migrations: newMigrations(t, "1", "2", "3")}},
		usecase.Databases{Docker: &fakeProvider{url: dockerURL(t)}, Dialects: dbs},
		writer,
		db.now,
	)

	if _, err := u.Build(t.Context(), usecase.BuildInput{ConfigPath: "erv.yaml"}); err != nil {
		t.Fatalf("err = %v", err)
	}

	return db, rows, writer.flows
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
