package domain

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	mysqlVersionPart = 100
	// 実行コメント /*!NNNNN の版の番号の桁。MySQL 9.7.4 で確かめた。ちょうど 6 桁なら 6 桁を、5 桁以上なら頭の 5 桁を
	// 版とし、5 桁より少なければ版でない（数字も中の SQL）。
	mysqlCommentVersionDigits     = 5
	mysqlCommentLongVersionDigits = 6
)

// MySQLVersion は、MySQL のサーバーの版。実行コメント /*!NNNNN … */ の番号と同じく、主版×10000＋副版×100＋修正版で比べる。
// ゼロ値は、版が分からないことを表し、どの実行コメントもサーバーが読むものとする。
type MySQLVersion struct {
	id int
}

// ParseMySQLVersion は、SELECT VERSION() の値（9.7.4・8.0.36-28・10.11.6-MariaDB-log など）を MySQLVersion にする。
// 頭の 主版.副版.修正版 を読み、後ろは読まない。その形でないときと、主版が 1〜99、副版と修正版が 0〜99 でないときは
// ErrMySQLVersion を返す。
func ParseMySQLVersion(version string) (MySQLVersion, error) {
	const partCount = 3

	parts := strings.SplitN(version, ".", partCount)
	if len(parts) == partCount {
		patch, _, _ := strings.Cut(parts[2], "-")
		parts[2] = strings.TrimRightFunc(patch, func(r rune) bool { return r < '0' || r > '9' })
	}

	id := 0

	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if len(parts) < partCount || err != nil || len(p) > 2 || !isDigitByte(p[0]) || (i == 0 && n == 0) {
			return MySQLVersion{}, fmt.Errorf("%w: %q", ErrMySQLVersion, version)
		}

		id = id*mysqlVersionPart + n
	}

	return MySQLVersion{id: id}, nil
}

// runs は、版の番号 id の実行コメントの中を、サーバーが SQL として読むかを返す。
func (v MySQLVersion) runs(id int) bool {
	return v.id == 0 || id <= v.id
}

// MySQLWithoutEmptyStatements は、sql の中の空の文（空白とコメントと、サーバー server が読まない実行コメントだけのもの）の
// 終わりの ; を空白にする。mysql の命令は空の文を送らないが、複数の文を 1 つの問い合わせで送ると、MySQL は空の文を
// 構文の誤り（1064）にするため。; を空白にするだけなので、文の中の行と位置は変わらない。
func MySQLWithoutEmptyStatements(sql string, server MySQLVersion) string {
	var b []byte

	empty := true

	for _, t := range lexMySQL(sql, server) {
		if t.kind == sqlTokenSemicolon && empty {
			if b == nil {
				b = []byte(sql)
			}

			b[t.start] = ' '
		}

		empty = t.kind == sqlTokenSemicolon
	}

	if b == nil {
		return sql
	}

	return string(b)
}

// mysqlCommentVersion は、sql[i:] が /*! の後ろのとき、実行コメントの版の番号と、その桁の数を返す。版が無ければ 0 桁。
func mysqlCommentVersion(sql string, i int) (int, int) {
	digits := 0
	for i+digits < len(sql) && isDigitByte(sql[i+digits]) {
		digits++
	}

	switch {
	case digits == mysqlCommentLongVersionDigits:
	case digits >= mysqlCommentVersionDigits:
		digits = mysqlCommentVersionDigits
	default:
		return 0, 0
	}

	id := 0
	for _, c := range []byte(sql[i : i+digits]) {
		id = id*decimalBase + int(c-'0')
	}

	return id, digits
}

// skipUnrunMySQLComment は、サーバーが読まない実行コメント（sql[start:] が /*!）の後ろの位置を返す。
// MySQL 9.7.4 で確かめた読み方と同じく、中の /* … */ は入れ子にしない 1 段のコメントとし（/* /* */ は最初の */ で閉じる）、
// 文字列は見ずに閉じる。
func skipUnrunMySQLComment(sql string, start int) int {
	inner := false

	for i := start + len("/*"); i < len(sql); {
		switch {
		case !inner && strings.HasPrefix(sql[i:], "/*"):
			inner = true
			i += len("/*")
		case strings.HasPrefix(sql[i:], "*/"):
			i += len("*/")

			if !inner {
				return i
			}

			inner = false

		default:
			i++
		}
	}

	return len(sql)
}
