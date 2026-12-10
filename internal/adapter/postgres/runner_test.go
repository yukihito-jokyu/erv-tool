package postgres

import "testing"

func TestLineAt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sql      string
		position int32
		want     int
	}{
		{name: "1 行目", sql: "SELECT * FROM nope;", position: 15, want: 1},
		{name: "空行の後の 3 行目", sql: "CREATE TABLE b(id int);\n\nSELECT * FROM nope;", position: 40, want: 3},
		{name: "改行の文字そのものは前の行", sql: "a\nb", position: 2, want: 1},
		{name: "CRLF の改行も数える", sql: "a\r\nb\r\nc", position: 7, want: 3},
		{
			name: "CR だけの改行も数える", sql: "-- line 1\rCREATE TABLE a (id int);\rSELECT * FROM nope;\r",
			position: 50, want: 3,
		},
		{name: "CRLF の CR と LF は前の行", sql: "a\r\nb", position: 3, want: 1},
		{name: "位置はバイトでなく文字で数える", sql: "-- 日本語のコメント\nSELECT * FROM nope2;", position: 27, want: 2},
		{name: "場所が無ければ 0", sql: "SELECT 1", position: 0, want: 0},
		{name: "入力の終わり（文字数 + 1）は最後の行", sql: "CREATE TABLE a (id int);\nSELECT * FROM", position: 39, want: 2},
		{
			name: "改行で終わる入力の終わりは、改行の前の行", sql: "CREATE TABLE a (id int);\nSELECT * FROM\r\n",
			position: 41, want: 2,
		},
		{name: "空の入力の終わりは 1 行目", sql: "", position: 1, want: 1},
		{name: "入力の終わりより後ろなら 0", sql: "SELECT 1", position: 10, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := lineAt(tt.sql, tt.position); got != tt.want {
				t.Errorf("lineAt(%q, %d) = %d, want %d", tt.sql, tt.position, got, tt.want)
			}
		})
	}
}
