package domain_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// mysqlVersion は、MySQL の 1 つの版を流した後のスキーマと、その版の SQL。
type mysqlVersion struct {
	schema domain.SchemaParams
	sql    string
}

// TestSnapshotsDiffsMySQL は、MySQL で、列を名前と版の SQL に書いた名前の変更で追うことを確かめる。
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

// mysqlSnapshots は、版 1.0.1・1.0.2… のスナップショットに、版の SQL から読んだ列の名前の変更を添えて並べる。
func mysqlSnapshots(t *testing.T, versions []mysqlVersion) domain.Snapshots {
	t.Helper()

	items := make([]domain.Snapshot, 0, len(versions))
	for i, v := range versions {
		schema, err := domain.NewSchema(v.schema)
		if err != nil {
			t.Fatalf("NewSchema: %v", err)
		}

		s, err := domain.NewSnapshotWithColumnRenames(mustVersion(t, fmt.Sprintf("1.0.%d", i+1)), schema,
			domain.MySQLColumnRenames([]string{v.sql}))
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

// mysqlTable は、スキーマの無い（MySQL の）テーブルに、int の列 columns を、位置の番号を振って持たせる。
func mysqlTable(name string, columns ...string) domain.TableParams {
	t := domain.TableParams{Name: name, Kind: domain.TableKindTable}
	for i, c := range columns {
		t.Columns = append(t.Columns, col(i+1, c, "int"))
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

// mysqlKeyed は、p（ref）と t（id, a）に、t.a の CHECK・索引と、p.ref を指す外部キーを、MySQL の書き方で持たせる。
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
