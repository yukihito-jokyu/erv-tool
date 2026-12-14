package domain_test

import (
	"cmp"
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
		form          relationForm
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
		{
			name:   "MySQL で外部キーの手前の列を消しても、外部キーを消えたものにしない",
			before: withoutNamespace(shiftedRelationSchema(true)),
			after:  withoutNamespace(shiftedRelationSchema(false)),
			form:   relationForm{dialect: domain.DialectMySQL},
			want: []string{
				"changed ref: parent_id -> parent(id) many/zeroOrOne",
				"  keys: id,parent_id,memo",
				"neighbor parent:",
				"  keys: id",
			},
		},
		{
			name:   "宣言型で外部キーの手前の列を消しても、外部キーを消えたものにしない",
			before: shiftedRelationSchema(true),
			after:  shiftedRelationSchema(false),
			form:   relationForm{format: domain.MigrationFormatDeclarative},
			want: []string{
				"changed ref: parent_id -> public.parent(id) many/zeroOrOne",
				"  keys: id,parent_id,memo",
				"neighbor parent:",
				"  keys: id",
			},
		},
		{
			name:   "外部キーを消し、同じ版で両側の列の名前を変えると、消えた外部キーは後の名前の列を結ぶ",
			before: relationSchema("ref_parent_fkey", "code", true),
			after:  renamedRelationSchema(),
			want: []string{
				"changed parent:",
				"  keys: id,slug",
				"changed ref: legacy_parent_id -> public.parent(slug) many/zeroOrOne dropped",
				"  keys: id,legacy_parent_id",
			},
		},
		{
			name:   "指す側のテーブルを消し、同じ版で指される列の名前を変えると、消したテーブルの外部キーは後の名前の列を指す",
			before: relationSchema("ref_parent_fkey", "code", true),
			after: func() domain.SchemaParams {
				p := renamedRelationSchema()
				p.Tables = p.Tables[:1]

				return p
			}(),
			want: []string{
				"changed parent:",
				"  keys: id,slug",
				"dropped ref: parent_id -> public.parent(slug) many/zeroOrOne",
				"  keys: id,parent_id,note",
			},
		},
		{
			name:   "外部キーを消し、同じ版で列を消してその名前に外部キーの列の名前を変えると、どちらの行か決まらないので線を出さない",
			before: relationSchema("ref_parent_fkey", "code", true),
			after: func() domain.SchemaParams {
				p := relationSchema("", "", true)
				p.Tables[1].Columns = p.Tables[1].Columns[:2]
				p.Tables[1].Columns[1].Name = "note"

				return p
			}(),
			want: []string{
				"changed ref:",
				"  keys: id,note,note",
				"neighbor parent:",
				"  keys: id,code",
			},
		},
		{
			name:   "MySQL で外部キーを消し、同じ版で両側の列の名前を変えると、消えた外部キーは後の名前の列を結ぶ",
			before: withoutNamespace(relationSchema("ref_parent_fkey", "code", true)),
			after:  withoutNamespace(renamedRelationSchema()),
			form: relationForm{dialect: domain.DialectMySQL, renames: []domain.ColumnRename{
				domain.NewColumnRename("ref", "parent_id", "legacy_parent_id"),
				domain.NewColumnRename("parent", "code", "slug"),
			}},
			want: []string{
				"changed parent:",
				"  keys: id,slug",
				"changed ref: legacy_parent_id -> parent(slug) many/zeroOrOne dropped",
				"  keys: id,legacy_parent_id",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before, after, diff := relationPair(t, tt.before, tt.after, tt.form)
			got := describeRelations(
				domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, domain.DataChanges{}, nil).Tables(),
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
	shown := domain.NewDiffDiagram(before.Schema(), after.Schema(), diff, domain.DataChanges{}, nil)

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

func TestDiagramTableRelations(t *testing.T) {
	t.Parallel()

	confirmedCode := domain.RelationRecordParams{
		Table: "child", Column: "ref_code", ReferencedTable: "parent", ReferencedColumn: "code",
		State: "confirmed", Reason: "コードで結合",
	}
	excludedParent := domain.RelationRecordParams{
		Table: "child", Column: "parent_id", ReferencedTable: "parent", ReferencedColumn: "id",
		State: "excluded", Reason: "参照ではない",
	}

	tests := []struct {
		name    string
		before  domain.SchemaParams
		after   domain.SchemaParams
		records []domain.RelationRecordParams
		// want は、図のテーブルごとの「<状態> <テーブル>: <列> -> <指す先>(<指される列>) <状態> <多重度>」と、
		// 主キーと変更で出す列「  keys: <列>,…」。外部キーの線は TestDiagramTableDroppedForeignKeys で確かめる。
		want []string
	}{
		{
			name:   "推定の関連は線にし、指す列と指される列を主キーと変更でも出す。指される側は必須と言い切らない",
			before: linkSchema(false),
			after:  linkSchema(true),
			want: []string{
				"changed child: parent_id -> public.parent(id) inferred many/zeroOrOne",
				"  keys: id,parent_id,note",
				"neighbor parent:",
				"  keys: id",
			},
		},
		{
			name:   "指されるテーブルだけが変わっても、推定の関連で指すテーブルを関わるテーブルとして出す",
			before: linkSchema(true),
			after: func() domain.SchemaParams {
				p := linkSchema(true)
				p.Tables[0].Columns = append(p.Tables[0].Columns, col(4, "memo", "text"))

				return p
			}(),
			want: []string{
				"changed parent:",
				"  keys: id,memo",
				"neighbor child: parent_id -> public.parent(id) inferred many/zeroOrOne",
				"  keys: id,parent_id",
			},
		},
		{
			name:    "記録だけの確認済みの関連は確認済みの線にし、一意でない列を指すなら指される側を 0 以上にする",
			before:  linkSchema(false),
			after:   linkSchema(true),
			records: []domain.RelationRecordParams{confirmedCode},
			want: []string{
				"changed child: parent_id -> public.parent(id) inferred many/zeroOrOne;" +
					" ref_code -> public.parent(code) confirmed many/many",
				"  keys: id,parent_id,ref_code,note",
				"neighbor parent:",
				"  keys: id,code",
			},
		},
		{
			name:    "除外した関連は描かず、その列だけで関わるテーブルも出さない",
			before:  linkSchema(false),
			after:   linkSchema(true),
			records: []domain.RelationRecordParams{excludedParent},
			want: []string{
				"changed child:",
				"  keys: id,note",
			},
		},
		{
			name:   "指す列が一意なら、指す側を 0 か 1 にする",
			before: linkSchema(false),
			after: func() domain.SchemaParams {
				p := linkSchema(true)
				p.Tables[1].Constraints = append(p.Tables[1].Constraints, domain.ConstraintParams{
					Name: "child_parent_id_key", Kind: domain.ConstraintKindUnique, Columns: []string{"parent_id"},
					Definition: "UNIQUE (parent_id)",
				})

				return p
			}(),
			want: []string{
				"changed child: parent_id -> public.parent(id) inferred zeroOrOne/zeroOrOne",
				"  keys: id,parent_id,note",
				"neighbor parent:",
				"  keys: id",
			},
		},
		{
			name:   "外部キーのある関連は外部キーの線で描き、関連の線を重ねない",
			before: linkSchema(false),
			after: func() domain.SchemaParams {
				p := linkSchema(true)
				p.Tables[1].Constraints = append(
					p.Tables[1].Constraints,
					fkTo("child_parent_id_fkey", "parent_id", "parent"),
				)

				return p
			}(),
			want: []string{
				"changed child:",
				"  keys: id,parent_id,note",
				"neighbor parent:",
				"  keys: id",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			shown, _ := linkDiagram(t, tt.before, tt.after, tt.records)
			got := describeLinks(shown.Tables())

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("relations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestUnchangedTablesRelations(t *testing.T) {
	t.Parallel()

	schema := linkSchema(true)
	shown, after := linkDiagram(t, schema, schema, nil)

	got := describeLinks(domain.UnchangedTables(after, shown))
	want := []string{
		"unchanged child: parent_id -> public.parent(id) inferred many/zeroOrOne",
		"  keys: id,parent_id",
		"unchanged parent:",
		"  keys: id",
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

// relationForm は、版の違いを取る形式 format と DB の種類 dialect（空なら Flyway の PostgreSQL）と、
// 版の SQL に書いた列の名前の変更 renames。
type relationForm struct {
	format  domain.MigrationFormat
	dialect domain.Dialect
	renames []domain.ColumnRename
}

// relationPair は、before から after への版の違いを、form で取る。
func relationPair(
	t *testing.T, before, after domain.SchemaParams, form relationForm,
) (domain.Snapshot, domain.Snapshot, domain.SchemaDiff) {
	t.Helper()

	b := mustSnapshot(t, "1.0.1", before)

	schema, err := domain.NewSchema(after)
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	a, err := domain.NewSnapshotWithColumnRenames(mustVersion(t, "1.0.2"), schema, form.renames)
	if err != nil {
		t.Fatalf("NewSnapshotWithColumnRenames: %v", err)
	}

	snapshots, err := domain.NewSnapshots([]domain.Snapshot{b, a})
	if err != nil {
		t.Fatalf("NewSnapshots: %v", err)
	}

	return b, a, snapshots.Diffs(
		cmp.Or(form.format, domain.MigrationFormatFlyway), cmp.Or(form.dialect, domain.DialectPostgres),
	)[1]
}

// shiftedRelationSchema は、relationSchema の ref の外部キーの列の手前に、withMemo なら列 memo を置いたスキーマを返す。
// memo を消すと、外部キーの列の番号が 1 つ詰まる（MySQL の ORDINAL_POSITION と、版ごとに新しい DB に流す宣言型の attnum）。
func shiftedRelationSchema(withMemo bool) domain.SchemaParams {
	p := relationSchema("ref_parent_fkey", "id", true)
	p.Tables[1].Columns = []domain.ColumnParams{
		col(1, "id", "bigint"),
		col(2, "parent_id", "bigint"),
		col(3, "note", "text"),
	}

	if withMemo {
		p.Tables[1].Columns = []domain.ColumnParams{
			col(1, "id", "bigint"), col(2, "memo", "text"), col(3, "parent_id", "bigint"), col(4, "note", "text"),
		}
	}

	return p
}

// renamedRelationSchema は、relationSchema から ref の外部キーを消し、ref.parent_id を legacy_parent_id に、
// parent.code を slug に変えたスキーマを返す。
func renamedRelationSchema() domain.SchemaParams {
	p := relationSchema("", "", true)
	p.Tables[0].Columns[1].Name = "slug"
	p.Tables[0].Constraints[1].Columns = []string{"slug"}
	p.Tables[0].Constraints[1].Definition = "UNIQUE (slug)"
	p.Tables[1].Columns[1].Name = "legacy_parent_id"

	return p
}

// withoutNamespace は、p のテーブルと外部キーの指す先から名前空間を除く（MySQL のスキーマの形）。
func withoutNamespace(p domain.SchemaParams) domain.SchemaParams {
	for i := range p.Tables {
		p.Tables[i].Namespace = ""

		for j := range p.Tables[i].Constraints {
			p.Tables[i].Constraints[j].ReferencedNamespace = ""
		}
	}

	return p
}

func describeLinks(tables []domain.DiagramTable) []string {
	var out []string

	for _, tbl := range tables {
		var links []string

		for _, d := range tbl.Relations() {
			r := d.Relation()
			links = append(links, fmt.Sprintf(
				" %s -> %s(%s) %s %s/%s",
				strings.Join(r.Columns(), ","),
				r.ReferencedTable(),
				strings.Join(r.ReferencedColumns(), ","),
				r.State(),
				d.Referencing(),
				d.Referenced(),
			))
		}

		out = append(out, fmt.Sprintf("%s %s:%s", tbl.Status(), tbl.Table().Name().Name(), strings.Join(links, ";")),
			"  keys: "+strings.Join(inKeysColumns(tbl), ","))
	}

	return out
}

// linkSchema は、parent（id, code, note）と、外部キーの無い child（id, parent_id, ref_code）を持つスキーマを返す。
// child.parent_id は、列名から parent.id を指すと推定される。withNote なら child に列 note を足す。
func linkSchema(withNote bool) domain.SchemaParams {
	parent := diffTable("parent", col(1, "id", "bigint"), col(2, "code", "bigint"), col(3, "note", "text"))
	parent.Constraints = []domain.ConstraintParams{pk("parent_pkey", "id")}

	child := diffTable("child", col(1, "id", "bigint"), col(2, "parent_id", "bigint"), col(3, "ref_code", "bigint"))
	child.Constraints = []domain.ConstraintParams{pk("child_pkey", "id")}

	if withNote {
		child.Columns = append(child.Columns, col(4, "note", "text"))
	}

	return domain.SchemaParams{Tables: []domain.TableParams{parent, child}}
}

// linkDiagram は、before から after への版の差分のみの図を、after の版の関連（records は関連の記録）で作り、
// after のスキーマと合わせて返す。
func linkDiagram(
	t *testing.T, before, after domain.SchemaParams, records []domain.RelationRecordParams,
) (domain.DiffDiagram, domain.Schema) {
	t.Helper()

	b, a := mustSnapshot(t, "1.0.1", before), mustSnapshot(t, "1.0.2", after)

	snapshots, err := domain.NewSnapshots([]domain.Snapshot{b, a})
	if err != nil {
		t.Fatalf("NewSnapshots: %v", err)
	}

	recs, err := domain.NewRelationRecords(records)
	if err != nil {
		t.Fatalf("NewRelationRecords: %v", err)
	}

	diffs := snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)

	shown := domain.NewDiffDiagram(
		b.Schema(),
		a.Schema(),
		diffs[1],
		domain.DataChanges{},
		snapshots.Relations(diffs, recs)[1],
	)

	return shown, a.Schema()
}
