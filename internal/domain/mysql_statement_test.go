package domain_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestMySQLColumnRenames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, r := range domain.MySQLColumnRenames(tt.statements) {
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
