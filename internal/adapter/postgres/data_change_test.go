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
				got = append(got, n)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("rows = %v, want %v", got, tt.want)
			}
		})
	}
}

// rowLogOp は、rowLog への 1 つの操作。query なら startQuery(inTx)、rows > 0 なら rows 行の add、ほかは apply(step, name)。
type rowLogOp struct {
	query bool
	inTx  bool
	rows  int64
	step  domain.PostgresTransactionStep
	name  string
}

// do は、操作を l に当てる。
func (o rowLogOp) do(t *testing.T, l *rowLog) {
	t.Helper()

	switch {
	case o.query:
		l.startQuery(o.inTx)
	case o.rows > 0:
		l.add(mustDataChange(t, o.rows))
	default:
		l.apply(o.step, o.name)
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

			got := pairStatements(tt.sql, tt.tags)
			if (got == nil && tt.want != -1) || (got != nil && len(got) != tt.want) {
				t.Errorf("pairStatements(%q) = %d statements (nil %v), want %d", tt.sql, len(got), got == nil, tt.want)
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

	// 文と組めない ROLLBACK は、ROLLBACK TO かもしれないので、ROLLBACK として当て、取り消しすぎたかもしれないものを足す。
	var l rowLog

	l.startQuery(false)
	l.add(mustDataChange(t, 1))

	if stepped, err := l.step(pgconn.NewCommandTag("ROLLBACK"), nil); !stepped || err != nil {
		t.Fatalf("step(ROLLBACK, nil) = %v %v, want stepped", stepped, err)
	}

	if got := l.all(); len(got) != 1 || got[0].Kind() != domain.DataChangeUnknown {
		t.Errorf("after unpaired ROLLBACK = %+v, want one unknown", got)
	}
}

// mustDataChange は、rows 行を足した DataChange を作る。
func mustDataChange(t *testing.T, rows int64) domain.DataChange {
	t.Helper()

	c, err := domain.NewDataChange(domain.DataChangeParams{Kind: domain.DataChangeInsert, Rows: rows})
	if err != nil {
		t.Fatalf("NewDataChange: %v", err)
	}

	return c
}
