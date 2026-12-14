// Command erv は、マイグレーションから版ごとの ER 図などを静的な HTML に書き出す。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/adapter/cli"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/docker"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/gitschema"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/migrationfs"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/mysql"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/postgres"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/settingfile"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/sitefs"
	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/infra/config"
	"github.com/yukihito-jokyu/erv-tool/internal/infra/process"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// version は erv の版。go build -ldflags "-X main.version=v1.2.3" で入れる。
var version string

func main() {
	os.Exit(run())
}

func run() int {
	// SIGINT・SIGTERM を受けたら ctx を切る。usecase は切れない ctx で使い捨ての DB を消してから返る。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	v := resolveVersion(version)
	logger.DebugContext(ctx, "erv start", "version", v)

	owner, err := currentOwner()
	if err != nil {
		logger.ErrorContext(ctx, "erv cannot identify this process", "error", err)

		return 1
	}

	build := usecase.NewBuildUsecase(
		settingfile.NewReader(),
		usecase.MigrationReaders{
			Flyway:        migrationfs.NewFlywayReader(),
			GolangMigrate: migrationfs.NewGolangMigrateReader(),
			Goose:         migrationfs.NewGooseReader(),
			Liquibase:     migrationfs.NewLiquibaseReader(),
			Prisma:        migrationfs.NewPrismaReader(),
			Declarative:   gitschema.NewReader("git", config.Environ()),
		},
		usecase.Databases{
			Docker: docker.NewProvider("docker", config.Environ(), owner, process.Alive),
			Dialects: map[domain.Dialect]usecase.DialectDatabases{
				domain.DialectPostgres: {
					Server:     postgres.NewWorkDatabaseProvider(),
					Runner:     postgres.NewMigrationRunner(),
					Schemas:    postgres.NewCatalogReader(),
					SampleRows: postgres.NewSampleRowsWriter(),
					Queries:    postgres.NewSQLQueryRunner(),
				},
				domain.DialectMySQL: {
					Server:     mysql.NewWorkDatabaseProvider(),
					Runner:     mysql.NewMigrationRunner(),
					Schemas:    mysql.NewCatalogReader(),
					SampleRows: mysql.NewSampleRowsWriter(),
					Queries:    mysql.NewSQLQueryRunner(),
				},
			},
		},
		sitefs.NewWriter(),
		time.Now,
	)
	code := cli.New(v, build, os.Stdout, os.Stderr).Run(ctx, os.Args[1:])

	logger.DebugContext(ctx, "erv end", "exit_code", code)

	return code
}

// currentOwner は、使い捨ての DB に付ける持ち主（この PID 名前空間とプロセス）を返す。
func currentOwner() (domain.DatabaseOwner, error) {
	owner, err := domain.NewDatabaseOwner(process.PIDNamespace(), os.Getpid())
	if err != nil {
		return domain.DatabaseOwner{}, fmt.Errorf("owner: %w", err)
	}

	return owner, nil
}

func resolveVersion(ldflagsVersion string) string {
	var buildInfoVersion string
	if info, ok := debug.ReadBuildInfo(); ok {
		buildInfoVersion = info.Main.Version
	}

	return chooseVersion(ldflagsVersion, buildInfoVersion)
}

func chooseVersion(ldflagsVersion, buildInfoVersion string) string {
	if ldflagsVersion != "" {
		return ldflagsVersion
	}

	if buildInfoVersion != "" && buildInfoVersion != "(devel)" {
		return buildInfoVersion
	}

	return "devel"
}
