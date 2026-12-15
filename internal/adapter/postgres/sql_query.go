package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	_ usecase.SQLQueryRunner   = (*SQLQueryRunner)(nil)
	_ usecase.SampleRowsWriter = (*SampleRowsWriter)(nil)
)

// パラメータの型を決められなかったときの SQLSTATE。どちらも「could not determine data type of parameter $n」で、
// PostgreSQL 18.7 で、WHERE $1 IS NOT NULL AND o.customer_id = $1 は ambiguousParameter、
// WHERE $1 IS NOT NULL だけの SQL は indeterminateDatatype で断られた。
const (
	indeterminateDatatype = "42P18"
	ambiguousParameter    = "42P08"
)

// SQLQueryRunner は、SQL の動きの SELECT を流す。
type SQLQueryRunner struct{}

// NewSQLQueryRunner は SQLQueryRunner を作る。
func NewSQLQueryRunner() *SQLQueryRunner {
	return &SQLQueryRunner{}
}

// Connect は url につなぎ、トランザクションを始める。流した SQL は 1 つずつ取り消し、Close でトランザクションも取り消す。
func (*SQLQueryRunner) Connect(ctx context.Context, url domain.DatabaseURL) (usecase.SQLQuerySession, error) {
	conn, err := connect(ctx, url)
	if err != nil {
		return usecase.SQLQuerySession{}, err
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		_ = conn.Close(context.WithoutCancel(ctx))

		return usecase.SQLQuerySession{}, fmt.Errorf("postgres: %s: begin: %w", url, err)
	}

	return usecase.SQLQuerySession{
		Query: func(ctx context.Context, sql string, params []domain.SQLParam) (domain.SQLQueryResult, error) {
			res, _, err := query(ctx, tx, sql, params, "")

			return res, err
		},
		QueryThen: func(
			ctx context.Context, sql string, params []domain.SQLParam, then string,
		) (domain.SQLQueryResult, domain.SQLQueryResult, error) {
			return query(ctx, tx, sql, params, then)
		},
		Close: func(ctx context.Context) error {
			rollbackErr := tx.Rollback(ctx)
			if closeErr := conn.Close(ctx); closeErr != nil || rollbackErr != nil {
				return fmt.Errorf("postgres: %s: close: %w", url, errors.Join(rollbackErr, closeErr))
			}

			return nil
		},
	}, nil
}

// query は、sql を savepoint の中で流し、成功しても断られても savepoint まで戻す。元の SQL が呼んだ関数の変更を
// 後の SQL に見せず、断られた後も同じトランザクションで次の SQL を流せるようにする。then が空でなければ、sql の後、
// 戻す前に同じ savepoint の中で流し、その結果も返す。
// 値は文字の形（text format）で受け取り、DB が文字にしたままの値にする。
func query(
	ctx context.Context, tx pgx.Tx, sql string, params []domain.SQLParam, then string,
) (domain.SQLQueryResult, domain.SQLQueryResult, error) {
	res, after, err := queryInSavepoint(ctx, tx, sql, params, then)
	if err == nil {
		return res, after, nil
	}

	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && ctx.Err() == nil {
		if pgErr.Code == indeterminateDatatype || pgErr.Code == ambiguousParameter {
			return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf(
				"postgres: %w: %w: %w",
				domain.ErrSQLQueryRejected,
				domain.ErrSQLParamType,
				err,
			)
		}

		return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf(
			"postgres: %w: %w", domain.ErrSQLQueryRejected, err,
		)
	}

	return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf("postgres: %w", err)
}

func queryInSavepoint(
	ctx context.Context,
	tx pgx.Tx,
	sql string,
	params []domain.SQLParam,
	then string,
) (domain.SQLQueryResult, domain.SQLQueryResult, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf("savepoint: %w", err)
	}

	args := make([]any, 0, len(params)+1)
	args = append(args, pgx.QueryResultFormats{pgx.TextFormatCode})

	for _, p := range params {
		if p.IsNull() {
			args = append(args, nil)
		} else {
			args = append(args, p.Text())
		}
	}

	res, err := run(ctx, sp, sql, args)

	var after domain.SQLQueryResult
	if err == nil && then != "" {
		after, err = run(ctx, sp, then, []any{pgx.QueryResultFormats{pgx.TextFormatCode}})
	}

	if rollbackErr := sp.Rollback(ctx); rollbackErr != nil {
		return domain.SQLQueryResult{}, domain.SQLQueryResult{}, errors.Join(
			err, fmt.Errorf("rollback to savepoint: %w", rollbackErr),
		)
	}

	return res, after, err
}

func run(ctx context.Context, sp pgx.Tx, sql string, args []any) (domain.SQLQueryResult, error) {
	rows, err := sp.Query(ctx, sql, args...)
	if err != nil {
		return domain.SQLQueryResult{}, fmt.Errorf("query: %w", err)
	}

	return collect(rows)
}

func collect(rows pgx.Rows) (domain.SQLQueryResult, error) {
	defer rows.Close()

	fields := rows.FieldDescriptions()
	columns := make([]string, 0, len(fields))
	types := make([]string, 0, len(fields))

	for _, f := range fields {
		columns = append(columns, f.Name)
		types = append(types, typeName(rows.Conn().TypeMap(), f.DataTypeOID))
	}

	var values [][]domain.SQLValue

	for rows.Next() {
		raw := rows.RawValues()
		row := make([]domain.SQLValue, 0, len(raw))

		for _, v := range raw {
			if v == nil {
				row = append(row, domain.SQLValueNull())
			} else {
				row = append(row, domain.SQLValueText(string(v)))
			}
		}

		values = append(values, row)
	}

	if err := rows.Err(); err != nil {
		return domain.SQLQueryResult{}, fmt.Errorf("read rows: %w", err)
	}

	rows.Close()

	res, err := domain.NewSQLTypedResult(columns, types, values, rows.CommandTag().RowsAffected())
	if err != nil {
		return domain.SQLQueryResult{}, fmt.Errorf("read rows: %w", err)
	}

	return res, nil
}

// typeName は、列の型の OID を、pgx の知る型なら名前に、知らない型（enum・利用者の作った型など）なら「oid <番号>」にする。
// 型修飾子（varchar(3) の 3 など）は入れない。集合演算で修飾子だけが違う列を合わせても、値の文字は変わらないため。
func typeName(types *pgtype.Map, oid uint32) string {
	if t, ok := types.TypeForOID(oid); ok {
		return t.Name
	}

	return "oid " + strconv.FormatUint(uint64(oid), 10)
}
