package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var _ usecase.SampleRowsWriter = (*SampleRowsWriter)(nil)

// SampleRowsWriter は、仮の行を使い捨ての DB に入れる。
//
// 外部キーの相手が無い行（デザインの「注文 104 の取引先 14」）も入れるため、入れる接続でだけ外部キーを確かめない
// （FOREIGN_KEY_CHECKS = 0。セッションの変数で、特別な権限は要らない）。MySQL は確かめ直さないので、入れた行は相手が
// 無いまま残り、この後の書き込みは、ほかの接続で確かめる。NOT NULL・CHECK・UNIQUE は DB にそのまま確かめさせる。
// テーブルは書いた順に入れ、全部を 1 つのトランザクションで入れる。
type SampleRowsWriter struct{}

// NewSampleRowsWriter は SampleRowsWriter を作る。
func NewSampleRowsWriter() *SampleRowsWriter {
	return &SampleRowsWriter{}
}

// Write は、url の DB に rows を入れる。1 行でも入らなければ、何も入れずに誤りを返す。
func (*SampleRowsWriter) Write(ctx context.Context, url domain.DatabaseURL, rows domain.SampleRows) error {
	db, err := open(url)
	if err != nil {
		return err
	}

	defer func() { _ = db.Close() }()

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("mysql: connect to %s: %w", url, err)
	}

	defer func() { _ = conn.Close() }()

	if err := writeSampleRows(ctx, conn, rows); err != nil {
		return fmt.Errorf("mysql: %s: write sample rows: %w", url, err)
	}

	return nil
}

func writeSampleRows(ctx context.Context, conn *sql.Conn, rows domain.SampleRows) error {
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS = 0"); err != nil {
		return fmt.Errorf("turn off foreign key checks: %w", err)
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}

	for _, t := range rows.Tables() {
		if err := insertTable(ctx, tx, t); err != nil {
			return errors.Join(err, tx.Rollback())
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// insertTable は、テーブル 1 つの仮の行を 1 行ずつ入れる。誤りには何行目（1 から数える）かを付ける。
// 値は文字列で渡し、MySQL に列の型として読ませる。
func insertTable(ctx context.Context, tx *sql.Tx, t domain.SampleTable) error {
	table := quoteIdentifier(t.Name())
	if t.Namespace() != "" {
		table = quoteIdentifier(t.Namespace()) + "." + table
	}

	for i, row := range t.Rows() {
		stmt, args := insertStatement(table, row.Cells())
		if _, err := tx.ExecContext(ctx, stmt, args...); err != nil {
			return fmt.Errorf("%s row %d: %w", t.QualifiedName(), i+1, err)
		}
	}

	return nil
}

func insertStatement(table string, cells []domain.SampleCell) (string, []any) {
	columns := make([]string, 0, len(cells))
	marks := make([]string, 0, len(cells))
	args := make([]any, 0, len(cells))

	for _, c := range cells {
		columns = append(columns, quoteIdentifier(c.Column()))
		marks = append(marks, "?")

		if c.Value().IsNull() {
			args = append(args, nil)
		} else {
			args = append(args, c.Value().Text())
		}
	}

	return "INSERT INTO " + table + " (" + strings.Join(columns, ", ") + ") VALUES (" +
		strings.Join(marks, ", ") + ")", args
}
