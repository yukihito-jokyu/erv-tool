// Command erv は、マイグレーションから版ごとの ER 図などを静的な HTML に書き出す。
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/yukihito-jokyu/erv-tool/internal/adapter/cli"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/gitschema"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/migrationfs"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/settingfile"
	"github.com/yukihito-jokyu/erv-tool/internal/adapter/sitefs"
	"github.com/yukihito-jokyu/erv-tool/internal/infra/config"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// version は erv の版。go build -ldflags "-X main.version=v1.2.3" で入れる。
var version string

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	v := resolveVersion(version)
	logger.DebugContext(ctx, "erv start", "version", v)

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
		sitefs.NewWriter(),
	)
	code := cli.New(v, build, os.Stdout, os.Stderr).Run(ctx, os.Args[1:])

	logger.DebugContext(ctx, "erv end", "exit_code", code)

	return code
}

func resolveVersion(ldflagsVersion string) string {
	if ldflagsVersion != "" {
		return ldflagsVersion
	}

	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}

	return "devel"
}
