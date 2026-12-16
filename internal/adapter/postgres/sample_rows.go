package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

var (
	// ErrSampleTableNotFound は、仮の行を入れるテーブルが、使い捨ての DB に無いことを表す。
	ErrSampleTableNotFound = errors.New("postgres: table not found")
	// ErrSampleNameTooLong は、スキーマ・テーブル・列の名前が maxIdentifierBytes バイトより長いことを表す。
	ErrSampleNameTooLong = errors.New("postgres: name must be at most 63 bytes")
	// ErrSampleUnmatchedPartitioned は、PostgreSQL 17 以前で、パーティションにした表に外部キーの相手が無い行を入れようとしたことを表す。
	ErrSampleUnmatchedPartitioned = errors.New(
		"postgres: rows without a referenced row cannot go into a partitioned table before PostgreSQL 18",
	)
)

// SampleRowsWriter は、仮の行を使い捨ての DB に入れる。
//
// 外部キーの相手が無い行（デザインの「注文 104 の取引先 14」）も入れるため、入れるテーブルの外部キーを外してから入れ、
// 入れた後に同じ定義で付け直す。相手の無い行がある外部キーだけは NOT VALID で付け直し、入れた行は確かめず、
// この後の書き込みは確かめる。外部キーと、それを受け継いだパーティションの外部キーと、参照される側がパーティションにした表の
// ときにできる複製の、名前とコメントは、外す前のものに戻す。受け継いだパーティションの外部キーのうち、外す前に検証済みだった
// ものは、入れた行が満たせば検証済みに戻す。
// session_replication_role = replica で止める形は、superuser でないと使えず、渡された接続先（database.url）で断られる。
// NOT NULL・CHECK・UNIQUE は DB にそのまま確かめさせる。テーブルは書いた順に入れ、全部を 1 つのトランザクションで入れる。
type SampleRowsWriter struct{}

// NewSampleRowsWriter は SampleRowsWriter を作る。
func NewSampleRowsWriter() *SampleRowsWriter {
	return &SampleRowsWriter{}
}

// Write は、url の DB に rows を入れる。1 行でも入らなければ、何も入れずに誤りを返す。
func (*SampleRowsWriter) Write(ctx context.Context, url domain.DatabaseURL, rows domain.SampleRows) error {
	if err := checkNameBytes(rows); err != nil {
		return err
	}

	conn, err := connect(ctx, url)
	if err != nil {
		return err
	}

	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()

	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		return writeSampleRows(ctx, tx, rows)
	})
	if err != nil {
		return fmt.Errorf("postgres: %s: write sample rows: %w", url, err)
	}

	return nil
}

// maxIdentifierBytes は、PostgreSQL の名前のバイト数の上限（NAMEDATALEN - 1）。
// これより長い名前は、PostgreSQL が黙って切り詰め、切り詰めた名前の別のテーブルや列を指してしまう。
// domain の名前の上限は、MySQL と両立する 64 文字なので、PostgreSQL のバイトの上限はここで確かめる。
const maxIdentifierBytes = 63

func checkNameBytes(rows domain.SampleRows) error {
	for _, t := range rows.Tables() {
		if len(t.Namespace()) > maxIdentifierBytes {
			return fmt.Errorf("%w: schema %q", ErrSampleNameTooLong, t.Namespace())
		}

		if len(t.Name()) > maxIdentifierBytes {
			return fmt.Errorf("%w: table %q", ErrSampleNameTooLong, t.Name())
		}

		for i, row := range t.Rows() {
			for _, c := range row.Cells() {
				if len(c.Column()) > maxIdentifierBytes {
					return fmt.Errorf(
						"%s row %d: %w: column %q",
						t.QualifiedName(),
						i+1,
						ErrSampleNameTooLong,
						c.Column(),
					)
				}
			}
		}
	}

	return nil
}

// foreignKey は、外して付け直す外部キー 1 つ。table は regclass の文字列で、引用符が要るものには付いている。
type foreignKey struct {
	tableOID    uint32
	table       string
	name        string
	definition  string
	partitioned bool
}

// foreignKeyLabel は、外して付け直す外部キーか、それを子孫のパーティションが受け継いだものか、参照される側のパーティションを
// 指す複製 1 つの、名前とコメント。
// 付け直すと、受け継いだものの名前は親と同じになり（ATTACH した子は自分の名前を持てる）、複製の名前は付け直したときに
// PostgreSQL が選び直し、コメントは消えるので、外す前に読んでおき、付け直した後に戻す。
type foreignKeyLabel struct {
	key   foreignKeyLabelKey
	table string
	oid   uint32
	name  string
	// PostgreSQL 18 では、NOT VALID の外部キーを受け継いだ子だけを検証済みにできる。
	validated bool
	// COMMENT は引数（$1）を取れないので、名前とコメントを DB で引用した SQL を、外す前に読むときに作る。
	commentStatement string
}

// foreignKeyLabelKey は、付け直す前と後の foreignKeyLabel を結ぶ。付け直した外部キー（表と名前）と、それを持つ表と、
// 指す表で決まる。複製は、付け直した外部キーと同じ表が持ち、指す表で分かれる。
type foreignKeyLabelKey struct {
	rootTableOID       uint32
	rootName           string
	tableOID           uint32
	referencedTableOID uint32
}

func (fk foreignKey) dropStatement() string {
	return "ALTER TABLE " + fk.table + " DROP CONSTRAINT " + pgx.Identifier{fk.name}.Sanitize()
}

func (fk foreignKey) addStatement(definition string) string {
	return "ALTER TABLE " + fk.table + " ADD CONSTRAINT " + pgx.Identifier{fk.name}.Sanitize() + " " + definition
}

const foreignKeyViolation = "23503"

// wrongObjectType は、PostgreSQL 17 以前で、パーティションにした表に NOT VALID の外部キーを付けようとして断られたときの SQLSTATE。
const wrongObjectType = "42809"

// もとから NOT VALID・NOT ENFORCED のものは、元の定義のままで断られないので、そのまま残る。
func (fk foreignKey) restore(ctx context.Context, tx pgx.Tx) error {
	err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		if _, execErr := sp.Exec(ctx, fk.addStatement(fk.definition)); execErr != nil {
			return fmt.Errorf("add with validation: %w", execErr)
		}

		return nil
	})
	if err == nil {
		return nil
	}

	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != foreignKeyViolation {
		return fmt.Errorf("restore foreign key %s on %s: %w", fk.name, fk.table, err)
	}

	_, execErr := tx.Exec(ctx, fk.addStatement(fk.definition+" NOT VALID"))
	if execErr == nil {
		return nil
	}

	// PostgreSQL 17 以前は、パーティションにした表に NOT VALID の外部キーを付けられない。
	// どの行に相手が無いかが分かるよう、検証で断られたときの誤りを付ける。
	if pgErr, ok := errors.AsType[*pgconn.PgError](execErr); ok && fk.partitioned && pgErr.Code == wrongObjectType {
		return fmt.Errorf("%w: PostgreSQL %s: table %s: foreign key %s: %w",
			ErrSampleUnmatchedPartitioned, tx.Conn().PgConn().ParameterStatus("server_version"), fk.table, fk.name, err)
	}

	return fmt.Errorf("restore foreign key %s on %s as NOT VALID: %w", fk.name, fk.table, execErr)
}

func writeSampleRows(ctx context.Context, tx pgx.Tx, rows domain.SampleRows) error {
	tables := rows.Tables()

	oids, err := tableOIDs(ctx, tx, tables)
	if err != nil {
		return err
	}

	fks, err := foreignKeys(ctx, tx, oids)
	if err != nil {
		return err
	}

	labels, err := foreignKeyLabels(ctx, tx, fks)
	if err != nil {
		return err
	}

	for _, fk := range fks {
		if _, execErr := tx.Exec(ctx, fk.dropStatement()); execErr != nil {
			return fmt.Errorf("drop foreign key %s on %s: %w", fk.name, fk.table, execErr)
		}
	}

	if err := insertTables(ctx, tx, tables); err != nil {
		return err
	}

	before := map[foreignKeyLabelKey]foreignKeyLabel{}
	for _, l := range labels {
		before[l.key] = l
	}

	var toOriginal []rename

	for _, fk := range fks {
		if restoreErr := fk.restore(ctx, tx); restoreErr != nil {
			return restoreErr
		}

		renamed, renameErr := renameAside(ctx, tx, fk, before)
		if renameErr != nil {
			return renameErr
		}

		toOriginal = append(toOriginal, renamed...)
	}

	if err := restoreLabels(ctx, tx, toOriginal, labels); err != nil {
		return err
	}

	return revalidate(ctx, tx, fks, before)
}

// NOT VALID で付け直すと、PostgreSQL は受け継いだ子孫の外部キーも、参照される側のための複製も NOT VALID にする。
// 外す前に検証済みだったものは、名指しで検証し直す。相手の無い行があって断られたものは NOT VALID のまま残す。
// 付け直した外部キーそのものが検証済みでなくなったときは、付け直すときの検証で断られているので、ここでも断られる。
// 付け直した外部キーがパーティションにした表のものなら、同じ表が持つ複製は検証し直さない。行はその表ではなく子孫の
// パーティションにあり、複製を名指しで VALIDATE すると、14.25・18.7 とも行を照らさずに通るので、相手の無い行があっても
// 検証済みになってしまう。同じ条件で外部キーそのものも読み飛ばすが、上のとおり結果は変わらない。
func revalidate(ctx context.Context, tx pgx.Tx, fks []foreignKey, before map[foreignKeyLabelKey]foreignKeyLabel) error {
	after, err := foreignKeyLabels(ctx, tx, fks)
	if err != nil {
		return err
	}

	partitioned := map[uint32]bool{}
	for _, fk := range fks {
		partitioned[fk.tableOID] = fk.partitioned
	}

	for _, now := range after {
		old, ok := before[now.key]
		if !ok || !old.validated || now.validated {
			continue
		}

		if now.key.tableOID == now.key.rootTableOID && partitioned[now.key.rootTableOID] {
			continue
		}

		if validateErr := now.validate(ctx, tx); validateErr != nil {
			return validateErr
		}
	}

	return nil
}

// validate は、l を名指しで検証する。相手の無い行があって断られたときは、NOT VALID のまま残し、誤りを返さない。
func (l foreignKeyLabel) validate(ctx context.Context, tx pgx.Tx) error {
	validate := "ALTER TABLE " + l.table + " VALIDATE CONSTRAINT " + pgx.Identifier{l.name}.Sanitize()

	err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		if _, execErr := sp.Exec(ctx, validate); execErr != nil {
			return fmt.Errorf("validate: %w", execErr)
		}

		return nil
	})
	if err == nil {
		return nil
	}

	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != foreignKeyViolation {
		return fmt.Errorf("validate foreign key %s on %s: %w", l.name, l.table, err)
	}

	return nil
}

type rename struct {
	table string
	from  string
	to    string
}

func (r rename) exec(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "ALTER TABLE "+r.table+" RENAME CONSTRAINT "+pgx.Identifier{r.from}.Sanitize()+
		" TO "+pgx.Identifier{r.to}.Sanitize())
	if err != nil {
		return fmt.Errorf("rename foreign key %s on %s to %s: %w", r.from, r.table, r.to, err)
	}

	return nil
}

// renameAside は、付け直した fk を子孫のパーティションが受け継いだものと、参照される側のパーティションを指す複製のうち、
// 名前が外す前（before）と変わったものを、重ならない仮の名前に変える。変わった名前は、同じ表が持っていた別の外部キーの名前
// （この後に付け直すものや、入れ替えて持っていたもの）と重なることがあるため。返すのは、仮の名前を外す前の名前に戻す rename。
func renameAside(
	ctx context.Context, tx pgx.Tx, fk foreignKey, before map[foreignKeyLabelKey]foreignKeyLabel,
) ([]rename, error) {
	after, err := foreignKeyLabels(ctx, tx, []foreignKey{fk})
	if err != nil {
		return nil, err
	}

	var toOriginal []rename

	for _, now := range after {
		old, ok := before[now.key]
		if !ok || now.name == old.name {
			continue
		}

		temporary := fmt.Sprintf("erv_rename_%d", now.oid)
		if renameErr := (rename{table: now.table, from: now.name, to: temporary}).exec(ctx, tx); renameErr != nil {
			return nil, renameErr
		}

		toOriginal = append(toOriginal, rename{table: now.table, from: temporary, to: old.name})
	}

	return toOriginal, nil
}

// restoreLabels は、付け直した外部キーとそれを受け継いだものを、外す前の名前とコメント（labels）に戻す。
func restoreLabels(ctx context.Context, tx pgx.Tx, toOriginal []rename, labels []foreignKeyLabel) error {
	for _, r := range toOriginal {
		if err := r.exec(ctx, tx); err != nil {
			return err
		}
	}

	for _, l := range labels {
		if l.commentStatement == "" {
			continue
		}

		if _, err := tx.Exec(ctx, l.commentStatement); err != nil {
			return fmt.Errorf("restore comment of foreign key %s on %s: %w", l.name, l.table, err)
		}
	}

	return nil
}

// tableOIDs は、テーブルを DB の探す順（search_path）で引き、その oid を返す。
func tableOIDs(ctx context.Context, tx pgx.Tx, tables []domain.SampleTable) ([]uint32, error) {
	oids := make([]uint32, 0, len(tables))

	for _, t := range tables {
		var oid *uint32

		row := tx.QueryRow(ctx, "SELECT to_regclass($1)::oid", tableIdentifier(t).Sanitize())
		if err := row.Scan(&oid); err != nil {
			return nil, fmt.Errorf("%s: %w", t.QualifiedName(), err)
		}

		if oid == nil {
			return nil, fmt.Errorf("%w: %s", ErrSampleTableNotFound, t.QualifiedName())
		}

		oids = append(oids, *oid)
	}

	return oids, nil
}

// foreignKeys は、oids のテーブルと、そこに書いた行が落ちる子孫のパーティションに効いている外部キーを返す。
// パーティションが親から受け継いだもの（conparentid が 0 でないもの）は、受け継いだ子の側では外せないので、
// conparentid をたどった先の、パーティションにした表の外部キーを返す。
// それを外すと、子が受け継いだものも一緒に外れる。同じ外部キーは 1 回だけ返す。
//
// パーティションにした表に外部キーを付けると、PostgreSQL は、子孫のパーティションが持つ自分の外部キーのうち、
// 指す表・列の名前・指す列・比べる演算子・DEFERRABLE・ON UPDATE・ON DELETE・MATCH が同じものを、受け継いだものとして
// 取り込む（tablecmds.c の tryAttachPartitionForeignKey）。外していない子孫の外部キーや、先に付け直した子孫の外部キーが
// 取り込まれて消えないよう、外すパーティションにした表の子孫の外部キーのうち、そのように取り込まれうるものも外し、
// 付け直すときは親を子孫より先にする（パーティションの深さの順）。
// 14 は検証済みのものだけを取り込み、18 は NOT ENFORCED かどうかが違うと断るので、この 2 つは比べずに外す。
func foreignKeys(ctx context.Context, tx pgx.Tx, oids []uint32) ([]foreignKey, error) {
	rows, err := tx.Query(ctx, `WITH RECURSIVE down AS (
  SELECT unnest($1::oid[]) AS oid
  UNION
  SELECT i.inhrelid FROM pg_inherits i JOIN down ON i.inhparent = down.oid
  JOIN pg_class p ON p.oid = i.inhrelid AND p.relispartition
), up AS (
  SELECT oid, conparentid FROM pg_constraint WHERE contype = 'f' AND conrelid IN (SELECT oid FROM down)
  UNION
  SELECT p.oid, p.conparentid FROM pg_constraint p JOIN up ON p.oid = up.conparentid
), below AS (
  SELECT up.oid AS fk, i.inhrelid AS rel
  FROM up JOIN pg_constraint f ON f.oid = up.oid JOIN pg_inherits i ON i.inhparent = f.conrelid
  JOIN pg_class p ON p.oid = i.inhrelid AND p.relispartition
  WHERE up.conparentid = 0
  UNION
  SELECT below.fk, i.inhrelid FROM pg_inherits i JOIN below ON i.inhparent = below.rel
  JOIN pg_class p ON p.oid = i.inhrelid AND p.relispartition
), absorbable AS (
  SELECT c.oid
  FROM below
  JOIN pg_constraint f ON f.oid = below.fk
  JOIN pg_constraint c ON c.conrelid = below.rel AND c.contype = 'f' AND c.conparentid = 0
  WHERE c.confrelid = f.confrelid AND c.confkey = f.confkey AND c.conpfeqop = f.conpfeqop
    AND c.condeferrable = f.condeferrable AND c.condeferred = f.condeferred
    AND c.confupdtype = f.confupdtype AND c.confdeltype = f.confdeltype AND c.confmatchtype = f.confmatchtype
    AND ARRAY(SELECT a.attname FROM unnest(c.conkey) WITH ORDINALITY AS k (attnum, n)
      JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum ORDER BY k.n)
      = ARRAY(SELECT a.attname FROM unnest(f.conkey) WITH ORDINALITY AS k (attnum, n)
      JOIN pg_attribute a ON a.attrelid = f.conrelid AND a.attnum = k.attnum ORDER BY k.n)
)
SELECT c.conrelid, c.conrelid::regclass::text, c.conname, pg_get_constraintdef(c.oid), r.relkind = 'p'
FROM pg_constraint c
JOIN pg_class r ON r.oid = c.conrelid
WHERE c.oid IN (SELECT oid FROM up WHERE conparentid = 0 UNION SELECT oid FROM absorbable)
ORDER BY (SELECT count(*) FROM pg_partition_ancestors(c.conrelid)), c.conrelid, c.conname`, oids)
	if err != nil {
		return nil, fmt.Errorf("read foreign keys: %w", err)
	}

	fks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (foreignKey, error) {
		var fk foreignKey

		scanErr := row.Scan(&fk.tableOID, &fk.table, &fk.name, &fk.definition, &fk.partitioned)
		if scanErr != nil {
			return foreignKey{}, fmt.Errorf("scan: %w", scanErr)
		}

		return fk, nil
	})
	if err != nil {
		return nil, fmt.Errorf("read foreign keys: %w", err)
	}

	return fks, nil
}

// foreignKeyLabels は、fks の外部キーと、conparentid でそれにつながるもの（子孫のパーティションが受け継いだものと、
// 参照される側のパーティションを指す複製）の、名前とコメントを返す。
func foreignKeyLabels(ctx context.Context, tx pgx.Tx, fks []foreignKey) ([]foreignKeyLabel, error) {
	tableOIDs := make([]uint32, 0, len(fks))
	names := make([]string, 0, len(fks))

	for _, fk := range fks {
		tableOIDs = append(tableOIDs, fk.tableOID)
		names = append(names, fk.name)
	}

	rows, err := tx.Query(ctx, `WITH RECURSIVE tree AS (
  SELECT c.oid, c.conrelid AS root_table, c.conname AS root_name
  FROM pg_constraint c JOIN unnest($1::oid[], $2::text[]) AS r (tbl, name) ON c.conrelid = r.tbl AND c.conname = r.name
  WHERE c.contype = 'f'
  UNION ALL
  SELECT c.oid, tree.root_table, tree.root_name
  FROM pg_constraint c JOIN tree ON c.conparentid = tree.oid
)
SELECT t.root_table, t.root_name, c.conrelid, c.confrelid, c.conrelid::regclass::text, c.oid, c.conname,
  c.convalidated, COALESCE(format('COMMENT ON CONSTRAINT %I ON %s IS ', c.conname, c.conrelid::regclass) ||
    quote_literal(obj_description(c.oid, 'pg_constraint')), '')
FROM tree t
JOIN pg_constraint c ON c.oid = t.oid`, tableOIDs, names)
	if err != nil {
		return nil, fmt.Errorf("read names and comments of foreign keys: %w", err)
	}

	labels, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (foreignKeyLabel, error) {
		var l foreignKeyLabel

		scanErr := row.Scan(&l.key.rootTableOID, &l.key.rootName, &l.key.tableOID, &l.key.referencedTableOID,
			&l.table, &l.oid, &l.name, &l.validated, &l.commentStatement)
		if scanErr != nil {
			return foreignKeyLabel{}, fmt.Errorf("scan: %w", scanErr)
		}

		return l, nil
	})
	if err != nil {
		return nil, fmt.Errorf("read names and comments of foreign keys: %w", err)
	}

	return labels, nil
}

// insertTables は、テーブルを書いた順に入れ、入れた行で待っている DEFERRABLE INITIALLY DEFERRED の制約トリガーを動かす。
// 待っているものがあると、外部キーを付け直す ALTER TABLE が 55006（pending trigger events）で断られる。
// どのみちコミットのときに動くものなので、早めても確かめる中身は変わらない。
func insertTables(ctx context.Context, tx pgx.Tx, tables []domain.SampleTable) error {
	for _, t := range tables {
		if err := insertTable(ctx, tx, t); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE"); err != nil {
		return fmt.Errorf("check deferred constraints: %w", err)
	}

	return nil
}

// insertTable は、テーブル 1 つの仮の行を 1 行ずつ入れる。誤りには何行目（1 から数える）かを付ける。
// 値は型を付けずに文字列で渡し、PostgreSQL に列の型として読ませる。
func insertTable(ctx context.Context, tx pgx.Tx, t domain.SampleTable) error {
	ident := tableIdentifier(t).Sanitize()

	for i, row := range t.Rows() {
		sql, args := insertStatement(ident, row.Cells())
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return fmt.Errorf("%s row %d: %w", t.QualifiedName(), i+1, err)
		}
	}

	return nil
}

// GENERATED ALWAYS AS IDENTITY の列に書いた値も入れるため、OVERRIDING SYSTEM VALUE を付ける。
// identity の列の無いテーブルでは、付けても何も変わらない。
func insertStatement(ident string, cells []domain.SampleCell) (string, []any) {
	if len(cells) == 0 {
		return "INSERT INTO " + ident + " DEFAULT VALUES", nil
	}

	columns := make([]string, 0, len(cells))
	params := make([]string, 0, len(cells))
	args := make([]any, 0, len(cells))

	for j, c := range cells {
		columns = append(columns, pgx.Identifier{c.Column()}.Sanitize())
		params = append(params, fmt.Sprintf("$%d", j+1))

		if c.Value().IsNull() {
			args = append(args, nil)
		} else {
			args = append(args, c.Value().Text())
		}
	}

	return "INSERT INTO " + ident + " (" + strings.Join(columns, ", ") + ") OVERRIDING SYSTEM VALUE VALUES (" +
		strings.Join(params, ", ") + ")", args
}

func tableIdentifier(t domain.SampleTable) pgx.Identifier {
	if t.Namespace() == "" {
		return pgx.Identifier{t.Name()}
	}

	return pgx.Identifier{t.Namespace(), t.Name()}
}
