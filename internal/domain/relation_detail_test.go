package domain_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestDiagramRelationDetail(t *testing.T) {
	t.Parallel()

	withFK := func(p domain.SchemaParams, c domain.ConstraintParams) domain.SchemaParams {
		p.Tables[1].Constraints = append(p.Tables[1].Constraints, c)

		return p
	}
	withoutParentID := func() domain.SchemaParams {
		p := linkSchema(false)
		p.Tables[1].Columns = []domain.ColumnParams{col(1, "id", "bigint"), col(3, "ref_code", "bigint")}

		return p
	}
	parentFK := fkTo("child_parent_id_fkey", "parent_id", "parent")
	refCodeFK := fkTo("child_ref_code_fkey", "ref_code", "parent")
	confirmedParent := domain.RelationRecordParams{
		Table: "child", Column: "parent_id", ReferencedTable: "parent", ReferencedColumn: "id",
		State: "confirmed", Reason: "OrderService で結合",
	}
	confirmedCode := domain.RelationRecordParams{
		Table: "child", Column: "ref_code", ReferencedTable: "parent", ReferencedColumn: "code",
		State: "confirmed", Reason: "コードで結合",
	}

	tests := []struct {
		name    string
		before  domain.SchemaParams
		after   domain.SchemaParams
		records []domain.RelationRecordParams
		// want は、図の線ごとの「<テーブル>.<列> -> <指す先>.<指される列>: <erv の推定> | <根拠>/… | <列の追加の版>」。
		// 詳細を出さない線は「: -」。
		want []string
	}{
		{
			name:    "外部キーと同じ関連の記録があれば、推定の理由・制約・記録の根拠・列を足した版を出す",
			before:  linkSchema(false),
			after:   withFK(linkSchema(true), parentFK),
			records: []domain.RelationRecordParams{confirmedParent},
			want: []string{
				"child.parent_id -> parent.id: 列名 parent_id から parent を指すと推定" +
					" | 外部キーの制約 child_parent_id_fkey/OrderService で結合 | 1.0.1",
			},
		},
		{
			name:   "列名から推定していない外部キーは、推定していないと出し、根拠は制約だけにする",
			before: linkSchema(false),
			after:  withFK(linkSchema(true), refCodeFK),
			want: []string{
				"child.ref_code -> parent.id: 列名からはこの関連を推定していません | 外部キーの制約 child_ref_code_fkey | 1.0.1",
				"child.parent_id -> parent.id: 列名 parent_id から parent を指すと推定 |  | 1.0.1",
			},
		},
		{
			name:    "記録だけの確認済みの関連は、記録の根拠を出す。推定の関連は根拠を持たず、版で足した列ならその版を出す",
			before:  withoutParentID(),
			after:   linkSchema(true),
			records: []domain.RelationRecordParams{confirmedCode},
			want: []string{
				"child.parent_id -> parent.id: 列名 parent_id から parent を指すと推定 |  | 1.0.2",
				"child.ref_code -> parent.code: 列名からはこの関連を推定していません | コードで結合 | 1.0.1",
			},
		},
		{
			name:   "版で消えた外部キーには詳細を出さない",
			before: withFK(linkSchema(true), parentFK),
			after:  linkSchema(false),
			want: []string{
				"child.parent_id -> parent.id: -",
				"child.parent_id -> parent.id: 列名 parent_id から parent を指すと推定 |  | 1.0.1",
			},
		},
		{
			name:   "消したテーブルの外部キーには詳細を出さない",
			before: withFK(linkSchema(true), parentFK),
			after:  domain.SchemaParams{Tables: linkSchema(true).Tables[:1]},
			want: []string{
				"child.parent_id -> parent.id: -",
			},
		},
		{
			name:   "パーティションの子が親から写した外部キーは、制約を根拠にし、列を足した版は出さない",
			before: domain.SchemaParams{Tables: partitioned(true)[:2]},
			after:  domain.SchemaParams{Tables: partitioned(true)},
			want: []string{
				"orders_2025.client_ref -> customers.id: 列名からはこの関連を推定していません" +
					" | 外部キーの制約 fk_orders_client_ref | ",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			shown, _ := linkDiagram(t, tt.before, tt.after, tt.records)
			got := describeDetails(shown.Tables())

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("details:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestUnchangedTablesRelationDetail(t *testing.T) {
	t.Parallel()

	schema := linkSchema(true)
	schema.Tables[1].Constraints = append(
		schema.Tables[1].Constraints,
		fkTo("child_ref_code_fkey", "ref_code", "parent"),
	)
	shown, after := linkDiagram(t, schema, schema, nil)

	got := describeDetails(domain.UnchangedTables(after, shown))
	want := []string{
		"child.ref_code -> parent.id: 列名からはこの関連を推定していません | 外部キーの制約 child_ref_code_fkey | 1.0.1",
		"child.parent_id -> parent.id: 列名 parent_id から parent を指すと推定 |  | 1.0.1",
	}

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("details:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func describeDetails(tables []domain.DiagramTable) []string {
	var out []string

	line := func(table string, columns []string, target domain.TableName, referenced []string) string {
		return fmt.Sprintf("%s.%s -> %s.%s", table, strings.Join(columns, ","), target.Name(),
			strings.Join(referenced, ","))
	}
	detail := func(d domain.RelationDetail) string {
		return fmt.Sprintf(": %s | %s | %s", d.Inference(), strings.Join(d.Grounds(), "/"), d.Since())
	}

	for _, tbl := range tables {
		name := tbl.Table().Name().Name()

		for _, fk := range tbl.ForeignKeys() {
			c := fk.Constraint()
			text := line(name, c.Columns(), c.ReferencedTable(), c.ReferencedColumns())

			if d, ok := fk.Detail(); ok {
				out = append(out, text+detail(d))
			} else {
				out = append(out, text+": -")
			}
		}

		for _, r := range tbl.Relations() {
			rel := r.Relation()
			text := line(name, rel.Columns(), rel.ReferencedTable(), rel.ReferencedColumns())
			out = append(out, text+detail(r.Detail()))
		}
	}

	return out
}
