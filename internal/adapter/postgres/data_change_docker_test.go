//go:build docker

package postgres

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// TestMigrationRunnerDataChanges は、版の文を流し、DataChanges が返す、文が変えた行を確かめる。
func TestMigrationRunnerDataChanges(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	const table = "CREATE TABLE t (id int PRIMARY KEY, v int);\n"

	tests := []struct {
		name string
		// statements は、Exec に 1 つずつ渡す SQL。
		statements []string
		// inTransaction は、statements を Transaction で囲むこと。
		inTransaction bool
		// erv と同じく、client_encoding は変えない（DB の文字コードのまま、UTF-8 のバイトを送る）。
		encoding string
		query    string
		want     []string
		// fromCatalog は、want の代わりに、カタログの表ごとに「insert <表> 1」を期待すること。
		fromCatalog bool
	}{
		{
			name: "文ごとに分けた版では、文ごとの行数とテーブルを返す",
			statements: []string{
				table, "INSERT INTO t VALUES (1, 1), (2, 1);", "UPDATE t SET v = 2;", "DELETE FROM t WHERE id = 1;",
			},
			want: []string{"insert public.t 2", "update public.t 2", "delete public.t 1"},
		},
		{
			name: "ファイル全体を 1 つの問い合わせで流す版でも、文ごとに返す",
			statements: []string{
				"-- 先頭のコメント\n" + table +
					"INSERT INTO t VALUES (1, 1), (2, 1);\nUPDATE t SET v = 2;\nDELETE FROM t WHERE id = 1; -- 終わり\n",
			},
			want: []string{"insert public.t 2", "update public.t 2", "delete public.t 1"},
		},
		{
			name: "テーブルは、引用符とスキーマと search_path を解いて、カタログの名前で返す",
			statements: []string{
				`CREATE SCHEMA s; CREATE TABLE s."Foo" (id int);`,
				`INSERT INTO s."Foo" VALUES (1);`,
				`SET search_path = s;`,
				`INSERT INTO "Foo" VALUES (2), (3);`,
			},
			want: []string{"insert s.Foo 1", "insert s.Foo 2"},
		},
		{
			name: "0 行の文と、行を変えない文は返さない",
			statements: []string{
				table, "UPDATE t SET v = 1 WHERE false;", "SELECT * FROM t;", "CREATE INDEX ix_t ON t (v);",
			},
		},
		{
			name: "対象が読めない文はテーブルを、行数を返さない文は行数を分からないものにする",
			statements: []string{
				table,
				"WITH x AS (INSERT INTO t VALUES (1, 1) RETURNING id) SELECT * FROM x;",
				"WITH x AS (SELECT 2 AS id) INSERT INTO t SELECT id, 1 FROM x;",
				"TRUNCATE t;",
				"DO $$ BEGIN INSERT INTO t VALUES (3, 1); END $$;",
				"CREATE PROCEDURE p() LANGUAGE sql AS $$ INSERT INTO t VALUES (4, 1) $$;",
				"CALL p();",
			},
			want: []string{"unknown ? ?", "insert ? 1", "delete public.t ?", "unknown ? ?", "unknown ? ?"},
		},
		{
			name: "1 つの問い合わせの後ろの文が名前の引き方を変えたら、前の文のテーブルを分からないものにする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE s1.items (id int); CREATE TABLE items (id int);",
				"INSERT INTO items VALUES (1); SET search_path TO s1; INSERT INTO items VALUES (2), (3);",
				"SET search_path TO public, s1;",
				"BEGIN; SET LOCAL search_path TO s1; INSERT INTO items VALUES (4); COMMIT;",
				"INSERT INTO items VALUES (5), (6), (7); DROP TABLE public.items;",
			},
			want: []string{"insert ? 1", "insert s1.items 2", "insert ? 1", "insert ? 3"},
		},
		{
			name: "取り消した文は数えない",
			statements: []string{
				table,
				"BEGIN; INSERT INTO t VALUES (1, 1), (2, 1); ROLLBACK;",
				"BEGIN;",
				"INSERT INTO t VALUES (3, 1);",
				"ROLLBACK;",
				"INSERT INTO t VALUES (4, 1); ROLLBACK;",
				"INSERT INTO t VALUES (5, 1); BEGIN; INSERT INTO t VALUES (6, 1); ROLLBACK;",
				"BEGIN;",
				"INSERT INTO t VALUES (7, 1);",
				`SAVEPOINT "A";`,
				"SAVEPOINT a;",
				"INSERT INTO t VALUES (8, 1);",
				`ROLLBACK TO SAVEPOINT "A";`,
				"INSERT INTO t VALUES (9, 1);",
				"SAVEPOINT b;",
				"UPDATE t SET v = 2;",
				"RELEASE b;",
				"COMMIT;",
				"INSERT INTO t VALUES (10, 1); ROLLBACK;",
			},
			want: []string{"insert public.t 1", "insert public.t 1", "update public.t 2"},
		},
		{
			name: "Transaction の中のセーブポイントまで戻した文も数えない",
			statements: []string{
				table,
				"INSERT INTO t VALUES (1, 1);",
				"SAVEPOINT a;",
				"INSERT INTO t VALUES (2, 1);",
				"ROLLBACK TO a;",
			},
			inTransaction: true,
			want:          []string{"insert public.t 1"},
		},
		{
			name: "空の文を飛ばして文と結果を組み、COPY … TO は数えない",
			statements: []string{
				table,
				"INSERT INTO t VALUES (1, 1);; COPY t TO '/tmp/fix86-copy-to.csv'; INSERT INTO t VALUES (2, 1);",
				"COPY (SELECT 1) TO '/tmp/fix86-copy-query.csv';",
			},
			want: []string{"insert public.t 1", "insert public.t 1"},
		},
		{
			name: "TRUNCATE の対象が 2 つ以上なら、テーブルを分からないものにする",
			statements: []string{
				table, "CREATE TABLE u (id int);", "TRUNCATE TABLE t *, u;",
			},
			want: []string{"delete ? ?"},
		},
		{
			name: "U&\"…\" の名前は、別のテーブルに付けない",
			statements: []string{
				`CREATE TABLE U&"t_unicode" (id int); CREATE TABLE u (id int);`,
				`INSERT INTO U&"t_unicode" VALUES (1);`,
			},
			want: []string{"insert ? 1"},
		},
		{
			name: "足したか直したかが分からない INSERT … ON CONFLICT DO UPDATE は、テーブルと行数を付けて unknown にする",
			statements: []string{
				table, "INSERT INTO t VALUES (1, 1);",
				"INSERT INTO t VALUES (1, 2), (2, 2) ON CONFLICT (id) DO UPDATE SET v = EXCLUDED.v;",
				"INSERT INTO t VALUES (2, 3), (3, 3) ON CONFLICT DO NOTHING;",
			},
			want: []string{"insert public.t 1", "unknown public.t 2", "insert public.t 1"},
		},
		{
			name: "データを変える CTE と、括弧の中で行を変える文は unknown にする",
			statements: []string{
				table, "CREATE TABLE log (id int, v int);", "INSERT INTO t VALUES (1, 1), (2, 1);",
				"WITH u AS (UPDATE t SET v = 2 RETURNING id) SELECT count(*) FROM u;",
				"WITH d AS (DELETE FROM t WHERE id = 1 RETURNING id, v) INSERT INTO log SELECT id, v FROM d;",
				"COPY (DELETE FROM t RETURNING id) TO '/tmp/fix86-copy-delete.csv';",
			},
			want: []string{"insert public.t 2", "unknown ? ?", "unknown ? ?", "unknown ? ?"},
		},
		{
			name: "入れ子の WITH の後ろで行を変える文を、データを変える CTE と見て unknown にする",
			statements: []string{
				table, "CREATE TABLE log (id int, v int);",
				"INSERT INTO log VALUES (1, 1), (2, 1), (3, 1);" +
					" WITH y AS (WITH z AS (SELECT 8 AS v) INSERT INTO log SELECT v, 1 FROM z RETURNING id)" +
					" SELECT * FROM y;",
				"INSERT INTO t VALUES (1, 1), (2, 1);" +
					" WITH y AS (WITH z AS (SELECT 8 AS v) UPDATE t SET v = z.v FROM z RETURNING id) SELECT * FROM y;",
			},
			want: []string{"insert public.log 3", "unknown ? ?", "insert public.t 2", "unknown ? ?"},
		},
		{
			name: "入れ子の WITH の後ろの UPDATE ONLY (t) と、U& の別名を付けた UPDATE も、行を変える文と見て unknown にする",
			statements: []string{
				table, "INSERT INTO t VALUES (1, 1), (2, 1);",
				"COPY (WITH z AS (SELECT 1 AS d) UPDATE ONLY (t) SET v = v + z.d FROM z RETURNING t.id) TO STDOUT;",
				`COPY (WITH z AS (SELECT 1 AS d) UPDATE t U&"!0061" UESCAPE '!' SET v = v + z.d FROM z` +
					" RETURNING a.id) TO STDOUT;",
				"EXPLAIN ANALYZE WITH x AS (SELECT 3 AS id) INSERT INTO t SELECT id, 1 FROM x;",
			},
			want: []string{"insert public.t 2", "unknown ? ?", "unknown ? ?", "unknown ? ?"},
		},
		{
			name: "EXPLAIN ANALYZE で行を変える文は unknown にする。ANALYZE の無い EXPLAIN は数えない",
			statements: []string{
				table,
				"EXPLAIN ANALYZE INSERT INTO t VALUES (1, 1);",
				"EXPLAIN (ANALYZE, COSTS OFF) DELETE FROM t;",
				"EXPLAIN INSERT INTO t VALUES (2, 1);",
				"EXPLAIN (ANALYZE false) INSERT INTO t VALUES (3, 1);",
				"EXPLAIN (ANALYZE 'false') INSERT INTO t VALUES (4, 1);",
				"EXPLAIN (ANALYZE 'Off') INSERT INTO t VALUES (5, 1);",
			},
			want: []string{"unknown ? ?", "unknown ? ?"},
		},
		{
			name: "ON COMMIT DROP の一時表に足した行は、問い合わせの後に引けないのでテーブルを分からないものにする",
			statements: []string{
				"CREATE TABLE items (id int);",
				"CREATE TEMP TABLE items (id int) ON COMMIT DROP; INSERT INTO items VALUES (1), (2);",
				"BEGIN; CREATE TEMP TABLE items (id int) ON COMMIT DROP; INSERT INTO items VALUES (3); COMMIT;",
			},
			want: []string{"insert ? 2", "insert ? 1"},
		},
		{
			name: "一時表は、流すたびに変わる番号を付けずに pg_temp と書く",
			statements: []string{
				"CREATE TABLE items (id int);",
				"CREATE TEMP TABLE items (id int) ON COMMIT DROP;",
				"INSERT INTO items VALUES (1), (2);",
				"CREATE TEMP TABLE tt (id int); INSERT INTO tt VALUES (3), (4), (5);",
			},
			inTransaction: true,
			want:          []string{"insert pg_temp.items 2", "insert pg_temp.tt 3"},
		},
		{
			name: "後ろの SELECT … INTO が同じ名前のテーブルを作ったら、前の文のテーブルを分からないものにする",
			statements: []string{
				"CREATE TABLE items (id int);",
				"INSERT INTO items VALUES (1); SELECT * INTO TEMP items FROM items;",
			},
			want: []string{"insert ? 1"},
		},
		{
			name: "SELECT … INTO は、「.」と AS の後ろの into を名前と読み、後ろの INTO まで見る",
			statements: []string{
				`CREATE SCHEMA s1; CREATE TABLE items (id int); CREATE TABLE m ("into" int);`,
				"SET search_path TO s1, public; INSERT INTO items VALUES (1), (2);" +
					" WITH y AS (SELECT m.into AS id FROM public.m) SELECT id AS into INTO items FROM y;",
			},
			want: []string{"insert ? 2"},
		},
		{
			name: "U&\"…\" の名前を解き、名前の変化とセーブポイントに使う",
			statements: []string{
				"CREATE SCHEMA s1; CREATE SCHEMA s2; CREATE TABLE s1.other (id int); CREATE TABLE s2.u (id int);",
				`SET search_path TO s1, s2; INSERT INTO u VALUES (1); ALTER TABLE s1.other RENAME TO U&"u";`,
				`BEGIN; INSERT INTO s2.u VALUES (2); SAVEPOINT U&"!0075sp" UESCAPE '!'; INSERT INTO s2.u VALUES (3);` +
					" ROLLBACK TO usp; COMMIT;",
			},
			want: []string{"insert ? 1", "insert s2.u 1"},
		},
		{
			name: "後ろの SET は、名前の引き方を変える設定のときだけ、前の文のテーブルを分からないものにする",
			statements: []string{
				"CREATE TABLE items (id int);",
				"BEGIN; SET LOCAL lock_timeout = '5s'; INSERT INTO items VALUES (1); COMMIT;",
				"INSERT INTO items VALUES (2), (3); SET statement_timeout = 0;",
				"INSERT INTO items VALUES (4); RESET ROLE;",
				"INSERT INTO items VALUES (5); DO $$ BEGIN NULL; END $$;",
			},
			want: []string{
				"insert public.items 1", "insert public.items 2", "insert ? 1", "insert ? 1", "unknown ? ?",
			},
		},
		{
			name: "トランザクションが終わった後と取り消した後の文、スキーマを書いた文は、ON COMMIT DROP の一時表を見ずに引く",
			statements: []string{
				"CREATE TABLE items (id int);",
				"BEGIN; CREATE TEMP TABLE items (id int) ON COMMIT DROP; COMMIT; INSERT INTO items VALUES (1);",
				"BEGIN; CREATE TEMP TABLE items (id int) ON COMMIT DROP; ROLLBACK; INSERT INTO items VALUES (2), (3);",
				"BEGIN; SAVEPOINT a; CREATE TEMP TABLE items (id int) ON COMMIT DROP; ROLLBACK TO a;" +
					" INSERT INTO items VALUES (4); COMMIT;",
				"CREATE TEMP TABLE items (id int) ON COMMIT DROP; INSERT INTO public.items VALUES (5), (6);",
			},
			want: []string{
				"insert public.items 1", "insert public.items 2", "insert public.items 1", "insert public.items 2",
			},
		},
		{
			name: "DO・CALL の中の SET LOCAL と ON COMMIT DROP の一時表の後ろの文は、テーブルを分からないものにする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE items (id int); CREATE TABLE s1.items (id int);",
				"CREATE PROCEDURE mk() LANGUAGE plpgsql AS" +
					" $$ BEGIN CREATE TEMP TABLE items (id int) ON COMMIT DROP; END $$;",
				"DO $$ BEGIN SET LOCAL search_path TO s1; END $$; INSERT INTO items VALUES (1);",
				"CALL mk(); INSERT INTO items VALUES (2), (3);",
			},
			want: []string{"unknown ? ?", "insert ? 1", "unknown ? ?", "insert ? 2"},
		},
		{
			name: "括弧の SELECT … INTO、INTO TEMP local、引用符の set_config、pg_settings の UPDATE、親の DROP は名前の変化と見る",
			statements: []string{
				"CREATE SCHEMA a; CREATE SCHEMA s1; CREATE TABLE t1 (id int); CREATE TABLE local (id int);" +
					" CREATE TABLE items (id int); CREATE TABLE s1.items (id int);" +
					" CREATE TABLE s1.parent (id int) PARTITION BY RANGE (id);" +
					" CREATE TABLE s1.p1 PARTITION OF s1.parent FOR VALUES FROM (0) TO (10); CREATE TABLE p1 (id int);",
				"SET search_path TO a, public;",
				"INSERT INTO t1 VALUES (1); (SELECT 1 AS x INTO a.t1);",
				"SET search_path TO s1, public;",
				"INSERT INTO p1 VALUES (1), (2); DROP TABLE s1.parent;",
				"SET search_path TO public;",
				"INSERT INTO local VALUES (1), (2), (3); SELECT * INTO TEMP local FROM local;",
				`INSERT INTO items VALUES (1); SELECT "set_config"('search_path', 's1', false);`,
				"SET search_path TO public;",
				"INSERT INTO items VALUES (2), (3); UPDATE pg_settings SET setting = 's1' WHERE name = 'search_path';",
			},
			want: []string{"insert ? 1", "insert ? 2", "insert ? 3", "insert ? 1", "insert ? 2"},
		},
		{
			name: "後ろの DROP TABLE は、スキーマを書いた前の文のテーブルを引き、書いていない文のテーブルを分からないものにする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE old (id int); CREATE TABLE p1 (id int);" +
					" CREATE TABLE s1.parent (id int) PARTITION BY RANGE (id);" +
					" CREATE TABLE s1.p1 PARTITION OF s1.parent FOR VALUES FROM (0) TO (10);",
				"INSERT INTO public.t VALUES (1); DROP TABLE IF EXISTS nope;",
				"INSERT INTO t VALUES (1), (2); DROP TABLE old;",
				"SET search_path TO s1, public;",
				"INSERT INTO s1.p1 VALUES (1), (2), (3); DROP TABLE s1.parent;",
				"INSERT INTO public.t VALUES (1), (2), (3), (4); DROP TABLE public.p1 CASCADE;",
			},
			want: []string{"insert public.t 1", "insert ? 2", "insert ? 3", "insert public.t 4"},
		},
		{
			name: "後ろの ALTER … DROP … CASCADE は、頼るビューを消すので、スキーマを書いていない前の文のテーブルを分からないものにする",
			statements: []string{
				"CREATE SCHEMA a; CREATE TABLE v (id int); CREATE TABLE a.t (id int, c int);" +
					" CREATE VIEW a.v AS SELECT id, c FROM a.t; CREATE TABLE a.p (id int PRIMARY KEY);" +
					" CREATE TABLE a.k (id int); CREATE TABLE w (id int, update int);" +
					" CREATE TABLE a.u (id int, update int);" +
					" CREATE VIEW a.w AS SELECT id, update FROM a.u;",
				"SET search_path TO a, public;",
				"INSERT INTO v VALUES (1, 1), (2, 2); ALTER TABLE a.t DROP COLUMN c CASCADE;",
				"INSERT INTO t VALUES (1), (2), (3); ALTER TABLE k ADD COLUMN r int REFERENCES p ON DELETE CASCADE;",
				"INSERT INTO w VALUES (1, 1), (2, 2), (3, 3), (4, 4); ALTER TABLE a.u DROP COLUMN update CASCADE;",
				"INSERT INTO k VALUES (1), (2), (3), (4), (5); ALTER TABLE public.v ADD COLUMN cascade int;",
			},
			want: []string{"insert ? 2", "insert a.t 3", "insert ? 4", "insert a.k 5"},
		},
		{
			name: "後ろの ALTER の TO や SET SCHEMA の後ろの cascade は名前なので、前の文のテーブルを引く",
			statements: []string{
				"CREATE SCHEMA cascade; CREATE TABLE t (id int); CREATE TABLE other (x int); CREATE TABLE u (id int);",
				"INSERT INTO t VALUES (1); ALTER TABLE other RENAME COLUMN x TO cascade;",
				"INSERT INTO t VALUES (1), (2); ALTER TABLE u SET SCHEMA cascade;",
			},
			want: []string{"insert public.t 1", "insert public.t 2"},
		},
		{
			name: "ON COMMIT DROP の一時表と一緒に消える一時のビューと継承の子に足した行は、テーブルを分からないものにする",
			statements: []string{
				"CREATE TABLE v (id int); CREATE TABLE c (id int);",
				"BEGIN; CREATE TEMP TABLE y (id int) ON COMMIT DROP; CREATE TEMP VIEW v AS SELECT * FROM y;" +
					" INSERT INTO v VALUES (1), (2); COMMIT;",
				"BEGIN; CREATE TEMP TABLE y (id int) ON COMMIT DROP; CREATE TEMP TABLE c () INHERITS (y);" +
					" INSERT INTO c VALUES (1), (2), (3); COMMIT;",
			},
			want: []string{"insert ? 2", "insert ? 3"},
		},
		{
			name: "イベントトリガーが動くなら、後ろで DDL を流す前の文のテーブルを分からないものにする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE s1.zz (id int);" +
					" CREATE VIEW s1.vv AS SELECT 1;" +
					" CREATE TABLE s1.yy (id int);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" EXECUTE format('ALTER TABLE public.t RENAME TO %I', 't_' || txid_current());" +
					" CREATE TABLE public.t (id int); END $f$;",
				"CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION ef();",
				"INSERT INTO public.t VALUES (1); DROP TABLE s1.zz;",
				"INSERT INTO public.t VALUES (1), (2); DROP VIEW s1.vv;",
				"ALTER EVENT TRIGGER et DISABLE;",
				"INSERT INTO public.t VALUES (1), (2), (3); DROP TABLE s1.yy;",
			},
			want: []string{"insert ? 1", "insert ? 2", "insert ? 3"},
		},
		{
			name: "同じ問い合わせの中で作って消したイベントトリガーも、動くものとする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE s1.zz (id int);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" ALTER TABLE public.t RENAME TO t_old; CREATE TABLE public.t (id int); END $f$;",
				"CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION ef(); INSERT INTO public.t VALUES (1);" +
					" DROP TABLE s1.zz; DROP EVENT TRIGGER et;",
			},
			want: []string{"insert ? 1"},
		},
		{
			name: "同じ問い合わせの中で関数が作って消したイベントトリガーも、動いたものとする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE s1.zz (id int);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" ALTER TABLE public.t RENAME TO t_old; CREATE TABLE public.t (id int); END $f$;" +
					" CREATE FUNCTION mk() RETURNS void LANGUAGE plpgsql AS $f$ BEGIN" +
					" CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION ef(); END $f$;" +
					" CREATE FUNCTION rm() RETURNS void LANGUAGE plpgsql AS $f$ BEGIN DROP EVENT TRIGGER et; END $f$;",
				"SELECT mk(); INSERT INTO public.t VALUES (1); DROP TABLE s1.zz; SELECT rm();",
			},
			want: []string{"insert ? 1"},
		},
		{
			name: "問い合わせを流す DDL の中で関数が作って消したイベントトリガーも、動いたものとする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE s1.a (id int); CREATE TABLE s1.b (id int);" +
					" CREATE TABLE s1.c (id int); CREATE TABLE s1.d (id int);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" EXECUTE format('ALTER TABLE public.t RENAME TO %I', 't_' || txid_current());" +
					" CREATE TABLE public.t (id int); END $f$;" +
					" CREATE FUNCTION mk() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION public.ef(); RETURN 1; END $f$;" +
					" CREATE FUNCTION rm() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" DROP EVENT TRIGGER et; RETURN 1; END $f$;" +
					" CREATE MATERIALIZED VIEW mmk AS SELECT mk() WITH NO DATA;" +
					" CREATE MATERIALIZED VIEW mrm AS SELECT rm() WITH NO DATA;",
				"CREATE TABLE x1 AS SELECT mk(); INSERT INTO public.t VALUES (1); DROP TABLE s1.a;" +
					" CREATE TABLE y1 AS SELECT rm();",
				"CREATE MATERIALIZED VIEW x2 AS SELECT mk(); INSERT INTO public.t VALUES (1), (2); DROP TABLE s1.b;" +
					" CREATE MATERIALIZED VIEW y2 AS SELECT rm();",
				"REFRESH MATERIALIZED VIEW mmk; INSERT INTO public.t VALUES (1), (2), (3); DROP TABLE s1.c;" +
					" REFRESH MATERIALIZED VIEW mrm;",
				"SELECT mk() INTO x4; INSERT INTO public.t VALUES (1), (2), (3), (4); DROP TABLE s1.d;" +
					" SELECT rm() INTO y4;",
			},
			want: []string{"insert ? 1", "insert ? 2", "insert ? 3", "insert ? 4"},
		},
		{
			name: "DDL の式の中で関数が作って消したイベントトリガーも、動いたものとする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE s1.a (id int); CREATE TABLE s1.b (id int);" +
					" CREATE TABLE s1.q (id int); INSERT INTO s1.q VALUES (1);" +
					" CREATE TABLE s1.p (id int) PARTITION BY RANGE (id);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" EXECUTE format('ALTER TABLE public.t RENAME TO %I', 't_' || txid_current());" +
					" CREATE TABLE public.t (id int); END $f$;" +
					" CREATE FUNCTION mk() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION public.ef(); RETURN 1; END $f$;" +
					" CREATE FUNCTION rm() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" DROP EVENT TRIGGER et; RETURN 1; END $f$;",
				"ALTER TABLE s1.q ADD COLUMN c int DEFAULT mk(); INSERT INTO public.t VALUES (1); DROP TABLE s1.a;" +
					" ALTER TABLE s1.q ADD COLUMN d int DEFAULT rm();",
				"CREATE TABLE s1.p1 PARTITION OF s1.p FOR VALUES FROM (mk()) TO (10);" +
					" INSERT INTO public.t VALUES (1), (2); DROP TABLE s1.b;" +
					" CREATE TABLE s1.p2 PARTITION OF s1.p FOR VALUES FROM (rm() + 10) TO (20);",
			},
			want: []string{"insert s1.q 1", "insert ? 1", "insert ? 2"},
		},
		{
			name: "行を変える文の式と演算子の中で関数が作って消したイベントトリガーも、動いたものとする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE log (v int); CREATE TABLE s1.a (id int);" +
					" CREATE TABLE s1.b (id int); CREATE TABLE s1.c (id int); CREATE TABLE s1.q (id int);" +
					" CREATE TABLE s1.r (id int); INSERT INTO s1.q VALUES (1); INSERT INTO s1.r VALUES (1);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" EXECUTE format('ALTER TABLE public.t RENAME TO %I', 't_' || txid_current());" +
					" CREATE TABLE public.t (id int); END $f$;" +
					" CREATE FUNCTION mk() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION public.ef(); RETURN 1; END $f$;" +
					" CREATE FUNCTION rm() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" DROP EVENT TRIGGER et; RETURN 1; END $f$;" +
					" CREATE FUNCTION opmk(int, int) RETURNS bool LANGUAGE sql AS 'SELECT mk() > 0';" +
					" CREATE FUNCTION oprm(int, int) RETURNS bool LANGUAGE sql AS 'SELECT rm() > 0';" +
					" CREATE OPERATOR ##> (LEFTARG = int, RIGHTARG = int, FUNCTION = opmk);" +
					" CREATE OPERATOR ##< (LEFTARG = int, RIGHTARG = int, FUNCTION = oprm);" +
					" CREATE TABLE s1.d (id int);" +
					" CREATE FUNCTION s1.lkmk(text, text) RETURNS bool LANGUAGE sql AS 'SELECT public.mk() > 0';" +
					" CREATE FUNCTION s1.lkrm(text, text) RETURNS bool LANGUAGE sql AS 'SELECT public.rm() > 0';" +
					" CREATE OPERATOR s1.~~ (LEFTARG = text, RIGHTARG = text, FUNCTION = s1.lkmk);" +
					" CREATE OPERATOR s1.~~* (LEFTARG = text, RIGHTARG = text, FUNCTION = s1.lkrm);",
				"INSERT INTO log SELECT mk(); INSERT INTO public.t VALUES (1); DROP TABLE s1.a;" +
					" INSERT INTO log SELECT rm();",
				"ALTER TABLE s1.q ADD CONSTRAINT k1 CHECK (id ##> 0);" +
					" INSERT INTO public.t VALUES (1), (2); DROP TABLE s1.b;" +
					" ALTER TABLE s1.q ADD CONSTRAINT k2 CHECK (id ##< 0);",
				"UPDATE s1.r SET id = 2 WHERE id ##> 0; INSERT INTO public.t VALUES (1), (2), (3); DROP TABLE s1.c;" +
					" UPDATE s1.r SET id = 3 WHERE id ##< 0;",
				"SET search_path TO s1, pg_catalog, public; UPDATE s1.r SET id = 4 WHERE id::text LIKE 'x';" +
					" INSERT INTO public.t VALUES (1); DROP TABLE s1.d;" +
					" UPDATE s1.r SET id = 5 WHERE id::text ILIKE 'x';",
			},
			want: []string{
				"insert s1.q 1", "insert s1.r 1",
				"insert ? 1", "insert ? 1", "insert public.log 1",
				"insert ? 2",
				"update ? 1", "insert ? 3", "update s1.r 1",
				"update ? 1", "insert ? 1", "update s1.r 1",
			},
		},
		{
			name: "関数を呼びうる文の後ろにイベントトリガーを動かしうる文が無ければ、関数が作ったイベントトリガーは動かない",
			statements: []string{
				"CREATE TABLE t (id int); CREATE TABLE u (id int);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" ALTER TABLE public.t RENAME TO t_old; CREATE TABLE public.t (id int); END $f$;" +
					" CREATE FUNCTION mk() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" CREATE EVENT TRIGGER et ON ddl_command_end EXECUTE FUNCTION public.ef(); RETURN 1; END $f$;" +
					" CREATE FUNCTION rm() RETURNS int LANGUAGE plpgsql AS $f$ BEGIN" +
					" DROP EVENT TRIGGER et; RETURN 1; END $f$;",
				"INSERT INTO public.t VALUES (1); SELECT mk() INTO x; SELECT rm();",
				"INSERT INTO public.t VALUES (1), (2); CREATE TABLE w (id int); SELECT * INTO TEMP u FROM public.t;",
			},
			want: []string{"insert public.t 1", "insert public.t 2"},
		},
		{
			name: "流す前か後にイベントトリガーがあれば、止めたものも、問い合わせの中で止めるか消すものも、動いたものとする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE s1.a (id int); CREATE TABLE s1.b (id int);" +
					" CREATE TABLE s1.c (id int); CREATE TABLE s1.d (id int);" +
					" CREATE FUNCTION mv() RETURNS void LANGUAGE plpgsql AS $f$ BEGIN" +
					" EXECUTE format('ALTER TABLE public.t RENAME TO %I', 't_' || txid_current());" +
					" CREATE TABLE public.t (id int); END $f$;" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" PERFORM mv(); ALTER EVENT TRIGGER et DISABLE; END $f$;" +
					" CREATE FUNCTION on_et() RETURNS void LANGUAGE plpgsql AS $f$ BEGIN" +
					" ALTER EVENT TRIGGER et ENABLE; END $f$;",
				"CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION ef();",
				"INSERT INTO public.t VALUES (1); DROP TABLE s1.a;",
				"SELECT on_et(); INSERT INTO public.t VALUES (1), (2); DROP TABLE s1.b;",
				"CREATE OR REPLACE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" PERFORM mv(); DROP EVENT TRIGGER et; END $f$; ALTER EVENT TRIGGER et ENABLE;",
				"INSERT INTO public.t VALUES (1), (2), (3); DROP TABLE s1.c;",
				"INSERT INTO public.t VALUES (1), (2), (3), (4); DROP TABLE s1.d;",
			},
			want: []string{"insert ? 1", "insert ? 2", "insert ? 3", "insert public.t 4"},
		},
		{
			name: "トランザクションの中で SET TRANSACTION を流す問い合わせは、前にイベントトリガーを引かずに、動いたものとする",
			statements: []string{
				"CREATE TABLE t (id int);",
				"BEGIN;",
				"SET TRANSACTION ISOLATION LEVEL SERIALIZABLE; INSERT INTO t VALUES (1); CREATE TABLE u (id int);",
				"COMMIT;",
				"INSERT INTO t VALUES (1), (2); CREATE TABLE w (id int);",
			},
			want: []string{"insert ? 1", "insert public.t 2"},
		},
		{
			name: "pg_event_trigger という一時表があっても、カタログのイベントトリガーを引く",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE t (id int); CREATE TABLE s1.zz (id int);" +
					" CREATE FUNCTION ef() RETURNS event_trigger LANGUAGE plpgsql AS $f$ BEGIN" +
					" ALTER TABLE public.t RENAME TO t_old; CREATE TABLE public.t (id int); END $f$;" +
					" CREATE EVENT TRIGGER et ON sql_drop EXECUTE FUNCTION ef();",
				"CREATE TEMP TABLE pg_event_trigger (evtenabled char);",
				"INSERT INTO public.t VALUES (1); DROP TABLE s1.zz;",
				"DROP EVENT TRIGGER et; DROP TABLE pg_temp.pg_event_trigger;" +
					" CREATE TEMP TABLE pg_event_trigger (id int);",
				"INSERT INTO public.t VALUES (1), (2); CREATE TABLE other (id int);",
			},
			want: []string{"insert ? 1", "insert public.t 2"},
		},
		{
			name: "search_path で pg_catalog より前のスキーマの演算子があっても、カタログの演算子でテーブルを引く",
			statements: []string{
				"CREATE TABLE aaa (id int); CREATE TABLE t (id int);" +
					" CREATE FUNCTION myeq(oid, regclass) RETURNS bool LANGUAGE sql AS 'SELECT true';" +
					" CREATE OPERATOR public.= (LEFTARG = oid, RIGHTARG = regclass, FUNCTION = myeq);",
				"SET search_path = public, pg_catalog;",
				"INSERT INTO t VALUES (1);",
			},
			want: []string{"insert public.t 1"},
		},
		{
			name: "COMMIT・ROLLBACK TO の後ろで、名前の引き方を変える PREPARE した文を EXECUTE する前の文は、テーブルを分からないものにする",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE items (id int); CREATE TABLE s1.items (id int);",
				"PREPARE p AS SELECT set_config('search_path', 's1', false); COMMIT;" +
					" INSERT INTO items VALUES (1), (2); EXECUTE p;",
				"SET search_path TO public; DEALLOCATE p;",
				"BEGIN; SAVEPOINT a; PREPARE p AS SELECT set_config('search_path', 's1', false); ROLLBACK TO a;" +
					" INSERT INTO items VALUES (1), (2), (3); EXECUTE p; COMMIT;",
				"SET search_path TO public; DEALLOCATE p;",
				"PREPARE p AS UPDATE pg_settings SET setting = 's1' WHERE name = 'search_path';" +
					" INSERT INTO items VALUES (1), (2), (3), (4); EXECUTE p;",
			},
			want: []string{"insert ? 2", "insert ? 3", "insert ? 4"},
		},
		{
			name: "UESCAPE の文字をドル引用符や E'…' で書いたセーブポイントまで戻した文も数えない",
			statements: []string{
				table,
				"BEGIN; INSERT INTO t VALUES (1, 1); SAVEPOINT U&\"!0073p\" UESCAPE $$!$$;" +
					" INSERT INTO t VALUES (2, 1); ROLLBACK TO sp; SAVEPOINT U&\"\\0073q\" UESCAPE E'\\\\';" +
					" INSERT INTO t VALUES (3, 1); ROLLBACK TO sq; COMMIT;",
			},
			want: []string{"insert public.t 1"},
		},
		{
			name: "制約で作った同じ名前の索引を、行を変えたテーブルとして引かない",
			statements: []string{
				"CREATE SCHEMA s2; CREATE TABLE items (id int); CREATE TABLE s2.x (id int);",
				"SET search_path TO s2, public; INSERT INTO items VALUES (1), (2);" +
					" ALTER TABLE s2.x ADD CONSTRAINT items PRIMARY KEY (id);",
			},
			want: []string{"insert ? 2"},
		},
		{
			name: "INTO の後ろの TEMP を名前とする SELECT … INTO、括弧の中の INTO、63 バイトで切った名前を、名前の変化と見る",
			statements: []string{
				"CREATE SCHEMA a; CREATE SCHEMA s2; CREATE TABLE temp (id int); CREATE TABLE t1 (id int);" +
					" CREATE TABLE " + strings.Repeat("n", 63) + " (id int);",
				"SET search_path TO s2, public; INSERT INTO temp VALUES (1); SELECT 1 AS id INTO temp FROM t1;",
				"SET search_path TO a, public;" +
					" INSERT INTO t1 VALUES (1), (2); WITH x AS (SELECT 1 AS id) (SELECT * INTO a.t1 FROM x);",
				"SET search_path TO public;",
				"INSERT INTO " + strings.Repeat("n", 63) + " VALUES (1), (2), (3);" +
					" CREATE TEMP TABLE " + strings.Repeat("n", 70) + " (id int);",
			},
			want: []string{"insert ? 1", "insert ? 2", "insert ? 3"},
		},
		{
			name: "AS を省いた insert の別名・列の後ろの INTO を名前の変化と見て、xmlelement の NAME の後ろの into は INTO と読まない",
			statements: []string{
				"CREATE SCHEMA s1; CREATE TABLE items (id int); CREATE TABLE log (id int);" +
					" CREATE TABLE m (id int, insert int); INSERT INTO m VALUES (1, 1);",
				"SET search_path TO s1, public;" +
					" INSERT INTO items VALUES (1), (2); SELECT insert INTO items FROM public.m;",
				"SET search_path TO public; INSERT INTO log VALUES (1), (2), (3);" +
					" SELECT 1 AS id INTO fresh FROM (SELECT xmlelement(name into) AS e) q;",
			},
			want: []string{"insert public.m 1", "insert ? 2", "insert public.log 3"},
		},
		{
			name: "63 バイトで切ると同じになるセーブポイントと、savepoint という名前のセーブポイントまで戻した文を数えない",
			statements: []string{
				table,
				"BEGIN; INSERT INTO t VALUES (1, 1); SAVEPOINT " + strings.Repeat("s", 64) + ";" +
					" INSERT INTO t VALUES (2, 1), (3, 1); ROLLBACK TO " + strings.Repeat("s", 63) + "; COMMIT;",
				"BEGIN; SAVEPOINT a; INSERT INTO t VALUES (4, 1); SAVEPOINT savepoint;" +
					" INSERT INTO t VALUES (5, 1), (6, 1); ROLLBACK TO savepoint; RELEASE savepoint; COMMIT;",
			},
			want: []string{"insert public.t 1", "insert public.t 1"},
		},
		{
			name: "LATIN1 の DB では、PostgreSQL がバイトで切る 63 バイトより長い ASCII の外の名前のセーブポイントを、分からないものにする",
			statements: []string{
				table,
				`BEGIN; SAVEPOINT "` + strings.Repeat("é", 31) + `"; INSERT INTO t VALUES (1, 1);` +
					` SAVEPOINT "` + strings.Repeat("é", 32) + `"; INSERT INTO t VALUES (2, 1), (3, 1);` +
					` ROLLBACK TO "` + strings.Repeat("é", 31) + `";` +
					` INSERT INTO t VALUES (4, 1), (5, 1), (6, 1); COMMIT;`,
				`BEGIN; INSERT INTO t VALUES (7, 1); SAVEPOINT "` + strings.Repeat("é", 32) + `";` +
					` INSERT INTO t VALUES (8, 1); ROLLBACK TO "` + strings.Repeat("é", 32) + `x"; COMMIT;`,
			},
			encoding: "LATIN1",
			want:     []string{"unknown ? ?", "insert public.t 3", "insert public.t 1"},
		},
		{
			name: "LATIN1 の DB では、PostgreSQL が文字の途中で切る名前の対象を引かずに、分からないものにする",
			statements: []string{
				`CREATE TABLE "` + strings.Repeat("é", 32) + `" (id int);`,
				`CREATE TABLE "é` + strings.Repeat("a", 70) + `" (id int); CREATE TABLE ` + strings.Repeat("a", 70) +
					` (id int);`,
				`INSERT INTO "` + strings.Repeat("é", 32) + `" VALUES (1), (2);`,
				`INSERT INTO "é` + strings.Repeat("a", 70) + `" VALUES (3);`,
				`INSERT INTO "` + strings.Repeat("a", 70) + `" VALUES (4);`,
			},
			encoding: "LATIN1",
			want:     []string{"insert ? 2", "insert ? 1", "insert public." + strings.Repeat("a", 63) + " 1"},
		},
		{
			name: "LATIN1 の DB では、バイトで切ったスキーマの名前も、カタログと同じに UTF-8 に直す",
			statements: []string{
				`CREATE SCHEMA "` + strings.Repeat("é", 32) + `";` +
					` CREATE TABLE "` + strings.Repeat("é", 32) + `".t (id int);`,
				`SET search_path TO "` + strings.Repeat("é", 32) + `";`,
				`INSERT INTO t VALUES (1), (2);`,
			},
			encoding: "LATIN1",
			want:     []string{"insert " + strings.Repeat("Ã©", 31) + "Ã.t 2"},
		},
		{
			name: "SQL_ASCII の DB では、カタログから引いた名前が UTF-8 でなければ、テーブルを分からないものにする",
			statements: []string{
				`CREATE SCHEMA "` + strings.Repeat("é", 32) + `";` +
					` CREATE TABLE "` + strings.Repeat("é", 32) + `".t (id int);`,
				`SET search_path TO "` + strings.Repeat("é", 32) + `";`,
				`INSERT INTO t VALUES (1), (2);`,
			},
			encoding: "SQL_ASCII",
			want:     []string{"insert ? 2"},
		},
		{
			name: "EUC_JP の DB に UTF8 で送ると、ASCII の外の文字の名前のセーブポイントと、名前を変える文を分からないものにする",
			statements: []string{
				table + `CREATE SCHEMA postgres; CREATE SCHEMA s3; CREATE TABLE "日本" (id int);` +
					` CREATE TABLE postgres."` + strings.Repeat("é", 21) + `" (id int);` +
					` CREATE TABLE public."` + strings.Repeat("é", 21) + `" (id int);`,
				`BEGIN; SAVEPOINT "` + strings.Repeat("é", 21) + `"; INSERT INTO t VALUES (1, 1);` +
					` SAVEPOINT "` + strings.Repeat("é", 22) + `"; INSERT INTO t VALUES (2, 1), (3, 1);` +
					` ROLLBACK TO "` + strings.Repeat("é", 21) + `";` +
					` INSERT INTO t VALUES (4, 1), (5, 1), (6, 1), (7, 1); COMMIT;`,
				`INSERT INTO "` + strings.Repeat("é", 21) + `" VALUES (1), (2);` +
					` ALTER TABLE postgres."` + strings.Repeat("é", 22) + `" SET SCHEMA s3;`,
				`INSERT INTO "日本" VALUES (1);`,
			},
			encoding: "EUC_JP", query: "&client_encoding=UTF8",
			want: []string{"unknown ? ?", "insert public.t 4", "insert ? 2", "insert postgres.日本 1"},
		},
		{
			name: "UTF8 の DB に LATIN1 で送ると、ASCII の外の文字の名前のセーブポイントを分からないものにする",
			statements: []string{
				table,
				`BEGIN; SAVEPOINT "` + strings.Repeat("é", 16) + `"; INSERT INTO t VALUES (1, 1);` +
					` SAVEPOINT "` + strings.Repeat("é", 17) + `"; INSERT INTO t VALUES (2, 1), (3, 1);` +
					` ROLLBACK TO "` + strings.Repeat("é", 16) + `";` +
					` INSERT INTO t VALUES (4, 1), (5, 1), (6, 1), (7, 1); COMMIT;`,
			},
			query: "&client_encoding=LATIN1",
			want:  []string{"unknown ? ?", "insert public.t 4"},
		},
		{
			name: "前の問い合わせで LATIN1 にした後の、ASCII の外の文字の名前の対象は、持ち越した一時表の名前と比べられないので引かない",
			statements: []string{
				`CREATE TABLE "Ã©" (id int);`,
				`BEGIN; CREATE TEMP TABLE "Ã©" (id int) ON COMMIT DROP;`,
				`SET client_encoding = 'LATIN1';`,
				`INSERT INTO "é" VALUES (1); COMMIT;`,
			},
			encoding: "UTF8",
			want:     []string{"insert ? 1"},
		},
		{
			name: "LATIN1 の DB で前の問い合わせで UTF8 にした後の対象も、持ち越した一時表の名前と比べられないので引かない",
			statements: []string{
				`CREATE TABLE "é" (id int);`,
				`BEGIN; CREATE TEMP TABLE "é" (id int) ON COMMIT DROP;`,
				`SET client_encoding = 'UTF8';`,
				`INSERT INTO "Ã©" VALUES (1); COMMIT;`,
			},
			encoding: "LATIN1",
			want:     []string{"insert ? 1"},
		},
		{
			name: "SET LOCAL の client_encoding が COMMIT で戻っても、対象は問い合わせを受け取ったときの文字コードで引く",
			statements: []string{
				`CREATE TABLE "é" (id int); CREATE TABLE "Ã©" (id int);`,
				`BEGIN; SET LOCAL client_encoding = 'LATIN1';`,
				`INSERT INTO "é" VALUES (1); COMMIT;`,
			},
			encoding: "UTF8",
			want:     []string{"insert public.Ã© 1"},
		},
		{
			name: "問い合わせの中で client_encoding を変えても、対象は問い合わせを受け取ったときの文字コードで引く",
			statements: []string{
				table + `CREATE SCHEMA s2; CREATE TABLE public."é" (id int); CREATE TABLE s2."Ã©" (id int);`,
				`SET search_path = public, s2;`,
				`INSERT INTO t VALUES (1, 1); INSERT INTO "é" VALUES (1); SET client_encoding = 'LATIN1';`,
			},
			encoding: "UTF8",
			want:     []string{"insert public.t 1", "insert public.é 1"},
		},
		{
			name: "問い合わせの中で client_encoding を変えても、ASCII の対象を引いたスキーマの名前を UTF-8 で返す",
			statements: []string{
				`CREATE SCHEMA "Ã©"; CREATE SCHEMA "é"; CREATE TABLE "Ã©".t (id int); CREATE TABLE "é".t (id int);`,
				`SET search_path = "Ã©", public; INSERT INTO t VALUES (1); SET client_encoding = 'LATIN1';`,
			},
			encoding: "UTF8",
			want:     []string{"insert Ã©.t 1"},
		},
		{
			name: "前の問い合わせで LATIN1 にした後の対象は、サーバーが直した名前で引き、UTF-8 で返す",
			statements: []string{
				`CREATE TABLE "é" (id int); CREATE TABLE "Ã©" (id int);`,
				`SET client_encoding = 'LATIN1';`,
				`INSERT INTO "é" VALUES (1);`,
			},
			encoding: "UTF8",
			want:     []string{"insert public.Ã© 1"},
		},
		{
			name: "LATIN1 にした後も、LATIN1 に無い文字のスキーマの対象を引ける",
			statements: []string{
				`CREATE SCHEMA "日本"; CREATE TABLE "日本".t (id int);`,
				`SET search_path = "日本", public;`,
				`SET client_encoding = 'LATIN1';`,
				`INSERT INTO t VALUES (1);`,
			},
			encoding: "UTF8",
			want:     []string{"insert 日本.t 1"},
		},
		{
			name: "トランザクションの中で LATIN1 にした後に表を引いても、版の後の文を流せる",
			statements: []string{
				`CREATE SCHEMA "日本"; CREATE TABLE "日本".t (id int); CREATE TABLE "Ã©" (id int);`,
				`SET search_path = "日本", public;`,
				`BEGIN; SET LOCAL client_encoding = 'LATIN1';`,
				`INSERT INTO t VALUES (1);`,
				`INSERT INTO "é" VALUES (1), (2);`,
				`INSERT INTO t VALUES (2), (3), (4); COMMIT;`,
				`INSERT INTO "Ã©" VALUES (3);`,
			},
			encoding: "UTF8",
			want:     []string{"insert 日本.t 1", "insert public.Ã© 2", "insert 日本.t 3", "insert public.Ã© 1"},
		},
		{
			name: "SJIS にした後の ASCII の外のバイトの名前の対象を書いた問い合わせの行の変化は unknown にする",
			statements: []string{
				table + `CREATE TABLE "ソ" (id int);`,
				`SET client_encoding = 'SJIS';`,
				"INSERT INTO \x83\x5c VALUES (1);",
				"INSERT INTO \"\x83\x5c\" VALUES (1), (2);",
				`INSERT INTO t VALUES (1, 1);`,
			},
			encoding: "UTF8",
			want:     []string{"unknown ? ?", "unknown ? ?", "insert public.t 1"},
		},
		{
			name: "SHIFT_JIS_2004 にした後の ASCII の外のバイトの名前の対象を書いた問い合わせも unknown にする",
			statements: []string{
				table + `CREATE TABLE "ソ" (id int);`,
				`SET client_encoding = 'SHIFT_JIS_2004';`,
				"INSERT INTO \x83\x5c VALUES (1);",
				`INSERT INTO t VALUES (1, 1);`,
			},
			encoding: "UTF8",
			want:     []string{"unknown ? ?", "insert public.t 1"},
		},
		{
			name: "SJIS の接続で ASCII の外のバイトを書いた問い合わせは、文の区切りが分からないので、行の変化を unknown にする",
			statements: []string{
				`CREATE TABLE a (id int); CREATE TABLE b (id int);`,
				`SET client_encoding = 'SJIS';`,
				"SELECT E'\x83\x5c'; INSERT INTO a VALUES (1); SELECT '; INSERT INTO b VALUES (1); SELECT 1; --';",
			},
			encoding: "UTF8",
			want:     []string{"unknown ? ?"},
		},
		{
			name: "SJIS の接続で文を組まない問い合わせのセーブポイントまで、後の問い合わせで戻した行を数えない",
			statements: []string{
				table,
				`SET client_encoding = 'SJIS';`,
				"BEGIN; INSERT INTO t VALUES (1, 1); SAVEPOINT s; INSERT INTO t VALUES (2, 1); SELECT '\x83\x5c';",
				`ROLLBACK TO s; RELEASE s; COMMIT;`,
			},
			encoding: "UTF8",
			want:     []string{"unknown ? ?"},
		},
		{
			name: "SJIS の接続で文を組まない問い合わせの SET LOCAL search_path は、COMMIT の前に引く対象を分からないものにする",
			statements: []string{
				table + `CREATE SCHEMA s2; CREATE TABLE s2.t (id int PRIMARY KEY, v int);`,
				`SET client_encoding = 'SJIS';`,
				"BEGIN; SET LOCAL search_path = s2, public; SELECT '\x83\x5c';",
				`INSERT INTO t VALUES (1, 1); COMMIT;`,
			},
			encoding: "UTF8",
			want:     []string{"insert ? 1"},
		},
		{
			name: "SJIS の接続で文を組まない問い合わせの、行を変える CTE の SELECT と EXPLAIN ANALYZE は unknown にする",
			statements: []string{
				table,
				`SET client_encoding = 'SJIS';`,
				"WITH x AS (INSERT INTO t VALUES (1, 1) RETURNING id) SELECT id, '\x83\x5c' FROM x;",
				"EXPLAIN (ANALYZE) INSERT INTO t SELECT 2, length('\x83\x5c');",
			},
			encoding: "UTF8",
			want:     []string{"unknown ? ?", "unknown ? ?"},
		},
		{
			name: "SJIS の接続で文を組まない問い合わせの ROLLBACK TO の後も、セーブポイントまで戻した行を数えない",
			statements: []string{
				table,
				`SET client_encoding = 'SJIS';`,
				`BEGIN; SAVEPOINT a;`,
				"ROLLBACK TO a; SELECT '\x83\x5c';",
				`INSERT INTO t VALUES (1, 1); ROLLBACK TO a; COMMIT;`,
			},
			encoding: "UTF8",
			want:     []string{"unknown ? ?"},
		},
		{
			name: "SJIS の接続で文を組まない問い合わせの、準備した INSERT の EXPLAIN ANALYZE EXECUTE は unknown にする",
			statements: []string{
				table + `PREPARE p AS INSERT INTO t VALUES (1, 1);`,
				`SET client_encoding = 'SJIS';`,
				"EXPLAIN ANALYZE EXECUTE p; -- \x83\x5c\n",
			},
			encoding: "UTF8",
			want:     []string{"unknown ? ?"},
		},
		{
			name: "トランザクションの中のコメントだけの問い合わせは、COMMIT の前に引く対象を変えない",
			statements: []string{
				table,
				`BEGIN;`,
				"-- コメントだけ\n",
				`INSERT INTO t VALUES (1, 1); COMMIT;`,
			},
			encoding: "UTF8",
			want:     []string{"insert public.t 1"},
		},
		{
			name: "LATIN1 の DB の既定の接続では、対象の名前をカタログと同じに UTF-8 に直す",
			statements: []string{
				`CREATE TABLE "é" (id int);`,
				`INSERT INTO "é" VALUES (1);`,
			},
			encoding:    "LATIN1",
			fromCatalog: true,
		},
		{
			name: "SQL_ASCII の DB では、対象の名前をカタログと同じに直さずに受ける",
			statements: []string{
				`CREATE TABLE "é" (id int);`,
				`INSERT INTO "é" VALUES (1);`,
			},
			encoding:    "SQL_ASCII",
			fromCatalog: true,
		},
		{
			name: "SQL_ASCII にした後も、ASCII の外の名前の対象とスキーマを引き、版の後の文を流せる",
			statements: []string{
				`CREATE SCHEMA "日本"; CREATE TABLE "日本".t (id int); CREATE TABLE "é" (id int);`,
				`SET search_path = "日本", public;`,
				`BEGIN; SET LOCAL client_encoding = 'SQL_ASCII';`,
				`INSERT INTO t VALUES (1);`,
				`INSERT INTO "é" VALUES (1), (2); COMMIT;`,
				`INSERT INTO t VALUES (2), (3), (4);`,
			},
			encoding: "UTF8",
			want:     []string{"insert 日本.t 1", "insert public.é 2", "insert 日本.t 3"},
		},
		{
			name: "接続の client_encoding がサーバーと違えば、対象はサーバーが直した名前で引き、UTF-8 で返す",
			statements: []string{
				`CREATE SCHEMA "é"; CREATE TABLE "é".t (id int);` +
					` CREATE TABLE "é" (id int); CREATE TABLE U&"\00e9" (id int);`,
				`INSERT INTO "é" VALUES (1);`,
				`SET search_path = "é", public;`,
				`INSERT INTO t VALUES (1), (2);`,
			},
			encoding: "UTF8", query: "&client_encoding=LATIN1",
			want: []string{"insert public.Ã© 1", "insert Ã©.t 2"},
		},
		{
			name:       "引用符で囲んだ ANALYZE の EXPLAIN で行を変える文は unknown にする",
			statements: []string{table, `EXPLAIN ("analyze") INSERT INTO t VALUES (1, 1);`},
			want:       []string{"unknown ? ?"},
		},
		{
			name:          "囲んだために断られて流し直した版は、取り消した分を数えない",
			statements:    []string{table, "INSERT INTO t VALUES (1, 1);", "CREATE INDEX CONCURRENTLY ix_t ON t (v);"},
			inTransaction: true,
			want:          []string{"insert public.t 1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			url := mustURL(t, caseDatabase(t, server, tt.encoding, "C").Reveal()+tt.query)

			got := runDataChanges(t, url, tt.statements, tt.inTransaction)
			if tt.fromCatalog {
				tt.want = catalogInserts(t, url)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("changes = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestMigrationRunnerLowersNonASCIINames は、lc_ctype が C でない 1 バイトの文字コードの DB で、PostgreSQL が引用符の無い
// 名前の ASCII の外のバイトを小文字にする形を確かめる。musl の alpine のイメージでは、そうした DB を作れないので、
// glibc のイメージで立て、PostgreSQL を起動する前に、イメージに無いロケールを作る。
func TestMigrationRunnerLowersNonASCIINames(t *testing.T) {
	t.Parallel()

	tag, _, _ := strings.Cut(domain.DefaultPostgresVersion, "-")
	server := startServerImage(t, tag,
		"localedef -i en_US -c -f ISO-8859-1 -A /usr/share/locale/locale.alias "+latin1Locale+
			" && localedef -i ru_RU -c -f KOI8-R -A /usr/share/locale/locale.alias "+koi8rLocale)

	savepoints := []string{
		"CREATE TABLE t (id int PRIMARY KEY, v int);",
		`BEGIN; SAVEPOINT É; INSERT INTO t VALUES (1, 1); SAVEPOINT "É"; INSERT INTO t VALUES (2, 1), (3, 1);` +
			` ROLLBACK TO É; INSERT INTO t VALUES (4, 1), (5, 1), (6, 1), (7, 1); COMMIT;`,
	}

	tests := []struct {
		name, encoding, locale string
		statements             []string
		want                   []string
	}{
		{
			name:     "C でないロケールでは、引用符の無い ASCII の外の文字の名前のセーブポイントを、分からないものにする",
			encoding: "LATIN1", locale: latin1Locale, statements: savepoints,
			want: []string{"unknown ? ?", "insert public.t 4"},
		},
		{
			name:     "C のロケールでは、小文字にしないので、同じ名前のセーブポイントとして数える",
			encoding: "LATIN1", locale: "C", statements: savepoints,
			want: []string{"insert public.t 1", "insert public.t 4"},
		},
		{
			name:     "KOI8-R のロケールで、引用符の無い ASCII の外の文字の名前の対象は、後ろの文の名前の変化と比べられないので引かない",
			encoding: "KOI8R", locale: koi8rLocale,
			statements: []string{
				"CREATE TABLE ó (id int); CREATE TABLE other (id int);",
				`INSERT INTO ó VALUES (1); ALTER TABLE "ã" RENAME TO gone; ALTER TABLE other RENAME TO "ã";`,
			},
			want: []string{"insert ? 1"},
		},
		{
			name:     "KOI8-R のロケールでも、名前の変化が無ければ、引用符の無い ASCII の外の文字の名前の対象を引く",
			encoding: "KOI8R", locale: koi8rLocale,
			statements: []string{"CREATE TABLE ó (id int);", "INSERT INTO ó VALUES (1);"},
			want:       []string{"insert public.цё 1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := runDataChanges(t, caseDatabase(t, server, tt.encoding, tt.locale), tt.statements, false)
			if !slices.Equal(got, tt.want) {
				t.Errorf("changes = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestMigrationRunnerExecDiscardsRows は、行を返す文を流しても、Exec が行を持たずに読み捨てることを確かめる。
// 割り当てたメモリの量で見るので、ほかのテストと並べて流さない。
//
//nolint:paralleltest // 並べて流すと、ほかのテストが割り当てたメモリも数えてしまう
func TestMigrationRunnerExecDiscardsRows(t *testing.T) {
	db := provide(t, startServer(t))
	t.Cleanup(func() {
		if err := db.Release(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Release: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()

	session, err := NewMigrationRunner().Connect(ctx, db.URL)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	defer func() {
		if closeErr := session.Close(context.WithoutCancel(ctx)); closeErr != nil {
			t.Errorf("Close: %v", closeErr)
		}
	}()

	// 200 万行を返す。行を全部持つと、数百 MB を割り当てる。
	const sql = "SELECT g FROM generate_series(1, 2000000) g;"

	// maxAlloc は、Exec が割り当ててよいメモリの量。行を持たなければ、受け取る口の大きさ（数 MB）で収まる。
	const maxAlloc = 64 << 20

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	if err := session.Exec(ctx, sql, 1); err != nil {
		t.Fatalf("Exec: %v", err)
	}

	runtime.ReadMemStats(&after)

	got := after.TotalAlloc - before.TotalAlloc
	t.Logf("Exec allocated %d MB", got>>20)

	if got > maxAlloc {
		t.Errorf("Exec allocated %d MB, want at most %d MB", got>>20, maxAlloc>>20)
	}
}

// TestMigrationRunnerDataChangesExamples は、examples/postgres の版を順に流し、データ投入・データ更新の版だけが、
// デザイン（変更履歴の「データ更新 categories 4 行」など）と同じテーブルと行数を返すことを確かめる。
func TestMigrationRunnerDataChangesExamples(t *testing.T) {
	t.Parallel()

	db := provide(t, startServer(t))
	t.Cleanup(func() {
		if err := db.Release(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Release: %v", err)
		}
	})

	files, err := filepath.Glob(filepath.Join(examplesDir, "V*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations: %v %v", files, err)
	}

	slices.SortFunc(files, func(a, b string) int { return fileVersion(t, a).Compare(fileVersion(t, b)) })

	want := map[string][]string{
		"1.0.16": {"insert public.categories 4"},
		"1.0.20": {"update public.categories 4"},
		"1.0.25": {"insert public.tenants 1"},
	}

	for _, f := range files {
		sql, readErr := os.ReadFile(f)
		if readErr != nil {
			t.Fatal(readErr)
		}

		stmts := domain.SplitPostgresSQL(string(sql))
		texts := make([]string, 0, len(stmts))

		for _, st := range stmts {
			texts = append(texts, st.SQL())
		}

		version := fileVersion(t, f).String()
		if got := runDataChanges(t, db.URL, texts, true); !slices.Equal(got, want[version]) {
			t.Errorf("version %s: changes = %q, want %q", version, got, want[version])
		}
	}
}

// runDataChanges は、1 本の接続で statements を順に流し、DataChanges が返す、文が変えた行を「<種類> <テーブル> <行数>」の形で
// 返す。分からないテーブルと行数は「?」にする。inTransaction なら、erv と同じく Transaction で囲む。
func runDataChanges(t *testing.T, url domain.DatabaseURL, statements []string, inTransaction bool) []string {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()

	session, err := NewMigrationRunner().Connect(ctx, url)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	run := func() error {
		for _, sql := range statements {
			if execErr := session.Exec(ctx, sql, 1); execErr != nil {
				return execErr
			}
		}

		return nil
	}

	if inTransaction {
		err = session.Transaction(ctx, run)
	} else {
		err = run()
	}

	changes := session.DataChanges()

	if closeErr := session.Close(context.WithoutCancel(ctx)); closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	var texts []string

	for _, c := range changes {
		table, rows := "?", "?"
		if name, ok := c.Table(); ok {
			table = name.String()
		}

		if n, ok := c.Rows(); ok {
			rows = strconv.FormatInt(n, 10)
		}

		texts = append(texts, strings.Join([]string{string(c.Kind()), table, rows}, " "))
	}

	return texts
}

func catalogInserts(t *testing.T, url domain.DatabaseURL) []string {
	t.Helper()

	schema, err := NewCatalogReader().Read(t.Context(), url)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	var want []string
	for _, table := range schema.Tables() {
		want = append(want, "insert "+table.Name().String()+" 1")
	}

	return want
}

// latin1Locale と koi8rLocale は、TestMigrationRunnerLowersNonASCIINames がサーバーに作る、C でない 1 バイトの
// 文字コードのロケール。
const (
	latin1Locale = "en_US.ISO-8859-1"
	koi8rLocale  = "ru_RU.KOI8-R"
)

func caseDatabase(t *testing.T, server domain.DatabaseURL, encoding, locale string) domain.DatabaseURL {
	t.Helper()

	if encoding == "" {
		db := provide(t, server)
		t.Cleanup(func() {
			if err := db.Release(context.WithoutCancel(t.Context())); err != nil {
				t.Errorf("Release: %v", err)
			}
		})

		return db.URL
	}

	name := "encoding_" + randomName()
	execSQL(t, connectT(t, server), "CREATE DATABASE "+name+" ENCODING '"+encoding+
		"' LC_COLLATE '"+locale+"' LC_CTYPE '"+locale+"' TEMPLATE template0")

	return server.WithDatabase(name)
}
