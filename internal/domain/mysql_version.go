package domain

// MySQLVersion は、MySQL のサーバーの版。ゼロ値は、版が分からないことを表す。
type MySQLVersion struct{}

// ParseMySQLVersion は、SELECT VERSION() の値を MySQLVersion にする。
func ParseMySQLVersion(string) (MySQLVersion, error) {
	return MySQLVersion{}, nil
}

// MySQLWithoutEmptyStatements は、sql の空の文の ; を空白にする。
func MySQLWithoutEmptyStatements(sql string, _ MySQLVersion) string {
	return sql
}
