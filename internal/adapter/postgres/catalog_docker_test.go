//go:build docker

package postgres

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// examplesDir は、#6 の例のマイグレーションのフォルダ。
const examplesDir = "../../../examples/postgres/db/migration"

// fixtureSQL は、TestCatalogReaderReadsFixture で流す SQL。#6 の例に無いものを入れる。
const fixtureSQL = `
CREATE EXTENSION citext;
CREATE SCHEMA sales;
CREATE TABLE sales.regions (code text, country text, name citext, PRIMARY KEY (country, code));
CREATE TABLE sales.shops (
    id integer PRIMARY KEY,
    country text,
    region_code text,
    total integer GENERATED ALWAYS AS (id * 2) STORED,
    FOREIGN KEY (country, region_code) REFERENCES sales.regions (country, code),
    CONSTRAINT ex_shops_country EXCLUDE (country WITH =)
);
CREATE INDEX ix_shops_lower ON sales.shops (lower(region_code), id);
CREATE TABLE events (id integer, at date, PRIMARY KEY (id, at)) PARTITION BY RANGE (at);
CREATE TABLE events_2026 PARTITION OF events FOR VALUES FROM ('2026-01-01') TO ('2027-01-01') PARTITION BY RANGE (at);
CREATE FUNCTION touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER trg_events AFTER INSERT ON events FOR EACH ROW EXECUTE FUNCTION touch();
CREATE TABLE event_refs (
    id integer PRIMARY KEY,
    event_id integer,
    event_at date,
    FOREIGN KEY (event_id, event_at) REFERENCES events (id, at)
);
CREATE VIEW sales.shop_names AS SELECT id, region_code FROM sales.shops;
COMMENT ON VIEW sales.shop_names IS '店の名前';
CREATE MATERIALIZED VIEW shop_counts AS SELECT country, count(*) AS n FROM sales.shops GROUP BY country;
CREATE INDEX ix_shop_counts ON shop_counts (country);
CREATE AGGREGATE my_sum(integer) (SFUNC = int4pl, STYPE = integer);
CREATE FUNCTION add(a integer, b integer) RETURNS integer LANGUAGE sql AS 'SELECT a + b';
CREATE FUNCTION add(a bigint) RETURNS bigint LANGUAGE sql AS 'SELECT a';
CREATE TABLE ext_owned (id integer PRIMARY KEY);
ALTER EXTENSION citext ADD TABLE ext_owned;
CREATE TABLE ext_refs (id integer PRIMARY KEY, ext_id integer REFERENCES ext_owned (id));
CREATE TABLE ext_child (note text) INHERITS (ext_owned);
CREATE TABLE base_a (a integer);
CREATE TABLE base_b (b integer);
CREATE TABLE multi (c integer) INHERITS (base_b, base_a);
CREATE TABLE events_2026_q1 PARTITION OF events_2026 FOR VALUES FROM ('2026-01-01') TO ('2026-04-01');
CREATE TABLE pairs (x integer, y integer, PRIMARY KEY (x, y));
CREATE TABLE pair_refs (a integer, CONSTRAINT fk_pair_refs_a_a FOREIGN KEY (a, a) REFERENCES pairs (x, y));
CREATE TABLE rooms (id int4range, valid_at daterange, PRIMARY KEY (id, valid_at WITHOUT OVERLAPS));
CREATE TABLE bookings (
    id int4range,
    valid_at daterange,
    CONSTRAINT fk_bookings_room FOREIGN KEY (id, PERIOD valid_at) REFERENCES rooms (id, PERIOD valid_at)
);
CREATE TABLE owners (id integer PRIMARY KEY);
CREATE TABLE pets (
    id integer PRIMARY KEY,
    owner_new integer NOT NULL,
    owner_old integer NOT NULL,
    owner_free integer NOT NULL
);
ALTER TABLE pets ADD CONSTRAINT fk_pets_new FOREIGN KEY (owner_new) REFERENCES owners (id) NOT VALID;
ALTER TABLE pets ADD CONSTRAINT fk_pets_old FOREIGN KEY (owner_old) REFERENCES owners (id) NOT VALID;
ALTER TABLE pets VALIDATE CONSTRAINT fk_pets_old;
ALTER TABLE pets ADD CONSTRAINT fk_pets_free FOREIGN KEY (owner_free) REFERENCES owners (id) NOT ENFORCED;
CREATE TABLE sys_checks (
    id integer,
    CONSTRAINT ck_sys_checks_oid CHECK (tableoid <> 0),
    CONSTRAINT ck_sys_checks_oid_id CHECK (tableoid <> 0 AND id > 0),
    CONSTRAINT ck_sys_checks_row CHECK (sys_checks IS NOT NULL)
);
CREATE TABLE accounts (id integer PRIMARY KEY, email text, deleted boolean);
CREATE UNIQUE INDEX ux_accounts_live_email ON accounts (email) WHERE NOT deleted;
CREATE UNIQUE INDEX ux_accounts_email ON accounts (email);
CREATE TABLE logs ("timestamp" timestamptz, "order" integer, "Mixed Case" text, note text);
CREATE INDEX ix_logs ON logs ("timestamp", "order" DESC, "Mixed Case" COLLATE "C") INCLUDE (note);
CREATE TABLE nullables (id integer NOT NULL, unchecked integer);
INSERT INTO nullables VALUES (1, NULL);
ALTER TABLE nullables ADD CONSTRAINT nn_nullables_unchecked NOT NULL unchecked NOT VALID;
CREATE TABLE ext_parted (id integer) PARTITION BY RANGE (id);
CREATE TRIGGER trg_ext_parted AFTER INSERT ON ext_parted FOR EACH ROW EXECUTE FUNCTION touch();
CREATE TABLE ext_parted_1 PARTITION OF ext_parted FOR VALUES FROM (0) TO (10) PARTITION BY RANGE (id);
CREATE TABLE ext_parted_1a PARTITION OF ext_parted_1 FOR VALUES FROM (0) TO (5);
ALTER EXTENSION citext ADD TABLE ext_parted;
CREATE INDEX ix_events_2026_q1_id ON events_2026_q1 (id);
CREATE INDEX ix_events_at ON events (at);
ALTER TABLE base_a ADD CONSTRAINT ck_base_a CHECK (a > 0);
CREATE TABLE events_2027 (id integer NOT NULL, at date NOT NULL);
CREATE INDEX ix_events_2027_at ON events_2027 (at);
ALTER TABLE events ATTACH PARTITION events_2027 FOR VALUES FROM ('2027-01-01') TO ('2028-01-01');
CREATE TYPE sales.mood AS ENUM ('sad', 'it''s');
ALTER TYPE sales.mood ADD VALUE 'a, b' BEFORE 'it''s';
CREATE TYPE empty_e AS ENUM ();
CREATE TYPE ext_mood AS ENUM ('x');
ALTER EXTENSION citext ADD TYPE ext_mood;
CREATE SEQUENCE sales.s_pos AS integer START 5 INCREMENT 2 MAXVALUE 100 CYCLE;
SELECT setval('sales.s_pos', 50);
CREATE SEQUENCE sales.s_owned;
ALTER SEQUENCE sales.s_owned OWNED BY sales.shops.id;
CREATE SEQUENCE sales.s_none OWNED BY sales.shops.id;
ALTER SEQUENCE sales.s_none OWNED BY NONE;
CREATE TABLE seq_src (k serial);
ALTER TABLE seq_src RENAME k TO "k.2";
ALTER TABLE seq_src RENAME TO seq_dst;
ALTER TABLE seq_dst SET SCHEMA sales;
CREATE SEQUENCE ext_seq;
ALTER EXTENSION citext ADD SEQUENCE ext_seq;
CREATE TABLE tickets (id serial, gid bigint GENERATED ALWAYS AS IDENTITY, mood sales.mood);
CREATE TRIGGER tg_on AFTER INSERT ON tickets FOR EACH ROW EXECUTE FUNCTION touch();
CREATE TRIGGER tg_off AFTER INSERT ON tickets FOR EACH ROW EXECUTE FUNCTION touch();
CREATE TRIGGER tg_replica AFTER INSERT ON tickets FOR EACH ROW EXECUTE FUNCTION touch();
CREATE TRIGGER tg_always AFTER INSERT ON tickets FOR EACH ROW EXECUTE FUNCTION touch();
ALTER TABLE tickets DISABLE TRIGGER tg_off;
ALTER TABLE tickets ENABLE REPLICA TRIGGER tg_replica;
ALTER TABLE tickets ENABLE ALWAYS TRIGGER tg_always;
ALTER TABLE events_2026_q1 DISABLE TRIGGER trg_events;
ALTER TABLE logs SET UNLOGGED;
ALTER TABLE nullables SET UNLOGGED;
ALTER TABLE nullables SET LOGGED;
ALTER TABLE ext_parted_1a SET UNLOGGED;
`

// schemaCounts は、1 つの版のスキーマの数の要約。
// 制約は NOT NULL を含まず（列で持つ）、索引は主キー・UNIQUE が作るものを含まない（制約で持つ）。
type schemaCounts struct {
	tables, columns, constraints, indexes, functions, triggers, extensions int
}

// snapshots は、版の名前（V1_0_15 など）ごとに読んだスキーマ。
type snapshots map[string]domain.Schema

// TestCatalogReaderReadsExamples は、使い捨ての PostgreSQL に #6 の例を版の順に流し、版ごとに読んだスキーマを確かめる。
// 版を流すのは同じ DB に積み重ねるので順に行い、読んだスキーマを確かめるのは並べて行う。
// 期待は、デザイン（ER 図の差分のみ・全体）に出てくる要素ごとに、examples/postgres の SQL から作る。
func TestCatalogReaderReadsExamples(t *testing.T) {
	t.Parallel()

	ss := readExampleSnapshots(t)

	tests := []struct {
		name  string
		check func(t *testing.T, ss snapshots)
	}{
		{name: "全版 テーブル・列・制約・索引・関数・トリガー・拡張の数", check: checkCounts},
		{name: "全版 システムのスキーマのものを含めない", check: checkNoSystemSchema},
		{name: "V1_0_15 テーブルのコメント・列のコメント・既定値・NULL", check: checkComments},
		{name: "V1_0_15 外部キーと、外部キーの内部のトリガーを含めないこと", check: checkForeignKey},
		{name: "V1_0_15 トリガー", check: checkTriggers},
		{name: "V1_0_17 索引の追加", check: checkIndexAdded},
		{name: "V1_0_18 型の変更で列の番号を保つ", check: checkTypeChangeKeepsNumber},
		{name: "V1_0_19 列の名前の変更で列の番号を保つ", check: checkRenameKeepsNumber},
		{name: "V1_0_19 CHECK と列とテーブルの追加", check: checkV19Additions},
		{name: "V1_0_21 関数の定義と列のコメントの変更", check: checkV21Changes},
		{name: "V1_0_22 invoices の追加（列 6・主キーのほかの制約 2・索引 1）", check: checkInvoices},
		{name: "V1_0_22 orders の型の変更・列と索引の追加", check: checkOrdersV22},
		{name: "V1_0_22・V1_0_23 legacy_bills と tmp_imports の削除", check: checkDrops},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, ss)
		})
	}
}

// TestCatalogReaderReadsFixture は、#6 の例に無いもの（ビュー・マテリアライズドビュー・拡張・別のスキーマ・複数列のキー・
// パーティション・生成列・式の索引・同じ名前の関数・集約）を読み、拡張が入れた関数や集約を含めないことを確かめる。
func TestCatalogReaderReadsFixture(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	if _, err := connectT(t, server).PgConn().Exec(t.Context(), fixtureSQL).ReadAll(); err != nil {
		t.Fatalf("fixture: %v", err)
	}

	s, err := NewCatalogReader().Read(t.Context(), server)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	tests := []struct {
		name  string
		check func(t *testing.T, s domain.Schema)
	}{
		{name: "テーブルとビューを名前の順に読む", check: checkFixtureTables},
		{name: "拡張は citext だけ（plpgsql は pg_catalog にあるので含めない）", check: checkFixtureExtensions},
		{name: "関数は同じ名前の 2 つとトリガーの関数だけ（拡張の関数と集約を含めない）", check: checkFixtureFunctions},
		{name: "拡張の型はスキーマ付きで読む", check: checkFixtureExtensionType},
		{name: "複数列の主キーと外部キーをキーの順に読む", check: checkFixtureCompositeKeys},
		{name: "パーティションにした表を指す外部キーは 1 つ", check: checkFixturePartitionForeignKey},
		{name: "生成列の式は既定値にしない", check: checkFixtureGenerated},
		{name: "式の索引の列を式で読み、排他制約は索引として読む", check: checkFixtureExpressionIndex},
		{name: "拡張が入れた表と、それを指す外部キーを含めない", check: checkFixtureExtensionTable},
		{name: "外部キーの側で同じ列を 2 度使う外部キーを読む", check: checkFixtureRepeatedForeignKeyColumn},
		{name: "期間付きの外部キー（PERIOD）を見分け、WITHOUT OVERLAPS の主キーとふつうの外部キーには印を付けない", check: checkFixturePeriodForeignKey},
		{name: "NOT VALID・NOT ENFORCED の外部キーは指される側を任意にし、VALIDATE したものは必須に戻す", check: checkFixtureUnverifiedForeignKey},
		{name: "CHECK の列にシステムの列と行全体を含めない", check: checkFixtureSystemColumnCheck},
		{name: "パーティションに写されたトリガーを、読む親にだけ読む", check: checkFixturePartitionTrigger},
		{name: "パーティションと継承の親を読み、読まない表の親は含めない", check: checkFixtureParents},
		{name: "パーティションと継承の親から写した列・制約・索引に印を付ける", check: checkFixtureInherited},
		{name: "検証していない NOT NULL（NOT VALID）は NotNull にしない", check: checkFixtureNotValidNotNull},
		{name: "部分索引（WHERE 付き）を見分ける", check: checkFixturePartialIndex},
		{name: "索引の列を、引用符を付けない列の名前で読む", check: checkFixtureQuotedIndexColumns},
		{name: "ビューを定義とコメント付きで読む", check: checkFixtureView},
		{name: "マテリアライズドビューを索引付きで読む", check: checkFixtureMaterializedView},
		{name: "列挙型を値の順に読み、拡張が入れたものを含めない", check: checkFixtureEnums},
		{name: "シーケンスを定義（今の値を除く）と持つ列（名前を変えた後のテーブルと列）で読み、拡張が入れたものを含めない", check: checkFixtureSequences},
		{name: "トリガーの状態を読み、パーティションの子だけの DISABLE は親に出さない", check: checkFixtureTriggerStates},
		{name: "UNLOGGED のテーブル（パーティションの子も）を読み、LOGGED に戻したものは含めない", check: checkFixtureUnlogged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, s)
		})
	}
}

// TestCatalogReaderReadsDatabaseEncodings は、DB の文字コードごとに、名前とコメントを UTF-8 の文字列で読むか、
// 読めないときは、どの物か、どの文字コードかが分かる誤りを返すことを確かめる。
// SQL_ASCII と MULE_INTERNAL は UTF-8 に変換できないので、変換せずに読み、UTF-8 でないバイト列は誤りにする。
// 接続先に client_encoding を書いても、読み方は変わらない。
// UTF-8 でないバイト列は E'\xNN' で書く。
func TestCatalogReaderReadsDatabaseEncodings(t *testing.T) {
	t.Parallel()

	server := startServer(t)
	admin := connectT(t, server)

	tests := []encodingCase{
		{
			name: "UTF8", database: "utf8_db", encoding: "UTF8",
			setup: "CREATE TABLE \"注文\" (id integer); COMMENT ON TABLE \"注文\" IS '注文の表'",
			table: "注文", comment: "注文の表",
		},
		{
			name: "UTF8（接続先に client_encoding=LATIN1）", database: "utf8_db", query: "&client_encoding=LATIN1",
			table: "注文", comment: "注文の表",
		},
		{
			name: "EUC_JP", database: "euc_jp_db", encoding: "EUC_JP",
			setup: "CREATE TABLE \"注文\" (id integer); " +
				"COMMENT ON TABLE \"注文\" IS '注文の表'",
			table: "注文", comment: "注文の表",
		},
		{
			name: "LATIN1", database: "latin1_db", encoding: "LATIN1",
			setup: "CREATE TABLE \"café\" (id integer); " +
				"COMMENT ON TABLE \"café\" IS 'à la carte'",
			table: "café", comment: "à la carte",
		},
		{
			name: "WIN1252", database: "win1252_db", encoding: "WIN1252",
			setup: `CREATE TABLE ok (id integer); COMMENT ON TABLE ok IS E'caf\xe9 \x80'`,
			table: "ok", comment: "café €",
		},
		{
			name: "MULE_INTERNAL（ASCII だけ）", database: "mule_db", encoding: "MULE_INTERNAL",
			setup: "CREATE TABLE ok (id integer); COMMENT ON TABLE ok IS 'ascii only'",
			table: "ok", comment: "ascii only",
		},
		{
			name: "SQL_ASCII（中身は UTF-8）", database: "sql_ascii_utf8_db", encoding: "SQL_ASCII",
			setup: `DO $$ BEGIN EXECUTE format('CREATE TABLE %I (id integer)', E'\xe6\xb3\xa8\xe6\x96\x87'); ` +
				`EXECUTE format('COMMENT ON TABLE %I IS %L', E'\xe6\xb3\xa8\xe6\x96\x87', ` +
				`E'\xe6\xb3\xa8\xe6\x96\x87\xe3\x81\xae\xe8\xa1\xa8'); END $$`,
			table: "注文", comment: "注文の表",
		},
		{
			name: "SQL_ASCII（中身は UTF-8、接続先に client_encoding=UTF8）", database: "sql_ascii_utf8_db",
			query: "&client_encoding=UTF8",
			table: "注文", comment: "注文の表",
		},
		{
			name: "SQL_ASCII（Latin-1 のバイト）", database: "sql_ascii_latin1_db", encoding: "SQL_ASCII",
			setup:   `CREATE TABLE ok (id integer); COMMENT ON TABLE ok IS E'caf\xe9'`,
			wantErr: []string{"table public.ok: comment", domain.ErrSchemaNotUTF8.Error()},
		},
		{
			name: "WIN1252（UTF-8 に対応の無い 0x81）", database: "win1252_undefined_db", encoding: "WIN1252",
			setup:   `CREATE TABLE other (id integer); COMMENT ON COLUMN other.id IS E'undefined \x81 byte'`,
			wantErr: []string{"WIN1252", "cannot be converted to UTF-8"},
		},
	}
	for _, tt := range tests {
		if tt.setup != "" {
			createEncodingDatabase(t, server, admin, tt)
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkEncodingRead(t, server, tt)
		})
	}
}

// encodingCase は、TestCatalogReaderReadsDatabaseEncodings の 1 つの場合。setup が空なら、前の場合で作った DB を読む。
type encodingCase struct {
	name, database, encoding, setup string
	// query は、接続先の後ろに足す問い合わせ（&client_encoding=... など）。
	query string
	// table と comment は、読めたときの public の表の名前とコメント。
	table, comment string
	// wantErr は、読めないときの誤りの文に含まれるもの。
	wantErr []string
}

func createEncodingDatabase(t *testing.T, server domain.DatabaseURL, admin *pgx.Conn, tc encodingCase) {
	t.Helper()

	execSQL(t, admin, "CREATE DATABASE "+tc.database+" ENCODING '"+tc.encoding+
		"' LC_COLLATE 'C' LC_CTYPE 'C' TEMPLATE template0")

	// テストの側は UTF-8 で送るので、DB の既定（DB の文字コード）から切り替える。MULE_INTERNAL は UTF-8 から
	// 変換できないので、切り替えずに ASCII だけで書く。
	conn := connectT(t, server.WithDatabase(tc.database))
	if tc.encoding != "MULE_INTERNAL" {
		execSQL(t, conn, "SET client_encoding = 'UTF8'")
	}

	if _, err := conn.PgConn().Exec(t.Context(), tc.setup).ReadAll(); err != nil {
		t.Fatalf("%s: %v", tc.database, err)
	}
}

func checkEncodingRead(t *testing.T, server domain.DatabaseURL, tc encodingCase) {
	t.Helper()

	s, err := NewCatalogReader().Read(t.Context(), mustURL(t, server.WithDatabase(tc.database).Reveal()+tc.query))
	if tc.wantErr == nil {
		if err != nil {
			t.Fatalf("Read: %v", err)
		}

		if tb := table(t, s, "public."+tc.table); tb.Comment() != tc.comment {
			t.Errorf("%s comment = %q, want %q", tb.Name(), tb.Comment(), tc.comment)
		}

		return
	}

	if err == nil || !utf8.ValidString(err.Error()) {
		t.Fatalf("Read: err = %v, want %q", err, tc.wantErr)
	}

	for _, want := range tc.wantErr {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Read: err = %q, want %q in it", err, want)
		}
	}
}

// readExampleSnapshots は、#6 の例を版の順に 1 本ずつ流し、流すたびに読んだスキーマを返す。
// 流すのは #10 の範囲なので、ここではファイルを丸ごと 1 回の simple protocol で送る（$$ で囲んだ関数の本体もそのまま通る）。
func readExampleSnapshots(t *testing.T) snapshots {
	t.Helper()

	server := startServer(t)
	conn := connectT(t, server)

	files, err := filepath.Glob(filepath.Join(examplesDir, "V*.sql"))
	if err != nil || len(files) != 11 {
		t.Fatalf("examples = %v, %v, want 11 files", files, err)
	}

	slices.Sort(files)

	ss := snapshots{}

	for _, file := range files {
		sql, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatal(readErr)
		}

		if _, execErr := conn.PgConn().Exec(t.Context(), string(sql)).ReadAll(); execErr != nil {
			t.Fatalf("%s: %v", file, execErr)
		}

		s, readErr := NewCatalogReader().Read(t.Context(), server)
		if readErr != nil {
			t.Fatalf("Read after %s: %v", file, readErr)
		}

		version, _, _ := strings.Cut(filepath.Base(file), "__")
		ss[version] = s
	}

	return ss
}

func checkCounts(t *testing.T, ss snapshots) {
	t.Helper()

	// 数は examples/postgres の SQL から数えたもの。
	want := map[string]schemaCounts{
		"V1_0_15": {tables: 9, columns: 43, constraints: 12, indexes: 0, functions: 1, triggers: 3},
		"V1_0_16": {tables: 9, columns: 43, constraints: 12, indexes: 0, functions: 1, triggers: 3},
		"V1_0_17": {tables: 9, columns: 43, constraints: 12, indexes: 1, functions: 1, triggers: 3},
		"V1_0_18": {tables: 9, columns: 43, constraints: 12, indexes: 1, functions: 1, triggers: 3},
		"V1_0_19": {tables: 10, columns: 51, constraints: 14, indexes: 1, functions: 1, triggers: 3},
		"V1_0_20": {tables: 10, columns: 51, constraints: 14, indexes: 1, functions: 1, triggers: 3},
		"V1_0_21": {tables: 10, columns: 52, constraints: 14, indexes: 1, functions: 1, triggers: 3},
		"V1_0_22": {tables: 10, columns: 56, constraints: 15, indexes: 3, functions: 1, triggers: 3},
		"V1_0_23": {tables: 9, columns: 53, constraints: 14, indexes: 3, functions: 1, triggers: 3},
		"V1_0_24": {tables: 9, columns: 53, constraints: 14, indexes: 3, functions: 1, triggers: 3},
		"V1_0_25": {tables: 9, columns: 53, constraints: 14, indexes: 3, functions: 1, triggers: 3},
	}

	for _, v := range slices.Sorted(maps.Keys(want)) {
		got := countSchema(ss[v])
		t.Logf("%s: テーブル %d・列 %d・制約 %d・索引 %d・関数 %d・トリガー %d・拡張 %d",
			v, got.tables, got.columns, got.constraints, got.indexes, got.functions, got.triggers, got.extensions)

		if got != want[v] {
			t.Errorf("%s: counts = %+v, want %+v", v, got, want[v])
		}
	}
}

func checkNoSystemSchema(t *testing.T, ss snapshots) {
	t.Helper()

	for v, s := range ss {
		for _, name := range tableNames(s) {
			if !strings.HasPrefix(name, "public.") {
				t.Errorf("%s: table %s is not in public", v, name)
			}
		}

		if len(s.Extensions()) != 0 {
			t.Errorf("%s: extensions = %v, want none (plpgsql is in pg_catalog)", v, s.Extensions())
		}
	}
}

func checkComments(t *testing.T, ss snapshots) {
	t.Helper()

	s := ss["V1_0_15"]
	if c := table(t, s, "public.customers").Comment(); c != "取引先" {
		t.Errorf("customers comment = %q", c)
	}

	if c := column(t, s, "public.orders", "status").Comment(); c != "注文の状態" {
		t.Errorf("orders.status comment = %q", c)
	}

	createdAt := column(t, s, "public.customers", "created_at")
	if createdAt.Default() != "now()" || !createdAt.NotNull() || createdAt.Type() != "timestamp with time zone" {
		t.Errorf("customers.created_at = %q %v %q", createdAt.Default(), createdAt.NotNull(), createdAt.Type())
	}

	if c := column(t, s, "public.customers", "email"); c.NotNull() || c.Default() != "" {
		t.Errorf("customers.email = %v %q, want nullable without default", c.NotNull(), c.Default())
	}
}

func checkForeignKey(t *testing.T, ss snapshots) {
	t.Helper()

	fk := constraint(t, ss["V1_0_15"], "public.products", "fk_products_category_id")
	if fk.ReferencedTable().String() != "public.categories" ||
		!slices.Equal(fk.Columns(), []string{"category_id"}) ||
		!slices.Equal(fk.ReferencedColumns(), []string{"id"}) {
		t.Errorf("fk = %v -> %s %v", fk.Columns(), fk.ReferencedTable(), fk.ReferencedColumns())
	}

	if n := len(table(t, ss["V1_0_15"], "public.categories").Triggers()); n != 0 {
		t.Errorf("categories triggers = %d, want 0", n)
	}
}

func checkTriggers(t *testing.T, ss snapshots) {
	t.Helper()

	for _, name := range []string{"customers", "orders", "products"} {
		tr := table(t, ss["V1_0_15"], "public."+name).Triggers()
		if len(tr) != 1 || tr[0].Name() != "trg_"+name+"_set_updated_at" ||
			!strings.Contains(tr[0].Definition(), "EXECUTE FUNCTION public.set_updated_at()") {
			t.Errorf("%s triggers = %v", name, tr)
		}
	}
}

func checkIndexAdded(t *testing.T, ss snapshots) {
	t.Helper()

	ix := table(t, ss["V1_0_17"], "public.order_items").Indexes()
	if len(ix) != 1 || ix[0].Name() != "ix_order_items_order_id" || ix[0].Unique() ||
		!slices.Equal(indexKeys(ix[0]), []string{"column:order_id"}) {
		t.Errorf("order_items indexes = %v", ix)
	}
}

func checkTypeChangeKeepsNumber(t *testing.T, ss snapshots) {
	t.Helper()

	before := column(t, ss["V1_0_17"], "public.customers", "name")
	after := column(t, ss["V1_0_18"], "public.customers", "name")

	if before.Type() != "character varying(100)" || after.Type() != "text" || before.Number() != after.Number() {
		t.Errorf("customers.name %d %q -> %d %q", before.Number(), before.Type(), after.Number(), after.Type())
	}
}

func checkRenameKeepsNumber(t *testing.T, ss snapshots) {
	t.Helper()

	tel := column(t, ss["V1_0_18"], "public.contacts", "tel")
	phone := column(t, ss["V1_0_19"], "public.contacts", "phone")
	t.Logf("contacts.tel (V1_0_18) attnum %d -> contacts.phone (V1_0_19) attnum %d", tel.Number(), phone.Number())

	if tel.Number() != phone.Number() {
		t.Errorf("contacts.tel number %d -> phone %d, want the same", tel.Number(), phone.Number())
	}

	if _, ok := findColumn(table(t, ss["V1_0_19"], "public.contacts"), "tel"); ok {
		t.Error("contacts.tel remains after the rename")
	}
}

func checkV19Additions(t *testing.T, ss snapshots) {
	t.Helper()

	s := ss["V1_0_19"]

	ck := constraint(t, s, "public.contacts", "ck_contacts_phone")
	if ck.Kind() != domain.ConstraintKindCheck || !slices.Equal(ck.Columns(), []string{"phone"}) ||
		!strings.HasPrefix(ck.Definition(), "CHECK (phone ~ ") {
		t.Errorf("ck_contacts_phone = %s %v %q", ck.Kind(), ck.Columns(), ck.Definition())
	}

	if c := column(t, s, "public.customers", "note"); c.Number() != 8 {
		t.Errorf("customers.note number = %d, want 8", c.Number())
	}

	if a := table(t, s, "public.audit_logs"); a.Comment() != "操作の記録" || len(a.Columns()) != 7 {
		t.Errorf("audit_logs = %q %d columns", a.Comment(), len(a.Columns()))
	}
}

func checkV21Changes(t *testing.T, ss snapshots) {
	t.Helper()

	for _, v := range []string{"V1_0_16", "V1_0_17", "V1_0_18", "V1_0_19", "V1_0_20"} {
		if functionDef(t, ss[v]) != functionDef(t, ss["V1_0_15"]) {
			t.Errorf("%s: set_updated_at changed before V1_0_21", v)
		}
	}

	def := functionDef(t, ss["V1_0_21"])
	if def == functionDef(t, ss["V1_0_20"]) || !strings.Contains(def, "IS NOT DISTINCT FROM") {
		t.Errorf("V1_0_21: set_updated_at = %q", def)
	}

	want := "注文の状態(draft / placed / cancelled)" //nolint:misspell // examples/postgres の SQL の綴りのまま比べる
	if c := column(t, ss["V1_0_21"], "public.orders", "status").Comment(); c != want {
		t.Errorf("orders.status comment = %q, want %q", c, want)
	}
}

func checkInvoices(t *testing.T, ss snapshots) {
	t.Helper()

	inv := table(t, ss["V1_0_22"], "public.invoices")

	columns := make([]string, 0, len(inv.Columns()))
	for _, c := range inv.Columns() {
		columns = append(columns, c.Name()+" "+c.Type())
	}

	want := []string{
		"id bigint", "invoice_no text", "customer_id bigint", "issued_on date", "total_amount bigint", "status text",
	}
	if !slices.Equal(columns, want) || inv.Comment() != "請求書" {
		t.Errorf("invoices = %q %v, want 請求書 %v", inv.Comment(), columns, want)
	}

	kinds := make([]string, 0, len(inv.Constraints()))
	for _, c := range inv.Constraints() {
		kinds = append(kinds, c.Name()+" "+string(c.Kind()))
	}

	wantKinds := []string{
		"fk_invoices_customer_id foreign_key", "pk_invoices primary_key", "uq_invoices_invoice_no unique",
	}
	if !slices.Equal(kinds, wantKinds) {
		t.Errorf("invoices constraints = %v, want %v", kinds, wantKinds)
	}

	if ix := inv.Indexes(); len(ix) != 1 || ix[0].Name() != "ix_invoices_customer_id" {
		t.Errorf("invoices indexes = %v", ix)
	}
}

func checkOrdersV22(t *testing.T, ss snapshots) {
	t.Helper()

	s := ss["V1_0_22"]
	before := column(t, ss["V1_0_21"], "public.orders", "amount")
	after := column(t, s, "public.orders", "amount")
	t.Logf("orders.amount attnum %d %s (V1_0_21) -> attnum %d %s (V1_0_22)",
		before.Number(), before.Type(), after.Number(), after.Type())

	if before.Type() != "integer" || after.Type() != "bigint" || before.Number() != after.Number() {
		t.Errorf("orders.amount %d %q -> %d %q", before.Number(), before.Type(), after.Number(), after.Type())
	}

	invoicedAt := column(t, s, "public.orders", "invoiced_at")
	if invoicedAt.Type() != "timestamp with time zone" || invoicedAt.NotNull() {
		t.Errorf("orders.invoiced_at = %q %v", invoicedAt.Type(), invoicedAt.NotNull())
	}

	ix := table(t, s, "public.orders").Indexes()
	if len(ix) != 1 || ix[0].Name() != "ix_orders_invoiced_at" ||
		!slices.Equal(indexKeys(ix[0]), []string{"column:invoiced_at"}) {
		t.Errorf("orders indexes = %v", ix)
	}
}

func checkDrops(t *testing.T, ss snapshots) {
	t.Helper()

	tests := []struct {
		table, before, after string
	}{
		{table: "public.legacy_bills", before: "V1_0_21", after: "V1_0_22"},
		{table: "public.tmp_imports", before: "V1_0_22", after: "V1_0_23"},
	}
	for _, tt := range tests {
		if !slices.Contains(tableNames(ss[tt.before]), tt.table) ||
			slices.Contains(tableNames(ss[tt.after]), tt.table) {
			t.Errorf("%s must be dropped at %s", tt.table, tt.after)
		}
	}
}

func checkFixtureTables(t *testing.T, s domain.Schema) {
	t.Helper()

	want := []string{
		"public.accounts",
		"public.base_a",
		"public.base_b",
		"public.bookings",
		"public.event_refs",
		"public.events",
		"public.events_2026",
		"public.events_2026_q1",
		"public.events_2027",
		"public.ext_child",
		"public.ext_parted_1",
		"public.ext_parted_1a",
		"public.ext_refs",
		"public.logs",
		"public.multi",
		"public.nullables",
		"public.owners",
		"public.pair_refs",
		"public.pairs",
		"public.pets",
		"public.rooms",
		"public.shop_counts",
		"public.sys_checks",
		"public.tickets",
		"sales.regions",
		"sales.seq_dst",
		"sales.shop_names",
		"sales.shops",
	}
	if got := tableNames(s); !slices.Equal(got, want) {
		t.Errorf("tables = %v, want %v", got, want)
	}
}

func checkFixtureEnums(t *testing.T, s domain.Schema) {
	t.Helper()

	got := make([]string, 0, len(s.Enums()))
	for _, e := range s.Enums() {
		got = append(got, e.Namespace()+"."+e.Name()+"="+strings.Join(e.Values(), "|"))
	}

	if want := []string{"public.empty_e=", "sales.mood=sad|a, b|it's"}; !slices.Equal(got, want) {
		t.Errorf("enums = %q, want %q", got, want)
	}
}

func checkFixtureSequences(t *testing.T, s domain.Schema) {
	t.Helper()

	got := make([]string, 0, len(s.Sequences()))
	for _, q := range s.Sequences() {
		got = append(got, fmt.Sprintf(
			"%s.%s owner=%s|%s|%s %s",
			q.Namespace(), q.Name(), q.OwnerTable().Namespace(), q.OwnerTable().Name(), q.OwnerColumn(), q.Definition(),
		))
	}

	const bigint = "AS bigint START WITH 1 INCREMENT BY 1 MINVALUE 1 MAXVALUE 9223372036854775807 CACHE 1 NO CYCLE"

	const integer = "AS integer START WITH 1 INCREMENT BY 1 MINVALUE 1 MAXVALUE 2147483647 CACHE 1 NO CYCLE"

	want := []string{
		"public.tickets_gid_seq owner=public|tickets|gid " + bigint,
		"public.tickets_id_seq owner=public|tickets|id " + integer,
		"sales.s_none owner=|| " + bigint,
		"sales.s_owned owner=sales|shops|id " + bigint,
		"sales.s_pos owner=|| AS integer START WITH 5 INCREMENT BY 2 MINVALUE 1 MAXVALUE 100 CACHE 1 CYCLE",
		"sales.seq_src_k_seq owner=sales|seq_dst|k.2 " + integer,
	}
	if !slices.Equal(got, want) {
		t.Errorf("sequences =\n%q\nwant\n%q", got, want)
	}
}

func checkFixtureTriggerStates(t *testing.T, s domain.Schema) {
	t.Helper()

	states := func(name string) []string {
		var got []string

		for _, tb := range s.Tables() {
			if tb.Name().String() != name {
				continue
			}

			for _, tg := range tb.Triggers() {
				got = append(got, tg.Name()+"="+string(tg.State()))
			}
		}

		return got
	}

	want := []string{"tg_always=always", "tg_off=disabled", "tg_on=", "tg_replica=replica"}
	if got := states("public.tickets"); !slices.Equal(got, want) {
		t.Errorf("tickets triggers = %q, want %q", got, want)
	}

	if got, want := states("public.events"), []string{"trg_events="}; !slices.Equal(got, want) {
		t.Errorf("events triggers = %q, want %q", got, want)
	}
}

func checkFixtureUnlogged(t *testing.T, s domain.Schema) {
	t.Helper()

	var got []string

	for _, tb := range s.Tables() {
		if tb.Unlogged() {
			got = append(got, tb.Name().String())
		}
	}

	if want := []string{"public.ext_parted_1a", "public.logs"}; !slices.Equal(got, want) {
		t.Errorf("unlogged tables = %q, want %q", got, want)
	}
}

func checkFixtureExtensions(t *testing.T, s domain.Schema) {
	t.Helper()

	if e := s.Extensions(); len(e) != 1 || e[0].Name() != "citext" || e[0].Namespace() != "public" {
		t.Errorf("extensions = %v", e)
	}
}

func checkFixtureFunctions(t *testing.T, s domain.Schema) {
	t.Helper()

	got := make([]string, 0, len(s.Functions()))
	for _, f := range s.Functions() {
		got = append(got, f.Namespace()+"."+f.Name()+"("+f.Arguments()+")")
	}

	want := []string{"public.add(a bigint)", "public.add(a integer, b integer)", "public.touch()"}
	if !slices.Equal(got, want) {
		t.Errorf("functions = %v, want %v", got, want)
	}
}

func checkFixtureExtensionType(t *testing.T, s domain.Schema) {
	t.Helper()

	if c := column(t, s, "sales.regions", "name"); c.Type() != "public.citext" {
		t.Errorf("regions.name type = %q, want public.citext", c.Type())
	}
}

func checkFixtureCompositeKeys(t *testing.T, s domain.Schema) {
	t.Helper()

	pk := constraint(t, s, "sales.regions", "regions_pkey")
	if !slices.Equal(pk.Columns(), []string{"country", "code"}) {
		t.Errorf("regions_pkey columns = %v", pk.Columns())
	}

	fk := constraint(t, s, "sales.shops", "shops_country_region_code_fkey")
	if !slices.Equal(fk.Columns(), []string{"country", "region_code"}) ||
		fk.ReferencedTable().String() != "sales.regions" ||
		!slices.Equal(fk.ReferencedColumns(), []string{"country", "code"}) {
		t.Errorf("shops fk = %v -> %s %v", fk.Columns(), fk.ReferencedTable(), fk.ReferencedColumns())
	}
}

func checkFixturePartitionForeignKey(t *testing.T, s domain.Schema) {
	t.Helper()

	var fks []string

	for _, c := range table(t, s, "public.event_refs").Constraints() {
		if c.Kind() == domain.ConstraintKindForeignKey {
			fks = append(fks, c.Name()+"->"+c.ReferencedTable().String())
		}
	}

	if want := []string{"event_refs_event_id_event_at_fkey->public.events"}; !slices.Equal(fks, want) {
		t.Errorf("foreign keys = %v, want %v", fks, want)
	}
}

func checkFixtureGenerated(t *testing.T, s domain.Schema) {
	t.Helper()

	if c := column(t, s, "sales.shops", "total"); c.Default() != "" {
		t.Errorf("shops.total default = %q, want empty", c.Default())
	}
}

func checkFixtureExpressionIndex(t *testing.T, s domain.Schema) {
	t.Helper()

	ix := table(t, s, "sales.shops").Indexes()
	if len(ix) != 2 || ix[0].Name() != "ex_shops_country" || !strings.Contains(ix[0].Definition(), "USING btree") ||
		!slices.Equal(indexKeys(ix[0]), []string{"column:country"}) || ix[1].Name() != "ix_shops_lower" ||
		!slices.Equal(indexKeys(ix[1]), []string{"expression:lower(region_code)", "column:id"}) {
		t.Errorf("shops indexes = %v", ix)
	}

	for _, c := range table(t, s, "sales.shops").Constraints() {
		if c.Name() == "ex_shops_country" {
			t.Errorf("exclusion constraint %s is read as a constraint", c.Name())
		}
	}
}

func checkFixtureExtensionTable(t *testing.T, s domain.Schema) {
	t.Helper()

	if slices.Contains(tableNames(s), "public.ext_owned") {
		t.Error("ext_owned (a member of citext) is read")
	}

	for _, c := range table(t, s, "public.ext_refs").Constraints() {
		if c.Kind() == domain.ConstraintKindForeignKey {
			t.Errorf("foreign key %s to a table out of the schema is read", c.Name())
		}
	}
}

func checkFixtureRepeatedForeignKeyColumn(t *testing.T, s domain.Schema) {
	t.Helper()

	fk := constraint(t, s, "public.pair_refs", "fk_pair_refs_a_a")
	if !slices.Equal(fk.Columns(), []string{"a", "a"}) || !slices.Equal(fk.ReferencedColumns(), []string{"x", "y"}) {
		t.Errorf("fk = %v -> %v", fk.Columns(), fk.ReferencedColumns())
	}
}

func checkFixturePeriodForeignKey(t *testing.T, s domain.Schema) {
	t.Helper()

	got := map[string]bool{
		"bookings fk_bookings_room": constraint(t, s, "public.bookings", "fk_bookings_room").Period(),
		"rooms rooms_pkey":          constraint(t, s, "public.rooms", "rooms_pkey").Period(),
		"shops fk":                  constraint(t, s, "sales.shops", "shops_country_region_code_fkey").Period(),
	}
	want := map[string]bool{"bookings fk_bookings_room": true, "rooms rooms_pkey": false, "shops fk": false}

	if !maps.Equal(got, want) {
		t.Errorf("period = %v, want %v", got, want)
	}
}

func checkFixtureUnverifiedForeignKey(t *testing.T, s domain.Schema) {
	t.Helper()

	got := map[string]string{}

	for _, tbl := range domain.UnchangedTables(s, domain.DiffDiagram{}) {
		if tbl.Table().Name().String() != "public.pets" {
			continue
		}

		for _, fk := range tbl.ForeignKeys() {
			c := fk.Constraint()
			got[c.Name()] = fmt.Sprintf("unverified=%t referenced=%s", c.Unverified(), fk.Referenced())
		}
	}

	want := map[string]string{
		"fk_pets_new":  "unverified=true referenced=zeroOrOne",
		"fk_pets_old":  "unverified=false referenced=one",
		"fk_pets_free": "unverified=true referenced=zeroOrOne",
	}

	if !maps.Equal(got, want) {
		t.Errorf("foreign keys = %v, want %v", got, want)
	}
}

func checkFixtureSystemColumnCheck(t *testing.T, s domain.Schema) {
	t.Helper()

	want := map[string][]string{
		"ck_sys_checks_oid": {}, "ck_sys_checks_oid_id": {"id"}, "ck_sys_checks_row": {},
	}
	for name, columns := range want {
		if got := constraint(t, s, "public.sys_checks", name).Columns(); !slices.Equal(got, columns) {
			t.Errorf("%s columns = %v, want %v", name, got, columns)
		}
	}
}

func checkFixturePartitionTrigger(t *testing.T, s domain.Schema) {
	t.Helper()

	if tr := table(t, s, "public.events").Triggers(); len(tr) != 1 || tr[0].Name() != "trg_events" {
		t.Errorf("events triggers = %v, want trg_events", tr)
	}

	if tr := table(t, s, "public.events_2026").Triggers(); len(tr) != 0 {
		t.Errorf("events_2026 triggers = %v, want none (cloned from events)", tr)
	}

	// 親（拡張が入れた表）を読まないときは、写されたトリガーを、読む表のうち一番上の子に出す。
	if tr := table(t, s, "public.ext_parted_1").Triggers(); len(tr) != 1 || tr[0].Name() != "trg_ext_parted" {
		t.Errorf("ext_parted_1 triggers = %v, want trg_ext_parted (its parent is not read)", tr)
	}

	if tr := table(t, s, "public.ext_parted_1a").Triggers(); len(tr) != 0 {
		t.Errorf("ext_parted_1a triggers = %v, want none (cloned from ext_parted_1)", tr)
	}
}

func checkFixtureNotValidNotNull(t *testing.T, s domain.Schema) {
	t.Helper()

	if !column(t, s, "public.nullables", "id").NotNull() {
		t.Error("nullables.id is not NotNull")
	}

	if column(t, s, "public.nullables", "unchecked").NotNull() {
		t.Error("nullables.unchecked (NOT NULL NOT VALID with a NULL row) is NotNull")
	}
}

func checkFixturePartialIndex(t *testing.T, s domain.Schema) {
	t.Helper()

	ix := table(t, s, "public.accounts").Indexes()
	if len(ix) != 2 || ix[0].Name() != "ux_accounts_email" || ix[0].Partial() || !ix[0].Unique() ||
		ix[1].Name() != "ux_accounts_live_email" || !ix[1].Partial() || !ix[1].Unique() {
		t.Errorf("accounts indexes = %v", ix)
	}
}

func checkFixtureQuotedIndexColumns(t *testing.T, s domain.Schema) {
	t.Helper()

	ix := table(t, s, "public.logs").Indexes()
	if want := []string{"column:timestamp", "column:order", "column:Mixed Case"}; len(ix) != 1 ||
		!slices.Equal(indexKeys(ix[0]), want) {
		t.Errorf("logs indexes = %v, want keys %v", ix, want)
	}
}

func checkFixtureParents(t *testing.T, s domain.Schema) {
	t.Helper()

	want := map[string]string{
		"public.events":         " ",
		"public.events_2026":    "partition public.events",
		"public.events_2026_q1": "partition public.events_2026",
		"public.multi":          "inheritance public.base_b,public.base_a",
		"public.ext_child":      " ",
	}
	for name, parents := range want {
		tb := table(t, s, name)

		got := make([]string, 0, len(tb.Parents()))
		for _, p := range tb.Parents() {
			got = append(got, p.String())
		}

		if g := string(tb.ParentKind()) + " " + strings.Join(got, ","); g != parents {
			t.Errorf("%s parents = %q, want %q", name, g, parents)
		}
	}
}

// checkFixtureInherited は、親から写したもの（名前に * を付ける）と子だけのものを、列・制約・索引の順に確かめる。
// events_2027 は、自分で作った索引と NOT NULL の列を持ってから ATTACH した子で、親のものに付け替わった索引にも印が付く。
// ext_child の親は読まない表なので、印を付けない。
func checkFixtureInherited(t *testing.T, s domain.Schema) {
	t.Helper()

	want := map[string]string{
		"public.events":         "id at | events_pkey | ix_events_at",
		"public.events_2026":    "id* at* | events_2026_pkey* | events_2026_at_idx*",
		"public.events_2026_q1": "id* at* | events_2026_q1_pkey* | events_2026_q1_at_idx* ix_events_2026_q1_id",
		"public.events_2027":    "id* at* | events_2027_pkey* | ix_events_2027_at*",
		"public.multi":          "b* a* c | ck_base_a* | ",
		"public.base_a":         "a | ck_base_a | ",
		"public.ext_child":      "id note |  | ",
	}
	for name, marks := range want {
		tb := table(t, s, name)

		columns := make([]string, 0, len(tb.Columns()))
		for _, c := range tb.Columns() {
			columns = append(columns, mark(c.Name(), c.Inherited()))
		}

		constraints := make([]string, 0, len(tb.Constraints()))
		for _, c := range tb.Constraints() {
			constraints = append(constraints, mark(c.Name(), c.Inherited()))
		}

		indexes := make([]string, 0, len(tb.Indexes()))
		for _, i := range tb.Indexes() {
			indexes = append(indexes, mark(i.Name(), i.Inherited()))
		}

		got := strings.Join(columns, " ") + " | " + strings.Join(constraints, " ") + " | " + strings.Join(indexes, " ")
		if got != marks {
			t.Errorf("%s = %q, want %q (* is inherited)", name, got, marks)
		}
	}
}

// mark は、親から写したものの名前に * を付ける。
func mark(name string, inherited bool) string {
	if inherited {
		return name + "*"
	}

	return name
}

func checkFixtureView(t *testing.T, s domain.Schema) {
	t.Helper()

	v := table(t, s, "sales.shop_names")
	if v.Kind() != domain.TableKindView || v.Comment() != "店の名前" ||
		!strings.Contains(v.Definition(), "FROM sales.shops") || len(v.Columns()) != 2 {
		t.Errorf("view = %s %q %q %d columns", v.Kind(), v.Comment(), v.Definition(), len(v.Columns()))
	}
}

func checkFixtureMaterializedView(t *testing.T, s domain.Schema) {
	t.Helper()

	v := table(t, s, "public.shop_counts")
	if v.Kind() != domain.TableKindMaterializedView || len(v.Indexes()) != 1 {
		t.Errorf("materialized view = %s %v", v.Kind(), v.Indexes())
	}
}

// indexKeys は、索引のキーを「column:<列>」か「expression:<式>」の形で返す。
func indexKeys(ix domain.Index) []string {
	keys := make([]string, 0, len(ix.Keys()))
	for _, k := range ix.Keys() {
		if k.Column() != "" {
			keys = append(keys, "column:"+k.Column())
		} else {
			keys = append(keys, "expression:"+k.Expression())
		}
	}

	return keys
}

func countSchema(s domain.Schema) schemaCounts {
	c := schemaCounts{tables: len(s.Tables()), functions: len(s.Functions()), extensions: len(s.Extensions())}

	for _, t := range s.Tables() {
		c.columns += len(t.Columns())
		c.constraints += len(t.Constraints())
		c.indexes += len(t.Indexes())
		c.triggers += len(t.Triggers())
	}

	return c
}

func tableNames(s domain.Schema) []string {
	names := make([]string, 0, len(s.Tables()))
	for _, t := range s.Tables() {
		names = append(names, t.Name().String())
	}

	return names
}

func table(t *testing.T, s domain.Schema, name string) domain.Table {
	t.Helper()

	for _, tb := range s.Tables() {
		if tb.Name().String() == name {
			return tb
		}
	}

	t.Fatalf("table %s is not found in %v", name, tableNames(s))

	return domain.Table{}
}

func findColumn(tb domain.Table, name string) (domain.Column, bool) {
	for _, c := range tb.Columns() {
		if c.Name() == name {
			return c, true
		}
	}

	return domain.Column{}, false
}

func column(t *testing.T, s domain.Schema, tableName, name string) domain.Column {
	t.Helper()

	c, ok := findColumn(table(t, s, tableName), name)
	if !ok {
		t.Fatalf("column %s.%s is not found", tableName, name)
	}

	return c
}

func constraint(t *testing.T, s domain.Schema, tableName, name string) domain.Constraint {
	t.Helper()

	for _, c := range table(t, s, tableName).Constraints() {
		if c.Name() == name {
			return c
		}
	}

	t.Fatalf("constraint %s on %s is not found", name, tableName)

	return domain.Constraint{}
}

func functionDef(t *testing.T, s domain.Schema) string {
	t.Helper()

	f := s.Functions()
	if len(f) != 1 || f[0].Name() != "set_updated_at" {
		t.Fatalf("functions = %v, want set_updated_at only", f)
	}

	return f[0].Definition()
}
