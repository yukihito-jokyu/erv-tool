package postgres

import "testing"

func TestTargetTable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		stmt string
		want string
	}{
		{name: "INSERT INTO", stmt: "INSERT INTO categories (id) VALUES (1);", want: "categories"},
		{
			name: "先頭のコメントと空白を飛ばす",
			stmt: "-- 分類\n/* a /* 入れ子 */ b */\n  insert into Categories values (1)",
			want: "Categories",
		},
		{name: "スキーマと引用符はそのまま", stmt: `UPDATE public."Order ""x""" SET a = 1`, want: `public."Order ""x"""`},
		{name: "UPDATE ONLY", stmt: "UPDATE ONLY t SET a = 1", want: "t"},
		{name: "DELETE FROM ONLY", stmt: "DELETE FROM ONLY s.t WHERE a = 1", want: "s.t"},
		{name: "MERGE INTO", stmt: "MERGE INTO t USING u ON t.id = u.id WHEN MATCHED THEN DELETE", want: "t"},
		{name: "TRUNCATE TABLE", stmt: "TRUNCATE TABLE t RESTART IDENTITY", want: "t"},
		{name: "TRUNCATE で 2 つ以上のテーブルは読まない", stmt: "TRUNCATE a, b", want: ""},
		{name: "COPY … FROM", stmt: "COPY t (a, b) FROM '/tmp/x.csv' WITH (FORMAT csv)", want: "t"},
		{name: "COPY … TO は行を変えない", stmt: "COPY t TO '/tmp/x.csv'", want: ""},
		{name: "COPY (問い合わせ) は読まない", stmt: "COPY (SELECT 1) TO STDOUT", want: ""},
		{name: "WITH で始まる文は読まない", stmt: "WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x", want: ""},
		{name: "行を変えない文", stmt: "SELECT setval('s', 1)", want: ""},
		{name: "空", stmt: "", want: ""},
		{name: "名前が無い", stmt: "INSERT INTO (", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := targetTable(tt.stmt); got != tt.want {
				t.Errorf("targetTable(%q) = %q, want %q", tt.stmt, got, tt.want)
			}
		})
	}
}
