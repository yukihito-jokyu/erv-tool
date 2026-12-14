package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// relationFilter は、読むテーブルとビューを選ぶ。システムのスキーマ（pg_catalog・information_schema・pg_toast など、
// pg_ で始まるもの。利用者は pg_ で始まるスキーマを作れない）と、拡張が入れたものは除く。
// 外部テーブル（relkind f）と、索引・シーケンス・複合型は、テーブルとしては読まない（シーケンスは userSequences で読む）。
// 列・制約・索引・トリガーも、この表のものだけを読む。
const relationFilter = `
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm')
  AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'
  AND NOT EXISTS (SELECT 1 FROM pg_depend d
                  WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')`

const userRelations = `
SELECT c.oid, n.nspname, c.relname, c.relkind::text,
       coalesce(obj_description(c.oid, 'pg_class'), ''),
       CASE WHEN c.relkind IN ('v', 'm') THEN pg_get_viewdef(c.oid, true) ELSE '' END,
       c.relpersistence = 'u'` + relationFilter

const relationOids = `SELECT c.oid` + relationFilter

// parentsOf は、パーティションと継承の親を、INHERITS に書いた順（inhseqno）に読む。
// pg_inherits には索引の親子も入るが、読むテーブルどうしのものだけを読む。読まない表（拡張が入れた表など）の親は、
// スキーマに無いので含めない。
const parentsOf = `
SELECT inh.inhrelid, c.relispartition, pn.nspname, pc.relname
FROM pg_inherits inh
JOIN pg_class c ON c.oid = inh.inhrelid
JOIN pg_class pc ON pc.oid = inh.inhparent
JOIN pg_namespace pn ON pn.oid = pc.relnamespace
WHERE inh.inhrelid IN (` + relationOids + `) AND inh.inhparent IN (` + relationOids + `)
ORDER BY inh.inhrelid, inh.inhseqno`

// columnsOf は、テーブルの列を読む。消した列（attisdropped）とシステムの列（attnum が 0 以下）は除く。
// 生成列の式も pg_attrdef に入るが、既定値ではないので既定値にしない。
// NOT NULL は検証したものだけにする。PostgreSQL 18 の NOT NULL NOT VALID は、NULL の行が残っていても attnotnull が真になり、
// 検証していないことは pg_constraint（contype n）の convalidated にだけ出る。17 までは contype n が無いので attnotnull のまま。
// 親から写した列は、子が自分で定義していない列（NOT attislocal）で、読む親に同じ名前の列があるもの。パーティションは、ATTACH した
// 子の列も NOT attislocal になる。継承で子も同じ列を書いたもの（INHERITS と同時か、後から INHERIT したもの）は、子の列とする。
const columnsOf = `
SELECT a.attrelid, a.attnum, a.attname, format_type(a.atttypid, a.atttypmod),
       a.attnotnull AND NOT EXISTS (SELECT 1 FROM pg_constraint nn
                                    WHERE nn.conrelid = a.attrelid AND nn.contype = 'n'
                                      AND nn.conkey[1] = a.attnum AND NOT nn.convalidated),
       CASE WHEN a.attgenerated = '' THEN coalesce(pg_get_expr(ad.adbin, ad.adrelid, true), '') ELSE '' END,
       coalesce(col_description(a.attrelid, a.attnum), ''),
       NOT a.attislocal AND EXISTS (SELECT 1 FROM pg_inherits inh
                                    JOIN pg_attribute pa ON pa.attrelid = inh.inhparent AND pa.attname = a.attname
                                    WHERE inh.inhrelid = a.attrelid AND NOT pa.attisdropped
                                      AND inh.inhparent IN (` + relationOids + `))
FROM pg_attribute a
LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
WHERE a.attrelid IN (` + relationOids + `) AND a.attnum > 0 AND NOT a.attisdropped`

// constraintsOf は、主キー・UNIQUE・外部キー・CHECK を読む。NOT NULL（PostgreSQL 18 から contype n）は列で持つので読まない。
// CHECK はシステムの列（tableoid など。attnum が負）や行全体（attnum 0）も参照できるが、列として読まないので、制約の列から除く。
// パーティションにした表を指す外部キーは、パーティションごとの子の制約を同じ表に同じ名前で作るので、子は除く。
// 読まない表（拡張が入れた表など）を指す外部キーも、指す先がスキーマに無いので除く。
// 排他制約（contype x）は制約に入れず、それが作る索引を索引として読む。
// 外部キーの PERIOD（期間付きの外部キー）は、PostgreSQL 18 で足された conperiod で見る。17 までは列が無いので、行を JSON にして
// 読み、無ければ偽にする。主キー・UNIQUE の WITHOUT OVERLAPS も conperiod が真になるが、同じ値の行は範囲が重なって
// 入らず、ふつうの一意のキーと同じに読めるので、印を付けない。
// 確かめられていない外部キーは、NOT VALID（convalidated が偽）か、PostgreSQL 18 で足された NOT ENFORCED（conenforced が偽）の
// もの。conenforced も 17 までは列が無いので、行を JSON にして読み、無ければ真（確かめる）にする。
// 親から写した制約は、パーティションで親の制約から作られたもの（conparentid）か、子が自分で定義していない継承の
// CHECK（NOT conislocal）で、親の制約の表を読むもの。ATTACH で親の制約に付け替わった子の制約も、写したものとする。
const constraintsOf = `
SELECT con.conrelid, con.conname, con.contype::text,
       ARRAY(SELECT a.attname::text FROM unnest(con.conkey) WITH ORDINALITY AS k(num, ord)
             JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.num
             WHERE k.num > 0 ORDER BY k.ord),
       coalesce(fn.nspname, ''), coalesce(fc.relname, ''),
       ARRAY(SELECT a.attname::text FROM unnest(con.confkey) WITH ORDINALITY AS k(num, ord)
             JOIN pg_attribute a ON a.attrelid = con.confrelid AND a.attnum = k.num ORDER BY k.ord),
       con.contype = 'f' AND coalesce((to_jsonb(con) ->> 'conperiod')::boolean, false),
       con.contype = 'f' AND (NOT con.convalidated OR NOT coalesce((to_jsonb(con) ->> 'conenforced')::boolean, true)),
       pg_get_constraintdef(con.oid, true),
       EXISTS (SELECT 1 FROM pg_constraint pc
               WHERE pc.oid = con.conparentid AND pc.conrelid IN (` + relationOids + `))
       OR (NOT con.conislocal
           AND EXISTS (SELECT 1 FROM pg_inherits inh
                       JOIN pg_constraint pc ON pc.conrelid = inh.inhparent AND pc.conname = con.conname
                       WHERE inh.inhrelid = con.conrelid AND inh.inhparent IN (` + relationOids + `)))
FROM pg_constraint con
LEFT JOIN pg_class fc ON fc.oid = con.confrelid
LEFT JOIN pg_namespace fn ON fn.oid = fc.relnamespace
WHERE con.conrelid IN (` + relationOids + `) AND con.contype IN ('p', 'u', 'f', 'c')
  AND (con.confrelid = 0 OR con.confrelid IN (` + relationOids + `))
  AND NOT EXISTS (SELECT 1 FROM pg_constraint parent
                  WHERE parent.oid = con.conparentid AND parent.conrelid = con.conrelid)`

// indexesOf は索引を読む。主キー・UNIQUE が作る索引は、制約で表すので除く。
// キーは、列（indkey が列の番号）と式（indkey が 0）を、同じ長さの 2 つの配列で返す。列は引用符を付けない attname で、
// 式は pg_get_indexdef の形で返す（pg_get_indexdef は列の名前にも引用符を付けるので、列には使わない）。INCLUDE の列は読まない。
// 親から写した索引は、pg_inherits に親の索引があり、その表を読むもの。子だけで作った索引が、親の索引に付け替わったものも含む。
const indexesOf = `
SELECT i.indrelid, ic.relname, i.indisunique, i.indpred IS NOT NULL,
       ARRAY(SELECT coalesce(a.attname::text, '') FROM generate_series(1, i.indnkeyatts) AS k
             LEFT JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = i.indkey[k - 1] ORDER BY k),
       ARRAY(SELECT CASE WHEN i.indkey[k - 1] = 0 THEN pg_get_indexdef(i.indexrelid, k, true) ELSE '' END
             FROM generate_series(1, i.indnkeyatts) AS k ORDER BY k),
       pg_get_indexdef(i.indexrelid),
       EXISTS (SELECT 1 FROM pg_inherits inh
               JOIN pg_index pi ON pi.indexrelid = inh.inhparent
               WHERE inh.inhrelid = i.indexrelid AND pi.indrelid IN (` + relationOids + `))
FROM pg_index i
JOIN pg_class ic ON ic.oid = i.indexrelid
WHERE i.indrelid IN (` + relationOids + `)
  AND NOT EXISTS (SELECT 1 FROM pg_constraint con
                  WHERE con.conindid = i.indexrelid AND con.contype IN ('p', 'u'))`

// triggersOf はトリガーを読む。外部キーなどのために DB が作るトリガー（tgisinternal）は除く。
// パーティションにした表のトリガーは、パーティションごとに写される（tgparentid が親のトリガー）。写したものは、親のトリガーの
// 表を読むときは除き、親にだけ出す。親の表を読まないとき（拡張が入れた表など）は、写したものを子のトリガーとして出す。
// 多段のパーティションでは、読む表のうち一番上のものに出る。
// 写したものを 14 は tgisinternal にし、15 からはしない。版に依らず同じに読むよう、tgisinternal の写したものも見る。
// ただし、外部キーや遅らせる UNIQUE のために DB が作るトリガーも写されるので、制約のトリガー（contype t）でない制約の
// ものは除く。
// 動くかどうか（tgenabled）は pg_get_triggerdef に出ないので、別に読む。パーティションに写したトリガーは、子だけを
// DISABLE しても、親のものだけを読むので変わらない。
const triggersOf = `
SELECT t.tgrelid, t.tgname, pg_get_triggerdef(t.oid, true), t.tgenabled::text
FROM pg_trigger t
WHERE t.tgrelid IN (` + relationOids + `)
  AND (NOT t.tgisinternal
       OR (t.tgparentid <> 0 AND NOT EXISTS (SELECT 1 FROM pg_constraint tc
                                             WHERE tc.oid = t.tgconstraint AND tc.contype <> 't')))
  AND NOT EXISTS (SELECT 1 FROM pg_trigger parent
                  WHERE parent.oid = t.tgparentid AND parent.tgrelid IN (` + relationOids + `))`

// userEnums は列挙型を読む。値は型の中の順（enumsortorder。ADD VALUE … BEFORE で途中に入れたものも、その位置）に並べる。
// 拡張が入れたものは除く。
const userEnums = `
SELECT n.nspname, t.typname,
       ARRAY(SELECT e.enumlabel::text FROM pg_enum e WHERE e.enumtypid = t.oid ORDER BY e.enumsortorder)
FROM pg_type t
JOIN pg_namespace n ON n.oid = t.typnamespace
WHERE t.typtype = 'e'
  AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'
  AND NOT EXISTS (SELECT 1 FROM pg_depend d
                  WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype = 'e')`

// userSequences はシーケンスを、内部の番号（oid）とともに読む。serial と IDENTITY の列のものも、定義を変えられるので読み、
// 持つ列のテーブル（スキーマ付き）と列の名前と内部の番号を読む（pg_depend で列に、serial と OWNED BY は deptype a、
// IDENTITY は i でつながる。持つ列は 1 つまで）。
// 定義は ALTER SEQUENCE で変えられるもの（型・開始・増分・最小・最大・キャッシュ・循環）だけにし、今の値（last_value）は
// INSERT や setval で動くデータなので読まない。拡張が入れたものは除く。
const userSequences = `
SELECT c.oid, n.nspname, c.relname,
       'AS ' || format_type(s.seqtypid, NULL) || ' START WITH ' || s.seqstart || ' INCREMENT BY ' || s.seqincrement
       || ' MINVALUE ' || s.seqmin || ' MAXVALUE ' || s.seqmax || ' CACHE ' || s.seqcache
       || CASE WHEN s.seqcycle THEN ' CYCLE' ELSE ' NO CYCLE' END,
       coalesce(o.nspname, ''), coalesce(o.relname, ''), coalesce(o.attname, ''),
       coalesce(o.refobjid, 0::oid), coalesce(o.refobjsubid, 0)
FROM pg_sequence s
JOIN pg_class c ON c.oid = s.seqrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN LATERAL (
  SELECT rn.nspname, rc.relname, a.attname, d.refobjid, d.refobjsubid
  FROM pg_depend d
  JOIN pg_class rc ON rc.oid = d.refobjid
  JOIN pg_namespace rn ON rn.oid = rc.relnamespace
  JOIN pg_attribute a ON a.attrelid = d.refobjid AND a.attnum = d.refobjsubid
  WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.refclassid = 'pg_class'::regclass
    AND d.refobjsubid > 0 AND d.deptype IN ('a', 'i')
  ORDER BY d.deptype, d.refobjid, d.refobjsubid
  LIMIT 1) o ON true
WHERE n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'
  AND NOT EXISTS (SELECT 1 FROM pg_depend d
                  WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')`

// userFunctions は、関数とプロシージャを読む。集約・ウィンドウ関数は pg_get_functiondef が定義を返せないので読まない。
const userFunctions = `
SELECT n.nspname, p.proname, pg_get_function_identity_arguments(p.oid), pg_get_functiondef(p.oid)
FROM pg_proc p
JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE p.prokind IN ('f', 'p')
  AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'
  AND NOT EXISTS (SELECT 1 FROM pg_depend d
                  WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')`

// userExtensions は拡張を読む。どの DB にもある plpgsql は pg_catalog に入るので、システムのスキーマとして除かれる。
const userExtensions = `
SELECT e.extname, e.extversion, n.nspname
FROM pg_extension e
JOIN pg_namespace n ON n.oid = e.extnamespace
WHERE n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'`

const (
	// untranslatableCharacter と characterNotInRepertoire は、DB の文字を UTF-8 に変換できなかったときの SQLSTATE。
	untranslatableCharacter  = "22P05"
	characterNotInRepertoire = "22021"
)

var _ usecase.SchemaReader = (*CatalogReader)(nil)

// CatalogReader は、PostgreSQL のカタログから今のスキーマを読む。
type CatalogReader struct{}

// NewCatalogReader は CatalogReader を作る。
func NewCatalogReader() *CatalogReader {
	return &CatalogReader{}
}

// Read は url の DB につなぎ、カタログからスキーマを読む。
// 読む間にほかの接続が DDL を流さないことを前提にする（erv は自分で作った作業用の DB を読む）。
// 1 つの読み取り専用のトランザクション（REPEATABLE READ）で読むが、pg_get_*def などは最新のカタログを見るので、
// 読む間に DDL が流れると、食い違ったスキーマになるか、消えた表を開けずに誤りになる。
// search_path を pg_catalog だけにして、型や外部キーの指す先などの名前を、いつもスキーマ付きの同じ形で受け取る。
// client_encoding は、読む間だけ readEncoding で決めたものにする。UTF-8 に変換できない文字があれば、DB の文字コードを付けた誤りにする。
func (*CatalogReader) Read(ctx context.Context, url domain.DatabaseURL) (domain.Schema, error) {
	conn, err := connect(ctx, url)
	if err != nil {
		return domain.Schema{}, err
	}

	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()

	var params domain.SchemaParams

	encoding := conn.PgConn().ParameterStatus("server_encoding")

	err = pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			if _, execErr := tx.Exec(ctx, "SET LOCAL search_path = pg_catalog"); execErr != nil {
				return fmt.Errorf("set search_path: %w", execErr)
			}

			setEncoding := "SET LOCAL client_encoding = '" + readEncoding(encoding) + "'"
			if _, execErr := tx.Exec(ctx, setEncoding); execErr != nil {
				return fmt.Errorf("set client_encoding: %w", execErr)
			}

			var readErr error

			params, readErr = readCatalog(ctx, tx)

			return readErr
		})

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == untranslatableCharacter || pgErr.Code == characterNotInRepertoire) {
		return domain.Schema{}, fmt.Errorf(
			"postgres: %s: read catalog: the database encoding %s has characters that cannot be converted to UTF-8: %w",
			url, encoding, err)
	}

	if err != nil {
		return domain.Schema{}, fmt.Errorf("postgres: %s: read catalog: %w", url, err)
	}

	schema, err := domain.NewSchema(params)
	if err != nil {
		return domain.Schema{}, fmt.Errorf("postgres: %s: read catalog: %w", url, err)
	}

	return schema, nil
}

// sqlASCII は、サーバーもクライアントも、バイトを直さずに受け渡す文字コード。
const sqlASCII = "SQL_ASCII"

// readEncoding は、カタログを読む間の client_encoding を、DB の文字コード（server_encoding）から決める。
// SQL_ASCII と MULE_INTERNAL は、サーバーが UTF-8 に変換しない（SQL_ASCII は UTF-8 として検証して断り、MULE_INTERNAL は
// 変換できない）ので、DB の文字コードのまま変換せずに読み、UTF-8 かは domain.NewSchema が確かめる。ほかは UTF8 にして、
// サーバーに変換させる。接続先に client_encoding を書いても、読み方が変わらないよう、どの DB でも決めて設定する。
func readEncoding(serverEncoding string) string {
	switch serverEncoding {
	case sqlASCII, "MULE_INTERNAL":
		return serverEncoding
	default:
		return "UTF8"
	}
}

// readCatalog は、カタログを読んで SchemaParams にする。テーブルを先に読み、ほかはテーブルの oid で振り分ける。
func readCatalog(ctx context.Context, tx pgx.Tx) (domain.SchemaParams, error) {
	tables, oids, err := readTables(ctx, tx)
	if err != nil {
		return domain.SchemaParams{}, err
	}

	for _, read := range []func(context.Context, pgx.Tx, map[uint32]*domain.TableParams) error{
		readParents, readColumns, readConstraints, readIndexes, readTriggers,
	} {
		if readErr := read(ctx, tx, tables); readErr != nil {
			return domain.SchemaParams{}, readErr
		}
	}

	var p domain.SchemaParams
	for _, oid := range oids {
		p.Tables = append(p.Tables, *tables[oid])
	}

	if p.Enums, err = readEnums(ctx, tx); err != nil {
		return domain.SchemaParams{}, err
	}

	if p.Sequences, err = readSequences(ctx, tx); err != nil {
		return domain.SchemaParams{}, err
	}

	if p.Functions, err = readFunctions(ctx, tx); err != nil {
		return domain.SchemaParams{}, err
	}

	if p.Extensions, err = readExtensions(ctx, tx); err != nil {
		return domain.SchemaParams{}, err
	}

	return p, nil
}

func readTables(ctx context.Context, tx pgx.Tx) (map[uint32]*domain.TableParams, []uint32, error) {
	tables := map[uint32]*domain.TableParams{}

	var oids []uint32

	var (
		oid  uint32
		kind string
		t    domain.TableParams
	)

	err := forEach(
		ctx,
		tx,
		userRelations,
		[]any{&oid, &t.Namespace, &t.Name, &kind, &t.Comment, &t.Definition, &t.Unlogged},
		func() error {
			t.Kind = tableKind(kind)
			tables[oid] = &domain.TableParams{
				ID:         oid,
				Namespace:  t.Namespace,
				Name:       t.Name,
				Kind:       t.Kind,
				Comment:    t.Comment,
				Definition: t.Definition,
				Unlogged:   t.Unlogged,
			}
			oids = append(oids, oid)

			return nil
		},
	)
	if err != nil {
		return nil, nil, fmt.Errorf("tables: %w", err)
	}

	return tables, oids, nil
}

func readParents(ctx context.Context, tx pgx.Tx, tables map[uint32]*domain.TableParams) error {
	var (
		oid         uint32
		isPartition bool
		parent      domain.TableNameParams
	)

	err := forEach(ctx, tx, parentsOf, []any{&oid, &isPartition, &parent.Namespace, &parent.Name}, func() error {
		t := tables[oid]
		t.Parents = append(t.Parents, parent)

		t.ParentKind = domain.ParentKindInheritance
		if isPartition {
			t.ParentKind = domain.ParentKindPartition
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("parents: %w", err)
	}

	return nil
}

func readColumns(ctx context.Context, tx pgx.Tx, tables map[uint32]*domain.TableParams) error {
	var (
		oid uint32
		c   domain.ColumnParams
	)

	err := forEach(ctx, tx, columnsOf,
		[]any{&oid, &c.Number, &c.Name, &c.Type, &c.NotNull, &c.Default, &c.Comment, &c.Inherited},
		func() error {
			tables[oid].Columns = append(tables[oid].Columns, c)

			return nil
		})
	if err != nil {
		return fmt.Errorf("columns: %w", err)
	}

	return nil
}

func readConstraints(ctx context.Context, tx pgx.Tx, tables map[uint32]*domain.TableParams) error {
	var (
		oid  uint32
		kind string
		c    domain.ConstraintParams
	)

	err := forEach(ctx, tx, constraintsOf,
		[]any{
			&oid, &c.Name, &kind, &c.Columns, &c.ReferencedNamespace, &c.ReferencedTable,
			&c.ReferencedColumns, &c.Period, &c.Unverified, &c.Definition, &c.Inherited,
		},
		func() error {
			c.Kind = constraintKind(kind)
			c.Columns, c.ReferencedColumns = slices.Clone(c.Columns), slices.Clone(c.ReferencedColumns)
			tables[oid].Constraints = append(tables[oid].Constraints, c)

			return nil
		})
	if err != nil {
		return fmt.Errorf("constraints: %w", err)
	}

	return nil
}

func readIndexes(ctx context.Context, tx pgx.Tx, tables map[uint32]*domain.TableParams) error {
	var (
		oid                  uint32
		i                    domain.IndexParams
		columns, expressions []string
	)

	err := forEach(ctx, tx, indexesOf,
		[]any{&oid, &i.Name, &i.Unique, &i.Partial, &columns, &expressions, &i.Definition, &i.Inherited},
		func() error {
			i.Keys = make([]domain.IndexKeyParams, 0, len(columns))
			for k := range columns {
				i.Keys = append(i.Keys, domain.IndexKeyParams{Column: columns[k], Expression: expressions[k]})
			}

			tables[oid].Indexes = append(tables[oid].Indexes, i)

			return nil
		})
	if err != nil {
		return fmt.Errorf("indexes: %w", err)
	}

	return nil
}

func readTriggers(ctx context.Context, tx pgx.Tx, tables map[uint32]*domain.TableParams) error {
	var (
		oid     uint32
		t       domain.TriggerParams
		enabled string
	)

	err := forEach(ctx, tx, triggersOf, []any{&oid, &t.Name, &t.Definition, &enabled}, func() error {
		t.State = triggerState(enabled)
		tables[oid].Triggers = append(tables[oid].Triggers, t)

		return nil
	})
	if err != nil {
		return fmt.Errorf("triggers: %w", err)
	}

	return nil
}

func readEnums(ctx context.Context, tx pgx.Tx) ([]domain.EnumParams, error) {
	var (
		enums []domain.EnumParams
		e     domain.EnumParams
	)

	err := forEach(ctx, tx, userEnums, []any{&e.Namespace, &e.Name, &e.Values}, func() error {
		e.Values = slices.Clone(e.Values)
		enums = append(enums, e)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("enums: %w", err)
	}

	return enums, nil
}

func readSequences(ctx context.Context, tx pgx.Tx) ([]domain.SequenceParams, error) {
	return readList(ctx, tx, "sequences", userSequences, func(q *domain.SequenceParams) []any {
		return []any{
			&q.ID,
			&q.Namespace,
			&q.Name,
			&q.Definition,
			&q.OwnedBy.Table.Namespace,
			&q.OwnedBy.Table.Name,
			&q.OwnedBy.Column,
			&q.OwnedBy.TableID,
			&q.OwnedBy.ColumnNumber,
		}
	})
}

func readFunctions(ctx context.Context, tx pgx.Tx) ([]domain.FunctionParams, error) {
	return readList(ctx, tx, "functions", userFunctions, func(f *domain.FunctionParams) []any {
		return []any{&f.Namespace, &f.Name, &f.Arguments, &f.Definition}
	})
}

func readExtensions(ctx context.Context, tx pgx.Tx) ([]domain.ExtensionParams, error) {
	return readList(ctx, tx, "extensions", userExtensions, func(e *domain.ExtensionParams) []any {
		return []any{&e.Name, &e.Version, &e.Namespace}
	})
}

func readList[T any](ctx context.Context, tx pgx.Tx, what, sql string, fields func(*T) []any) ([]T, error) {
	var (
		items []T
		item  T
	)

	err := forEach(ctx, tx, sql, fields(&item), func() error {
		items = append(items, item)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}

	return items, nil
}

// forEach は sql を流し、行ごとに scans へ読んでから fn を呼ぶ。
// 配列の列を読む slice は次の行で使い回されうるので、fn の中で写してから持つ。
func forEach(ctx context.Context, tx pgx.Tx, sql string, scans []any, fn func() error) error {
	rows, err := tx.Query(ctx, sql)
	if err != nil {
		return fmt.Errorf("query: %w", err)
	}

	if _, err := pgx.ForEachRow(rows, scans, fn); err != nil {
		return fmt.Errorf("scan: %w", err)
	}

	return nil
}

func tableKind(relkind string) domain.TableKind {
	switch relkind {
	case "v":
		return domain.TableKindView
	case "m":
		return domain.TableKindMaterializedView
	default:
		return domain.TableKindTable
	}
}

func triggerState(tgenabled string) domain.TriggerState {
	switch tgenabled {
	case "O":
		return domain.TriggerStateEnabled
	case "D":
		return domain.TriggerStateDisabled
	case "R":
		return domain.TriggerStateReplica
	case "A":
		return domain.TriggerStateAlways
	default:
		return domain.TriggerState(tgenabled)
	}
}

func constraintKind(contype string) domain.ConstraintKind {
	switch contype {
	case "p":
		return domain.ConstraintKindPrimaryKey
	case "u":
		return domain.ConstraintKindUnique
	case "f":
		return domain.ConstraintKindForeignKey
	default:
		return domain.ConstraintKindCheck
	}
}
