package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestRelationDetailRequests(t *testing.T) {
	t.Parallel()

	withFK := func(p domain.SchemaParams, cs ...domain.ConstraintParams) domain.SchemaParams {
		p.Tables[1].Constraints = append(p.Tables[1].Constraints, cs...)

		return p
	}
	withoutParentID := func() domain.SchemaParams {
		p := linkSchema(false)
		p.Tables[1].Columns = []domain.ColumnParams{col(1, "id", "bigint"), col(3, "ref_code", "bigint")}

		return p
	}
	twoColumns := domain.ConstraintParams{
		Name: "child_pair_fkey", Kind: domain.ConstraintKindForeignKey, Columns: []string{"parent_id", "ref_code"},
		ReferencedNamespace: "public", ReferencedTable: "parent", ReferencedColumns: []string{"id", "code"},
		Definition: "FOREIGN KEY (parent_id, ref_code) REFERENCES parent(id, code)",
	}
	parentFK := fkTo("child_parent_id_fkey", "parent_id", "parent")
	// filled は、records の前に、どの版のテーブルも指さない記録を足し、記録ファイルの記録を n 件にする。
	filled := func(n int, records ...domain.RelationRecordParams) []domain.RelationRecordParams {
		out := make([]domain.RelationRecordParams, 0, n)
		for i := range n - len(records) {
			out = append(out, record("other", fmt.Sprintf("c%d", i), "parent", "id", "confirmed"))
		}

		return append(out, records...)
	}

	tests := []struct {
		name    string
		schemas []domain.SchemaParams
		records []domain.RelationRecordParams
		// version は、関連を見る版（0 から数える）。
		version int
		// want は、関連ごとの「<テーブル>.<列> -> <指す先>.<列>: <頼める操作>/… | <頼めないわけ>/…」。
		// 置き換える下書きの操作には「(replaces)」を付ける。
		want []string
	}{
		{
			name:    "推定の関連は、確認済みにする・除外するの両方を頼める",
			schemas: []domain.SchemaParams{linkSchema(false)},
			want:    []string{"child.parent_id -> parent.id: confirm/exclude | "},
		},
		{
			name:    "外部キーの関連は、確認済みにするだけを頼める。除外は Check が誤りにするので頼めない",
			schemas: []domain.SchemaParams{withFK(linkSchema(false), parentFK)},
			want:    []string{"child.parent_id -> parent.id: confirm | 最後の版に外部キーの制約があるので、除外にはできません"},
		},
		{
			name:    "記録で確認済みの関連は、除外にするだけを、記録を置き換える下書きで頼める",
			schemas: []domain.SchemaParams{linkSchema(false)},
			records: []domain.RelationRecordParams{record("child", "ref_code", "parent", "code", "confirmed")},
			want: []string{
				"child.parent_id -> parent.id: confirm/exclude | ",
				"child.ref_code -> parent.code: exclude(replaces) | 記録ファイルで確認済みにしてあります",
			},
		},
		{
			name:    "記録で確認済みの外部キーは、どちらも頼めない",
			schemas: []domain.SchemaParams{withFK(linkSchema(false), parentFK)},
			records: []domain.RelationRecordParams{record("child", "parent_id", "parent", "id", "confirmed")},
			want: []string{
				"child.parent_id -> parent.id:  | 記録ファイルで確認済みにしてあります/最後の版に外部キーの制約があるので、除外にはできません",
			},
		},
		{
			name:    "前の版の外部キーを除外と記録していれば、確認済みにするを、記録を置き換える下書きで頼める",
			schemas: []domain.SchemaParams{withFK(linkSchema(false), parentFK), linkSchema(false)},
			records: []domain.RelationRecordParams{record("child", "parent_id", "parent", "id", "excluded")},
			want: []string{
				"child.parent_id -> parent.id: confirm(replaces) | 記録ファイルで除外にしてあります",
			},
		},
		{
			name:    "最後の版に列が無い関連は、記録できない",
			schemas: []domain.SchemaParams{linkSchema(false), withoutParentID()},
			want: []string{
				"child.parent_id -> parent.id:  | 最後の版にこの関連のテーブルか列が無いので、記録できません。記録は最後の版のスキーマと照らします",
			},
		},
		{
			name:    "記録が上限より 1 件少なければ、記録を足す下書きを頼める",
			schemas: []domain.SchemaParams{linkSchema(false)},
			records: filled(domain.MaxRelationRecords - 1),
			want:    []string{"child.parent_id -> parent.id: confirm/exclude | "},
		},
		{
			name:    "記録が上限に達していれば、記録を足す下書きは頼めない。置き換える下書きは件数が増えないので頼める",
			schemas: []domain.SchemaParams{linkSchema(false)},
			records: filled(domain.MaxRelationRecords, record("child", "ref_code", "parent", "code", "confirmed")),
			want: []string{
				"child.parent_id -> parent.id:  | 記録ファイルの記録が上限の 10000 件に達しているので、記録を足せません",
				"child.ref_code -> parent.code: exclude(replaces) | 記録ファイルで確認済みにしてあります",
			},
		},
		{
			name:    "2 列以上の外部キーは、記録ファイルに書けない",
			schemas: []domain.SchemaParams{withFK(linkSchema(false), twoColumns)},
			want:    []string{"child.parent_id,ref_code -> parent.id,code:  | 2 列以上の関連は、記録ファイルに書けません"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			snapshots := mustSnapshots(t, tt.schemas)
			diffs := snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)
			relations := snapshots.Relations(diffs, mustRelationRecords(t, tt.records...))[tt.version]

			got := make([]string, 0, len(relations))
			for _, r := range relations {
				got = append(got, describeRequests(r))
			}

			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestRelationDetailRequestsInherited(t *testing.T) {
	t.Parallel()

	shown, _ := linkDiagram(t, domain.SchemaParams{Tables: partitioned(true)[:2]},
		domain.SchemaParams{Tables: partitioned(true)}, nil)

	for _, tbl := range shown.Tables() {
		if tbl.Table().Name().Name() != "orders_2025" {
			continue
		}

		d, ok := tbl.ForeignKeys()[0].Detail()
		if !ok {
			t.Fatal("orders_2025 の外部キーに詳細が無い")
		}

		if len(d.Requests()) != 0 || strings.Join(d.RecordNotes(), "/") != "親のテーブルの外部キーを写した関連なので、ここからは記録できません" {
			t.Errorf("requests = %d, notes = %q", len(d.Requests()), d.RecordNotes())
		}

		return
	}

	t.Fatal("orders_2025 が図に無い")
}

func TestRecordRequestText(t *testing.T) {
	t.Parallel()

	place := "確かめられたら、erv build が読む設定ファイル（既定は erv.yaml）と同じフォルダにある erv-relations.yaml"
	tail := []string{
		"reason が空のままでは、erv build が止まります。",
		"確かめられなかったときと、頼みたいことと違うと分かったときは、記録を書かずに、分かったことを教えてください。",
		"",
		"```yaml",
		`  - schema: "public"`,
		`    table: "child"`,
	}

	tests := []struct {
		name    string
		records []domain.RelationRecordParams
		action  domain.RecordAction
		want    []string
	}{
		{
			name:   "推定の関連を確認済みにする依頼文",
			action: domain.RecordConfirm,
			want: slices.Concat([]string{
				"erv の ER 図で選んだ関連を、コードを調べて確かめてください。",
				"",
				"- 関連: child.parent_id → parent.id",
				"- erv の推定: 列名 parent_id から parent を指すと推定",
				"- 確かめた根拠: まだありません",
				"- 頼みたいこと: child.parent_id の値が parent.id を指す（関連がある）ことを確かめ、確認済みとして記録する",
				"",
				place + " の relations: の下に、次の下書きを足してください。字下げは、ファイルにある項目に合わせてください。" +
					"ファイルが無ければ、1 行目を relations: にして作ってください。",
				"reason には、関連があると言える根拠を書いてください。" +
					"そう言えるコードの場所（ファイルと関数など）と、そこから分かることです。" + tail[0],
			}, tail[1:], []string{
				`    column: "parent_id"`,
				`    referencedSchema: "public"`,
				`    referencedTable: "parent"`,
				`    referencedColumn: "id"`,
				`    state: "confirmed"`,
				`    reason: ""`,
				"```",
				"",
			}),
		},
		{
			name:    "記録で確認済みの関連を除外する依頼文は、根拠を出し、記録を置き換えてもらう",
			records: []domain.RelationRecordParams{record("child", "ref_code", "parent", "code", "confirmed")},
			action:  domain.RecordExclude,
			want: slices.Concat([]string{
				"erv の ER 図で選んだ関連を、コードを調べて確かめてください。",
				"",
				"- 関連: child.ref_code → parent.code",
				"- erv の推定: 列名からはこの関連を推定していません",
				"- 確かめた根拠: child.ref_code の根拠",
				"- 頼みたいこと: child.ref_code が parent.code を指していない（関連ではない）ことを確かめ、除外として記録する",
				"",
				place + " にあるこの関連の記録（今は state: confirmed）を、次の下書きに置き換えてください。" +
					"同じ関連の記録を 2 つにすると、erv build が止まります。",
				"reason には、関連ではないと言える根拠を書いてください。" +
					"そう言えるコードの場所（ファイルと関数など）と、そこから分かることです。" + tail[0],
			}, tail[1:], []string{
				`    column: "ref_code"`,
				`    referencedSchema: "public"`,
				`    referencedTable: "parent"`,
				`    referencedColumn: "code"`,
				`    state: "excluded"`,
				`    reason: ""`,
				"```",
				"",
			}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			snapshots := mustSnapshots(t, []domain.SchemaParams{linkSchema(false)})
			diffs := snapshots.Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)
			relations := snapshots.Relations(diffs, mustRelationRecords(t, tt.records...))[0]

			q, ok := findRequest(relations, tt.action, len(tt.records) > 0)
			if !ok {
				t.Fatalf("%s の依頼が無い", tt.action)
			}

			if got, want := q.Text(domain.DialectPostgres), strings.Join(tt.want, "\n"); got != want {
				t.Errorf("text:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestRelationRecordParamsDraft(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		p    domain.RelationRecordParams
		want string
	}{
		{
			name: "スキーマを省いた記録は、schema と referencedSchema を書かない",
			p: domain.RelationRecordParams{
				Table: "orders", Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id",
				State: "confirmed",
			},
			want: "  - table: \"orders\"\n    column: \"customer_id\"\n    referencedTable: \"customers\"\n" +
				"    referencedColumn: \"id\"\n    state: \"confirmed\"\n    reason: \"\"\n",
		},
		{
			name: "引用符と逆斜線は逃がす",
			p: domain.RelationRecordParams{
				Schema: `a"b`, Table: `c\d`, Column: "e: f", ReferencedTable: "# g", ReferencedColumn: "null",
				State: "excluded", Reason: "x",
			},
			want: "  - schema: \"a\\\"b\"\n    table: \"c\\\\d\"\n    column: \"e: f\"\n" +
				"    referencedTable: \"# g\"\n    referencedColumn: \"null\"\n" +
				"    state: \"excluded\"\n    reason: \"x\"\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.p.Draft(); got != tt.want {
				t.Errorf("draft:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// findRequest は、relations のうち、recorded なら記録の根拠のある関連の、無ければ根拠の無い関連の、action の依頼を返す。
func findRequest(
	relations []domain.Relation, action domain.RecordAction, recorded bool,
) (domain.RecordRequest, bool) {
	for _, r := range relations {
		if (r.Evidence() != "") != recorded {
			continue
		}

		for _, q := range r.Detail().Requests() {
			if q.Action() == action {
				return q, true
			}
		}
	}

	return domain.RecordRequest{}, false
}

func describeRequests(r domain.Relation) string {
	d := r.Detail()
	actions := make([]string, 0, len(d.Requests()))

	for _, q := range d.Requests() {
		a := string(q.Action())
		if q.Replaces() {
			a += "(replaces)"
		}

		actions = append(actions, a)
	}

	return fmt.Sprintf("%s.%s -> %s.%s: %s | %s", r.Table().Name(), strings.Join(r.Columns(), ","),
		r.ReferencedTable().Name(), strings.Join(r.ReferencedColumns(), ","),
		strings.Join(actions, "/"), strings.Join(d.RecordNotes(), "/"))
}
