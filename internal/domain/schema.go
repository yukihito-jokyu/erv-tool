package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"
)

const (
	// maxIdentifierLength は、名前（スキーマ・テーブル・列・制約など）の文字数の上限。
	// PostgreSQL は 63 バイト、MySQL は 64 文字までなので、どちらも収まる 64 文字にする。
	maxIdentifierLength = 64
	// maxColumnNumber は、列の内部の番号の上限。PostgreSQL の attnum（int2）の最大。
	maxColumnNumber = 32767
)

// TableKind は、テーブルの種類。ビューも列を持つ箱として ER 図に出すので、テーブルと同じ型で持つ。
type TableKind string

const (
	// TableKindTable は、ふつうのテーブル（PostgreSQL のパーティションの親も含む）。
	TableKindTable TableKind = "table"
	// TableKindView は、ビュー。
	TableKindView TableKind = "view"
	// TableKindMaterializedView は、マテリアライズドビュー。
	TableKindMaterializedView TableKind = "materialized_view"
)

// ParentKind は、親のテーブルとのつながりの種類。親の無いテーブルでは空。
// 全体の ER 図と差分で、パーティションや継承の子を親にまとめるのに使う。
type ParentKind string

const (
	// ParentKindPartition は、パーティション（PARTITION OF）。親は 1 つ。
	ParentKindPartition ParentKind = "partition"
	// ParentKindInheritance は、継承（INHERITS）。親は 1 つ以上。
	ParentKindInheritance ParentKind = "inheritance"
)

// ConstraintKind は、制約の種類。NOT NULL は列の NotNull で持ち、制約にしない。
type ConstraintKind string

const (
	// ConstraintKindPrimaryKey は、主キー。
	ConstraintKindPrimaryKey ConstraintKind = "primary_key"
	// ConstraintKindUnique は、UNIQUE。
	ConstraintKindUnique ConstraintKind = "unique"
	// ConstraintKindForeignKey は、外部キー。
	ConstraintKindForeignKey ConstraintKind = "foreign_key"
	// ConstraintKindCheck は、CHECK。
	ConstraintKindCheck ConstraintKind = "check"
)

// TriggerState は、トリガーが動くかどうか（ALTER TABLE … ENABLE・DISABLE TRIGGER）。ゼロ値はふつうに動く（ENABLE）。
type TriggerState string

const (
	// TriggerStateEnabled は、ふつうに動くトリガー（ENABLE）。
	TriggerStateEnabled TriggerState = ""
	// TriggerStateDisabled は、動かないトリガー（DISABLE）。
	TriggerStateDisabled TriggerState = "disabled"
	// TriggerStateReplica は、レプリカとして動く接続でだけ動くトリガー（ENABLE REPLICA）。
	TriggerStateReplica TriggerState = "replica"
	// TriggerStateAlways は、いつも動くトリガー（ENABLE ALWAYS）。
	TriggerStateAlways TriggerState = "always"
)

// SchemaParams は NewSchema に渡す値。並び順は問わない。
type SchemaParams struct {
	Tables     []TableParams
	Enums      []EnumParams
	Sequences  []SequenceParams
	Functions  []FunctionParams
	Extensions []ExtensionParams
}

// TableParams は、テーブル 1 つの値。
type TableParams struct {
	// ID は、テーブルの内部の番号（PostgreSQL の oid）。名前を変えても変わらず、消して作り直すと変わる。
	// 持たない DB（MySQL）では 0。
	ID        uint32
	Namespace string
	Name      string
	Kind      TableKind
	Comment   string
	// Definition は、ビューの定義（SELECT 文）。テーブルでは空。
	Definition string
	// Parents は、親のテーブル。パーティションなら 1 つ、継承なら INHERITS に書いた順。親が無ければ空。
	Parents []TableNameParams
	// ParentKind は、親とのつながりの種類。親が無ければ空。
	ParentKind ParentKind
	// Collation は、テーブルの既定の照合順序（MySQL の TABLE_COLLATION）。読まない DB（PostgreSQL）とビューでは空。
	Collation string
	// Unlogged は、UNLOGGED のテーブル（PostgreSQL の relpersistence が u）か。テーブルだけが持ち、読まない DB（MySQL）では偽。
	Unlogged bool
	// PartitionBy は、MySQL のパーティションの分け方（RANGE (year(`d`)) など。サブパーティションがあれば
	// SUBPARTITION BY … まで）。パーティションの無いテーブルと、PostgreSQL（子のテーブルを Parents で持つ）では空。
	PartitionBy string
	// Partitions は、MySQL のパーティション。PartitionBy があるときだけ、1 つ以上ある。
	Partitions  []PartitionParams
	Columns     []ColumnParams
	Constraints []ConstraintParams
	Indexes     []IndexParams
	Triggers    []TriggerParams
}

// TableNameParams は、テーブルの名前の値。
type TableNameParams struct {
	Namespace string
	Name      string
}

// ColumnParams は、列 1 つの値。
type ColumnParams struct {
	// Number は、列の内部の番号（PostgreSQL の attnum）。名前を変えても型を変えても変わらない。
	Number int
	Name   string
	Type   string
	// NotNull は、検証した NOT NULL があるか。NOT VALID のままの NOT NULL では偽にする。
	NotNull bool
	// Default は、既定値の式。無ければ空。
	Default string
	Comment string
	// Inherited は、親（パーティション・継承）から写したものか。親の表を読まないときは偽にする。
	Inherited bool
	// Collation は、文字列の列の照合順序（MySQL の COLLATION_NAME）。文字列でない列と、読まない DB（PostgreSQL）では空。
	Collation string
	// Generation は、生成列の式と保存の仕方（GENERATED ALWAYS AS (…) STORED など）。生成列でなければ空。
	// 生成列は既定値を持たない。
	Generation string
	// Extra は、型・NULL・既定値・生成のほかの列の属性（MySQL の AUTO_INCREMENT・ON UPDATE …・INVISIBLE）を、
	// 空白でつないだもの。無ければ空。
	Extra string
}

// PartitionParams は、MySQL のパーティション 1 つの値。
type PartitionParams struct {
	Name string
	// Definition は、パーティションの範囲（VALUES LESS THAN (2000)・VALUES IN (1,2) など）と、サブパーティションの
	// 名前。HASH・KEY のパーティションでサブパーティションが無ければ空。
	Definition string
}

// ConstraintParams は、制約 1 つの値。
type ConstraintParams struct {
	Name string
	Kind ConstraintKind
	// Columns は、制約の列の名前。キーの順に並べる。CHECK では式が参照する列。
	Columns []string
	// ReferencedNamespace・ReferencedTable・ReferencedColumns は、外部キーが指す先。外部キーでなければ空。
	ReferencedNamespace string
	ReferencedTable     string
	ReferencedColumns   []string
	// Period は、外部キーの最後の列を PERIOD で結ぶか（PostgreSQL 18 の期間付きの外部キー）。範囲が重なる行を指すので、
	// 指す行と指される行が 1 つに決まらない。外部キーでなければ偽。
	Period bool
	// Unverified は、確かめられていない外部キーか（PostgreSQL の NOT VALID・NOT ENFORCED）。指す先の行が無い行が
	// あり得る。外部キーでなければ偽。
	Unverified bool
	// Definition は、制約の定義（PRIMARY KEY (id) など）。
	Definition string
	// Inherited は、親（パーティション・継承）から写したものか。親の表を読まないときは偽にする。
	Inherited bool
}

// IndexParams は、索引 1 つの値。制約（主キー・UNIQUE）が作る索引は、制約で表すので入れない。
type IndexParams struct {
	Name   string
	Unique bool
	// Partial は、WHERE の条件で行を絞った部分索引か。一意の部分索引は、条件に合う行の中でだけ一意になる。
	Partial bool
	// Keys は、キーの列か式。キーの順に並べる。INCLUDE の列は含めない。
	Keys       []IndexKeyParams
	Definition string
	// Inherited は、親（パーティション・継承）から写したものか。親の表を読まないときは偽にする。
	Inherited bool
}

// IndexKeyParams は、索引のキー 1 つの値。列か式のどちらか一方を持つ。
type IndexKeyParams struct {
	// Column は、キーの列の名前。式のキーでは空。
	Column string
	// Expression は、キーの式（lower(email) など）。列のキーでは空。
	Expression string
}

// TriggerParams は、トリガー 1 つの値。DB が内部で作るトリガー（外部キーのものなど）は入れない。
type TriggerParams struct {
	Name       string
	Definition string
	// State は、トリガーが動くかどうか。定義（CREATE TRIGGER 文）には出ないので、別に持つ。
	State TriggerState
}

// FunctionParams は、関数（とプロシージャ）1 つの値。
type FunctionParams struct {
	Namespace string
	Name      string
	// Arguments は、引数の型の並び（integer, text など）。同じ名前の関数を見分ける。
	Arguments  string
	Definition string
}

// EnumParams は、列挙型（CREATE TYPE … AS ENUM）1 つの値。
type EnumParams struct {
	Namespace string
	Name      string
	// Values は、値（ラベル）を、型の中の順（ADD VALUE … BEFORE で途中に入れたものも、その位置）に並べたもの。
	Values []string
}

// SequenceParams は、シーケンス 1 つの値。
type SequenceParams struct {
	// ID は、シーケンスの内部の番号（PostgreSQL の oid）。名前を変えても変わらず、消して作り直すと変わる。
	ID        uint32
	Namespace string
	Name      string
	// Definition は、型・開始・増分・最小・最大・キャッシュ・循環の定義（AS bigint START WITH 1 … など）。
	// 今の値（nextval・setval で進むもの）は含めない。
	Definition string
	// OwnedBy は、シーケンスを持つ列（serial・IDENTITY の列や、OWNED BY で付けた列）。持つ列が無ければゼロ値。
	OwnedBy SequenceOwnerParams
}

// SequenceOwnerParams は、シーケンスを持つ列。テーブルはスキーマ付きの名前。
type SequenceOwnerParams struct {
	Table  TableNameParams
	Column string
	// TableID は、持つ列のテーブルの内部の番号（PostgreSQL の oid）。ColumnNumber は、持つ列の内部の番号（attnum）。
	// 名前を変えても変わらない。erv がテーブルとして読まないテーブル（外部テーブル）の列でも入る。持たない DB では 0。
	TableID      uint32
	ColumnNumber int
}

// ExtensionParams は、拡張 1 つの値。
type ExtensionParams struct {
	Name      string
	Version   string
	Namespace string
}

// Schema は、ある時点の DB のスキーマ。システムのスキーマのものは含まない。
// 並びは決まった順（名前のバイト順、列は内部の番号の順）にそろえてあり、同じスキーマからは同じ値になる。
type Schema struct {
	tables     []Table
	enums      []Enum
	sequences  []Sequence
	functions  []Function
	extensions []Extension
}

// TableName は、テーブルの名前。スキーマ（名前空間）と名前の組で、テーブルを見分ける。
// DB の中にスキーマの無い DB（MySQL）では、スキーマは空。
type TableName struct {
	namespace string
	name      string
}

// Table は、テーブルかビュー 1 つ。
type Table struct {
	id          uint32
	name        TableName
	kind        TableKind
	comment     string
	definition  string
	parents     []TableName
	parentKind  ParentKind
	collation   string
	unlogged    bool
	partitionBy string
	partitions  []Partition
	columns     []Column
	constraints []Constraint
	indexes     []Index
	triggers    []Trigger
}

// Column は列 1 つ。
type Column struct {
	number       int
	name         string
	dataType     string
	notNull      bool
	defaultValue string
	comment      string
	inherited    bool
	collation    string
	generation   string
	extra        string
}

// Partition は MySQL のパーティション 1 つ。
type Partition struct {
	name       string
	definition string
}

// Constraint は制約 1 つ。
type Constraint struct {
	name              string
	kind              ConstraintKind
	columns           []string
	referencedTable   TableName
	referencedColumns []string
	period            bool
	unverified        bool
	definition        string
	inherited         bool
}

// Index は索引 1 つ。
type Index struct {
	name       string
	unique     bool
	partial    bool
	keys       []IndexKey
	definition string
	inherited  bool
}

// IndexKey は索引のキー 1 つ。列か式のどちらか一方を持つ。
type IndexKey struct {
	column     string
	expression string
}

// Trigger はトリガー 1 つ。
type Trigger struct {
	name       string
	definition string
	state      TriggerState
}

// Enum は列挙型 1 つ。
type Enum struct {
	namespace string
	name      string
	values    []string
}

// Sequence はシーケンス 1 つ。
type Sequence struct {
	id          uint32
	namespace   string
	name        string
	definition  string
	ownerTable  TableName
	ownerColumn string
	ownerID     columnID
}

type columnID struct {
	table  uint32
	number int
}

// Function は関数 1 つ。
type Function struct {
	namespace  string
	name       string
	arguments  string
	definition string
}

// Extension は拡張 1 つ。
type Extension struct {
	name      string
	version   string
	namespace string
}

// NewSchema は値を検証し、決まった順に並べて Schema を作る。誤りには、どのテーブル・列のものかを付ける。
func NewSchema(p SchemaParams) (Schema, error) {
	tables := make([]Table, 0, len(p.Tables))
	for _, tp := range p.Tables {
		t, err := newTable(tp)
		if err != nil {
			return Schema{}, err
		}

		tables = append(tables, t)
	}

	slices.SortFunc(tables, func(a, b Table) int { return a.name.compare(b.name) })

	if err := validateTables(tables); err != nil {
		return Schema{}, err
	}

	enums, err := newEnums(p.Enums)
	if err != nil {
		return Schema{}, err
	}

	sequences, err := newSequences(p.Sequences)
	if err != nil {
		return Schema{}, err
	}

	functions, err := newFunctions(p.Functions)
	if err != nil {
		return Schema{}, err
	}

	extensions, err := newExtensions(p.Extensions)
	if err != nil {
		return Schema{}, err
	}

	return Schema{tables: tables, enums: enums, sequences: sequences, functions: functions, extensions: extensions}, nil
}

// Tables は、テーブルとビューを名前の順に返す。
func (s Schema) Tables() []Table {
	return slices.Clone(s.tables)
}

// Enums は、列挙型をスキーマと名前の順に返す。
func (s Schema) Enums() []Enum {
	return slices.Clone(s.enums)
}

// Sequences は、シーケンスをスキーマと名前の順に返す。
func (s Schema) Sequences() []Sequence {
	return slices.Clone(s.sequences)
}

// Functions は、関数を名前と引数の順に返す。
func (s Schema) Functions() []Function {
	return slices.Clone(s.functions)
}

// Extensions は、拡張を名前の順に返す。
func (s Schema) Extensions() []Extension {
	return slices.Clone(s.extensions)
}

// Namespace はスキーマ（名前空間）の名前を返す。MySQL では空。
func (n TableName) Namespace() string {
	return n.namespace
}

// Name はテーブルの名前を返す。
func (n TableName) Name() string {
	return n.name
}

// String は「<スキーマ>.<名前>」を返す。スキーマが空なら名前だけを返す。
func (n TableName) String() string {
	return qualify(n.namespace, n.name)
}

// Key は、スキーマと名前を 1 つずつ引用符で囲んで「.」でつないだもの（"<スキーマ>"."<名前>"）を返す。
// String と違い、名前に「.」があっても、別のテーブルと同じ文字列にならない。テーブルを見分ける ID に使う。
func (n TableName) Key() string {
	return strconv.Quote(n.namespace) + "." + strconv.Quote(n.name)
}

// Label は、画面に出す名前を返す。PostgreSQL の既定の public と、空のスキーマ（MySQL）は省く。スキーマと名前は、
// 変更の前後の値と同じく、そのまま書けない部分だけを引用符で囲むので、名前に「.」があっても別のテーブルと同じにならない。
func (n TableName) Label(dialect Dialect) string {
	namespace := n.namespace
	if namespace == "public" {
		namespace = ""
	}

	return newNameStyle(dialect).qualifiedName(namespace, n.name)
}

func qualify(namespace, name string) string {
	if namespace == "" {
		return name
	}

	return namespace + "." + name
}

// Name は名前を返す。
func (t Table) Name() TableName {
	return t.name
}

// Kind は種類を返す。
func (t Table) Kind() TableKind {
	return t.kind
}

// Comment はコメントを返す。無ければ空。
func (t Table) Comment() string {
	return t.comment
}

// Definition はビューの定義を返す。テーブルでは空。
func (t Table) Definition() string {
	return t.definition
}

// Parents は親のテーブルを返す。パーティションなら 1 つ、継承なら INHERITS に書いた順。親が無ければ空。
func (t Table) Parents() []TableName {
	return slices.Clone(t.parents)
}

// ParentKind は、親とのつながりの種類を返す。親が無ければ空。
func (t Table) ParentKind() ParentKind {
	return t.parentKind
}

// Collation は、テーブルの既定の照合順序を返す。読まない DB とビューでは空。
func (t Table) Collation() string {
	return t.collation
}

// Unlogged は、UNLOGGED のテーブルかを返す。テーブルでないものと、読まない DB では偽。
func (t Table) Unlogged() bool {
	return t.unlogged
}

// PartitionBy は、MySQL のパーティションの分け方を返す。パーティションの無いテーブルでは空。
func (t Table) PartitionBy() string {
	return t.partitionBy
}

// Partitions は、MySQL のパーティションを、テーブルの中の順に返す。
func (t Table) Partitions() []Partition {
	return slices.Clone(t.partitions)
}

// Columns は列を内部の番号の順に返す。
func (t Table) Columns() []Column {
	return slices.Clone(t.columns)
}

// Constraints は制約を名前の順に返す。
func (t Table) Constraints() []Constraint {
	return slices.Clone(t.constraints)
}

// Indexes は索引を名前の順に返す。
func (t Table) Indexes() []Index {
	return slices.Clone(t.indexes)
}

// Triggers はトリガーを名前の順に返す。
func (t Table) Triggers() []Trigger {
	return slices.Clone(t.triggers)
}

// Number は列の内部の番号を返す。名前を変えても型を変えても変わらないので、名前の変更を追うのに使う。
// 消した列の番号は詰めないので、飛ぶことがある。
func (c Column) Number() int {
	return c.number
}

// Name は名前を返す。
func (c Column) Name() string {
	return c.name
}

// Type は型を返す（PostgreSQL では format_type の形。character varying(100)・timestamp with time zone など）。
func (c Column) Type() string {
	return c.dataType
}

// NotNull は、検証した NOT NULL があるかを返す。NOT VALID のままの NOT NULL では偽。
func (c Column) NotNull() bool {
	return c.notNull
}

// Default は既定値の式を返す。無ければ空。
func (c Column) Default() string {
	return c.defaultValue
}

// Comment はコメントを返す。無ければ空。
func (c Column) Comment() string {
	return c.comment
}

// Inherited は、親（パーティション・継承）から写したものかを返す。親の表を読まないときは偽。
func (c Column) Inherited() bool {
	return c.inherited
}

// Collation は、文字列の列の照合順序を返す。文字列でない列と、読まない DB では空。
func (c Column) Collation() string {
	return c.collation
}

// Generation は、生成列の式と保存の仕方を返す。生成列でなければ空。
func (c Column) Generation() string {
	return c.generation
}

// Extra は、型・NULL・既定値・生成のほかの列の属性（AUTO_INCREMENT など）を返す。無ければ空。
func (c Column) Extra() string {
	return c.extra
}

// Name は名前を返す。
func (p Partition) Name() string {
	return p.name
}

// Definition は、パーティションの範囲とサブパーティションの名前を返す。
func (p Partition) Definition() string {
	return p.definition
}

// Name は名前を返す。
func (c Constraint) Name() string {
	return c.name
}

// Kind は種類を返す。
func (c Constraint) Kind() ConstraintKind {
	return c.kind
}

// Columns は列の名前をキーの順に返す。
func (c Constraint) Columns() []string {
	return slices.Clone(c.columns)
}

// ReferencedTable は外部キーが指すテーブルを返す。外部キーでなければゼロ値。
func (c Constraint) ReferencedTable() TableName {
	return c.referencedTable
}

// ReferencedColumns は外部キーが指す列の名前を、Columns と対になる順に返す。外部キーでなければ空。
func (c Constraint) ReferencedColumns() []string {
	return slices.Clone(c.referencedColumns)
}

// Period は、外部キーの最後の列を PERIOD で結ぶか（期間付きの外部キー）を返す。外部キーでなければ偽。
func (c Constraint) Period() bool {
	return c.period
}

// Unverified は、確かめられていない外部キー（NOT VALID・NOT ENFORCED）かを返す。外部キーでなければ偽。
func (c Constraint) Unverified() bool {
	return c.unverified
}

// Definition は定義を返す。
func (c Constraint) Definition() string {
	return c.definition
}

// Inherited は、親（パーティション・継承）から写したものかを返す。親の表を読まないときは偽。
func (c Constraint) Inherited() bool {
	return c.inherited
}

// Name は名前を返す。
func (i Index) Name() string {
	return i.name
}

// Unique は一意の索引かを返す。
func (i Index) Unique() bool {
	return i.unique
}

// Partial は、WHERE の条件で行を絞った部分索引かを返す。一意の部分索引は、条件に合う行の中でだけ一意になる。
func (i Index) Partial() bool {
	return i.partial
}

// Keys はキーをキーの順に返す。
func (i Index) Keys() []IndexKey {
	return slices.Clone(i.keys)
}

// Definition は定義（CREATE INDEX 文）を返す。
func (i Index) Definition() string {
	return i.definition
}

// Inherited は、親（パーティション・継承）から写したものかを返す。親の表を読まないときは偽。
func (i Index) Inherited() bool {
	return i.inherited
}

// Column はキーの列の名前を返す。式のキーでは空。列の名前は、引用符を付けない Column.Name と同じ形。
func (k IndexKey) Column() string {
	return k.column
}

// Expression はキーの式を返す。列のキーでは空。
func (k IndexKey) Expression() string {
	return k.expression
}

// Name は名前を返す。
func (t Trigger) Name() string {
	return t.name
}

// Definition は定義（CREATE TRIGGER 文）を返す。
func (t Trigger) Definition() string {
	return t.definition
}

// State は、トリガーが動くかどうかを返す。
func (t Trigger) State() TriggerState {
	return t.state
}

// Namespace はスキーマ（名前空間）の名前を返す。
func (e Enum) Namespace() string {
	return e.namespace
}

// Name は名前を返す。
func (e Enum) Name() string {
	return e.name
}

// Values は値（ラベル）を型の中の順に返す。
func (e Enum) Values() []string {
	return slices.Clone(e.values)
}

// Namespace はスキーマ（名前空間）の名前を返す。
func (q Sequence) Namespace() string {
	return q.namespace
}

// Name は名前を返す。
func (q Sequence) Name() string {
	return q.name
}

// Definition は定義（型・開始・増分・最小・最大・キャッシュ・循環）を返す。
func (q Sequence) Definition() string {
	return q.definition
}

// OwnerTable は、シーケンスを持つ列のテーブルを返す。持つ列が無ければゼロ値。
func (q Sequence) OwnerTable() TableName {
	return q.ownerTable
}

// OwnerColumn は、シーケンスを持つ列の名前を返す。持つ列が無ければ空。
func (q Sequence) OwnerColumn() string {
	return q.ownerColumn
}

// Namespace はスキーマ（名前空間）の名前を返す。
func (f Function) Namespace() string {
	return f.namespace
}

// Name は名前を返す。
func (f Function) Name() string {
	return f.name
}

// Arguments は引数の型の並びを返す。
func (f Function) Arguments() string {
	return f.arguments
}

// Definition は定義（CREATE FUNCTION 文）を返す。
func (f Function) Definition() string {
	return f.definition
}

// Name は名前を返す。
func (e Extension) Name() string {
	return e.name
}

// Version は版を返す。
func (e Extension) Version() string {
	return e.version
}

// Namespace は、拡張のものを入れたスキーマ（名前空間）の名前を返す。
func (e Extension) Namespace() string {
	return e.namespace
}

func (n TableName) compare(o TableName) int {
	return cmp.Or(cmp.Compare(n.namespace, o.namespace), cmp.Compare(n.name, o.name))
}

func (n TableName) isZero() bool {
	return n == TableName{}
}

func (t Table) column(name string) (Column, bool) {
	i := slices.IndexFunc(t.columns, func(c Column) bool { return c.name == name })
	if i < 0 {
		return Column{}, false
	}

	return t.columns[i], true
}

func newTableName(namespace, name string) (TableName, error) {
	if err := validateNamespace(namespace); err != nil {
		return TableName{}, fmt.Errorf("namespace %q: %w", namespace, err)
	}

	if err := validateIdentifier(name); err != nil {
		return TableName{}, fmt.Errorf("table %q: %w", name, err)
	}

	return TableName{namespace: namespace, name: name}, nil
}

func newTable(p TableParams) (Table, error) {
	name, err := newTableName(p.Namespace, p.Name)
	if err != nil {
		return Table{}, err
	}

	t, err := buildTable(name, p)
	if err != nil {
		return Table{}, fmt.Errorf("table %s: %w", name, err)
	}

	return t, nil
}

func buildTable(name TableName, p TableParams) (Table, error) {
	t := Table{
		id: p.ID, name: name, kind: p.Kind, comment: p.Comment, definition: p.Definition,
		collation: p.Collation, unlogged: p.Unlogged, partitionBy: p.PartitionBy,
	}

	err := validateUTF8(
		textField{"comment", p.Comment}, textField{definitionField, p.Definition},
		textField{collationField, p.Collation}, textField{"partition by", p.PartitionBy},
	)
	if err != nil {
		return Table{}, err
	}

	if t.partitions, err = t.newPartitions(p.Partitions); err != nil {
		return Table{}, err
	}

	if err = t.validateKind(len(p.Constraints), len(p.Indexes)); err != nil {
		return Table{}, err
	}

	if t.parents, t.parentKind, err = t.newParents(p.Parents, p.ParentKind); err != nil {
		return Table{}, err
	}

	if t.columns, err = newColumns(p.Columns); err != nil {
		return Table{}, err
	}

	t.constraints, err = newSortedByName(
		"constraint",
		p.Constraints,
		ConstraintParams.name,
		t.newConstraint,
		Constraint.Name,
	)
	if err != nil {
		return Table{}, err
	}

	if t.indexes, err = newSortedByName("index", p.Indexes, IndexParams.name, t.newIndex, Index.Name); err != nil {
		return Table{}, err
	}

	if t.triggers, err = newTriggers(p.Triggers); err != nil {
		return Table{}, err
	}

	if err := t.validateInherited(); err != nil {
		return Table{}, err
	}

	return t, nil
}

func (t Table) newPartitions(ps []PartitionParams) ([]Partition, error) {
	if (t.partitionBy == "") != (len(ps) == 0) || (len(ps) > 0 && t.kind != TableKindTable) {
		return nil, fmt.Errorf("%w: %q with %d partitions", ErrSchemaPartitionsInvalid, t.partitionBy, len(ps))
	}

	partitions := make([]Partition, 0, len(ps))
	for _, p := range ps {
		if err := validateIdentifier(p.Name); err != nil {
			return nil, fmt.Errorf("partition %q: %w", p.Name, err)
		}

		if err := validateUTF8(textField{definitionField, p.Definition}); err != nil {
			return nil, fmt.Errorf("partition %q: %w", p.Name, err)
		}

		partitions = append(partitions, Partition{name: p.Name, definition: p.Definition})
	}

	if err := noDuplicate(partitions, Partition.Name); err != nil {
		return nil, fmt.Errorf("partition %w", err)
	}

	return partitions, nil
}

// validateInherited は、親の無いテーブルに、親から写した列・制約・索引が無いかを確かめる。
func (t Table) validateInherited() error {
	if len(t.parents) > 0 {
		return nil
	}

	if i := slices.IndexFunc(t.columns, Column.Inherited); i >= 0 {
		return fmt.Errorf("column %s: %w", t.columns[i].name, ErrSchemaInheritedWithoutParent)
	}

	if i := slices.IndexFunc(t.constraints, Constraint.Inherited); i >= 0 {
		return fmt.Errorf("constraint %s: %w", t.constraints[i].name, ErrSchemaInheritedWithoutParent)
	}

	if i := slices.IndexFunc(t.indexes, Index.Inherited); i >= 0 {
		return fmt.Errorf("index %s: %w", t.indexes[i].name, ErrSchemaInheritedWithoutParent)
	}

	return nil
}

// validateKind は、種類と、定義・制約・索引の有無が合っているかを確かめる。
func (t Table) validateKind(constraints, indexes int) error {
	switch t.kind {
	case TableKindTable:
		if t.definition != "" {
			return ErrSchemaTableHasDefinition
		}

	case TableKindView, TableKindMaterializedView:
		if t.definition == "" {
			return ErrSchemaViewDefinitionRequired
		}

		if constraints > 0 || (t.kind == TableKindView && indexes > 0) {
			return ErrSchemaViewHasKeys
		}

		if t.unlogged {
			return ErrSchemaUnloggedNotTable
		}

	default:
		return fmt.Errorf("%w: %q", ErrSchemaTableKindInvalid, t.kind)
	}

	return nil
}

// newParents は、親の数が、つながりの種類と合っているかを確かめる。親を持てるのはテーブルだけ。
func (t Table) newParents(ps []TableNameParams, kind ParentKind) ([]TableName, ParentKind, error) {
	var valid bool

	switch kind {
	case "":
		valid = len(ps) == 0
	case ParentKindPartition:
		valid = len(ps) == 1
	case ParentKindInheritance:
		valid = len(ps) > 0
	}

	if !valid || (len(ps) > 0 && t.kind != TableKindTable) {
		return nil, "", fmt.Errorf("%w: %q with %d parents", ErrSchemaParentsInvalid, kind, len(ps))
	}

	parents := make([]TableName, 0, len(ps))
	for _, p := range ps {
		name, err := newTableName(p.Namespace, p.Name)
		if err != nil {
			return nil, "", fmt.Errorf("parent: %w", err)
		}

		parents = append(parents, name)
	}

	if err := noDuplicate(parents, func(n TableName) TableName { return n }); err != nil {
		return nil, "", fmt.Errorf("parent %w", err)
	}

	return parents, kind, nil
}

func newColumns(ps []ColumnParams) ([]Column, error) {
	columns := make([]Column, 0, len(ps))
	for _, p := range ps {
		c, err := newColumn(p)
		if err != nil {
			return nil, err
		}

		columns = append(columns, c)
	}

	slices.SortFunc(columns, func(a, b Column) int { return cmp.Compare(a.number, b.number) })

	for i := 1; i < len(columns); i++ {
		if columns[i].number == columns[i-1].number {
			return nil, fmt.Errorf("column %s: %w", columns[i].name, ErrSchemaColumnNumberDuplicate)
		}
	}

	if err := noDuplicate(columns, Column.Name); err != nil {
		return nil, fmt.Errorf("column %w", err)
	}

	return columns, nil
}

func newColumn(p ColumnParams) (Column, error) {
	if err := validateIdentifier(p.Name); err != nil {
		return Column{}, fmt.Errorf("column %q: %w", p.Name, err)
	}

	if p.Number < 1 || p.Number > maxColumnNumber {
		return Column{}, fmt.Errorf("column %s: %w", p.Name, ErrSchemaColumnNumberOutOfRange)
	}

	if p.Type == "" {
		return Column{}, fmt.Errorf("column %s: %w", p.Name, ErrSchemaColumnTypeRequired)
	}

	err := validateUTF8(
		textField{"type", p.Type}, textField{"default", p.Default}, textField{"comment", p.Comment},
		textField{collationField, p.Collation}, textField{"generation", p.Generation}, textField{"extra", p.Extra},
	)
	if err != nil {
		return Column{}, fmt.Errorf("column %s: %w", p.Name, err)
	}

	if p.Generation != "" && p.Default != "" {
		return Column{}, fmt.Errorf("column %s: %w", p.Name, ErrSchemaColumnGeneratedWithDefault)
	}

	return Column{
		number: p.Number, name: p.Name, dataType: p.Type, notNull: p.NotNull,
		defaultValue: p.Default, comment: p.Comment, inherited: p.Inherited,
		collation: p.Collation, generation: p.Generation, extra: p.Extra,
	}, nil
}

// newSortedByName は、ps のそれぞれを build で作り、名前の順に並べて、同じ名前が無いかを確かめる。
// 誤りには、kind と、どの値のものかの名前を付ける。
func newSortedByName[P, T any](
	kind string, ps []P, paramName func(P) string, build func(P) (T, error), name func(T) string,
) ([]T, error) {
	items := make([]T, 0, len(ps))
	for _, p := range ps {
		item, err := build(p)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", kind, paramName(p), err)
		}

		items = append(items, item)
	}

	slices.SortFunc(items, func(a, b T) int { return cmp.Compare(name(a), name(b)) })

	if err := noDuplicate(items, name); err != nil {
		return nil, fmt.Errorf("%s %w", kind, err)
	}

	return items, nil
}

func (p ConstraintParams) name() string {
	return p.Name
}

func (p IndexParams) name() string {
	return p.Name
}

func (t Table) newConstraint(p ConstraintParams) (Constraint, error) {
	if err := validateIdentifier(p.Name); err != nil {
		return Constraint{}, err
	}

	if p.Definition == "" {
		return Constraint{}, ErrSchemaDefinitionRequired
	}

	if err := validateUTF8(textField{definitionField, p.Definition}); err != nil {
		return Constraint{}, err
	}

	if err := validateConstraintKeys(p); err != nil {
		return Constraint{}, err
	}

	for _, name := range p.Columns {
		if _, ok := t.column(name); !ok {
			return Constraint{}, fmt.Errorf("%w: %q", ErrSchemaColumnNotFound, name)
		}
	}

	c := Constraint{
		name: p.Name, kind: p.Kind, columns: slices.Clone(p.Columns),
		referencedColumns: slices.Clone(p.ReferencedColumns), period: p.Period, unverified: p.Unverified,
		definition: p.Definition, inherited: p.Inherited,
	}

	if p.Kind == ConstraintKindForeignKey {
		ref, err := newTableName(p.ReferencedNamespace, p.ReferencedTable)
		if err != nil {
			return Constraint{}, fmt.Errorf("references: %w", err)
		}

		c.referencedTable = ref
	}

	return c, nil
}

// validateConstraintKeys は、種類と、列・指す先の有無が合っているかを確かめる。
func validateConstraintKeys(p ConstraintParams) error {
	switch p.Kind {
	case ConstraintKindPrimaryKey, ConstraintKindUnique, ConstraintKindForeignKey:
		if len(p.Columns) == 0 {
			return ErrSchemaConstraintColumnsRequired
		}

	case ConstraintKindCheck:
	default:
		return fmt.Errorf("%w: %q", ErrSchemaConstraintKindInvalid, p.Kind)
	}

	isForeignKey := p.Kind == ConstraintKindForeignKey

	// 外部キーの側は、FOREIGN KEY (a, a) REFERENCES p (x, y) のように同じ列を 2 度使える。
	if !isForeignKey {
		if err := noDuplicate(p.Columns, func(s string) string { return s }); err != nil {
			return fmt.Errorf("column %w", err)
		}
	}

	hasReference := p.ReferencedNamespace != "" || p.ReferencedTable != "" || len(p.ReferencedColumns) > 0 ||
		p.Period ||
		p.Unverified

	if isForeignKey && len(p.ReferencedColumns) != len(p.Columns) {
		return ErrSchemaForeignKeyColumnsMismatch
	}

	if !isForeignKey && hasReference {
		return ErrSchemaReferenceNotForeignKey
	}

	return nil
}

func (t Table) newIndex(p IndexParams) (Index, error) {
	if err := validateIdentifier(p.Name); err != nil {
		return Index{}, err
	}

	if len(p.Keys) == 0 {
		return Index{}, ErrSchemaIndexColumnsRequired
	}

	if p.Definition == "" {
		return Index{}, ErrSchemaDefinitionRequired
	}

	if err := validateUTF8(textField{definitionField, p.Definition}); err != nil {
		return Index{}, err
	}

	keys := make([]IndexKey, 0, len(p.Keys))
	for _, k := range p.Keys {
		if (k.Column == "") == (k.Expression == "") {
			return Index{}, ErrSchemaIndexKeyInvalid
		}

		if err := validateUTF8(textField{"expression", k.Expression}); err != nil {
			return Index{}, err
		}

		if _, ok := t.column(k.Column); k.Column != "" && !ok {
			return Index{}, fmt.Errorf("%w: %q", ErrSchemaColumnNotFound, k.Column)
		}

		keys = append(keys, IndexKey{column: k.Column, expression: k.Expression})
	}

	return Index{
		name:       p.Name,
		unique:     p.Unique,
		partial:    p.Partial,
		keys:       keys,
		definition: p.Definition,
		inherited:  p.Inherited,
	}, nil
}

func newTriggers(ps []TriggerParams) ([]Trigger, error) {
	triggers := make([]Trigger, 0, len(ps))
	for _, p := range ps {
		if err := validateIdentifier(p.Name); err != nil {
			return nil, fmt.Errorf("trigger %q: %w", p.Name, err)
		}

		if p.Definition == "" {
			return nil, fmt.Errorf("trigger %s: %w", p.Name, ErrSchemaDefinitionRequired)
		}

		if err := validateUTF8(textField{definitionField, p.Definition}); err != nil {
			return nil, fmt.Errorf("trigger %s: %w", p.Name, err)
		}

		if _, ok := triggerStateSQL[p.State]; !ok {
			return nil, fmt.Errorf("trigger %s: %w: %q", p.Name, ErrSchemaTriggerStateInvalid, p.State)
		}

		triggers = append(triggers, Trigger{name: p.Name, definition: p.Definition, state: p.State})
	}

	slices.SortFunc(triggers, func(a, b Trigger) int { return cmp.Compare(a.name, b.name) })

	if err := noDuplicate(triggers, Trigger.Name); err != nil {
		return nil, fmt.Errorf("trigger %w", err)
	}

	return triggers, nil
}

// validateTables は、名前の順に並んだ tables に同じ名前が無く、親のテーブルと、外部キーの指す先のテーブルと列があり、
// 親のつながりが PostgreSQL で作れる形かを確かめる。
func validateTables(tables []Table) error {
	for i := 1; i < len(tables); i++ {
		if tables[i].name == tables[i-1].name {
			return fmt.Errorf("table %s: %w", tables[i].name, ErrSchemaNameDuplicate)
		}
	}

	byName := make(map[TableName]Table, len(tables))
	for _, t := range tables {
		byName[t.name] = t
	}

	for _, t := range tables {
		if err := t.validateLinks(byName); err != nil {
			return fmt.Errorf("table %s: %w", t.name, err)
		}
	}

	if err := validateParentKinds(tables); err != nil {
		return err
	}

	return validateNoParentCycle(tables, byName)
}

// validateParentKinds は、同じ親に、パーティションの子と継承の子が混ざらないかを確かめる。PostgreSQL では作れない。
func validateParentKinds(tables []Table) error {
	childKind := map[TableName]ParentKind{}

	for _, t := range tables {
		for _, parent := range t.parents {
			if kind, ok := childKind[parent]; ok && kind != t.parentKind {
				return fmt.Errorf("table %s: %w", parent, ErrSchemaParentKindMixed)
			}

			childKind[parent] = t.parentKind
		}
	}

	return nil
}

// validateNoParentCycle は、親をたどって自分に戻る輪が無いかを確かめる。PostgreSQL では作れない。
// 2 つの親が同じ親を持つ形（ひし形の継承）は輪ではないので通す。
func validateNoParentCycle(tables []Table, byName map[TableName]Table) error {
	const (
		visiting = 1
		visited  = 2
	)

	state := make(map[TableName]int, len(tables))

	var visit func(name TableName) error

	visit = func(name TableName) error {
		switch state[name] {
		case visiting:
			return fmt.Errorf("table %s: %w", name, ErrSchemaParentCycle)
		case visited:
			return nil
		}

		state[name] = visiting

		for _, parent := range byName[name].parents {
			if err := visit(parent); err != nil {
				return err
			}
		}

		state[name] = visited

		return nil
	}

	for _, t := range tables {
		if err := visit(t.name); err != nil {
			return err
		}
	}

	return nil
}

func (t Table) validateLinks(byName map[TableName]Table) error {
	for _, parent := range t.parents {
		if p, ok := byName[parent]; !ok || p.kind != TableKindTable {
			return fmt.Errorf("%w: %s", ErrSchemaParentNotFound, parent)
		}
	}

	for _, c := range t.constraints {
		if c.referencedTable.isZero() {
			continue
		}

		if err := validateReference(byName, c); err != nil {
			return fmt.Errorf("constraint %s: %w", c.name, err)
		}
	}

	return nil
}

// 指す先のテーブルが無い外部キーは、MySQL が FOREIGN_KEY_CHECKS = 0 の下で作れるので、誤りにしない。
func validateReference(byName map[TableName]Table, c Constraint) error {
	ref, ok := byName[c.referencedTable]
	if !ok {
		return nil
	}

	for _, name := range c.referencedColumns {
		if _, ok := ref.column(name); !ok {
			return fmt.Errorf("%w: %s.%s", ErrSchemaColumnNotFound, c.referencedTable, name)
		}
	}

	return nil
}

var triggerStateSQL = map[TriggerState]string{
	TriggerStateEnabled:  "ENABLE",
	TriggerStateDisabled: "DISABLE",
	TriggerStateReplica:  "ENABLE REPLICA",
	TriggerStateAlways:   "ENABLE ALWAYS",
}

// newEnums は列挙型を作る。値の無い列挙型と、空の値も PostgreSQL で作れるので、断らない。値の順はそのまま持つ。
func newEnums(ps []EnumParams) ([]Enum, error) {
	enums := make([]Enum, 0, len(ps))
	for _, p := range ps {
		if err := validateQualifiedName(p.Namespace, p.Name); err != nil {
			return nil, fmt.Errorf("enum %q: %w", p.Name, err)
		}

		name := qualify(p.Namespace, p.Name)

		for _, v := range p.Values {
			if err := validateUTF8(textField{"value", v}); err != nil {
				return nil, fmt.Errorf("enum %s: %w", name, err)
			}
		}

		if err := noDuplicate(p.Values, func(v string) string { return v }); err != nil {
			return nil, fmt.Errorf("enum %s: value %w", name, err)
		}

		enums = append(enums, Enum{namespace: p.Namespace, name: p.Name, values: slices.Clone(p.Values)})
	}

	return sortedByQualifiedName("enum", enums, func(e Enum) [2]string { return [2]string{e.namespace, e.name} })
}

func newSequences(ps []SequenceParams) ([]Sequence, error) {
	sequences := make([]Sequence, 0, len(ps))
	for _, p := range ps {
		if err := validateQualifiedName(p.Namespace, p.Name); err != nil {
			return nil, fmt.Errorf("sequence %q: %w", p.Name, err)
		}

		name := qualify(p.Namespace, p.Name)

		if p.Definition == "" {
			return nil, fmt.Errorf("sequence %s: %w", name, ErrSchemaDefinitionRequired)
		}

		if err := validateUTF8(textField{definitionField, p.Definition}); err != nil {
			return nil, fmt.Errorf("sequence %s: %w", name, err)
		}

		q := Sequence{id: p.ID, namespace: p.Namespace, name: p.Name, definition: p.Definition}
		if o := p.OwnedBy; o != (SequenceOwnerParams{}) {
			var err error
			if q, err = sequenceOwnedBy(q, o); err != nil {
				return nil, fmt.Errorf("sequence %s: %w", name, err)
			}
		}

		sequences = append(sequences, q)
	}

	return sortedByQualifiedName("sequence", sequences, func(q Sequence) [2]string {
		return [2]string{q.namespace, q.name}
	})
}

func sequenceOwnedBy(q Sequence, o SequenceOwnerParams) (Sequence, error) {
	table, err := newTableName(o.Table.Namespace, o.Table.Name)
	if err != nil {
		return Sequence{}, fmt.Errorf("owner %w", err)
	}

	if err = validateIdentifier(o.Column); err != nil {
		return Sequence{}, fmt.Errorf("owner column %q: %w", o.Column, err)
	}

	id, err := newColumnID(o.TableID, o.ColumnNumber)
	if err != nil {
		return Sequence{}, fmt.Errorf("owner column %q: %w", o.Column, err)
	}

	q.ownerTable, q.ownerColumn, q.ownerID = table, o.Column, id

	return q, nil
}

func newColumnID(table uint32, number int) (columnID, error) {
	id := columnID{table: table, number: number}
	if id == (columnID{}) {
		return id, nil
	}

	if number < 1 || number > maxColumnNumber {
		return columnID{}, ErrSchemaColumnNumberOutOfRange
	}

	return id, nil
}

func sortedByQualifiedName[T any](kind string, items []T, key func(T) [2]string) ([]T, error) {
	slices.SortFunc(items, func(a, b T) int {
		ka, kb := key(a), key(b)

		return cmp.Or(cmp.Compare(ka[0], kb[0]), cmp.Compare(ka[1], kb[1]))
	})

	if err := noDuplicate(items, key); err != nil {
		return nil, fmt.Errorf("%s %w", kind, err)
	}

	return items, nil
}

func validateQualifiedName(namespace, name string) error {
	if err := validateNamespace(namespace); err != nil {
		return fmt.Errorf("namespace %q: %w", namespace, err)
	}

	return validateIdentifier(name)
}

func newFunctions(ps []FunctionParams) ([]Function, error) {
	functions := make([]Function, 0, len(ps))
	for _, p := range ps {
		if err := validateNamespace(p.Namespace); err != nil {
			return nil, fmt.Errorf("function %q: namespace %q: %w", p.Name, p.Namespace, err)
		}

		if err := validateIdentifier(p.Name); err != nil {
			return nil, fmt.Errorf("function %q: %w", p.Name, err)
		}

		if p.Definition == "" {
			return nil, fmt.Errorf("function %s: %w", p.Name, ErrSchemaDefinitionRequired)
		}

		err := validateUTF8(textField{"arguments", p.Arguments}, textField{definitionField, p.Definition})
		if err != nil {
			return nil, fmt.Errorf("function %s: %w", p.Name, err)
		}

		functions = append(functions, Function{
			namespace: p.Namespace, name: p.Name, arguments: p.Arguments, definition: p.Definition,
		})
	}

	slices.SortFunc(functions, Function.compare)

	for i := 1; i < len(functions); i++ {
		if f := functions[i]; f.compare(functions[i-1]) == 0 {
			return nil, fmt.Errorf("function %q.%q(%s): %w", f.namespace, f.name, f.arguments, ErrSchemaNameDuplicate)
		}
	}

	return functions, nil
}

// compare は、スキーマ・名前・引数の型の組で比べる。文字列をつないで比べると、"a.b".c と a."b.c" が同じになる。
func (f Function) compare(o Function) int {
	return cmp.Or(
		cmp.Compare(f.namespace, o.namespace),
		cmp.Compare(f.name, o.name),
		cmp.Compare(f.arguments, o.arguments),
	)
}

func newExtensions(ps []ExtensionParams) ([]Extension, error) {
	extensions := make([]Extension, 0, len(ps))
	for _, p := range ps {
		if err := validateIdentifier(p.Name); err != nil {
			return nil, fmt.Errorf("extension %q: %w", p.Name, err)
		}

		if p.Version == "" {
			return nil, fmt.Errorf("extension %s: %w", p.Name, ErrSchemaExtensionVersionRequired)
		}

		if err := validateUTF8(textField{"version", p.Version}); err != nil {
			return nil, fmt.Errorf("extension %s: %w", p.Name, err)
		}

		if err := validateIdentifier(p.Namespace); err != nil {
			return nil, fmt.Errorf("extension %s: namespace %q: %w", p.Name, p.Namespace, err)
		}

		extensions = append(extensions, Extension{name: p.Name, version: p.Version, namespace: p.Namespace})
	}

	slices.SortFunc(extensions, func(a, b Extension) int { return cmp.Compare(a.name, b.name) })

	if err := noDuplicate(extensions, Extension.Name); err != nil {
		return nil, fmt.Errorf("extension %w", err)
	}

	return extensions, nil
}

// validateNamespace は、スキーマの名前を確かめる。DB の中にスキーマの無い DB（MySQL）のため、空でもよい。
func validateNamespace(name string) error {
	if name == "" {
		return nil
	}

	return validateIdentifier(name)
}

func validateIdentifier(name string) error {
	if name == "" {
		return ErrSchemaNameRequired
	}

	if !utf8.ValidString(name) {
		return ErrSchemaNotUTF8
	}

	if utf8.RuneCountInString(name) > maxIdentifierLength {
		return ErrSchemaNameTooLong
	}

	return nil
}

const (
	definitionField = "definition"
	collationField  = "collation"
)

// textField は、UTF-8 かを確かめる文字列と、誤りに付ける、それが何かの名前。
type textField struct {
	name, value string
}

// validateUTF8 は、fields が UTF-8 かを確かめる。DB の文字コードによっては、UTF-8 でないバイト列のまま読めてしまう。
// 誤りには、どの値かの名前だけを付け、値は付けない（定義は長く、UTF-8 でない値は誤りの文も壊す）。
func validateUTF8(fields ...textField) error {
	for _, f := range fields {
		if !utf8.ValidString(f.value) {
			return fmt.Errorf("%s: %w", f.name, ErrSchemaNotUTF8)
		}
	}

	return nil
}

// noDuplicate は、items の key に同じものが無いかを確かめる。誤りは「<key>: ErrSchemaNameDuplicate」の形。
// key は文字列をつないだものにせず、組のまま比べる（"a.b".c と a."b.c" を別のものにする）。
func noDuplicate[T any, K comparable](items []T, key func(T) K) error {
	seen := make(map[K]bool, len(items))
	for _, item := range items {
		k := key(item)
		if seen[k] {
			return fmt.Errorf("%v: %w", k, ErrSchemaNameDuplicate)
		}

		seen[k] = true
	}

	return nil
}
