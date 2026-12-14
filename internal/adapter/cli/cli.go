// Package cli は erv の命令の入口。引数を読み、usecase を呼び、結果を書く。
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// 終了コード。
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

const defaultConfigPath = "erv.yaml"

const usage = `usage:
  erv build [--config <path>]   build the site from the setting file (default: erv.yaml)
  erv --version                 print the version
`

// Builder は erv build を行う。
type Builder interface {
	Build(ctx context.Context, in usecase.BuildInput) (usecase.BuildOutput, error)
}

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

	fs.Usage = func() { c.printfIgnoringWriteError(c.stderr, "%s", usage) }
	showVersion := fs.Bool("version", false, "print the version")

	if err := fs.Parse(args); err != nil {
		return parseExitCode(err)
	}

	if *showVersion {
		c.printfIgnoringWriteError(c.stdout, "erv %s\n", c.version)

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
		c.printfIgnoringWriteError(c.stderr, "erv: unknown command %q\n", fs.Arg(0))
		fs.Usage()

		return ExitUsage
	}
}

func (c *CLI) runBuild(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("erv build", flag.ContinueOnError)
	fs.SetOutput(c.stderr)

	fs.Usage = func() { c.printfIgnoringWriteError(c.stderr, "%s", usage) }
	configPath := fs.String("config", defaultConfigPath, "path to the setting file")

	if err := fs.Parse(args); err != nil {
		return parseExitCode(err)
	}

	if fs.NArg() > 0 {
		c.printfIgnoringWriteError(c.stderr, "erv build: unexpected argument %q\n", fs.Arg(0))
		fs.Usage()

		return ExitUsage
	}

	out, err := c.builder.Build(ctx, usecase.BuildInput{ConfigPath: *configPath})
	if err != nil {
		c.printError(err)

		return ExitError
	}

	c.printfIgnoringWriteError(
		c.stdout, "erv build: read %d versions from %s\n", len(out.Versions), quotePath(out.MigrationsPath),
	)

	for _, v := range out.Versions {
		c.printfIgnoringWriteError(c.stdout,
			"erv build: applied %s (%s) in %v: tables %d, columns %d, constraints %d, indexes %d, triggers %d, "+
				"functions %d, extensions %d\n",
			v.Version, quotePath(v.File), v.Elapsed.Round(time.Microsecond),
			v.Tables, v.Columns, v.Constraints, v.Indexes, v.Triggers, v.Functions, v.Extensions)

		for _, ch := range v.Changes {
			c.printfIgnoringWriteError(c.stdout, "erv build:   %s\n", changeLine(ch))
		}

		c.printDataChanges(v)
		c.printRelationCounts(v.RelationCounts)
	}

	c.printfIgnoringWriteError(c.stdout, "erv build: wrote %s\n", quotePath(out.OutputPath))

	return ExitOK
}

// printDataChanges は、版の文が変えた行を、まとめ（insert・update・unknown）の行と、種類とテーブルの組ごとの行で出す。
// 行を変えていない版は何も出さない。
func (c *CLI) printDataChanges(v usecase.VersionOutput) {
	if v.DataSummary == "" {
		return
	}

	c.printfIgnoringWriteError(c.stdout, "erv build:   data summary: %s\n", v.DataSummary)

	for _, d := range v.DataChanges {
		table := "(table unknown)"
		if d.Table != "" {
			table = quoteName(d.Table)
		}

		rows := "rows unknown"
		if d.Rows > 0 {
			rows = strconv.FormatInt(d.Rows, 10) + " rows"
		}

		c.printfIgnoringWriteError(c.stdout, "erv build:   data %s: %s, %s\n", d.Kind, table, rows)
	}
}

// printRelationCounts は、版の関連の数を、すべて・確認済み・推定・除外の順に出す。関連の無い版は何も出さない。
func (c *CLI) printRelationCounts(n usecase.RelationCountsOutput) {
	if n.All == 0 {
		return
	}

	c.printfIgnoringWriteError(c.stdout, "erv build:   relations: all %d, confirmed %d, inferred %d, excluded %d\n",
		n.All, n.Confirmed, n.Inferred, n.Excluded)
}

// changeLine は、変更 1 つを「<種類> <テーブル>.<名前>: "<前>" -> "<後>"」の形にする。
// テーブルか名前が無ければ、その分を省く。前後の値は、どちらも 1 行のときだけ書く（関数の定義などは長いので省く）。
func changeLine(ch usecase.ChangeOutput) string {
	target := ch.Name
	if ch.Table != "" {
		target = ch.Table
		if ch.Name != "" {
			target += "." + ch.Name
		}
	}

	line := ch.Kind + " " + quoteName(target)

	hasValue := ch.Before != "" || ch.After != ""
	if hasValue && !strings.Contains(ch.Before+ch.After, "\n") {
		line += fmt.Sprintf(": %q -> %q", ch.Before, ch.After)
	}

	return line
}

// quotePath は引用符とバックスラッシュを逃がさない。erv-build の Action が wrote の行からパスをそのまま読むため。
func quotePath(s string) string {
	if hasHidden(s) {
		return strconv.Quote(s)
	}

	return s
}

func quoteName(s string) string {
	if hasHidden(s) || strings.ContainsAny(s, `"\`) {
		return strconv.Quote(s)
	}

	return s
}

func hasHidden(s string) bool {
	hidden := func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }

	return !utf8.ValidString(s) || strings.ContainsFunc(s, hidden)
}

var lineBreakEscaper = strings.NewReplacer(
	"\n", `\n`, "\r", `\r`, "\v", `\v`, "\f", `\f`, "\u0085", `\u0085`, "\u2028", `\u2028`, "\u2029", `\u2029`,
)

func (c *CLI) printError(err error) {
	var dl diagnosticLiner
	if errors.As(err, &dl) {
		for _, line := range dl.DiagnosticLines() {
			c.printfIgnoringWriteError(c.stderr, "%s\n", lineBreakEscaper.Replace(line))
		}

		return
	}

	c.printfIgnoringWriteError(c.stderr, "erv build: %s\n", lineBreakEscaper.Replace(err.Error()))
}

func (*CLI) printfIgnoringWriteError(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func parseExitCode(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}

	return ExitUsage
}
