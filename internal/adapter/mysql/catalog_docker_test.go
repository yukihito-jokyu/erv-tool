//go:build docker

package mysql

import (
	"context"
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

// TestCatalogReaderReadsAttributes は、照合順序・生成列・列のほかの属性（EXTRA）・索引の INVISIBLE・パーティションを、
// 版を重ねて読む。ビューの列は元のテーブルの照合順序を写すだけなので読まない。
func TestCatalogReaderReadsAttributes(t *testing.T) {
	t.Parallel()

	steps := []attributeStep{
		{
			name: "作る",
			sql: []string{
				"CREATE TABLE t (id bigint PRIMARY KEY AUTO_INCREMENT, a int, b varchar(10) COLLATE utf8mb4_bin," +
					" g int AS (a + 1) VIRTUAL, s varchar(30) AS (concat(b, '|it''s\\\\')) STORED NOT NULL," +
					" u timestamp DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP," +
					" u3 datetime(3) ON UPDATE CURRENT_TIMESTAMP(3), inv int INVISIBLE, j json," +
					" KEY ix_a (a) INVISIBLE, UNIQUE KEY uq_b (b) INVISIBLE) COLLATE utf8mb4_0900_as_cs",
				"CREATE VIEW v AS SELECT b FROM t",
				"CREATE TABLE pr (id int, d date) PARTITION BY RANGE (year(d))" +
					" (PARTITION p0 VALUES LESS THAN (2000), PARTITION p1 VALUES LESS THAN MAXVALUE)",
				"CREATE TABLE pl (id int, c varchar(3)) PARTITION BY LIST COLUMNS (c, id)" +
					" (PARTITION a VALUES IN (('a', 1), ('b', 2)))",
				"CREATE TABLE ps (id int) PARTITION BY RANGE (id) SUBPARTITION BY HASH (id) SUBPARTITIONS 2" +
					" (PARTITION p0 VALUES LESS THAN (10), PARTITION p1 VALUES LESS THAN MAXVALUE)",
				"CREATE TABLE pk (id int PRIMARY KEY) PARTITION BY LINEAR KEY () PARTITIONS 2",
			},
			want: []string{
				"table pk collation=utf8mb4_0900_ai_ci partition by=LINEAR KEY ()",
				"  column id",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"  partition p0 ",
				"  partition p1 ",
				"table pl collation=utf8mb4_0900_ai_ci partition by=LIST COLUMNS (`c`,`id`)",
				"  column id",
				"  column c collation=utf8mb4_0900_ai_ci",
				"  partition a VALUES IN (('a',1),('b',2))",
				"table pr collation=utf8mb4_0900_ai_ci partition by=RANGE (year(`d`))",
				"  column id",
				"  column d",
				"  partition p0 VALUES LESS THAN (2000)",
				"  partition p1 VALUES LESS THAN MAXVALUE",
				"table ps collation=utf8mb4_0900_ai_ci partition by=RANGE (`id`) SUBPARTITION BY HASH (`id`)",
				"  column id",
				"  partition p0 VALUES LESS THAN (10) (SUBPARTITION p0sp0, SUBPARTITION p0sp1)",
				"  partition p1 VALUES LESS THAN MAXVALUE (SUBPARTITION p1sp0, SUBPARTITION p1sp1)",
				"table t collation=utf8mb4_0900_as_cs",
				"  column id extra=AUTO_INCREMENT",
				"  column a",
				"  column b collation=utf8mb4_bin",
				"  column g generation=GENERATED ALWAYS AS ((`a` + 1)) VIRTUAL",
				"  column s collation=utf8mb4_0900_as_cs" +
					" generation=GENERATED ALWAYS AS (concat(`b`,_utf8mb4'|it\\'s\\\\')) STORED",
				"  column u extra=ON UPDATE CURRENT_TIMESTAMP",
				"  column u3 extra=ON UPDATE CURRENT_TIMESTAMP(3)",
				"  column inv extra=INVISIBLE",
				"  column j",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"  constraint uq_b: UNIQUE (`b`) INVISIBLE",
				"  index ix_a CREATE INDEX `ix_a` ON `t` (`a`) INVISIBLE",
				"table v",
				"  column b",
			},
		},
		{
			name: "変える",
			sql: []string{
				"ALTER TABLE t MODIFY id bigint NOT NULL, MODIFY g int AS (a + 2) VIRTUAL," +
					" MODIFY b varchar(10) COLLATE utf8mb4_0900_ai_ci, MODIFY inv int VISIBLE," +
					" MODIFY u3 datetime(3), ALTER INDEX ix_a VISIBLE, ALTER INDEX uq_b VISIBLE," +
					" COLLATE utf8mb4_bin",
				"ALTER TABLE pr REORGANIZE PARTITION p1 INTO" +
					" (PARTITION p1 VALUES LESS THAN (2010), PARTITION p2 VALUES LESS THAN MAXVALUE)",
				"ALTER TABLE pr DROP PARTITION p0",
				"ALTER TABLE pl ADD PARTITION (PARTITION z VALUES IN (('z', 9)))",
				"ALTER TABLE ps REMOVE PARTITIONING",
				"ALTER TABLE pk COALESCE PARTITION 1",
			},
			want: []string{
				"table pk collation=utf8mb4_0900_ai_ci partition by=LINEAR KEY ()",
				"  column id",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"  partition p0 ",
				"table pl collation=utf8mb4_0900_ai_ci partition by=LIST COLUMNS (`c`,`id`)",
				"  column id",
				"  column c collation=utf8mb4_0900_ai_ci",
				"  partition a VALUES IN (('a',1),('b',2))",
				"  partition z VALUES IN (('z',9))",
				"table pr collation=utf8mb4_0900_ai_ci partition by=RANGE (year(`d`))",
				"  column id",
				"  column d",
				"  partition p1 VALUES LESS THAN (2010)",
				"  partition p2 VALUES LESS THAN MAXVALUE",
				"table ps collation=utf8mb4_0900_ai_ci",
				"  column id",
				"table t collation=utf8mb4_bin",
				"  column id",
				"  column a",
				"  column b collation=utf8mb4_0900_ai_ci",
				"  column g generation=GENERATED ALWAYS AS ((`a` + 2)) VIRTUAL",
				"  column s collation=utf8mb4_0900_as_cs" +
					" generation=GENERATED ALWAYS AS (concat(`b`,_utf8mb4'|it\\'s\\\\')) STORED",
				"  column u extra=ON UPDATE CURRENT_TIMESTAMP",
				"  column u3",
				"  column inv",
				"  column j",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"  constraint uq_b: UNIQUE (`b`)",
				"  index ix_a CREATE INDEX `ix_a` ON `t` (`a`)",
				"table v",
				"  column b",
			},
		},
	}

	checkAttributeSteps(t, steps)
}

func TestCatalogReaderReadsShowCreateTableForms(t *testing.T) {
	t.Parallel()

	steps := []attributeStep{
		{
			name: "作る",
			sql: []string{
				"CREATE TABLE g (id int PRIMARY KEY, `名前` varchar(20), c varchar(5) CHARACTER SET latin1," +
					" g1 varchar(40) AS (concat(`名前`, '殿')) VIRTUAL," +
					" g2 varchar(40) AS (concat(c, '|', `名前`)) STORED NOT NULL" +
					" COMMENT 'GENERATED ALWAYS AS (x) STORED'," +
					" g3 varchar(9) AS (N'a''b') VIRTUAL INVISIBLE)",
				"CREATE TABLE rc (a int, b int) PARTITION BY RANGE COLUMNS (a, b)" +
					" (PARTITION p0 VALUES LESS THAN (1, 2), PARTITION p1 VALUES LESS THAN (MAXVALUE, MAXVALUE))",
				"CREATE TABLE r1 (a int) PARTITION BY RANGE COLUMNS (a)" +
					" (PARTITION p0 VALUES LESS THAN (1), PARTITION p1 VALUES LESS THAN (MAXVALUE))",
				"CREATE TABLE ls (id int, c varchar(20)) PARTITION BY LIST COLUMNS (c)" +
					" SUBPARTITION BY HASH (id) SUBPARTITIONS 2" +
					" (PARTITION p0 VALUES IN ('(SUBPARTITION x)', 'b'), PARTITION p1 VALUES IN ('z'))",
				"CREATE TABLE k1 (id int PRIMARY KEY) COMMENT 'PARTITION BY KEY */ /*!50611 ALGORITHM = 1 */'" +
					" PARTITION BY KEY ALGORITHM=1 (id) PARTITIONS 2",
				"CREATE TABLE k2 (id int, d int, PRIMARY KEY (id, d)) PARTITION BY RANGE (d)" +
					" SUBPARTITION BY LINEAR KEY ALGORITHM=1 (id) SUBPARTITIONS 2" +
					" (PARTITION p0 VALUES LESS THAN (10), PARTITION p1 VALUES LESS THAN MAXVALUE)",
				"CREATE TABLE k3 (id int PRIMARY KEY) COMMENT 'PARTITION BY KEY */ /*!50611 ALGORITHM = 1 */'" +
					" PARTITION BY KEY (id) PARTITIONS 2",
			},
			want: []string{
				"table g collation=utf8mb4_0900_ai_ci",
				"  column id",
				"  column 名前 collation=utf8mb4_0900_ai_ci",
				"  column c collation=latin1_swedish_ci",
				"  column g1 collation=utf8mb4_0900_ai_ci" +
					" generation=GENERATED ALWAYS AS (concat(`名前`,_utf8mb4'殿')) VIRTUAL",
				"  column g2 collation=utf8mb4_0900_ai_ci" +
					" generation=GENERATED ALWAYS AS (concat(`c`,_utf8mb4'|',`名前`)) STORED",
				"  column g3 collation=utf8mb4_0900_ai_ci generation=GENERATED ALWAYS AS (_utf8mb3'a\\'b') VIRTUAL" +
					" extra=INVISIBLE",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"table k1 collation=utf8mb4_0900_ai_ci partition by=KEY ALGORITHM = 1 (`id`)",
				"  column id",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"  partition p0 ",
				"  partition p1 ",
				"table k2 collation=utf8mb4_0900_ai_ci" +
					" partition by=RANGE (`d`) SUBPARTITION BY LINEAR KEY ALGORITHM = 1 (`id`)",
				"  column id",
				"  column d",
				"  constraint PRIMARY: PRIMARY KEY (`id`, `d`)",
				"  partition p0 VALUES LESS THAN (10) (SUBPARTITION p0sp0, SUBPARTITION p0sp1)",
				"  partition p1 VALUES LESS THAN MAXVALUE (SUBPARTITION p1sp0, SUBPARTITION p1sp1)",
				"table k3 collation=utf8mb4_0900_ai_ci partition by=KEY (`id`)",
				"  column id",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"  partition p0 ",
				"  partition p1 ",
				"table ls collation=utf8mb4_0900_ai_ci partition by=LIST COLUMNS (`c`) SUBPARTITION BY HASH (`id`)",
				"  column id",
				"  column c collation=utf8mb4_0900_ai_ci",
				"  partition p0 VALUES IN ('(SUBPARTITION x)','b') (SUBPARTITION p0sp0, SUBPARTITION p0sp1)",
				"  partition p1 VALUES IN ('z') (SUBPARTITION p1sp0, SUBPARTITION p1sp1)",
				"table r1 collation=utf8mb4_0900_ai_ci partition by=RANGE COLUMNS (`a`)",
				"  column a",
				"  partition p0 VALUES LESS THAN (1)",
				"  partition p1 VALUES LESS THAN (MAXVALUE)",
				"table rc collation=utf8mb4_0900_ai_ci partition by=RANGE COLUMNS (`a`,`b`)",
				"  column a",
				"  column b",
				"  partition p0 VALUES LESS THAN (1,2)",
				"  partition p1 VALUES LESS THAN (MAXVALUE,MAXVALUE)",
			},
		},
		{
			name: "KEY の ALGORITHM を既定に戻す",
			sql: []string{
				"ALTER TABLE k1 PARTITION BY KEY ALGORITHM=2 (id) PARTITIONS 2",
				"ALTER TABLE k2 PARTITION BY RANGE (d) SUBPARTITION BY LINEAR KEY (id) SUBPARTITIONS 2" +
					" (PARTITION p0 VALUES LESS THAN (10), PARTITION p1 VALUES LESS THAN MAXVALUE)",
				"DROP TABLE g, k3, ls, r1, rc",
			},
			want: []string{
				"table k1 collation=utf8mb4_0900_ai_ci partition by=KEY (`id`)",
				"  column id",
				"  constraint PRIMARY: PRIMARY KEY (`id`)",
				"  partition p0 ",
				"  partition p1 ",
				"table k2 collation=utf8mb4_0900_ai_ci partition by=RANGE (`d`) SUBPARTITION BY LINEAR KEY (`id`)",
				"  column id",
				"  column d",
				"  constraint PRIMARY: PRIMARY KEY (`id`, `d`)",
				"  partition p0 VALUES LESS THAN (10) (SUBPARTITION p0sp0, SUBPARTITION p0sp1)",
				"  partition p1 VALUES LESS THAN MAXVALUE (SUBPARTITION p1sp0, SUBPARTITION p1sp1)",
			},
		},
	}

	checkAttributeSteps(t, steps)
}

// TestCatalogReaderIgnoresGlobalShowCreateSettings は、マイグレーションが SHOW CREATE の出力の形を変える設定を GLOBAL で
// 変えても、同じスキーマを読むことを確かめる。
//
//nolint:paralleltest // GLOBAL はサーバーで共有なので、並行のテストが動く前に流し、終わりに元へ戻す
func TestCatalogReaderIgnoresGlobalShowCreateSettings(t *testing.T) {
	url := workDatabase(t)
	execAll(t, url,
		`CREATE TABLE t (id int PRIMARY KEY, a varchar(10), g varchar(20) AS (concat(a, 'x\\y')) VIRTUAL)`+
			` PARTITION BY KEY ALGORITHM=1 (id) PARTITIONS 2`,
		"CREATE FUNCTION f(a int) RETURNS int NO SQL RETURN a + 1",
	)

	mode := queryString(t, server, "SELECT @@GLOBAL.sql_mode")
	quote := queryString(t, server, "SELECT @@GLOBAL.sql_quote_show_create")

	restore := func(ctx context.Context) {
		db, err := open(server)
		if err != nil {
			t.Fatal(err)
		}

		defer func() { _ = db.Close() }()

		_, err = db.ExecContext(ctx, "SET GLOBAL sql_mode = ?, GLOBAL sql_quote_show_create = "+quote, mode)
		if err != nil {
			t.Fatalf("restore: %v", err)
		}
	}

	t.Cleanup(func() { restore(context.WithoutCancel(t.Context())) })

	want := []string{
		"table t collation=utf8mb4_0900_ai_ci partition by=KEY ALGORITHM = 1 (`id`)",
		"  column id",
		"  column a collation=utf8mb4_0900_ai_ci",
		"  column g collation=utf8mb4_0900_ai_ci generation=GENERATED ALWAYS AS (concat(`a`,_utf8mb4'x\\\\y')) VIRTUAL",
		"  constraint PRIMARY: PRIMARY KEY (`id`)",
		"  partition p0 ",
		"  partition p1 ",
		"function f CREATE FUNCTION `f`(a int) RETURNS int\n    NO SQL\nRETURN a + 1",
	}

	for _, set := range []string{
		"SET GLOBAL sql_mode = 'ANSI_QUOTES,STRICT_TRANS_TABLES'",
		"SET GLOBAL sql_mode = 'ANSI'",
		"SET GLOBAL sql_mode = 'NO_BACKSLASH_ESCAPES'",
		"SET GLOBAL sql_quote_show_create = 0",
	} {
		execAll(t, server, set)

		schema, err := NewCatalogReader().Read(t.Context(), url)
		restore(t.Context())

		if err != nil {
			t.Errorf("%s: Read: %v", set, err)

			continue
		}

		var got []string
		for _, table := range schema.Tables() {
			got = append(got, describeAttributes(table)...)
		}

		for _, f := range schema.Functions() {
			got = append(got, "function "+f.Name()+" "+f.Definition())
		}

		if !slices.Equal(got, want) {
			t.Errorf("%s: schema =\n%s\nwant\n%s", set, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

type attributeStep struct {
	name string
	sql  []string
	want []string
}

func checkAttributeSteps(t *testing.T, steps []attributeStep) {
	t.Helper()

	url := workDatabase(t)

	for _, s := range steps {
		execAll(t, url, s.sql...)

		schema, err := NewCatalogReader().Read(t.Context(), url)
		if err != nil {
			t.Fatalf("%s: Read: %v", s.name, err)
		}

		var got []string
		for _, table := range schema.Tables() {
			got = append(got, describeAttributes(table)...)
		}

		if !slices.Equal(got, s.want) {
			t.Errorf("%s: schema =\n%s\nwant\n%s", s.name, strings.Join(got, "\n"), strings.Join(s.want, "\n"))
		}
	}
}

func describeAttributes(t domain.Table) []string {
	attrs := func(pairs ...[2]string) string {
		var b strings.Builder

		for _, p := range pairs {
			if p[1] != "" {
				b.WriteString(" " + p[0] + "=" + p[1])
			}
		}

		return b.String()
	}

	out := []string{"table " + t.Name().String() +
		attrs([2]string{"collation", t.Collation()}, [2]string{"partition by", t.PartitionBy()})}

	for _, c := range t.Columns() {
		out = append(out, "  column "+c.Name()+attrs(
			[2]string{"collation", c.Collation()}, [2]string{"generation", c.Generation()},
			[2]string{"extra", c.Extra()},
		))
	}

	for _, c := range t.Constraints() {
		out = append(out, "  constraint "+c.Name()+": "+c.Definition())
	}

	for _, i := range t.Indexes() {
		out = append(out, "  index "+i.Name()+" "+i.Definition())
	}

	for _, p := range t.Partitions() {
		out = append(out, "  partition "+p.Name()+" "+p.Definition())
	}

	return out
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
