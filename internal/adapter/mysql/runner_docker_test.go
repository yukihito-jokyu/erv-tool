//go:build docker

package mysql

import (
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// TestMigrationRunner は、ファイル全体を 1 つの問い合わせとして流したときの、MySQL の振る舞いを確かめる。
// wantTables は、流した後にある表。DDL は取り消せないので、誤りの前の文で作った表は残る。
func TestMigrationRunner(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		sql        string
		wantErr    string
		wantTables []string
	}{
		{
			name:       "複数の文と、終わりのコメント",
			sql:        "CREATE TABLE a (id int);\n-- 次の表\nCREATE TABLE b (id int);\n-- 終わり\n",
			wantTables: []string{"a", "b"},
		},
		{name: "コメントだけ", sql: "-- スキーマもデータも変えない版です。\n"},
		{name: "空", sql: ""},
		{
			name: "BEGIN … END の本体を持つトリガーも、DELIMITER なしで流せる",
			sql: "CREATE TABLE a (n int);\n" +
				"CREATE TRIGGER tr BEFORE INSERT ON a FOR EACH ROW BEGIN\n  SET NEW.n = 1;\nEND;\n",
			wantTables: []string{"a"},
		},
		{
			name:       "2 つ目の文の誤りで止め、1 つ目の DDL は残る",
			sql:        "CREATE TABLE a (id int);\nCREATE TABLE a (id int);\nCREATE TABLE c (id int);\n",
			wantErr:    "Table 'a' already exists",
			wantTables: []string{"a"},
		},
		{
			name:       "トランザクションの中の DDL も取り消せない",
			sql:        "START TRANSACTION;\nCREATE TABLE a (id int);\nROLLBACK;\n",
			wantTables: []string{"a"},
		},
		{
			name:    "DELIMITER は MySQL の命令でないので流せない",
			sql:     "DELIMITER //\nCREATE TABLE a (id int)//\nDELIMITER ;\n",
			wantErr: "You have an error in your SQL syntax",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			url := workDatabase(t)

			err := runVersion(t, url, tt.sql)
			if (err == nil) != (tt.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("err = %v, want containing %q", err, tt.wantErr)
			}

			if tables := tableNames(t, url); !slices.Equal(tables, tt.wantTables) {
				t.Errorf("tables = %v, want %v", tables, tt.wantTables)
			}
		})
	}
}

// runVersion は、1 つの版を、usecase と同じく 1 本の接続で、Transaction の中で流す。
func runVersion(t *testing.T, url domain.DatabaseURL, sql string) error {
	t.Helper()

	session, err := NewMigrationRunner().Connect(t.Context(), url)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	err = session.Transaction(t.Context(), func() error { return session.Exec(t.Context(), sql, 1) })
	if closeErr := session.Close(t.Context()); closeErr != nil {
		t.Errorf("Close: %v", closeErr)
	}

	return err
}

// tableNames は、url の DB のテーブルの名前を返す。
func tableNames(t *testing.T, url domain.DatabaseURL) []string {
	t.Helper()

	schema, err := NewCatalogReader().Read(t.Context(), url)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	var tables []string
	for _, table := range schema.Tables() {
		tables = append(tables, table.Name().String())
	}

	return tables
}
