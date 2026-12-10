package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// 読むのは、つないだ DB（DATABASE()）のものだけ。MySQL の DB は PostgreSQL のスキーマに当たるが、作業用の DB の名前は
// 毎回違うので、スキーマ（名前空間）は空にし、ビューの定義からも DB 名を除く。
const (
	userTables = `
SELECT TABLE_NAME, TABLE_TYPE, TABLE_COMMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE()`

	userViews = `
SELECT TABLE_NAME, VIEW_DEFINITION FROM information_schema.VIEWS WHERE TABLE_SCHEMA = DATABASE()`

	userColumns = `
SELECT TABLE_NAME, ORDINAL_POSITION, COLUMN_NAME, COLUMN_TYPE, DATA_TYPE, IS_NULLABLE, COLUMN_DEFAULT, EXTRA,
       COLUMN_COMMENT
FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE()`

	// userIndexes は、索引のキーを、索引の中の順に読む。主キーと UNIQUE の制約も、MySQL では索引として入る。
	userIndexes = `
SELECT TABLE_NAME, INDEX_NAME, NON_UNIQUE, INDEX_TYPE, COLUMN_NAME, SUB_PART, COLLATION, EXPRESSION
FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE()
ORDER BY TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX`

	// userForeignKeys は、外部キーの列を、外部キーの中の順に読む。ほかの DB のテーブルを指すものは、スキーマに無いので読まない。
	userForeignKeys = `
SELECT k.TABLE_NAME, k.CONSTRAINT_NAME, k.COLUMN_NAME, k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME,
       r.UPDATE_RULE, r.DELETE_RULE
FROM information_schema.KEY_COLUMN_USAGE k
JOIN information_schema.REFERENTIAL_CONSTRAINTS r
  ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.TABLE_NAME = k.TABLE_NAME
 AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME
WHERE k.TABLE_SCHEMA = DATABASE() AND k.REFERENCED_TABLE_SCHEMA = DATABASE()
ORDER BY k.TABLE_NAME, k.CONSTRAINT_NAME, k.ORDINAL_POSITION`

	userChecks = `
SELECT t.TABLE_NAME, t.CONSTRAINT_NAME, c.CHECK_CLAUSE, t.ENFORCED
FROM information_schema.TABLE_CONSTRAINTS t
JOIN information_schema.CHECK_CONSTRAINTS c
  ON c.CONSTRAINT_SCHEMA = t.CONSTRAINT_SCHEMA AND c.CONSTRAINT_NAME = t.CONSTRAINT_NAME
WHERE t.TABLE_SCHEMA = DATABASE() AND t.CONSTRAINT_TYPE = 'CHECK'`

	userTriggers = `
SELECT EVENT_OBJECT_TABLE, TRIGGER_NAME, ACTION_TIMING, EVENT_MANIPULATION, ACTION_STATEMENT
FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = DATABASE()`

	userRoutines = `
SELECT ROUTINE_NAME, ROUTINE_TYPE FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = DATABASE()`

	// routineParameters は、関数と手続きの引数を順に読む。関数の戻り値（ORDINAL_POSITION 0）は読まない。
	routineParameters = `
SELECT SPECIFIC_NAME, ROUTINE_TYPE, coalesce(PARAMETER_MODE, ''), PARAMETER_NAME, DTD_IDENTIFIER
FROM information_schema.PARAMETERS WHERE SPECIFIC_SCHEMA = DATABASE() AND ORDINAL_POSITION > 0
ORDER BY SPECIFIC_NAME, ROUTINE_TYPE, ORDINAL_POSITION`
)

// ErrNoDefinition は、関数か手続きの定義を読めないことを表す。定義を見る権限が無いと、MySQL は定義を空で返す。
var ErrNoDefinition = errors.New("mysql: cannot read the definition (the user may lack the privilege to see it)")

// definer は、SHOW CREATE の DEFINER 句。つないだ利用者で変わるので、定義から除く。
var definer = regexp.MustCompile("DEFINER=`(?:[^`]|``)*`@`(?:[^`]|``)*` ")

// numericTypes は、既定値を引用符で囲まずに書く型（information_schema.COLUMNS の DATA_TYPE）。
var numericTypes = []string{
	"tinyint", "smallint", "mediumint", "int", "bigint", "decimal", "float", "double", "bit",
}

var _ usecase.SchemaReader = (*CatalogReader)(nil)

// CatalogReader は、MySQL の information_schema から今のスキーマを読む。
type CatalogReader struct{}

// NewCatalogReader は CatalogReader を作る。
func NewCatalogReader() *CatalogReader {
	return &CatalogReader{}
}

// Read は url の DB につなぎ、information_schema からスキーマを読む。読む間にほかの接続が DDL を流さないことを前提にする
// （erv は自分で作った作業用の DB を読む）。MySQL の information_schema はトランザクションで止まった姿を返さないため。
func (*CatalogReader) Read(ctx context.Context, url domain.DatabaseURL) (domain.Schema, error) {
	db, err := open(url)
	if err != nil {
		return domain.Schema{}, err
	}

	defer func() { _ = db.Close() }()

	conn, err := db.Conn(ctx)
	if err != nil {
		return domain.Schema{}, fmt.Errorf("mysql: connect to %s: %w", url, err)
	}

	defer func() { _ = conn.Close() }()

	c := catalog{conn: conn, database: url.DatabaseName(), tables: map[string]*domain.TableParams{}}

	params, err := c.read(ctx)
	if err != nil {
		return domain.Schema{}, fmt.Errorf("mysql: %s: read catalog: %w", url, err)
	}

	schema, err := domain.NewSchema(params)
	if err != nil {
		return domain.Schema{}, fmt.Errorf("mysql: %s: read catalog: %w", url, err)
	}

	return schema, nil
}

// catalog は、1 つの DB の information_schema を読む途中のもの。テーブルは名前で引く。
type catalog struct {
	conn     *sql.Conn
	database string
	tables   map[string]*domain.TableParams
	names    []string
}

func (c *catalog) read(ctx context.Context) (domain.SchemaParams, error) {
	for _, read := range []func(context.Context) error{
		c.readTables, c.readViews, c.readColumns, c.readIndexes, c.readForeignKeys, c.readChecks, c.readTriggers,
	} {
		if err := read(ctx); err != nil {
			return domain.SchemaParams{}, err
		}
	}

	var p domain.SchemaParams
	for _, name := range c.names {
		p.Tables = append(p.Tables, *c.tables[name])
	}

	functions, err := c.readRoutines(ctx)
	if err != nil {
		return domain.SchemaParams{}, err
	}

	p.Functions = functions

	return p, nil
}

func (c *catalog) readTables(ctx context.Context) error {
	var name, kind, comment string

	return c.each(ctx, "tables", userTables, []any{&name, &kind, &comment}, func() error {
		t := &domain.TableParams{Name: name, Kind: domain.TableKindTable, Comment: comment}
		if kind == "VIEW" {
			// ビューの TABLE_COMMENT は、いつも VIEW。
			t.Kind, t.Comment = domain.TableKindView, ""
		}

		c.tables[name] = t
		c.names = append(c.names, name)

		return nil
	})
}

// readViews は、ビューの定義を読む。MySQL は定義の名前を DB 名で修飾して返すので、作業用の DB の名前を除く。
func (c *catalog) readViews(ctx context.Context) error {
	var name, definition string

	qualifier := quoteIdentifier(c.database) + "."

	return c.each(ctx, "views", userViews, []any{&name, &definition}, func() error {
		if t := c.tables[name]; t != nil {
			t.Definition = strings.ReplaceAll(definition, qualifier, "")
		}

		return nil
	})
}

// readColumns は列を読む。列の番号は位置（ORDINAL_POSITION）で、MySQL には名前を変えても変わらない番号が無い。
// ビューの列の既定値は、元のテーブルのものなので読まない。
func (c *catalog) readColumns(ctx context.Context) error {
	var (
		table, name, columnType, dataType, nullable, extra, comment string
		number                                                      int
		value                                                       sql.NullString
	)

	scans := []any{&table, &number, &name, &columnType, &dataType, &nullable, &value, &extra, &comment}

	return c.each(ctx, "columns", userColumns, scans, func() error {
		t := c.tables[table]
		if t == nil {
			return nil
		}

		col := domain.ColumnParams{
			Number:  number,
			Name:    name,
			Type:    columnType,
			NotNull: nullable == "NO",
			Comment: comment,
		}
		if t.Kind == domain.TableKindTable && value.Valid {
			col.Default = columnDefault(value.String, dataType, extra)
		}

		t.Columns = append(t.Columns, col)

		return nil
	})
}

// columnDefault は、既定値を SHOW CREATE TABLE と同じ形にする。式（DEFAULT_GENERATED）はそのまま、ただし
// CURRENT_TIMESTAMP 以外の式は括弧で囲む。値は、数の型ならそのまま、ほかは引用符で囲む。
func columnDefault(value, dataType, extra string) string {
	switch {
	case strings.Contains(extra, "DEFAULT_GENERATED"):
		if strings.HasPrefix(strings.ToUpper(value), "CURRENT_TIMESTAMP") {
			return value
		}

		return "(" + value + ")"

	case slices.Contains(numericTypes, dataType):
		return value
	default:
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	}
}

// indexKey は、索引のキー 1 つ。
type indexKey struct {
	column     string
	prefix     sql.NullInt64
	descending bool
	expression string
}

// String は、キーを索引の定義の形（`列`(長さ) DESC や (式)）にする。
func (k indexKey) String() string {
	// 式は、SHOW CREATE TABLE と同じく括弧で囲む。information_schema は、式によって括弧を付けたり付けなかったりする。
	s := "(" + k.expression + ")"
	if k.column != "" {
		s = quoteIdentifier(k.column)
	}

	if k.prefix.Valid {
		s += fmt.Sprintf("(%d)", k.prefix.Int64)
	}

	if k.descending {
		s += " DESC"
	}

	return s
}

// readIndexes は索引を読む。主キー（PRIMARY）と、キーが列だけの UNIQUE の索引は、制約にする。MySQL では UNIQUE の
// 制約と UNIQUE の索引は同じもので、information_schema.TABLE_CONSTRAINTS もどちらも UNIQUE の制約として示す。
// 外部キーのために MySQL が作った索引は、DB にある索引なので索引として読む。
func (c *catalog) readIndexes(ctx context.Context) error {
	type index struct {
		table, name, kind string
		unique            bool
		keys              []indexKey
	}

	var (
		indexes             []*index
		table, name, kind   string
		nonUnique           int
		column, order, expr sql.NullString
		prefix              sql.NullInt64
	)

	scans := []any{&table, &name, &nonUnique, &kind, &column, &prefix, &order, &expr}

	err := c.each(ctx, "indexes", userIndexes, scans, func() error {
		if n := len(indexes); n == 0 || indexes[n-1].table != table || indexes[n-1].name != name {
			indexes = append(indexes, &index{table: table, name: name, kind: kind, unique: nonUnique == 0})
		}

		i := indexes[len(indexes)-1]
		i.keys = append(i.keys, indexKey{
			column: column.String, prefix: prefix, descending: order.String == "D", expression: expr.String,
		})

		return nil
	})
	if err != nil {
		return err
	}

	for _, i := range indexes {
		if t := c.tables[i.table]; t != nil {
			addIndex(t, i.name, i.kind, i.unique, i.keys)
		}
	}

	return nil
}

// addIndex は、索引 1 つを、制約か索引として t に入れる。
func addIndex(t *domain.TableParams, name, kind string, unique bool, keys []indexKey) {
	columns := make([]string, 0, len(keys))
	parts := make([]string, 0, len(keys))

	for _, k := range keys {
		columns = append(columns, k.column)
		parts = append(parts, k.String())
	}

	list := "(" + strings.Join(parts, ", ") + ")"
	onlyColumns := !slices.Contains(columns, "")

	switch {
	case name == "PRIMARY":
		t.Constraints = append(t.Constraints, domain.ConstraintParams{
			Name: name, Kind: domain.ConstraintKindPrimaryKey, Columns: columns, Definition: "PRIMARY KEY " + list,
		})

	case unique && onlyColumns:
		t.Constraints = append(t.Constraints, domain.ConstraintParams{
			Name: name, Kind: domain.ConstraintKindUnique, Columns: columns, Definition: "UNIQUE " + list,
		})

	default:
		ik := make([]domain.IndexKeyParams, 0, len(keys))
		for _, k := range keys {
			ik = append(ik, domain.IndexKeyParams{Column: k.column, Expression: k.expression})
		}

		head := "CREATE INDEX "

		switch {
		case kind == "FULLTEXT" || kind == "SPATIAL":
			head = "CREATE " + kind + " INDEX "
		case unique:
			head = "CREATE UNIQUE INDEX "
		}

		using := ""
		if kind == "HASH" {
			using = " USING HASH"
		}

		t.Indexes = append(t.Indexes, domain.IndexParams{
			Name: name, Unique: unique, Keys: ik,
			Definition: head + quoteIdentifier(name) + " ON " + quoteIdentifier(t.Name) + " " + list + using,
		})
	}
}

// readForeignKeys は外部キーを読む。ON DELETE・ON UPDATE は、既定の NO ACTION でなければ定義に書く。
func (c *catalog) readForeignKeys(ctx context.Context) error {
	var (
		keys                                               []*domain.ConstraintParams
		owners                                             []string
		rules                                              []string
		table, name, column, refTable, refColumn, upd, del string
	)

	scans := []any{&table, &name, &column, &refTable, &refColumn, &upd, &del}

	err := c.each(ctx, "foreign keys", userForeignKeys, scans, func() error {
		if n := len(keys); n == 0 || owners[n-1] != table || keys[n-1].Name != name {
			keys = append(keys, &domain.ConstraintParams{
				Name: name, Kind: domain.ConstraintKindForeignKey, ReferencedTable: refTable,
			})
			owners = append(owners, table)
			rules = append(rules, referentialAction("DELETE", del)+referentialAction("UPDATE", upd))
		}

		k := keys[len(keys)-1]
		k.Columns = append(k.Columns, column)
		k.ReferencedColumns = append(k.ReferencedColumns, refColumn)

		return nil
	})
	if err != nil {
		return err
	}

	for i, k := range keys {
		t := c.tables[owners[i]]
		if t == nil || c.tables[k.ReferencedTable] == nil {
			continue
		}

		k.Definition = "FOREIGN KEY " + quotedList(k.Columns) + " REFERENCES " + quoteIdentifier(k.ReferencedTable) +
			" " + quotedList(k.ReferencedColumns) + rules[i]
		t.Constraints = append(t.Constraints, *k)
	}

	return nil
}

func referentialAction(event, rule string) string {
	if rule == "NO ACTION" {
		return ""
	}

	return " ON " + event + " " + rule
}

func quotedList(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		quoted = append(quoted, quoteIdentifier(n))
	}

	return "(" + strings.Join(quoted, ", ") + ")"
}

// readChecks は CHECK を読む。MySQL は CHECK が使う列を示さないので、列は空にする。
func (c *catalog) readChecks(ctx context.Context) error {
	var table, name, clause, enforced string

	return c.each(ctx, "checks", userChecks, []any{&table, &name, &clause, &enforced}, func() error {
		t := c.tables[table]
		if t == nil {
			return nil
		}

		definition := "CHECK " + clause
		if enforced == "NO" {
			definition += " NOT ENFORCED"
		}

		t.Constraints = append(t.Constraints, domain.ConstraintParams{
			Name: name, Kind: domain.ConstraintKindCheck, Definition: definition,
		})

		return nil
	})
}

func (c *catalog) readTriggers(ctx context.Context) error {
	var table, name, timing, event, statement string

	return c.each(ctx, "triggers", userTriggers, []any{&table, &name, &timing, &event, &statement}, func() error {
		t := c.tables[table]
		if t == nil {
			return nil
		}

		t.Triggers = append(t.Triggers, domain.TriggerParams{
			Name: name,
			Definition: "CREATE TRIGGER " + quoteIdentifier(name) + " " + timing + " " + event + " ON " +
				quoteIdentifier(table) + " FOR EACH ROW " + statement,
		})

		return nil
	})
}

// readRoutines は、関数と手続きを読む。引数は「[IN|OUT|INOUT ]<名前> <型>」をカンマでつなぐ（関数は向きを持たない）。
// 定義は SHOW CREATE FUNCTION・PROCEDURE のもので、DEFINER 句を除く。
func (c *catalog) readRoutines(ctx context.Context) ([]domain.FunctionParams, error) {
	type routine struct{ name, kind string }

	var (
		routines   []routine
		name, kind string
	)

	err := c.each(ctx, "routines", userRoutines, []any{&name, &kind}, func() error {
		routines = append(routines, routine{name: name, kind: kind})

		return nil
	})
	if err != nil {
		return nil, err
	}

	args := map[routine][]string{}

	var mode, param, typ string

	err = c.each(ctx, "parameters", routineParameters, []any{&name, &kind, &mode, &param, &typ}, func() error {
		r := routine{name: name, kind: kind}
		// 関数の引数の向きは、いつも IN で、書けないので出さない。
		if kind == "FUNCTION" {
			mode = ""
		}

		args[r] = append(args[r], strings.TrimSpace(mode+" "+param+" "+typ))

		return nil
	})
	if err != nil {
		return nil, err
	}

	functions := make([]domain.FunctionParams, 0, len(routines))

	for _, r := range routines {
		definition, err := c.showCreate(ctx, r.kind, r.name)
		if err != nil {
			return nil, err
		}

		functions = append(functions, domain.FunctionParams{
			Name: r.name, Arguments: strings.Join(args[r], ", "), Definition: definition,
		})
	}

	return functions, nil
}

// showCreate は、SHOW CREATE FUNCTION・PROCEDURE の定義を、DEFINER 句を除いて返す。
// 結果の列の数は種類で違うので、列の名前で選ぶ。
func (c *catalog) showCreate(ctx context.Context, kind, name string) (string, error) {
	rows, err := c.conn.QueryContext(ctx, "SHOW CREATE "+kind+" "+quoteIdentifier(name))
	if err != nil {
		return "", fmt.Errorf("show create %s %s: %w", kind, name, err)
	}

	defer func() { _ = rows.Close() }()

	columns, err := rows.Columns()
	if err != nil {
		return "", fmt.Errorf("show create %s %s: %w", kind, name, err)
	}

	values := make([]sql.NullString, len(columns))
	scans := make([]any, len(columns))

	for i := range values {
		scans[i] = &values[i]
	}

	if !rows.Next() {
		return "", fmt.Errorf("show create %s %s: no rows: %w", kind, name, rows.Err())
	}

	if err := rows.Scan(scans...); err != nil {
		return "", fmt.Errorf("show create %s %s: %w", kind, name, err)
	}

	i := slices.Index(columns, "Create "+strings.ToUpper(kind[:1])+strings.ToLower(kind[1:]))
	if i < 0 || !values[i].Valid {
		return "", fmt.Errorf("show create %s %s: %w", kind, name, ErrNoDefinition)
	}

	return definer.ReplaceAllString(values[i].String, ""), nil
}

// each は query を流し、行ごとに scans へ読んでから fn を呼ぶ。
func (c *catalog) each(ctx context.Context, what, query string, scans []any, fn func() error) error {
	rows, err := c.conn.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("%s: query: %w", what, err)
	}

	defer func() { _ = rows.Close() }()

	for rows.Next() {
		if err := rows.Scan(scans...); err != nil {
			return fmt.Errorf("%s: scan: %w", what, err)
		}

		if err := fn(); err != nil {
			return err
		}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}

	return nil
}
