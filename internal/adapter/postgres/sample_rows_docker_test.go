//go:build docker

package postgres

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// designSQL は、デザイン「SQL の動き」の SQL。
const designSQL = `SELECT c.name, SUM(o.amount) AS total
FROM orders o
JOIN customers c ON c.id = o.customer_id
WHERE c.tenant_id = $1
  AND o.invoiced_at IS NULL
GROUP BY c.name
ORDER BY total DESC LIMIT 10`

// designJoinSQL は、デザインの段階 2（customers を結合する）の行。
const designJoinSQL = `SELECT o.id, c.id, c.tenant_id
FROM orders o
JOIN customers c ON c.id = o.customer_id
ORDER BY o.id`

// unmatchedOrdersSQL は、結合の相手（customers）が無い注文。
const unmatchedOrdersSQL = `SELECT o.id, o.customer_id
FROM orders o
WHERE NOT EXISTS (SELECT 1 FROM customers c WHERE c.id = o.customer_id)`

// TestSampleRowsWriterDesign は、examples/postgres の最後の版に仮の行を入れ、デザインの SQL がデザインの行を返すことを確かめる。
func TestSampleRowsWriterDesign(t *testing.T) {
	t.Parallel()

	server := startServer(t)

	t.Run("superuser", func(t *testing.T) {
		t.Parallel()
		testDesign(t, migratedDatabase(t, server))
	})
	t.Run("superuser でない作業用の DB の持ち主（database.url の形）", func(t *testing.T) {
		t.Parallel()
		testDesign(t, migratedDatabase(t, appUser(t, server)))
	})
}

// refuseCase は、TestSampleRowsWriterRefuses の 1 行。constraint は、誤りの PgError が持つ制約の名前。
type refuseCase struct {
	name       string
	tables     []domain.SampleTableParams
	wantErr    error
	wantInErr  string
	constraint string
}

// TestSampleRowsWriterRefuses は、入らない行を、テーブルと何行目かを付けた誤りにし、何も入れないことを確かめる。
func TestSampleRowsWriterRefuses(t *testing.T) {
	t.Parallel()

	server := startServer(t)
	customers := domain.SampleTableParams{Name: "customers", Rows: [][]domain.SampleCellParams{
		cells("id", "11", "tenant_id", "7", "code", "C11", "name", "青葉商事"),
	}}
	invoice := func(id, no, day, total string) []domain.SampleCellParams {
		return cells("id", id, "invoice_no", no, "customer_id", "11", "issued_on", "2026-11-"+day,
			"total_amount", total, "status", "issued")
	}

	tests := []refuseCase{
		{
			name: "CHECK に反する",
			tables: []domain.SampleTableParams{customers, {Name: "contacts", Rows: [][]domain.SampleCellParams{
				cells("id", "1", "customer_id", "11", "name", "佐藤", "phone", "03-1111"),
				cells("id", "2", "customer_id", "11", "name", "鈴木", "phone", "電話なし"),
			}}},
			wantInErr: "contacts row 2", constraint: "ck_contacts_phone",
		},
		{
			name: "NOT NULL の列を書かない",
			tables: []domain.SampleTableParams{customers, {Name: "orders", Rows: [][]domain.SampleCellParams{
				cells("id", "101", "customer_id", "11", "amount", "1"),
			}}},
			wantInErr: "orders row 1",
		},
		{
			name: "UNIQUE に反する",
			tables: []domain.SampleTableParams{customers, {Name: "invoices", Rows: [][]domain.SampleCellParams{
				invoice("1", "INV-1", "20", "7000"),
				invoice("2", "INV-1", "21", "100"),
			}}},
			wantInErr: "invoices row 2", constraint: "uq_invoices_invoice_no",
		},
		{
			name: "列の型として読めない",
			tables: []domain.SampleTableParams{{Name: "customers", Rows: [][]domain.SampleCellParams{
				cells("id", "十一"),
			}}},
			wantInErr: "customers row 1",
		},
		{
			name: "無いテーブル",
			tables: []domain.SampleTableParams{customers, {
				Namespace: "public", Name: "legacy_bills", Rows: [][]domain.SampleCellParams{cells("id", "1")},
			}},
			wantErr: ErrSampleTableNotFound, wantInErr: "public.legacy_bills",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testRefuses(t, server, tt)
		})
	}
}

// shapeCase は、TestSampleRowsWriterShapes の 1 行。setup は superuser で流す。writer（利用者:パスワード）があれば、
// 行はその利用者でつないで入れる。
type shapeCase struct {
	name    string
	setup   string
	writer  string
	tables  []domain.SampleTableParams
	wantErr error
	check   string
	want    []string
}

func TestSampleRowsWriterShapes(t *testing.T) {
	t.Parallel()

	server := startServer(t)
	bytes63 := strings.Repeat("あ", 21) // 63 バイト
	bytes66 := bytes63 + "あ"           // 66 バイト。PostgreSQL は bytes63 に切り詰める
	ascii63 := strings.Repeat("s", 63)
	ident := func(parts ...string) string { return pgx.Identifier(parts).Sanitize() }

	// pt の外部キー fk_pt は、子の pt_1 と孫の pt_1_a に受け継がれる。par は空なので、p = 9 は相手が無い。
	const partitionSetup = "CREATE TABLE par (id int PRIMARY KEY);" +
		"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)," +
		" CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES par (id)) PARTITION BY LIST (k);" +
		"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1) PARTITION BY RANGE (id);" +
		"CREATE TABLE pt_1_a PARTITION OF pt_1 FOR VALUES FROM (0) TO (100)"

	const partitionCheck = "SELECT conrelid::regclass, conname, (SELECT count(*) FROM pt) FROM pg_constraint" +
		" WHERE contype = 'f' ORDER BY 1"

	// pt には外部キーが無い。子の pt_1 か孫の pt_1_a だけが自分の外部キーを持つ。
	const ownForeignKeySetup = "CREATE TABLE par (id int PRIMARY KEY);" +
		"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)) PARTITION BY LIST (k);" +
		"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1) PARTITION BY RANGE (id);" +
		"CREATE TABLE pt_1_a PARTITION OF pt_1 FOR VALUES FROM (0) TO (100);"

	const foreignKeyCheck = "SELECT conrelid::regclass, conname, convalidated, obj_description(oid, 'pg_constraint')" +
		" FROM pg_constraint WHERE contype = 'f' ORDER BY conrelid::regclass::text, conname"

	const definitionCheck = "SELECT conrelid::regclass, conname, pg_get_constraintdef(oid)," +
		" obj_description(oid, 'pg_constraint') FROM pg_constraint WHERE contype = 'f'" +
		" ORDER BY conrelid::regclass::text, conname"

	// rp は 2 段のパーティションにした表。rp を指す外部キーには、rp_1・rp_1_a・rp_2 を指す複製が、持つ表を同じにしてできる。
	const referencedPartitionSetup = "CREATE TABLE rp (id int PRIMARY KEY) PARTITION BY RANGE (id);" +
		"CREATE TABLE rp_1 PARTITION OF rp FOR VALUES FROM (0) TO (100) PARTITION BY RANGE (id);" +
		"CREATE TABLE rp_1_a PARTITION OF rp_1 FOR VALUES FROM (0) TO (50);" +
		"CREATE TABLE rp_2 PARTITION OF rp FOR VALUES FROM (100) TO (200);"

	// labelReferencedClones は、参照される側のための複製の名前を、版で変わらない fk_to_<指す表> に変え、コメントを付ける。
	const labelReferencedClones = "DO $$DECLARE r record; BEGIN" +
		" FOR r IN SELECT c.conrelid::regclass AS tbl, c.conname, c.confrelid::regclass::text AS ref" +
		" FROM pg_constraint c JOIN pg_constraint p ON p.oid = c.conparentid AND p.conrelid = c.conrelid" +
		" WHERE c.contype = 'f' LOOP" +
		" EXECUTE format('ALTER TABLE %s RENAME CONSTRAINT %I TO %I', r.tbl, r.conname, 'fk_to_' || r.ref);" +
		" EXECUTE format('COMMENT ON CONSTRAINT %I ON %s IS %L', 'fk_to_' || r.ref, r.tbl, r.ref || 'の複製');" +
		" END LOOP; END$$"

	const cloneCheck = "SELECT c.conrelid::regclass, c.conname, c.convalidated, p.conname," +
		" obj_description(c.oid, 'pg_constraint')" +
		" FROM pg_constraint c LEFT JOIN pg_constraint p ON p.oid = c.conparentid" +
		` WHERE c.contype = 'f' ORDER BY c.conrelid::regclass::text, c.conname COLLATE "C"`

	// PostgreSQL 18 から、パーティションにした表に NOT VALID の外部キーを付けられる。
	const notValidParentSetup = "CREATE TABLE par (id int PRIMARY KEY);" +
		"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)) PARTITION BY LIST (k);" +
		"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1);" +
		"CREATE TABLE pt_2 PARTITION OF pt FOR VALUES IN (2);" +
		"ALTER TABLE pt ADD CONSTRAINT fk_nv FOREIGN KEY (p) REFERENCES par (id) NOT VALID;" +
		"ALTER TABLE pt_1 VALIDATE CONSTRAINT fk_nv;" +
		"CREATE TABLE pt_3 (id int NOT NULL, k int NOT NULL, p int, PRIMARY KEY (id, k)," +
		" CONSTRAINT fk_own FOREIGN KEY (p) REFERENCES par (id));" +
		"ALTER TABLE pt ATTACH PARTITION pt_3 FOR VALUES IN (3)"

	// t の NOT VALID の外部キー fk_nv は、パーティションにした rpv を指す。rpv を指す複製のうち、rpv_2 を指すものだけが
	// 検証済み。PostgreSQL 14 は外部キーの後に足したパーティションを指す複製を検証済みで作り、18 は名指しの VALIDATE で
	// 検証済みになる。複製の検証は、t の行を、複製が指すパーティションだけと照らす。
	const notValidCloneSetup = "CREATE TABLE rpv (id int PRIMARY KEY) PARTITION BY RANGE (id);" +
		"CREATE TABLE rpv_1 PARTITION OF rpv FOR VALUES FROM (0) TO (100);" +
		"CREATE TABLE t (id int PRIMARY KEY, p int);" +
		"ALTER TABLE t ADD CONSTRAINT fk_nv FOREIGN KEY (p) REFERENCES rpv (id) NOT VALID;" +
		"CREATE TABLE rpv_2 PARTITION OF rpv FOR VALUES FROM (100) TO (200);" + labelReferencedClones + ";" +
		"ALTER TABLE t VALIDATE CONSTRAINT fk_to_rpv_2"

	// 参照される側の rpp をパーティションにした表にする。参照する側の pt もパーティションにした表のとき、rpp_1・rpp_2 を指す複製は
	// pt が持つ。pt は行を持たないので、複製を名指しで VALIDATE すると、行を照らさずに通る（14.25・18.7 とも）。
	const partitionedClonePartitions = "CREATE TABLE rpp (id int PRIMARY KEY) PARTITION BY RANGE (id);" +
		"CREATE TABLE rpp_1 PARTITION OF rpp FOR VALUES FROM (0) TO (100);"

	// 兄弟の pt_2 だけが、親の fk_pt と定義の違う（別の列で別の表を指す）自分の外部キー fk_o を持つ。
	const siblingOwnForeignKeySetup = "CREATE TABLE par (id int PRIMARY KEY);" +
		"CREATE TABLE other (id int PRIMARY KEY);" +
		"CREATE TABLE pt (id int NOT NULL, k int NOT NULL, p int, q int, PRIMARY KEY (id, k)," +
		" CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES par (id)) PARTITION BY LIST (k);" +
		"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1);" +
		"CREATE TABLE pt_2 PARTITION OF pt FOR VALUES IN (2);" +
		"ALTER TABLE pt_2 ADD CONSTRAINT fk_o FOREIGN KEY (q) REFERENCES other (id);"

	siblingOwnForeignKeyTables := []domain.SampleTableParams{
		{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
		{Name: "pt_1", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "1")}},
	}

	rp := domain.SampleTableParams{Name: "rp", Rows: [][]domain.SampleCellParams{cells("id", "1")}}

	pt := domain.SampleTableParams{
		Name: "pt",
		Rows: [][]domain.SampleCellParams{cells("id", "2", "k", "1", "p", "9")},
	}

	pt1a := domain.SampleTableParams{
		Name: "pt_1_a",
		Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "9")},
	}

	tests := []shapeCase{
		{
			name: "DEFERRABLE INITIALLY DEFERRED の制約トリガーがある表にも入れ、外部キーを付け直す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE dch (id int, p int, CONSTRAINT fk_dch FOREIGN KEY (p) REFERENCES par (id));" +
				"CREATE FUNCTION noop() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;" +
				"CREATE CONSTRAINT TRIGGER ct_dch AFTER INSERT ON dch DEFERRABLE INITIALLY DEFERRED" +
				" FOR EACH ROW EXECUTE FUNCTION noop()",
			tables: []domain.SampleTableParams{
				{Name: "dch", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "9")}},
			},
			check: "SELECT conname, convalidated, (SELECT count(*) FROM dch) FROM pg_constraint WHERE contype = 'f'",
			want:  []string{"(fk_dch,f,1)"},
		},
		{
			name:   "列を 1 つも書かない行は、全部の列を既定値にする",
			setup:  "CREATE TABLE notes (id serial PRIMARY KEY, body text DEFAULT 'x')",
			tables: []domain.SampleTableParams{{Name: "notes", Rows: [][]domain.SampleCellParams{{}, {}}}},
			check:  "SELECT id, body FROM notes ORDER BY id",
			want:   []string{"(1,x)", "(2,x)"},
		},
		{
			name:    "63 バイトを超えるテーブルの名前は、切り詰めた名前のテーブルに入れずに断る",
			setup:   "CREATE TABLE " + ident(bytes63) + " (id int)",
			tables:  []domain.SampleTableParams{{Name: bytes66, Rows: [][]domain.SampleCellParams{cells("id", "5")}}},
			wantErr: ErrSampleNameTooLong,
			check:   "SELECT count(*) FROM " + ident(bytes63),
			want:    []string{"(0)"},
		},
		{
			name:  "63 バイトを超えるスキーマの名前は、切り詰めた名前のスキーマに入れずに断る",
			setup: "CREATE SCHEMA " + ident(bytes63) + "; CREATE TABLE " + ident(bytes63, "t") + " (id int)",
			tables: []domain.SampleTableParams{{
				Namespace: bytes66, Name: "t", Rows: [][]domain.SampleCellParams{cells("id", "5")},
			}},
			wantErr: ErrSampleNameTooLong,
			check:   "SELECT count(*) FROM " + ident(bytes63, "t"),
			want:    []string{"(0)"},
		},
		{
			name:  "63 バイトを超える列の名前は、切り詰めた名前の列に入れずに断る",
			setup: "CREATE TABLE t (id int, " + ident(bytes63) + " int)",
			tables: []domain.SampleTableParams{{
				Name: "t", Rows: [][]domain.SampleCellParams{cells("id", "1", bytes66, "5")},
			}},
			wantErr: ErrSampleNameTooLong,
			check:   "SELECT count(*) FROM t",
			want:    []string{"(0)"},
		},
		{
			name: "63 バイトの名前は入る",
			setup: "CREATE SCHEMA " + ident(ascii63) + "; CREATE TABLE " + ident(ascii63, bytes63) +
				" (" + ident(ascii63) + " int)",
			tables: []domain.SampleTableParams{{
				Namespace: ascii63, Name: bytes63, Rows: [][]domain.SampleCellParams{cells(ascii63, "5")},
			}},
			check: "SELECT count(*) FROM " + ident(ascii63, bytes63),
			want:  []string{"(1)"},
		},
		{
			name: "GENERATED ALWAYS AS IDENTITY の列に書いた値で入れる",
			setup: "CREATE TABLE ida (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, name text);" +
				"CREATE TABLE idd (id bigint GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY, name text)",
			tables: []domain.SampleTableParams{
				{Name: "ida", Rows: [][]domain.SampleCellParams{cells("id", "11", "name", "a"), cells("name", "b")}},
				{Name: "idd", Rows: [][]domain.SampleCellParams{cells("id", "21", "name", "c"), cells("name", "d")}},
			},
			check: "SELECT * FROM (SELECT id, name FROM ida UNION ALL SELECT id, name FROM idd) x ORDER BY name",
			want:  []string{"(11,a)", "(1,b)", "(21,c)", "(1,d)"},
		},
		{
			name: "相手の無い行がある外部キーだけを NOT VALID にし、ほかは元の定義で付け直す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE ch (id int PRIMARY KEY, p int, q int," +
				" CONSTRAINT fk_p FOREIGN KEY (p) REFERENCES par (id)," +
				" CONSTRAINT fk_q FOREIGN KEY (q) REFERENCES par (id) DEFERRABLE INITIALLY DEFERRED);" +
				"CREATE TABLE nv (id int PRIMARY KEY, p int);" +
				"ALTER TABLE nv ADD CONSTRAINT fk_nv FOREIGN KEY (p) REFERENCES par (id) NOT VALID;" +
				"CREATE TABLE ne (id int PRIMARY KEY, p int," +
				" CONSTRAINT fk_ne FOREIGN KEY (p) REFERENCES par (id) NOT ENFORCED)",
			tables: []domain.SampleTableParams{
				{Name: "ch", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "1", "q", "9")}},
				{Name: "nv", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "1")}},
				{Name: "ne", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "9")}},
				{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
			},
			check: "SELECT conname, convalidated, pg_get_constraintdef(oid) FROM pg_constraint" +
				" WHERE contype = 'f' ORDER BY conname",
			want: []string{
				`(fk_ne,f,"FOREIGN KEY (p) REFERENCES par(id) NOT ENFORCED")`,
				`(fk_nv,f,"FOREIGN KEY (p) REFERENCES par(id) NOT VALID")`,
				`(fk_p,t,"FOREIGN KEY (p) REFERENCES par(id)")`,
				`(fk_q,f,"FOREIGN KEY (q) REFERENCES par(id) DEFERRABLE INITIALLY DEFERRED NOT VALID")`,
			},
		},
		{
			name: "外部キーのコメントも付け直す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE ch (id int PRIMARY KEY, p int, q int," +
				" CONSTRAINT fk_p FOREIGN KEY (p) REFERENCES par (id)," +
				" CONSTRAINT fk_q FOREIGN KEY (q) REFERENCES par (id));" +
				"COMMENT ON CONSTRAINT fk_p ON ch IS '親が消えたら''困る''';" +
				"COMMENT ON CONSTRAINT fk_q ON ch IS '相手が無くてもよい'",
			tables: []domain.SampleTableParams{
				{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
				{Name: "ch", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "1", "q", "9")}},
			},
			check: "SELECT conname, convalidated, obj_description(oid, 'pg_constraint') FROM pg_constraint" +
				" WHERE contype = 'f' ORDER BY conname",
			want: []string{"(fk_p,t,親が消えたら'困る')", "(fk_q,f,相手が無くてもよい)"},
		},
		{
			name:   "パーティションの子の子に直接書いても、親から受け継いだ外部キーを外して入れる",
			setup:  partitionSetup,
			tables: []domain.SampleTableParams{pt1a},
			check:  partitionCheck,
			want:   []string{"(pt,fk_pt,1)", "(pt_1,fk_pt,1)", "(pt_1_a,fk_pt,1)"},
		},
		{
			name:   "パーティションにした表とその子を一緒に書いても、同じ外部キーを 1 回だけ外す",
			setup:  partitionSetup,
			tables: []domain.SampleTableParams{pt1a, pt},
			check:  partitionCheck,
			want:   []string{"(pt,fk_pt,2)", "(pt_1,fk_pt,2)", "(pt_1_a,fk_pt,2)"},
		},
		{
			name:   "パーティションにした表に書いた行が、子だけが持つ外部キーに当たっても入れる",
			setup:  ownForeignKeySetup + "ALTER TABLE pt_1 ADD CONSTRAINT fk_child FOREIGN KEY (p) REFERENCES par (id)",
			tables: []domain.SampleTableParams{pt},
			check:  foreignKeyCheck,
			want:   []string{"(pt_1,fk_child,f,)", "(pt_1_a,fk_child,f,)"},
		},
		{
			name:   "パーティションにした表と孫を一緒に書いても、子の外部キーを 1 回だけ外す",
			setup:  ownForeignKeySetup + "ALTER TABLE pt_1 ADD CONSTRAINT fk_child FOREIGN KEY (p) REFERENCES par (id)",
			tables: []domain.SampleTableParams{pt, pt1a},
			check:  foreignKeyCheck,
			want:   []string{"(pt_1,fk_child,f,)", "(pt_1_a,fk_child,f,)"},
		},
		{
			name: "パーティションにした表に書いた行が、孫（普通の表）だけが持つ外部キーに当たっても入れる",
			setup: ownForeignKeySetup +
				"ALTER TABLE pt_1_a ADD CONSTRAINT fk_grand FOREIGN KEY (p) REFERENCES par (id)",
			tables: []domain.SampleTableParams{pt},
			check:  foreignKeyCheck,
			want:   []string{"(pt_1_a,fk_grand,f,)"},
		},
		{
			name: "子と孫が受け継いだ外部キーのコメントも付け直す",
			setup: partitionSetup + ";COMMENT ON CONSTRAINT fk_pt ON pt_1 IS '子のコメント';" +
				"COMMENT ON CONSTRAINT fk_pt ON pt_1_a IS '孫のコメント'",
			tables: []domain.SampleTableParams{{
				Name: "pt_1", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "9")},
			}},
			check: foreignKeyCheck,
			want:  []string{"(pt,fk_pt,f,)", "(pt_1,fk_pt,f,子のコメント)", "(pt_1_a,fk_pt,f,孫のコメント)"},
		},
		{
			name: "自分の名前の外部キーを持ったまま ATTACH した子と孫は、元の名前とコメントに戻す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE at (id int, k int, s int, p int, PRIMARY KEY (id, k, s)," +
				" CONSTRAINT fk_at FOREIGN KEY (p) REFERENCES par (id)) PARTITION BY LIST (k);" +
				"CREATE TABLE at_1 (id int NOT NULL, k int NOT NULL, s int NOT NULL, p int, PRIMARY KEY (id, k, s)," +
				" CONSTRAINT fk_at_1_own FOREIGN KEY (p) REFERENCES par (id)) PARTITION BY LIST (s);" +
				"CREATE TABLE at_1_a (id int NOT NULL, k int NOT NULL, s int NOT NULL, p int, PRIMARY KEY (id, k, s)," +
				" CONSTRAINT fk_at_1_a_own FOREIGN KEY (p) REFERENCES par (id));" +
				"COMMENT ON CONSTRAINT fk_at_1_own ON at_1 IS '子のコメント';" +
				"ALTER TABLE at_1 ATTACH PARTITION at_1_a FOR VALUES IN (1);" +
				"ALTER TABLE at ATTACH PARTITION at_1 FOR VALUES IN (1)",
			tables: []domain.SampleTableParams{{
				Name: "at_1_a", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "s", "1", "p", "9")},
			}},
			check: foreignKeyCheck,
			want:  []string{"(at,fk_at,f,)", "(at_1,fk_at_1_own,f,子のコメント)", "(at_1_a,fk_at_1_a_own,f,)"},
		},
		{
			name: "同じ表を指す 2 つの外部キーで、子の名前が入れ替わっていても元に戻す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE sw (id int, k int, a int, b int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_a FOREIGN KEY (a) REFERENCES par (id)," +
				" CONSTRAINT fk_b FOREIGN KEY (b) REFERENCES par (id)) PARTITION BY LIST (k);" +
				"CREATE TABLE sw_1 (id int NOT NULL, k int NOT NULL, a int, b int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_b FOREIGN KEY (a) REFERENCES par (id)," +
				" CONSTRAINT fk_a FOREIGN KEY (b) REFERENCES par (id));" +
				"COMMENT ON CONSTRAINT fk_b ON sw_1 IS 'aの子';" +
				"COMMENT ON CONSTRAINT fk_a ON sw_1 IS 'bの子';" +
				"ALTER TABLE sw ATTACH PARTITION sw_1 FOR VALUES IN (1)",
			tables: []domain.SampleTableParams{
				{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
				{Name: "sw_1", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "a", "1", "b", "1")}},
			},
			check: definitionCheck,
			want: []string{
				`(sw,fk_a,"FOREIGN KEY (a) REFERENCES par(id)",)`,
				`(sw,fk_b,"FOREIGN KEY (b) REFERENCES par(id)",)`,
				`(sw_1,fk_a,"FOREIGN KEY (b) REFERENCES par(id)",bの子)`,
				`(sw_1,fk_b,"FOREIGN KEY (a) REFERENCES par(id)",aの子)`,
			},
		},
		{
			name: "子が親の外部キーと同じ名前の自分の外部キーを持っていても、親に書いた行を入れて名前を戻す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE p (id int, k int, a int, b int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk FOREIGN KEY (a) REFERENCES par (id)) PARTITION BY LIST (k);" +
				"CREATE TABLE c (id int NOT NULL, k int NOT NULL, a int, b int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_own FOREIGN KEY (a) REFERENCES par (id)," +
				" CONSTRAINT fk FOREIGN KEY (b) REFERENCES par (id));" +
				"ALTER TABLE p ATTACH PARTITION c FOR VALUES IN (1)",
			tables: []domain.SampleTableParams{
				{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
				{Name: "p", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "a", "1", "b", "1")}},
			},
			check: definitionCheck,
			want: []string{
				`(c,fk,"FOREIGN KEY (b) REFERENCES par(id)",)`,
				`(c,fk_own,"FOREIGN KEY (a) REFERENCES par(id)",)`,
				`(p,fk,"FOREIGN KEY (a) REFERENCES par(id)",)`,
			},
		},
		{
			name: "子が親から受け継いだ外部キーと同じ定義の自分の外部キーも持つとき、2 つのまま付け直す",
			setup: ownForeignKeySetup + "ALTER TABLE pt ADD CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES par (id);" +
				"ALTER TABLE pt_1_a ADD CONSTRAINT fk_dup FOREIGN KEY (p) REFERENCES par (id)",
			tables: []domain.SampleTableParams{pt},
			check: "SELECT conrelid::regclass, conname, conparentid = 0 FROM pg_constraint WHERE contype = 'f'" +
				" ORDER BY conrelid::regclass::text, conname",
			want: []string{"(pt,fk_pt,t)", "(pt_1,fk_pt,f)", "(pt_1_a,fk_dup,t)", "(pt_1_a,fk_pt,f)"},
		},
		{
			name: "参照される側がパーティションにした表のときにできる複製の、名前とコメントも元に戻す",
			setup: referencedPartitionSetup +
				"CREATE TABLE torp (id int PRIMARY KEY, p int," +
				" CONSTRAINT fk_torp FOREIGN KEY (p) REFERENCES rp (id));" +
				"COMMENT ON CONSTRAINT fk_torp ON torp IS '親のコメント';" + labelReferencedClones,
			tables: []domain.SampleTableParams{
				rp,
				{Name: "torp", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "1")}},
			},
			check: cloneCheck,
			want: []string{
				"(torp,fk_to_rp_1,t,fk_torp,rp_1の複製)",
				"(torp,fk_to_rp_1_a,t,fk_to_rp_1,rp_1_aの複製)",
				"(torp,fk_to_rp_2,t,fk_torp,rp_2の複製)",
				"(torp,fk_torp,t,,親のコメント)",
			},
		},
		{
			name: "両側がパーティションにした表でも、参照される側のための複製と、子が受け継いだものを元に戻す",
			setup: referencedPartitionSetup +
				"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES rp (id)) PARTITION BY LIST (k);" +
				"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1);" +
				"COMMENT ON CONSTRAINT fk_pt ON pt_1 IS '子のコメント';" + labelReferencedClones,
			tables: []domain.SampleTableParams{
				rp,
				{Name: "pt", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "1")}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_pt,t,,)",
				"(pt,fk_to_rp_1,t,fk_pt,rp_1の複製)",
				"(pt,fk_to_rp_1_a,t,fk_to_rp_1,rp_1_aの複製)",
				"(pt,fk_to_rp_2,t,fk_pt,rp_2の複製)",
				"(pt_1,fk_pt,t,fk_pt,子のコメント)",
			},
		},
		{
			name: "親より先に作って ATTACH した子が、親と同じ定義の自分の外部キーも持つとき、子の外部キーと複製を残す",
			setup: referencedPartitionSetup +
				"CREATE TABLE pt_1 (id int NOT NULL, k int NOT NULL, p int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_extra FOREIGN KEY (p) REFERENCES rp (id)," +
				" CONSTRAINT fk_own FOREIGN KEY (p) REFERENCES rp (id));" +
				"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES rp (id)) PARTITION BY LIST (k);" +
				"ALTER TABLE pt ATTACH PARTITION pt_1 FOR VALUES IN (1);" + labelReferencedClones + ";" +
				"COMMENT ON CONSTRAINT fk_own ON pt_1 IS '子の外部キー'",
			tables: []domain.SampleTableParams{
				rp,
				{Name: "pt", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "1")}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_pt,t,,)",
				"(pt,fk_to_rp_1,t,fk_pt,rp_1の複製)",
				"(pt,fk_to_rp_1_a,t,fk_to_rp_1,rp_1_aの複製)",
				"(pt,fk_to_rp_2,t,fk_pt,rp_2の複製)",
				"(pt_1,fk_extra,t,fk_pt,)",
				"(pt_1,fk_own,t,,子の外部キー)",
				"(pt_1,fk_to_rp_1,t,fk_own,rp_1の複製)",
				"(pt_1,fk_to_rp_1_a,t,fk_to_rp_1,rp_1_aの複製)",
				"(pt_1,fk_to_rp_2,t,fk_own,rp_2の複製)",
			},
		},
		{
			name: "書かない兄弟のパーティションが、親と同じ定義の自分の外部キーも持つとき、その外部キーを残す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE pt_2 (id int NOT NULL, k int NOT NULL, p int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_extra FOREIGN KEY (p) REFERENCES par (id)," +
				" CONSTRAINT fk_own FOREIGN KEY (p) REFERENCES par (id));" +
				"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES par (id)) PARTITION BY LIST (k);" +
				"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1);" +
				"ALTER TABLE pt ATTACH PARTITION pt_2 FOR VALUES IN (2);" +
				"COMMENT ON CONSTRAINT fk_own ON pt_2 IS '子の外部キー'",
			tables: []domain.SampleTableParams{
				{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
				{Name: "pt_1", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "1")}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_pt,t,,)",
				"(pt_1,fk_pt,t,fk_pt,)",
				"(pt_2,fk_extra,t,fk_pt,)",
				"(pt_2,fk_own,t,,子の外部キー)",
			},
		},
		{
			name: "列の並びが親と違う書かない兄弟が、親と同じ定義の自分の外部キーも持つとき、その外部キーを残す",
			setup: "CREATE TABLE par (id int PRIMARY KEY);" +
				"CREATE TABLE pt_2 (p int, k int NOT NULL, id int NOT NULL, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_extra FOREIGN KEY (p) REFERENCES par (id)," +
				" CONSTRAINT fk_own FOREIGN KEY (p) REFERENCES par (id));" +
				"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES par (id)) PARTITION BY LIST (k);" +
				"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1);" +
				"ALTER TABLE pt ATTACH PARTITION pt_2 FOR VALUES IN (2);" +
				"COMMENT ON CONSTRAINT fk_own ON pt_2 IS '子の外部キー'",
			tables: []domain.SampleTableParams{
				{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
				{Name: "pt_1", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "1")}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_pt,t,,)",
				"(pt_1,fk_pt,t,fk_pt,)",
				"(pt_2,fk_extra,t,fk_pt,)",
				"(pt_2,fk_own,t,,子の外部キー)",
			},
		},
		{
			name: "書かない兄弟が持つ、親と定義の違う自分の外部キーは外さず、もとから相手の無い行があっても検証済みのまま残す",
			setup: siblingOwnForeignKeySetup +
				"SET session_replication_role = replica;" +
				"INSERT INTO pt VALUES (1, 2, NULL, 99);" +
				"RESET session_replication_role",
			tables: siblingOwnForeignKeyTables,
			check:  cloneCheck,
			want: []string{
				"(pt,fk_pt,t,,)",
				"(pt_1,fk_pt,t,fk_pt,)",
				"(pt_2,fk_o,t,,)",
				"(pt_2,fk_pt,t,fk_pt,)",
			},
		},
		{
			name: "書かない兄弟の持ち主が別のロールでも、親と定義の違う兄弟の外部キーには触らずに入れる",
			setup: "CREATE ROLE erv_shape_writer LOGIN PASSWORD 'writer';" +
				"CREATE ROLE erv_shape_sibling;" + siblingOwnForeignKeySetup +
				"ALTER TABLE par OWNER TO erv_shape_writer;" +
				"ALTER TABLE pt OWNER TO erv_shape_writer;" +
				"ALTER TABLE pt_1 OWNER TO erv_shape_writer;" +
				"ALTER TABLE pt_2 OWNER TO erv_shape_sibling;" +
				"ALTER TABLE other OWNER TO erv_shape_sibling",
			writer: "erv_shape_writer:writer",
			tables: siblingOwnForeignKeyTables,
			check:  cloneCheck,
			want: []string{
				"(pt,fk_pt,t,,)",
				"(pt_1,fk_pt,t,fk_pt,)",
				"(pt_2,fk_o,t,,)",
				"(pt_2,fk_pt,t,fk_pt,)",
			},
		},
		{
			name:  "NOT VALID の外部キーを受け継いだ子のうち、検証済みだったものは検証済みに戻す",
			setup: notValidParentSetup,
			tables: []domain.SampleTableParams{
				{Name: "par", Rows: [][]domain.SampleCellParams{cells("id", "1")}},
				{Name: "pt", Rows: [][]domain.SampleCellParams{
					cells("id", "1", "k", "1", "p", "1"), cells("id", "1", "k", "3", "p", "1"),
				}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_nv,f,,)",
				"(pt_1,fk_nv,t,fk_nv,)",
				"(pt_2,fk_nv,f,fk_nv,)",
				"(pt_3,fk_own,t,fk_nv,)",
			},
		},
		{
			name:  "検証済みだった子に相手の無い行を入れたときは、その子を NOT VALID のままにする",
			setup: notValidParentSetup,
			tables: []domain.SampleTableParams{
				{Name: "pt", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "9")}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_nv,f,,)",
				"(pt_1,fk_nv,f,fk_nv,)",
				"(pt_2,fk_nv,f,fk_nv,)",
				"(pt_3,fk_own,t,fk_nv,)",
			},
		},
		{
			name:  "NOT VALID の外部キーの、参照される側のための複製のうち、検証済みだったものは検証済みに戻す",
			setup: notValidCloneSetup,
			tables: []domain.SampleTableParams{
				{Name: "rpv", Rows: [][]domain.SampleCellParams{cells("id", "101")}},
				{Name: "t", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "101")}},
			},
			check: cloneCheck,
			want: []string{
				"(t,fk_nv,f,,)",
				"(t,fk_to_rpv_1,f,fk_nv,rpv_1の複製)",
				"(t,fk_to_rpv_2,t,fk_nv,rpv_2の複製)",
			},
		},
		{
			name:  "検証済みだった複製に相手の無い行を入れたときは、その複製を NOT VALID のままにする",
			setup: notValidCloneSetup,
			tables: []domain.SampleTableParams{
				{Name: "t", Rows: [][]domain.SampleCellParams{cells("id", "1", "p", "150")}},
			},
			check: cloneCheck,
			want: []string{
				"(t,fk_nv,f,,)",
				"(t,fk_to_rpv_1,f,fk_nv,rpv_1の複製)",
				"(t,fk_to_rpv_2,f,fk_nv,rpv_2の複製)",
			},
		},
		{
			name: "両側がパーティションにした表で相手の無い行を入れたときは、検証済みだった複製を NOT VALID のままにする",
			setup: partitionedClonePartitions +
				"CREATE TABLE rpp_2 PARTITION OF rpp FOR VALUES FROM (100) TO (200);" +
				"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)," +
				" CONSTRAINT fk_pt FOREIGN KEY (p) REFERENCES rpp (id)) PARTITION BY LIST (k);" +
				"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1);" + labelReferencedClones,
			tables: []domain.SampleTableParams{
				{Name: "pt", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "150")}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_pt,f,,)",
				"(pt,fk_to_rpp_1,f,fk_pt,rpp_1の複製)",
				"(pt,fk_to_rpp_2,f,fk_pt,rpp_2の複製)",
				"(pt_1,fk_pt,f,fk_pt,)",
			},
		},
		{
			name: "パーティションにした表の NOT VALID の外部キーの、検証済みだった複製は、相手の無い行を入れたら NOT VALID のままにする",
			setup: partitionedClonePartitions +
				"CREATE TABLE pt (id int, k int, p int, PRIMARY KEY (id, k)) PARTITION BY LIST (k);" +
				"CREATE TABLE pt_1 PARTITION OF pt FOR VALUES IN (1);" +
				"ALTER TABLE pt ADD CONSTRAINT fk_nv FOREIGN KEY (p) REFERENCES rpp (id) NOT VALID;" +
				"CREATE TABLE rpp_2 PARTITION OF rpp FOR VALUES FROM (100) TO (200);" + labelReferencedClones + ";" +
				"ALTER TABLE pt VALIDATE CONSTRAINT fk_to_rpp_2",
			tables: []domain.SampleTableParams{
				{Name: "pt", Rows: [][]domain.SampleCellParams{cells("id", "1", "k", "1", "p", "150")}},
			},
			check: cloneCheck,
			want: []string{
				"(pt,fk_nv,f,,)",
				"(pt,fk_to_rpp_1,f,fk_nv,rpp_1の複製)",
				"(pt,fk_to_rpp_2,f,fk_nv,rpp_2の複製)",
				"(pt_1,fk_nv,f,fk_nv,)",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testShape(t, server, tt)
		})
	}
}

func testDesign(t *testing.T, db domain.DatabaseURL) {
	t.Helper()

	if err := NewSampleRowsWriter().Write(t.Context(), db, designRows(t)); err != nil {
		t.Fatal(err)
	}

	conn := connectT(t, db)

	checks := []struct {
		label string
		sql   string
		args  []any
		want  []string
	}{
		{
			label: "段階 2 customers を結合する", sql: designJoinSQL,
			want: []string{"(101,11,7)", "(102,11,7)", "(103,12,7)", "(105,13,9)"},
		},
		{label: "結合の相手が無い注文", sql: unmatchedOrdersSQL, want: []string{"(104,14)"}},
		{
			label: "デザインの SQL（$1 = 7）", sql: designSQL, args: []any{"7"},
			want: []string{"(青葉商事,20500)", "(北星工業,4200)"},
		},
		{
			label: "入れた後の外部キー（名前, 検証済みか）",
			sql:   "SELECT conname, convalidated FROM pg_constraint WHERE contype = 'f' ORDER BY conname",
			want:  []string{"(fk_invoices_customer_id,t)", "(fk_orders_customer_id,f)", "(fk_products_category_id,t)"},
		},
	}
	for _, c := range checks {
		got := queryRows(t, conn, c.sql, c.args...)
		t.Logf("%s: %v", c.label, got)

		if !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", c.label, got, c.want)
		}
	}

	_, err := conn.Exec(t.Context(),
		"INSERT INTO orders (id, customer_id, status, amount, ordered_at) VALUES (999, 99, 'placed', 1, now())")
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.ConstraintName != "fk_orders_customer_id" {
		t.Errorf("insert after restore: err = %v, want the foreign key fk_orders_customer_id to refuse it", err)
	}

	// 付け直して NOT VALID になった外部キーのある DB に、もう一度入れられる（定義に NOT VALID を二重に付けない）。
	again := sampleRows(t, domain.SampleTableParams{Name: "orders", Rows: [][]domain.SampleCellParams{
		cells("id", "106", "customer_id", "15", "status", "placed", "amount", "1", "ordered_at", "2026-11-06"),
	}})
	if err := NewSampleRowsWriter().Write(t.Context(), db, again); err != nil {
		t.Errorf("write again: %v", err)
	}
}

func testRefuses(t *testing.T, server domain.DatabaseURL, tt refuseCase) {
	t.Helper()

	db := migratedDatabase(t, server)

	err := NewSampleRowsWriter().Write(t.Context(), db, sampleRows(t, tt.tables...))
	t.Logf("err: %v", err)

	if err == nil || !strings.Contains(err.Error(), tt.wantInErr) {
		t.Fatalf("err = %v, want it to contain %q", err, tt.wantInErr)
	}

	if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
		t.Errorf("err = %v, want %v", err, tt.wantErr)
	}

	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if tt.constraint != "" && (!ok || pgErr.ConstraintName != tt.constraint) {
		t.Errorf("err = %v, want the constraint %s", err, tt.constraint)
	}

	conn := connectT(t, db)
	if got := queryRows(t, conn, "SELECT count(*) FROM customers"); !slices.Equal(got, []string{"(0)"}) {
		t.Errorf("customers after the error = %v, want none", got)
	}

	validated := queryRows(t, conn, "SELECT conname FROM pg_constraint WHERE contype = 'f' AND convalidated")
	if len(validated) != 3 {
		t.Errorf("validated foreign keys after the error = %v, want all 3 kept", validated)
	}
}

// designRows は、デザインの行。orders を customers より先に書き、書く順を問わないことも確かめる。
// 注文 104 の取引先 14 は customers に無く、外部キー fk_orders_customer_id の相手が無い。
func designRows(t *testing.T) domain.SampleRows {
	t.Helper()

	order := func(id, customer, amount, day string) []domain.SampleCellParams {
		return cells("id", id, "customer_id", customer, "status", "placed",
			"amount", amount, "ordered_at", "2026-11-"+day)
	}

	return sampleRows(t,
		domain.SampleTableParams{Name: "orders", Rows: [][]domain.SampleCellParams{
			order("101", "11", "12000", "01"),
			order("102", "11", "8500", "02"),
			order("103", "12", "4200", "03"),
			order("104", "14", "3000", "04"),
			order("105", "13", "9900", "05"),
		}},
		domain.SampleTableParams{Name: "customers", Rows: [][]domain.SampleCellParams{
			cells("id", "11", "tenant_id", "7", "code", "C11", "name", "青葉商事"),
			cells("id", "12", "tenant_id", "7", "code", "C12", "name", "北星工業"),
			cells("id", "13", "tenant_id", "9", "code", "C13", "name", "南風物産"),
		}},
	)
}

// migratedDatabase は、server に作業用の DB を作り、examples/postgres のマイグレーションを版の順に全部流す。
func migratedDatabase(t *testing.T, server domain.DatabaseURL) domain.DatabaseURL {
	t.Helper()

	db := provide(t, server).URL
	conn := connectT(t, db)

	files, err := filepath.Glob(filepath.Join("..", "..", "..", "examples", "postgres", "db", "migration", "V*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations: %v %v", files, err)
	}

	slices.SortFunc(files, func(a, b string) int { return fileVersion(t, a).Compare(fileVersion(t, b)) })

	for _, f := range files {
		sql, readErr := os.ReadFile(f)
		if readErr != nil {
			t.Fatal(readErr)
		}

		execSQL(t, conn, string(sql))
	}

	return db
}

// fileVersion は、Flyway のファイル名（V1_0_15__name.sql）の版を返す。
func fileVersion(t *testing.T, path string) domain.MigrationVersion {
	t.Helper()

	v, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(path), "V"), "__")

	mv, err := domain.ParseMigrationVersion(v)
	if err != nil {
		t.Fatal(err)
	}

	return mv
}

// appUser は、server に superuser でない利用者（DB を作れるだけ）を作り、その利用者の接続先を返す。
func appUser(t *testing.T, server domain.DatabaseURL) domain.DatabaseURL {
	t.Helper()

	execSQL(t, connectT(t, server), "CREATE ROLE erv_app LOGIN PASSWORD 'app' CREATEDB NOSUPERUSER")

	u, err := url.Parse(server.Reveal())
	if err != nil {
		t.Fatal(err)
	}

	u.User = url.UserPassword("erv_app", "app")

	return mustURL(t, u.String())
}

// queryRows は、sql の行を 1 行ずつ PostgreSQL の行の文字列（(101,11,7) の形）で返す。
func queryRows(t *testing.T, conn *pgx.Conn, sql string, args ...any) []string {
	t.Helper()

	rows, err := conn.Query(t.Context(), "SELECT r::text FROM ("+sql+") AS r", args...)
	if err != nil {
		t.Fatal(err)
	}

	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}

	return got
}

// cells は、列の名前と値を交互に並べたものから、仮の行 1 つを作る。
func cells(kv ...string) []domain.SampleCellParams {
	out := make([]domain.SampleCellParams, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, domain.SampleCellParams{Column: kv[i], Value: domain.SampleText(kv[i+1])})
	}

	return out
}

func sampleRows(t *testing.T, tables ...domain.SampleTableParams) domain.SampleRows {
	t.Helper()

	rows, err := domain.NewSampleRows(domain.SampleRowsParams{Tables: tables})
	if err != nil {
		t.Fatal(err)
	}

	return rows
}

func testShape(t *testing.T, server domain.DatabaseURL, tt shapeCase) {
	t.Helper()

	db := provide(t, server).URL
	conn := connectT(t, db)
	execSQL(t, conn, tt.setup)

	writeTo := db
	if tt.writer != "" {
		u, parseErr := url.Parse(db.Reveal())
		if parseErr != nil {
			t.Fatal(parseErr)
		}

		user, password, _ := strings.Cut(tt.writer, ":")
		u.User = url.UserPassword(user, password)
		writeTo = mustURL(t, u.String())
	}

	err := NewSampleRowsWriter().Write(t.Context(), writeTo, sampleRows(t, tt.tables...))
	t.Logf("err: %v", err)

	if !errors.Is(err, tt.wantErr) {
		t.Fatalf("err = %v, want %v", err, tt.wantErr)
	}

	if got := queryRows(t, conn, tt.check); !slices.Equal(got, tt.want) {
		t.Errorf("%s = %v, want %v", tt.check, got, tt.want)
	}
}
