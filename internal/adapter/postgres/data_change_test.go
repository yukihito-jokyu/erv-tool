package postgres

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestRowLog(t *testing.T) {
	t.Parallel()

	type op = rowLogOp

	query := func(inTx bool) op { return op{query: true, inTx: inTx} }
	add := func(rows int64) op { return op{rows: rows} }
	apply := func(step domain.PostgresTransactionStep, name string) op { return op{step: step, name: name} }

	tests := []struct {
		name string
		ops  []op
		// want は、残った変えた行の行数の並び。
		want []int64
	}{
		{
			name: "1 つの問い合わせの BEGIN の前の文も、ROLLBACK で取り消す",
			ops: []op{
				query(false), add(1), query(false), add(2), apply(domain.PostgresTxBegin, ""), add(3),
				apply(domain.PostgresTxRollback, ""),
			},
			want: []int64{1},
		},
		{
			name: "BEGIN の無い ROLLBACK は、同じ問い合わせの前の文だけを取り消す",
			ops: []op{
				query(false), add(1), query(false), add(2), apply(domain.PostgresTxRollback, ""),
				query(false), apply(domain.PostgresTxRollback, ""),
			},
			want: []int64{1},
		},
		{
			name: "問い合わせをまたいだ BEGIN から ROLLBACK までを取り消す",
			ops: []op{
				query(false), add(1), query(false), apply(domain.PostgresTxBegin, ""), query(true), add(2),
				query(true), apply(domain.PostgresTxRollback, ""), query(false), add(3),
			},
			want: []int64{1, 3},
		},
		{
			name: "COMMIT した後の ROLLBACK は、COMMIT の前を取り消さない",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), add(1), apply(domain.PostgresTxCommit, ""), add(2),
				apply(domain.PostgresTxRollback, ""),
			},
			want: []int64{1},
		},
		{
			name: "同じ名前のセーブポイントは、新しいほうまで戻し、RELEASE で古いほうが残る",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), add(1), apply(domain.PostgresTxSavepoint, "x"), add(2),
				apply(domain.PostgresTxSavepoint, "x"), add(3), apply(domain.PostgresTxRollbackTo, "x"),
				apply(domain.PostgresTxRollbackTo, "x"), add(4), apply(domain.PostgresTxRelease, "x"), add(5),
				apply(domain.PostgresTxRollbackTo, "x"),
			},
			want: []int64{1},
		},
		{
			name: "ROLLBACK TO の後もセーブポイントは残り、その後ろのセーブポイントは消える",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), apply(domain.PostgresTxSavepoint, "a"), add(1),
				apply(domain.PostgresTxSavepoint, "b"), add(2), apply(domain.PostgresTxRollbackTo, "a"), add(3),
				apply(domain.PostgresTxRollbackTo, "b"), apply(domain.PostgresTxCommit, ""),
			},
			want: []int64{3},
		},
		{
			name: "名前の分からないセーブポイントが 1 つだけなら、どの名前の ROLLBACK TO もそこまで戻す",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), add(1), apply(domain.PostgresTxSavepoint, ""), add(2),
				apply(domain.PostgresTxRollbackTo, "sp"), add(3),
			},
			want: []int64{1, 3},
		},
		{
			name: "戻す先が 2 つ以上ありうれば、いちばん古いものまで戻し、戻したかもしれない行を分からないものにする",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), add(1), apply(domain.PostgresTxSavepoint, "a"), add(2),
				apply(domain.PostgresTxSavepoint, ""), add(3), apply(domain.PostgresTxRollbackTo, "a"), add(4),
			},
			want: []int64{1, -1, 4},
		},
		{
			name: "名前の分からない ROLLBACK TO の後に戻しても、分からないものは消さない",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), add(1), apply(domain.PostgresTxSavepoint, "a"), add(2),
				apply(domain.PostgresTxSavepoint, "b"), add(3), apply(domain.PostgresTxRollbackTo, ""), add(4),
				apply(domain.PostgresTxRollbackTo, "b"), add(5),
			},
			want: []int64{1, -1, 5},
		},
		{
			name: "名前の分からない RELEASE の後は、消したかもしれないセーブポイントまで戻すと分からないものにする",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), apply(domain.PostgresTxSavepoint, "a"), add(1),
				apply(domain.PostgresTxSavepoint, "a"), add(2), apply(domain.PostgresTxRelease, ""),
				apply(domain.PostgresTxRollbackTo, "a"), add(3),
			},
			want: []int64{-1, 3},
		},
		{
			name: "無いセーブポイントの名前は、何も取り消さない",
			ops: []op{
				query(false), apply(domain.PostgresTxBegin, ""), add(1), apply(domain.PostgresTxRollbackTo, "x"),
				apply(domain.PostgresTxRelease, "x"),
			},
			want: []int64{1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var l rowLog
			for _, o := range tt.ops {
				o.do(t, &l)
			}

			var got []int64

			for _, c := range l.all() {
				n, _ := c.Rows()
				if c.Kind() == domain.DataChangeUnknown {
					n = -1
				}

				got = append(got, n)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("rows = %v, want %v", got, tt.want)
			}
		})
	}
}

// rowLogOp は、rowLog への 1 つの操作。query なら startQuery(inTx)、rows > 0 なら rows 行の add、ほかは apply(step, name)。
// 名前の分からないセーブポイントは、空の名前で表す。
type rowLogOp struct {
	query bool
	inTx  bool
	rows  int64
	step  domain.PostgresTransactionStep
	name  string
}

func (o rowLogOp) do(t *testing.T, l *rowLog) {
	t.Helper()

	switch {
	case o.query:
		l.startQuery(o.inTx)
	case o.rows > 0:
		l.add(mustDataChange(t, o.rows))
	default:
		if err := l.apply(o.step, o.name); err != nil {
			t.Fatalf("apply: %v", err)
		}
	}
}

func TestPairStatements(t *testing.T) {
	t.Parallel()

	tags := func(s ...string) []pgconn.CommandTag {
		out := make([]pgconn.CommandTag, 0, len(s))
		for _, tag := range s {
			out = append(out, pgconn.NewCommandTag(tag))
		}

		return out
	}

	tests := []struct {
		name string
		sql  string
		tags []pgconn.CommandTag
		// want は、組めたときの文の数。組めなければ -1。
		want int
	}{
		{
			name: "空の文を除いて組む",
			sql:  "INSERT INTO t VALUES (1);; COPY t TO '/x';",
			tags: tags("INSERT 0 1", "COPY 1"),
			want: 2,
		},
		{
			name: "WITH・EXECUTE は、どの行を変えたタグとも組む",
			sql:  "WITH x AS (SELECT 1) INSERT INTO t SELECT 1; EXECUTE q;",
			tags: tags("INSERT 0 1", "UPDATE 2"),
			want: 2,
		},
		{name: "コメントだけの問い合わせは、0 個の文と組む", sql: "-- コメントだけ\n", want: 0},
		{name: "数が合わなければ組まない", sql: "INSERT INTO t VALUES (1); SELECT 1;", tags: tags("INSERT 0 1"), want: -1},
		{
			name: "行を変えたタグの語が文と違えば組まない",
			sql:  "SELECT 1; INSERT INTO t VALUES (1);",
			tags: tags("INSERT 0 1", "SELECT 1"),
			want: -1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := pairStatements(tt.sql, tt.tags, encodings{server: "UTF8", client: "UTF8"})
			if (!ok && tt.want != -1) || (ok && len(got) != tt.want) {
				t.Errorf("pairStatements(%q) = %d statements (ok %v), want %d", tt.sql, len(got), ok, tt.want)
			}
		})
	}
}

func TestLookupSafety(t *testing.T) {
	t.Parallel()

	items := domain.PostgresNameChange{
		Unqualified: true, Names: []domain.PostgresRelation{{Schema: "pg_temp", Name: "items"}},
	}

	tests := []struct {
		name          string
		sql           string
		atEnd         domain.PostgresNameChange
		idleAfter     bool
		eventTriggers bool
		want          []bool
		wantAtEnd     domain.PostgresNameChange
	}{
		{
			name: "ON COMMIT DROP の一時表を作り、問い合わせの後にトランザクションが終わっていれば、スキーマを書いていない文は引かない",
			sql: "CREATE TEMP TABLE items (id int) ON COMMIT DROP; INSERT INTO items VALUES (1);" +
				" INSERT INTO log VALUES (1); INSERT INTO public.log VALUES (1)",
			idleAfter: true,
			want:      []bool{false, false, true},
		},
		{
			name: "ON COMMIT DROP の一時表に足し、後ろの COMMIT でトランザクションが終わるなら引かない",
			sql:  "BEGIN; CREATE TEMP TABLE items (id int) ON COMMIT DROP; INSERT INTO items VALUES (1); COMMIT",
			want: []bool{false},
		},
		{
			name:  "COMMIT の後ろの文は、前のトランザクションの ON COMMIT DROP の一時表を見ない",
			sql:   "BEGIN; CREATE TEMP TABLE items (id int) ON COMMIT DROP; COMMIT; INSERT INTO items VALUES (1)",
			atEnd: items, idleAfter: true,
			want: []bool{true},
		},
		{
			name:  "ROLLBACK の後ろの文は、取り消した ON COMMIT DROP の一時表を見ない",
			sql:   "BEGIN; CREATE TEMP TABLE items (id int) ON COMMIT DROP; ROLLBACK; INSERT INTO items VALUES (1)",
			atEnd: items, idleAfter: true,
			want: []bool{true},
		},
		{
			name: "ROLLBACK TO で取り消した一時表は見ない",
			sql: "BEGIN; SAVEPOINT a; CREATE TEMP TABLE items (id int) ON COMMIT DROP; ROLLBACK TO a;" +
				" INSERT INTO items VALUES (1); COMMIT",
			idleAfter: true,
			want:      []bool{true},
		},
		{
			name: "前の問い合わせのセーブポイントまでの ROLLBACK TO では、一時表を取り消したか分からないので引かない",
			sql: "CREATE TEMP TABLE items (id int) ON COMMIT DROP; ROLLBACK TO a; INSERT INTO items VALUES (1);" +
				" COMMIT",
			idleAfter: true,
			want:      []bool{false},
		},
		{
			name: "スキーマを書いた対象は、ほかのスキーマの一時表があっても引く",
			sql: "CREATE TEMP TABLE items (id int) ON COMMIT DROP; INSERT INTO public.items VALUES (1);" +
				" INSERT INTO pg_temp.items VALUES (1)",
			idleAfter: true,
			want:      []bool{true, false},
		},
		{
			name:      "DO の中の SET LOCAL の後ろでトランザクションが終われば引かない",
			sql:       "DO $$ BEGIN SET LOCAL search_path TO s1; END $$; INSERT INTO items VALUES (1)",
			idleAfter: true,
			want:      []bool{false},
		},
		{
			name: "ON COMMIT DROP の一時表は、トランザクションが続いていれば引く",
			sql:  "CREATE TEMP TABLE items (id int) ON COMMIT DROP; INSERT INTO items VALUES (1)",
			want: []bool{true}, wantAtEnd: items,
		},
		{
			name: "前の問い合わせの ON COMMIT DROP の一時表も見る",
			sql:  "INSERT INTO items VALUES (1); COMMIT", atEnd: items, idleAfter: true,
			want: []bool{false},
		},
		{
			name: "後ろの SELECT … INTO が同じ名前を作れば引かない",
			sql:  "INSERT INTO items VALUES (1); SELECT * INTO TEMP items FROM items", idleAfter: true,
			want: []bool{false},
		},
		{
			name: "名前の引き方を変えない SET LOCAL の後ろの COMMIT では、テーブルを引く",
			sql:  "BEGIN; SET LOCAL lock_timeout = '5s'; INSERT INTO t VALUES (1); COMMIT", idleAfter: true,
			want: []bool{true},
		},
		{
			name: "SET LOCAL search_path の後ろで COMMIT すれば引かない",
			sql:  "BEGIN; SET LOCAL search_path TO s1; INSERT INTO t VALUES (1); COMMIT", idleAfter: true,
			want: []bool{false},
		},
		{
			name: "後ろの SET が search_path を変えるなら引かず、名前の引き方を変えない設定なら引く",
			sql: "INSERT INTO t VALUES (1); SET search_path TO s1;" +
				" INSERT INTO t VALUES (2); SET statement_timeout = 0",
			idleAfter: true,
			want:      []bool{false, true},
		},
		{
			name:      "後ろの ALTER が update という列を CASCADE で消すなら、スキーマを書いていない文は引かない",
			sql:       "INSERT INTO v VALUES (1, 1); ALTER TABLE a.t DROP COLUMN update CASCADE",
			idleAfter: true,
			want:      []bool{false},
		},
		{
			name: "イベントトリガーが動くなら、後ろで DDL を流す文は、スキーマを書いた対象も引かない",
			sql: "INSERT INTO public.t VALUES (1); DROP VIEW s1.v; INSERT INTO public.t VALUES (1);" +
				" GRANT SELECT ON u TO r",
			idleAfter:     true,
			eventTriggers: true,
			want:          []bool{false, false},
		},
		{
			name:          "イベントトリガーが動いても、後ろに DDL が無い文は引く",
			sql:           "DROP TABLE s1.zz; INSERT INTO public.t VALUES (1); INSERT INTO t VALUES (1)",
			idleAfter:     true,
			eventTriggers: true,
			want:          []bool{true, true},
		},
		{
			name:      "後ろの ALTER が cascade という列を足すだけなら引く",
			sql:       "INSERT INTO t VALUES (1); ALTER TABLE public.other ADD COLUMN cascade int",
			idleAfter: true,
			want:      []bool{true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stmts := domain.SplitPostgresSQL(tt.sql)
			safe, atEnd := lookupSafety(stmts, tt.atEnd, tt.idleAfter, tt.eventTriggers)

			var got []bool

			for i, st := range stmts {
				if st.Target() != "" {
					got = append(got, safe[i])
				}
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("lookupSafety(%q) = %v, want %v", tt.sql, got, tt.want)
			}

			if atEnd.All != tt.wantAtEnd.All || atEnd.Unqualified != tt.wantAtEnd.Unqualified ||
				!slices.Equal(atEnd.Names, tt.wantAtEnd.Names) {
				t.Errorf("lookupSafety(%q) atEnd = %+v, want %+v", tt.sql, atEnd, tt.wantAtEnd)
			}
		})
	}
}

func TestUnpairedTags(t *testing.T) {
	t.Parallel()

	// 文と組めない COPY は、COPY … TO かもしれないので insert に数えず、unknown にする。
	p, ok := dataChangeOf(pgconn.NewCommandTag("COPY 2"), nil)
	if !ok || p.Kind != domain.DataChangeUnknown || p.Rows != 0 {
		t.Errorf("dataChangeOf(COPY 2, nil) = %+v %v, want unknown without rows", p, ok)
	}

	// 文と組めない ROLLBACK は、ROLLBACK TO かもしれないので、トランザクションの始まりまで戻し、取り消しすぎたかもしれないものを
	// 足す。セーブポイントは残し、後でそこまで戻した行は数えない。
	var l rowLog

	l.startQuery(false)
	l.add(mustDataChange(t, 1))

	if err := l.apply(domain.PostgresTxSavepoint, "a"); err != nil {
		t.Fatalf("apply(SAVEPOINT a): %v", err)
	}

	if stepped, err := l.step(pgconn.NewCommandTag("ROLLBACK"), nil); !stepped || err != nil {
		t.Fatalf("step(ROLLBACK, nil) = %v %v, want stepped", stepped, err)
	}

	l.add(mustDataChange(t, 2))

	if err := l.apply(domain.PostgresTxRollbackTo, "a"); err != nil {
		t.Fatalf("apply(ROLLBACK TO a): %v", err)
	}

	if got := l.all(); len(got) != 1 || got[0].Kind() != domain.DataChangeUnknown {
		t.Errorf("after unpaired ROLLBACK and ROLLBACK TO a = %+v, want one unknown", got)
	}
}

func mustDataChange(t *testing.T, rows int64) domain.DataChange {
	t.Helper()

	c, err := domain.NewDataChange(domain.DataChangeParams{Kind: domain.DataChangeInsert, Rows: rows})
	if err != nil {
		t.Fatalf("NewDataChange: %v", err)
	}

	return c
}
