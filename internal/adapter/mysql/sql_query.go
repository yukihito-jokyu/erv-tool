package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	driver "github.com/go-sql-driver/mysql"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var _ usecase.SQLQueryRunner = (*SQLQueryRunner)(nil)

// warnNotCompleteRollback は、取り消せない表（MyISAM など）の変更を取り消せなかったときの警告の番号
// （ER_WARNING_NOT_COMPLETE_ROLLBACK）。
const warnNotCompleteRollback = 1196

// ErrSQLQueryNotRolledBack は、SQL の動きの SQL の変更を取り消せなかったことを表す。後の SQL に変更が見えるので、
// 段階の行を出せない。
var ErrSQLQueryNotRolledBack = errors.New("mysql: the changes of the sql could not be rolled back")

// SQLQueryRunner は、SQL の動きの SQL を MySQL で流す。
type SQLQueryRunner struct{}

// NewSQLQueryRunner は SQLQueryRunner を作る。
func NewSQLQueryRunner() *SQLQueryRunner {
	return &SQLQueryRunner{}
}

// Connect は url につなぎ、トランザクションを始める。流した SQL は 1 つずつ savepoint まで取り消し、Close でトランザクションも
// 取り消す。
//
// 接続は次のようにする。
//   - 1 つの問い合わせに文を 1 つだけ書ける（multiStatements を切る）。PostgreSQL の拡張問い合わせと同じく、文が 2 つ以上なら
//     DB が断る。
//   - UPDATE の行の数は、値が変わらなかった行も含めた、条件に合った行の数にする（clientFoundRows）。PostgreSQL のコマンド
//     タグの数と同じ数で、書き換える段階の行の数と照らす。
//   - パラメータは、ドライバーで SQL に埋め込まず、サーバーの prepare に渡す。埋め込むと LIMIT ? が LIMIT '10' になって
//     断られ、結果の列の名前が ? でなく値になる。MySQL 9.7.4 で、パラメータの無い SQL（text の形で返る）とある SQL
//     （binary の形で返る）の値の文字が、DECIMAL・DOUBLE・FLOAT・DATETIME(6)・TIME・BIT・JSON・BLOB で同じになることを
//     確かめた。
func (*SQLQueryRunner) Connect(ctx context.Context, url domain.DatabaseURL) (usecase.SQLQuerySession, error) {
	cfg, err := config(url)
	if err != nil {
		return usecase.SQLQuerySession{}, err
	}

	cfg.MultiStatements = false
	cfg.ClientFoundRows = true

	connector, err := driver.NewConnector(cfg)
	if err != nil {
		return usecase.SQLQuerySession{}, fmt.Errorf("mysql: connect to %s: %w", url, err)
	}

	db := sql.OpenDB(connector)

	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()

		return usecase.SQLQuerySession{}, fmt.Errorf("mysql: connect to %s: %w", url, err)
	}

	// sql_mode は、URL の sql_mode の指定と、サーバーの既定のどちらで決まっても、この接続の値を読む。
	var sqlMode string
	if err := conn.QueryRowContext(ctx, "SELECT @@SESSION.sql_mode").Scan(&sqlMode); err != nil {
		_ = conn.Close()
		_ = db.Close()

		return usecase.SQLQuerySession{}, fmt.Errorf("mysql: %s: read sql_mode: %w", url, err)
	}

	if _, err := conn.ExecContext(ctx, "START TRANSACTION"); err != nil {
		_ = conn.Close()
		_ = db.Close()

		return usecase.SQLQuerySession{}, fmt.Errorf("mysql: %s: begin: %w", url, err)
	}

	return usecase.SQLQuerySession{
		Query: func(ctx context.Context, text string, params []domain.SQLParam) (domain.SQLQueryResult, error) {
			res, _, err := query(ctx, conn, text, params, "")

			return res, err
		},
		QueryThen: func(
			ctx context.Context, text string, params []domain.SQLParam, then string,
		) (domain.SQLQueryResult, domain.SQLQueryResult, error) {
			return query(ctx, conn, text, params, then)
		},
		Close: func(ctx context.Context) error {
			_, rollbackErr := conn.ExecContext(ctx, "ROLLBACK")
			closeErr := errors.Join(conn.Close(), db.Close())

			if rollbackErr != nil || closeErr != nil {
				return fmt.Errorf("mysql: %s: close: %w", url, errors.Join(rollbackErr, closeErr))
			}

			return nil
		},
		SQLMode: domain.NewSQLMode(sqlMode),
	}, nil
}

// query は、sql を savepoint の中で流し、成功しても断られても savepoint まで戻す。then が空でなければ、sql の後、戻す前に
// 同じ savepoint の中で流し、その結果も返す。
// DB が text か then を断ったら domain.ErrSQLQueryRejected を包む。戻せなかったとき（暗黙に確定する文で savepoint が
// 消えた、取り消せない表を変えたなど）は、後の SQL に変更が見えるので、断られたことにせず誤りを返す。
func query(
	ctx context.Context, conn *sql.Conn, text string, params []domain.SQLParam, then string,
) (domain.SQLQueryResult, domain.SQLQueryResult, error) {
	if _, err := conn.ExecContext(ctx, "SAVEPOINT erv_query"); err != nil {
		return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf("mysql: savepoint: %w", err)
	}

	args := make([]any, 0, len(params))

	for _, p := range params {
		if p.IsNull() {
			args = append(args, nil)
		} else {
			args = append(args, p.Text())
		}
	}

	res, err := run(ctx, conn, text, args)

	var after domain.SQLQueryResult
	if err == nil && then != "" {
		after, err = run(ctx, conn, then, nil)
	}

	if rollbackErr := rollbackQuery(ctx, conn); rollbackErr != nil {
		return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf("mysql: %w", errors.Join(err, rollbackErr))
	}

	if _, ok := errors.AsType[*driver.MySQLError](err); ok && ctx.Err() == nil {
		return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf(
			"mysql: %w: %w", domain.ErrSQLQueryRejected, err,
		)
	}

	if err != nil {
		return domain.SQLQueryResult{}, domain.SQLQueryResult{}, fmt.Errorf("mysql: %w", err)
	}

	return res, after, nil
}

// rollbackQuery は savepoint まで戻し、取り消せない表の変更が残ったという警告があれば ErrSQLQueryNotRolledBack を返す。
func rollbackQuery(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, "ROLLBACK TO SAVEPOINT erv_query"); err != nil {
		return fmt.Errorf("rollback to savepoint: %w", err)
	}

	rows, err := conn.QueryContext(ctx, "SHOW WARNINGS")
	if err != nil {
		return fmt.Errorf("show warnings: %w", err)
	}

	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var (
			level, message string
			code           int
		)

		if err := rows.Scan(&level, &code, &message); err != nil {
			return fmt.Errorf("show warnings: %w", err)
		}

		if code == warnNotCompleteRollback {
			return fmt.Errorf("%w: %s", ErrSQLQueryNotRolledBack, message)
		}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("show warnings: %w", err)
	}

	return nil
}

// run は text を流し、列の名前と、DB が文字にした値の行を返す。列の無い文（UPDATE・DELETE など）は、扱った行の数を
// ROW_COUNT() で読む。
func run(ctx context.Context, conn *sql.Conn, text string, args []any) (domain.SQLQueryResult, error) {
	rows, err := conn.QueryContext(ctx, text, args...)
	if err != nil {
		return domain.SQLQueryResult{}, fmt.Errorf("query: %w", err)
	}

	columns, values, err := collect(rows)
	if err != nil {
		return domain.SQLQueryResult{}, err
	}

	if len(columns) > 0 {
		res, resErr := domain.NewSQLQueryResult(columns, values)
		if resErr != nil {
			return domain.SQLQueryResult{}, fmt.Errorf("read rows: %w", resErr)
		}

		return res, nil
	}

	var affected int64
	if countErr := conn.QueryRowContext(ctx, "SELECT ROW_COUNT()").Scan(&affected); countErr != nil {
		return domain.SQLQueryResult{}, fmt.Errorf("read row count: %w", countErr)
	}

	res, err := domain.NewSQLCommandResult(nil, nil, max(affected, 0))
	if err != nil {
		return domain.SQLQueryResult{}, fmt.Errorf("read row count: %w", err)
	}

	return res, nil
}

func collect(rows *sql.Rows) ([]string, [][]domain.SQLValue, error) {
	defer func() { _ = rows.Close() }()

	columns, err := rows.Columns()
	if err != nil {
		return nil, nil, fmt.Errorf("read columns: %w", err)
	}

	var values [][]domain.SQLValue

	raw := make([]sql.RawBytes, len(columns))
	dest := make([]any, len(columns))

	for i := range raw {
		dest[i] = &raw[i]
	}

	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, nil, fmt.Errorf("read rows: %w", err)
		}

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
		return nil, nil, fmt.Errorf("read rows: %w", err)
	}

	return columns, values, nil
}
