// Package cli は erv の命令の入口。引数を読み、usecase を呼び、結果を書く。
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// 終了コード。
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// defaultConfigPath は --config を省いたときの設定ファイル。作業フォルダからの相対パス。
const defaultConfigPath = "erv.yaml"

const usage = `usage:
  erv build [--config <path>]   build the site from the setting file (default: erv.yaml)
  erv --version                 print the version
`

// Builder は erv build を行う。
type Builder interface {
	Build(ctx context.Context, in usecase.BuildInput) (usecase.BuildOutput, error)
}

// diagnosticLiner は、誤りを1行ずつ返せるエラー。設定ファイルの誤りがこれを満たす。
type diagnosticLiner interface {
	DiagnosticLines() []string
}

// CLI は erv の命令を動かす。
type CLI struct {
	version string
	builder Builder
	stdout  io.Writer
	stderr  io.Writer
}

// New は CLI を作る。
func New(version string, builder Builder, stdout, stderr io.Writer) *CLI {
	return &CLI{version: version, builder: builder, stdout: stdout, stderr: stderr}
}

// Run は args（命令の名前を除いた引数）を読んで動かし、終了コードを返す。
func (c *CLI) Run(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("erv", flag.ContinueOnError)
	fs.SetOutput(c.stderr)

	fs.Usage = func() { c.printf(c.stderr, "%s", usage) }
	showVersion := fs.Bool("version", false, "print the version")

	if err := fs.Parse(args); err != nil {
		return parseExitCode(err)
	}

	if *showVersion {
		c.printf(c.stdout, "erv %s\n", c.version)

		return ExitOK
	}

	if fs.NArg() == 0 {
		fs.Usage()

		return ExitUsage
	}

	switch fs.Arg(0) {
	case "build":
		return c.runBuild(ctx, fs.Args()[1:])
	default:
		c.printf(c.stderr, "erv: unknown command %q\n", fs.Arg(0))
		fs.Usage()

		return ExitUsage
	}
}

func (c *CLI) runBuild(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("erv build", flag.ContinueOnError)
	fs.SetOutput(c.stderr)

	fs.Usage = func() { c.printf(c.stderr, "%s", usage) }
	configPath := fs.String("config", defaultConfigPath, "path to the setting file")

	if err := fs.Parse(args); err != nil {
		return parseExitCode(err)
	}

	if fs.NArg() > 0 {
		c.printf(c.stderr, "erv build: unexpected argument %q\n", fs.Arg(0))
		fs.Usage()

		return ExitUsage
	}

	out, err := c.builder.Build(ctx, usecase.BuildInput{ConfigPath: *configPath})
	if err != nil {
		c.printError(err)

		return ExitError
	}

	c.printf(c.stdout, "erv build: wrote %s\n", out.OutputPath)

	return ExitOK
}

// printError は誤りを書く。設定ファイルの誤りは、エディタが場所に飛べるように1行ずつそのまま書く。
func (c *CLI) printError(err error) {
	var dl diagnosticLiner
	if errors.As(err, &dl) {
		for _, line := range dl.DiagnosticLines() {
			c.printf(c.stderr, "%s\n", line)
		}

		return
	}

	c.printf(c.stderr, "erv build: %v\n", err)
}

// printf は w に書く。端末への書き込みの失敗は、知らせる先が無いので捨てる。
func (*CLI) printf(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func parseExitCode(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}

	return ExitUsage
}
