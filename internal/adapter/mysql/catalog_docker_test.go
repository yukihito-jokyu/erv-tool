//go:build docker

package mysql

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

var catalogSQL = []string{
	"CREATE TABLE p (id bigint PRIMARY KEY AUTO_INCREMENT, code varchar(20) NOT NULL, UNIQUE KEY uq_code (code))" +
		" COMMENT = '親'",
	"CREATE TABLE t (" +
		"id bigint NOT NULL, p_id bigint, name varchar(10) NOT NULL DEFAULT 'it''s' COMMENT '名前', n int DEFAULT 0," +
		" at datetime DEFAULT CURRENT_TIMESTAMP, d date DEFAULT (curdate()), body text," +
		" PRIMARY KEY (id), CONSTRAINT ck_n CHECK (n >= 0)," +
		" CONSTRAINT fk_p FOREIGN KEY (p_id) REFERENCES p (id) ON DELETE CASCADE," +
		" KEY ix_expr ((n + 1)), KEY ix_name (name DESC, body(5)), UNIQUE KEY uq_expr ((lower(name)))," +
		" FULLTEXT KEY ft (body))",
	"CREATE VIEW v AS SELECT t.id, p.code FROM t JOIN p ON p.id = t.p_id",
	"CREATE TRIGGER tr BEFORE UPDATE ON t FOR EACH ROW SET NEW.n = NEW.n + 1",
	"CREATE FUNCTION f(a int, b varchar(5)) RETURNS int NO SQL RETURN a + 1",
	"CREATE PROCEDURE pr(IN a int, OUT b int) BEGIN SET b = a; END",
}

func TestCatalogReader(t *testing.T) {
	t.Parallel()

	url := workDatabase(t)
	execAll(t, url, catalogSQL...)

	schema, err := NewCatalogReader().Read(t.Context(), url)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	got := describe(schema)
	want := []string{
		"table p table 親",
		"  column 1 id bigint not null",
		"  column 2 code varchar(20) not null",
		"  constraint PRIMARY primary_key [id] PRIMARY KEY (`id`)",
		"  constraint uq_code unique [code] UNIQUE (`code`)",
		"table t table ",
		"  column 1 id bigint not null",
		"  column 2 p_id bigint",
		"  column 3 name varchar(10) not null default 'it''s' comment 名前",
		"  column 4 n int default 0",
		"  column 5 at datetime default CURRENT_TIMESTAMP",
		"  column 6 d date default (curdate())",
		"  column 7 body text",
		"  constraint PRIMARY primary_key [id] PRIMARY KEY (`id`)",
		"  constraint ck_n check [] CHECK (`n` >= 0)",
		"  constraint fk_p foreign_key [p_id] FOREIGN KEY (`p_id`) REFERENCES `p` (`id`) ON DELETE CASCADE",
		"  index fk_p CREATE INDEX `fk_p` ON `t` (`p_id`)",
		"  index ft CREATE FULLTEXT INDEX `ft` ON `t` (`body`)",
		"  index ix_expr CREATE INDEX `ix_expr` ON `t` (((`n` + 1)))",
		"  index ix_name CREATE INDEX `ix_name` ON `t` (`name` DESC, `body`(5))",
		"  index uq_expr CREATE UNIQUE INDEX `uq_expr` ON `t` ((lower(`name`)))",
		"  trigger tr CREATE TRIGGER `tr` BEFORE UPDATE ON `t` FOR EACH ROW SET NEW.n = NEW.n + 1",
		"table v view select `t`.`id` AS `id`,`p`.`code` AS `code` from (`t` join `p` on((`p`.`id` = `t`.`p_id`)))",
		"  column 1 id bigint not null",
		"  column 2 code varchar(20) not null",
		"function f(a int, b varchar(5)) CREATE FUNCTION `f`(a int, b varchar(5)) RETURNS int\n" +
			"    NO SQL\nRETURN a + 1",
		"function pr(IN a int, OUT b int) CREATE PROCEDURE `pr`(IN a int, OUT b int)\nBEGIN SET b = a; END",
	}

	if !slices.Equal(got, want) {
		t.Errorf("schema =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCatalogReaderKeepsForeignKeyToMissingTable(t *testing.T) {
	t.Parallel()

	url := workDatabase(t)
	execAll(t, url, "SET FOREIGN_KEY_CHECKS = 0;"+
		"CREATE TABLE c (id int PRIMARY KEY, p_id int, CONSTRAINT fk_gone FOREIGN KEY (p_id) REFERENCES gone (id))")

	schema, err := NewCatalogReader().Read(t.Context(), url)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	got := describe(schema)
	want := []string{
		"table c table ",
		"  column 1 id int not null",
		"  column 2 p_id int",
		"  constraint PRIMARY primary_key [id] PRIMARY KEY (`id`)",
		"  constraint fk_gone foreign_key [p_id] FOREIGN KEY (`p_id`) REFERENCES `gone` (`id`)",
		"  index fk_gone CREATE INDEX `fk_gone` ON `c` (`p_id`)",
	}

	if !slices.Equal(got, want) {
		t.Errorf("schema =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestCatalogReaderReadsEnumValuesInColumnType は、ENUM と SET の値が列の型（COLUMN_TYPE）に入ることを確かめる。
// MySQL には列挙型・シーケンス・トリガーの DISABLE が無いので、値を変えた版は列の型の変更として差分に出る。
func TestCatalogReaderReadsEnumValuesInColumnType(t *testing.T) {
	t.Parallel()

	url := workDatabase(t)
	execAll(t, url,
		"CREATE TABLE e (id int PRIMARY KEY, m enum('sad','ok'), s set('a','b'))",
		"CREATE TRIGGER tr BEFORE UPDATE ON e FOR EACH ROW SET NEW.id = NEW.id",
	)

	types := func() []string {
		t.Helper()

		schema, err := NewCatalogReader().Read(t.Context(), url)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}

		var got []string

		for _, c := range schema.Tables()[0].Columns() {
			got = append(got, c.Type())
		}

		for _, tr := range schema.Tables()[0].Triggers() {
			got = append(got, tr.Name()+"="+string(tr.State()))
		}

		return got
	}

	if got, want := types(), []string{"int", "enum('sad','ok')", "set('a','b')", "tr="}; !slices.Equal(got, want) {
		t.Errorf("before = %q, want %q", got, want)
	}

	execAll(t, url, "ALTER TABLE e MODIFY m enum('sad','a, b','ok','it''s'), MODIFY s set('a','b','c')")

	want := []string{"int", "enum('sad','a, b','ok','it''s')", "set('a','b','c')", "tr="}
	if got := types(); !slices.Equal(got, want) {
		t.Errorf("after = %q, want %q", got, want)
	}
}

func describeTable(t domain.Table) []string {
	out := []string{fmt.Sprintf("table %s %s %s", t.Name(), t.Kind(), t.Comment()+t.Definition())}

	for _, c := range t.Columns() {
		line := fmt.Sprintf("  column %d %s %s", c.Number(), c.Name(), c.Type())
		if c.NotNull() {
			line += " not null"
		}

		if c.Default() != "" {
			line += " default " + c.Default()
		}

		if c.Comment() != "" {
			line += " comment " + c.Comment()
		}

		out = append(out, line)
	}

	for _, c := range t.Constraints() {
		out = append(out, fmt.Sprintf("  constraint %s %s %v %s", c.Name(), c.Kind(), c.Columns(), c.Definition()))
	}

	for _, i := range t.Indexes() {
		out = append(out, fmt.Sprintf("  index %s %s", i.Name(), i.Definition()))
	}

	for _, tr := range t.Triggers() {
		out = append(out, fmt.Sprintf("  trigger %s %s", tr.Name(), tr.Definition()))
	}

	return out
}

func describe(s domain.Schema) []string {
	var out []string

	for _, t := range s.Tables() {
		out = append(out, describeTable(t)...)
	}

	for _, f := range s.Functions() {
		out = append(out, fmt.Sprintf("function %s(%s) %s", f.Name(), f.Arguments(), f.Definition()))
	}

	return out
}
