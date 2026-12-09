package domain_test

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// password は、誤りや String に出てはいけない、テストの接続先のパスワード。
const password = "s3cret"

func TestNewDatabaseURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		dialect    domain.Dialect
		raw        string
		wantErr    error
		wantString string
		wantName   string
	}{
		{
			name:       "パスワードと問い合わせを隠す",
			dialect:    domain.DialectPostgres,
			raw:        "postgres://erv:" + password + "@db.example.com:5432/app?sslmode=disable&password=" + password,
			wantString: "postgres://db.example.com:5432/app",
			wantName:   "app",
		},
		{
			name:       "postgresql の scheme",
			dialect:    domain.DialectPostgres,
			raw:        "postgresql://localhost/app",
			wantString: "postgresql://localhost/app",
			wantName:   "app",
		},
		{
			name:       "DB 名が無い",
			dialect:    domain.DialectPostgres,
			raw:        "postgres://localhost",
			wantString: "postgres://localhost",
		},
		{
			name:    "scheme が違う",
			dialect: domain.DialectPostgres,
			raw:     "mysql://localhost/app",
			wantErr: domain.ErrDatabaseURLInvalid,
		},
		{
			name:    "ホストが無い",
			dialect: domain.DialectPostgres,
			raw:     "postgres:///app",
			wantErr: domain.ErrDatabaseURLInvalid,
		},
		{
			name:    "URL として読めない",
			dialect: domain.DialectPostgres,
			raw:     "postgres://erv:" + password + "@local host/app",
			wantErr: domain.ErrDatabaseURLInvalid,
		},
		{name: "DB の種類が対応外", dialect: "oracle", raw: "oracle://localhost/app", wantErr: domain.ErrDatabaseURLInvalid},
		{
			name:    "問い合わせの dbname で DB を選ぶ",
			dialect: domain.DialectPostgres,
			raw:     "postgres://erv:" + password + "@localhost/app?dbname=prod",
			wantErr: domain.ErrDatabaseURLNameInQuery,
		},
		{
			name:    "問い合わせの database で DB を選ぶ",
			dialect: domain.DialectPostgres,
			raw:     "postgres://localhost/app?sslmode=disable&database=prod",
			wantErr: domain.ErrDatabaseURLNameInQuery,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewDatabaseURL(tt.dialect, tt.raw)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err != nil {
				assertNoPassword(t, err.Error())

				return
			}

			if got.String() != tt.wantString || got.DatabaseName() != tt.wantName || got.Reveal() != tt.raw {
				t.Errorf(
					"String() = %q, DatabaseName() = %q, Reveal() = %q",
					got.String(),
					got.DatabaseName(),
					got.Reveal(),
				)
			}

			for _, format := range []string{"%v", "%s", "%+v", "%#v"} {
				assertNoPassword(t, fmt.Sprintf(format, got))
			}
		})
	}
}

func TestDatabaseURLWithDatabase(t *testing.T) {
	t.Parallel()

	u, err := domain.NewDatabaseURL(
		domain.DialectPostgres,
		"postgres://erv:"+password+"@localhost:5432/app?sslmode=disable",
	)
	if err != nil {
		t.Fatal(err)
	}

	got := u.WithDatabase("erv_0123")
	if want := "postgres://erv:" + password + "@localhost:5432/erv_0123?sslmode=disable"; got.Reveal() != want {
		t.Errorf("Reveal() = %q, want %q", got.Reveal(), want)
	}

	if u.DatabaseName() != "app" {
		t.Errorf("元の DatabaseName() = %q, want app", u.DatabaseName())
	}
}

func TestDatabaseURLZero(t *testing.T) {
	t.Parallel()

	var u domain.DatabaseURL
	if !u.IsZero() || u.String() != "" || u.Reveal() != "" || u.DatabaseName() != "" || !u.WithDatabase("x").IsZero() {
		t.Errorf("zero value = %v", u)
	}
}

func TestNewDatabaseOwner(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		host    string
		pid     int
		wantErr error
	}{
		{name: "正しい値", host: "mac.local", pid: 4242},
		{name: "ホスト名が 253 文字", host: strings.Repeat("a", 253), pid: 1},
		{name: "pid が上限", host: "h", pid: math.MaxInt32},
		{name: "ホスト名が空", host: "", pid: 1, wantErr: domain.ErrDatabaseOwnerHostInvalid},
		{name: "ホスト名が 254 文字", host: strings.Repeat("a", 254), pid: 1, wantErr: domain.ErrDatabaseOwnerHostInvalid},
		{name: "ホスト名にコロン", host: "a:b", pid: 1, wantErr: domain.ErrDatabaseOwnerHostInvalid},
		{name: "ホスト名に引用符", host: "a'b", pid: 1, wantErr: domain.ErrDatabaseOwnerHostInvalid},
		{name: "ホスト名に空白", host: "a b", pid: 1, wantErr: domain.ErrDatabaseOwnerHostInvalid},
		{name: "pid が 0", host: "h", pid: 0, wantErr: domain.ErrDatabaseOwnerPIDOutOfRange},
		{name: "pid が上限を超える", host: "h", pid: math.MaxInt32 + 1, wantErr: domain.ErrDatabaseOwnerPIDOutOfRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewDatabaseOwner(tt.host, tt.pid)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err != nil {
				return
			}

			parsed, err := domain.ParseDatabaseOwner(got.String())
			if err != nil || parsed != got || got.PID() != tt.pid {
				t.Errorf("ParseDatabaseOwner(%q) = %v, %v", got.String(), parsed, err)
			}
		})
	}
}

func TestParseDatabaseOwnerInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		s       string
		wantErr error
	}{
		{name: "コロンが無い", s: "host", wantErr: domain.ErrDatabaseOwnerInvalid},
		{name: "pid が数でない", s: "host:abc", wantErr: domain.ErrDatabaseOwnerInvalid},
		{name: "空", s: "", wantErr: domain.ErrDatabaseOwnerInvalid},
		{name: "pid が負", s: "host:-1", wantErr: domain.ErrDatabaseOwnerPIDOutOfRange},
		{name: "ホスト名が空", s: ":1", wantErr: domain.ErrDatabaseOwnerHostInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.ParseDatabaseOwner(tt.s); !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestDatabaseOwnerReclaims(t *testing.T) {
	t.Parallel()

	self := mustOwner(t, "mac.local", 100)
	alive := func(pid int) bool { return pid == 200 }

	tests := []struct {
		name  string
		other domain.DatabaseOwner
		want  bool
	}{
		{name: "同じホストのいないプロセス", other: mustOwner(t, "mac.local", 300), want: true},
		{name: "同じホストの生きているプロセス", other: mustOwner(t, "mac.local", 200), want: false},
		{name: "自分", other: mustOwner(t, "mac.local", 100), want: false},
		{name: "別のホスト", other: mustOwner(t, "ci.local", 300), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := self.Reclaims(tt.other, alive); got != tt.want {
				t.Errorf("Reclaims(%v) = %v, want %v", tt.other, got, tt.want)
			}
		})
	}
}

func mustOwner(t *testing.T, host string, pid int) domain.DatabaseOwner {
	t.Helper()

	o, err := domain.NewDatabaseOwner(host, pid)
	if err != nil {
		t.Fatal(err)
	}

	return o
}

func assertNoPassword(t *testing.T, s string) {
	t.Helper()

	if strings.Contains(s, password) {
		t.Errorf("%q must not contain the password", s)
	}
}
