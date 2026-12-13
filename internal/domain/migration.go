package domain

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MigrationVersion はマイグレーションの版。数を「.」か「_」で区切ったもの（1.0.15・1_0_15 など）。
// Flyway と同じく、各部分を数として比べ、末尾の 0 の部分は無いものとして扱う（1 と 1.0 は同じ版）。
type MigrationVersion struct {
	text  string
	parts []uint64
}

// ParseMigrationVersion は text を版として読む。
// 各部分は 0 から uint64 の最大値（18446744073709551615）まで。日時の 14 桁の版も入る。
func ParseMigrationVersion(text string) (MigrationVersion, error) {
	if text == "" {
		return MigrationVersion{}, ErrMigrationVersionInvalid
	}

	normalized := strings.ReplaceAll(text, "_", ".")
	fields := strings.Split(normalized, ".")
	parts := make([]uint64, 0, len(fields))

	for _, f := range fields {
		if f == "" || strings.ContainsFunc(f, isNotDigit) {
			return MigrationVersion{}, ErrMigrationVersionInvalid
		}

		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return MigrationVersion{}, ErrMigrationVersionTooLarge
		}

		parts = append(parts, n)
	}

	for len(parts) > 1 && parts[len(parts)-1] == 0 {
		parts = parts[:len(parts)-1]
	}

	return MigrationVersion{text: normalized, parts: parts}, nil
}

// String は版を「.」で区切って返す。書かれたとおりの桁で返す（1_0_15 なら 1.0.15）。
func (v MigrationVersion) String() string {
	return v.text
}

// Compare は v が o より前なら負、後なら正、同じ版なら 0 を返す。
func (v MigrationVersion) Compare(o MigrationVersion) int {
	return slices.Compare(v.parts, o.parts)
}

// MigrationParams は NewMigration に渡す値。
type MigrationParams struct {
	File        string
	Version     string
	Name        string
	Description string
	Statements  []string
	// StatementLines は、Statements の文ごとの、ファイルの中で文が始まる行。無ければ、どの文も 1 行目から始まるとする。
	StatementLines []int
	// InTransaction は、流すときに、文の全部を 1 つのトランザクションで囲むこと。
	InTransaction bool
}

// maxStatementLine は、文が始まる行の上限。PostgreSQL が返す誤りの場所（int32）と同じ。
const maxStatementLine = math.MaxInt32

// Migration は1つの版のマイグレーション。
type Migration struct {
	file          string
	version       MigrationVersion
	name          string
	description   string
	statements    []string
	lines         []int
	inTransaction bool
}

// NewMigration は値を検証して Migration を作る。
// File が空なら ErrMigrationFileRequired を返す。版の誤りは、ファイルを付けた *MigrationFileError で返す。
func NewMigration(p MigrationParams) (Migration, error) {
	if p.File == "" {
		return Migration{}, ErrMigrationFileRequired
	}

	v, err := ParseMigrationVersion(p.Version)
	if err != nil {
		return Migration{}, &MigrationFileError{Files: []string{p.File}, Err: err}
	}

	lines := slices.Clone(p.StatementLines)
	if lines == nil {
		lines = slices.Repeat([]int{1}, len(p.Statements))
	}

	if len(lines) != len(p.Statements) ||
		slices.ContainsFunc(lines, func(n int) bool { return n < 1 || n > maxStatementLine }) {
		return Migration{}, &MigrationFileError{Files: []string{p.File}, Err: ErrMigrationStatementLine}
	}

	return Migration{
		file:          p.File,
		version:       v,
		name:          p.Name,
		description:   p.Description,
		statements:    slices.Clone(p.Statements),
		lines:         lines,
		inTransaction: p.InTransaction,
	}, nil
}

// File はマイグレーションのファイルのパスを返す。宣言型では「<短いハッシュ>:<リポジトリからのパス>, ...」（ファイルが無ければハッシュだけ）。
func (m Migration) File() string {
	return m.file
}

// Version は版を返す。Liquibase では、changeset をファイルのパスの順と中の順に並べて 1 から振った数。
// Prisma では、版のフォルダを名前の順（Prisma が流す順）に並べて 1 から振った数。
// 宣言型（declarative）では、版にするコミットを古い順に並べて 1 から振った数。
func (m Migration) Version() MigrationVersion {
	return m.version
}

// Name はファイル名の版の後ろにある名前を返す（V1__create_users.sql なら create_users）。V1.sql・V1__.sql なら空。
// Liquibase では changeset の <作者>:<id>。Prisma では版のフォルダの名前（20240101000000_init など）。
// 宣言型ではコミットの短いハッシュ。
func (m Migration) Name() string {
	return m.name
}

// Description は版の説明（SQL の先頭のコメント）を返す。無ければ空。
// 宣言型では、コミットのメッセージの 1 行目（題が「Merge pull request 」で始まり本文のあるマージコミットでは、本文の 1 行目）。
func (m Migration) Description() string {
	return m.description
}

// Statements は、この版を当てるときに流す SQL を、流す順に返す。1つずつ DB に送る。
// 1つに複数の文が入っていてもよい。golang-migrate・Prisma は、中身に依らずファイルの全体を1つにする（空のファイルなら空文字列が1つ）。
// Flyway は、流す先が PostgreSQL なら SplitPostgresSQL で文に分け、ほかの DB ではファイルの全体を1つにする。
// goose は Up の文を1つずつにし、Up に文が無ければ空。Liquibase は rollback を除いた changeset の SQL を、Liquibase と同じ規則で分ける。
// 宣言型は、そのコミットのスキーマのファイルの中身を、ファイルごとに1つずつ（ファイルが無ければ空）。
// 全部で、前の版に足すのでなく、新しい DB に流すスキーマの全体になる。
func (m Migration) Statements() []string {
	return slices.Clone(m.statements)
}

// StatementLines は、Statements の文ごとの、ファイルの中で文が始まる行（1 から）を返す。
// 誤りの場所が文の何行目かを、ファイルの何行目かに直すのに使う。
func (m Migration) StatementLines() []int {
	return slices.Clone(m.lines)
}

// InTransaction は、流すときに、文の全部を 1 つのトランザクションで囲むかを返す。
// Flyway の版を PostgreSQL に流すときだけ囲む。ただし、版が自分でトランザクションを開け閉めする
// （ControlsTransaction の文がある）なら囲まない。ほかの形式は囲まない。
func (m Migration) InTransaction() bool {
	return m.inTransaction
}

// Migrations は版の順に並んだマイグレーション。同じ版は2つ無い。
type Migrations struct {
	items []Migration
}

// NewMigrations は ms を版の順に並べる。
// NewMigration で作っていない Migration（ゼロ値）があれば ErrMigrationFileRequired を返す。
// 同じ版が2つ以上あれば、版ごとに *MigrationFileError を作り、*InvalidMigrationsError でまとめて返す。
func NewMigrations(ms []Migration) (Migrations, error) {
	if slices.ContainsFunc(ms, func(m Migration) bool { return m.file == "" }) {
		return Migrations{}, ErrMigrationFileRequired
	}

	items := slices.Clone(ms)
	slices.SortStableFunc(items, func(a, b Migration) int {
		return cmp.Or(a.version.Compare(b.version), cmp.Compare(a.file, b.file))
	})

	var errs []*MigrationFileError

	for start := 0; start < len(items); {
		end := start + 1
		for end < len(items) && items[end].version.Compare(items[start].version) == 0 {
			end++
		}

		if end-start > 1 {
			files := make([]string, 0, end-start)
			for _, m := range items[start:end] {
				files = append(files, m.file)
			}

			errs = append(errs, &MigrationFileError{Files: files, Err: ErrMigrationVersionDuplicate})
		}

		start = end
	}

	if len(errs) > 0 {
		return Migrations{}, &InvalidMigrationsError{Errors: errs}
	}

	return Migrations{items: items}, nil
}

// All は版の順に並んだマイグレーションを返す。
func (m Migrations) All() []Migration {
	return slices.Clone(m.items)
}

// Len は版の数を返す。
func (m Migrations) Len() int {
	return len(m.items)
}

// MigrationDescriptionFromSQL は SQL の先頭のコメントから版の説明を取る。
// 先頭の空行を飛ばし、続けて並ぶコメントを説明とする。空行か、コメントでない行で終わる。改行は \n・\r\n・\r のどれでもよい。
// コメントは次の 3 つ。PostgreSQL と MySQL の両方の書き方を、DB の種類に依らずに読む（# の行で始まる PostgreSQL の SQL は流せない）。
//   - 「--」で始まる行
//   - 「#」で始まる行（MySQL）
//   - 「/*」から「*/」までのブロック。中の空行では切れない。各行の先頭の「*」を除く。入れ子は見ず、最初の「*/」で閉じる。
//     「*/」の後ろに文があれば、そこで終わる。MySQL の実行されるコメント（/*!）とヒント（/*+）は文として扱う
//
// 各行は印と前後の空白を除き、中身の無い行と、罫線の記号の3文字以上の繰り返しだけの行（===== など）を捨てて、
// 改行（\n）でつなぐ。行のつなぎ方は表示する側が決める。コメントが無ければ空を返す。
// SQL が UTF-8 でなければ ErrMigrationSQLNotUTF8 を返す。
func MigrationDescriptionFromSQL(sql string) (string, error) {
	if !utf8.ValidString(sql) {
		return "", ErrMigrationSQLNotUTF8
	}

	sql = strings.TrimPrefix(sql, "\uFEFF")
	sql = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(sql)

	var d descriptionReader

	for line := range strings.Lines(sql) {
		if !d.read(strings.TrimSpace(line)) {
			break
		}
	}

	return strings.Join(d.lines, "\n"), nil
}

// descriptionReader は、SQL の先頭のコメントを 1 行ずつ読み、説明の行を集める。
type descriptionReader struct {
	lines []string
	// started は、コメントを読み始めたこと。inBlock は、閉じていない「/*」の中にいること。
	started, inBlock bool
}

// read は、前後の空白を除いた行 trimmed を読み、続けて読むなら真を返す。
func (d *descriptionReader) read(trimmed string) bool {
	if d.inBlock {
		return d.block(trimmed)
	}

	if trimmed == "" {
		return !d.started
	}

	if text, ok := strings.CutPrefix(trimmed, "--"); ok {
		return d.keep(text)
	}

	if text, ok := strings.CutPrefix(trimmed, "#"); ok {
		return d.keep(text)
	}

	body, ok := strings.CutPrefix(trimmed, "/*")
	if !ok || strings.HasPrefix(body, "!") || strings.HasPrefix(body, "+") {
		return false
	}

	d.started, d.inBlock = true, true

	return d.block(body)
}

// block は、「/*」の中の行 text を読む。「*/」で閉じ、その後ろに文があれば偽を返す。
func (d *descriptionReader) block(text string) bool {
	body, rest, closed := strings.Cut(text, "*/")
	d.keep(strings.Trim(body, "*"))

	d.inBlock = !closed

	return !closed || strings.TrimSpace(rest) == ""
}

// keep は、コメントの中身 text が罫線や空でなければ説明の行に足し、真を返す。
func (d *descriptionReader) keep(text string) bool {
	d.started = true

	if text = strings.TrimSpace(text); text != "" && !isRule(text) {
		d.lines = append(d.lines, text)
	}

	return true
}

// ruleRunes は、罫線に使う記号。
const ruleRunes = "=-*#_~─━═―ー＝－＊＃＿～"

// minRuleLen は、罫線とみなす記号の繰り返しの最短の長さ。
const minRuleLen = 3

// isRule は、「--」を除いた text が罫線（===== や ーーー など）かを返す。
// 罫線は、ruleRunes の同じ1つの記号の3文字以上の繰り返し。「-」だけの行は「--」と合わせて3文字以上の罫線なので、短くても罫線とする。
func isRule(text string) bool {
	first, _ := utf8.DecodeRuneInString(text)
	if !strings.ContainsRune(ruleRunes, first) || strings.Trim(text, string(first)) != "" {
		return false
	}

	return first == '-' || utf8.RuneCountInString(text) >= minRuleLen
}

// MigrationFileError は、どのファイルのマイグレーションが誤りかを示すエラー。版の重なりでは重なったファイルを全部持つ。
type MigrationFileError struct {
	Files []string
	Err   error
}

// Error はファイルと誤りを返す。改行などの見えない文字を含むファイルの名前は、1行に収まるよう strconv.Quote で囲む。
func (e *MigrationFileError) Error() string {
	files := make([]string, 0, len(e.Files))
	for _, f := range e.Files {
		if strings.ContainsFunc(f, isInvisible) {
			f = strconv.Quote(f)
		}

		files = append(files, f)
	}

	return strings.Join(files, ", ") + ": " + e.Err.Error()
}

// Unwrap は誤りの種類を返す。
func (e *MigrationFileError) Unwrap() error {
	return e.Err
}

// InvalidMigrationsError は、マイグレーションの誤りを全部持つ。
type InvalidMigrationsError struct {
	Errors []*MigrationFileError
}

// Error は誤りを1行に1つずつ並べて返す。
func (e *InvalidMigrationsError) Error() string {
	return strings.Join(e.DiagnosticLines(), "\n")
}

// DiagnosticLines は誤りを1つずつ文字列にして返す。
func (e *InvalidMigrationsError) DiagnosticLines() []string {
	lines := make([]string, 0, len(e.Errors))
	for _, fe := range e.Errors {
		lines = append(lines, fe.Error())
	}

	return lines
}

// Unwrap は誤りを返す。errors.Is で ErrXxx を判定できる。
func (e *InvalidMigrationsError) Unwrap() []error {
	errs := make([]error, 0, len(e.Errors))
	for _, fe := range e.Errors {
		errs = append(errs, fe)
	}

	return errs
}

func isNotDigit(r rune) bool {
	return r < '0' || r > '9'
}
