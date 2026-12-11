//go:build docker

package mysql

import (
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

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
			name:       "利用者の変数と、既定の照合順序の列を比べられる（mysql の命令と同じ照合順序でつなぐ）",
			sql:        "CREATE TABLE a (name varchar(10));\nSET @name = 'x';\nDELETE FROM a WHERE name = @name;\n",
			wantTables: []string{"a"},
		},
		{
			name: "途中の空の文（コメントだけ・サーバーより新しい版の実行コメントだけ）を、mysql の命令と同じく飛ばす",
			sql: "/* note */;\nCREATE TABLE a (id int);;\n/*!99999 CREATE TABLE never (id int) */;\n" +
				"/*!100000 CREATE TABLE never2 (id int) */;\n/*M!100616 SET @x = 1 */;\n" +
				"/*!50000 CREATE TABLE b (id int) */;\n" +
				"CREATE TABLE c (id int);\n",
			wantTables: []string{"a", "b", "c"},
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

func TestConnectionCollation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  func(t *testing.T) string
	}{
		{name: "指定が無ければ、サーバーの utf8mb4 の既定の照合順序", want: defaultCollation},
		{
			name:  "接続先の collation を使う",
			query: "?collation=utf8mb4_general_ci",
			want:  func(*testing.T) string { return "utf8mb4_general_ci" },
		},
		{
			name:  "接続先の charset と collation を使う",
			query: "?charset=utf8mb4&collation=utf8mb4_bin",
			want:  func(*testing.T) string { return "utf8mb4_bin" },
		},
		{name: "charset を複数書ける", query: "?charset=utf8mb4,utf8", want: defaultCollation},
		{name: "空の collation は指定が無いのと同じ", query: "?collation=", want: defaultCollation},
		{name: "空の charset は指定が無いのと同じ", query: "?charset=", want: defaultCollation},
		{name: "= の無い collation は指定が無いのと同じ", query: "?collation", want: defaultCollation},
		{name: "= の無い charset は指定が無いのと同じ", query: "?charset", want: defaultCollation},
		{
			name:  "空の charset と、空でない collation",
			query: "?charset=&collation=utf8mb4_bin",
			want:  func(*testing.T) string { return "utf8mb4_bin" },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			url, err := domain.NewDatabaseURL(domain.DialectMySQL, server.Reveal()+tt.query)
			if err != nil {
				t.Fatal(err)
			}

			if got, want := queryString(t, url, "SELECT @@collation_connection"), tt.want(t); got != want {
				t.Errorf("collation_connection = %q, want %q", got, want)
			}
		})
	}
}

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

func defaultCollation(t *testing.T) string {
	t.Helper()

	return queryString(t, server, "SELECT COLLATION_NAME FROM information_schema.COLLATIONS"+
		" WHERE CHARACTER_SET_NAME = 'utf8mb4' AND IS_DEFAULT = 'Yes'")
}

func queryString(t *testing.T, url domain.DatabaseURL, query string) string {
	t.Helper()

	db, err := open(url)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = db.Close() }()

	var s string
	if err := db.QueryRowContext(t.Context(), query).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}

	return s
}
