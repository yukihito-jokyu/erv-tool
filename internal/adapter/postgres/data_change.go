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

// resolveTableSQL は、文に書いたテーブルの名前を、文を流したのと同じ接続の search_path で、スキーマと名前に直す。
// to_regclass は、テーブルが無ければ誤りにせず NULL を返す。
const resolveTableSQL = `SELECT n.nspname, c.relname
FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.oid = pg_catalog.to_regclass($1)`

// dataChanges は、sql を流した結果 results から、文が変えた行を返す。
// 行数は、文ごとに PostgreSQL が返すコマンドタグ（INSERT 0 4・UPDATE 4 など）から取る。
// テーブルは、文の先頭に書いた対象（INSERT INTO <テーブル> など）を、同じ接続で pg_class から引く。
// sql を分けた文の数と結果の数が合わないか、対象が読めない文（WITH … INSERT など）は、テーブルを分からないものにする。
// 行数を返さない TRUNCATE は行数を分からないものに、中で行を変えたかを返さない DO・CALL は DataChangeUnknown にする。
// 0 行の文と、行を変えない文（SELECT など）は返さない。
func dataChanges(
	ctx context.Context,
	conn *pgx.Conn,
	sql string,
	results []*pgconn.Result,
) ([]domain.DataChange, error) {
	stmts := domain.SplitPostgresSQL(sql)
	paired := len(stmts) == len(results)

	var changes []domain.DataChange

	for i, r := range results {
		var stmt *domain.PostgresStatement
		if paired {
			stmt = &stmts[i]
		}

		p, ok := dataChangeOf(r.CommandTag, stmt)
		if !ok {
			continue
		}

		if stmt != nil && stmt.Target() != "" && p.Kind != domain.DataChangeUnknown {
			table, err := resolveTable(ctx, conn, stmt.Target())
			if err != nil {
				return nil, err
			}

			p.Table = table
		}

		c, err := domain.NewDataChange(p)
		if err != nil {
			return nil, fmt.Errorf("postgres: %w", err)
		}

		changes = append(changes, c)
	}

	return changes, nil
}

// dataChangeOf は、コマンドタグ tag から、文が変えた行の種類と行数を返す。行を変えていなければ ok は偽。
// stmt は、そのタグを返した文。分からなければ nil。COPY は、stmt が COPY … TO と分かれば行を変えていないとする。
func dataChangeOf(tag pgconn.CommandTag, stmt *domain.PostgresStatement) (domain.DataChangeParams, bool) {
	var kind domain.DataChangeKind

	switch {
	case tag.Insert():
		kind = domain.DataChangeInsert

	case tag.Update(), strings.HasPrefix(tag.String(), "MERGE "):
		kind = domain.DataChangeUpdate
	case tag.Delete():
		kind = domain.DataChangeDelete
	case strings.HasPrefix(tag.String(), "COPY "):
		if stmt != nil && stmt.Target() == "" {
			return domain.DataChangeParams{}, false
		}

		kind = domain.DataChangeInsert

	case tag.String() == "TRUNCATE TABLE":
		return domain.DataChangeParams{Kind: domain.DataChangeDelete}, true
	case tag.String() == "DO", tag.String() == "CALL":
		return domain.DataChangeParams{Kind: domain.DataChangeUnknown}, true
	default:
		return domain.DataChangeParams{}, false
	}

	if tag.RowsAffected() == 0 {
		return domain.DataChangeParams{}, false
	}

	return domain.DataChangeParams{Kind: kind, Rows: tag.RowsAffected()}, true
}

// resolveTable は、文に書いたテーブルの名前 name を、スキーマと名前に直す。テーブルが無ければゼロ値を返す。
func resolveTable(ctx context.Context, conn *pgx.Conn, name string) (domain.TableNameParams, error) {
	var p domain.TableNameParams

	err := conn.QueryRow(ctx, resolveTableSQL, pgx.QueryExecModeExec, name).Scan(&p.Namespace, &p.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TableNameParams{}, nil
	}

	if err != nil {
		return domain.TableNameParams{}, fmt.Errorf("postgres: resolve table %s: %w", name, err)
	}

	return p, nil
}
