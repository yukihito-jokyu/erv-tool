package settingfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// recordsYAML は、PostgreSQL のスキーマ付きの名前と、MySQL の camelCase の名前の記録。
const recordsYAML = `relations:
  - table: orders
    column: billing_ref
    referencedTable: invoices
    referencedColumn: invoice_no
    state: confirmed
    reason: OrderService で請求書番号から請求書を引く
  - schema: public
    table: audit_logs
    column: target_id
    referencedSchema: public
    referencedTable: customers
    referencedColumn: id
    state: excluded
    reason: 種類ごとに別テーブルを指すため参照ではない
  - table: OrderItem
    column: customerId
    referencedTable: Customers
    referencedColumn: id
    state: confirmed
    reason: "OrderItemRepository: Customers と結合"
`

func TestReaderReadRelationRecords(t *testing.T) {
	t.Parallel()

	records, err := NewReader().ReadRelationRecords(t.Context(), writeRecords(t, t.TempDir(), recordsYAML))
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	if err := records.Check(recordsSchema(t)); err != nil {
		t.Errorf("Check: %v", err)
	}
}

func TestReaderReadRelationRecordsNone(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		filepath.Join(t.TempDir(), domain.RelationRecordsFile),
		writeRecords(t, t.TempDir(), ""),
		writeRecords(t, t.TempDir(), "relations:\n"),
		writeRecords(t, t.TempDir(), "relations: []\n"),
	} {
		records, err := NewReader().ReadRelationRecords(t.Context(), path)
		if err != nil {
			t.Fatalf("%s: err = %v", path, err)
		}

		empty, err := domain.NewSchema(domain.SchemaParams{})
		if err != nil {
			t.Fatalf("NewSchema: %v", err)
		}

		if err := records.Check(empty); err != nil {
			t.Errorf("%s: Check = %v, want no records", path, err)
		}
	}
}

func TestReaderReadRelationRecordsInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		yaml      string
		wantLines []string
		wantErrs  []error
	}{
		{
			name:      "項目の並びでない",
			yaml:      "- table: orders\n",
			wantLines: []string{"erv-relations.yaml:1:1: (root): must be a mapping"},
			wantErrs:  []error{ErrNotMapping},
		},
		{
			name: "知らない項目と、列でない relations",
			yaml: "relation: []\nrelations: orders\n",
			wantLines: []string{
				"erv-relations.yaml:1:1: relation: unknown field",
				"erv-relations.yaml:2:12: relations: must be a sequence",
			},
			wantErrs: []error{ErrUnknownField, ErrNotSequence},
		},
		{
			name: "欠けた項目は列の項目の場所で返す",
			yaml: "relations:\n  - table: orders\n    note: x\n",
			wantLines: []string{
				"erv-relations.yaml:2:5: relations[0].column: is required",
				"erv-relations.yaml:2:5: relations[0].reason: is required",
				"erv-relations.yaml:2:5: relations[0].referencedColumn: is required",
				"erv-relations.yaml:2:5: relations[0].referencedTable: is required",
				"erv-relations.yaml:2:5: relations[0].state: is required",
				"erv-relations.yaml:3:5: relations[0].note: unknown field",
			},
			wantErrs: []error{domain.ErrSettingValueRequired, ErrUnknownField},
		},
		{
			name: "型の誤りと、状態の誤り",
			yaml: "relations:\n  - {table: orders, column: 1, referencedTable: [a], referencedColumn: id, " +
				"state: inferred, reason: r}\n",
			wantLines: []string{
				"erv-relations.yaml:2:29: relations[0].column: must be a string; quote it like \"1\"",
				"erv-relations.yaml:2:49: relations[0].referencedTable: must be a string",
				"erv-relations.yaml:2:83: relations[0].state: must be confirmed or excluded",
			},
			wantErrs: []error{ErrNotString, domain.ErrRelationRecordStateInvalid},
		},
		{
			name: "見えない文字",
			yaml: "relations:\n  - {table: \"orders\\n\", column: c, referencedTable: t, referencedColumn: id, " +
				"state: confirmed, reason: \"a\\tb\"}\n",
			wantLines: []string{
				"erv-relations.yaml:2:13: relations[0].table: must not contain control or invisible characters",
				"erv-relations.yaml:2:104: relations[0].reason: must not contain control or invisible characters",
			},
			wantErrs: []error{
				domain.ErrRelationRecordNameHasControlChar, domain.ErrRelationRecordReasonHasControlChar,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			_, err := NewReader().ReadRelationRecords(t.Context(), writeRecords(t, dir, tt.yaml))

			if got := diagnosticLines(t, err, dir); !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}

			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("errors.Is(err, %v) = false", want)
				}
			}
		})
	}
}

func TestReaderLocateRelationRecords(t *testing.T) {
	t.Parallel()

	const yaml = `relations:
  - table: orders
    column: billing_no
    referencedTable: invoices
    referencedColumn: invoice_no
    state: confirmed
    reason: r
  - {table: OrderItem, column: customerId, referencedTable: Customer, referencedColumn: id,
     state: confirmed, reason: r}
  - {table: orders, column: billing_ref, referencedTable: invoices, referencedColumn: invoice_no,
     state: confirmed, reason: r}
  - {table: orders, column: billing_ref, referencedTable: invoices, referencedColumn: invoice_no,
     state: excluded, reason: r}
`

	dir := t.TempDir()
	path := writeRecords(t, dir, yaml)

	records, err := NewReader().ReadRelationRecords(t.Context(), path)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	err = NewReader().LocateRelationRecords(t.Context(), path, records.Check(recordsSchema(t)))

	want := []string{
		"erv-relations.yaml:3:13: relations[0].column: must be a column of the table in the schema of the last version",
		"erv-relations.yaml:8:61: relations[1].referencedTable: must be a table in the schema of the last version",
		"erv-relations.yaml:12:5: relations[3]: must be unique among relations (the same column and referenced column)",
	}
	if got := diagnosticLines(t, err, dir); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if !errors.Is(err, domain.ErrRelationRecordColumnNotFound) {
		t.Errorf("errors.Is(err, ErrRelationRecordColumnNotFound) = false")
	}
}

// TestReaderReadRelationRecordDraft は、関連の詳細でコピーする下書き（domain.RelationRecordParams.Draft）を、記録ファイルに
// 貼って読めることを確かめる（#30）。名前は YAML の書き方の字や、引用符が無いと文字列でなくなる値にする。
func TestReaderReadRelationRecordDraft(t *testing.T) {
	t.Parallel()

	names := []string{
		`a"b`, `c\d`, "e: f", "# g", "null", "true", "123", "~", "- x", " space ", "注文", "it's",
		"{x}", "[y]", "*a", "&b", "!t", "%p", "@q", "`r`", "a b", "|", ">", "yes",
	}

	for _, name := range names {
		p := domain.RelationRecordParams{
			Schema: name, Table: name + "_t", Column: name, ReferencedSchema: "public", ReferencedTable: name,
			ReferencedColumn: "id", State: "confirmed", Reason: name + ` の根拠: "x" # y`,
		}

		table := func(ns, name, column string) domain.TableParams {
			return domain.TableParams{
				Namespace: ns, Name: name, Kind: domain.TableKindTable,
				Columns: []domain.ColumnParams{{Number: 1, Name: column, Type: "bigint"}},
			}
		}
		tables := append(recordsTables(), table(name, name+"_t", name), table("public", name, "id"))

		schema, err := domain.NewSchema(domain.SchemaParams{Tables: tables})
		if err != nil {
			t.Fatalf("%q: NewSchema: %v", name, err)
		}

		// 新しく作ったファイルに貼る形と、既にある記録の後ろに足す形。
		for _, content := range []string{"relations:\n" + p.Draft(), recordsYAML + p.Draft()} {
			records, err := NewReader().ReadRelationRecords(t.Context(), writeRecords(t, t.TempDir(), content))
			if err != nil {
				t.Errorf("%q: read:\n%s\nerr = %v", name, content, err)

				continue
			}

			// 名前が 1 字でも変わって読まれると、テーブルか列が見つからない誤りになる。
			if err := records.Check(schema); err != nil {
				t.Errorf("%q: Check = %v", name, err)
			}
		}
	}
}

// TestReaderReadRelationRecordDraftWithoutReason は、根拠を書かずに貼った下書きが、reason の場所を付けた誤りになることを
// 確かめる。仮の根拠を入れないので、調べずに貼っても確認済みにはならない（#12）。
func TestReaderReadRelationRecordDraftWithoutReason(t *testing.T) {
	t.Parallel()

	p := domain.RelationRecordParams{
		Table: "orders", Column: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id", State: "excluded",
	}

	_, err := NewReader().ReadRelationRecords(t.Context(), writeRecords(t, t.TempDir(), "relations:\n"+p.Draft()))

	var invalid *InvalidSettingError
	if !errors.As(err, &invalid) {
		t.Fatalf("err = %v, want *InvalidSettingError", err)
	}

	want := []string{":7:13: relations[0].reason: is required"}
	if got := invalid.DiagnosticLines(); len(got) != 1 || !strings.HasSuffix(got[0], want[0]) {
		t.Errorf("diagnostics = %q, want suffix %q", got, want)
	}
}

func writeRecords(t *testing.T, dir, content string) string {
	t.Helper()

	path := filepath.Join(dir, domain.RelationRecordsFile)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	return path
}

// recordsSchema は、recordsYAML の記録の両端を持つスキーマ。PostgreSQL の public と、MySQL のスキーマの無いテーブルを並べる。
func recordsSchema(t *testing.T) domain.Schema {
	t.Helper()

	schema, err := domain.NewSchema(domain.SchemaParams{Tables: recordsTables()})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	return schema
}

// recordsTables は、recordsSchema のテーブル。
func recordsTables() []domain.TableParams {
	table := func(ns, name string, columns ...string) domain.TableParams {
		p := domain.TableParams{Namespace: ns, Name: name, Kind: domain.TableKindTable}
		for i, c := range append([]string{"id"}, columns...) {
			p.Columns = append(p.Columns, domain.ColumnParams{Number: i + 1, Name: c, Type: "bigint"})
		}

		return p
	}

	return []domain.TableParams{
		table("", "Customers"), table("", "OrderItem", "customerId"),
		table("public", "audit_logs", "target_id"), table("public", "customers"),
		table("public", "invoices", "invoice_no"), table("public", "orders", "billing_ref"),
	}
}
