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
// この後の書き込みは確かめる。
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

// checkNameBytes は、スキーマ・テーブル・列の名前が maxIdentifierBytes バイトに収まるかを、DB につなぐ前に確かめる。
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
	table      string
	name       string
	definition string
	// partitioned は、外部キーのテーブルがパーティションにした表かどうか。
	partitioned bool
	// commentStatement は、外部キーのコメントを付け直す COMMENT ON CONSTRAINT の SQL。コメントが無ければ空。
	// COMMENT は引数（$1）を取れないので、名前とコメントを DB で引用した SQL を、外部キーを読むときに作る。
	commentStatement string
}

func (fk foreignKey) dropStatement() string {
	return "ALTER TABLE " + fk.table + " DROP CONSTRAINT " + pgx.Identifier{fk.name}.Sanitize()
}

// addStatement は、definition の外部キーを付ける SQL を返す。
func (fk foreignKey) addStatement(definition string) string {
	return "ALTER TABLE " + fk.table + " ADD CONSTRAINT " + pgx.Identifier{fk.name}.Sanitize() + " " + definition
}

// foreignKeyViolation は、外部キーの相手が無い行があることを表す SQLSTATE。
const foreignKeyViolation = "23503"

// wrongObjectType は、PostgreSQL 17 以前で、パーティションにした表に NOT VALID の外部キーを付けようとして断られたときの SQLSTATE。
const wrongObjectType = "42809"

// restore は、外した外部キーを付け直す。まず元の定義のまま付け、DB に入っている行を確かめさせる。
// 相手の無い行があって断られたときだけ、セーブポイントに戻して NOT VALID で付ける。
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

	for _, fk := range fks {
		if _, execErr := tx.Exec(ctx, fk.dropStatement()); execErr != nil {
			return fmt.Errorf("drop foreign key %s on %s: %w", fk.name, fk.table, execErr)
		}
	}

	for _, t := range tables {
		if insertErr := insertTable(ctx, tx, t); insertErr != nil {
			return insertErr
		}
	}

	for _, fk := range fks {
		if restoreErr := fk.restore(ctx, tx); restoreErr != nil {
			return restoreErr
		}

		if fk.commentStatement == "" {
			continue
		}

		if _, execErr := tx.Exec(ctx, fk.commentStatement); execErr != nil {
			return fmt.Errorf("restore comment of foreign key %s on %s: %w", fk.name, fk.table, execErr)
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

// foreignKeys は、oids のテーブルに効いている外部キーを返す。パーティションが親から受け継いだもの（conparentid が 0 でないもの）は、
// 受け継いだ子の側では外せないので、conparentid をたどった先の、パーティションにした表の外部キーを返す。
// それを外すと、子が受け継いだものも一緒に外れる。同じ外部キーは 1 回だけ返す。
func foreignKeys(ctx context.Context, tx pgx.Tx, oids []uint32) ([]foreignKey, error) {
	rows, err := tx.Query(ctx, `WITH RECURSIVE up AS (
  SELECT oid, conparentid FROM pg_constraint WHERE contype = 'f' AND conrelid = ANY($1::oid[])
  UNION
  SELECT p.oid, p.conparentid FROM pg_constraint p JOIN up ON p.oid = up.conparentid
)
SELECT c.conrelid::regclass::text, c.conname, pg_get_constraintdef(c.oid), r.relkind = 'p',
  COALESCE(format('COMMENT ON CONSTRAINT %I ON %s IS ', c.conname, c.conrelid::regclass) ||
    quote_literal(obj_description(c.oid, 'pg_constraint')), '')
FROM pg_constraint c
JOIN pg_class r ON r.oid = c.conrelid
WHERE c.oid IN (SELECT oid FROM up WHERE conparentid = 0)
ORDER BY c.conrelid, c.conname`, oids)
	if err != nil {
		return nil, fmt.Errorf("read foreign keys: %w", err)
	}

	fks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (foreignKey, error) {
		var fk foreignKey

		scanErr := row.Scan(&fk.table, &fk.name, &fk.definition, &fk.partitioned, &fk.commentStatement)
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

// insertStatement は、行 1 つを入れる SQL と、その引数を返す。列を 1 つも書かない行は、全部の列を既定値にする。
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
