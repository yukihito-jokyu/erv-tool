package migrationfs

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// ErrLiquibaseSQL は、Liquibase の SQL 形式の changelog の注釈（--changeset など）の誤りを表す。
var ErrLiquibaseSQL = errors.New("migration: invalid Liquibase formatted SQL changelog")

// ErrLiquibaseChangelogFormat は、XML・YAML・JSON の changelog があることを表す。erv は SQL の changelog だけを読む。
var ErrLiquibaseChangelogFormat = errors.New(
	"migration: XML, YAML and JSON changelogs cannot be read; erv reads only SQL changelogs",
)

// liquibaseRawName は、--liquibase formatted sql で始まらない .sql の版の名前。
// Liquibase の includeAll は、このファイルを作者 includeAll・id raw の1つの changeset として流す。
const liquibaseRawName = "includeAll:raw"

// liquibaseOtherExts は、Liquibase が changelog として読む、SQL でない拡張子。
var liquibaseOtherExts = []string{".xml", ".yaml", ".yml", ".json"}

// NewLiquibaseReader は、Liquibase の SQL 形式の changelog のフォルダを読む Reader を作る。
// Read は dir の下を（フォルダの中のフォルダも）読み、.sql の changeset を1つずつ版にする。
// 並びは Liquibase の includeAll と同じく、ファイルのパスの文字列の順、ファイルの中では書いた順。
// 版はその順に 1 から振った数で、名前は <作者>:<id>。
//   - シンボリックリンクはたどる。拡張子の大文字と小文字は区別しない（Liquibase と同じ）
//   - --liquibase formatted sql で始まらない .sql は、Liquibase の includeAll と同じく、ファイル全体を1つの版にする。
//     名前は includeAll:raw
//   - .xml・.yaml・.yml・.json は、開かずに ErrLiquibaseChangelogFormat の誤りとして返す
//   - それ以外のファイル（README など）は読まない
//   - 流す文は rollback を除いた changeset の SQL を、Liquibase と同じ規則で分けたもの。注釈の誤りは ErrLiquibaseSQL の誤りとして返す
//   - ignore:true の changeset と、dbms が Read の dialect に合わない changeset は、Liquibase と同じく流さないので版にせず、
//     重なりも確かめない
//   - 説明は --comment。無ければ changeset の SQL の先頭のコメント
func NewLiquibaseReader() *Reader {
	return &Reader{format: format{
		recursive: true,
		candidate: isLiquibaseCandidate,
		parseName: parseLiquibaseName,
		versions:  liquibaseVersions,
		ordinal:   strings.Compare,
	}}
}

func isLiquibaseCandidate(name string) bool {
	ext := filepath.Ext(name)

	return strings.EqualFold(ext, ".sql") ||
		slices.ContainsFunc(liquibaseOtherExts, func(e string) bool { return strings.EqualFold(ext, e) })
}

func parseLiquibaseName(name string) (fileName, bool, error) {
	if strings.EqualFold(filepath.Ext(name), ".sql") {
		return fileName{}, true, nil
	}

	return fileName{}, false, ErrLiquibaseChangelogFormat
}

// liquibaseVersions は、changelog の changeset のうち dialect の DB に流すものを、書いた順に返す。版は Reader が振る。
func liquibaseVersions(_ fileName, sql string, dialect domain.Dialect) ([]fileVersion, error) {
	if !utf8.ValidString(sql) {
		return nil, domain.ErrMigrationSQLNotUTF8
	}

	sql = strings.TrimPrefix(sql, "\uFEFF")
	if sql == "" {
		return nil, fmt.Errorf("%w: %w", ErrLiquibaseSQL, lineError(0, "file is empty"))
	}

	lines := javaLines(sql)
	if !isLiquibaseFormatted(lines) {
		return liquibaseRawVersion(sql)
	}

	p := liquibaseParser{lines: lines, shortName: liquibaseShortNames[dialect], seen: map[string]int{}}
	if err := p.parse(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrLiquibaseSQL, err)
	}

	return p.versions, nil
}

// isLiquibaseFormatted は、Liquibase の FormattedSqlChangeLogParser.supports と同じく、
// 空白だけでない最初の行が --liquibase formatted で始まるかを返す。
func isLiquibaseFormatted(lines []string) bool {
	for i, line := range lines {
		if javaTrim(line) != "" || i == len(lines)-1 {
			return lbFirstLine.MatchString(line)
		}
	}

	return false
}

// liquibaseRawVersion は、Liquibase の SqlChangeLogParser と同じく、ファイル全体を分けずに1つの文にする。
// 空白だけのファイルは、Liquibase の検証（'sql' is required）と同じく誤り。
func liquibaseRawVersion(sql string) ([]fileVersion, error) {
	stmt := javaTrim(strings.ReplaceAll(sql, "\r", ""))
	if stmt == "" {
		return nil, fmt.Errorf("%w: %w", ErrLiquibaseSQL, lineError(0, "file has no SQL"))
	}

	description, err := domain.MigrationDescriptionFromSQL(sql)
	if err != nil {
		return nil, err
	}

	return []fileVersion{{name: liquibaseRawName, description: description, statements: []string{stmt}}}, nil
}

// liquibaseParser は、Liquibase の AbstractFormattedChangeLogParser.parse（main 5fbc433）を写したもの。
type liquibaseParser struct {
	lines []string
	next  int
	// shortName は、流す先の DB の、Liquibase の名前（Database.getShortName）。
	shortName string
	cur       *liquibaseChangeset
	// seen は、<作者>:<id> ごとの、changeset の行。
	seen     map[string]int
	versions []fileVersion
}

type liquibaseChangeset struct {
	line         int
	name         string
	comment      string
	sql          strings.Builder
	split        bool
	strip        bool
	endDelimiter *string
	// skip なら、Liquibase は流さず、重なりも確かめない（ignore:true か、dbms が流す先の DB に合わない）。
	skip bool
}

func (p *liquibaseParser) parse() error {
	for p.next < len(p.lines) {
		n, line := p.next+1, p.lines[p.next]
		p.next++

		if err := p.line(n, line); err != nil {
			return err
		}
	}

	return p.finish(true)
}

func (p *liquibaseParser) line(n int, line string) error {
	if lbProperty.MatchString(line) {
		return nil
	}

	if lbAltProperty.MatchString(line) {
		return lineError(n, "property must be --property name:<name> value:<value>")
	}

	if m := lbIgnoreLines.FindStringSubmatch(line); m != nil {
		return p.ignoreLines(n, m[1])
	}

	if lbAltIgnoreLines.MatchString(line) || lbAltIgnore.MatchString(line) {
		return lineError(n, "ignoreLines must be --ignoreLines:<count|start>")
	}

	if m := lbChangeset.FindStringSubmatch(line); m != nil {
		return p.changeset(n, line, m[1], m[2])
	}

	if lbAltChangesetOneDash.MatchString(line) || lbAltChangesetNoInfo.MatchString(line) {
		return lineError(n, "changeset must be --changeset <author>:<id>")
	}

	if p.cur == nil && lbComment.MatchString(line) {
		return lineError(n, "--comment must be inside a changeset")
	}

	if skip, err := liquibaseProCommand(n, line); skip || err != nil {
		return err
	}

	if p.cur == nil {
		// Liquibase は、最初の changeset の前の SQL を流さない。
		return nil
	}

	return p.changesetLine(n, line)
}

// ignoreLines は、--ignoreLines:start から --ignoreLines:end まで、または --ignoreLines:<数> の後の数行を読み飛ばす。
func (p *liquibaseParser) ignoreLines(n int, arg string) error {
	if arg == "start" {
		return p.ignoreUntilEnd()
	}

	count, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		return lineError(n, "unknown ignoreLines %q", arg)
	}

	for ; count > 0 && p.next < len(p.lines); count-- {
		p.next++
	}

	return nil
}

// ignoreUntilEnd は、--ignoreLines:end の行までを読み飛ばす。無ければ最後まで読み飛ばす。
func (p *liquibaseParser) ignoreUntilEnd() error {
	for p.next < len(p.lines) {
		n, line := p.next+1, p.lines[p.next]
		p.next++

		m := lbIgnoreLines.FindStringSubmatch(line)
		if m == nil && lbAltIgnoreLines.MatchString(line) {
			return lineError(n, "ignoreLines must end with --ignoreLines:end")
		}

		if len(m) > 1 && m[1] == "end" {
			return nil
		}
	}

	return nil
}

func (p *liquibaseParser) changeset(n int, line, authorGroup, idGroup string) error {
	if err := p.finish(false); err != nil {
		return err
	}

	strict := regexp.MustCompile(`^(?:` + javaBody(`\s*--\s*`+ci("changeset")+`\s+`) +
		ci(regexp.QuoteMeta(authorGroup+":"+idGroup)) + javaBody(`.*`) + `)$`)
	if !strict.MatchString(line) {
		return lineError(n, "changeset must be --changeset <author>:<id>")
	}

	id := stripEnclosingQuotes(idGroup)
	if strings.NewReplacer(":", "", " ", "").Replace(id) == "" {
		return lineError(n, "changeset id is empty")
	}

	c := &liquibaseChangeset{
		line:  n,
		name:  stripEnclosingQuotes(authorGroup) + ":" + id,
		split: javaBool(lbSplitStatements, line, true),
		strip: javaBool(lbStripComments, line, true),
		skip:  javaBool(lbIgnore, line, false) || !dbmsMatches(liquibaseDbms(line), p.shortName),
	}

	if !c.skip {
		if first, ok := p.seen[c.name]; ok {
			return lineError(n, "changeset %q appears twice (line %d)", c.name, first)
		}

		p.seen[c.name] = n
	}

	if m := lbEndDelimiter.FindStringSubmatch(line); m != nil {
		c.endDelimiter = &m[1]
	}

	p.cur = c

	return nil
}

// changesetLine は、changeset の中の1行を読む。Liquibase の configureChangeSet と同じ順に当てる。
func (p *liquibaseParser) changesetLine(n int, line string) error {
	if m := lbComment.FindStringSubmatch(line); m != nil {
		p.cur.comment = m[1]

		return nil
	}

	switch {
	case lbAltCommentOneDash.MatchString(line) || lbAltCommentPlural.MatchString(line):
		return lineError(n, "comment must be --comment <comment>")
	case lbValidCheckSum.MatchString(line):
		return nil
	case lbAltValidCheckSumOneDash.MatchString(line):
		return lineError(n, "validCheckSum must be --validCheckSum <checksum>")
	case lbRollback.MatchString(line):
		return nil
	case lbAltRollbackOneDash.MatchString(line):
		return lineError(n, "rollback must be --rollback <SQL>")
	case lbRollbackStart.MatchString(line):
		return p.skipRollbackBlock(n)
	}

	if m := lbPreconditions.FindStringSubmatch(line); m != nil {
		if lbOnUpdateSQL.MatchString(m[1]) && lbOnSQLOutput.MatchString(m[1]) {
			return lineError(n, "preconditions must not have both onUpdateSQL and onSqlOutput")
		}

		return nil
	}

	if lbAltPreconditionsOneDash.MatchString(line) {
		return lineError(n, "preconditions must be --preconditions <attributes>")
	}

	if m := lbPrecondition.FindStringSubmatch(line); m != nil {
		return checkPrecondition(n, m[1], javaTrim(m[2]))
	}

	if lbAltPreconditionOneDash.MatchString(line) {
		return lineError(n, "precondition must be --precondition-<type> <parameters>")
	}

	if m := lbInvalidEmptyPrecondition.FindStringSubmatch(line); m != nil {
		return checkPrecondition(n, m[1], "")
	}

	p.cur.sql.WriteString(line)
	p.cur.sql.WriteByte('\n')

	return nil
}

// skipRollbackBlock は、/* liquibase rollback から、*/ で終わる行までを読み飛ばす。
func (p *liquibaseParser) skipRollbackBlock(start int) error {
	for p.next < len(p.lines) {
		line := p.lines[p.next]
		p.next++

		if lbRollbackEnd.MatchString(line) {
			return nil
		}
	}

	return lineError(start, "rollback comment is not closed")
}

// checkPrecondition は、Liquibase が解ける precondition かを確かめる。erv は precondition を評価しない。
func checkPrecondition(n int, name, body string) error {
	var ok bool

	switch name {
	case "sql-check":
		ok = slices.ContainsFunc(lbSQLCheckBodies, func(re *regexp.Regexp) bool { return re.MatchString(body) })
	case "table-exists":
		ok = lbTableName.MatchString(body)
	case "view-exists":
		ok = lbViewName.MatchString(body)
	default:
		return lineError(n, "precondition type %q is not supported", name)
	}

	if !ok {
		return lineError(n, "precondition-%s has invalid parameters", name)
	}

	return nil
}

// finish は、読んでいる changeset を閉じる。SQL の無い changeset は誤り。
// eof は、ファイルの終わりで閉じるか。Liquibase と同じく、最後の changeset の SQL が「/」だけの行で終わり
// endDelimiter が無ければ、「/」の行だけで文を区切る。
func (p *liquibaseParser) finish(eof bool) error {
	c := p.cur
	if c == nil {
		return nil
	}

	p.cur = nil

	sql := javaTrim(c.sql.String())
	if sql == "" {
		return lineError(c.line, "changeset %q has no SQL", c.name)
	}

	if c.skip {
		return nil
	}

	if eof && c.endDelimiter == nil && strings.HasSuffix(sql, "\n/") {
		d := "\n/$"
		c.endDelimiter = &d
	}

	stmts, err := liquibaseStatements(sql, c.strip, c.split, c.endDelimiter)
	if err != nil {
		return lineError(c.line, "%s", err.Error())
	}

	description := javaTrim(c.comment)
	if description == "" {
		description, err = domain.MigrationDescriptionFromSQL(c.sql.String())
		if err != nil {
			return err
		}
	}

	p.versions = append(p.versions, fileVersion{name: c.name, description: description, statements: stmts})

	return nil
}

// liquibaseProCommand は、Liquibase Pro の注釈の行を見分ける。include と includeAll は、ほかのファイルを読ませるので誤りにする。
// rollbackSqlFile（rollback）と tagDatabase（DB への印）は、スキーマを変えないので読み飛ばす。
func liquibaseProCommand(n int, line string) (bool, error) {
	switch {
	case lbInclude.MatchString(line), lbIncludeAll.MatchString(line):
		return true, lineError(n, "include and includeAll cannot be read; erv reads the changelogs in migrations.dir")
	case lbRollbackSQLFile.MatchString(line), lbTagDatabase.MatchString(line):
		return true, nil
	}

	return false, nil
}

// javaLines は、Java の BufferedReader.readLine と同じく、\n・\r・\r\n で行に分ける。
func javaLines(s string) []string {
	var lines []string

	for s != "" {
		i := strings.IndexAny(s, "\r\n")
		if i < 0 {
			lines = append(lines, s)

			break
		}

		lines = append(lines, s[:i])

		if strings.HasPrefix(s[i:], "\r\n") {
			i++
		}

		s = s[i+1:]
	}

	return lines
}

// javaTrim は、Java の String.trim と同じく、前後の U+0020 以下の文字を除く。
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// javaBool は、Liquibase の parseBoolean と同じく、re が当たればその値が true（大文字と小文字は区別しない）かを、
// 当たらなければ def を返す。
func javaBool(re *regexp.Regexp, line string, def bool) bool {
	m := re.FindStringSubmatch(line)
	if m == nil {
		return def
	}

	return strings.EqualFold(m[1], "true")
}

// liquibaseShortNames は、erv の DB の種類と、Liquibase の Database.getShortName（main 5fbc433）の組。
// MariaDB の MariaDBDatabase は MySQLDatabase を継ぐが、名前は mariadb で、dbms:mysql には当たらない。
var liquibaseShortNames = map[domain.Dialect]string{
	domain.DialectPostgres: "postgresql",
	domain.DialectMySQL:    "mysql",
}

// liquibaseDbms は、changeset の行の dbms: の値を、Liquibase の DatabaseList.toDbmsSet と同じく、
// 小文字にして「,」で分けた名前の並びにする。dbms: が無ければ nil。
// Java の String.split と同じく、末尾の空の名前は除く。
func liquibaseDbms(line string) []string {
	m := lbDbms.FindStringSubmatch(line)
	if m == nil {
		return nil
	}

	names := strings.Split(strings.ToLower(javaTrim(m[1])), ",")
	for len(names) > 0 && names[len(names)-1] == "" {
		names = names[:len(names)-1]
	}

	for i, n := range names {
		names[i] = javaTrim(n)
	}

	return names
}

// dbmsMatches は、Liquibase の DatabaseList.definitionMatches（空なら true）を写したもの。
// dbms が空か all を含めば当たり、none を含めば当たらない。!<名前> を含めば、その DB には当たらない。
// それ以外は、! の付かない名前が無いか、その中に shortName があれば当たる。
func dbmsMatches(dbms []string, shortName string) bool {
	switch {
	case len(dbms) == 0, slices.Contains(dbms, "all"):
		return true
	case slices.Contains(dbms, "none"), slices.Contains(dbms, "!"+shortName):
		return false
	}

	positive := false

	for _, d := range dbms {
		if strings.HasPrefix(d, "!") {
			continue
		}

		positive = true

		if d == shortName {
			return true
		}
	}

	return !positive
}

func stripEnclosingQuotes(s string) string {
	if len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[0] == s[len(s)-1] {
		return s[1 : len(s)-1]
	}

	return s
}

// Liquibase の AbstractFormattedChangeLogParser・FormattedSqlChangeLogParser・InvalidFormattedSqlPatternsForOssUtil
// （main 5fbc433）の正規表現を写したもの。Java の matches() と同じく行の全体に当て、
// CASE_INSENSITIVE と同じく ASCII の英字だけ大文字と小文字を区別しない。
var (
	lbFirstLine   = lbRegexp(`\s*--\s*` + ci("liquibase") + `\s*` + ci("formatted") + `.*`)
	lbProperty    = lbRegexp(`\s*--\s*` + ci("property") + `\s+(.*:.*)\s+(.*:.*).*`)
	lbAltProperty = lbRegexp(`\s*?-+\s*` + ci("property") + `\s.*`)

	lbIgnoreLines    = lbRegexp(`--\s*` + ci("ignoreLines") + `:(\w+)`)
	lbAltIgnoreLines = lbRegexp(`-\s*?` + ci("ignoreLines") + `:(\w+).*`)
	lbAltIgnore      = lbRegexp(`--\s*` + ci("ignore") + `:(\w+)`)

	lbChangeset           = lbRegexp(`\s*--\s*` + ci("changeset") + `\s+("[^"]+"|[^:]+):\s*("[^"]+"|\S+).*`)
	lbAltChangesetOneDash = lbRegexp(`-\s*` + ci("changeset") + `\s.*`)
	lbAltChangesetNoInfo  = lbRegexp(`\s*--\s*` + ci("changeset") + `\s*.*`)

	lbComment           = lbRegexp(`--\s*` + ci("comment") + `:? (.*)`)
	lbAltCommentOneDash = lbRegexp(`-\s*` + ci("comment") + `:? (.*)`)
	lbAltCommentPlural  = lbRegexp(`--\s*` + ci("comments") + `:? (.*)`)

	lbValidCheckSum           = lbRegexp(`--\s*` + ci("validCheckSum") + `:? (.*)`)
	lbAltValidCheckSumOneDash = lbRegexp(`-\s*` + ci("validCheckSum") + `(.*)`)

	lbRollback           = lbRegexp(`\s*--\s*` + ci("rollback") + ` (.*)`)
	lbAltRollbackOneDash = lbRegexp(`\s*-\s*` + ci("rollback") + `\s.*`)
	lbRollbackStart      = lbRegexp(`\s*/\*\s*` + ci("liquibase") + `\s*` + ci("rollback") + `\s*`)
	lbRollbackEnd        = lbRegexp(`.*\s*\*/\s*`)

	lbPreconditions            = lbRegexp(`\s*--\s*` + ci("preconditions") + `(.*)`)
	lbAltPreconditionsOneDash  = lbRegexp(`\s*-\s*` + ci("preconditions") + `\s.*`)
	lbPrecondition             = lbRegexp(`\s*--\s*` + ci("precondition") + `-([a-zA-Z0-9-]+) (.*)`)
	lbAltPreconditionOneDash   = lbRegexp(`\s*-\s*` + ci("precondition") + `(.*)`)
	lbInvalidEmptyPrecondition = lbRegexp(`\s*--\s*` + ci("precondition") + `-([a-zA-Z0-9-]+)`)
	lbOnUpdateSQL              = lbRegexp(`.*` + ci("onUpdateSQL") + `:(\w+).*`)
	lbOnSQLOutput              = lbRegexp(`.*` + ci("onSqlOutput") + `:(\w+).*`)
	lbTableName                = lbRegexp(`.*` + ci("table") + `:(\w+).*`)
	lbViewName                 = lbRegexp(`.*` + ci("view") + `:(\w+).*`)
	lbSQLCheckBodies           = []*regexp.Regexp{
		lbRegexp(`(?:` + ci("expectedResult") + `:)?(\w+) (.*)`),
		lbRegexp(`(?:` + ci("expectedResult") + `:)?'([^']+)' (.*)`),
		lbRegexp(`(?:` + ci("expectedResult") + `:)?"([^"]+)" (.*)`),
	}

	lbSplitStatements = lbRegexp(`.*` + ci("splitStatements") + `:(\w+).*`)
	lbStripComments   = lbRegexp(`.*` + ci("stripComments") + `:(\w+).*`)
	lbIgnore          = lbRegexp(`.*` + ci("ignore") + `:(\w*).*`)
	lbEndDelimiter    = lbRegexp(`.*\b` + ci("endDelimiter") + `:(\S*).*`)
	lbDbms            = lbRegexp(`.*` + ci("dbms") + `:([^,][\w!,]+).*`)

	lbRollbackSQLFile = lbRegexp(`\s*--\s*` + ci("rollbackSqlFile") + `\s+(.*)`)
	lbTagDatabase     = lbRegexp(`\s*?--\s*?` + ci("tagDatabase") + `:\s+?(.*)`)
	lbInclude         = lbRegexp(`\s*--\s*` + ci("include") + `\s+` + ci("file") + `:.*`)
	lbIncludeAll      = lbRegexp(`\s*--\s*` + ci("includeAll") + `\s+(.*)`)
)

// lbRegexp は、Java の正規表現 p を、行の全体に当てる Go の正規表現にする。
func lbRegexp(p string) *regexp.Regexp {
	return regexp.MustCompile(`^(?:` + javaBody(p) + `)$`)
}

// javaBody は、Java の正規表現の \s・\S・「.」を、Go で同じ文字に当たる形にする。
// Java の \s は垂直タブも含み、「.」は \r・U+0085・U+2028・U+2029 に当たらない。p は「\.」を含まないこと。
func javaBody(p string) string {
	return strings.NewReplacer(
		`\S`, `[^\t\n\v\f\r ]`,
		`\s`, `[\t\n\v\f\r ]`,
		`.`, `[^\n\r\x{85}\x{2028}\x{2029}]`,
	).Replace(p)
}

// ci は、s の ASCII の英字を、大文字と小文字のどちらにも当たる文字の組にする。
func ci(s string) string {
	var b strings.Builder

	for _, r := range s {
		if isASCIILetter(r) {
			fmt.Fprintf(&b, "[%c%c]", unicode.ToLower(r), unicode.ToUpper(r))

			continue
		}

		b.WriteRune(r)
	}

	return b.String()
}
