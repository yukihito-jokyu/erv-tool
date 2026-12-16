package domain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SQL の動きの数と長さの上限。
const (
	MaxSQLFlows        = 100
	MaxSQLFlowNameLen  = 100
	MaxSQLFlowSQLBytes = 64 * 1024
	MaxSQLFlowParams   = 100
	MaxSQLParamBytes   = 4096
)

// FieldSQLFlows は SQL の動きの列の項目名。
const FieldSQLFlows = "sqlFlows"

// SQL の動きの1つの中の項目名。
const (
	SQLFlowKeyName    = "name"
	SQLFlowKeyVersion = "version"
	SQLFlowKeySQL     = "sql"
	SQLFlowKeyParams  = "params"
	SQLFlowKeyRows    = "rows"
)

// FieldSQLFlowItem は、sqlFlows の i 番目（0 から数える）の項目名を返す。
func FieldSQLFlowItem(i int) string {
	return FieldSQLFlows + "[" + strconv.Itoa(i) + "]"
}

// FieldSQLFlow は、sqlFlows の i 番目の key の項目名を返す（sqlFlows[0].sql など）。
func FieldSQLFlow(i int, key string) string {
	return FieldSQLFlowItem(i) + "." + key
}

// FieldSQLFlowParam は、sqlFlows の i 番目の params の j 番目の項目名を返す。
func FieldSQLFlowParam(i, j int) string {
	return FieldSQLFlow(i, SQLFlowKeyParams) + "[" + strconv.Itoa(j) + "]"
}

// SQLParam は、SQL のパラメータ（$1 など）に渡す値。NULL か、書いたままの文字列。
// 文字列は DB に型を付けずに渡し、DB がパラメータの型（数・日付など）として読む。
type SQLParam struct {
	text string
	null bool
}

// SQLParamText は、text を渡すパラメータを返す。
func SQLParamText(text string) SQLParam {
	return SQLParam{text: text}
}

// SQLParamNull は、NULL を渡すパラメータを返す。
func SQLParamNull() SQLParam {
	return SQLParam{null: true}
}

// IsNull は NULL かを返す。
func (p SQLParam) IsNull() bool {
	return p.null
}

// Text は渡す文字列を返す。NULL なら空。
func (p SQLParam) Text() string {
	return p.text
}

// SQLFlowParams は、SQL の動きの1つを作る値。
type SQLFlowParams struct {
	Name    string
	Version string
	SQL     string
	Params  []SQLParam
	// Rows は、SQL を流す前に、Version までマイグレーションを流した DB に入れる仮の行。
	Rows SampleRowsParams
}

// SQLFlow は、段階ごとの行を見たい SQL の1つ。
type SQLFlow struct {
	name    string
	version MigrationVersion
	sql     string
	params  []SQLParam
	rows    SampleRows
}

// Name は SQL の動きの名前を返す。
func (f SQLFlow) Name() string {
	return f.name
}

// Version は、テーブルの形を取るマイグレーションの版を返す。
func (f SQLFlow) Version() MigrationVersion {
	return f.version
}

// SQL は見たい SQL を返す。
func (f SQLFlow) SQL() string {
	return f.sql
}

// Params はパラメータの値を、$1 から順に返す（MySQL では ? の順）。
func (f SQLFlow) Params() []SQLParam {
	return slices.Clone(f.params)
}

// Rows は、SQL を流す前に入れる仮の行を返す。
func (f SQLFlow) Rows() SampleRows {
	return f.rows
}

// newSQLFlows は SQL の動きを検証して作る。誤りは項目ごとの *FieldError で全部返す。
// dialect が誤りなら、パラメータの書き方が決まらないので、パラメータの数は確かめない。
func newSQLFlows(dialect Dialect, ps []SQLFlowParams) ([]SQLFlow, []error) {
	if len(ps) > MaxSQLFlows {
		return nil, []error{&FieldError{Field: FieldSQLFlows, Err: ErrSQLFlowsTooMany}}
	}

	var errs []error

	flows := make([]SQLFlow, 0, len(ps))
	names := map[string]bool{}

	for i, p := range ps {
		flow, flowErrs := newSQLFlow(dialect, i, p)
		if p.Name != "" && names[p.Name] {
			flowErrs = append(
				flowErrs,
				&FieldError{Field: FieldSQLFlow(i, SQLFlowKeyName), Err: ErrSQLFlowNameDuplicate},
			)
		}

		names[p.Name] = true

		errs = append(errs, flowErrs...)
		flows = append(flows, flow)
	}

	return flows, errs
}

func newSQLFlow(dialect Dialect, i int, p SQLFlowParams) (SQLFlow, []error) {
	var errs []error

	add := func(key string, err error) {
		errs = append(errs, &FieldError{Field: FieldSQLFlow(i, key), Err: err})
	}

	switch {
	case strings.TrimSpace(p.Name) == "":
		add(SQLFlowKeyName, ErrSettingValueRequired)
	case strings.ContainsFunc(p.Name, isInvisible):
		add(SQLFlowKeyName, ErrSQLFlowNameHasControlChar)
	case utf8.RuneCountInString(p.Name) > MaxSQLFlowNameLen:
		add(SQLFlowKeyName, ErrSQLFlowNameTooLong)
	}

	version, versionErr := ParseMigrationVersion(p.Version)

	switch {
	case p.Version == "":
		add(SQLFlowKeyVersion, ErrSettingValueRequired)
	case versionErr != nil:
		add(SQLFlowKeyVersion, versionErr)
	}

	sqlOK := false

	switch {
	case strings.TrimSpace(p.SQL) == "":
		add(SQLFlowKeySQL, ErrSettingValueRequired)
	case len(p.SQL) > MaxSQLFlowSQLBytes:
		add(SQLFlowKeySQL, ErrSQLFlowSQLTooLong)
	default:
		sqlOK = true
	}

	if len(p.Params) > MaxSQLFlowParams {
		add(SQLFlowKeyParams, ErrSQLFlowParamsTooMany)
	} else if n, ok := countPlaceholders(dialect, p.SQL); sqlOK && ok && n != len(p.Params) {
		add(SQLFlowKeyParams, fmt.Errorf("%w (sql uses %d, params has %d)", ErrSQLFlowParamCount, n, len(p.Params)))
	}

	for j, param := range p.Params {
		if len(param.text) > MaxSQLParamBytes {
			errs = append(errs, &FieldError{Field: FieldSQLFlowParam(i, j), Err: ErrSQLParamTooLong})
		}
	}

	rows, rowsErr := NewSampleRows(p.Rows)
	if rowsErr != nil {
		add(SQLFlowKeyRows, rowsErr)
	}

	return SQLFlow{name: p.Name, version: version, sql: p.SQL, params: slices.Clone(p.Params), rows: rows}, errs
}

// CheckSQLFlowVersions は、SQL の動きの版がどれも ms にあるかを確かめる。
// 版はマイグレーションを読んだ後でないと確かめられないので、NewBuildSetting とは別に呼ぶ。
// 無い版は、項目ごとの *FieldError を errors.Join でまとめて返す。
func (s BuildSetting) CheckSQLFlowVersions(ms Migrations) error {
	var errs []error

	for i, f := range s.sqlFlows {
		found := slices.ContainsFunc(ms.items, func(m Migration) bool { return m.version.Compare(f.version) == 0 })
		if !found {
			errs = append(errs, &FieldError{Field: FieldSQLFlow(i, SQLFlowKeyVersion), Err: ErrSQLFlowVersionNotFound})
		}
	}

	return errors.Join(errs...)
}

// ParamMarker は、SQL のパラメータの書き方を返す。PostgreSQL は $（$1 から番号を付ける）、MySQL は ?（出てくる順に値を
// 当てる）。ほかの DB の種類では空。
func (d Dialect) ParamMarker() string {
	switch d {
	case DialectPostgres:
		return "$"
	case DialectMySQL:
		return "?"
	default:
		return ""
	}
}

// countPlaceholders は、SQL のパラメータの数を返す。PostgreSQL は $n の n の最大、MySQL は ? の数。
// 文字列・引用符で囲んだ名前・コメント・PostgreSQL のドル引用符の中は数えない。MySQL の実行コメント（/*! */）の中は数える。
// dialect が対応していなければ ok は false。
func countPlaceholders(dialect Dialect, sql string) (int, bool) {
	switch dialect {
	case DialectPostgres:
		return countPostgresPlaceholders(sql), true
	case DialectMySQL:
		return countMySQLPlaceholders(sql), true
	default:
		return 0, false
	}
}

func countPostgresPlaceholders(sql string) int {
	maxN := 0

	for i := 0; i < len(sql); {
		c := sql[i]

		switch {
		case c == '\'':
			i = skipPostgresString(sql, i, false)
		case (c == 'e' || c == 'E') && i+1 < len(sql) && sql[i+1] == '\'':
			// 名前の途中の e は、下の名前の読み進めで飛ばすので、ここに来るのは E'…' の始まりだけ。
			i = skipPostgresString(sql, i+1, true)
		case c == '"':
			i = skipQuoted(sql, i, '"', false)
		case strings.HasPrefix(sql[i:], "--"):
			i = skipLine(sql, i, "\n\r")
		case strings.HasPrefix(sql[i:], "/*"):
			i = skipPostgresBlockComment(sql, i)
		case c == '$' && (i == 0 || !isIdentByte(sql[i-1])):
			next, num := scanDollar(sql, i)
			i = next
			maxN = max(maxN, num)

		case isIdentByte(c):
			for i < len(sql) && (isIdentByte(sql[i]) || sql[i] == '$') {
				i++
			}

		default:
			i++
		}
	}

	return maxN
}

func countMySQLPlaceholders(sql string) int {
	n := 0
	inExecutable := false

	for i := 0; i < len(sql); {
		switch c := sql[i]; {
		case c == '\'' || c == '"':
			i = skipQuoted(sql, i, c, true)
		case c == '`':
			i = skipQuoted(sql, i, '`', false)
		case c == '#', strings.HasPrefix(sql[i:], "--") && startsMySQLDashComment(sql[i+2:]):
			i = skipLine(sql, i, "\n")
		case !inExecutable && strings.HasPrefix(sql[i:], "/*!"):
			// 実行コメントの中は SQL として読む。版の番号の数字は ? を含まないので、そのまま読み進める。
			// 番号がサーバーの版より大きいと MySQL は中を読まないが、erv はサーバーの版を知らないので数える側に倒す。
			inExecutable = true
			i += len("/*!")
		case inExecutable && strings.HasPrefix(sql[i:], "*/"):
			// 閉じの */ まで読み進める。直後の * を、/* の始まりと読まないため。
			inExecutable = false
			i += len("*/")
		case strings.HasPrefix(sql[i:], "/*"):
			i = skipMySQLBlockComment(sql, i)
		case c == '?':
			n++
			i++
		default:
			i++
		}
	}

	return n
}

// skipQuoted は、sql[start] の引用符で始まる文字列の後ろの位置を返す。引用符を2つ重ねたものは中の引用符。
// backslash なら、\ の次の文字も中の文字とする。
func skipQuoted(sql string, start int, quote byte, backslash bool) int {
	for i := start + 1; i < len(sql); i++ {
		switch {
		case backslash && sql[i] == '\\':
			i++
		case sql[i] == quote && i+1 < len(sql) && sql[i+1] == quote:
			i++
		case sql[i] == quote:
			return i + 1
		}
	}

	return len(sql)
}

// skipPostgresString は、sql[start] の ' で始まる PostgreSQL の文字列の後ろの位置を返す。
// backslash は E'…' の文字列か。改行をはさんで続く断片は、最初の断片と同じ文字列として読む（E'…' なら \ も同じく扱う）。
func skipPostgresString(sql string, start int, backslash bool) int {
	i := skipQuoted(sql, start, '\'', backslash)
	for next, ok := postgresStringContinues(sql, i); ok; next, ok = postgresStringContinues(sql, i) {
		i = skipQuoted(sql, next, '\'', backslash)
	}

	return i
}

// postgresStringContinues は、文字列の後ろの sql[start:] が、PostgreSQL が続きとして読む断片かを返す。
// 続きなら、その断片の引用符の位置を返す。断片との間には空白と -- のコメントを書け、改行（\n か \r）が 1 つ以上要る。
func postgresStringContinues(sql string, start int) (int, bool) {
	newline := false

	for i := start; i < len(sql); {
		switch c := sql[i]; {
		case c == '\n' || c == '\r':
			newline = true
			i++
		case c == ' ' || c == '\t' || c == '\f' || c == '\v':
			i++
		case strings.HasPrefix(sql[i:], "--"):
			end := strings.IndexAny(sql[i:], "\n\r")
			if end < 0 {
				return 0, false
			}

			i += end

		case c == '\'' && newline:
			return i, true
		default:
			return 0, false
		}
	}

	return 0, false
}

// skipLine は、行のコメントの後ろの位置を返す。コメントは newlines のどれかで終わる（PostgreSQL は \n と \r、MySQL は \n）。
func skipLine(sql string, start int, newlines string) int {
	if end := strings.IndexAny(sql[start:], newlines); end >= 0 {
		return start + end + 1
	}

	return len(sql)
}

// skipPostgresBlockComment は、/* で始まるコメントの後ろの位置を返す。PostgreSQL と同じく、中の /* */ を入れ子に数える。
func skipPostgresBlockComment(sql string, start int) int {
	depth := 0

	for i := start; i < len(sql)-1; {
		switch {
		case sql[i] == '/' && sql[i+1] == '*':
			depth++
			i += 2

		case sql[i] == '*' && sql[i+1] == '/':
			depth--
			i += 2

			if depth == 0 {
				return i
			}

		default:
			i++
		}
	}

	return len(sql)
}

// scanDollar は、sql[start] の $ で始まるものを読む。$n ならその n を、$tag$ で始まるドル引用符なら、閉じるまでを飛ばす。
func scanDollar(sql string, start int) (int, int) {
	i := start + 1
	if i < len(sql) && isDigitByte(sql[i]) {
		num := 0

		for i < len(sql) && isDigitByte(sql[i]) {
			if num <= MaxSQLFlowParams {
				num = num*decimalBase + int(sql[i]-'0')
			}

			i++
		}

		return i, num
	}

	for i < len(sql) && isIdentByte(sql[i]) {
		i++
	}

	if i >= len(sql) || sql[i] != '$' {
		return start + 1, 0
	}

	tag := sql[start : i+1]
	if end := strings.Index(sql[i+1:], tag); end >= 0 {
		return i + 1 + end + len(tag), 0
	}

	return len(sql), 0
}

const decimalBase = 10

func isIdentByte(c byte) bool {
	return c == '_' || isDigitByte(c) || (c|0x20 >= 'a' && c|0x20 <= 'z') || c >= 0x80
}

func isDigitByte(c byte) bool {
	return c >= '0' && c <= '9'
}

// skipMySQLBlockComment は、/* で始まるコメントの後ろの位置を返す。MySQL は入れ子にせず、/* の後の最初の */ で閉じる。
func skipMySQLBlockComment(sql string, start int) int {
	body := start + len("/*")
	if end := strings.Index(sql[body:], "*/"); end >= 0 {
		return body + end + len("*/")
	}

	return len(sql)
}

// startsMySQLDashComment は、MySQL の -- の後ろが rest のとき、-- がコメントの始まりかを返す。
// MySQL 8.4 の utf8mb4 の接続で確かめた、コメントになる -- の後ろは、文の終わり・空白と制御文字（0x01〜0x20 と 0x7F）。
// 後ろが NBSP（U+00A0）でコメントになるのは latin1 の接続だけなので、NBSP はコメントの始まりにしない。
func startsMySQLDashComment(rest string) bool {
	return rest == "" || rest[0] <= ' ' || rest[0] == 0x7f
}
