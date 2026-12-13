package migrationfs

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// ErrPrismaFolderName は、Prisma の版のフォルダの名前に、erv が Prisma と同じ順に並べられない文字があることを表す。
var ErrPrismaFolderName = errors.New(
	"migration: Prisma migration folder name must consist of ASCII letters, digits, _ and -",
)

// ErrPrismaProvider は、migration_lock.toml の provider が、設定の database.dialect に合わないことを表す。
var ErrPrismaProvider = errors.New("migration: provider in migration_lock.toml does not match database.dialect")

// prismaProviders は、erv の DB の種類ごとの、Prisma の provider（schema engine の connector_type）。
var prismaProviders = map[domain.Dialect]string{
	domain.DialectPostgres: "postgresql",
	domain.DialectMySQL:    "mysql",
}

// prismaGeneratedLines は、Prisma が migration.sql に書く行。手順の見出し（schema engine の SqlMigrationStep::description。
// AlterIndex は Prisma 2.x だけが書いた見出し）、PostgreSQL で enum に値を 2 つ以上足すときの注意書き
// （PostgreSQL の renderer.rs の render_postgres_alter_enum）と、空のマイグレーションの行。
var prismaGeneratedLines = map[string]bool{
	"-- AddForeignKey":               true,
	"-- AlterEnum":                   true,
	"-- AlterIndex":                  true,
	"-- AlterPrimaryKey":             true,
	"-- AlterSequence":               true,
	"-- AlterTable":                  true,
	"-- CreateEnum":                  true,
	"-- CreateIndex":                 true,
	"-- CreateSchema":                true,
	"-- CreateTable":                 true,
	"-- DropEnum":                    true,
	"-- DropForeignKey":              true,
	"-- DropIndex":                   true,
	"-- DropTable":                   true,
	"-- DropUserDefinedType":         true,
	"-- DropView":                    true,
	"-- RedefineIndex":               true,
	"-- RedefineTables":              true,
	"-- RenameForeignKey":            true,
	"-- RenameIndex":                 true,
	"-- CreateExtension":             true,
	"-- AlterExtension":              true,
	"-- DropExtension":               true,
	"-- This is an empty migration.": true,
	"-- This migration adds more than one value to an enum.":           true,
	"-- With PostgreSQL versions 11 and earlier, this is not possible": true,
	"-- in a single migration. This can be worked around by creating":  true,
	"-- multiple migrations, each migration adding only one value to":  true,
	"-- the enum.": true,
}

// NewPrismaReader は、Prisma 形式のマイグレーションのフォルダ（prisma/migrations）を読む Reader を作る。
// Read は dir の直下のフォルダを1つの版とし、中の migration.sql を読む。
//   - 版は、フォルダの名前を Prisma と同じ順（JavaScript の localeCompare）に並べ、1 から振った数。名前はフォルダの名前。
//     順は ICU の既定の照合順（en・ja など）。英字の順を変える言語（da・cs など）で Prisma を動かすときとは違うことがある
//   - フォルダの名前は ASCII の英字・数字・_・- だけにする。ほかの文字は、Prisma の順を決められないので誤りにする
//   - migration.sql の無いフォルダは誤りにする。dir の直下のファイルと、版のフォルダの中のほかのものは読まない
//   - dir の直下の migration_lock.toml の provider が Read の dialect に合わなければ、誤りにする。ファイルが無ければ確かめない
//   - 説明は、Prisma が書く手順の見出し（-- CreateTable など）を除いた、先頭のコメント。流す文はファイル全体を 1 つ
func NewPrismaReader() *Reader {
	return &Reader{format: format{
		candidate:  func(string) bool { return true },
		parseName:  parsePrismaName,
		versions:   oneVersion(withoutPrismaGeneratedLines, wholeFileStatement),
		ordinal:    comparePrismaPaths,
		versionDir: "migration.sql",
		lock:       &lockFile{name: "migration_lock.toml", check: checkPrismaProvider},
	}}
}

func parsePrismaName(name string) (fileName, bool, error) {
	if strings.ContainsFunc(name, func(r rune) bool { return prismaPrimary(r) < 0 }) {
		return fileName{}, false, ErrPrismaFolderName
	}

	return fileName{name: name}, true, nil
}

func comparePrismaPaths(a, b string) int {
	return comparePrismaNames(filepath.Base(filepath.Dir(a)), filepath.Base(filepath.Dir(b)))
}

// comparePrismaNames は、ASCII の英字・数字・_・- だけの名前を、Prisma の listMigrations と同じ順で比べる。
// Prisma は localeCompare で並べる。ICU の既定の照合順では、これらの文字は _ < - < 数字 < 英字 で、英字の大文字と小文字は、
// 名前の全体をこの順で比べて同じときにだけ、前から小文字を先にする。
func comparePrismaNames(a, b string) int {
	for i := range min(len(a), len(b)) {
		if c := cmp.Compare(prismaPrimary(rune(a[i])), prismaPrimary(rune(b[i]))); c != 0 {
			return c
		}
	}

	if c := cmp.Compare(len(a), len(b)); c != 0 {
		return c
	}

	return -strings.Compare(a, b)
}

// prismaOrder は、ICU の既定の照合順に並べた、ASCII の英字（小文字）・数字・_・-。
const prismaOrder = "_-0123456789abcdefghijklmnopqrstuvwxyz"

// prismaPrimary は、ICU の既定の照合順の、大文字と小文字を区別しない重み。ASCII の英字・数字・_・- でなければ -1 を返す。
func prismaPrimary(r rune) int {
	if r >= utf8.RuneSelf {
		return -1
	}

	return strings.IndexRune(prismaOrder, unicode.ToLower(r))
}

// prismaWarnings は、Prisma が migration.sql の先頭に書く注意のブロックの書き出し（「/*」の次の行）。
// 消える列やテーブルの注意を「/*」「  Warnings:」…「*/」のブロックで書く。説明にしないよう、このブロックを除く。
const prismaWarnings = "Warnings:"

func withoutPrismaGeneratedLines(sql string) string {
	var (
		b        strings.Builder
		pending  string
		warnings bool
	)

	for line := range strings.Lines(sql) {
		trimmed := strings.TrimSpace(line)

		switch {
		case warnings:
			warnings = !strings.Contains(trimmed, "*/")
		case pending != "":
			if trimmed == prismaWarnings {
				warnings = true
			} else {
				b.WriteString(pending)
				b.WriteString(line)
			}

			pending = ""

		case trimmed == "/*":
			pending = line
		case !prismaGeneratedLines[trimmed]:
			b.WriteString(line)
		}
	}

	b.WriteString(pending)

	return b.String()
}

// checkPrismaProvider は、migration_lock.toml の provider が dialect に合うかを確かめる。
// provider の読み方は Prisma の read_provider_from_lock_file と同じで、provider で始まる最初の行から、
// 先頭の「provider = 」と、前後の「"」を除く。
func checkPrismaProvider(content string, dialect domain.Dialect) error {
	want := prismaProviders[dialect]

	for line := range strings.Lines(content) {
		if l, ok := strings.CutSuffix(line, "\n"); ok {
			line = strings.TrimSuffix(l, "\r")
		}

		if !strings.HasPrefix(line, "provider") {
			continue
		}

		for strings.HasPrefix(line, "provider = ") {
			line = strings.TrimPrefix(line, "provider = ")
		}

		got := strings.Trim(line, `"`)
		if got == want {
			return nil
		}

		return fmt.Errorf("%w: provider is %q; database.dialect %s needs %q", ErrPrismaProvider, got, dialect, want)
	}

	return fmt.Errorf("%w: no line starts with provider", ErrPrismaProvider)
}
