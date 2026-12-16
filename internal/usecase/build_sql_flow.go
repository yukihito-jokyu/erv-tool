package usecase

import (
	"context"
	"fmt"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// collectSQLFlows は、設定の SQL の動きごとに、その版までマイグレーションを流した作業用の DB を server の上に作り、
// 仮の行を入れて段階ごとの行を集める。仮の行を入れるので、SQL の動きごとに別の DB にする。
// DB の種類に SQL の動きを流す実装が無ければ、段階に分けなかった理由だけを付けて返す。
func (u *BuildUsecase) collectSQLFlows(
	ctx context.Context, setting domain.BuildSetting, dbs DialectDatabases, server domain.DatabaseURL,
	migrations domain.Migrations,
) ([]SQLFlowOutput, error) {
	flows := setting.SQLFlows()
	out := make([]SQLFlowOutput, 0, len(flows))

	for _, flow := range flows {
		version := flowVersion(migrations, flow.Version())

		if dbs.SampleRows == nil || dbs.Queries == nil {
			o := flowOutput(flow, setting.Dialect())
			o.Version = version
			o.Unsplit = fmt.Errorf("%w: dialect %s", domain.ErrSQLStageUnsupported, setting.Dialect()).Error()
			out = append(out, o)

			continue
		}

		var o SQLFlowOutput

		req := DatabaseRequest{Dialect: setting.Dialect(), URL: server}

		err := withDatabase(ctx, dbs.Server, req, func(db Database) error {
			for _, m := range flowMigrations(setting.MigrationsFormat(), migrations, flow.Version()) {
				if _, err := u.run(ctx, dbs.Runner, db.URL, m); err != nil {
					return fmt.Errorf("sql flow %q: version %s: %w", flow.Name(), m.Version(), err)
				}
			}

			var err error

			o, err = collectSQLFlow(ctx, dbs.SampleRows, dbs.Queries, CollectSQLFlowInput{
				Database: db.URL, Dialect: setting.Dialect(), Flow: flow, Rows: flow.Rows(),
			})

			return err
		})
		if err != nil {
			return nil, err
		}

		o.Version = version
		out = append(out, o)
	}

	return out, nil
}

// flowVersion は、版 version と同じ版のマイグレーションの版を、マイグレーションの書き方で返す。
// 設定の版は、書き方が違っても同じ版を指せる（1 と 000001、1.0.25.0 と 1.0.25）。画面では ER 図と同じ書き方で出し、
// その版の ER 図を引けるようにする。
func flowVersion(migrations domain.Migrations, version domain.MigrationVersion) string {
	for _, m := range migrations.All() {
		if m.Version().Compare(version) == 0 {
			return m.Version().String()
		}
	}

	return version.String()
}

// flowMigrations は、版 version のテーブルの形を作るのに流すマイグレーションを返す。
// 前の版に重ねる形式は version までの全部を、宣言型は version のものだけを返す。
func flowMigrations(
	format domain.MigrationFormat, migrations domain.Migrations, version domain.MigrationVersion,
) []domain.Migration {
	var out []domain.Migration

	for _, m := range migrations.All() {
		switch c := m.Version().Compare(version); {
		case c == 0:
			return append(out, m)
		case c < 0 && format.Cumulative():
			out = append(out, m)
		}
	}

	return out
}
