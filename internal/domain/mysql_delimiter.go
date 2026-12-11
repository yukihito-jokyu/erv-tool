package domain

import "strings"

// MySQLStatement は、MySQL の SQL を DELIMITER で分けた 1 つ。1 つの問い合わせとして送る。
type MySQLStatement struct {
	sql  string
	line int
}

// SQL は、送る SQL を返す。
func (s MySQLStatement) SQL() string {
	return s.sql
}

// Line は、分ける前の SQL の中で、文が始まる行（1 から）を返す。
func (s MySQLStatement) Line() int {
	return s.line
}

// SplitMySQLDelimiters は、mysql の命令の DELIMITER（行の頭に書く、MySQL の文ではない命令）で、SQL を問い合わせに分ける。
// 区切りが ; の間は、まとめて 1 つの問い合わせにし、文を分けるのは MySQL に任せる（BEGIN … END の中の ; で切らない）。
// 区切りを変えた間は、その区切りで分け、区切りは除く。DELIMITER の行は送らない。前の空白は除き、空白だけのものは返さない。
// 文字列・` で囲んだ名前・コメントの中の区切りと DELIMITER は読まない。実行コメント（/*! */）の中は SQL として読む。
// DELIMITER が無ければ、SQL の全体を 1 つで返す。
func SplitMySQLDelimiters(sql string) []MySQLStatement {
	var (
		out          []MySQLStatement
		delimiter    = ";"
		start        int
		lineHead     = true
		inExecutable bool
	)

	flush := func(end int) {
		// 前の区切りの後ろの改行と空白は除き、MySQL が返す誤りの行（at line n）を、文が始まる行から数えられるようにする。
		first := start + len(sql[start:end]) - len(strings.TrimLeft(sql[start:end], " \t\r\n"))
		if strings.TrimSpace(sql[first:end]) != "" {
			out = append(out, MySQLStatement{sql: sql[first:end], line: strings.Count(sql[:first], "\n") + 1})
		}
	}

	i := 0
	for i < len(sql) {
		c := sql[i]

		switch {
		case lineHead && isDelimiterCommand(sql[i:]):
			flush(i)

			end := skipLine(sql, i, "\n")
			if fields := strings.Fields(sql[i:end]); len(fields) > 1 {
				delimiter = fields[1]
			}

			i, start = end, end

			continue

		case delimiter != ";" && strings.HasPrefix(sql[i:], delimiter):
			flush(i)

			i += len(delimiter)
			start = i

		case c == '\'' || c == '"' || c == '`':
			i = skipQuoted(sql, i, c, c != '`')
		default:
			i, inExecutable = skipMySQLCommentOrByte(sql, i, inExecutable)
		}

		// 行のコメントは、終わりの改行まで読むので、次は行の頭。
		lineHead = sql[i-1] == '\n' || (lineHead && (c == ' ' || c == '\t' || c == '\r'))
	}

	flush(len(sql))

	return out
}

// skipMySQLCommentOrByte は、sql[i] がコメントの始まりか実行コメントの閉じならその後ろの位置を、そうでなければ i+1 を返す。
// 実行コメントの中は、mysql の命令と同じく SQL として読む（文字列の中の */ で閉じない）。
func skipMySQLCommentOrByte(sql string, i int, inExecutable bool) (int, bool) {
	if next, executable := skipMySQLComment(sql, i, inExecutable, MySQLVersion{}); next != i {
		return next, executable
	}

	return i + 1, inExecutable
}

func isDelimiterCommand(rest string) bool {
	const command = "DELIMITER"

	return len(rest) > len(command) && strings.EqualFold(rest[:len(command)], command) &&
		(rest[len(command)] == ' ' || rest[len(command)] == '\t')
}
