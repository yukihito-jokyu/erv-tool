package domain_test

import (
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// TestNewVersionSummary は、版の一覧の要約の決まり（#19）を、決まりごとに 1 つずつ確かめる。
func TestNewVersionSummary(t *testing.T) {
	t.Parallel()

	setUpdatedAt := func(body string) domain.FunctionParams {
		return domain.FunctionParams{Namespace: "public", Name: "set_updated_at", Definition: body}
	}
	with := func(p domain.SchemaParams, edit func(*domain.SchemaParams)) domain.SchemaParams {
		edit(&p)

		return p
	}
	insert := []domain.DataChangeParams{{
		Kind: domain.DataChangeInsert, Rows: 4, Table: domain.TableNameParams{Namespace: "public", Name: "orders"},
	}}
	update := []domain.DataChangeParams{{
		Kind: domain.DataChangeUpdate, Rows: 4, Table: domain.TableNameParams{Namespace: "public", Name: "orders"},
	}}

	tests := []struct {
		name       string
		before     domain.SchemaParams
		after      domain.SchemaParams
		data       []domain.DataChangeParams
		wantSchema domain.SchemaSummary
		wantTables int
		wantData   domain.DataSummary
	}{
		{
			name:       "スキーマもデータも変えない版は変更なし",
			before:     diagramV21(),
			after:      diagramV21(),
			wantSchema: domain.SchemaSummaryNone,
		},
		{
			name:   "テーブルを足しただけの版は +N テーブル。関数を一緒に足しても同じ",
			before: domain.SchemaParams{},
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{setUpdatedAt("BEGIN END")}
			}),
			wantSchema: domain.SchemaSummaryTablesAdded,
			wantTables: 5,
		},
		{
			name:   "既にある関数を変え、テーブルを足した版は、足しただけではないので関数などの変更",
			before: domain.SchemaParams{Functions: []domain.FunctionParams{setUpdatedAt("BEGIN END")}},
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{setUpdatedAt("BEGIN RETURN NEW; END")}
			}),
			wantSchema: domain.SchemaSummaryOthers,
			wantTables: 5,
		},
		{
			name: "テーブルを消しただけの版は −N テーブル。関数を一緒に消しても同じ",
			before: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{setUpdatedAt("BEGIN END")}
			}),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables = p.Tables[:4]
			}),
			wantSchema: domain.SchemaSummaryTablesDropped,
			wantTables: 1,
		},
		{
			name: "既にある関数を変え、テーブルを消した版は、消しただけではないので関数などの変更",
			before: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{setUpdatedAt("BEGIN END")}
			}),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables = p.Tables[:4]
				p.Functions = []domain.FunctionParams{setUpdatedAt("BEGIN RETURN NEW; END")}
			}),
			wantSchema: domain.SchemaSummaryOthers,
			wantTables: 1,
		},
		{
			name:   "テーブルをビューに作り直した版は、足したテーブルに数える",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables[4] = view("tenants", "SELECT 1 AS id", col(1, "id", "bigint"))
			}),
			wantSchema: domain.SchemaSummaryTablesAdded,
			wantTables: 1,
		},
		{
			name:   "索引だけを変えた版は索引の変更",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables[2].Indexes = []domain.IndexParams{{
					Name: "ix_order_items_order_id", Keys: []domain.IndexKeyParams{{Column: "order_id"}},
					Definition: "CREATE INDEX ix_order_items_order_id ON public.order_items USING btree (order_id)",
				}}
			}),
			wantSchema: domain.SchemaSummaryIndexes,
			wantTables: 1,
		},
		{
			name:   "列の型だけを変えた版は型変更",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables[0].Columns[1].Type = "character varying(200)"
			}),
			wantSchema: domain.SchemaSummaryTypes,
			wantTables: 1,
		},
		{
			name:       "足した・変えた・消したテーブルが混ざる版は、全部を数えて N テーブル変更",
			before:     diagramV21(),
			after:      diagramV22(),
			wantSchema: domain.SchemaSummaryTablesChanged,
			wantTables: 3,
		},
		{
			name:   "トリガーを足した版は N テーブル変更",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables[3].Triggers = []domain.TriggerParams{{Name: "trg_orders", Definition: "BEFORE UPDATE"}}
			}),
			wantSchema: domain.SchemaSummaryTablesChanged,
			wantTables: 1,
		},
		{
			name: "関数を変え、テーブルも変えた版は関数などの変更",
			before: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{setUpdatedAt("BEGIN END")}
			}),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{setUpdatedAt("BEGIN RETURN NEW; END")}
				p.Tables[3].Columns = append(p.Tables[3].Columns, col(9, "billing_ref", "text"))
			}),
			wantSchema: domain.SchemaSummaryOthers,
			wantTables: 1,
		},
		{
			name:   "列挙型だけを足した版は関数などの変更",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Enums = []domain.EnumParams{{Namespace: "public", Name: "order_status", Values: []string{"draft"}}}
			}),
			wantSchema: domain.SchemaSummaryOthers,
		},
		{
			name:   "serial の列を足した版は N テーブル変更（列とともに生まれたシーケンスは差分に出ない）",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables[3].Columns = append(p.Tables[3].Columns, col(9, "seq_no", "bigint"))
				p.Sequences = []domain.SequenceParams{seqNo()}
			}),
			wantSchema: domain.SchemaSummaryTablesChanged,
			wantTables: 1,
		},
		{
			name:   "シーケンスだけを足した版は関数などの変更",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{seqNo()}
			}),
			wantSchema: domain.SchemaSummaryOthers,
		},
		{
			name:       "行を足しただけの版はデータ投入",
			before:     diagramV21(),
			after:      diagramV21(),
			data:       insert,
			wantSchema: domain.SchemaSummaryNone,
			wantData:   domain.DataSummaryInsert,
		},
		{
			name:   "スキーマと行の両方を変えた版は、両方を持つ",
			before: diagramV21(),
			after: with(diagramV21(), func(p *domain.SchemaParams) {
				p.Tables[3].Columns = append(p.Tables[3].Columns, col(9, "note", "text"))
			}),
			data:       update,
			wantSchema: domain.SchemaSummaryTablesChanged,
			wantTables: 1,
			wantData:   domain.DataSummaryUpdate,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			diff := mustSnapshots(t, []domain.SchemaParams{tt.before, tt.after}).
				Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)[1]
			got := domain.NewVersionSummary(diff, diagramData(t, tt.data))

			if got.Schema() != tt.wantSchema || got.Tables() != tt.wantTables || got.Data() != tt.wantData {
				t.Errorf("summary = (%q, %d, %q), want (%q, %d, %q)",
					got.Schema(), got.Tables(), got.Data(), tt.wantSchema, tt.wantTables, tt.wantData)
			}
		})
	}
}

func seqNo() domain.SequenceParams {
	return domain.SequenceParams{
		Namespace: "public", Name: "orders_seq_no_seq", Definition: "AS bigint START WITH 1",
		OwnedBy: domain.SequenceOwnerParams{
			Table: domain.TableNameParams{Namespace: "public", Name: "orders"}, Column: "seq_no",
		},
	}
}
