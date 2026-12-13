package mysql

import (
	"regexp"
	"strings"
)

type createTable struct {
	generations map[string]string
	// keyAlgorithm1・subKeyAlgorithm1 は、PARTITION BY・SUBPARTITION BY の KEY が ALGORITHM = 1 であること。
	// 既定の ALGORITHM = 2 は、SHOW CREATE TABLE に出ない。
	keyAlgorithm1, subKeyAlgorithm1 bool
}

const generatedAs = "GENERATED ALWAYS AS ("

// keyAlgorithm は、SHOW CREATE TABLE の KEY の ALGORITHM = 1。MySQL は版の注釈で包んで
// 「PARTITION BY KEY */ /*!50611 ALGORITHM = 1 */ /*!50100 (`id`)」と書く。
var keyAlgorithm = regexp.MustCompile(`^(SUB)?PARTITION BY (?:LINEAR )?KEY(?: \*/ /\*!\d+)? ALGORITHM = 1\b`)

func parseCreateTable(ddl string) createTable {
	ct := createTable{generations: map[string]string{}}

	start := len("CREATE TABLE ")
	if start < len(ddl) && ddl[start] == '`' {
		start = skipQuoted(ddl, start)
	}

	open := strings.IndexByte(ddl[min(start, len(ddl)):], '(')
	if open < 0 {
		return ct
	}

	open += start
	end := closing(ddl, open)

	for _, item := range splitTopLevel(ddl[open+1 : end]) {
		if name, generation := columnGeneration(strings.TrimSpace(item)); generation != "" {
			ct.generations[name] = generation
		}
	}

	tail := ddl[min(end+1, len(ddl)):]
	eachTopLevel(tail, func(i int) bool {
		if i > 0 && isWordByte(tail[i-1]) {
			return true
		}

		if m := keyAlgorithm.FindStringSubmatch(tail[i:]); m != nil {
			if m[1] == "SUB" {
				ct.subKeyAlgorithm1 = true
			} else {
				ct.keyAlgorithm1 = true
			}
		}

		return true
	})

	return ct
}

func columnGeneration(item string) (string, string) {
	if !strings.HasPrefix(item, "`") {
		return "", ""
	}

	e := skipQuoted(item, 0)
	name := strings.ReplaceAll(item[1:e-1], "``", "`")
	rest := item[e:]

	generation := ""

	eachTopLevel(rest, func(i int) bool {
		if !strings.HasPrefix(rest[i:], generatedAs) {
			return true
		}

		end := closing(rest, i+len(generatedAs)-1)
		if end == len(rest) {
			return false
		}

		for _, storage := range []string{"VIRTUAL", "STORED"} {
			if strings.HasPrefix(rest[end+1:], " "+storage) {
				generation = rest[i:end+1] + " " + storage
			}
		}

		return false
	})

	return name, generation
}

func splitTopLevel(s string) []string {
	var items []string

	start := 0

	eachTopLevel(s, func(i int) bool {
		if s[i] == ',' {
			items = append(items, s[start:i])
			start = i + 1
		}

		return true
	})

	return append(items, s[start:])
}

func closing(s string, open int) int {
	end := len(s)

	eachTopLevel(s[open+1:], func(i int) bool {
		if s[open+1+i] != ')' {
			return true
		}

		end = open + 1 + i

		return false
	})

	return end
}

func eachTopLevel(s string, fn func(i int) bool) {
	depth := 0

	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\'' || c == '"' || c == '`' {
			if depth == 0 && !fn(i) {
				return
			}

			i = skipQuoted(s, i) - 1

			continue
		}

		if depth == 0 && !fn(i) {
			return
		}

		switch c {
		case '(':
			depth++
		case ')':
			depth--
		}
	}
}

// MySQL では、引用符を 2 つ重ねたものは閉じず、文字列（'・"）の中では \ が次の 1 文字を逃がす。
func skipQuoted(s string, i int) int {
	q := s[i]

	for j := i + 1; j < len(s); j++ {
		switch {
		case s[j] == '\\' && q != '`':
			j++
		case s[j] == q && j+1 < len(s) && s[j+1] == q:
			j++
		case s[j] == q:
			return j + 1
		}
	}

	return len(s)
}

func isWordByte(c byte) bool {
	return c == '_' || 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9'
}
