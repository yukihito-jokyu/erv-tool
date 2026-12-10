package domain_test

import (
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
