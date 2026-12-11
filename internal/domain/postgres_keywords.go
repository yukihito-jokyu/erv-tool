package domain

import "slices"

// postgresQuotedKeywords は、PostgreSQL 18 が名前に使うと引用符で囲むキーワード（pg_get_keywords の catcode が U 以外の
// C・T・R）を、並べたもの。
var postgresQuotedKeywords = []string{
	"all",
	"analyse", //nolint:misspell // PostgreSQL のキーワード（ANALYZE の英国式の綴り）
	"analyze", "and", "any", "array", "as", "asc", "asymmetric", "authorization", "between",
	"bigint", "binary", "bit", "boolean", "both", "case", "cast", "char", "character", "check", "coalesce", "collate",
	"collation", "column", "concurrently", "constraint", "create", "cross", "current_catalog", "current_date",
	"current_role", "current_schema", "current_time", "current_timestamp", "current_user", "dec", "decimal",
	"default", "deferrable", "desc", "distinct", "do", "else", "end", "except", "exists", "extract", "false", "fetch",
	"float", "for", "foreign", "freeze", "from", "full", "grant", "greatest", "group", "grouping", "having", "ilike",
	"in", "initially", "inner", "inout", "int", "integer", "intersect", "interval", "into", "is", "isnull", "join",
	"json", "json_array", "json_arrayagg", "json_exists", "json_object", "json_objectagg", "json_query",
	"json_scalar", "json_serialize", "json_table", "json_value", "lateral", "leading", "least", "left", "like",
	"limit", "localtime", "localtimestamp", "merge_action", "national", "natural", "nchar", "none", "normalize",
	"not", "notnull", "null", "nullif", "numeric", "offset", "on", "only", "or", "order", "out", "outer", "overlaps",
	"overlay", "placing", "position", "precision", "primary", "real", "references", "returning", "right", "row",
	"select", "session_user", "setof", "similar", "smallint", "some", "substring", "symmetric", "system_user",
	"table", "tablesample", "then", "time", "timestamp", "to", "trailing", "treat", "trim", "true", "union", "unique",
	"user", "using", "values", "varchar", "variadic", "verbose", "when", "where", "window", "with", "xmlattributes",
	"xmlconcat", "xmlelement", "xmlexists", "xmlforest", "xmlnamespaces", "xmlparse", "xmlpi", "xmlroot",
	"xmlserialize", "xmltable",
}

// postgresQuotedKeyword は、引用符の無い名前 name が、PostgreSQL が名前なら引用符で囲むキーワードかを返す。定義の中の引用符の
// 無いこれらの語（true・false など）は、名前でない。
func postgresQuotedKeyword(name string) bool {
	_, ok := slices.BinarySearch(postgresQuotedKeywords, name)

	return ok
}
