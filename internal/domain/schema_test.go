package domain_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewSchemaSortsAndKeepsValues(t *testing.T) {
	t.Parallel()

	s, err := domain.NewSchema(domain.SchemaParams{
		Tables: validTables(),
		Functions: []domain.FunctionParams{
			{Namespace: "public", Name: "set_updated_at", Definition: "CREATE FUNCTION set_updated_at()"},
			{Namespace: "public", Name: "add", Arguments: "integer, integer", Definition: "CREATE FUNCTION add(a, b)"},
			{Namespace: "public", Name: "add", Arguments: "bigint", Definition: "CREATE FUNCTION add(a)"},
		},
		Extensions: []domain.ExtensionParams{
			{Name: "pgcrypto", Version: "1.3", Namespace: "public"},
			{Name: "citext", Version: "1.6", Namespace: "public"},
		},
	})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	tables := names(s.Tables(), func(tb domain.Table) string { return tb.Name().String() })

	wantTables := []string{"public.customers", "public.orders"}
	if !slices.Equal(tables, wantTables) {
		t.Errorf("tables = %v, want %v", tables, wantTables)
	}

	orders := s.Tables()[1]

	columns := names(orders.Columns(), domain.Column.Name)

	if want := []string{"id", "customer_id", "status"}; !slices.Equal(columns, want) {
		t.Errorf("columns = %v, want %v (by number)", columns, want)
	}

	status := orders.Columns()[2]
	if status.Number() != 3 || status.Type() != "text" || !status.NotNull() || status.Comment() != "注文の状態" {
		t.Errorf("status = %d %q %v %q", status.Number(), status.Type(), status.NotNull(), status.Comment())
	}

	if d := s.Tables()[0].Columns()[1].Default(); d != "now()" {
		t.Errorf("customers.created_at default = %q, want now()", d)
	}

	constraints := orders.Constraints()
	if constraints[0].Name() != "fk_orders_customer_id" || constraints[1].Name() != "orders_pkey" {
		t.Errorf("constraints = %s, %s, want by name", constraints[0].Name(), constraints[1].Name())
	}

	fk := constraints[0]
	if fk.ReferencedTable().String() != "public.customers" || !slices.Equal(fk.ReferencedColumns(), []string{"id"}) {
		t.Errorf("fk references %s %v", fk.ReferencedTable(), fk.ReferencedColumns())
	}

	if constraints[1].ReferencedTable() != (domain.TableName{}) {
		t.Errorf("primary key references %s, want none", constraints[1].ReferencedTable())
	}

	functions := names(s.Functions(), func(f domain.Function) string { return f.Name() + "(" + f.Arguments() + ")" })

	if want := []string{"add(bigint)", "add(integer, integer)", "set_updated_at()"}; !slices.Equal(functions, want) {
		t.Errorf("functions = %v, want %v", functions, want)
	}

	if e := s.Extensions(); e[0].Name() != "citext" || e[1].Name() != "pgcrypto" || e[1].Version() != "1.3" {
		t.Errorf("extensions = %v", e)
	}
}

// TestNewSchemaKeepsEnumsSequencesAndTriggerStates は、列挙型とシーケンスをスキーマと名前の順に並べ、列挙型の値は
// 渡した順（型の中の順）のまま持ち、トリガーの状態を持つことを確かめる。値の無い列挙型と空の値も PostgreSQL で作れる。
func TestNewSchemaKeepsEnumsSequencesAndTriggerStates(t *testing.T) {
	t.Parallel()

	tables := validTables()
	tables[0].Triggers[0].State = domain.TriggerStateDisabled

	s, err := domain.NewSchema(domain.SchemaParams{
		Tables: tables,
		Enums: []domain.EnumParams{
			{Namespace: "public", Name: "mood", Values: []string{"sad", "", "a, b", "it's"}},
			{Namespace: "public", Name: "empty"},
			{Namespace: "app", Name: "status", Values: []string{"open"}},
		},
		Sequences: []domain.SequenceParams{
			{
				Namespace: "public", Name: "s2", Definition: "AS bigint START WITH 1",
				OwnedBy: domain.SequenceOwnerParams{
					Table: domain.TableNameParams{Namespace: "public", Name: "t"}, Column: "id",
				},
			},
			{Namespace: "app", Name: "s1", Definition: "AS integer START WITH 5"},
		},
	})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	enums := names(s.Enums(), func(e domain.Enum) string {
		return e.Namespace() + "." + e.Name() + "=" + strings.Join(e.Values(), "|")
	})
	if want := []string{"app.status=open", "public.empty=", "public.mood=sad||a, b|it's"}; !slices.Equal(enums, want) {
		t.Errorf("enums = %q, want %q", enums, want)
	}

	sequences := names(s.Sequences(), func(q domain.Sequence) string {
		return q.Namespace() + "." + q.Name() + " " + q.Definition() + " owner=" +
			strings.TrimPrefix(q.OwnerTable().String()+"."+q.OwnerColumn(), ".")
	})

	want := []string{"app.s1 AS integer START WITH 5 owner=", "public.s2 AS bigint START WITH 1 owner=public.t.id"}
	if !slices.Equal(sequences, want) {
		t.Errorf("sequences = %q, want %q", sequences, want)
	}

	if got := s.Tables()[1].Triggers()[0].State(); got != domain.TriggerStateDisabled {
		t.Errorf("trigger state = %q, want %q", got, domain.TriggerStateDisabled)
	}
}

func TestNewSchemaKeepsUnlogged(t *testing.T) {
	t.Parallel()

	tables := validTables()
	tables[1].Unlogged = true

	s, err := domain.NewSchema(domain.SchemaParams{Tables: tables})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	got := map[string]bool{}
	for _, tb := range s.Tables() {
		got[tb.Name().String()] = tb.Unlogged()
	}

	if want := map[string]bool{"public.customers": true, "public.orders": false}; !maps.Equal(got, want) {
		t.Errorf("unlogged = %v, want %v", got, want)
	}
}

func TestNewSchemaKeepsMySQLAttributes(t *testing.T) {
	t.Parallel()

	tables := validTables()
	tables[1].Collation = "utf8mb4_bin"
	tables[1].Columns = append(tables[1].Columns,
		domain.ColumnParams{
			Number: 3, Name: "code", Type: "varchar(5)", Collation: "utf8mb4_bin", Extra: "INVISIBLE",
			Generation: "GENERATED ALWAYS AS (upper(`id`)) VIRTUAL",
		},
	)
	tables[1].PartitionBy = "RANGE (`id`)"
	tables[1].Partitions = []domain.PartitionParams{
		{Name: "z", Definition: "VALUES LESS THAN (10)"}, {Name: "a", Definition: "VALUES LESS THAN MAXVALUE"},
	}

	s, err := domain.NewSchema(domain.SchemaParams{Tables: tables})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	got := s.Tables()[0]

	c := got.Columns()[2]
	if c.Collation() != "utf8mb4_bin" || c.Extra() != "INVISIBLE" ||
		c.Generation() != "GENERATED ALWAYS AS (upper(`id`)) VIRTUAL" {
		t.Errorf("column = %q %q %q", c.Collation(), c.Extra(), c.Generation())
	}

	partitions := names(got.Partitions(), func(p domain.Partition) string { return p.Name() + " " + p.Definition() })
	want := []string{"z VALUES LESS THAN (10)", "a VALUES LESS THAN MAXVALUE"}

	if got.Collation() != "utf8mb4_bin" || got.PartitionBy() != "RANGE (`id`)" || !slices.Equal(partitions, want) {
		t.Errorf("table = %q %q %q, want partitions %q", got.Collation(), got.PartitionBy(), partitions, want)
	}
}

func TestNewSchemaKeepsIndexes(t *testing.T) {
	t.Parallel()

	s, err := domain.NewSchema(domain.SchemaParams{Tables: validTables()})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	ix := s.Tables()[1].Indexes()[0]
	if !ix.Partial() || ix.Unique() {
		t.Errorf("ix_orders_status partial = %v unique = %v, want partial and not unique", ix.Partial(), ix.Unique())
	}

	keys := names(ix.Keys(), func(k domain.IndexKey) string { return k.Column() + "|" + k.Expression() })
	if want := []string{"status|", "|lower(status)"}; !slices.Equal(keys, want) {
		t.Errorf("ix_orders_status keys (column|expression) = %v, want %v", keys, want)
	}
}

func TestNewSchemaKeepsParents(t *testing.T) {
	t.Parallel()

	p := domain.SchemaParams{Tables: validTables()}
	p.Tables = append(p.Tables,
		domain.TableParams{Namespace: "public", Name: "events", Kind: domain.TableKindTable},
		domain.TableParams{
			Namespace: "public", Name: "events_2026", Kind: domain.TableKindTable,
			Parents:    []domain.TableNameParams{{Namespace: "public", Name: "events"}},
			ParentKind: domain.ParentKindPartition,
		},
		domain.TableParams{
			Namespace: "public", Name: "vip_orders", Kind: domain.TableKindTable,
			Parents: []domain.TableNameParams{
				{Namespace: "public", Name: "orders"}, {Namespace: "public", Name: "customers"},
			},
			ParentKind: domain.ParentKindInheritance,
		},
	)

	s, err := domain.NewSchema(p)
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	got := names(s.Tables(), func(tb domain.Table) string {
		return tb.Name().Name() + " " + string(tb.ParentKind()) + " " +
			strings.Join(names(tb.Parents(), domain.TableName.String), ",")
	})

	want := []string{
		"customers  ", "events  ", "events_2026 partition public.events", "orders  ",
		"vip_orders inheritance public.orders,public.customers",
	}
	if !slices.Equal(got, want) {
		t.Errorf("tables = %q, want %q (parents in the given order)", got, want)
	}
}

func TestNewSchemaKeepsInherited(t *testing.T) {
	t.Parallel()

	p := domain.SchemaParams{Tables: validTables()}
	orders := &p.Tables[0]
	setParents(orders, domain.ParentKindInheritance, "customers")

	orders.Columns[1].Inherited = true
	orders.Constraints[0].Inherited = true
	orders.Indexes[0].Inherited = true

	s, err := domain.NewSchema(p)
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	got := s.Tables()[1]

	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "列",
			got:  names(got.Columns(), func(c domain.Column) string { return mark(c.Name(), c.Inherited()) }),
			want: []string{"id*", "customer_id", "status"},
		},
		{
			name: "制約",
			got:  names(got.Constraints(), func(c domain.Constraint) string { return mark(c.Name(), c.Inherited()) }),
			want: []string{"fk_orders_customer_id", "orders_pkey*"},
		},
		{
			name: "索引",
			got:  names(got.Indexes(), func(i domain.Index) string { return mark(i.Name(), i.Inherited()) }),
			want: []string{"ix_orders_status*"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if !slices.Equal(tt.got, tt.want) {
				t.Errorf("got %v, want %v (* is inherited)", tt.got, tt.want)
			}
		})
	}
}

func TestNewSchemaCopiesSlices(t *testing.T) {
	t.Parallel()

	tables := validTables()

	s, err := domain.NewSchema(domain.SchemaParams{Tables: tables})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	tables[0].Constraints[0].Columns[0] = "changed"
	tables[0].Indexes[0].Keys[0].Column = "changed"
	s.Tables()[1].Constraints()[0].Columns()[0] = "changed"
	s.Tables()[1].Indexes()[0].Keys()[0] = domain.IndexKey{}

	orders := s.Tables()[1]
	if got := orders.Constraints()[1].Columns()[0]; got != "id" {
		t.Errorf("primary key column = %q, want id", got)
	}

	if got := orders.Indexes()[0].Keys()[0].Column(); got != "status" {
		t.Errorf("index column = %q, want status", got)
	}
}

func TestNewSchemaRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		modify  func(p *domain.SchemaParams)
		want    error
		message string
	}{
		{
			name:   "テーブルの名前が空",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Name = "" },
			want:   domain.ErrSchemaNameRequired,
		},
		{
			name:   "スキーマの名前が 65 文字",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Namespace = strings.Repeat("あ", 65) },
			want:   domain.ErrSchemaNameTooLong,
		},
		{
			name:   "名前が 65 文字",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Name = strings.Repeat("あ", 65) },
			want:   domain.ErrSchemaNameTooLong,
		},
		{
			name:   "同じ名前のテーブル",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Name = "orders" },
			want:   domain.ErrSchemaNameDuplicate,
		},
		{
			name:   "テーブルの種類が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Kind = "" },
			want:   domain.ErrSchemaTableKindInvalid,
		},
		{
			name:   "テーブルに定義がある",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Definition = "SELECT 1" },
			want:   domain.ErrSchemaTableHasDefinition,
		},
		{
			name:   "ビューに定義が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Kind = domain.TableKindView },
			want:   domain.ErrSchemaViewDefinitionRequired,
		},
		{
			name: "ビューに制約がある",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].Kind, p.Tables[0].Definition, p.Tables[0].Indexes = domain.TableKindView, "SELECT 1", nil
			},
			want: domain.ErrSchemaViewHasKeys,
		},
		{
			name: "マテリアライズドでないビューに索引がある",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].Kind, p.Tables[0].Definition = domain.TableKindView, "SELECT 1"
				p.Tables[0].Constraints = nil
			},
			want: domain.ErrSchemaViewHasKeys,
		},
		{
			name: "パーティションの親が 2 つ",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].ParentKind = domain.ParentKindPartition
				p.Tables[0].Parents = []domain.TableNameParams{
					{Namespace: "public", Name: "customers"}, {Namespace: "public", Name: "customers2"},
				}
			},
			want: domain.ErrSchemaParentsInvalid,
		},
		{
			name:   "継承の親が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].ParentKind = domain.ParentKindInheritance },
			want:   domain.ErrSchemaParentsInvalid,
		},
		{
			name: "親があるのに種類が無い",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].Parents = []domain.TableNameParams{{Namespace: "public", Name: "customers"}}
			},
			want: domain.ErrSchemaParentsInvalid,
		},
		{
			name: "親の種類が無いもの",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].ParentKind = "attach"
				p.Tables[0].Parents = []domain.TableNameParams{{Namespace: "public", Name: "customers"}}
			},
			want: domain.ErrSchemaParentsInvalid,
		},
		{
			name: "ビューに親がある",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].Kind, p.Tables[1].Definition = domain.TableKindView, "SELECT 1"
				p.Tables[1].ParentKind = domain.ParentKindInheritance
				p.Tables[1].Parents = []domain.TableNameParams{{Namespace: "public", Name: "orders"}}
			},
			want: domain.ErrSchemaParentsInvalid,
		},
		{
			name: "同じ親が 2 度",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].ParentKind = domain.ParentKindInheritance
				p.Tables[0].Parents = []domain.TableNameParams{
					{Namespace: "public", Name: "customers"}, {Namespace: "public", Name: "customers"},
				}
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name: "親の名前が空",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].ParentKind = domain.ParentKindInheritance
				p.Tables[0].Parents = []domain.TableNameParams{{Namespace: "public"}}
			},
			want: domain.ErrSchemaNameRequired,
		},
		{
			name: "親のテーブルが無い",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].ParentKind = domain.ParentKindPartition
				p.Tables[0].Parents = []domain.TableNameParams{{Namespace: "public", Name: "clients"}}
			},
			want: domain.ErrSchemaParentNotFound,
		},
		{
			name: "親がビュー",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].Kind, p.Tables[1].Definition = domain.TableKindView, "SELECT 1"
				p.Tables[0].ParentKind = domain.ParentKindInheritance
				p.Tables[0].Parents = []domain.TableNameParams{{Namespace: "public", Name: "customers"}}
			},
			want: domain.ErrSchemaParentNotFound,
		},
		{
			name:   "自分を親にする",
			modify: func(p *domain.SchemaParams) { setParents(&p.Tables[0], domain.ParentKindInheritance, "orders") },
			want:   domain.ErrSchemaParentCycle,
		},
		{
			name: "2 つの継承の親が輪になる",
			modify: func(p *domain.SchemaParams) {
				setParents(&p.Tables[0], domain.ParentKindInheritance, "customers")
				setParents(&p.Tables[1], domain.ParentKindInheritance, "orders")
			},
			want: domain.ErrSchemaParentCycle,
		},
		{
			name: "2 つのパーティションの親が輪になる",
			modify: func(p *domain.SchemaParams) {
				setParents(&p.Tables[0], domain.ParentKindPartition, "customers")
				setParents(&p.Tables[1], domain.ParentKindPartition, "orders")
			},
			want: domain.ErrSchemaParentCycle,
		},
		{
			name: "3 つの親が輪になる",
			modify: func(p *domain.SchemaParams) {
				p.Tables = append(
					p.Tables,
					domain.TableParams{Namespace: "public", Name: "c", Kind: domain.TableKindTable},
				)
				setParents(&p.Tables[0], domain.ParentKindInheritance, "customers")
				setParents(&p.Tables[1], domain.ParentKindPartition, "c")
				setParents(&p.Tables[2], domain.ParentKindInheritance, "orders")
			},
			want: domain.ErrSchemaParentCycle,
		},
		{
			name: "同じ親に、パーティションの子と継承の子がある",
			modify: func(p *domain.SchemaParams) {
				p.Tables = append(
					p.Tables,
					domain.TableParams{Namespace: "public", Name: "c", Kind: domain.TableKindTable},
				)
				setParents(&p.Tables[0], domain.ParentKindPartition, "customers")
				setParents(&p.Tables[2], domain.ParentKindInheritance, "customers")
			},
			want: domain.ErrSchemaParentKindMixed,
		},
		{
			name:   "親の無いテーブルに、親から写した列がある",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Inherited = true },
			want:   domain.ErrSchemaInheritedWithoutParent,
		},
		{
			name:   "親の無いテーブルに、親から写した制約がある",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Inherited = true },
			want:   domain.ErrSchemaInheritedWithoutParent,
		},
		{
			name:   "親の無いテーブルに、親から写した索引がある",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Indexes[0].Inherited = true },
			want:   domain.ErrSchemaInheritedWithoutParent,
		},
		{
			name:   "列の内部の番号が 0",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Columns[0].Number = 0 },
			want:   domain.ErrSchemaColumnNumberOutOfRange,
		},
		{
			name:   "列の内部の番号が 32768",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Columns[0].Number = 32768 },
			want:   domain.ErrSchemaColumnNumberOutOfRange,
		},
		{
			name:   "列の内部の番号が重なる",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Columns[1].Number = 1 },
			want:   domain.ErrSchemaColumnNumberDuplicate,
		},
		{
			name:   "同じ名前の列",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Columns[1].Name = "id" },
			want:   domain.ErrSchemaNameDuplicate,
		},
		{
			name:   "列の型が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Columns[1].Type = "" },
			want:   domain.ErrSchemaColumnTypeRequired,
		},
		{
			name:   "制約の種類が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Kind = "not_null" },
			want:   domain.ErrSchemaConstraintKindInvalid,
		},
		{
			name:   "主キーに列が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Columns = nil },
			want:   domain.ErrSchemaConstraintColumnsRequired,
		},
		{
			name:   "制約がテーブルに無い列を指す",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Columns = []string{"missing"} },
			want:   domain.ErrSchemaColumnNotFound,
		},
		{
			name:   "制約の列が重なる",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Columns = []string{"id", "id"} },
			want:   domain.ErrSchemaNameDuplicate,
		},
		{
			name:   "同じ名前の制約",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[1].Name = "orders_pkey" },
			want:   domain.ErrSchemaNameDuplicate,
		},
		{
			name:   "制約の定義が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Definition = "" },
			want:   domain.ErrSchemaDefinitionRequired,
		},
		{
			name:   "外部キーの列と指す先の列の数が違う",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[1].ReferencedColumns = []string{"id", "x"} },
			want:   domain.ErrSchemaForeignKeyColumnsMismatch,
		},
		{
			name:   "外部キーの指す先のテーブルの名前が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[1].ReferencedTable = "" },
			want:   domain.ErrSchemaNameRequired,
		},
		{
			name:   "外部キーの指す先の列が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[1].ReferencedColumns = []string{"code"} },
			want:   domain.ErrSchemaColumnNotFound,
		},
		{
			name:   "外部キーでない制約に指す先がある",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].ReferencedTable = "customers" },
			want:   domain.ErrSchemaReferenceNotForeignKey,
		},
		{
			name:   "外部キーでない制約に PERIOD がある",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Period = true },
			want:   domain.ErrSchemaReferenceNotForeignKey,
		},
		{
			name:   "外部キーでない制約に、確かめられていない印がある",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Unverified = true },
			want:   domain.ErrSchemaReferenceNotForeignKey,
		},
		{
			name:   "索引に列が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Indexes[0].Keys = nil },
			want:   domain.ErrSchemaIndexColumnsRequired,
		},
		{
			name:   "索引のキーに列も式も無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Indexes[0].Keys[0] = domain.IndexKeyParams{} },
			want:   domain.ErrSchemaIndexKeyInvalid,
		},
		{
			name: "索引のキーに列と式の両方がある",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].Indexes[0].Keys[0] = domain.IndexKeyParams{Column: "status", Expression: "lower(status)"}
			},
			want: domain.ErrSchemaIndexKeyInvalid,
		},
		{
			name:   "索引がテーブルに無い列を指す",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Indexes[0].Keys[0].Column = "missing" },
			want:   domain.ErrSchemaColumnNotFound,
		},
		{
			name:   "索引の定義が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Indexes[0].Definition = "" },
			want:   domain.ErrSchemaDefinitionRequired,
		},
		{
			name: "同じ名前の索引",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].Indexes = append(p.Tables[0].Indexes, p.Tables[0].Indexes[0])
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name:   "トリガーの定義が無い",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Triggers[0].Definition = "" },
			want:   domain.ErrSchemaDefinitionRequired,
		},
		{
			name: "同じ名前のトリガー",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].Triggers = append(p.Tables[0].Triggers, p.Tables[0].Triggers[0])
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name:   "トリガーの状態が決めたもののどれでもない",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Triggers[0].State = "paused" },
			want:   domain.ErrSchemaTriggerStateInvalid,
		},
		{
			name: "列挙型の名前が空",
			modify: func(p *domain.SchemaParams) {
				p.Enums = []domain.EnumParams{{Namespace: "public", Values: []string{"a"}}}
			},
			want: domain.ErrSchemaNameRequired,
		},
		{
			name: "同じ名前の列挙型",
			modify: func(p *domain.SchemaParams) {
				e := domain.EnumParams{Namespace: "public", Name: "mood", Values: []string{"a"}}
				p.Enums = []domain.EnumParams{e, e}
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name: "列挙型に同じ値が 2 つ",
			modify: func(p *domain.SchemaParams) {
				p.Enums = []domain.EnumParams{{Namespace: "public", Name: "mood", Values: []string{"a", "b", "a"}}}
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name: "シーケンスの名前が空",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{{Namespace: "public", Definition: "AS bigint"}}
			},
			want: domain.ErrSchemaNameRequired,
		},
		{
			name: "シーケンスの定義が無い",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{{Namespace: "public", Name: "s"}}
			},
			want: domain.ErrSchemaDefinitionRequired,
		},
		{
			name: "同じ名前のシーケンス",
			modify: func(p *domain.SchemaParams) {
				q := domain.SequenceParams{Namespace: "public", Name: "s", Definition: "AS bigint"}
				p.Sequences = []domain.SequenceParams{q, q}
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name: "シーケンスを持つ列の名前が空",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{{
					Namespace: "public", Name: "s", Definition: "AS bigint",
					OwnedBy: domain.SequenceOwnerParams{Table: domain.TableNameParams{Namespace: "public", Name: "t"}},
				}}
			},
			want: domain.ErrSchemaNameRequired,
		},
		{
			name: "シーケンスを持つ列のテーブルの名前が空",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{
					{
						Namespace:  "public",
						Name:       "s",
						Definition: "AS bigint",
						OwnedBy: domain.SequenceOwnerParams{
							Table:  domain.TableNameParams{Namespace: "public"},
							Column: "id",
						},
					},
				}
			},
			want: domain.ErrSchemaNameRequired,
		},
		{
			name: "シーケンスを持つ列の名前が UTF-8 でない",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{{
					Namespace: "public", Name: "s", Definition: "AS bigint",
					OwnedBy: domain.SequenceOwnerParams{
						Table: domain.TableNameParams{Namespace: "public", Name: "t"}, Column: "\xff",
					},
				}}
			},
			want: domain.ErrSchemaNotUTF8,
		},
		{
			name: "シーケンスを持つ列の内部の番号が 0",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{{
					Namespace: "public", Name: "s", Definition: "AS bigint",
					OwnedBy: domain.SequenceOwnerParams{
						Table: domain.TableNameParams{Namespace: "public", Name: "t"}, Column: "id", TableID: 16384,
					},
				}}
			},
			want: domain.ErrSchemaColumnNumberOutOfRange,
		},
		{
			name: "シーケンスを持つ列の内部の番号が 32767 を超える",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{{
					Namespace: "public", Name: "s", Definition: "AS bigint",
					OwnedBy: domain.SequenceOwnerParams{
						Table:   domain.TableNameParams{Namespace: "public", Name: "t"},
						Column:  "id",
						TableID: 16384, ColumnNumber: 32768,
					},
				}}
			},
			want: domain.ErrSchemaColumnNumberOutOfRange,
		},
		{
			name: "関数の定義が無い",
			modify: func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{{Namespace: "public", Name: "f"}}
			},
			want: domain.ErrSchemaDefinitionRequired,
		},
		{
			name: "同じ名前と引数の関数",
			modify: func(p *domain.SchemaParams) {
				f := domain.FunctionParams{Namespace: "public", Name: "f", Arguments: "integer", Definition: "CREATE"}
				p.Functions = []domain.FunctionParams{f, f}
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name: "拡張の版が無い",
			modify: func(p *domain.SchemaParams) {
				p.Extensions = []domain.ExtensionParams{{Name: "pgcrypto", Namespace: "public"}}
			},
			want: domain.ErrSchemaExtensionVersionRequired,
		},
		{
			name: "生成列に既定値がある",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].Columns[1].Generation = "GENERATED ALWAYS AS (1) STORED"
			},
			want:    domain.ErrSchemaColumnGeneratedWithDefault,
			message: "generated column has a default",
		},
		{
			name:   "パーティションの分け方があるのにパーティションが無い",
			modify: func(p *domain.SchemaParams) { p.Tables[1].PartitionBy = "HASH (`id`)" },
			want:   domain.ErrSchemaPartitionsInvalid,
		},
		{
			name:   "パーティションの分け方が無いのにパーティションがある",
			modify: func(p *domain.SchemaParams) { p.Tables[1].Partitions = []domain.PartitionParams{{Name: "p0"}} },
			want:   domain.ErrSchemaPartitionsInvalid,
		},
		{
			name: "ビューが UNLOGGED",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].Kind, p.Tables[1].Definition, p.Tables[1].Unlogged = domain.TableKindView, "SELECT 1", true
			},
			want: domain.ErrSchemaUnloggedNotTable,
		},
		{
			name: "マテリアライズドビューが UNLOGGED",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].Kind, p.Tables[1].Definition = domain.TableKindMaterializedView, "SELECT 1"
				p.Tables[1].Unlogged = true
			},
			want: domain.ErrSchemaUnloggedNotTable,
		},
		{
			name: "ビューにパーティションがある",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].Kind, p.Tables[1].Definition = domain.TableKindView, "SELECT 1"
				p.Tables[1].PartitionBy, p.Tables[1].Partitions = "HASH (`id`)", []domain.PartitionParams{{Name: "p0"}}
			},
			want: domain.ErrSchemaPartitionsInvalid,
		},
		{
			name: "パーティションの名前が空",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].PartitionBy, p.Tables[1].Partitions = "HASH (`id`)", []domain.PartitionParams{{}}
			},
			want: domain.ErrSchemaNameRequired,
		},
		{
			name: "同じ名前のパーティション",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].PartitionBy = "HASH (`id`)"
				p.Tables[1].Partitions = []domain.PartitionParams{{Name: "p0"}, {Name: "p0"}}
			},
			want: domain.ErrSchemaNameDuplicate,
		},
		{
			name: "同じ名前の拡張",
			modify: func(p *domain.SchemaParams) {
				e := domain.ExtensionParams{Name: "pgcrypto", Version: "1.3", Namespace: "public"}
				p.Extensions = []domain.ExtensionParams{e, e}
			},
			want: domain.ErrSchemaNameDuplicate,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := domain.SchemaParams{Tables: validTables()}
			tt.modify(&p)

			_, err := domain.NewSchema(p)
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}

			if err != nil && !strings.Contains(err.Error(), tt.message) {
				t.Errorf("err = %q, want it to contain %q", err.Error(), tt.message)
			}
		})
	}
}

// TestNewSchemaRejectsNonUTF8 は、UTF-8 でない文字列を、どのテーブル・列などのものかが分かる誤りで断ることを確かめる。
// 誤りの文そのものも UTF-8 でなければならない（UTF-8 でない名前は引用符付きのエスケープで出す）。
func TestNewSchemaRejectsNonUTF8(t *testing.T) {
	t.Parallel()

	const latin1 = "caf\xe9"

	tests := []struct {
		name   string
		modify func(p *domain.SchemaParams)
		where  string
	}{
		{
			name:   "スキーマの名前",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Namespace = latin1 },
			where:  `namespace "caf\xe9"`,
		},
		{
			name:   "テーブルの名前",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Name = latin1 },
			where:  `table "caf\xe9"`,
		},
		{
			name:   "テーブルのコメント",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Comment = latin1 },
			where:  "table public.orders: comment",
		},
		{
			name: "ビューの定義",
			modify: func(p *domain.SchemaParams) {
				p.Tables[1].Kind, p.Tables[1].Definition = domain.TableKindView, "SELECT '"+latin1+"'"
			},
			where: "table public.customers: definition",
		},
		{
			name: "親の名前",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].ParentKind = domain.ParentKindInheritance
				p.Tables[0].Parents = []domain.TableNameParams{{Namespace: "public", Name: latin1}}
			},
			where: `table public.orders: parent: table "caf\xe9"`,
		},
		{
			name:   "列の名前",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Name = latin1 },
			where:  `table public.orders: column "caf\xe9"`,
		},
		{
			name:   "列の型",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Type = latin1 },
			where:  "table public.orders: column status: type",
		},
		{
			name:   "列の既定値",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Default = "'" + latin1 + "'" },
			where:  "table public.orders: column status: default",
		},
		{
			name:   "列のコメント",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Comment = latin1 },
			where:  "table public.orders: column status: comment",
		},
		{
			name:   "列の照合順序",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Collation = latin1 },
			where:  "table public.orders: column status: collation",
		},
		{
			name:   "生成列の式",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Generation = latin1 },
			where:  "table public.orders: column status: generation",
		},
		{
			name:   "列のほかの属性",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Columns[0].Extra = latin1 },
			where:  "table public.orders: column status: extra",
		},
		{
			name:   "テーブルの照合順序",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Collation = latin1 },
			where:  "table public.orders: collation",
		},
		{
			name: "パーティションの分け方",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].PartitionBy, p.Tables[0].Partitions = latin1, []domain.PartitionParams{{Name: "p0"}}
			},
			where: "table public.orders: partition by",
		},
		{
			name: "パーティションの範囲",
			modify: func(p *domain.SchemaParams) {
				p.Tables[0].PartitionBy = "LIST (`id`)"
				p.Tables[0].Partitions = []domain.PartitionParams{{Name: "p0", Definition: latin1}}
			},
			where: `table public.orders: partition "p0": definition`,
		},
		{
			name:   "制約の名前",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Name = latin1 },
			where:  `table public.orders: constraint "caf\xe9"`,
		},
		{
			name:   "制約の定義",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[0].Definition = latin1 },
			where:  `table public.orders: constraint "orders_pkey": definition`,
		},
		{
			name:   "外部キーの指す先のスキーマ",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[1].ReferencedNamespace = latin1 },
			where:  `table public.orders: constraint "fk_orders_customer_id": references: namespace "caf\xe9"`,
		},
		{
			name:   "索引の定義",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Indexes[0].Definition = latin1 },
			where:  `table public.orders: index "ix_orders_status": definition`,
		},
		{
			name:   "索引のキーの式",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Indexes[0].Keys[1].Expression = latin1 },
			where:  `table public.orders: index "ix_orders_status": expression`,
		},
		{
			name:   "トリガーの名前",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Triggers[0].Name = latin1 },
			where:  `table public.orders: trigger "caf\xe9"`,
		},
		{
			name:   "トリガーの定義",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Triggers[0].Definition = latin1 },
			where:  "table public.orders: trigger trg_orders: definition",
		},
		{
			name: "列挙型の値",
			modify: func(p *domain.SchemaParams) {
				p.Enums = []domain.EnumParams{{Namespace: "public", Name: "mood", Values: []string{"ok", latin1}}}
			},
			where: "enum public.mood: value",
		},
		{
			name: "シーケンスの定義",
			modify: func(p *domain.SchemaParams) {
				p.Sequences = []domain.SequenceParams{{Namespace: "public", Name: "s", Definition: latin1}}
			},
			where: "sequence public.s: definition",
		},
		{
			name: "関数の引数",
			modify: func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{
					{Namespace: "public", Name: "f", Arguments: latin1, Definition: "x"},
				}
			},
			where: "function f: arguments",
		},
		{
			name: "関数の定義",
			modify: func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{{Namespace: "public", Name: "f", Definition: latin1}}
			},
			where: "function f: definition",
		},
		{
			name: "拡張の版",
			modify: func(p *domain.SchemaParams) {
				p.Extensions = []domain.ExtensionParams{{Name: "citext", Version: latin1, Namespace: "public"}}
			},
			where: "extension citext: version",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := domain.SchemaParams{Tables: validTables()}
			tt.modify(&p)

			_, err := domain.NewSchema(p)
			if !errors.Is(err, domain.ErrSchemaNotUTF8) {
				t.Fatalf("err = %v, want %v", err, domain.ErrSchemaNotUTF8)
			}

			if msg := err.Error(); !utf8.ValidString(msg) || !strings.Contains(msg, tt.where) {
				t.Errorf("err = %q, want valid UTF-8 containing %q", msg, tt.where)
			}
		})
	}
}

func TestNewSchemaAccepts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		modify func(p *domain.SchemaParams)
	}{
		{
			name: "スキーマと名前の区切りの位置だけが違う関数（\"a.b\".c と a.\"b.c\"）",
			modify: func(p *domain.SchemaParams) {
				p.Functions = []domain.FunctionParams{
					{Namespace: "a.b", Name: "c", Definition: "CREATE FUNCTION \"a.b\".c()"},
					{Namespace: "a", Name: "b.c", Definition: "CREATE FUNCTION a.\"b.c\"()"},
				}
			},
		},
		{
			name: "スキーマと名前の区切りの位置だけが違う 2 つの親",
			modify: func(p *domain.SchemaParams) {
				p.Tables = append(p.Tables,
					domain.TableParams{Namespace: "a.b", Name: "c", Kind: domain.TableKindTable},
					domain.TableParams{Namespace: "a", Name: "b.c", Kind: domain.TableKindTable},
				)
				p.Tables[0].ParentKind = domain.ParentKindInheritance
				p.Tables[0].Parents = []domain.TableNameParams{
					{Namespace: "a.b", Name: "c"},
					{Namespace: "a", Name: "b.c"},
				}
			},
		},
		{
			name: "2 つの親が同じ親を持つ（ひし形の継承）",
			modify: func(p *domain.SchemaParams) {
				p.Tables = append(p.Tables,
					domain.TableParams{Namespace: "public", Name: "a", Kind: domain.TableKindTable},
					domain.TableParams{Namespace: "public", Name: "b", Kind: domain.TableKindTable},
				)
				setParents(&p.Tables[2], domain.ParentKindInheritance, "customers")
				setParents(&p.Tables[3], domain.ParentKindInheritance, "customers")
				setParents(&p.Tables[0], domain.ParentKindInheritance, "a", "b")
			},
		},
		{
			name: "パーティションの子がさらにパーティションの親になる",
			modify: func(p *domain.SchemaParams) {
				p.Tables = append(
					p.Tables,
					domain.TableParams{Namespace: "public", Name: "c", Kind: domain.TableKindTable},
				)
				setParents(&p.Tables[0], domain.ParentKindPartition, "customers")
				setParents(&p.Tables[2], domain.ParentKindPartition, "orders")
			},
		},
		{
			name:   "外部キーの指す先のテーブルが無い（MySQL の FOREIGN_KEY_CHECKS = 0 の下で作ったもの）",
			modify: func(p *domain.SchemaParams) { p.Tables[0].Constraints[1].ReferencedTable = "clients" },
		},
		{
			name: "外部キーの側の列が重なる（FOREIGN KEY (a, a)）",
			modify: func(p *domain.SchemaParams) {
				fk := &p.Tables[0].Constraints[1]
				fk.Columns = []string{"customer_id", "customer_id"}
				fk.ReferencedColumns = []string{"id", "created_at"}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := domain.SchemaParams{Tables: validTables()}
			tt.modify(&p)

			if _, err := domain.NewSchema(p); err != nil {
				t.Errorf("NewSchema: %v", err)
			}
		})
	}
}

func TestNewSchemaAcceptsViews(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		kind    domain.TableKind
		indexes []domain.IndexParams
	}{
		{name: "ビュー", kind: domain.TableKindView},
		{
			name: "索引のあるマテリアライズドビュー",
			kind: domain.TableKindMaterializedView,
			indexes: []domain.IndexParams{
				{
					Name: "ix_v", Keys: []domain.IndexKeyParams{{Column: "id"}},
					Definition: "CREATE INDEX ix_v ON public.v USING btree (id)",
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s, err := domain.NewSchema(domain.SchemaParams{Tables: []domain.TableParams{{
				Namespace: "public", Name: "v", Kind: tt.kind, Definition: " SELECT 1 AS id;",
				Columns: []domain.ColumnParams{{Number: 1, Name: "id", Type: "integer"}},
				Indexes: tt.indexes,
			}}})
			if err != nil {
				t.Fatalf("NewSchema: %v", err)
			}

			if v := s.Tables()[0]; v.Kind() != tt.kind || v.Definition() != " SELECT 1 AS id;" {
				t.Errorf("view = %s %q", v.Kind(), v.Definition())
			}
		})
	}
}

func TestTableNameKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		a, b       domain.TableNameParams
		sameString bool
	}{
		{
			name:       "名前の「.」で、スキーマとの切れ目を取り違えない",
			a:          domain.TableNameParams{Namespace: "a", Name: "b.c"},
			b:          domain.TableNameParams{Namespace: "a.b", Name: "c"},
			sameString: true,
		},
		{
			name:       "スキーマの無い名前と、スキーマのある名前を取り違えない",
			a:          domain.TableNameParams{Name: "a.b"},
			b:          domain.TableNameParams{Namespace: "a", Name: "b"},
			sameString: true,
		},
		{
			name: "名前の「\"」で、切れ目を取り違えない",
			a:    domain.TableNameParams{Namespace: `a"."b`, Name: "c"},
			b:    domain.TableNameParams{Namespace: "a", Name: `b"."c`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			a, b := tableNameOf(t, tt.a), tableNameOf(t, tt.b)

			if a.Key() == b.Key() {
				t.Errorf("Key() = %q for both %+v and %+v", a.Key(), tt.a, tt.b)
			}

			if (a.String() == b.String()) != tt.sameString {
				t.Errorf("String() = %q, %q; want same = %v", a.String(), b.String(), tt.sameString)
			}
		})
	}
}

func TestTableNameLabel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		dialect   domain.Dialect
		namespace string
		table     string
		want      string
	}{
		{name: "public は省く", dialect: domain.DialectPostgres, namespace: "public", table: "orders", want: "orders"},
		{
			name:      "public 以外のスキーマは付ける",
			dialect:   domain.DialectPostgres,
			namespace: "audit",
			table:     "parent",
			want:      "audit.parent",
		},
		{
			name: "「.」のある名前は引用符で囲み、スキーマ audit の parent と混ざらない", dialect: domain.DialectPostgres,
			namespace: "public", table: "audit.parent", want: `"audit.parent"`,
		},
		{
			name: "「.」のあるスキーマも引用符で囲む", dialect: domain.DialectPostgres,
			namespace: "public.audit", table: "parent", want: `"public.audit".parent`,
		},
		{name: "大文字は囲まない", dialect: domain.DialectPostgres, namespace: "public", table: "User", want: "User"},
		{name: "キーワードは囲まない", dialect: domain.DialectPostgres, namespace: "public", table: "select", want: "select"},
		{name: "空白は囲まない", dialect: domain.DialectPostgres, namespace: "My Schema", table: "a b", want: "My Schema.a b"},
		{name: "引用符は囲んで重ねる", dialect: domain.DialectPostgres, namespace: "public", table: `a"b`, want: `"a""b"`},
		{name: "MySQL はスキーマが無く、名前だけ", dialect: domain.DialectMySQL, table: "orders", want: "orders"},
		{name: "MySQL の大文字は囲まない", dialect: domain.DialectMySQL, table: "User", want: "User"},
		{name: "MySQL の「.」のある名前は ` で囲む", dialect: domain.DialectMySQL, table: "a.b", want: "`a.b`"},
		{name: "MySQL の ` は囲んで重ねる", dialect: domain.DialectMySQL, table: "a`b", want: "`a``b`"},
		{name: "MySQL の \" は囲まない", dialect: domain.DialectMySQL, table: `a"b`, want: `a"b`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s, err := domain.NewSchema(domain.SchemaParams{Tables: []domain.TableParams{{
				Namespace: tt.namespace, Name: tt.table, Kind: domain.TableKindTable,
				Columns: []domain.ColumnParams{{Number: 1, Name: "id", Type: "integer"}},
			}}})
			if err != nil {
				t.Fatalf("NewSchema: %v", err)
			}

			if got := s.Tables()[0].Name().Label(tt.dialect); got != tt.want {
				t.Errorf("Label = %q, want %q", got, tt.want)
			}
		})
	}
}

// validTables は、customers と、customers を指す orders の 2 つのテーブル。テストごとに作り直して書き換える。
func validTables() []domain.TableParams {
	return []domain.TableParams{
		{
			Namespace: "public",
			Name:      "orders",
			Kind:      domain.TableKindTable,
			Comment:   "注文",
			Columns: []domain.ColumnParams{
				{Number: 3, Name: "status", Type: "text", NotNull: true, Comment: "注文の状態"},
				{Number: 1, Name: "id", Type: "bigint", NotNull: true},
				{Number: 2, Name: "customer_id", Type: "bigint"},
			},
			Constraints: []domain.ConstraintParams{
				{
					Name: "orders_pkey", Kind: domain.ConstraintKindPrimaryKey,
					Columns: []string{"id"}, Definition: "PRIMARY KEY (id)",
				},
				{
					Name:                "fk_orders_customer_id",
					Kind:                domain.ConstraintKindForeignKey,
					Columns:             []string{"customer_id"},
					ReferencedNamespace: "public",
					ReferencedTable:     "customers",
					ReferencedColumns:   []string{"id"},
					Definition:          "FOREIGN KEY (customer_id) REFERENCES customers(id)",
				},
			},
			Indexes: []domain.IndexParams{
				{
					Name:       "ix_orders_status",
					Partial:    true,
					Keys:       []domain.IndexKeyParams{{Column: "status"}, {Expression: "lower(status)"}},
					Definition: "CREATE INDEX ix_orders_status ON public.orders (status, lower(status)) WHERE x",
				},
			},
			Triggers: []domain.TriggerParams{
				{Name: "trg_orders", Definition: "CREATE TRIGGER trg_orders BEFORE UPDATE ON orders"},
			},
		},
		{
			Namespace: "public",
			Name:      "customers",
			Kind:      domain.TableKindTable,
			Columns: []domain.ColumnParams{
				{Number: 1, Name: "id", Type: "bigint", NotNull: true},
				{Number: 2, Name: "created_at", Type: "timestamp with time zone", Default: "now()"},
			},
		},
	}
}

// setParents は、tp の親を public スキーマの parents にする。
func setParents(tp *domain.TableParams, kind domain.ParentKind, parents ...string) {
	tp.ParentKind, tp.Parents = kind, nil
	for _, name := range parents {
		tp.Parents = append(tp.Parents, domain.TableNameParams{Namespace: "public", Name: name})
	}
}

// mark は、親から写したものの名前に * を付ける。
func mark(name string, inherited bool) string {
	if inherited {
		return name + "*"
	}

	return name
}

func names[T any](items []T, name func(T) string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, name(item))
	}

	return out
}

// tableNameOf は、p の名前のテーブルを 1 つ持つスキーマから、その名前を取り出す。
func tableNameOf(t *testing.T, p domain.TableNameParams) domain.TableName {
	t.Helper()

	s, err := domain.NewSchema(domain.SchemaParams{Tables: []domain.TableParams{{
		ID: 1, Namespace: p.Namespace, Name: p.Name, Kind: domain.TableKindTable,
		Columns: []domain.ColumnParams{{Number: 1, Name: "id", Type: "bigint"}},
	}}})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	return s.Tables()[0].Name()
}
