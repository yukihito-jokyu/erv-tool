package domain_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestDiagramTableDroppedForeignKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		before, after domain.SchemaParams
		// want は、図のテーブルごとの「<状態> <テーブル>: <列> -> <指す先>(<指される列>) <多重度> [dropped]」と、
		// 主キーと変更で出す列「  keys: <列>,…」。
		want []string
	}{
		{
			name:   "指される側のテーブルを消すと、残ったテーブルの消えた外部キーを削除として持ち、その列を出す",
			before: relationSchema("ref_parent_fkey", "id", true),
			after:  relationSchema("", "", false),
			want: []string{
				"changed ref: parent_id -> public.parent(id) many/zeroOrOne dropped",
				"  keys: id,parent_id",
				"dropped parent:",
				"  keys: id,code,note",
			},
		},
		{
			name:   "外部キーだけを消すと、指していたテーブルも関わるテーブルとして出す",
			before: relationSchema("ref_parent_fkey", "code", true),
			after:  relationSchema("", "", true),
			want: []string{
				"changed ref: parent_id -> public.parent(code) many/zeroOrOne dropped",
				"  keys: id,parent_id",
				"neighbor parent:",
				"  keys: id,code",
			},
		},
		{
			name:   "名前だけを変えた外部キーは消えたものにしない",
			before: relationSchema("ref_parent_fkey", "id", true),
			after:  relationSchema("fk_ref_parent", "id", true),
			want: []string{
				"changed ref: parent_id -> public.parent(id) many/zeroOrOne",
				"  keys: id,parent_id",
				"neighbor parent:",
				"  keys: id",
			},
		},
		{
			name:   "外部キーの列の名前を変えても、消えたものにしない",
			before: relationSchema("ref_parent_fkey", "code", true),
			after: func() domain.SchemaParams {
				p := relationSchema("ref_parent_fkey", "code", true)
				p.Tables[1].Columns[1].Name = "parent_code"
				p.Tables[1].Constraints[1].Columns = []string{"parent_code"}

				return p
			}(),
			want: []string{
				"changed ref: parent_code -> public.parent(code) many/zeroOrOne",
				"  keys: id,parent_code",
				"neighbor parent:",
				"  keys: id,code",
			},
		},
		{
			name:   "指される列の名前を変えても、消えたものにしない",
			before: relationSchema("ref_parent_fkey", "code", true),
			after: func() domain.SchemaParams {
				p := relationSchema("ref_parent_fkey", "code", true)
				p.Tables[0].Columns[1].Name = "parent_code"
				p.Tables[0].Constraints[1].Columns = []string{"parent_code"}
				p.Tables[1].Constraints[1].ReferencedColumns = []string{"parent_code"}

				return p
			}(),
			want: []string{
				"changed parent:",
				"  keys: id,parent_code",
				"changed ref: parent_id -> public.parent(parent_code) many/zeroOrOne",
				"  keys: id,parent_id",
			},
		},
		{
			name:   "主キーでない列を指す外部キーでは、指される列も出す",
			before: relationSchema("", "", true),
			after:  relationSchema("ref_parent_fkey", "code", true),
			want: []string{
				"changed ref: parent_id -> public.parent(code) many/zeroOrOne",
				"  keys: id,parent_id",
				"neighbor parent:",
				"  keys: id,code",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before, after, diff := diagramPair(t, tt.before, tt.after)
			got := describeRelations(
				domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, domain.DataChanges{}).Tables(),
			)

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("relations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestUnchangedTablesForeignKeys(t *testing.T) {
	t.Parallel()

	schema := relationSchema("ref_parent_fkey", "code", true)
	before, after, diff := diagramPair(t, schema, schema)
	shown := domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, domain.DataChanges{})

	got := describeRelations(domain.UnchangedTables(after.Schema(), shown))
	want := []string{
		"unchanged parent:",
		"  keys: id,code",
		"unchanged ref: parent_id -> public.parent(code) many/zeroOrOne",
		"  keys: id,parent_id",
	}

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("relations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func describeRelations(tables []domain.DiagramTable) []string {
	var out []string

	for _, tbl := range tables {
		var fks []string

		for _, fk := range tbl.ForeignKeys() {
			c := fk.Constraint()
			line := fmt.Sprintf(" %s -> %s(%s) %s/%s", strings.Join(c.Columns(), ","), c.ReferencedTable(),
				strings.Join(c.ReferencedColumns(), ","), fk.Referencing(), fk.Referenced())

			if fk.Dropped() {
				line += " dropped"
			}

			fks = append(fks, line)
		}

		out = append(out, fmt.Sprintf("%s %s:%s", tbl.Status(), tbl.Table().Name().Name(), strings.Join(fks, ";")),
			"  keys: "+strings.Join(inKeysColumns(tbl), ","))
	}

	return out
}

// relationSchema は、parent（id, code UNIQUE）と、それを指す ref（id, parent_id）を持つスキーマを返す。
// fk が空でなければ、ref に parent の column を指す外部キー fk を付ける。
func relationSchema(fk, column string, withParent bool) domain.SchemaParams {
	parent := diffTable("parent", col(1, "id", "bigint"), col(2, "code", "bigint"), col(3, "note", "text"))
	parent.Constraints = []domain.ConstraintParams{
		pk("parent_pkey", "id"),
		{
			Name: "parent_code_key", Kind: domain.ConstraintKindUnique, Columns: []string{"code"},
			Definition: "UNIQUE (code)",
		},
	}

	ref := diffTable("ref", col(1, "id", "bigint"), col(2, "parent_id", "bigint"), col(3, "note", "text"))
	ref.Constraints = []domain.ConstraintParams{pk("ref_pkey", "id")}

	if fk != "" {
		c := fkTo(fk, "parent_id", "parent")
		c.ReferencedColumns = []string{column}
		c.Definition = "FOREIGN KEY (parent_id) REFERENCES parent(" + column + ")"
		ref.Constraints = append(ref.Constraints, c)
	}

	if !withParent {
		return domain.SchemaParams{Tables: []domain.TableParams{ref}}
	}

	return domain.SchemaParams{Tables: []domain.TableParams{parent, ref}}
}
