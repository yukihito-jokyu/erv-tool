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
			name:   "パーティション：受け継いだ列・索引の変更は親にだけ出し、ATTACH・DETACH を出す",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				partitions(false, "at", "msg"),
				partitions(true, "at", "message", "level"),
				partitions(true, "happened_at", "message", "level"),
				func() domain.SchemaParams {
					p := partitions(true, "happened_at", "message", "level")
					p.Tables[1] = detached(p.Tables[1])

					return p
				}(),
			},
			want: [][]string{nil, {
				`column_renamed public.logs.message "msg" -> "message"`,
				`column_added public.logs.level`,
				`index_added public.logs.ix_logs_id`,
				`partition_attached public.logs_2026 "" -> "public.logs"`,
			}, {
				`column_renamed public.logs.happened_at "at" -> "happened_at"`,
			}, {
				`partition_detached public.logs_2025 "public.logs" -> ""`,
			}},
		},
		{
			name:   "継承：受け継いだ列の変更は親にだけ出し、NO INHERIT・INHERIT を出す",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				schema := func(note string, inherits bool) domain.SchemaParams {
					base := diffTable("base_t", col(1, "id", "integer"), col(2, note, "text"))
					child := diffTable(
						"child_t",
						col(1, "id", "integer"),
						col(2, note, "text"),
						col(3, "extra", "integer"),
					)

					if inherits {
						child.Parents = []domain.TableNameParams{{Namespace: "public", Name: "base_t"}}
						child.ParentKind = domain.ParentKindInheritance
						child.Columns[0].Inherited = true
						child.Columns[1].Inherited = true
					}

					return domain.SchemaParams{Tables: []domain.TableParams{base, child}}
				}

				return []domain.SchemaParams{
					schema("note", true), schema("memo", true), schema("memo", false), schema("memo", true),
				}
			}(),
			want: [][]string{nil, {
				`column_renamed public.base_t.memo "note" -> "memo"`,
			}, {
				`inheritance_dropped public.child_t "public.base_t" -> ""`,
			}, {
				`inheritance_added public.child_t "" -> "public.base_t"`,
			}},
		},
		{
			name:   "親の名前は、「.」か引用符の字を含む部分だけを囲み、「.」のある別の親と混ざらない",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				schema := func(kind domain.ParentKind, namespace, name string) domain.SchemaParams {
					child := diffTable("child", col(1, "id", "integer"))
					child.Parents, child.ParentKind = []domain.TableNameParams{{Namespace: namespace, Name: name}}, kind

					return domain.SchemaParams{Tables: []domain.TableParams{
						diffTable("audit.parent", col(1, "id", "integer")),
						{
							Namespace: "public.audit", Name: "parent", Kind: domain.TableKindTable,
							Columns: []domain.ColumnParams{col(1, "id", "integer")},
						},
						child,
					}}
				}

				return []domain.SchemaParams{
					schema(domain.ParentKindInheritance, "public", "audit.parent"),
					schema(domain.ParentKindInheritance, "public.audit", "parent"),
					schema(domain.ParentKindPartition, "public.audit", "parent"),
				}
			}(),
			want: [][]string{nil, {
				`inheritance_dropped public.child "public.\"audit.parent\"" -> ""`,
				`inheritance_added public.child "" -> "\"public.audit\".parent"`,
			}, {
				`inheritance_dropped public.child "\"public.audit\".parent" -> ""`,
				`partition_attached public.child "" -> "\"public.audit\".parent"`,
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
			name:   "拡張のスキーマの変更（SET SCHEMA）と、版とスキーマを両方変えたもの",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				{Extensions: []domain.ExtensionParams{
					{Name: "citext", Version: "1.6", Namespace: "public"},
					{Name: "pgcrypto", Version: "1.3", Namespace: "public"},
				}},
				{Extensions: []domain.ExtensionParams{
					{Name: "citext", Version: "1.6", Namespace: "ext"},
					{Name: "pgcrypto", Version: "1.4", Namespace: "ext"},
				}},
			},
			want: [][]string{nil, {
				`extension_schema_changed citext "public" -> "ext"`,
				`extension_changed pgcrypto "1.3" -> "1.4"`,
				`extension_schema_changed pgcrypto "public" -> "ext"`,
			}},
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
			name:   "列挙型：追加・削除と、値の追加（途中に入れたもの）・名前の変更。値は引用符で囲んで並べる",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				schema := func(enums ...domain.EnumParams) domain.SchemaParams {
					return domain.SchemaParams{Enums: enums}
				}
				mood := func(values ...string) domain.EnumParams {
					return domain.EnumParams{Namespace: "public", Name: "mood", Values: values}
				}
				old := domain.EnumParams{Namespace: "app", Name: "old", Values: []string{"x"}}
				empty := domain.EnumParams{Namespace: "public", Name: "empty"}

				return []domain.SchemaParams{
					schema(old, mood("sad", "ok")),
					schema(mood("sad", "ok"), empty),
					schema(mood("sad", "a, b", "ok", "it's"), empty),
					schema(mood("sad", "a, b", "fine", "it's"), empty),
				}
			}(),
			want: [][]string{nil, {
				`enum_dropped app.old`,
				`enum_added public.empty`,
			}, {
				`enum_values_changed public.mood "'sad', 'ok'" -> "'sad', 'a, b', 'ok', 'it''s'"`,
			}, {
				`enum_values_changed public.mood "'sad', 'a, b', 'ok', 'it''s'" -> "'sad', 'a, b', 'fine', 'it''s'"`,
			}},
		},
		{
			name:   "シーケンス：追加・削除と定義の変更",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				{Sequences: []domain.SequenceParams{
					{Namespace: "public", Name: "s_old", Definition: "AS bigint START WITH 1 INCREMENT BY 1"},
					{Namespace: "public", Name: "s_pos", Definition: "AS bigint START WITH 1 INCREMENT BY 1"},
				}},
				{Sequences: []domain.SequenceParams{
					{Namespace: "public", Name: "s_new", Definition: "AS integer START WITH 1 INCREMENT BY 1"},
					{Namespace: "public", Name: "s_pos", Definition: "AS bigint START WITH 1 INCREMENT BY 10"},
				}},
			},
			want: [][]string{nil, {
				`sequence_dropped public.s_old`,
				`sequence_added public.s_new`,
				`sequence_changed public.s_pos "AS bigint START WITH 1 INCREMENT BY 1" -> ` +
					`"AS bigint START WITH 1 INCREMENT BY 10"`,
			}},
		},
		{
			name:   "列が持つシーケンスの追加と削除は、同じ版で持つ列かテーブルを足す・消すときだけ、その変更に含める",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				withTable := func(q domain.SequenceParams) domain.SchemaParams {
					return domain.SchemaParams{
						Tables:    []domain.TableParams{diffTable("t", col(1, "id", "integer"))},
						Sequences: []domain.SequenceParams{q},
					}
				}

				return []domain.SchemaParams{
					{},
					withTable(ownedSeq("t_id_seq", "INCREMENT BY 1", "t", "id")),
					withTable(ownedSeq("t_id_seq", "INCREMENT BY 5", "t", "id")),
					{},
				}
			}(),
			want: [][]string{nil, {
				`table_added public.t`,
			}, {
				`sequence_changed public.t_id_seq "INCREMENT BY 1" -> "INCREMENT BY 5"`,
			}, {
				`table_dropped public.t`,
			}},
		},
		{
			name:   "元からある列のシーケンスの追加・削除と、持ち主の付け替え・NONE・持ち主になること",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				schema := func(
					table string, columns []domain.ColumnParams, qs ...domain.SequenceParams,
				) domain.SchemaParams {
					// テーブルの名前を変えても、内部の番号は変わらない。
					t := diffTable(table, columns...)
					t.ID = 1

					return withOwnerIDs(domain.SchemaParams{Tables: []domain.TableParams{t}, Sequences: qs})
				}
				ux := []domain.ColumnParams{col(1, "id", "integer"), col(2, "x", "integer")}
				uxn := append(slices.Clone(ux), col(3, "n", "integer"))
				uy := []domain.ColumnParams{col(1, "id", "integer"), col(2, "y", "integer")}
				lone := domain.SequenceParams{Namespace: "public", Name: "q", Definition: "AS bigint"}

				return []domain.SchemaParams{
					schema("u", ux),
					schema("u", ux, ownedSeq("u_id_seq", "AS integer", "u", "id")),
					schema("u", ux),
					schema("u", ux, ownedSeq("q", "AS bigint", "u", "x")),
					schema("u", ux, ownedSeq("q", "AS bigint", "u", "id")),
					schema("u", ux, lone),
					schema("u", ux, ownedSeq("q", "AS bigint", "u", "x")),
					schema("u", ux, ownedSeq("q2", "AS bigint", "u", "x")),
					schema(
						"u",
						uxn,
						ownedSeq("q2", "AS bigint", "u", "x"),
						ownedSeq("u_n_seq", "AS integer", "u", "n"),
					),
					schema("u", ux, ownedSeq("q2", "AS bigint", "u", "x")),
					schema("u", uy, ownedSeq("q2", "AS bigint", "u", "y")),
					schema("w", uy, ownedSeq("q2", "AS bigint", "w", "y")),
					{},
				}
			}(),
			want: [][]string{nil, {
				`sequence_added public.u_id_seq`,
			}, {
				`sequence_dropped public.u_id_seq`,
			}, {
				`sequence_added public.q`,
			}, {
				`sequence_owner_changed public.q "public.u.x" -> "public.u.id"`,
			}, {
				`sequence_owner_changed public.q "public.u.id" -> ""`,
			}, {
				`sequence_owner_changed public.q "" -> "public.u.x"`,
			}, {
				`sequence_dropped public.q`,
				`sequence_added public.q2`,
			}, {
				`column_added public.u.n`,
			}, {
				`column_dropped public.u.n`,
			}, {
				`column_renamed public.u.y "x" -> "y"`,
			}, {
				`table_dropped public.u`,
				`table_added public.w`,
			}, {
				`table_dropped public.w`,
			}},
		},
		{
			name:   "トリガーの状態の変更。定義も変われば 2 つ、状態の違うトリガーの追加は追加だけ",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				schema := func(triggers ...domain.TriggerParams) domain.SchemaParams {
					c := diffTable("contacts", col(1, "id", "bigint"))
					c.Triggers = triggers

					return domain.SchemaParams{Tables: []domain.TableParams{c}}
				}
				tg := func(name, definition string, state domain.TriggerState) domain.TriggerParams {
					return domain.TriggerParams{Name: name, Definition: definition, State: state}
				}

				return []domain.SchemaParams{
					schema(tg("tg_a", "BEFORE UPDATE", domain.TriggerStateEnabled)),
					schema(tg("tg_a", "BEFORE UPDATE", domain.TriggerStateDisabled),
						tg("tg_b", "AFTER INSERT", domain.TriggerStateDisabled)),
					schema(tg("tg_a", "AFTER UPDATE", domain.TriggerStateReplica),
						tg("tg_b", "AFTER INSERT", domain.TriggerStateAlways)),
					schema(tg("tg_a", "AFTER UPDATE", domain.TriggerStateEnabled),
						tg("tg_b", "AFTER INSERT", domain.TriggerStateAlways)),
				}
			}(),
			want: [][]string{nil, {
				`trigger_state_changed public.contacts.tg_a "ENABLE" -> "DISABLE"`,
				`trigger_added public.contacts.tg_b`,
			}, {
				`trigger_changed public.contacts.tg_a "BEFORE UPDATE" -> "AFTER UPDATE"`,
				`trigger_state_changed public.contacts.tg_a "DISABLE" -> "ENABLE REPLICA"`,
				`trigger_state_changed public.contacts.tg_b "DISABLE" -> "ENABLE ALWAYS"`,
			}, {
				`trigger_state_changed public.contacts.tg_a "ENABLE REPLICA" -> "ENABLE"`,
			}},
		},
		{
			name:   "テーブルの UNLOGGED と LOGGED の変更。作った版と消した版では出さない",
			format: domain.MigrationFormatFlyway,
			schemas: func() []domain.SchemaParams {
				table := func(name string, unlogged bool, columns ...domain.ColumnParams) domain.TableParams {
					t := diffTable(name, columns...)
					t.Unlogged = unlogged

					return t
				}
				id, n := col(1, "id", "bigint"), col(2, "n", "integer")

				return []domain.SchemaParams{
					{Tables: []domain.TableParams{table("t", false, id)}},
					{Tables: []domain.TableParams{table("t", true, id)}},
					{Tables: []domain.TableParams{table("t", false, id, n)}},
					{Tables: []domain.TableParams{table("t", false, id, n), table("u", true, id)}},
					{Tables: []domain.TableParams{table("t", false, id, n)}},
				}
			}(),
			want: [][]string{nil, {
				`table_persistence_changed public.t "LOGGED" -> "UNLOGGED"`,
			}, {
				`table_persistence_changed public.t "UNLOGGED" -> "LOGGED"`,
				`column_added public.t.n`,
			}, {
				`table_added public.u`,
			}, {
				`table_dropped public.u`,
			}},
		},
		{
			name:   "列挙型・シーケンス・関数の名前は、「.」か引用符の字を含む部分だけを囲み、「.」のある別のものと混ざらない",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				{},
				{
					Enums: []domain.EnumParams{
						{Namespace: "public", Name: "a.e", Values: []string{"x"}},
						{Namespace: "public.a", Name: "e", Values: []string{"x"}},
						{Namespace: "public", Name: "Mood", Values: []string{"x"}},
						{Namespace: "public", Name: `a"e`, Values: []string{"x"}},
					},
					Sequences: []domain.SequenceParams{
						{Namespace: "public", Name: "a.s", Definition: "AS bigint"},
						{Namespace: "public.a", Name: "s", Definition: "AS bigint"},
					},
					Functions: []domain.FunctionParams{
						{Namespace: "public", Name: "a.f", Definition: "RETURN 1"},
						{Namespace: "public.a", Name: "f", Definition: "RETURN 1"},
						{Namespace: "public", Name: "select", Definition: "RETURN 1"},
					},
				},
			},
			want: [][]string{nil, {
				`enum_added public.Mood`,
				`enum_added public."a""e"`,
				`enum_added public."a.e"`,
				`enum_added "public.a".e`,
				`sequence_added public."a.s"`,
				`sequence_added "public.a".s`,
				`function_added public."a.f"()`,
				`function_added public.select()`,
				`function_added "public.a".f()`,
			}},
		},
		{
			name:   "変更は、テーブル・列挙型・シーケンス・関数・拡張の順",
			format: domain.MigrationFormatFlyway,
			schemas: []domain.SchemaParams{
				{},
				{
					Tables:     []domain.TableParams{diffTable("t", col(1, "id", "bigint"))},
					Enums:      []domain.EnumParams{{Namespace: "public", Name: "e", Values: []string{"a"}}},
					Sequences:  []domain.SequenceParams{{Namespace: "public", Name: "s", Definition: "AS bigint"}},
					Functions:  []domain.FunctionParams{{Namespace: "public", Name: "f", Definition: "RETURN 1"}},
					Extensions: []domain.ExtensionParams{{Name: "citext", Version: "1.6", Namespace: "public"}},
				},
			},
			want: [][]string{nil, {
				`table_added public.t`,
				`enum_added public.e`,
				`sequence_added public.s`,
				`function_added public.f()`,
				`extension_added citext`,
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

			assertDiffs(t, mustSnapshots(t, tt.schemas).Diffs(tt.format, domain.DialectPostgres), tt.want)
		})
	}
}

func TestSnapshotsDiffsRenamesInDefinitions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		schemas []domain.SchemaParams
		want    []string
	}{
		{
			name: "括弧の無い部分索引の条件の列にも、名前の変更を当てる",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "active"}, "CHECK (active)",
					"CREATE INDEX ix ON public.t USING btree (id) WHERE active"),
				defs(1, []string{"id", "is_active"}, "CHECK (is_active)",
					"CREATE INDEX ix ON public.t USING btree (id) WHERE is_active"),
			},
			want: []string{`column_renamed public.t.is_active "active" -> "is_active"`},
		},
		{
			name: "型の名前（:: の後ろ）には、同じ名前の列の名前の変更を当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "text"}, "CHECK (text::text <> ''::text)",
					"CREATE INDEX ix ON public.t USING btree (lower((text)::text))"),
				defs(1, []string{"id", "body"}, "CHECK (body::text <> ''::text)",
					"CREATE INDEX ix ON public.t USING btree (lower((body)::text))"),
			},
			want: []string{`column_renamed public.t.body "text" -> "body"`},
		},
		{
			name: "何語かの型の名前と、型の後ろの括弧の続きにも当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "zone"},
					"CHECK (zone::character varying(10)::text <> ''::text)",
					"CREATE INDEX ix ON public.t USING btree (id) WHERE "+
						"(zone > '2020-01-01 00:00:00'::timestamp(3) without time zone)"),
				defs(1, []string{"id", "tz"},
					"CHECK (tz::character varying(10)::text <> ''::text)",
					"CREATE INDEX ix ON public.t USING btree (id) WHERE "+
						"(tz > '2020-01-01 00:00:00'::timestamp(3) without time zone)"),
			},
			want: []string{`column_renamed public.t.tz "zone" -> "tz"`},
		},
		{
			name: "関数の名前（後ろが括弧）には、同じ名前の列の名前の変更を当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "lower", "v"}, "",
					"CREATE INDEX ix ON public.t USING btree (lower(v))"),
				defs(1, []string{"id", "upper", "v"}, "",
					"CREATE INDEX ix ON public.t USING btree (lower(v))"),
			},
			want: []string{`column_renamed public.t.upper "lower" -> "upper"`},
		},
		{
			name: "列の名前の変更と同じ名前に関数を変えて作り直した索引は、変更",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "lower", "v"}, "",
					"CREATE INDEX ix ON public.t USING btree (lower(v))"),
				defs(1, []string{"id", "upper", "v"}, "",
					"CREATE INDEX ix ON public.t USING btree (upper(v))"),
			},
			want: []string{
				`column_renamed public.t.upper "lower" -> "upper"`,
				`index_changed public.t.ix "CREATE INDEX ix ON public.t USING btree (lower(v))" -> ` +
					`"CREATE INDEX ix ON public.t USING btree (upper(v))"`,
			},
		},
		{
			name: "引用符付きの関数の名前（後ろが括弧）にも、同じ名前の列の名前の変更を当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "left", "v"}, `CHECK (("left"(v, 1) <> ''::text))`,
					`CREATE INDEX ix ON public.t USING btree ("left"(v, 2))`),
				defs(1, []string{"id", "l", "v"}, `CHECK (("left"(v, 1) <> ''::text))`,
					`CREATE INDEX ix ON public.t USING btree ("left"(v, 2))`),
			},
			want: []string{`column_renamed public.t.l "left" -> "l"`},
		},
		{
			name: "列の名前の変更と同じ名前に引用符付きの関数を変えて作り直した索引は、変更",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "left", "v"}, "",
					`CREATE INDEX ix ON public.t USING btree ("left"(v, 2))`),
				defs(1, []string{"id", "right", "v"}, "",
					`CREATE INDEX ix ON public.t USING btree ("right"(v, 2))`),
			},
			want: []string{
				`column_renamed public.t.right "left" -> "right"`,
				`index_changed public.t.ix "CREATE INDEX ix ON public.t USING btree (\"left\"(v, 2))" -> ` +
					`"CREATE INDEX ix ON public.t USING btree (\"right\"(v, 2))"`,
			},
		},
		{
			name: "XMLELEMENT・XMLPI の NAME の後ろの要素の名前には、同じ名前の列の名前の変更を当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "v"},
					"CHECK (((XMLELEMENT(NAME v, v) IS NOT NULL) AND (XMLPI(NAME v) IS NOT NULL)))", ""),
				defs(1, []string{"id", "w"},
					"CHECK (((XMLELEMENT(NAME v, w) IS NOT NULL) AND (XMLPI(NAME v) IS NOT NULL)))", ""),
			},
			want: []string{`column_renamed public.t.w "v" -> "w"`},
		},
		{
			name: "キーワード・照合順序・演算子クラスには、同じ名前の列の名前の変更を当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "DESC", "C", "text_pattern_ops"}, "",
					`CREATE INDEX ix ON public.t USING btree ("DESC" DESC, "C" COLLATE "C" text_pattern_ops)`),
				defs(1, []string{"id", "d", "c", "ops"}, "",
					`CREATE INDEX ix ON public.t USING btree (d DESC, c COLLATE "C" text_pattern_ops)`),
			},
			want: []string{
				`column_renamed public.t.d "DESC" -> "d"`,
				`column_renamed public.t.c "C" -> "c"`,
				`column_renamed public.t.ops "text_pattern_ops" -> "ops"`,
			},
		},
		{
			name: "消して作り直した表（ID が変わる）の列は、位置でなく名前で合わせ、名前の変更を定義に当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "name"}, "PRIMARY KEY (id)", ""),
				defs(2, []string{"name"}, "PRIMARY KEY (name)", ""),
			},
			want: []string{
				`column_dropped public.t.id`,
				`constraint_changed public.t.ck "PRIMARY KEY (id)" -> "PRIMARY KEY (name)"`,
			},
		},
		{
			name: "名前を変えた列から同じ名前の新しい列に付け替えた索引は、前に名前の変更を当てて違いを見せる",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "a"}, "",
					"CREATE UNIQUE INDEX ix ON public.t USING btree (a, id)"),
				defs(1, []string{"id", "a_old", "a"}, "",
					"CREATE UNIQUE INDEX ix ON public.t USING btree (a, id)"),
			},
			want: []string{
				`column_renamed public.t.a_old "a" -> "a_old"`,
				`column_added public.t.a`,
				`index_changed public.t.ix "CREATE UNIQUE INDEX ix ON public.t USING btree (a_old, id)" -> ` +
					`"CREATE UNIQUE INDEX ix ON public.t USING btree (a, id)"`,
			},
		},
		{
			name: "前の定義に当てた名前は、要れば引用符で囲む",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "a"}, "CHECK (a > 0)", ""),
				defs(1, []string{"id", "Old A", "a"}, "CHECK (a > 0)", ""),
			},
			want: []string{
				`column_renamed public.t.Old A "a" -> "Old A"`,
				`column_added public.t.a`,
				`constraint_changed public.t.ck "CHECK (\"Old A\" > 0)" -> "CHECK (a > 0)"`,
			},
		},
		{
			name: "前の定義に当てた名前は、キーワード（PostgreSQL が引用符で囲むもの）なら引用符で囲む",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "a", "b"}, "",
					"CREATE UNIQUE INDEX ix ON public.t USING btree (a, b)"),
				defs(1, []string{"id", "order", "int", "a", "b"}, "",
					"CREATE UNIQUE INDEX ix ON public.t USING btree (a, b)"),
			},
			want: []string{
				`column_renamed public.t.order "a" -> "order"`,
				`column_renamed public.t.int "b" -> "int"`,
				`column_added public.t.a`,
				`column_added public.t.b`,
				`index_changed public.t.ix "CREATE UNIQUE INDEX ix ON public.t USING btree (\"order\", \"int\")" -> ` +
					`"CREATE UNIQUE INDEX ix ON public.t USING btree (a, b)"`,
			},
		},
		{
			name: "OPERATOR(…) の後ろの列にも、名前の変更を当てる",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "e", "b"}, "CHECK ((e OPERATOR(public.<>) b))",
					"CREATE INDEX ix ON public.t USING btree (id) WHERE (e OPERATOR(public.=) b)"),
				defs(1, []string{"id", "e", "b2"}, "CHECK ((e OPERATOR(public.<>) b2))",
					"CREATE INDEX ix ON public.t USING btree (id) WHERE (e OPERATOR(public.=) b2)"),
			},
			want: []string{`column_renamed public.t.b2 "b" -> "b2"`},
		},
		{
			name: "引用符の無い true・false（リテラル）には、同じ名前の列の名前の変更を当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "flag", "true", "false"}, `CHECK (((flag = true) AND ("false" = false)))`,
					"CREATE INDEX ix ON public.t USING btree (id) WHERE (flag = true)"),
				defs(1, []string{"id", "flag", "yes", "no"}, "CHECK (((flag = true) AND (no = false)))",
					"CREATE INDEX ix ON public.t USING btree (id) WHERE (flag = true)"),
			},
			want: []string{
				`column_renamed public.t.yes "true" -> "yes"`,
				`column_renamed public.t.no "false" -> "no"`,
			},
		},
		{
			name: "AS・RETURNING の後ろの型と、名前付きの引数（=> の前）には、同じ名前の列の名前の変更を当てない",
			schemas: []domain.SchemaParams{
				defs(1, []string{"id", "text", "days"}, "CHECK ((XMLSERIALIZE(CONTENT x AS text NO INDENT) <> text))",
					`CREATE INDEX ix ON public.t USING btree (JSON_VALUE(j, '$."a"' RETURNING text), `+
						"make_interval(days => days))"),
				defs(1, []string{"id", "body", "d"}, "CHECK ((XMLSERIALIZE(CONTENT x AS text NO INDENT) <> body))",
					`CREATE INDEX ix ON public.t USING btree (JSON_VALUE(j, '$."a"' RETURNING text), `+
						"make_interval(days => d))"),
			},
			want: []string{
				`column_renamed public.t.body "text" -> "body"`,
				`column_renamed public.t.d "days" -> "d"`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			diffs := mustSnapshots(t, tt.schemas).Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)
			assertDiffs(t, diffs, [][]string{nil, tt.want})
		})
	}
}

func TestSnapshotsDiffsInheritedColumns(t *testing.T) {
	t.Parallel()

	id := col(1, "id", "integer")
	v := col(2, "v", "text")
	w := col(2, "w", "text")
	notNull := v
	notNull.NotNull, notNull.Default, notNull.Comment = true, "'x'::text", "子だけ"

	tests := []struct {
		name    string
		schemas []domain.SchemaParams
		want    []string
	}{
		{
			name: "子だけで、受け継いだ列の NOT NULL・既定値・コメントを変えたもの",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindPartition, v, inherited(v)),
				family(domain.ParentKindPartition, v, inherited(notNull)),
			},
			want: []string{
				`column_not_null_changed public.p_1.v "NULL" -> "NOT NULL"`,
				`column_default_changed public.p_1.v "" -> "'x'::text"`,
				`column_comment_changed public.p_1.v "" -> "子だけ"`,
			},
		},
		{
			name: "親で変えて子に伝わったものは、親にだけ出す",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindPartition, v, inherited(v)),
				family(domain.ParentKindPartition, notNull, inherited(notNull)),
			},
			want: []string{
				`column_not_null_changed public.p.v "NULL" -> "NOT NULL"`,
				`column_default_changed public.p.v "" -> "'x'::text"`,
				`column_comment_changed public.p.v "" -> "子だけ"`,
			},
		},
		{
			name: "DETACH と同じ版で、子の列の名前を変えたもの",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindPartition, v, inherited(v)),
				family("", v, col(2, "w", "text")),
			},
			want: []string{
				`partition_detached public.p_1 "public.p" -> ""`,
				`column_renamed public.p_1.w "v" -> "w"`,
			},
		},
		{
			name: "NO INHERIT と同じ版で、子の列を消したもの",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindInheritance, v, inherited(v)),
				family("", v),
			},
			want: []string{
				`inheritance_dropped public.p_1 "public.p" -> ""`,
				`column_dropped public.p_1.v`,
			},
		},
		{
			name: "ATTACH と同じ版で、子の列の名前を変えたもの",
			schemas: []domain.SchemaParams{
				family("", v, col(2, "x", "text")),
				family(domain.ParentKindPartition, v, inherited(v)),
			},
			want: []string{
				`partition_attached public.p_1 "" -> "public.p"`,
				`column_renamed public.p_1.v "x" -> "v"`,
			},
		},
		{
			name: "子が自分でも定義した列（受け継いだ印が無い）でも、親から伝わった変更は親にだけ出す",
			schemas: []domain.SchemaParams{
				family(domain.ParentKindInheritance, v, v),
				family(domain.ParentKindInheritance, col(2, "w", "bigint"), col(2, "w", "bigint")),
			},
			want: []string{
				`column_renamed public.p.w "v" -> "w"`,
				`column_type_changed public.p.w "text" -> "bigint"`,
			},
		},
		{
			name: "親の親から 2 段伝わった変更も、一番上の親にだけ出す",
			schemas: []domain.SchemaParams{
				withGrandchild(family(domain.ParentKindPartition, v, inherited(v)), inherited(v)),
				withGrandchild(
					family(domain.ParentKindPartition, col(2, "w", "text"), inherited(col(2, "w", "text"))),
					inherited(col(2, "w", "text")),
				),
			},
			want: []string{`column_renamed public.p.w "v" -> "w"`},
		},
		{
			name: "同じ版で親の名前を変えても、親から伝わった変更は子に出さない",
			schemas: []domain.SchemaParams{
				withIDs(family(domain.ParentKindPartition, v, inherited(v)), 1, "p"),
				withIDs(family(domain.ParentKindPartition, w, inherited(w)), 1, "q"),
			},
			want: []string{
				`table_dropped public.p`,
				`partition_detached public.p_1 "public.p" -> ""`,
				`partition_attached public.p_1 "" -> "public.q"`,
				`table_added public.q`,
			},
		},
		{
			name: "同じ版で中段の名前を変えても、親の親から伝わった変更は一番上の親にだけ出す",
			schemas: []domain.SchemaParams{
				withIDs(withGrandchild(family(domain.ParentKindPartition, v, inherited(v)), inherited(v)), 1, "p"),
				renamedChild(withIDs(
					withGrandchild(family(domain.ParentKindPartition, w, inherited(w)), inherited(w)), 1, "p",
				), "p_2"),
			},
			want: []string{
				`column_renamed public.p.w "v" -> "w"`,
				`table_dropped public.p_1`,
				`partition_detached public.p_1_a "public.p_1" -> ""`,
				`partition_attached public.p_1_a "" -> "public.p_2"`,
				`table_added public.p_2`,
			},
		},
		{
			name: "親の名前を入れ替えた版の、親から伝わった変更は子に出さない（ID で合わせた親で引く）",
			schemas: []domain.SchemaParams{
				{Tables: []domain.TableParams{
					member(1, "ev", "", id, v), member(2, "ev_new", "", id, v),
					member(3, "ev_new_1", "ev_new", inherited(id), inherited(v)),
				}},
				{Tables: []domain.TableParams{
					member(2, "ev", "", id, w), member(3, "ev_new_1", "ev", inherited(id), inherited(w)),
					member(1, "ev_old", "", id, v),
				}},
			},
			want: []string{
				`column_dropped public.ev.v`,
				`column_added public.ev.w`,
				`table_dropped public.ev_new`,
				`inheritance_dropped public.ev_new_1 "public.ev_new" -> ""`,
				`inheritance_added public.ev_new_1 "" -> "public.ev"`,
				`table_added public.ev_old`,
			},
		},
		{
			name: "親の名前を玉突きで変えた版の、親から伝わった変更は子に出さない",
			schemas: []domain.SchemaParams{
				{Tables: []domain.TableParams{
					member(1, "a", "", id, v),
					member(2, "b", "", id, v),
					member(
						3,
						"ca",
						"a",
						inherited(id),
						inherited(v),
					),
					member(4, "cb", "b", inherited(id), inherited(v)),
				}},
				{Tables: []domain.TableParams{
					member(1, "b", "", id, w),
					member(2, "c", "", id, v),
					member(
						3,
						"ca",
						"b",
						inherited(id),
						inherited(w),
					),
					member(4, "cb", "c", inherited(id), inherited(v)),
				}},
			},
			want: []string{
				`table_dropped public.a`,
				`column_dropped public.b.v`,
				`column_added public.b.w`,
				`table_added public.c`,
				`inheritance_dropped public.ca "public.a" -> ""`,
				`inheritance_added public.ca "" -> "public.b"`,
				`inheritance_dropped public.cb "public.b" -> ""`,
				`inheritance_added public.cb "" -> "public.c"`,
			},
		},
		{
			name: "親の名前を変えて同じ名前の新しい表を作った版の、子だけで足した列は子に出す",
			schemas: []domain.SchemaParams{
				{Tables: []domain.TableParams{member(1, "h", "", id), member(2, "hc", "h", inherited(id))}},
				{Tables: []domain.TableParams{
					member(3, "h", "", id, col(2, "n", "integer")),
					member(2, "hc", "h_old", inherited(id), col(2, "n", "integer")), member(1, "h_old", "", id),
				}},
			},
			want: []string{
				`column_added public.h.n`,
				`table_added public.h_old`,
				`inheritance_dropped public.hc "public.h" -> ""`,
				`inheritance_added public.hc "" -> "public.h_old"`,
				`column_added public.hc.n`,
			},
		},
		{
			name: "NO INHERIT と同じ版で名前を変えた親と子に同じ列を足すと、名前を変えないときと同じく、親から伝わったものと見分けられないので子に出さない",
			schemas: []domain.SchemaParams{
				{Tables: []domain.TableParams{member(1, "np", "", id), member(2, "nc", "np", inherited(id))}},
				{Tables: []domain.TableParams{
					member(2, "nc", "", id, col(2, "n", "integer")), member(1, "np2", "", id, col(2, "n", "integer")),
				}},
			},
			want: []string{
				`inheritance_dropped public.nc "public.np" -> ""`,
				`table_dropped public.np`,
				`table_added public.np2`,
			},
		},
		{
			name: "親の名前を子の前の名前に変えた版の、その名前の表の変更は、表自身を親とみなさずに出す",
			schemas: []domain.SchemaParams{
				{
					Tables: []domain.TableParams{
						member(1, "g", "", id, v),
						member(2, "m", "g", inherited(id), inherited(v)),
					},
				},
				{Tables: []domain.TableParams{
					member(1, "m", "", id, w, col(3, "n", "integer")),
					member(2, "m2", "m", inherited(id), inherited(w), inherited(col(3, "n", "integer"))),
				}},
			},
			want: []string{
				`table_dropped public.g`,
				`inheritance_dropped public.m "public.g" -> ""`,
				`column_dropped public.m.v`,
				`column_added public.m.w`,
				`column_added public.m.n`,
				`table_added public.m2`,
			},
		},
		{
			name: "ID の無い（0 の）表は ID で合わせないので、名前を変えた親の変更は子に出る",
			schemas: []domain.SchemaParams{
				withIDs(family(domain.ParentKindPartition, v, inherited(v)), 0, "p"),
				withIDs(family(domain.ParentKindPartition, w, inherited(w)), 0, "q"),
			},
			want: []string{
				`table_dropped public.p`,
				`partition_detached public.p_1 "public.p" -> ""`,
				`partition_attached public.p_1 "" -> "public.q"`,
				`column_renamed public.p_1.w "v" -> "w"`,
				`table_added public.q`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			diffs := mustSnapshots(t, tt.schemas).Diffs(domain.MigrationFormatFlyway, domain.DialectPostgres)
			assertDiffs(t, diffs, [][]string{nil, tt.want})
		})
	}
}

func TestSnapshotsDiffsOwnedSequences(t *testing.T) {
	t.Parallel()

	tbl := func(namespace, name string, id uint32, columns ...domain.ColumnParams) domain.TableParams {
		return domain.TableParams{
			ID: id, Namespace: namespace, Name: name, Kind: domain.TableKindTable, Columns: columns,
		}
	}
	seq := func(namespace, name string, id uint32, table, column string) domain.SequenceParams {
		q := domain.SequenceParams{ID: id, Namespace: namespace, Name: name, Definition: "AS bigint"}
		if column != "" {
			q.OwnedBy = domain.SequenceOwnerParams{
				Table: domain.TableNameParams{Namespace: namespace, Name: table}, Column: column,
			}
		}

		return q
	}
	schema := func(tables []domain.TableParams, sequences ...domain.SequenceParams) domain.SchemaParams {
		return withOwnerIDs(domain.SchemaParams{Tables: tables, Sequences: sequences})
	}
	foreign := func(q domain.SequenceParams, tableID uint32, number int) domain.SequenceParams {
		q.OwnedBy.TableID, q.OwnedBy.ColumnNumber = tableID, number

		return q
	}
	defined := func(q domain.SequenceParams, definition string) domain.SequenceParams {
		q.Definition = definition

		return q
	}
	tables := func(ts ...domain.TableParams) []domain.TableParams { return ts }
	dotted := func(a, ab uint32) []domain.TableParams {
		return tables(tbl("public", "a", a, col(1, "b.c", "integer")), tbl("public", "a.b", ab, col(1, "c", "integer")))
	}
	id, x, y := col(1, "id", "integer"), col(2, "x", "integer"), col(3, "y", "integer")

	tests := []struct {
		name          string
		format        domain.MigrationFormat
		before, after domain.SchemaParams
		want          []string
	}{
		{
			name:   "持ち主をテーブルと列に分けて比べ、a.\"b.c\" から \"a.b\".c への付け替えを、混ざらない名前で出す",
			format: domain.MigrationFormatFlyway,
			before: schema(
				dotted(1, 2),
				seq("public", "q", 10, "a", "b.c"),
			),
			after: schema(
				dotted(1, 2),
				seq("public", "q", 10, "a.b", "c"),
			),
			want: []string{`sequence_owner_changed public.q "public.a.\"b.c\"" -> "public.\"a.b\".c"`},
		},
		{
			name:   "宣言型でも、持ち主をテーブルと列に分けて比べる",
			format: domain.MigrationFormatDeclarative,
			before: schema(
				dotted(1, 2),
				seq("public", "q", 10, "a", "b.c"),
			),
			after: schema(
				dotted(3, 4),
				seq("public", "q", 11, "a.b", "c"),
			),
			want: []string{`sequence_owner_changed public.q "public.a.\"b.c\"" -> "public.\"a.b\".c"`},
		},
		{
			name:   "テーブルの名前の入れ替えでは、持ち主は変わらない",
			format: domain.MigrationFormatFlyway,
			before: schema(
				tables(tbl("public", "a7", 1, id), tbl("public", "a8", 2, id)),
				seq("public", "a7_id_seq", 10, "a7", "id"), seq("public", "a8_id_seq", 11, "a8", "id"),
			),
			after: schema(
				tables(tbl("public", "a7", 2, id), tbl("public", "a8", 1, id)),
				seq("public", "a7_id_seq", 10, "a8", "id"), seq("public", "a8_id_seq", 11, "a7", "id"),
			),
		},
		{
			name:   "名前を変えたテーブルの空いた名前で作ったテーブルの serial は、テーブルの追加に含める",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "a6", 1, id)), seq("public", "a6_id_seq", 10, "a6", "id")),
			after: schema(
				tables(tbl("public", "a6", 2, id), tbl("public", "a6u", 1, id)),
				seq("public", "a6_id_seq", 10, "a6u", "id"), seq("public", "a6_id_seq1", 11, "a6", "id"),
			),
			want: []string{`table_added public.a6u`},
		},
		{
			name:   "同じ名前で作り直したテーブルは同じ表なので、serial を別の列に移すと、シーケンスの削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)), seq("public", "t_id_seq", 10, "t", "id")),
			after:  schema(tables(tbl("public", "t", 2, id, x)), seq("public", "t_x_seq", 11, "t", "x")),
			want:   []string{`sequence_dropped public.t_id_seq`, `sequence_added public.t_x_seq`},
		},
		{
			name:   "テーブルの名前の変更と同じ版の ADD IDENTITY は、シーケンスの追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id))),
			after:  schema(tables(tbl("public", "tr", 1, id)), seq("public", "tr_id_seq", 10, "tr", "id")),
			want: []string{
				`table_dropped public.t`,
				`table_added public.tr`,
				`sequence_added public.tr_id_seq`,
			},
		},
		{
			name:   "テーブルの名前の変更と同じ版の DROP IDENTITY は、シーケンスの削除",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "t_id_seq", 10, "t", "id")),
			after:  schema(tables(tbl("public", "tr", 1, id))),
			want: []string{
				`table_dropped public.t`,
				`table_added public.tr`,
				`sequence_dropped public.t_id_seq`,
			},
		},
		{
			name:   "テーブルと持つシーケンスの名前を同じ版で変えると、シーケンスの削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "t_id_seq", 10, "t", "id")),
			after:  schema(tables(tbl("public", "tr", 1, id)), seq("public", "tr_id_seq", 10, "tr", "id")),
			want: []string{
				`table_dropped public.t`,
				`table_added public.tr`,
				`sequence_dropped public.t_id_seq`,
				`sequence_added public.tr_id_seq`,
			},
		},
		{
			name:   "テーブルの SET SCHEMA で一緒に動いたシーケンスは、テーブルの削除と追加に含める",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "t_id_seq", 10, "t", "id")),
			after:  schema(tables(tbl("s2", "t", 1, id)), seq("s2", "t_id_seq", 10, "t", "id")),
			want:   []string{`table_dropped public.t`, `table_added s2.t`},
		},
		{
			name:   "テーブルの SET SCHEMA と同じ版の別の列への付け替えは、シーケンスの削除と追加と持ち主の変更",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)), seq("public", "q", 10, "t", "id")),
			after:  schema(tables(tbl("s2", "t", 1, id, x)), seq("s2", "q", 10, "t", "x")),
			want: []string{
				`table_dropped public.t`,
				`table_added s2.t`,
				`sequence_dropped public.q`,
				`sequence_added s2.q`,
				`sequence_owner_changed s2.q "public.t.id" -> "s2.t.x"`,
			},
		},
		{
			name:   "テーブルの名前の変更と同じ版の別の列への付け替えは、持ち主の変更",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t2", 1, id, x, y)), seq("public", "q", 10, "t2", "y")),
			after:  schema(tables(tbl("public", "t3", 1, id, x, y)), seq("public", "q", 10, "t3", "x")),
			want: []string{
				`table_dropped public.t2`,
				`table_added public.t3`,
				`sequence_owner_changed public.q "public.t2.y" -> "public.t3.x"`,
			},
		},
		{
			name:   "新しいテーブルへ付け替えて元のテーブルを消すと、持ち主の変更",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "c5", 1, id)), seq("public", "q", 10, "c5", "id")),
			after:  schema(tables(tbl("public", "c6", 2, id)), seq("public", "q", 10, "c6", "id")),
			want: []string{
				`table_dropped public.c5`,
				`table_added public.c6`,
				`sequence_owner_changed public.q "public.c5.id" -> "public.c6.id"`,
			},
		},
		{
			name:   "列の名前を入れ替えて別の列へ付け替えると、名前が同じでも持ち主の変更",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, col(1, "x", "integer"), col(2, "y", "integer"))),
				seq("public", "q", 10, "t", "x")),
			after: schema(tables(tbl("public", "t", 1, col(1, "y", "integer"), col(2, "x", "integer"))),
				seq("public", "q", 10, "t", "x")),
			want: []string{
				`column_renamed public.t.y "x" -> "y"`,
				`column_renamed public.t.x "y" -> "x"`,
				`sequence_owner_changed public.q "public.t.x" -> "public.t.x"`,
			},
		},
		{
			name:   "消して作り直した同じ名前のテーブルの同じ名前の列へ付け直しても、持ち主は変わらない",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "q", 10, "t", "id")),
			after:  schema(tables(tbl("public", "t", 2, id)), seq("public", "q", 10, "t", "id")),
		},
		{
			name:   "シーケンスの名前を変えて足した列に付けると、シーケンスの削除と追加と持ち主の変更",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "lone", 10, "", "")),
			after:  schema(tables(tbl("public", "t", 1, id, x)), seq("public", "t_x_seq", 10, "t", "x")),
			want: []string{
				`column_added public.t.x`,
				`sequence_dropped public.lone`,
				`sequence_added public.t_x_seq`,
				`sequence_owner_changed public.t_x_seq "" -> "public.t.x"`,
			},
		},
		{
			name:   "持つ列を外してシーケンスの名前を変え、列を消すと、シーケンスの削除と追加と持ち主の変更",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)), seq("public", "t_x_seq", 10, "t", "x")),
			after:  schema(tables(tbl("public", "t", 1, id)), seq("public", "lone", 10, "", "")),
			want: []string{
				`column_dropped public.t.x`,
				`sequence_dropped public.t_x_seq`,
				`sequence_added public.lone`,
				`sequence_owner_changed public.lone "public.t.x" -> ""`,
			},
		},
		{
			name:   "同じ名前で作り直したシーケンスは、削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "c1", 1, id), tbl("public", "c2", 2, id)),
				seq("public", "q", 10, "c2", "id")),
			after: schema(tables(tbl("public", "c1", 1, id), tbl("public", "c2", 2, id)),
				seq("public", "q", 11, "c1", "id")),
			want: []string{`sequence_dropped public.q`, `sequence_added public.q`},
		},
		{
			name:   "持つ列のテーブルを読まない（外部テーブルの）シーケンスは、追加",
			format: domain.MigrationFormatFlyway,
			before: schema(nil),
			after:  schema(nil, foreign(seq("public", "ft_id_seq", 10, "ft", "id"), 50, 1)),
			want:   []string{`sequence_added public.ft_id_seq`},
		},
		{
			name:   "外部テーブルとその列の名前を変えても、持ち主の変更にしない",
			format: domain.MigrationFormatFlyway,
			before: schema(nil, foreign(seq("public", "ft_id_seq", 10, "ft", "id"), 50, 1)),
			after:  schema(nil, foreign(seq("public", "ft_id_seq", 10, "ft2", "pk"), 50, 1)),
		},
		{
			name:   "外部テーブルの SET SCHEMA で一緒に動いたシーケンスは、言い直す元の行が無いので削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(nil, foreign(seq("public", "ft_id_seq", 10, "ft", "id"), 50, 1)),
			after:  schema(nil, foreign(seq("s2", "ft_id_seq", 10, "ft", "id"), 50, 1)),
			want:   []string{`sequence_dropped public.ft_id_seq`, `sequence_added s2.ft_id_seq`},
		},
		{
			name:   "持つ列の無いシーケンスを同じ名前で作り直すと、定義が同じでも削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(nil, seq("public", "q", 10, "", "")),
			after:  schema(nil, seq("public", "q", 11, "", "")),
			want:   []string{`sequence_dropped public.q`, `sequence_added public.q`},
		},
		{
			name:   "持つ列の無いシーケンスを、同じ版で足した列の持つ同じ名前のシーケンスに作り直すと、削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "q", 10, "", "")),
			after:  schema(tables(tbl("public", "t", 1, id, x)), seq("public", "q", 11, "t", "x")),
			want:   []string{`column_added public.t.x`, `sequence_dropped public.q`, `sequence_added public.q`},
		},
		{
			name:   "持つ列とともに消えたシーケンスの名前で、持つ列の無いシーケンスを作ると、削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)), seq("public", "q", 10, "t", "x")),
			after:  schema(tables(tbl("public", "t", 1, id)), seq("public", "q", 11, "", "")),
			want:   []string{`column_dropped public.t.x`, `sequence_dropped public.q`, `sequence_added public.q`},
		},
		{
			name:   "持つ列とともに消えたシーケンスの名前へ、持つテーブルの SET SCHEMA で別のシーケンスが動いても、削除を出さない",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "u", 1, id, x), tbl("s2", "t", 2, id)),
				seq("public", "t_id_seq", 10, "u", "x"), seq("s2", "t_id_seq", 11, "t", "id")),
			after: schema(tables(tbl("public", "u", 1, id), tbl("public", "t", 2, id)),
				seq("public", "t_id_seq", 11, "t", "id")),
			want: []string{`table_added public.t`, `column_dropped public.u.x`, `table_dropped s2.t`},
		},
		{
			name:   "列を消して同じ名前の serial の列を足すと、シーケンスは列とともに消えて生まれる",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)), seq("public", "t_x_seq", 10, "t", "x")),
			after: schema(tables(tbl("public", "t", 1, id, col(3, "x", "integer"))),
				seq("public", "t_x_seq", 11, "t", "x")),
			want: []string{`column_dropped public.t.x`, `column_added public.t.x`},
		},
		{
			name:   "シーケンスの名前を変えて空いた名前に、足した列の serial が入ると、その名前の削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "t_x_seq", 10, "", "")),
			after: schema(tables(tbl("public", "t", 1, id, x)),
				seq("public", "legacy_seq", 10, "", ""), seq("public", "t_x_seq", 11, "t", "x")),
			want: []string{
				`column_added public.t.x`,
				`sequence_dropped public.t_x_seq`,
				`sequence_added public.legacy_seq`,
				`sequence_added public.t_x_seq`,
			},
		},
		{
			name:   "serial の列を消し、別のシーケンスの名前をその名前に変えると、その名前の削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)),
				seq("public", "legacy_seq", 10, "", ""), seq("public", "t_x_seq", 11, "t", "x")),
			after: schema(tables(tbl("public", "t", 1, id)), seq("public", "t_x_seq", 10, "", "")),
			want: []string{
				`column_dropped public.t.x`,
				`sequence_dropped public.legacy_seq`,
				`sequence_dropped public.t_x_seq`,
				`sequence_added public.t_x_seq`,
			},
		},
		{
			name:   "持つ列とともに消えたシーケンスの名前に別のシーケンスの名前を変え、足した列に付けると、その名前の削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)),
				seq("public", "s", 10, "", ""), seq("public", "t_x_seq", 11, "t", "x")),
			after: schema(tables(tbl("public", "t", 1, id, y)), seq("public", "t_x_seq", 10, "t", "y")),
			want: []string{
				`column_dropped public.t.x`,
				`column_added public.t.y`,
				`sequence_dropped public.s`,
				`sequence_dropped public.t_x_seq`,
				`sequence_added public.t_x_seq`,
				`sequence_owner_changed public.t_x_seq "" -> "public.t.y"`,
			},
		},
		{
			name:   "同じ名前で作り直したテーブルの IDENTITY のシーケンスは、同じシーケンスとして定義を比べる",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)),
				defined(seq("public", "t_id_seq", 10, "t", "id"), "AS integer START WITH 1")),
			after: schema(tables(tbl("public", "t", 2, id)),
				defined(seq("public", "t_id_seq", 11, "t", "id"), "AS integer START WITH 1000")),
			want: []string{
				`sequence_changed public.t_id_seq "AS integer START WITH 1" -> "AS integer START WITH 1000"`,
			},
		},
		{
			name:   "同じ名前で作り直したテーブルの列に OWNED BY で付けた同じ名前のシーケンスは、同じシーケンスとして定義を比べる",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "q", 10, "t", "id")),
			after: schema(tables(tbl("public", "t", 2, id)),
				defined(seq("public", "q", 11, "t", "id"), "AS bigint START WITH 1000")),
			want: []string{`sequence_changed public.q "AS bigint" -> "AS bigint START WITH 1000"`},
		},
		{
			name:   "同じ名前で作り直したテーブルの別の列に付けて同じ名前で作り直したシーケンスは、削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id, x)), seq("public", "q", 10, "t", "id")),
			after:  schema(tables(tbl("public", "t", 2, id, x)), seq("public", "q", 11, "t", "x")),
			want:   []string{`sequence_dropped public.q`, `sequence_added public.q`},
		},
		{
			name:   "同じ名前で作り直したテーブルとともに、持つ列の無いシーケンスに同じ名前で作り直すと、削除と追加",
			format: domain.MigrationFormatFlyway,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "q", 10, "t", "id")),
			after:  schema(tables(tbl("public", "t", 2, id)), seq("public", "q", 11, "", "")),
			want:   []string{`sequence_dropped public.q`, `sequence_added public.q`},
		},
		{
			name:   "宣言型では、持つテーブルが外部テーブルになっても、名前が同じなら持ち主の変更にしない",
			format: domain.MigrationFormatDeclarative,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "q", 10, "t", "id")),
			after:  schema(nil, foreign(seq("public", "q", 11, "t", "id"), 2, 1)),
			want:   []string{`table_dropped public.t`},
		},
		{
			name:   "宣言型で、持つテーブルを同じ名前のビューにすると、シーケンスはテーブルとともに消える",
			format: domain.MigrationFormatDeclarative,
			before: schema(tables(tbl("public", "t", 1, id)), seq("public", "q", 10, "t", "id")),
			after:  schema(tables(view("t", "SELECT 1 AS id", id))),
			want:   []string{`table_dropped public.t`, `table_added public.t`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			diffs := mustSnapshots(
				t,
				[]domain.SchemaParams{tt.before, tt.after},
			).Diffs(tt.format, domain.DialectPostgres)
			assertDiffs(t, diffs, [][]string{nil, tt.want})
		})
	}
}

func TestDialectDisplayName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect domain.Dialect
		names   []string
		want    string
	}{
		{
			name:    "そのままつなぐ",
			dialect: domain.DialectPostgres,
			names:   []string{"public", "orders", "id"},
			want:    "public.orders.id",
		},
		{name: "大文字は囲まない", dialect: domain.DialectPostgres, names: []string{"public", "User"}, want: "public.User"},
		{
			name:    "キーワードは囲まない",
			dialect: domain.DialectPostgres,
			names:   []string{"public", "select"},
			want:    "public.select",
		},
		{
			name:    "「.」は囲む",
			dialect: domain.DialectPostgres,
			names:   []string{"public", "a.b", "c"},
			want:    `public."a.b".c`,
		},
		{name: "\" は囲んで重ねる", dialect: domain.DialectPostgres, names: []string{`a"b`}, want: `"a""b"`},
		{name: "PostgreSQL の ` は囲まない", dialect: domain.DialectPostgres, names: []string{"a`b"}, want: "a`b"},
		{name: "空の名前は飛ばす", dialect: domain.DialectMySQL, names: []string{"", "t", "c"}, want: "t.c"},
		{name: "MySQL の「.」は ` で囲む", dialect: domain.DialectMySQL, names: []string{"a.b", "c"}, want: "`a.b`.c"},
		{name: "MySQL の ` は囲んで重ねる", dialect: domain.DialectMySQL, names: []string{"a`b"}, want: "`a``b`"},
		{name: "MySQL の \" は囲まない", dialect: domain.DialectMySQL, names: []string{`a"b`}, want: `a"b`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.dialect.DisplayName(tt.names...); got != tt.want {
				t.Errorf("DisplayName = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestDialectDisplayNameDistinct は、空でない名前の並びが違えば、DisplayName も違う文字列になることを、小さな字の集合で
// 作れる名前の並びをすべて試して確かめる。
func TestDialectDisplayNameDistinct(t *testing.T) {
	t.Parallel()

	sequences := nameSequences([]string{"a", "A", ".", `"`, "`", " "}, 3)

	for _, dialect := range []domain.Dialect{domain.DialectPostgres, domain.DialectMySQL} {
		seen := make(map[string][]string, len(sequences))

		for _, parts := range sequences {
			got := dialect.DisplayName(parts...)
			if prev, ok := seen[got]; ok {
				t.Fatalf("%s: DisplayName(%q) = DisplayName(%q) = %q", dialect, prev, parts, got)
			}

			seen[got] = parts
		}
	}
}

func TestDialectDisplayNameInList(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dialect domain.Dialect
		in      string
		want    string
	}{
		{name: "そのまま", dialect: domain.DialectPostgres, in: "order_id", want: "order_id"},
		{name: "空白は囲まない", dialect: domain.DialectPostgres, in: "a b", want: "a b"},
		{name: "「,」は囲む", dialect: domain.DialectPostgres, in: "a, b", want: `"a, b"`},
		{name: "「.」は囲む", dialect: domain.DialectPostgres, in: "a.b", want: `"a.b"`},
		{name: "\" は囲んで重ねる", dialect: domain.DialectPostgres, in: `a",b`, want: `"a"",b"`},
		{name: "MySQL の「,」は ` で囲む", dialect: domain.DialectMySQL, in: "a, b", want: "`a, b`"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.dialect.DisplayNameInList(tt.in); got != tt.want {
				t.Errorf("DisplayNameInList = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestDialectDisplayNameInListDistinct は、列の並びが違えば、画面と同じく 1 つなら「<列>」、2 つ以上なら「(<列>, <列>)」と
// つないだ文字列も違うことを、小さな字の集合で作れる列の並びをすべて試して確かめる。「,」と「 」から「, 」もできるので、
// 同じ並びは何度か出る。
func TestDialectDisplayNameInListDistinct(t *testing.T) {
	t.Parallel()

	sequences := nameSequences([]string{"a", ",", ", ", " ", ".", `"`, "`"}, 3)

	for _, dialect := range []domain.Dialect{domain.DialectPostgres, domain.DialectMySQL} {
		seen := make(map[string][]string, len(sequences))

		for _, columns := range sequences {
			labels := make([]string, 0, len(columns))
			for _, c := range columns {
				labels = append(labels, dialect.DisplayNameInList(c))
			}

			got := labels[0]
			if len(labels) > 1 {
				got = "(" + strings.Join(labels, ", ") + ")"
			}

			if prev, ok := seen[got]; ok && !slices.Equal(prev, columns) {
				t.Fatalf("%s: %q と %q が同じ %q になる", dialect, prev, columns, got)
			}

			seen[got] = columns
		}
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
		target = c.Table().String()
		if c.Name() != "" {
			target += "." + c.Name()
		}
	}

	s := fmt.Sprintf("%s %s", c.Kind(), target)
	if c.Before() != "" || c.After() != "" {
		s += fmt.Sprintf(" %q -> %q", c.Before(), c.After())
	}

	return s
}

func withOwnerIDs(p domain.SchemaParams) domain.SchemaParams {
	p.Sequences = slices.Clone(p.Sequences)
	for i := range p.Sequences {
		o := &p.Sequences[i].OwnedBy

		t := slices.IndexFunc(p.Tables, func(t domain.TableParams) bool {
			return t.ID != 0 && t.Namespace == o.Table.Namespace && t.Name == o.Table.Name
		})
		if t < 0 || o.Column == "" {
			continue
		}

		for _, c := range p.Tables[t].Columns {
			if c.Name == o.Column {
				o.TableID, o.ColumnNumber = p.Tables[t].ID, c.Number
			}
		}
	}

	return p
}

func ownedSeq(name, definition, table, column string) domain.SequenceParams {
	return domain.SequenceParams{
		Namespace: "public", Name: name, Definition: definition,
		OwnedBy: domain.SequenceOwnerParams{
			Table: domain.TableNameParams{Namespace: "public", Name: table}, Column: column,
		},
	}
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

// partitions は、パーティションにした表 logs（id, at, msg と extra の名前の列）と、その子 logs_2025・logs_2026 を返す。
// logs_2025 は logs の子として作り、列を受け継ぐ。logs_2026 は別に作った表で、自分の索引 ix_logs_2026_at を持ち、
// attached なら ATTACH した後（列は受け継いだものになる）。attached なら、logs に索引 ix_logs_id を足し、子は受け継ぐ。
func partitions(attached bool, at, msg string, extra ...string) domain.SchemaParams {
	columns := func(inherited bool) []domain.ColumnParams {
		cs := []domain.ColumnParams{col(1, "id", "integer"), col(2, at, "date"), col(3, msg, "text")}
		for i, name := range extra {
			cs = append(cs, col(4+i, name, "integer"))
		}

		for i := range cs {
			cs[i].Inherited = inherited
		}

		return cs
	}
	index := func(table, name, column string, inherited bool) domain.IndexParams {
		return domain.IndexParams{
			Name: name, Keys: []domain.IndexKeyParams{{Column: column}}, Inherited: inherited,
			Definition: "CREATE INDEX " + name + " ON public." + table + " USING btree (" + column + ")",
		}
	}
	parent := []domain.TableNameParams{{Namespace: "public", Name: "logs"}}

	logs := diffTable("logs")
	logs.Columns = columns(false)
	logs2025 := diffTable("logs_2025")
	logs2025.Columns, logs2025.Parents, logs2025.ParentKind = columns(true), parent, domain.ParentKindPartition
	logs2026 := diffTable("logs_2026")
	logs2026.Columns = columns(attached)
	logs2026.Indexes = []domain.IndexParams{index("logs_2026", "ix_logs_2026_at", at, false)}

	if attached {
		logs2026.Parents, logs2026.ParentKind = parent, domain.ParentKindPartition
		logs.Indexes = []domain.IndexParams{index("logs", "ix_logs_id", "id", false)}
		logs2025.Indexes = []domain.IndexParams{index("logs_2025", "logs_2025_id_idx", "id", true)}
		logs2026.Indexes = append(logs2026.Indexes, index("logs_2026", "logs_2026_id_idx", "id", true))
	}

	return domain.SchemaParams{Tables: []domain.TableParams{logs, logs2025, logs2026}}
}

// detached は、パーティションの子 t を DETACH した後の表を返す。列と索引は、受け継いだものでなくなる。
func detached(t domain.TableParams) domain.TableParams {
	t.Parents, t.ParentKind = nil, ""
	t.Columns = slices.Clone(t.Columns)
	t.Indexes = slices.Clone(t.Indexes)

	for i := range t.Columns {
		t.Columns[i].Inherited = false
	}

	for i := range t.Indexes {
		t.Indexes[i].Inherited = false
	}

	return t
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

// 前後の定義は、PostgreSQL 18 の pg_get_constraintdef(oid, true)・pg_get_indexdef(oid) が返した形。

// defs は、ID が id のテーブル t に、columns の名前の列（番号は 1 から）と、constraint を定義に持つ CHECK の ck と、

// index を定義に持つ索引 ix を持たせたスキーマを返す。constraint・index が空なら、その制約・索引を持たせない。

func defs(id uint32, columns []string, constraint, index string) domain.SchemaParams {
	t := diffTable("t")
	t.ID = id

	for i, c := range columns {
		t.Columns = append(t.Columns, col(i+1, c, "text"))
	}

	if constraint != "" {
		t.Constraints = []domain.ConstraintParams{
			{Name: "ck", Kind: domain.ConstraintKindCheck, Definition: constraint},
		}
	}

	if index != "" {
		t.Indexes = []domain.IndexParams{{
			Name: "ix", Keys: []domain.IndexKeyParams{{Column: columns[0]}}, Definition: index,
		}}
	}

	return domain.SchemaParams{Tables: []domain.TableParams{t}}
}

// 子の列の変更は、親に同じ変更が無ければ子に出す。親（親の親も）から伝わった変更だけを、親にまとめる。

// family は、親 p（id と parentColumn）と子 p_1（id と childColumns）のスキーマを返す。kind が空なら、p_1 は p の子でない。

// parentColumn を渡さなければ、p は id だけを持つ。子の id は、子なら受け継いだ列にする。

func family(kind domain.ParentKind, columns ...domain.ColumnParams) domain.SchemaParams {
	id := col(1, "id", "integer")

	p := diffTable("p", id)
	if len(columns) > 0 {
		p.Columns = append(p.Columns, columns[0])
	}

	child := diffTable("p_1", id)
	if len(columns) > 1 {
		child.Columns = append(child.Columns, columns[1:]...)
	}

	if kind != "" {
		child.Parents, child.ParentKind = []domain.TableNameParams{{Namespace: "public", Name: "p"}}, kind
		child.Columns[0] = inherited(id)
	}

	return domain.SchemaParams{Tables: []domain.TableParams{p, child}}
}

// withGrandchild は、family のスキーマに、p_1 のパーティションの p_1_a（受け継いだ id と column）を足す。

func withGrandchild(s domain.SchemaParams, column domain.ColumnParams) domain.SchemaParams {
	g := diffTable("p_1_a", inherited(col(1, "id", "integer")), column)
	g.Parents, g.ParentKind = []domain.TableNameParams{{Namespace: "public", Name: "p_1"}}, domain.ParentKindPartition
	s.Tables = append(s.Tables, g)

	return s
}

func withIDs(s domain.SchemaParams, id uint32, parent string) domain.SchemaParams {
	for i := range s.Tables {
		if id != 0 {
			s.Tables[i].ID = id + uint32(i)
		}

		if len(s.Tables[i].Parents) > 0 && s.Tables[i].Parents[0].Name == "p" {
			s.Tables[i].Parents[0].Name = parent
		}
	}

	s.Tables[0].Name = parent

	return s
}

func renamedChild(s domain.SchemaParams, name string) domain.SchemaParams {
	s.Tables[1].Name = name
	s.Tables[2].Parents[0].Name = name

	return s
}

// member は、ID が id の表 name を返す。parent が空でなければ、parent を継承する子にする。
func member(id uint32, name, parent string, columns ...domain.ColumnParams) domain.TableParams {
	t := diffTable(name, columns...)
	t.ID = id

	if parent != "" {
		t.Parents, t.ParentKind = []domain.TableNameParams{
			{Namespace: "public", Name: parent},
		}, domain.ParentKindInheritance
	}

	return t
}

func inherited(c domain.ColumnParams) domain.ColumnParams {
	c.Inherited = true

	return c
}

// nameSequences は、letters の 1 字か 2 字でできる名前を、1 個から most 個まで並べたものをすべて返す。
func nameSequences(letters []string, most int) [][]string {
	names := slices.Clone(letters)
	for _, x := range letters {
		for _, y := range letters {
			names = append(names, x+y)
		}
	}

	var out [][]string

	last := [][]string{nil}

	for range most {
		var next [][]string

		for _, prefix := range last {
			for _, n := range names {
				next = append(next, append(slices.Clone(prefix), n))
			}
		}

		out = append(out, next...)
		last = next
	}

	return out
}
