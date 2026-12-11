package domain_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestMySQLColumnRenames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		server     string
		statements []string
		want       []string
	}{
		{
			name:       "RENAME COLUMN",
			statements: []string{"ALTER TABLE contacts RENAME COLUMN tel TO phone;"},
			want:       []string{"contacts.tel -> phone"},
		},
		{
			name:       "CHANGE は COLUMN を省けて、型も変えられる",
			statements: []string{"ALTER TABLE t CHANGE a b bigint NOT NULL, CHANGE COLUMN c d text"},
			want:       []string{"t.a -> b", "t.c -> d"},
		},
		{
			name:       "引用符の名前と、DB 名で修飾したテーブル",
			statements: []string{"ALTER TABLE `app`.`my t` RENAME COLUMN `a``b` TO `c d`"},
			want:       []string{"my t.a`b -> c d"},
		},
		{
			name: "1 つのファイルに複数の文と、ONLINE・IGNORE",
			statements: []string{
				"CREATE TABLE t (a int, b int);\n" +
					"ALTER ONLINE IGNORE TABLE t RENAME COLUMN a TO x;\n" +
					"ALTER TABLE u ADD COLUMN z int, RENAME COLUMN p TO q;",
			},
			want: []string{"t.a -> x", "u.p -> q"},
		},
		{
			name:       "続けて変えたものは前と後の組にまとめ、大文字と小文字を区別しない",
			statements: []string{"ALTER TABLE t RENAME COLUMN a TO b;", "ALTER TABLE t RENAME COLUMN B TO c;"},
			want:       []string{"t.a -> c"},
		},
		{
			name: "入れ替え",
			statements: []string{
				"ALTER TABLE t RENAME COLUMN a TO tmp, RENAME COLUMN b TO a; ALTER TABLE t RENAME COLUMN tmp TO b;",
			},
			want: []string{"t.a -> b", "t.b -> a"},
		},
		{
			name:       "変えて戻したものは返さない",
			statements: []string{"ALTER TABLE t RENAME COLUMN a TO b; ALTER TABLE t RENAME COLUMN b TO a;"},
			want:       nil,
		},
		{
			name: "文字列・コメントの中と、ほかの変更は読まない",
			statements: []string{
				"-- ALTER TABLE t RENAME COLUMN a TO b;\n" +
					"# ALTER TABLE t RENAME COLUMN c TO d;\n" +
					"/* ALTER TABLE t RENAME COLUMN e TO f; */\n" +
					"INSERT INTO t VALUES ('ALTER TABLE t RENAME COLUMN g TO h;');\n" +
					"ALTER TABLE t RENAME INDEX i TO j, RENAME TO u, ADD CHECK (a IN (1, 2)), MODIFY k int;\n" +
					"ALTER TABLE t CHANGE;\n",
			},
			want: nil,
		},
		{
			name: "手続きの本体の BEGIN・THEN・ELSE・DO・LOOP・REPEAT の直後",
			statements: []string{
				"CREATE PROCEDURE p() BEGIN ALTER TABLE t RENAME COLUMN a TO a2; END ",
				"CREATE PROCEDURE p() BEGIN DECLARE n int; IF n = 0 THEN ALTER TABLE t RENAME COLUMN b TO b2; " +
					"ELSE ALTER TABLE t RENAME COLUMN c TO c2; END IF; END ",
				"CREATE PROCEDURE p() BEGIN WHILE 0 DO ALTER TABLE t CHANGE d d2 int; END WHILE; " +
					"l: LOOP ALTER TABLE t RENAME COLUMN e TO e2; LEAVE l; END LOOP; " +
					"REPEAT ALTER TABLE t RENAME COLUMN f TO f2; UNTIL 1 END REPEAT; END ",
			},
			want: []string{"t.a -> a2", "t.b -> b2", "t.c -> c2", "t.d -> d2", "t.e -> e2", "t.f -> f2"},
		},
		{
			name:       "文の途中の ALTER TABLE は読まない",
			statements: []string{"SELECT 'x' AS ALTER TABLE t RENAME COLUMN a TO b;"},
			want:       nil,
		},
		{
			name: "実行コメントの中は SQL として読む（版の番号の有無を問わない）",
			statements: []string{
				"/*!80000 ALTER TABLE t RENAME COLUMN a TO b */;\n/*! ALTER TABLE t CHANGE c d int */;\n" +
					"ALTER TABLE t /*!80000 RENAME COLUMN e TO f */;",
			},
			want: []string{"t.a -> b", "t.c -> d", "t.e -> f"},
		},
		{
			name:       "1 つの ALTER TABLE の中の入れ替えは同時に当てる",
			statements: []string{"ALTER TABLE t RENAME COLUMN a TO b, RENAME COLUMN b TO a;"},
			want:       []string{"t.a -> b", "t.b -> a"},
		},
		{
			name:       "1 つの ALTER TABLE の中の句は連鎖させない",
			statements: []string{"ALTER TABLE t RENAME COLUMN a TO b, CHANGE b c int;"},
			want:       []string{"t.a -> b", "t.b -> c"},
		},
		{
			name: "DROP した名前は、前の列との対応を切る",
			statements: []string{
				"ALTER TABLE t DROP COLUMN y; ALTER TABLE t ADD COLUMN y varchar(10);" +
					" ALTER TABLE t RENAME COLUMN y TO y2;",
				"ALTER TABLE t RENAME COLUMN a TO b; ALTER TABLE t DROP b, ADD b int; ALTER TABLE t CHANGE b c int;",
				"ALTER TABLE t DROP INDEX z, DROP KEY z, DROP PRIMARY KEY, DROP FOREIGN KEY z, DROP CHECK z, " +
					"DROP CONSTRAINT z; ALTER TABLE t RENAME COLUMN z TO z2;",
			},
			want: []string{"t.z -> z2"},
		},
		{
			name: "DROP した列の名前へ、ほかの列の名前を変える",
			statements: []string{
				"ALTER TABLE t DROP COLUMN `y`, RENAME COLUMN x TO y; ALTER TABLE t RENAME COLUMN y TO w;",
			},
			want: []string{"t.x -> w"},
		},
		{
			name:       "括弧の中のカンマで変更を分けない",
			statements: []string{"ALTER TABLE t ADD CONSTRAINT ck CHECK (a IN (1, 2)), CHANGE a b enum('x','y')"},
			want:       []string{"t.a -> b"},
		},
		{
			name:   "版の番号がサーバーより新しい実行コメントの中は読まない（5 桁と 6 桁）",
			server: "9.7.4",
			statements: []string{
				"ALTER TABLE t ADD COLUMN k2 int;\n/*!99999 ALTER TABLE t RENAME COLUMN k TO k2 */;\n" +
					"/*!100000 ALTER TABLE t RENAME COLUMN m TO m2 */;\n" +
					"/*!90705 ALTER TABLE t RENAME COLUMN n TO n2 */;\n" +
					"/*!090704 ALTER TABLE t RENAME COLUMN a TO a2 */;\n/*!90704 ALTER TABLE t CHANGE b b2 int */;\n" +
					"/*! ALTER TABLE t RENAME COLUMN c TO c2 */;",
			},
			want: []string{"t.a -> a2", "t.b -> b2", "t.c -> c2"},
		},
		{
			name:   "読まない実行コメントは、中のコメントを 1 段だけ数え、文字列を見ずに閉じる",
			server: "9.7.4",
			statements: []string{
				"/*!99999 /* x */ ALTER TABLE t RENAME COLUMN a TO a2 */ ALTER TABLE t RENAME COLUMN b TO b2;\n" +
					"/*!99999 'x */ ALTER TABLE t RENAME COLUMN c TO c2; -- '\n" +
					"/*!99999 /* /* */ SELECT 1 */\nALTER TABLE t RENAME COLUMN d TO d2;\n" +
					"/*!99999 /* */ */ ALTER TABLE t RENAME COLUMN e TO e2;",
			},
			want: []string{"t.b -> b2", "t.c -> c2", "t.d -> d2", "t.e -> e2"},
		},
		{
			name: "イベントの定義の本体は読まない",
			statements: []string{
				"CREATE EVENT e ON SCHEDULE EVERY 1 DAY DO ALTER TABLE t RENAME COLUMN a TO a2;",
				"CREATE DEFINER = `root`@`%` EVENT IF NOT EXISTS e ON SCHEDULE EVERY 1 DAY DO BEGIN\n" +
					"  IF 1 THEN ALTER TABLE t RENAME COLUMN b TO b2; END IF;\n  SELECT CASE WHEN 1 THEN 2 END;\n" +
					"  l: LOOP ALTER TABLE t RENAME COLUMN c TO c2; LEAVE l; END LOOP;\n" +
					"  ALTER TABLE t RENAME COLUMN d TO d2;\nEND;\nALTER TABLE t RENAME COLUMN e TO e2;",
				"ALTER DEFINER = CURRENT_USER() EVENT e DO ALTER TABLE t RENAME COLUMN f TO f2",
			},
			want: []string{"t.e -> e2"},
		},
		{
			name: "BEGIN の無い手続きの本体も読む",
			statements: []string{
				"CREATE DEFINER = CURRENT_USER PROCEDURE p(IN x int) COMMENT 'c' NOT DETERMINISTIC " +
					"MODIFIES SQL DATA SQL SECURITY INVOKER ALTER TABLE t RENAME COLUMN a TO a2;",
				"CREATE PROCEDURE IF NOT EXISTS `db`.q() ALTER TABLE t CHANGE b b2 int",
			},
			want: []string{"t.a -> a2", "t.b -> b2"},
		},
		{
			name: "イベントの本体の中の関数の IF や列の begin で、本体を閉じ損ねない",
			statements: []string{
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO " +
					"UPDATE t SET c = CASE WHEN d > 0 THEN IF(e > 0, 1, 2) ELSE 3 END;\n" +
					"ALTER TABLE t RENAME COLUMN a TO a2;",
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO " +
					"UPDATE t SET c = CASE WHEN d > 0 THEN 1 ELSE IF(e > 0, 1, 2) END;\n" +
					"ALTER TABLE t RENAME COLUMN b TO b2;",
				"ALTER EVENT e DO UPDATE t SET c = CASE WHEN d > 0 THEN IF(e > 0, 1, 2) ELSE 3 END;\n" +
					"ALTER TABLE t RENAME COLUMN c TO c2;",
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO " +
					"DO IF(1, 0, 0);\nALTER TABLE t RENAME COLUMN d TO d2;",
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO UPDATE t SET begin = 1;\n" +
					"ALTER TABLE t RENAME COLUMN e TO e2;",
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO BEGIN\n  UPDATE t SET begin = 1;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN f TO f2;",
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO SET @begin = 1;\nALTER TABLE t RENAME COLUMN g TO g2;",
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO BEGIN\n  SET @loop = 1;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN h TO h2;",
			},
			want: []string{
				"t.a -> a2", "t.b -> b2", "t.c -> c2", "t.d -> d2", "t.e -> e2", "t.f -> f2", "t.g -> g2", "t.h -> h2",
			},
		},
		{
			name: "イベントの本体の中の列の end や、ハンドラーの IF で、本体を早く閉じない",
			statements: []string{
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO BEGIN\n  UPDATE t SET end = 1;\n" +
					"  ALTER TABLE t RENAME COLUMN a TO a2;\nEND;\nALTER TABLE t RENAME COLUMN b TO b2;",
				"CREATE EVENT e ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  DECLARE CONTINUE HANDLER FOR SQLEXCEPTION IF 1 THEN SET @x = 1; END IF;\n" +
					"  ALTER TABLE t RENAME COLUMN c TO c2;\nEND;\nALTER TABLE t RENAME COLUMN d TO d2;",
			},
			want: []string{"t.b -> b2", "t.d -> d2"},
		},
		{
			name: "イベントの本体の複合文（括弧の条件の IF・REPEAT・ハンドラー・ラベル・CASE）を数える",
			statements: []string{
				"CREATE EVENT e ON SCHEDULE EVERY 1 DAY DO BEGIN\n" +
					"  DECLARE EXIT HANDLER FOR SQLSTATE VALUE '42000', NOT FOUND BEGIN SELECT 1; END;\n" +
					"  IF 1 THEN IF (@x = 1) THEN SET @y = 1; END IF; END IF;\n" +
					"  WHILE @x < 1 DO IF (@x = 0) THEN SET @x = 1; END IF; END WHILE;\n" +
					"  REPEAT SET @x = @x + 1; UNTIL @x > 3 END REPEAT;\n" +
					"  l: BEGIN m: LOOP LEAVE m; END LOOP m; END l;\n" +
					"  IF (CASE WHEN @x THEN 1 END) = 1 THEN SELECT 1;\n" +
					"  ELSEIF @x THEN SELECT 2; ELSE SELECT 3; END IF;\n" +
					"  CASE @x WHEN 1 THEN SELECT CASE WHEN 1 THEN 2 END; ELSE BEGIN END; END CASE;\n" +
					"  ALTER TABLE t RENAME COLUMN a TO a2;\nEND;\nALTER TABLE t RENAME COLUMN b TO b2;",
			},
			want: []string{"t.b -> b2"},
		},
		{
			name: "イベントの本体の条件の中の、変数・列の then・do・end や囲んだラベルで、本体を早く閉じない",
			statements: []string{
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO `l`: BEGIN\n  SET @x = 1;\n" +
					"  ALTER TABLE t RENAME COLUMN a TO a2;\nEND `l`;\n" +
					"ALTER TABLE t RENAME COLUMN pa TO pa2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  IF @then THEN BEGIN SET @x = 1; END; END IF;\n  ALTER TABLE t RENAME COLUMN b TO b2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pb TO pb2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  WHILE @do < 0 DO BEGIN SET @do = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN c TO c2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pc TO pc2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  IF CASE WHEN @end = 1 THEN 1 ELSE 0 END = 5 THEN BEGIN SET @x = 1; END; END IF;\n" +
					"  ALTER TABLE t RENAME COLUMN d TO d2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pd TO pd2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  IF (SELECT CASE WHEN end = 1 THEN 1 ELSE 0 END FROM t LIMIT 1) = 5 THEN " +
					"BEGIN SET @x = 1; END; END IF;\n  ALTER TABLE t RENAME COLUMN e TO e2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pe TO pe2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n  DECLARE do INT DEFAULT 0;\n" +
					"  WHILE do < 0 DO BEGIN SET do = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN f TO f2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pf TO pf2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  CASE WHEN @then = 1 THEN BEGIN SET @x = 1; END; ELSE BEGIN END; END CASE;\n" +
					"  IF 0 THEN SET @x = 1; ELSEIF @then THEN BEGIN SET @x = 2; END; END IF;\n" +
					"  ALTER TABLE t RENAME COLUMN g TO g2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pg TO pg2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  WHILE (SELECT do FROM t LIMIT 1) < 0 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN h TO h2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN ph TO ph2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  WHILE (SELECT u.do FROM u LIMIT 1) > 0 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN i TO i2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pi TO pi2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  IF (SELECT u.case + u.if FROM u LIMIT 1) > 0 THEN BEGIN SET @x = 1; END; END IF;\n" +
					"  ALTER TABLE t RENAME COLUMN j TO j2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pj TO pj2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  IF CASE WHEN end = 1 THEN 1 ELSE end END = 5 THEN BEGIN SET @x = 1; END; END IF;\n" +
					"  REPEAT SET @x = 1; UNTIL end END REPEAT;\n  ALTER TABLE t RENAME COLUMN k TO k2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pk TO pk2;",
			},
			want: []string{
				"t.pa -> pa2", "t.pb -> pb2", "t.pc -> pc2", "t.pd -> pd2", "t.pe -> pe2", "t.pf -> pf2", "t.pg -> pg2",
				"t.ph -> ph2", "t.pi -> pi2", "t.pj -> pj2", "t.pk -> pk2",
			},
		},
		{
			name: "do という名前のイベントは、名前の後ろの DO から本体を読む",
			statements: []string{
				"CREATE EVENT do ON SCHEDULE AT '2099-01-01' DO BEGIN\n  SET @x = 1;\n" +
					"  ALTER TABLE t RENAME COLUMN a TO a2;\nEND;\nALTER TABLE t RENAME COLUMN b TO b2;",
				"CREATE EVENT IF NOT EXISTS do ON SCHEDULE AT '2099-01-01' DO BEGIN\n  SET @x = 1;\n" +
					"  ALTER TABLE t RENAME COLUMN c TO c2;\nEND;\nALTER TABLE t RENAME COLUMN d TO d2;",
				"CREATE EVENT db.do ON SCHEDULE AT '2099-01-01' DO BEGIN\n  SET @x = 1;\n" +
					"  ALTER TABLE t RENAME COLUMN e TO e2;\nEND;\nALTER TABLE t RENAME COLUMN f TO f2;",
				"ALTER EVENT ev RENAME TO do DO BEGIN\n  SET @x = 1;\n" +
					"  ALTER TABLE t RENAME COLUMN g TO g2;\nEND;\nALTER TABLE t RENAME COLUMN h TO h2;",
			},
			want: []string{"t.b -> b2", "t.d -> d2", "t.f -> f2", "t.h -> h2"},
		},
		{
			name: "手続きの本体の条件の中の、変数・列の then・do や囲んだラベルで、本体の文を読み落とさない",
			statements: []string{
				"CREATE PROCEDURE p() `l`: BEGIN\n  ALTER TABLE t RENAME COLUMN a TO a2;\nEND `l`",
				"CREATE PROCEDURE p() BEGIN\n  SET @do = 0;\n" +
					"  WHILE @do < 1 DO ALTER TABLE t RENAME COLUMN b TO b2; SET @do = 1; END WHILE;\nEND",
				"CREATE PROCEDURE p() BEGIN\n  IF @then IS NULL THEN ALTER TABLE t RENAME COLUMN c TO c2; END IF;\nEND",
				"CREATE PROCEDURE p() BEGIN\n" +
					"  `l`: LOOP ALTER TABLE t RENAME COLUMN d TO d2; LEAVE `l`; END LOOP;\nEND",
				"CREATE PROCEDURE p() BEGIN\n" +
					"  IF (SELECT COUNT(*) FROM u WHERE u.then = 1) = 0 THEN ALTER TABLE t RENAME COLUMN e TO e2; " +
					"END IF;\nEND",
				"CREATE PROCEDURE p() BEGIN\n  SET @n = 0;\n" +
					"  WHILE @n < 1 AND (SELECT COUNT(*) FROM u WHERE u.do = 1) = 0 DO " +
					"ALTER TABLE t RENAME COLUMN f TO f2; SET @n = 1; END WHILE;\nEND",
			},
			want: []string{"t.a -> a2", "t.b -> b2", "t.c -> c2", "t.d -> d2", "t.e -> e2", "t.f -> f2"},
		},
		{
			name: "条件の . で終わる数・ODBC の {d …}・LIKE の ESCAPE の後ろの値の直後の THEN・DO・END を数える",
			statements: []string{
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n  DECLARE do, end INT DEFAULT 1;\n" +
					"  IF do > 0. THEN BEGIN SET @x = 1; END; END IF;\n" +
					"  WHILE end > 0. DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  REPEAT BEGIN SET @x = 1; END; UNTIL end >= 1. END REPEAT;\n" +
					"  IF CASE WHEN do THEN 1. END = 1 THEN BEGIN SET @x = 1; END; END IF;\n" +
					"  ALTER TABLE t RENAME COLUMN a TO a2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pa TO pa2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n" +
					"  IF NOW() > {d '2020-01-01'} THEN BEGIN SET @x = 1; END; END IF;\n" +
					"  WHILE {ts '2020-01-01 00:00:00'} > NOW() DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  REPEAT BEGIN SET @x = 1; END; UNTIL NOW() > {t '00:00:00'} END REPEAT;\n" +
					"  ALTER TABLE t RENAME COLUMN b TO b2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pb TO pb2;",
				"CREATE EVENT ev ON SCHEDULE AT '2099-01-01' DO BEGIN\n  DECLARE do, end CHAR(1) DEFAULT '|';\n" +
					"  WHILE 'a' LIKE 'b' ESCAPE do DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  REPEAT BEGIN SET @x = 1; END; UNTIL 'a' LIKE 'a' ESCAPE end END REPEAT;\n" +
					"  ALTER TABLE t RENAME COLUMN c TO c2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pc TO pc2;",
				"CREATE PROCEDURE p() BEGIN\n  DECLARE do, end INT DEFAULT 1;\n" +
					"  IF do > 0. THEN ALTER TABLE t RENAME COLUMN d TO d2; END IF;\n" +
					"  WHILE end > 0. DO ALTER TABLE t RENAME COLUMN e TO e2; SET end = 0; END WHILE;\n" +
					"  IF CASE WHEN do THEN 1. END = 1 THEN ALTER TABLE t RENAME COLUMN f TO f2; END IF;\n" +
					"  IF NOW() > {d '2020-01-01'} THEN ALTER TABLE t RENAME COLUMN g TO g2; END IF;\nEND",
				"CREATE PROCEDURE p() BEGIN\n  DECLARE do CHAR(1) DEFAULT '|';\n" +
					"  WHILE 'a' LIKE 'a' ESCAPE do DO ALTER TABLE t RENAME COLUMN h TO h2; SET do = '!'; " +
					"END WHILE;\nEND",
			},
			want: []string{
				"t.pa -> pa2", "t.pb -> pb2", "t.pc -> pc2", "t.d -> d2", "t.e -> e2", "t.f -> f2", "t.g -> g2",
				"t.h -> h2",
			},
		},
		{
			name: "escape という変数は、LIKE の右辺の後ろでなければ ESCAPE と読まない",
			statements: []string{
				"CREATE PROCEDURE p() BEGIN\n  DECLARE escape INT DEFAULT 1;\n" +
					"  IF escape THEN ALTER TABLE t RENAME COLUMN a TO a2; END IF;\n" +
					"  WHILE escape DO ALTER TABLE t RENAME COLUMN b TO b2; SET escape = 0; END WHILE;\n" +
					"  IF 'a' LIKE 'a' ESCAPE escape THEN ALTER TABLE t RENAME COLUMN c TO c2; END IF;\n" +
					"  IF 1 = 1 AND escape = 0 THEN ALTER TABLE t RENAME COLUMN d TO d2; END IF;\nEND",
			},
			want: []string{"t.a -> a2", "t.b -> b2", "t.c -> c2", "t.d -> d2"},
		},
		{
			name: "ON SCHEDULE の中の @do・@a.do と括弧の中の do を、イベントの本体の始まりと読まない",
			statements: []string{
				"CREATE EVENT ev ON SCHEDULE AT @do DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN a TO a2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pa TO pa2;",
				"CREATE EVENT ev ON SCHEDULE EVERY 1 DAY STARTS COALESCE(@do, NOW()) DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN b TO b2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pb TO pb2;",
				"CREATE EVENT ev ON SCHEDULE AT TIMESTAMP(@do) DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN c TO c2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pc TO pc2;",
				"CREATE EVENT ev ON SCHEDULE EVERY @do SECOND DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN d TO d2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pd TO pd2;",
				"CREATE EVENT ev ON SCHEDULE AT NOW() + INTERVAL @do SECOND DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN e TO e2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pe TO pe2;",
				"CREATE EVENT ev ON SCHEDULE EVERY 1 DAY STARTS @do + INTERVAL 1 DAY ENDS @do + INTERVAL 2 DAY " +
					"DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN f TO f2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pf TO pf2;",
				"ALTER EVENT ev ON SCHEDULE AT @do + INTERVAL 1 DAY DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN g TO g2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pg TO pg2;",
				"CREATE EVENT ev ON SCHEDULE EVERY 1. DAY DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN h TO h2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN ph TO ph2;",
				"CREATE EVENT ev ON SCHEDULE AT @a.do DO BEGIN\n" +
					"  SET @x = 1;\n  ALTER TABLE t RENAME COLUMN i TO i2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pi TO pi2;",
				"CREATE EVENT ev ON SCHEDULE AT @1.do DO BEGIN\n" +
					"  WHILE @1.do < 1 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN j TO j2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pj TO pj2;",
			},
			want: []string{
				"t.pa -> pa2", "t.pb -> pb2", "t.pc -> pc2", "t.pd -> pd2", "t.pe -> pe2", "t.pf -> pf2", "t.pg -> pg2",
				"t.ph -> ph2", "t.pi -> pi2", "t.pj -> pj2",
			},
		},
		{
			name: "手続きの条件の、@ に空白なしで続く変数の名前と ODBC の { 名前 式 } の後ろの THEN・DO・END を数える",
			statements: []string{
				"CREATE PROCEDURE p() BEGIN\n" +
					"  WHILE @a..do < 1 DO ALTER TABLE t RENAME COLUMN a TO a2; SET @a..do = 1; END WHILE;\n" +
					"  IF @.do = 0 THEN ALTER TABLE t RENAME COLUMN b TO b2; END IF;\n" +
					"  IF 1 = CASE WHEN @a..end = 0 THEN 1 END THEN ALTER TABLE t RENAME COLUMN c TO c2; END IF;\n" +
					"  IF @dt. THEN ALTER TABLE t RENAME COLUMN d TO d2; END IF;\n" +
					"  WHILE @1. DO ALTER TABLE t RENAME COLUMN e TO e2; SET @1. = 0; END WHILE;\n" +
					"  IF 'a' LIKE 'a' ESCAPE @.1.do THEN ALTER TABLE t RENAME COLUMN f TO f2; END IF;\n" +
					"  IF @'q' = 1 AND @`q` = 1 AND @@session.autocommit = 1 THEN\n" +
					"    ALTER TABLE t RENAME COLUMN g TO g2;\n  END IF;\nEND",
				"CREATE PROCEDURE p() BEGIN\n  DECLARE do, end DATE DEFAULT '2020-01-01';\n" +
					"  WHILE { d do } > '2000-01-01' DO ALTER TABLE t RENAME COLUMN h TO h2; SET do = '1999-01-01'; " +
					"END WHILE;\n" +
					"  WHILE q. do < 1 DO ALTER TABLE t RENAME COLUMN j TO j2; END WHILE;\n" +
					"  IF CASE WHEN 1 THEN { d end } END > '2000-01-01' THEN\n" +
					"    ALTER TABLE t RENAME COLUMN i TO i2;\n  END IF;\n" +
					"END",
			},
			want: []string{
				"t.a -> a2", "t.b -> b2", "t.c -> c2", "t.d -> d2", "t.e -> e2", "t.f -> f2", "t.g -> g2", "t.h -> h2",
				"t.j -> j2", "t.i -> i2",
			},
		},
		{
			name: "イベントの、@ に空白なしで続く変数の名前と ODBC の { 名前 式 } の中の do を本体の始まりと読まず、" +
				"空白の後ろの DO を読む",
			statements: []string{
				"CREATE EVENT ev ON SCHEDULE AT @a..do DO BEGIN\n" +
					"  WHILE @a..do < 1 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  IF 1 = CASE WHEN @.end = 0 THEN 1 END THEN BEGIN SET @x = 1; END; END IF;\n" +
					"  ALTER TABLE t RENAME COLUMN a TO a2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pa TO pa2;",
				"CREATE EVENT ev ON SCHEDULE AT @.do DO BEGIN\n" +
					"  WHILE @x < 1 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN b TO b2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pb TO pb2;",
				"CREATE EVENT ev ON SCHEDULE AT @dt. DO BEGIN\n" +
					"  WHILE @x < 1 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN c TO c2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pc TO pc2;",
				"CREATE EVENT ev ON SCHEDULE EVERY 1 DAY STARTS @1. DO BEGIN\n" +
					"  WHILE @x < 1 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN d TO d2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pd TO pd2;",
				"ALTER EVENT ev ON SCHEDULE AT @'q' DO BEGIN\n" +
					"  WHILE @x < 1 DO BEGIN SET @x = 1; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN e TO e2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pe TO pe2;",
				"CREATE EVENT ev ON SCHEDULE AT { do '2099-01-01' } DO BEGIN\n" +
					"  DECLARE do DATE DEFAULT '2020-01-01';\n" +
					"  WHILE { d do } > '2000-01-01' DO BEGIN SET do = '1999-01-01'; END; END WHILE;\n" +
					"  ALTER TABLE t RENAME COLUMN f TO f2;\nEND;\n" +
					"ALTER TABLE t RENAME COLUMN pf TO pf2;",
			},
			want: []string{"t.pa -> pa2", "t.pb -> pb2", "t.pc -> pc2", "t.pd -> pd2", "t.pe -> pe2", "t.pf -> pf2"},
		},
		{
			name: "DEFINER のホストが点で区切った名前や IP でも、定義するものの種類を読む",
			statements: []string{
				"CREATE DEFINER=root@db.example.com EVENT e1 ON SCHEDULE AT '2099-01-01' DO " +
					"ALTER TABLE t RENAME COLUMN a TO a2;",
				"CREATE DEFINER = root@127.0.0.1 EVENT e2 ON SCHEDULE AT '2099-01-01' DO " +
					"ALTER TABLE t RENAME COLUMN b TO b2;",
				"CREATE DEFINER=root@db.example.com PROCEDURE p() SQL SECURITY INVOKER " +
					"ALTER TABLE t RENAME COLUMN c TO c2;",
				"CREATE DEFINER = root@127.0.0.1 PROCEDURE q() ALTER TABLE t RENAME COLUMN d TO d2;",
			},
			want: []string{"t.c -> c2", "t.d -> d2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, r := range domain.MySQLColumnRenames(tt.statements, mysqlServer(t, tt.server)) {
				got = append(got, r.Table()+"."+r.From()+" -> "+r.To())
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("MySQLColumnRenames = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSplitMySQLDelimiters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{name: "空", sql: "", want: nil},
		{name: "DELIMITER が無ければ全体を 1 つ", sql: "SELECT 1; SELECT 2;", want: []string{"1:SELECT 1; SELECT 2;"}},
		{
			name: "区切りを変えた間は区切りで分け、; の間はまとめる",
			sql: "CREATE TABLE a (id int);\n\ndelimiter $$\nCREATE TRIGGER t BEFORE INSERT ON a FOR EACH ROW BEGIN\n" +
				"  SET NEW.id = 1;\nEND$$\n  DELIMITER ;\nSELECT 1;\nSELECT 2;\n",
			want: []string{
				"1:CREATE TABLE a (id int);\n\n",
				"4:CREATE TRIGGER t BEFORE INSERT ON a FOR EACH ROW BEGIN\n  SET NEW.id = 1;\nEND",
				"8:SELECT 1;\nSELECT 2;\n",
			},
		},
		{
			name: "文字列・名前・コメントの中の区切りと DELIMITER は読まない",
			sql: "DELIMITER //\nSELECT '//', `a//b`, \"//\" /* // */ -- //\n# //\n//\n" +
				"SELECT 'x\nDELIMITER ;\n'//\n",
			want: []string{
				"2:SELECT '//', `a//b`, \"//\" /* // */ -- //\n# //\n",
				"5:SELECT 'x\nDELIMITER ;\n'",
			},
		},
		{name: "行の途中の DELIMITER は命令でない", sql: "SELECT 1 DELIMITER;", want: []string{"1:SELECT 1 DELIMITER;"}},
		{
			name: "実行コメントの中は SQL として読み、文字列の中の */ で閉じない",
			sql: "DELIMITER ;;\n/*!50003 TRIGGER x BEGIN INSERT INTO l VALUES ('a */ c;;'); END */;;\n" +
				"/*!50003 BEGIN /* it's */ SELECT 1; END */;;\nDELIMITER ;\nSELECT 1;\n",
			want: []string{
				"2:/*!50003 TRIGGER x BEGIN INSERT INTO l VALUES ('a */ c;;'); END */",
				"3:/*!50003 BEGIN /* it's */ SELECT 1; END */",
				"5:SELECT 1;\n",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, s := range domain.SplitMySQLDelimiters(tt.sql) {
				got = append(got, fmt.Sprintf("%d:%s", s.Line(), s.SQL()))
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("SplitMySQLDelimiters =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestMySQLWithoutEmptyStatements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		server string
		sql    string
		want   string
	}{
		{name: "空の文が無ければそのまま", sql: "SELECT 1; SELECT 2;", want: "SELECT 1; SELECT 2;"},
		{
			name: "空白とコメントだけの文の ; を空白にする",
			sql:  ";SELECT ';;' ;; /* n */ ;\n# c\n-- d\n;SELECT 2;",
			want: " SELECT ';;' ;  /* n */  \n# c\n-- d\n SELECT 2;",
		},
		{
			name:   "サーバーが読まない実行コメントだけの文も空",
			server: "9.7.4",
			sql:    "/*!99999 SET @x = 1 */;\n/*!90704 SET @y = 1 */;\n/*! SET @z = 1 */;\n/*M!100616 SET @w = 1 */;",
			want:   "/*!99999 SET @x = 1 */ \n/*!90704 SET @y = 1 */;\n/*! SET @z = 1 */;\n/*M!100616 SET @w = 1 */ ",
		},
		{
			name:   "読まない実行コメントの中のコメントは 1 段で、最初の */ で閉じる",
			server: "9.7.4",
			sql:    "/*!99999 /* /* */ SET @x = 1 */;\nCREATE TABLE u (id int);",
			want:   "/*!99999 /* /* */ SET @x = 1 */ \nCREATE TABLE u (id int);",
		},
		{
			name: "サーバーの版が分からなければ、実行コメントは空にしない",
			sql:  "/*!99999 SET @x = 1 */;\nSELECT 1;",
			want: "/*!99999 SET @x = 1 */;\nSELECT 1;",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := domain.MySQLWithoutEmptyStatements(tt.sql, mysqlServer(t, tt.server)); got != tt.want {
				t.Errorf("MySQLWithoutEmptyStatements =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestParseMySQLVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		wantErr bool
	}{
		{name: "主版・副版・修正版", version: "9.7.4"},
		{name: "後ろの印は読まない", version: "10.11.6-MariaDB-log"},
		{name: "空", version: "", wantErr: true},
		{name: "修正版が無い", version: "9.7", wantErr: true},
		{name: "数でない", version: "a.b.c", wantErr: true},
		{name: "主版が 0", version: "0.1.2", wantErr: true},
		{name: "主版が 100 以上", version: "100.0.0", wantErr: true},
		{name: "副版が 100 以上", version: "9.100.0", wantErr: true},
		{name: "修正版が 100 以上", version: "9.0.100", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.ParseMySQLVersion(tt.version)
			if tt.wantErr != errors.Is(err, domain.ErrMySQLVersion) || (!tt.wantErr && err != nil) {
				t.Errorf("ParseMySQLVersion(%q) err = %v, wantErr %v", tt.version, err, tt.wantErr)
			}
		})
	}
}

func mysqlServer(t *testing.T, version string) domain.MySQLVersion {
	t.Helper()

	if version == "" {
		return domain.MySQLVersion{}
	}

	v, err := domain.ParseMySQLVersion(version)
	if err != nil {
		t.Fatalf("ParseMySQLVersion(%q): %v", version, err)
	}

	return v
}
