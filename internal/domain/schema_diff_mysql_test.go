package domain_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

type mysqlVersion struct {
	schema domain.SchemaParams
	sql    string
}

// 列の番号は MySQL の ORDINAL_POSITION（列の位置）で、列を消したり AFTER で足したりすると変わる。
func TestSnapshotsDiffsMySQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		format   domain.MigrationFormat
		versions []mysqlVersion
		want     []string
	}{
		{
			name:   "名前の変更",
			format: domain.MigrationFormatFlyway,
			versions: []mysqlVersion{
				{schema: mysqlSchema(mysqlTable("t", "id", "a", "b"))},
				{schema: mysqlSchema(mysqlTable("t", "id", "x", "b")), sql: "ALTER TABLE t RENAME COLUMN a TO x;"},
			},
			want: []string{`column_renamed t.x "a" -> "x"`},
		},
		{
			name:   "途中の列を消しても、後ろの列を名前の変更にしない",
			format: domain.MigrationFormatFlyway,
			versions: []mysqlVersion{
				{schema: mysqlSchema(mysqlTable("t", "id", "a", "b", "c"))},
				{schema: mysqlSchema(mysqlTable("t", "id", "b", "c")), sql: "ALTER TABLE t DROP COLUMN a;"},
			},
			want: []string{`column_dropped t.a`},
		},
		{
			name:   "AFTER で途中に足しても、後ろの列を名前の変更にしない",
			format: domain.MigrationFormatFlyway,
			versions: []mysqlVersion{
				{schema: mysqlSchema(mysqlTable("t", "id", "b"))},
				{schema: mysqlSchema(mysqlTable("t", "id", "a", "b")), sql: "ALTER TABLE t ADD COLUMN a int AFTER id;"},
			},
			want: []string{`column_added t.a`},
		},
		{
			name:   "名前の変更と削除を 1 つの版で。消した列の名前に変えた列も追う",
			format: domain.MigrationFormatFlyway,
			versions: []mysqlVersion{
				{schema: mysqlSchema(mysqlTable("t", "id", "a", "b", "c"))},
				{
					schema: mysqlSchema(mysqlTable("t", "id", "b", "z")),
					sql: "ALTER TABLE t DROP COLUMN b, DROP COLUMN c;\n" +
						"ALTER TABLE t RENAME COLUMN a TO b, ADD COLUMN z int;",
				},
			},
			want: []string{
				`column_dropped t.b`,
				`column_dropped t.c`,
				`column_renamed t.b "a" -> "b"`,
				`column_added t.z`,
			},
		},
		{
			name:   "CHANGE で名前と型を変える。名前は大文字と小文字を区別しない",
			format: domain.MigrationFormatFlyway,
			versions: []mysqlVersion{
				{schema: mysqlSchema(mysqlTable("t", "id", "a"))},
				{
					schema: mysqlSchema(withType(mysqlTable("t", "id", "b"), "b", "bigint")),
					sql:    "ALTER TABLE t CHANGE A B bigint;",
				},
			},
			want: []string{`column_renamed t.b "a" -> "b"`, `column_type_changed t.b "int" -> "bigint"`},
		},
		{
			name:   "制約・索引・外部キーの指す先の列の名前を変えても、制約と索引は変えない",
			format: domain.MigrationFormatFlyway,
			versions: []mysqlVersion{
				{schema: mysqlKeyed("id", "a")},
				{
					schema: mysqlKeyed("pid", "a b"),
					sql:    "ALTER TABLE t RENAME COLUMN a TO `a b`; ALTER TABLE p RENAME COLUMN id TO pid;",
				},
			},
			want: []string{`column_renamed p.pid "id" -> "pid"`, `column_renamed t.a b "a" -> "a b"`},
		},
		{
			name:   "前置きの長さ（引用符付きの列の名前の後ろの括弧）の列にも、名前の変更を当てる",
			format: domain.MigrationFormatFlyway,
			versions: []mysqlVersion{
				{schema: mysqlSchema(withIndex(mysqlTable("t", "id", "a"), "CREATE INDEX `ix` ON `t` (`a`(10))"))},
				{
					schema: mysqlSchema(withIndex(mysqlTable("t", "id", "b"), "CREATE INDEX `ix` ON `t` (`b`(10))")),
					sql:    "ALTER TABLE t RENAME COLUMN a TO b;",
				},
			},
			want: []string{`column_renamed t.b "a" -> "b"`},
		},
		{
			name:   "版ごとに新しい DB に流す宣言型では、名前の変更を当てない",
			format: domain.MigrationFormatDeclarative,
			versions: []mysqlVersion{
				{schema: mysqlSchema(mysqlTable("t", "id", "a"))},
				{schema: mysqlSchema(mysqlTable("t", "id", "x")), sql: "ALTER TABLE t RENAME COLUMN a TO x;"},
			},
			want: []string{`column_dropped t.a`, `column_added t.x`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			diffs := mysqlSnapshots(t, tt.versions).Diffs(tt.format, domain.DialectMySQL)
			if got := names(diffs[len(diffs)-1].Changes(), changeString); !slices.Equal(got, tt.want) {
				t.Errorf("changes =\n%v\nwant\n%v", got, tt.want)
			}
		})
	}
}

// TestSnapshotsDiffsMySQLAttributes は、照合順序・生成列・列のほかの属性・パーティションの変更を確かめる。
// 索引の INVISIBLE は、索引と UNIQUE の定義に入るので、定義の変更として出る（アダプターの試験で確かめる）。
func TestSnapshotsDiffsMySQLAttributes(t *testing.T) {
	t.Parallel()

	const (
		gen  = "GENERATED ALWAYS AS ((`a` + 1)) STORED"
		gen2 = "GENERATED ALWAYS AS ((`a` + 2)) VIRTUAL"
	)

	rangeBy := func(tp *domain.TableParams) {
		tp.PartitionBy = "RANGE (`id`)"
		tp.Partitions = []domain.PartitionParams{
			{Name: "p0", Definition: "VALUES LESS THAN (10)"},
			{Name: "p1", Definition: "VALUES LESS THAN MAXVALUE"},
		}
	}

	tests := []struct {
		name          string
		before, after func(tp *domain.TableParams)
		want          []string
	}{
		{
			name:   "テーブルの照合順序",
			before: func(tp *domain.TableParams) { tp.Collation = "utf8mb3_general_ci" },
			after:  func(tp *domain.TableParams) { tp.Collation = "utf8mb4_0900_ai_ci" },
			want:   []string{`table_collation_changed t "utf8mb3_general_ci" -> "utf8mb4_0900_ai_ci"`},
		},
		{
			name:   "列の照合順序",
			before: func(tp *domain.TableParams) { tp.Columns[1].Collation = "utf8mb4_0900_ai_ci" },
			after:  func(tp *domain.TableParams) { tp.Columns[1].Collation = "utf8mb4_0900_as_cs" },
			want:   []string{`column_collation_changed t.a "utf8mb4_0900_ai_ci" -> "utf8mb4_0900_as_cs"`},
		},
		{
			name: "文字列から JSON への型の変更では、照合順序が無くなったことを出さない",
			before: func(tp *domain.TableParams) {
				tp.Columns[1].Type, tp.Columns[1].Collation = "text", "utf8mb4_0900_ai_ci"
			},
			after: func(tp *domain.TableParams) { tp.Columns[1].Type = "json" },
			want:  []string{`column_type_changed t.a "text" -> "json"`},
		},
		{
			name: "数から文字列への型の変更では、照合順序が付いたことを出さない",
			after: func(tp *domain.TableParams) {
				tp.Columns[1].Type, tp.Columns[1].Collation = "varchar(5)", "utf8mb4_bin"
			},
			want: []string{`column_type_changed t.a "int" -> "varchar(5)"`},
		},
		{
			name:   "生成列の式と保存の仕方",
			before: func(tp *domain.TableParams) { tp.Columns[2].Generation = gen },
			after:  func(tp *domain.TableParams) { tp.Columns[2].Generation = gen2 },
			want:   []string{`column_generation_changed t.b "` + gen + `" -> "` + gen2 + `"`},
		},
		{
			name:   "生成列をふつうの列にする",
			before: func(tp *domain.TableParams) { tp.Columns[2].Generation = gen },
			want:   []string{`column_generation_changed t.b "` + gen + `" -> ""`},
		},
		{
			name:  "AUTO_INCREMENT を付ける",
			after: func(tp *domain.TableParams) { tp.Columns[0].Extra = "AUTO_INCREMENT" },
			want:  []string{`column_extra_changed t.id "" -> "AUTO_INCREMENT"`},
		},
		{
			name:   "ON UPDATE を変え、見えなくする",
			before: func(tp *domain.TableParams) { tp.Columns[1].Extra = "ON UPDATE CURRENT_TIMESTAMP" },
			after:  func(tp *domain.TableParams) { tp.Columns[1].Extra = "ON UPDATE CURRENT_TIMESTAMP(3) INVISIBLE" },
			want: []string{
				`column_extra_changed t.a "ON UPDATE CURRENT_TIMESTAMP" -> "ON UPDATE CURRENT_TIMESTAMP(3) INVISIBLE"`,
			},
		},
		{
			name:   "パーティションを足し、消し、範囲を変える",
			before: rangeBy,
			after: func(tp *domain.TableParams) {
				tp.PartitionBy = "RANGE (`id`)"
				tp.Partitions = []domain.PartitionParams{
					{Name: "p1", Definition: "VALUES LESS THAN (20)"},
					{Name: "p2", Definition: "VALUES LESS THAN MAXVALUE"},
				}
			},
			want: []string{
				`partition_dropped t.p0`,
				`partition_changed t.p1 "VALUES LESS THAN MAXVALUE" -> "VALUES LESS THAN (20)"`,
				`partition_added t.p2`,
			},
		},
		{
			name: "パーティションで分ける",
			after: func(tp *domain.TableParams) {
				tp.PartitionBy = "HASH (`id`)"
				tp.Partitions = []domain.PartitionParams{{Name: "p0"}, {Name: "p1"}}
			},
			want: []string{
				"table_partitioning_changed t \"\" -> \"HASH (`id`)\"",
				`partition_added t.p0`,
				`partition_added t.p1`,
			},
		},
		{
			name:   "パーティションの分け方を変える。同じ名前で範囲の同じパーティションは出さない",
			before: rangeBy,
			after: func(tp *domain.TableParams) {
				rangeBy(tp)

				tp.PartitionBy = "RANGE COLUMNS (`id`)"
			},
			want: []string{"table_partitioning_changed t \"RANGE (`id`)\" -> \"RANGE COLUMNS (`id`)\""},
		},
		{
			name:   "パーティションをやめる",
			before: rangeBy,
			want: []string{
				"table_partitioning_changed t \"RANGE (`id`)\" -> \"\"",
				`partition_dropped t.p0`,
				`partition_dropped t.p1`,
			},
		},
		{
			name:   "変わっていなければ何も出さない",
			before: func(tp *domain.TableParams) { rangeBy(tp); tp.Columns[2].Generation = gen },
			after:  func(tp *domain.TableParams) { rangeBy(tp); tp.Columns[2].Generation = gen },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			table := func(modify func(tp *domain.TableParams)) domain.SchemaParams {
				tp := mysqlTable("t", "id", "a", "b")
				if modify != nil {
					modify(&tp)
				}

				return mysqlSchema(tp)
			}

			diffs := mysqlSnapshots(t, []mysqlVersion{{schema: table(tt.before)}, {schema: table(tt.after)}}).
				Diffs(domain.MigrationFormatFlyway, domain.DialectMySQL)
			if got := names(diffs[1].Changes(), changeString); !slices.Equal(got, tt.want) {
				t.Errorf("changes =\n%v\nwant\n%v", got, tt.want)
			}
		})
	}
}

func mysqlSnapshots(t *testing.T, versions []mysqlVersion) domain.Snapshots {
	t.Helper()

	items := make([]domain.Snapshot, 0, len(versions))
	for i, v := range versions {
		schema, err := domain.NewSchema(v.schema)
		if err != nil {
			t.Fatalf("NewSchema: %v", err)
		}

		s, err := domain.NewSnapshotWithColumnRenames(mustVersion(t, fmt.Sprintf("1.0.%d", i+1)), schema,
			domain.MySQLColumnRenames([]string{v.sql}, domain.MySQLVersion{}))
		if err != nil {
			t.Fatalf("NewSnapshotWithColumnRenames: %v", err)
		}

		items = append(items, s)
	}

	snapshots, err := domain.NewSnapshots(items)
	if err != nil {
		t.Fatalf("NewSnapshots: %v", err)
	}

	return snapshots
}

func mysqlSchema(tables ...domain.TableParams) domain.SchemaParams {
	return domain.SchemaParams{Tables: tables}
}

func mysqlTable(name string, columns ...string) domain.TableParams {
	t := domain.TableParams{Name: name, Kind: domain.TableKindTable}
	for i, c := range columns {
		t.Columns = append(t.Columns, col(i+1, c, "int"))
	}

	return t
}

func withIndex(t domain.TableParams, definition string) domain.TableParams {
	t.Indexes = []domain.IndexParams{
		{Name: "ix", Keys: []domain.IndexKeyParams{{Column: t.Columns[1].Name}}, Definition: definition},
	}

	return t
}

func withType(t domain.TableParams, column, typ string) domain.TableParams {
	for i := range t.Columns {
		if t.Columns[i].Name == column {
			t.Columns[i].Type = typ
		}
	}

	return t
}

func mysqlKeyed(ref, a string) domain.SchemaParams {
	p := mysqlTable("p", ref)
	p.Constraints = []domain.ConstraintParams{{
		Name: "PRIMARY", Kind: domain.ConstraintKindPrimaryKey, Columns: []string{ref},
		Definition: "PRIMARY KEY (`" + ref + "`)",
	}}

	t := mysqlTable("t", "id", a)
	t.Constraints = []domain.ConstraintParams{
		{Name: "ck_a", Kind: domain.ConstraintKindCheck, Definition: "CHECK ((`" + a + "` > 0))"},
		{
			Name: "fk_p", Kind: domain.ConstraintKindForeignKey, Columns: []string{"id"},
			ReferencedTable: "p", ReferencedColumns: []string{ref},
			Definition: "FOREIGN KEY (`id`) REFERENCES `p` (`" + ref + "`)",
		},
	}
	t.Indexes = []domain.IndexParams{{
		Name:       "ix_a",
		Keys:       []domain.IndexKeyParams{{Column: a}},
		Definition: "CREATE INDEX `ix_a` ON `t` (`" + a + "`)",
	}}

	return mysqlSchema(p, t)
}
