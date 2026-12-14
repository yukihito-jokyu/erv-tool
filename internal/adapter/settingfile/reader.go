// Package settingfile は erv build の設定ファイル（YAML）を読む。
package settingfile

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	// ErrSyntax は、YAML として読めないことを表す。
	ErrSyntax = errors.New("invalid YAML")
	// ErrMultipleDocuments は、中身のある YAML の文書が2つ以上あることを表す。
	ErrMultipleDocuments = errors.New("must contain a single document")
	// ErrUnknownField は、知らない項目があることを表す。
	ErrUnknownField = errors.New("unknown field")
	// ErrDuplicateField は、同じ項目が2回以上あることを表す。
	ErrDuplicateField = errors.New("duplicate field")
	// ErrNotMapping は、項目を並べるべきところに別の型の値があることを表す。
	ErrNotMapping = errors.New("must be a mapping")
	// ErrNotSequence は、列（- で並べたもの）であるべきところに別の型の値があることを表す。
	ErrNotSequence = errors.New("must be a sequence")
	// ErrNotString は、文字列であるべきところに別の型の値があることを表す。
	ErrNotString = errors.New("must be a string")
	// ErrAlias は、別名（*name）を使っていることを表す。
	ErrAlias = errors.New("aliases are not allowed")
	// ErrMergeKey は、マージキー（<<）を使っていることを表す。
	ErrMergeKey = errors.New("merge keys are not allowed")
	// ErrKeyNotString は、項目名が文字列でないことを表す。
	ErrKeyNotString = errors.New("keys must be strings")
	// ErrNotParam は、パラメータの値が文字列・数・真偽値・日時・null でないことを表す。
	ErrNotParam = errors.New("must be a string, number, boolean, timestamp or null")
	// ErrParamNotFinite は、パラメータの値が YAML の .inf・-.inf・.nan であることを表す。
	// 書いたままの文字列（.inf など）は DB が数として読めないので、DB の書き方を引用符で書いてもらう。
	ErrParamNotFinite = errors.New(`must not be .inf or .nan; quote it like "Infinity", "-Infinity" or "NaN"`)
)

const rootField = "(root)"

type leaf struct {
	key   string
	field string
	// item があれば、値は文字列の列で、item は i 番目（0 から数える）の項目名を返す。
	item func(i int) string
}

type section struct {
	key    string
	leaves []leaf
}

// tenantColumnsLeaf は、テナントの列の型の列。項目が無いか null なら、テナントの列は無い。
var tenantColumnsLeaf = leaf{
	key:   domain.FieldTenantColumns,
	field: domain.FieldTenantColumns,
	item:  domain.FieldTenantColumn,
}

var schema = []section{
	{key: "migrations", leaves: []leaf{
		{key: "dir", field: domain.FieldMigrationsDir},
		{key: "format", field: domain.FieldMigrationsFormat},
		{key: "paths", field: domain.FieldMigrationsPaths, item: domain.FieldMigrationsPath},
	}},
	{key: "database", leaves: []leaf{
		{key: "dialect", field: domain.FieldDatabaseDialect},
		{key: "url", field: domain.FieldDatabaseURL},
		{key: "version", field: domain.FieldDatabaseVersion},
	}},
	{key: "output", leaves: []leaf{
		{key: "dir", field: domain.FieldOutputDir},
	}},
}

const noInvisible = "must not contain control or invisible characters"

var domainDescriptions = map[error]string{
	domain.ErrSettingValueRequired:       "is required",
	domain.ErrSettingPathNotRelative:     "must be a path relative to the setting file",
	domain.ErrSettingPathHasControlChar:  noInvisible,
	domain.ErrSettingPathsNotDeclarative: "is only used with format declarative",
	domain.ErrUnsupportedMigrationFormat: "must be flyway, golang-migrate, goose, liquibase, prisma or declarative",
	domain.ErrUnsupportedDialect:         "must be postgres or mysql",
	domain.ErrDatabaseURLInvalid:         "must be a URL with a host and the scheme of database.dialect",
	domain.ErrDatabaseURLNameInQuery:     "must name the database in the path, not in the dbname or database query",
	domain.ErrSettingVersionInvalid:      "must be a tag of the official image (e.g. 18.7-alpine3.24)",
	domain.ErrSettingVersionWithURL:      "is only used without database.url",
	domain.ErrMigrationVersionInvalid:    "must be a migration version like 1.0.25 or 1_0_25",
	domain.ErrMigrationVersionTooLarge:   "must have version parts of at most 18446744073709551615",
	domain.ErrSQLFlowVersionNotFound:     "must be the version of a migration in migrations.dir",
	domain.ErrSQLFlowsTooMany:            "must have at most " + strconv.Itoa(domain.MaxSQLFlows) + " items",
	domain.ErrSQLFlowNameDuplicate:       "must be unique among sqlFlows",
	domain.ErrSQLFlowNameHasControlChar:  noInvisible,
	domain.ErrSQLFlowNameTooLong:         "must be at most " + strconv.Itoa(domain.MaxSQLFlowNameLen) + " characters",
	domain.ErrSQLFlowSQLTooLong:          "must be at most " + strconv.Itoa(domain.MaxSQLFlowSQLBytes) + " bytes",
	domain.ErrSQLFlowParamsTooMany:       "must have at most " + strconv.Itoa(domain.MaxSQLFlowParams) + " items",
	domain.ErrSQLFlowParamCount:          "must have one value for each placeholder ($1, $2, ... or ?) in sql",
	domain.ErrSQLParamTooLong:            "must be at most " + strconv.Itoa(domain.MaxSQLParamBytes) + " bytes",
	domain.ErrTableGroupsTooMany:         "must have at most " + strconv.Itoa(domain.MaxTableGroups) + " items",
	domain.ErrTableGroupNameDuplicate:    "must be unique among groups",
	domain.ErrTableGroupNameReserved: "must not be " + domain.UnclassifiedGroupName +
		", the group of tables in no group",
	domain.ErrTableGroupNameHasControlChar: noInvisible,
	domain.ErrTableGroupNameTooLong: "must be at most " + strconv.Itoa(
		domain.MaxTableGroupNameLen,
	) + " characters",
	domain.ErrTableGroupTablesTooMany:    "must have at most " + strconv.Itoa(domain.MaxTableGroupTables) + " items",
	domain.ErrTablePatternHasControlChar: noInvisible,
	domain.ErrTablePatternTooLong: "must be at most " + strconv.Itoa(
		domain.MaxTablePatternLength,
	) + " characters",
	domain.ErrTenantColumnsTooMany:        "must have at most " + strconv.Itoa(domain.MaxTenantColumns) + " items",
	domain.ErrColumnPatternHasControlChar: noInvisible,
	domain.ErrColumnPatternTooLong: "must be at most " + strconv.Itoa(
		domain.MaxColumnPatternLength,
	) + " characters",
	domain.ErrRelationRecordsTooMany: "must have at most " + strconv.Itoa(
		domain.MaxRelationRecords,
	) + " items",
	domain.ErrRelationRecordStateInvalid:       "must be confirmed or excluded",
	domain.ErrRelationRecordNameHasControlChar: noInvisible,
	domain.ErrRelationRecordNameTooLong: "must be at most " + strconv.Itoa(
		domain.MaxRelationRecordNameLen,
	) + " characters",
	domain.ErrRelationRecordReasonHasControlChar: noInvisible,
	domain.ErrRelationRecordReasonTooLong: "must be at most " + strconv.Itoa(
		domain.MaxRelationRecordReasonLen,
	) + " characters",
	domain.ErrRelationRecordTableNotFound:  "must be a table in the schema of the last version",
	domain.ErrRelationRecordTableAmbiguous: "is in more than one schema; write schema or referencedSchema",
	domain.ErrRelationRecordColumnNotFound: "must be a column of the table in the schema of the last version",
	domain.ErrRelationRecordDuplicate: "must be unique among relations " +
		"(the same column and referenced column)",
	domain.ErrRelationRecordExcludedForeignKey: "must not be excluded; the relation has a foreign key " +
		"in the schema of the last version",
}

var syntaxLine = regexp.MustCompile(`^yaml: line (\d+): (.*)$`)

var plainKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Diagnostic は設定ファイルの誤りの1つ。
type Diagnostic struct {
	Path   string
	Line   int
	Column int
	Field  string
	Err    error
}

// String は誤りを `<パス>:<行>:<列>: <項目名>: <説明>` の形で返す。
// domain の誤りに詳しさ（数など）が付いていれば、説明の後ろに付ける。
func (d Diagnostic) String() string {
	desc := d.Err.Error()

	for sentinel, text := range domainDescriptions {
		if errors.Is(d.Err, sentinel) {
			desc = text + strings.TrimPrefix(d.Err.Error(), sentinel.Error())

			break
		}
	}

	if errors.Is(d.Err, domain.ErrSettingPathNotRelative) && strings.HasPrefix(d.Field, domain.FieldMigrationsPaths) {
		desc = "must be a path relative to " + domain.FieldMigrationsDir
	}

	return fmt.Sprintf("%s:%d:%d: %s: %s", d.Path, d.Line, d.Column, d.Field, desc)
}

// InvalidSettingError は、設定ファイルにある誤りを全部持つ。
type InvalidSettingError struct {
	Diagnostics []Diagnostic
}

// Error は誤りを1行に1つずつ並べて返す。
func (e *InvalidSettingError) Error() string {
	return strings.Join(e.DiagnosticLines(), "\n")
}

// DiagnosticLines は誤りを1つずつ文字列にして返す。
func (e *InvalidSettingError) DiagnosticLines() []string {
	lines := make([]string, 0, len(e.Diagnostics))
	for _, d := range e.Diagnostics {
		lines = append(lines, d.String())
	}

	return lines
}

// Unwrap は誤りの種類を返す。errors.Is で domain や settingfile の ErrXxx を判定できる。
func (e *InvalidSettingError) Unwrap() []error {
	errs := make([]error, 0, len(e.Diagnostics))
	for _, d := range e.Diagnostics {
		errs = append(errs, d.Err)
	}

	return errs
}

var _ usecase.SettingReader = (*Reader)(nil)

// Reader は設定ファイルを読む。
type Reader struct{}

// NewReader は Reader を作る。
func NewReader() *Reader {
	return &Reader{}
}

// Read は path の設定ファイルを読み、検証して返す。
// フォルダの項目は、設定ファイルのあるフォルダからの相対パスとして扱う。
func (*Reader) Read(_ context.Context, path string) (domain.BuildSetting, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return domain.BuildSetting{}, fmt.Errorf("read file: %w", err)
	}

	return parse(path, data)
}

// Locate は、設定を読んだ後に見つかった domain の誤り（*domain.FieldError）に、path の設定ファイルの行と列を付けて返す。
// 設定ファイルを読み直して、項目の場所を探す。読み直せなければ err をそのまま返す。
func (*Reader) Locate(_ context.Context, path string, err error) error {
	data, readErr := os.ReadFile(filepath.Clean(path))
	if readErr != nil {
		return err
	}

	w, _, ok := walk(path, data)
	if !ok {
		return err
	}

	w.diagnostics = nil
	w.addDomainErrorsSkippingTypeErrored(err)

	return w.invalidSettingError()
}

type position struct {
	line   int
	column int
}

type walker struct {
	path        string
	values      map[string]string
	lists       map[string][]string
	positions   map[string]position
	typeErrored map[string]bool
	sqlFlows    []domain.SQLFlowParams
	tableGroups []domain.TableGroupParams
	// relationRecords は、関連の記録ファイルの記録。設定ファイルでは使わない。
	relationRecords []domain.RelationRecordParams
	diagnostics     []Diagnostic
}

// walk は設定ファイルの YAML を読み、項目の値と場所を集める。YAML として読めなければ、その誤りを返す。
func walk(path string, data []byte) (*walker, Diagnostic, bool) {
	doc, d, ok := decodeSingleDocument(path, data)
	if !ok {
		return nil, d, false
	}

	w := &walker{
		path:        path,
		values:      map[string]string{},
		lists:       map[string][]string{},
		positions:   map[string]position{},
		typeErrored: map[string]bool{},
	}
	w.walkRoot(doc)

	return w, Diagnostic{}, true
}

func parse(path string, data []byte) (domain.BuildSetting, error) {
	w, d, ok := walk(path, data)
	if !ok {
		return domain.BuildSetting{}, &InvalidSettingError{Diagnostics: []Diagnostic{d}}
	}

	setting, err := domain.NewBuildSetting(domain.BuildSettingParams{
		BaseDir:          filepath.Dir(path),
		MigrationsDir:    w.values[domain.FieldMigrationsDir],
		MigrationsFormat: w.values[domain.FieldMigrationsFormat],
		MigrationsPaths:  w.lists[domain.FieldMigrationsPaths],
		Dialect:          w.values[domain.FieldDatabaseDialect],
		DatabaseURL:      w.values[domain.FieldDatabaseURL],
		DatabaseVersion:  w.values[domain.FieldDatabaseVersion],
		OutputDir:        w.values[domain.FieldOutputDir],
		SQLFlows:         w.sqlFlows,
		TableGroups:      w.tableGroups,
		TenantColumns:    w.lists[domain.FieldTenantColumns],
	})
	w.addDomainErrorsSkippingTypeErrored(err)

	if len(w.diagnostics) > 0 {
		return domain.BuildSetting{}, w.invalidSettingError()
	}

	return setting, nil
}

func (w *walker) invalidSettingError() *InvalidSettingError {
	slices.SortStableFunc(w.diagnostics, func(a, b Diagnostic) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column), cmp.Compare(a.Field, b.Field))
	})

	return &InvalidSettingError{Diagnostics: w.diagnostics}
}

// decodeSingleDocument は、中身のある文書を1つだけ取り出す。
// 中身の無い文書（`---` だけや、コメントだけ）は数えない。
func decodeSingleDocument(path string, data []byte) (*yaml.Node, Diagnostic, bool) {
	dec := yaml.NewDecoder(bytes.NewReader(data))

	var doc *yaml.Node

	for {
		var next yaml.Node

		err := dec.Decode(&next)
		switch {
		case errors.Is(err, io.EOF):
			if doc == nil {
				doc = &yaml.Node{}
			}

			return doc, Diagnostic{}, true

		case err != nil:
			return nil, syntaxDiagnostic(path, err), false
		case isEmptyDocument(&next):
			continue
		case doc != nil:
			return nil, Diagnostic{
				Path:   path,
				Line:   next.Line,
				Column: next.Column,
				Field:  rootField,
				Err:    ErrMultipleDocuments,
			}, false

		default:
			doc = &next
		}
	}
}

// isEmptyDocument は、文書に値が書かれていないかを返す。`~` や `null` と書いたものは中身とみなす。
func isEmptyDocument(doc *yaml.Node) bool {
	if len(doc.Content) == 0 {
		return true
	}

	root := doc.Content[0]

	return isNull(root) && root.Value == ""
}

func syntaxDiagnostic(path string, err error) Diagnostic {
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	d := Diagnostic{Path: path, Line: 1, Column: 1, Field: rootField, Err: fmt.Errorf("%w: %s", ErrSyntax, msg)}

	if m := syntaxLine.FindStringSubmatch(err.Error()); m != nil {
		if line, convErr := strconv.Atoi(m[1]); convErr == nil {
			d.Line = line
		}

		d.Err = fmt.Errorf("%w: %s", ErrSyntax, m[2])
	}

	return d
}

func (w *walker) walkRoot(doc *yaml.Node) {
	rootPos := position{line: 1, column: 1}

	var root *yaml.Node
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		root = doc.Content[0]
	}

	switch {
	case root == nil || isNull(root):
		root = nil
	case root.Kind != yaml.MappingNode:
		w.add(position{line: root.Line, column: root.Column}, rootField, ErrNotMapping)
		w.markTypeErrored(schema...)

		root = nil
	}

	found := map[string]*yaml.Node{}
	keyPos := map[string]position{}

	if root != nil {
		w.eachPair(root, rootField, func(key string, k, v *yaml.Node) bool {
			switch key {
			case domain.FieldSQLFlows:
				w.walkSQLFlows(k, v)

				return true

			case domain.FieldTableGroups:
				w.walkTableGroups(k, v)

				return true

			case domain.FieldTenantColumns:
				w.walkListLeafNullAtKey(tenantColumnsLeaf, k, v)

				return true
			}

			if !slices.ContainsFunc(schema, func(s section) bool { return s.key == key }) {
				return false
			}

			found[key] = v
			keyPos[key] = position{line: k.Line, column: k.Column}

			return true
		})
	}

	for _, s := range schema {
		pos, ok := keyPos[s.key]
		if !ok {
			pos = rootPos
		}

		w.walkSectionMissingAtParent(s, found[s.key], pos)
	}
}

func (w *walker) walkSectionMissingAtParent(s section, node *yaml.Node, parentPos position) {
	for _, l := range s.leaves {
		w.positions[l.field] = parentPos
	}

	if node == nil || isNull(node) {
		return
	}

	if node.Kind != yaml.MappingNode {
		err := ErrNotMapping
		if node.Kind == yaml.AliasNode {
			err = ErrAlias
		}

		w.add(position{line: node.Line, column: node.Column}, s.key, err)
		w.markTypeErrored(s)

		return
	}

	w.eachPair(node, s.key, func(key string, k, v *yaml.Node) bool {
		i := slices.IndexFunc(s.leaves, func(l leaf) bool { return l.key == key })
		if i < 0 {
			return false
		}

		if l := s.leaves[i]; l.item != nil {
			w.walkListLeafNullAtKey(l, k, v)
		} else {
			w.walkLeafNullAtKey(l.field, k, v)
		}

		return true
	})
}

func (w *walker) walkLeafNullAtKey(field string, k, v *yaml.Node) {
	switch {
	case isNull(v):
		w.positions[field] = position{line: k.Line, column: k.Column}
	case isString(v):
		w.positions[field] = position{line: v.Line, column: v.Column}
		w.values[field] = v.Value
	case v.Kind == yaml.AliasNode:
		w.addTypeError(position{line: v.Line, column: v.Column}, field, ErrAlias)
	default:
		w.addTypeError(position{line: v.Line, column: v.Column}, field, notString(v))
	}
}

// notString は、文字列でない値の誤りを返す。数や真偽値（18、true など）は、書いたままの形で引用符で囲むよう添える。
// YAML は 18.10 を数の 18.1 と読むので、版などの文字列は引用符が要る。
func notString(v *yaml.Node) error {
	if v.Kind != yaml.ScalarNode {
		return ErrNotString
	}

	return fmt.Errorf("%w; quote it like %q", ErrNotString, v.Value)
}

// walkListLeafNullAtKey は、文字列の列の値を読む。null の値（項目名だけ）は欠けとし、項目名の場所で返す。
// null の項目は空の文字列として渡し、domain に欠けとして返させる。型の誤りの項目も、項目の番号をずらさないよう空にして渡す。
func (w *walker) walkListLeafNullAtKey(l leaf, k, v *yaml.Node) {
	switch {
	case isNull(v):
		w.positions[l.field] = position{line: k.Line, column: k.Column}
	case v.Kind == yaml.SequenceNode:
		w.positions[l.field] = position{line: v.Line, column: v.Column}

		items := make([]string, len(v.Content))
		for i, item := range v.Content {
			field := l.item(i)
			pos := position{line: item.Line, column: item.Column}
			w.positions[field] = pos

			switch {
			case isNull(item):
			case isString(item):
				items[i] = item.Value
			case item.Kind == yaml.AliasNode:
				w.addTypeError(pos, field, ErrAlias)
			default:
				w.addTypeError(pos, field, notString(item))
			}
		}

		w.lists[l.field] = items

	case v.Kind == yaml.AliasNode:
		w.addTypeError(position{line: v.Line, column: v.Column}, l.field, ErrAlias)
	default:
		w.addTypeError(position{line: v.Line, column: v.Column}, l.field, ErrNotSequence)
	}
}

// walkSQLFlows は、SQL の動きの列を読む。項目が無いか null なら、SQL の動きは無い。
func (w *walker) walkSQLFlows(k, v *yaml.Node) {
	w.walkMappingList(sqlFlowList, k, v, func(n int) {
		w.sqlFlows = make([]domain.SQLFlowParams, n)
	}, w.walkSQLFlow)
}

var sqlFlowList = mappingList{
	field: domain.FieldSQLFlows,
	keys:  sqlFlowKeys,
	item:  domain.FieldSQLFlowItem,
	key:   domain.FieldSQLFlow,
}

// mappingList は、項目の並び（name: … など）を並べた列の項目。field が列、item(i) が i 番目、key(i, key) がその中の項目。
type mappingList struct {
	field string
	keys  []string
	item  func(i int) string
	key   func(i int, key string) string
}

// walkMappingList は、l の列を読む。項目が無いか null なら何もしない。列なら、項目の数を start に渡してから、
// 項目の並びを walkItem で 1 つずつ読む。型の誤りの項目も、後ろの項目の番号をずらさないよう、読まずに空の値のままにする。
func (w *walker) walkMappingList(
	l mappingList, k, v *yaml.Node, start func(n int), walkItem func(i int, item *yaml.Node),
) {
	w.positions[l.field] = position{line: k.Line, column: k.Column}

	switch {
	case isNull(v):
		return
	case v.Kind == yaml.AliasNode:
		w.addTypeError(position{line: v.Line, column: v.Column}, l.field, ErrAlias)

		return

	case v.Kind != yaml.SequenceNode:
		w.addTypeError(position{line: v.Line, column: v.Column}, l.field, ErrNotSequence)

		return
	}

	start(len(v.Content))

	for i, item := range v.Content {
		pos := position{line: item.Line, column: item.Column}
		for _, key := range l.keys {
			w.positions[l.key(i, key)] = pos
		}

		if item.Kind != yaml.MappingNode {
			err := ErrNotMapping
			if item.Kind == yaml.AliasNode {
				err = ErrAlias
			}

			w.add(pos, l.item(i), err)

			for _, key := range l.keys {
				w.typeErrored[l.key(i, key)] = true
			}

			continue
		}

		walkItem(i, item)
	}
}

// skipMergedKeys は、マージキー（<<）で書いたつもりの項目を、本体に書いていなくても、欠けた項目の誤りに重ねないようにする。
func (w *walker) skipMergedKeys(l mappingList, i int, item *yaml.Node, written map[string]bool) {
	merged := mergedKeys(item)
	for _, key := range l.keys {
		if !written[key] && merged[key] {
			w.typeErrored[l.key(i, key)] = true
		}
	}
}

var sqlFlowKeys = []string{
	domain.SQLFlowKeyName, domain.SQLFlowKeyVersion, domain.SQLFlowKeySQL, domain.SQLFlowKeyParams,
	domain.SQLFlowKeyRows,
}

func (w *walker) walkSQLFlow(i int, item *yaml.Node) {
	written := map[string]bool{}

	w.eachPair(item, domain.FieldSQLFlowItem(i), func(key string, k, v *yaml.Node) bool {
		switch key {
		case domain.SQLFlowKeyName, domain.SQLFlowKeyVersion, domain.SQLFlowKeySQL:
			w.walkLeafNullAtKey(domain.FieldSQLFlow(i, key), k, v)
		case domain.SQLFlowKeyParams:
			w.sqlFlows[i].Params = w.walkParams(i, k, v)
		case domain.SQLFlowKeyRows:
			w.sqlFlows[i].Rows = w.walkRows(domain.FieldSQLFlow(i, key), k, v)
		default:
			return false
		}

		written[key] = true

		return true
	})

	w.skipMergedKeys(sqlFlowList, i, item, written)

	w.sqlFlows[i].Name = w.values[domain.FieldSQLFlow(i, domain.SQLFlowKeyName)]
	w.sqlFlows[i].Version = w.values[domain.FieldSQLFlow(i, domain.SQLFlowKeyVersion)]
	w.sqlFlows[i].SQL = w.values[domain.FieldSQLFlow(i, domain.SQLFlowKeySQL)]
}

// paramTags は、パラメータに書ける値の型。null は SQL の NULL、ほかは書いたままの文字列を DB に渡す。
var paramTags = []string{"!!str", "!!int", "!!float", "!!bool", "!!timestamp"}

// walkParams は、パラメータの値の列を読む。null の項目は SQL の NULL にする。
// 型の誤りの項目も、パラメータの数をずらさないよう NULL にして渡す。
func (w *walker) walkParams(i int, k, v *yaml.Node) []domain.SQLParam {
	field := domain.FieldSQLFlow(i, domain.SQLFlowKeyParams)

	switch {
	case isNull(v):
		w.positions[field] = position{line: k.Line, column: k.Column}

		return nil

	case v.Kind == yaml.AliasNode:
		w.addTypeError(position{line: v.Line, column: v.Column}, field, ErrAlias)

		return nil

	case v.Kind != yaml.SequenceNode:
		w.addTypeError(position{line: v.Line, column: v.Column}, field, ErrNotSequence)

		return nil
	}

	w.positions[field] = position{line: k.Line, column: k.Column}

	params := make([]domain.SQLParam, len(v.Content))
	for j, item := range v.Content {
		pos := position{line: item.Line, column: item.Column}
		itemField := domain.FieldSQLFlowParam(i, j)
		w.positions[itemField] = pos

		params[j] = domain.SQLParamNull()

		switch {
		case isNull(item):
		case isNotFinite(item):
			w.addTypeError(pos, itemField, ErrParamNotFinite)
		case item.Kind == yaml.ScalarNode && slices.Contains(paramTags, item.ShortTag()):
			params[j] = domain.SQLParamText(item.Value)
		case item.Kind == yaml.AliasNode:
			w.addTypeError(pos, itemField, ErrAlias)
		default:
			w.addTypeError(pos, itemField, ErrNotParam)
		}
	}

	return params
}

func (w *walker) addTypeError(pos position, field string, err error) {
	w.typeErrored[field] = true
	w.add(pos, field, err)
}

func (w *walker) eachPair(m *yaml.Node, parent string, known func(key string, k, v *yaml.Node) bool) {
	seen := map[string]bool{}

	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		pos := position{line: k.Line, column: k.Column}

		if err := keyError(k); err != nil {
			w.add(pos, parent, err)

			continue
		}

		switch field := childField(parent, k.Value); {
		case seen[k.Value]:
			w.add(pos, field, ErrDuplicateField)
		case !known(k.Value, k, v):
			w.add(pos, field, ErrUnknownField)
		}

		seen[k.Value] = true
	}
}

func keyError(k *yaml.Node) error {
	switch {
	case k.Kind == yaml.AliasNode:
		return ErrAlias
	case k.ShortTag() == "!!merge":
		return ErrMergeKey
	case !isString(k):
		return ErrKeyNotString
	default:
		return nil
	}
}

// childField は、誤りに出す項目名を作る。英数字・_・- だけのキーはそのまま、
// それ以外のキーは、本物の項目と見分けられて1行に収まるよう、引用符付きのエスケープした形にする。
func childField(parent, key string) string {
	if !plainKey.MatchString(key) {
		key = strconv.Quote(key)
	}

	if parent == rootField {
		return key
	}

	return parent + "." + key
}

func (w *walker) addDomainErrorsSkippingTypeErrored(err error) {
	if err == nil {
		return
	}

	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) {
		w.add(position{line: 1, column: 1}, rootField, err)

		return
	}

	for _, e := range joined.Unwrap() {
		var fe *domain.FieldError
		if !errors.As(e, &fe) {
			w.add(position{line: 1, column: 1}, rootField, e)

			continue
		}

		// 型の誤りの項目は、空の値にして domain に渡したので、domain の誤りは型の誤りから来たもの。
		if w.typeErrored[fe.Field] {
			continue
		}

		w.add(w.positions[fe.Field], fe.Field, fe.Err)
	}
}

func (w *walker) markTypeErrored(sections ...section) {
	for _, s := range sections {
		for _, l := range s.leaves {
			w.typeErrored[l.field] = true
		}
	}
}

func (w *walker) add(pos position, field string, err error) {
	w.diagnostics = append(w.diagnostics, Diagnostic{
		Path:   w.path,
		Line:   pos.line,
		Column: pos.column,
		Field:  field,
		Err:    err,
	})
}

func isString(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str"
}

// mergedKeys は、マップ m のマージキー（<<）が持ち込むキーを返す。
// マージキーの値は、マップ・マップの別名・それらの列のどれでもよく、持ち込むマップの中のマージキーもたどる。
// 同じノードは1度だけたどり、別名がつくる輪や、同じ別名を何度も並べたものでも止まるようにする。
func mergedKeys(m *yaml.Node) map[string]bool {
	mk := mergeKeys{keys: map[string]bool{}, visited: map[*yaml.Node]bool{m: true}}
	mk.addMapping(m, false)

	return mk.keys
}

type mergeKeys struct {
	keys    map[string]bool
	visited map[*yaml.Node]bool
}

// addMapping は、マップ n のマージキーが持ち込むキーを足す。own なら n 自身のキーも足す。
func (mk *mergeKeys) addMapping(n *yaml.Node, own bool) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i]; k.ShortTag() == "!!merge" {
			mk.addMerged(n.Content[i+1])
		} else if own && isString(k) {
			mk.keys[k.Value] = true
		}
	}
}

// addMerged は、マージキーの値 n が持ち込むキーを足す。
func (mk *mergeKeys) addMerged(n *yaml.Node) {
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}

	if n == nil || mk.visited[n] {
		return
	}

	mk.visited[n] = true

	if n.Kind == yaml.SequenceNode {
		for _, item := range n.Content {
			mk.addMerged(item)
		}
	}

	if n.Kind == yaml.MappingNode {
		mk.addMapping(n, true)
	}
}

func isNull(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}

// isNotFinite は、YAML が無限大か NaN の数として読む値（.inf・-.Inf・.NaN など）かを返す。
func isNotFinite(n *yaml.Node) bool {
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!float" {
		return false
	}

	var f float64
	if err := n.Decode(&f); err != nil {
		return false
	}

	return math.IsInf(f, 0) || math.IsNaN(f)
}
