package migrationfs

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// ErrGooseFileName は、.sql のファイルの名前が goose の形に合わないことを表す。
var ErrGooseFileName = errors.New("migration: file name must be <version>_<name>.sql")

// ErrGooseVersion は、goose の版が 1 から int64 の最大値までに入らないことを表す。
var ErrGooseVersion = errors.New("migration: goose version must be between 1 and 9223372036854775807")

// ErrGoMigration は、Go で書いた goose のマイグレーションがあることを表す。erv は SQL のマイグレーションだけを読む。
var ErrGoMigration = errors.New("migration: Go migrations cannot be read; erv reads only SQL migrations")

// ErrGooseSQL は、goose の SQL マイグレーションの注釈（-- +goose Up など）の誤りを表す。
var ErrGooseSQL = errors.New("migration: invalid goose SQL migration")

// gooseNamePattern は goose の SQL マイグレーションの名前。goose の NumericComponent（main c2c0d0c）と同じく、
// 最初の「_」の前を版とする。1つ目が版、2つ目が名前。
var gooseNamePattern = regexp.MustCompile(`^(\d+)_(.*)\.sql$`)

// NewGooseReader は、goose 形式のマイグレーションのフォルダを読む Reader を作る。
// Read は dir の直下の <版>_<名前>.sql を読み、版の順に並べて返す。版は最初の「_」の前の数で、名前は空でもよい。
//   - goose と同じく、中のフォルダは読まない。シンボリックリンクはたどる
//   - 版は 1 から 9223372036854775807 まで。数として同じ版（00001_a.sql と 1_b.sql）は重なりの誤りにする
//   - 形に合わない .sql のファイル（.SQL など大文字を含む拡張子も）は名前の誤りとして返す
//   - 版の付いた .go のファイル（Go で書いたマイグレーション）は、開かずに ErrGoMigration の誤りとして返す。
//     版の見分けは goose と同じで、+6_x.go も版の付いた .go とする。
//     _test.go と、版の付かない .go（helpers.go・0_x.go など）は goose と同じく読まない
//   - それ以外のファイル（README など）は読まない
//   - 流す文は Up の部分だけを goose と同じ規則で分けたもの。注釈の誤りは ErrGooseSQL の誤りとして返す
//   - 説明は、注釈の行を除いた先頭のコメント。-- +goose Down から後は見ない
func NewGooseReader() *Reader {
	return &Reader{format: format{
		candidate: isGooseCandidate,
		parseName: parseGooseName,
		versions:  oneVersion(gooseDescriptionSQL, gooseUpStatements),
	}}
}

// isGooseCandidate は、.sql と、goose が Go のマイグレーションとして数える .go を候補にする。
func isGooseCandidate(name string) bool {
	if strings.HasSuffix(name, ".go") {
		return isGooseGoMigration(name)
	}

	return strings.EqualFold(filepath.Ext(name), ".sql")
}

// isGooseGoMigration は、goose が Go のマイグレーションとして数える .go かを返す。goose の NumericComponent と同じく、
// 最初の「_」の前を strconv.ParseInt で読めて 1 以上なら版とする（+6 も 6 と読み、名前の残りは問わない）。_test.go は除く。
func isGooseGoMigration(name string) bool {
	version, _, ok := strings.Cut(name, "_")

	return ok && !strings.HasSuffix(name, "_test.go") && isGooseVersion(version)
}

func parseGooseName(name string) (fileName, bool, error) {
	if strings.HasSuffix(name, ".go") {
		return fileName{}, false, ErrGoMigration
	}

	m := gooseNamePattern.FindStringSubmatch(name)
	if len(m) != gooseNamePattern.NumSubexp()+1 {
		return fileName{}, false, ErrGooseFileName
	}

	if !isGooseVersion(m[1]) {
		return fileName{}, false, ErrGooseVersion
	}

	return fileName{version: m[1], name: m[2]}, true, nil
}

// isGooseVersion は、goose の NumericComponent と同じく、版が int64 に収まり 1 以上かを返す。
func isGooseVersion(version string) bool {
	n, err := strconv.ParseInt(version, 10, 64)

	return err == nil && n >= 1
}

// gooseDescriptionSQL は、説明を取るために、注釈の行を除き、-- +goose Down から後を捨てた SQL を返す。
// 注釈の前に書いたコメントも、-- +goose Up の後に書いたコメントも説明になる。
func gooseDescriptionSQL(sql string) string {
	var b strings.Builder

	for line := range strings.Lines(sql) {
		if isGooseAnnotation(line) {
			if a, err := gooseAnnotation(strings.TrimRight(line, "\r\n")); err == nil && a == annotationDown {
				break
			}

			continue
		}

		b.WriteString(line)
	}

	return b.String()
}

// gooseSection は、goose のファイルのどの部分を読んでいるか。
type gooseSection int

const (
	gooseStart gooseSection = iota // -- +goose Up の前
	gooseUp
	gooseDown
)

// gooseUpStatements は、goose の SQL マイグレーションの Up の文を、流す順に返す。
// goose の sqlparser.ParseSQLMigration（main c2c0d0c）を写したもの。goose は Up と Down の両方を解くので、
// Down の部分も Up と同じ規則で確かめる。Down の文は持たない。
//   - 文は、行の末尾の「;」（行の中の -- の前で最後の語が「;」で終わる）で区切る
//   - StatementBegin〜StatementEnd の間は「;」で区切らず、1つの文にする（関数の本体など）
//   - 文の前のコメントとまったく空の行は文に入れない。空白だけの行と、文の途中のコメントは文に入れる
//   - NO TRANSACTION・ENVSUB ON・ENVSUB OFF は受け付ける。erv は環境変数を展開しない
//
// 次は goose と同じく誤り：-- +goose Up の無いファイル、Up の前の SQL、Up や Down が2つ、Up の前の Down、
// StatementBegin の入れ子や閉じ忘れ、対の無い StatementEnd、「;」で終わらない文、知らない注釈、行頭に空白のある注釈。
// 文ごとに、ファイルの中で文が始まる行（文の前のコメントと空白だけの行を飛ばした、最初の行）も返す。
func gooseUpStatements(sql string, _ domain.Dialect) (fileVersion, error) {
	if !utf8.ValidString(sql) {
		return fileVersion{}, domain.ErrMigrationSQLNotUTF8
	}

	p := gooseParser{}

	for i, line := range gooseLines(sql) {
		if err := p.line(i+1, line); err != nil {
			return fileVersion{}, fmt.Errorf("%w: %w", ErrGooseSQL, err)
		}
	}

	if err := p.end(); err != nil {
		return fileVersion{}, fmt.Errorf("%w: %w", ErrGooseSQL, err)
	}

	return fileVersion{statements: p.stmts, lines: p.lines}, nil
}

// gooseLines は、goose（bufio.ScanLines）と同じく、\n で行に分け、行末の \r を1つ除く。
func gooseLines(sql string) []string {
	var lines []string
	for line := range strings.Lines(sql) {
		lines = append(lines, strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"))
	}

	return lines
}

// gooseParser は、Up と Down を同じ処理で読む。違うのは、閉じた文を stmts に入れるのが Up だけという点。
type gooseParser struct {
	section gooseSection
	// blockLine は、開いている StatementBegin の行。開いていなければ 0。
	blockLine int
	// buf は、まだ「;」や StatementEnd で閉じていない文。
	buf strings.Builder
	// bufLine は、buf の中で、空白だけでない最初の行。まだ無ければ 0。
	bufLine int
	// sqlLine は、buf の中で、空白だけでもコメントだけでもない最初の行。まだ無ければ 0。
	// 誤りはこの行を指し、無ければ bufLine を指す。
	sqlLine int
	stmts   []string
	// lines は、stmts の文ごとの、文が始まる行（bufLine）。
	lines []int
}

func (p *gooseParser) line(n int, line string) error {
	if isGooseAnnotation(line) {
		a, err := gooseAnnotation(line)
		if err != nil {
			err.line = n

			return err
		}

		return p.annotation(n, a)
	}

	// goose と同じく、文の前で飛ばすのは、コメントの行と、まったく空の行だけ。空白だけの行は文に入れる。
	if p.buf.Len() == 0 && (strings.HasPrefix(strings.TrimSpace(line), "--") || line == "") {
		return nil
	}

	if p.section == gooseStart {
		if strings.TrimSpace(line) == "" {
			return nil
		}

		return lineError(n, "SQL comes before -- +goose Up")
	}

	p.write(n, line)

	if p.blockLine == 0 && endsWithSemicolon(line) {
		p.flush()
	}

	return nil
}

func (p *gooseParser) annotation(n int, a string) error {
	switch a {
	case annotationUp:
		return p.up(n)
	case annotationDown:
		return p.down(n)
	case annotationStatementBegin:
		return p.statementBegin(n)
	case annotationStatementEnd:
		return p.statementEnd(n)
	}

	return nil
}

func (p *gooseParser) up(n int) error {
	if p.section != gooseStart {
		return lineError(n, "-- +goose Up appears twice")
	}

	p.section = gooseUp

	return nil
}

func (p *gooseParser) down(n int) error {
	switch {
	case p.section == gooseStart:
		return lineError(n, "-- +goose Down comes before -- +goose Up")
	case p.section == gooseDown:
		return lineError(n, "-- +goose Down appears twice")
	case p.blockLine != 0:
		return lineError(n, "-- +goose StatementEnd is missing for line %d", p.blockLine)
	}

	if err := p.unfinished(); err != nil {
		return err
	}

	// goose の Down の向きの解析では、Up の行は buf に残らない。空白だけの行を Down の文に持ち込まない。
	p.flush()

	p.section = gooseDown

	return nil
}

func (p *gooseParser) statementBegin(n int) error {
	switch {
	case p.section == gooseStart:
		return lineError(n, "-- +goose StatementBegin comes before -- +goose Up")
	case p.blockLine != 0:
		return lineError(n, "-- +goose StatementEnd is missing for line %d", p.blockLine)
	}

	p.blockLine = n

	return nil
}

func (p *gooseParser) statementEnd(n int) error {
	if p.blockLine == 0 {
		return lineError(n, "-- +goose StatementEnd has no StatementBegin")
	}

	p.flush()

	p.blockLine = 0

	return nil
}

func (p *gooseParser) end() error {
	switch {
	case p.section == gooseStart:
		return lineError(0, "-- +goose Up is missing")
	case p.blockLine != 0:
		return lineError(0, "-- +goose StatementEnd is missing for line %d", p.blockLine)
	}

	return p.unfinished()
}

// write は n 行目を buf に足す。
func (p *gooseParser) write(n int, line string) {
	if t := strings.TrimSpace(line); t != "" {
		if p.bufLine == 0 {
			p.bufLine = n
		}

		if p.sqlLine == 0 && !strings.HasPrefix(t, "--") {
			p.sqlLine = n
		}
	}

	p.buf.WriteString(line)
	p.buf.WriteByte('\n')
}

// unfinished は、「;」で閉じていない文があれば誤りを返す。
func (p *gooseParser) unfinished() error {
	if strings.TrimSpace(p.buf.String()) != "" {
		return lineError(cmp.Or(p.sqlLine, p.bufLine), "statement does not end with ;")
	}

	return nil
}

// flush は buf の文を閉じる。Up の文だけを stmts に入れる。
func (p *gooseParser) flush() {
	if s := strings.TrimSpace(p.buf.String()); s != "" && p.section == gooseUp {
		p.stmts = append(p.stmts, s)
		p.lines = append(p.lines, p.bufLine)
	}

	p.buf.Reset()

	p.bufLine = 0
	p.sqlLine = 0
}

// syntaxError は、SQL マイグレーションの注釈の書き方の誤りと、その行。line が 0 なら行を示さない。
type syntaxError struct {
	line   int
	reason string
}

func lineError(line int, format string, args ...any) *syntaxError {
	return &syntaxError{line: line, reason: fmt.Sprintf(format, args...)}
}

func (e *syntaxError) Error() string {
	if e.line == 0 {
		return e.reason
	}

	return fmt.Sprintf("line %d: %s", e.line, e.reason)
}

// isGooseAnnotation は、goose と同じく、空白を除いて -- で始まり、+goose を含む行を注釈とする。
func isGooseAnnotation(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "--") && strings.Contains(line, "+goose")
}

const (
	annotationUp             = "Up"
	annotationDown           = "Down"
	annotationStatementBegin = "StatementBegin"
	annotationStatementEnd   = "StatementEnd"
)

// gooseAnnotations は、goose が受け付ける注釈の全部。大文字と小文字は区別しない。
var gooseAnnotations = []string{
	annotationUp,
	annotationDown,
	annotationStatementBegin,
	annotationStatementEnd,
	"NO TRANSACTION",
	"ENVSUB ON",
	"ENVSUB OFF",
}

// gooseAnnotation は、注釈の行から注釈の名前を取る。goose の extractAnnotation と同じく、
// 行頭の空白を断り、-- を全部と最初の +goose を除いた残りを、大文字と小文字を区別せずに当てる。
func gooseAnnotation(line string) (string, *syntaxError) {
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
		return "", lineError(0, "annotation %q starts with a space", line)
	}

	cmd := strings.Replace(strings.ReplaceAll(line, "--", ""), "+goose", "", 1)
	if strings.Contains(cmd, "+goose") {
		return "", lineError(0, "annotation %q has +goose twice", line)
	}

	cmd = strings.TrimSpace(cmd)
	for _, a := range gooseAnnotations {
		if strings.EqualFold(cmd, a) {
			return a, nil
		}
	}

	return "", lineError(0, "unknown annotation %q", line)
}

// endsWithSemicolon は、goose と同じく、行を空白で語に分け、-- で始まる語の前の最後の語が「;」で終わるかを返す。
func endsWithSemicolon(line string) bool {
	prev := ""

	for word := range strings.FieldsSeq(line) {
		if strings.HasPrefix(word, "--") {
			break
		}

		prev = word
	}

	return strings.HasSuffix(prev, ";")
}
