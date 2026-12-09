package postgres

import (
	"errors"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// password は、誤りに出てはいけない、テストの接続先のパスワード。
const password = "s3cret-pw"

func TestWorkDatabaseProviderProvideFails(t *testing.T) {
	t.Parallel()

	owner, err := domain.NewDatabaseOwner("host", 1)
	if err != nil {
		t.Fatal(err)
	}

	// 127.0.0.1 の 1 番のポートは、接続を断られる。
	refused, err := domain.NewDatabaseURL(domain.DialectPostgres,
		"postgres://erv:"+password+"@127.0.0.1:1/app?sslmode=disable&connect_timeout=5")
	if err != nil {
		t.Fatal(err)
	}

	// 問い合わせの部分のパスワードは、domain を通り、pgx の解析で落ちる。
	badParam, err := domain.NewDatabaseURL(domain.DialectPostgres,
		"postgres://erv@127.0.0.1:1/app?password="+password+"&sslmode=bogus")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		req      usecase.DatabaseRequest
		wantErr  error
		wantText string
	}{
		{
			name:    "PostgreSQL でない",
			req:     usecase.DatabaseRequest{Dialect: domain.DialectMySQL},
			wantErr: ErrUnsupportedDialect,
		},
		{
			name:     "つなげない誤りに、パスワードを除いた接続先を出す",
			req:      usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: refused},
			wantText: "postgres: connect to postgres://127.0.0.1:1/app",
		},
		{
			name:     "読めない接続先の誤りにパスワードを出さない",
			req:      usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: badParam},
			wantText: "postgres: connect to postgres://127.0.0.1:1/app",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := NewWorkDatabaseProvider(owner, func(int) bool { return true })

			_, err := p.Provide(t.Context(), tt.req)
			if err == nil || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) ||
				!strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("err = %v, want %v containing %q", err, tt.wantErr, tt.wantText)
			}

			t.Logf("err = %v", err)

			if strings.Contains(err.Error(), password) {
				t.Errorf("err = %q, must not contain the password", err)
			}
		})
	}
}
