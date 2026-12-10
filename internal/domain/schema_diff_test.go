package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestSnapshotsDiffs(t *testing.T) {
	t.Parallel()

	contacts := func(columns ...domain.ColumnParams) domain.SchemaParams {
		c := diffTable("contacts", columns...)
		c.Constraints = []domain.ConstraintParams{pk("contacts_pkey", columns[0].Name)}

		return domain.SchemaParams{Tables: []domain.TableParams{c}}
	}

	renamed := contacts(col(1, "id", "bigint"), col(5, "phone", "text"))
	renamed.Tables[0].Constraints = append(renamed.Tables[0].Constraints, domain.ConstraintParams{
		Name: "ck_contacts_phone", Kind: domain.ConstraintKindCheck, Columns: []string{"phone"},
		Definition: "CHECK ((phone ~ '^[0-9-]+$'::text))",
	})

	tests := []struct {
		name    string
		format  domain.MigrationFormat
		schemas []domain.SchemaParams
		want    [][]string
	}{
		{
			name:    "最初の版は空のスキーマとの違い",
			format:  domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{v1_0_21()},
			want: [][]string{{
				`table_added public.customers`,
				`table_added public.legacy_bills`,
				`table_added public.orders`,
				`function_added public.set_updated_at()`,
			}},
		},
		{
			name:    "V1_0_22：テーブルの追加・削除、列の型変更と追加、索引の追加",
			format:  domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{v1_0_21(), v1_0_22()},
			want: [][]string{nil, {
				`table_added public.invoices`,
				`table_dropped public.legacy_bills`,
				`column_type_changed public.orders.amount "integer" -> "bigint"`,
				`column_added public.orders.invoiced_at`,
				`index_added public.orders.ix_orders_invoiced_at`,
			}},
		},
		{
			name:   "同じ名前で定義を変えて作り直した制約と索引は、変更",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				keyed("CHECK (a > 0)", "public.p1", "CREATE INDEX ix_t ON public.t USING btree (a)"),
				keyed("CHECK (a > 100)", "public.p2",
					"CREATE UNIQUE INDEX ix_t ON public.t USING btree (b) WHERE (b IS NOT NULL)"),
			},
			want: [][]string{nil, {
				`constraint_changed public.t.ck_a "CHECK (a > 0)" -> "CHECK (a > 100)"`,
				`constraint_changed public.t.fk_p "FOREIGN KEY (a) REFERENCES public.p1(id)" -> ` +
					`"FOREIGN KEY (a) REFERENCES public.p2(id)"`,
				`index_changed public.t.ix_t "CREATE INDEX ix_t ON public.t USING btree (a)" -> ` +
					`"CREATE UNIQUE INDEX ix_t ON public.t USING btree (b) WHERE (b IS NOT NULL)"`,
			}},
		},
		{
			name:   "列の名前を変えただけで変わった定義は、変更にしない（入れ替え・引用符の要る名前・指す先の列も）",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				renamedKeys([3]string{"a", "b", "user"}, "id",
					`CHECK (a > 0 AND "user" <> ''::text)`,
					"FOREIGN KEY (a) REFERENCES public.p(id)",
					`CREATE INDEX ix_t ON public.t USING btree (lower("user"), b DESC) WHERE (a IS NOT NULL)`),
				renamedKeys([3]string{"b", "a", "select"}, "pid",
					`CHECK (b > 0 AND "select" <> ''::text)`,
					"FOREIGN KEY (b) REFERENCES public.p(pid)",
					`CREATE INDEX ix_t ON public.t USING btree (lower("select"), a DESC) WHERE (b IS NOT NULL)`),
			},
			want: [][]string{nil, {
				`column_renamed public.p.pid "id" -> "pid"`,
				`column_renamed public.t.b "a" -> "b"`,
				`column_renamed public.t.a "b" -> "a"`,
				`column_renamed public.t.select "user" -> "select"`,
			}},
		},
		{
			name:   "名前を変えた列は、内部の番号で追い、名前の変更にする",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				contacts(col(1, "id", "bigint"), col(5, "tel", "text")),
				renamed,
			},
			want: [][]string{nil, {
				`column_renamed public.contacts.phone "tel" -> "phone"`,
				`constraint_added public.contacts.ck_contacts_phone`,
			}},
		},
		{
			name:   "名前と型を両方変えた列は、名前の変更と型の変更の 2 つ",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				contacts(col(1, "id", "bigint"), col(2, "tel", "text")),
				contacts(col(1, "id", "bigint"), col(2, "phone", "character varying(20)")),
			},
			want: [][]string{nil, {
				`column_renamed public.contacts.phone "tel" -> "phone"`,
				`column_type_changed public.contacts.phone "text" -> "character varying(20)"`,
			}},
		},
		{
			name:   "消して足した列は、番号が変わるので削除と追加（同じ名前でも）",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				contacts(col(1, "id", "bigint"), col(2, "tel", "text"), col(3, "memo", "text")),
				contacts(col(1, "id", "bigint"), col(3, "memo", "text"), col(4, "tel", "text")),
			},
			want: [][]string{nil, {
				`column_dropped public.contacts.tel`,
				`column_added public.contacts.tel`,
			}},
		},
		{
			name:   "名前を変えた後に、前の名前の列を足しても、名前の変更と追加",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				contacts(col(1, "id", "bigint"), col(2, "tel", "text")),
				contacts(col(1, "id", "bigint"), col(2, "phone", "text"), col(3, "tel", "text")),
			},
			want: [][]string{nil, {
				`column_renamed public.contacts.phone "tel" -> "phone"`,
				`column_added public.contacts.tel`,
			}},
		},
		{
			name:   "宣言型は版ごとに新しい DB に流すので、番号でなく名前で追う",
			format: domain.MigrationFormatDeclarative,
			schemas: []domain.SchemaParams{
				contacts(col(1, "id", "bigint"), col(2, "tel", "text")),
				contacts(col(1, "id", "bigint"), col(2, "memo", "text"), col(3, "tel", "text")),
				contacts(col(1, "id", "bigint"), col(2, "memo", "text"), col(3, "phone", "text")),
			},
			want: [][]string{nil, {
				`column_added public.contacts.memo`,
			}, {
				`column_dropped public.contacts.tel`,
				`column_added public.contacts.phone`,
			}},
		},
		{
			name:   "ビューは作り直すと番号が位置になるので、重ねて流す形式でも名前で追う",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				{Tables: []domain.TableParams{view("v_contacts", "SELECT 1",
					col(1, "id", "bigint"), col(2, "name", "text"))}},
				{Tables: []domain.TableParams{view("v_contacts", "SELECT 2",
					col(1, "id", "bigint"), col(2, "code", "text"), col(3, "name", "text"))}},
			},
			want: [][]string{nil, {
				`view_definition_changed public.v_contacts "SELECT 1" -> "SELECT 2"`,
				`column_added public.v_contacts.code`,
			}},
		},
		{
			name:   "NOT NULL・既定値・コメントの変更",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				before := contacts(col(1, "id", "bigint"), col(2, "status", "text"))
				after := contacts(col(1, "id", "bigint"), col(2, "status", "text"))
				after.Tables[0].Comment = "担当者"
				after.Tables[0].Columns[1].NotNull = true
				after.Tables[0].Columns[1].Default = "'draft'::text"
				after.Tables[0].Columns[1].Comment = "状態"

				return []domain.SchemaParams{before, after}
			}(),
			want: [][]string{nil, {
				`table_comment_changed public.contacts "" -> "担当者"`,
				`column_not_null_changed public.contacts.status "NULL" -> "NOT NULL"`,
				`column_default_changed public.contacts.status "" -> "'draft'::text"`,
				`column_comment_changed public.contacts.status "" -> "状態"`,
			}},
		},
		{
			name:   "種類が変わったテーブルは、削除と追加",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				view := domain.TableParams{
					Namespace: "public", Name: "contacts", Kind: domain.TableKindView, Definition: "SELECT 1 AS id",
					Columns: []domain.ColumnParams{col(1, "id", "integer")},
				}

				return []domain.SchemaParams{
					contacts(col(1, "id", "bigint")),
					{Tables: []domain.TableParams{view}},
				}
			}(),
			want: [][]string{nil, {
				`table_dropped public.contacts`,
				`table_added public.contacts`,
			}},
		},
		{
			name:   "ビューの定義・トリガー・関数・拡張の変更",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				schema := func(view, trigger, function, extension string) domain.SchemaParams {
					c := diffTable("contacts", col(1, "id", "bigint"))
					c.Triggers = []domain.TriggerParams{{Name: "tg_contacts", Definition: trigger}}
					v := domain.TableParams{
						Namespace: "public", Name: "v_contacts", Kind: domain.TableKindView, Definition: view,
						Columns: []domain.ColumnParams{col(1, "id", "bigint")},
					}

					return domain.SchemaParams{
						Tables: []domain.TableParams{c, v},
						Functions: []domain.FunctionParams{
							{Namespace: "public", Name: "f", Arguments: "integer", Definition: function},
						},
						Extensions: []domain.ExtensionParams{
							{Name: "pgcrypto", Version: extension, Namespace: "public"},
						},
					}
				}

				return []domain.SchemaParams{
					schema("SELECT id FROM contacts", "BEFORE UPDATE", "RETURN 1", "1.3"),
					schema("SELECT id FROM contacts WHERE id > 0", "AFTER UPDATE", "RETURN 2", "1.4"),
				}
			}(),
			want: [][]string{
				nil,
				{
					`trigger_changed public.contacts.tg_contacts "BEFORE UPDATE" -> "AFTER UPDATE"`,
					`view_definition_changed public.v_contacts "SELECT id FROM contacts" -> ` +
						`"SELECT id FROM contacts WHERE id > 0"`,
					`function_changed public.f(integer) "RETURN 1" -> "RETURN 2"`,
					`extension_changed pgcrypto "1.3" -> "1.4"`,
				},
			},
		},
		{
			name:   "トリガー・関数・拡張の追加と削除",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				before := contacts(col(1, "id", "bigint"))
				before.Tables[0].Triggers = []domain.TriggerParams{{Name: "tg_old", Definition: "BEFORE UPDATE"}}
				before.Functions = []domain.FunctionParams{{Namespace: "public", Name: "old", Definition: "RETURN 1"}}
				before.Extensions = []domain.ExtensionParams{{Name: "citext", Version: "1.6", Namespace: "public"}}

				after := contacts(col(1, "id", "bigint"))
				after.Tables[0].Triggers = []domain.TriggerParams{{Name: "tg_new", Definition: "BEFORE UPDATE"}}
				after.Functions = []domain.FunctionParams{{Namespace: "public", Name: "new", Definition: "RETURN 1"}}
				after.Extensions = []domain.ExtensionParams{{Name: "pgcrypto", Version: "1.3", Namespace: "public"}}

				return []domain.SchemaParams{before, after}
			}(),
			want: [][]string{nil, {
				`trigger_dropped public.contacts.tg_old`,
				`trigger_added public.contacts.tg_new`,
				`function_dropped public.old()`,
				`function_added public.new()`,
				`extension_dropped citext`,
				`extension_added pgcrypto`,
			}},
		},
		{
			name:   "変更の無い版は空",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				contacts(col(1, "id", "bigint")),
				contacts(col(1, "id", "bigint")),
			},
			want: [][]string{nil, nil},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertDiffs(t, mustSnapshots(t, tt.schemas).Diffs(tt.format), tt.want)
		})
	}
}

// assertDiffs は、版ごとの変更が want と同じかを確かめる。版は 1.0.1・1.0.2… の順。
// 最初の版を空のスキーマと比べたもの（テーブルの追加など）は、want[0] が nil なら確かめない。
func assertDiffs(t *testing.T, diffs []domain.SchemaDiff, want [][]string) {
	t.Helper()

	if len(diffs) != len(want) {
		t.Fatalf("diffs = %d, want %d", len(diffs), len(want))
	}

	for i, d := range diffs {
		if i == 0 && want[0] == nil {
			continue
		}

		got := names(d.Changes(), changeString)
		if v := fmt.Sprintf("1.0.%d", i+1); d.Version().String() != v || !slices.Equal(got, want[i]) {
			t.Errorf("version %s changes =\n%v\nwant %s\n%v", d.Version(), got, v, want[i])
		}
	}
}

// changeString は、変更 1 つを「<種類> <テーブル>.<名前> <前> -> <後>」の形にする。テーブルか名前が無ければ、その分を省く。
func changeString(c domain.Change) string {
	target := c.Name()
	if c.Table() != (domain.TableName{}) {
		target = strings.TrimSuffix(c.Table().String()+"."+c.Name(), ".")
	}

	s := fmt.Sprintf("%s %s", c.Kind(), target)
	if c.Before() != "" || c.After() != "" {
		s += fmt.Sprintf(" %q -> %q", c.Before(), c.After())
	}

	return s
}

func col(number int, name, typ string) domain.ColumnParams {
	return domain.ColumnParams{Number: number, Name: name, Type: typ}
}

func diffTable(name string, columns ...domain.ColumnParams) domain.TableParams {
	return domain.TableParams{Namespace: "public", Name: name, Kind: domain.TableKindTable, Columns: columns}
}

func view(name, definition string, columns ...domain.ColumnParams) domain.TableParams {
	return domain.TableParams{
		Namespace: "public", Name: name, Kind: domain.TableKindView, Definition: definition, Columns: columns,
	}
}

func pk(name, column string) domain.ConstraintParams {
	return domain.ConstraintParams{
		Name: name, Kind: domain.ConstraintKindPrimaryKey, Columns: []string{column},
		Definition: "PRIMARY KEY (" + column + ")",
	}
}

// keyed は、テーブル t（a, b）に、CHECK の ck_a、ref（public.p1 か public.p2）の id を指す外部キー fk_p、
// 索引 ix_t を持たせたスキーマを返す。
func keyed(check, ref, index string) domain.SchemaParams {
	p1 := diffTable("p1", col(1, "id", "integer"))
	p1.Constraints = []domain.ConstraintParams{pk("p1_pkey", "id")}
	p2 := diffTable("p2", col(1, "id", "integer"))
	p2.Constraints = []domain.ConstraintParams{pk("p2_pkey", "id")}

	t := diffTable("t", col(1, "a", "integer"), col(2, "b", "integer"))
	t.Constraints = []domain.ConstraintParams{
		{Name: "ck_a", Kind: domain.ConstraintKindCheck, Columns: []string{"a"}, Definition: check},
		{
			Name: "fk_p", Kind: domain.ConstraintKindForeignKey, Columns: []string{"a"},
			ReferencedNamespace: "public", ReferencedTable: strings.TrimPrefix(ref, "public."),
			ReferencedColumns: []string{"id"}, Definition: "FOREIGN KEY (a) REFERENCES " + ref + "(id)",
		},
	}
	t.Indexes = []domain.IndexParams{{Name: "ix_t", Keys: []domain.IndexKeyParams{{Column: "a"}}, Definition: index}}

	return domain.SchemaParams{Tables: []domain.TableParams{p1, p2, t}}
}

// renamedKeys は、テーブル t の列 1〜3 を columns の名前に、p の列 1 を ref の名前にし、t に CHECK の ck、
// p を指す外部キー fk、索引 ix_t を持たせたスキーマを返す。列の番号は変えないので、名前の変更を確かめられる。
func renamedKeys(columns [3]string, ref, check, foreignKey, index string) domain.SchemaParams {
	p := diffTable("p", col(1, ref, "integer"))
	p.Constraints = []domain.ConstraintParams{pk("p_pkey", ref)}

	t := diffTable("t", col(1, columns[0], "integer"), col(2, columns[1], "integer"), col(3, columns[2], "text"))
	t.Constraints = []domain.ConstraintParams{
		{Name: "ck", Kind: domain.ConstraintKindCheck, Columns: []string{columns[0], columns[2]}, Definition: check},
		{
			Name: "fk", Kind: domain.ConstraintKindForeignKey, Columns: []string{columns[0]},
			ReferencedNamespace: "public", ReferencedTable: "p", ReferencedColumns: []string{ref},
			Definition: foreignKey,
		},
	}
	t.Indexes = []domain.IndexParams{{
		Name: "ix_t", Keys: []domain.IndexKeyParams{{Expression: "lower(x)"}, {Column: columns[1]}}, Definition: index,
	}}

	return domain.SchemaParams{Tables: []domain.TableParams{p, t}}
}

// v1_0_21 は、examples の V1_0_22 の前の版のうち、V1_0_22 で変わるところ。
func v1_0_21() domain.SchemaParams {
	customers := diffTable("customers", col(1, "id", "bigint"), col(2, "name", "text"))
	customers.Constraints = []domain.ConstraintParams{pk("customers_pkey", "id")}

	orders := diffTable("orders", col(1, "id", "bigint"), col(4, "amount", "integer"))
	orders.Columns[1].NotNull = true
	orders.Constraints = []domain.ConstraintParams{pk("orders_pkey", "id")}

	legacy := diffTable(
		"legacy_bills",
		col(1, "id", "bigint"),
		col(2, "customer_id", "bigint"),
		col(3, "amount", "integer"),
	)
	legacy.Constraints = []domain.ConstraintParams{{
		Name: "fk_legacy_bills_customer_id", Kind: domain.ConstraintKindForeignKey, Columns: []string{"customer_id"},
		ReferencedNamespace: "public", ReferencedTable: "customers", ReferencedColumns: []string{"id"},
		Definition: "FOREIGN KEY (customer_id) REFERENCES customers(id)",
	}}

	return domain.SchemaParams{
		Tables:    []domain.TableParams{customers, orders, legacy},
		Functions: []domain.FunctionParams{{Namespace: "public", Name: "set_updated_at", Definition: "BEGIN END"}},
	}
}

// v1_0_22 は、examples の V1_0_22 を流した後。invoices を足し、orders.amount の型を変え、
// orders.invoiced_at と索引を足し、legacy_bills を消す。
func v1_0_22() domain.SchemaParams {
	p := v1_0_21()

	invoices := diffTable(
		"invoices",
		col(1, "id", "bigint"),
		col(2, "invoice_no", "text"),
		col(3, "customer_id", "bigint"),
	)
	invoices.Constraints = []domain.ConstraintParams{pk("pk_invoices", "id")}

	orders := diffTable(
		"orders",
		col(1, "id", "bigint"),
		col(4, "amount", "bigint"),
		col(9, "invoiced_at", "timestamp with time zone"),
	)
	orders.Columns[1].NotNull = true
	orders.Constraints = []domain.ConstraintParams{pk("orders_pkey", "id")}
	orders.Indexes = []domain.IndexParams{{
		Name: "ix_orders_invoiced_at", Keys: []domain.IndexKeyParams{{Column: "invoiced_at"}},
		Definition: "CREATE INDEX ix_orders_invoiced_at ON public.orders USING btree (invoiced_at)",
	}}

	p.Tables = []domain.TableParams{p.Tables[0], invoices, orders}

	return p
}

// mustSnapshots は、schemas を版 1.0.1・1.0.2… のスナップショットにする。
func mustSnapshots(t *testing.T, schemas []domain.SchemaParams) domain.Snapshots {
	t.Helper()

	items := make([]domain.Snapshot, 0, len(schemas))
	for i, p := range schemas {
		items = append(items, mustSnapshot(t, fmt.Sprintf("1.0.%d", i+1), p))
	}

	snapshots, err := domain.NewSnapshots(items)
	if err != nil {
		t.Fatalf("NewSnapshots: %v", err)
	}

	return snapshots
}

func mustSnapshot(t *testing.T, version string, p domain.SchemaParams) domain.Snapshot {
	t.Helper()

	schema, err := domain.NewSchema(p)
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	s, err := domain.NewSnapshot(mustVersion(t, version), schema)
	if err != nil {
		t.Fatalf("NewSnapshot: %v", err)
	}

	return s
}
