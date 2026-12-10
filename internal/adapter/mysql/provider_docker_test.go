//go:build docker

package mysql

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// workName は、erv が作る作業用の DB の名前の形。
var workName = regexp.MustCompile(`^` + NamePrefix + `[a-z2-7]{26}$`)

// TestWorkDatabaseProvider は、作業用の DB を作って使え、Release で消え、2 度目の Release は何もしないことを確かめる。
func TestWorkDatabaseProvider(t *testing.T) {
	t.Parallel()

	db, err := NewWorkDatabaseProvider().Provide(t.Context(),
		usecase.DatabaseRequest{Dialect: domain.DialectMySQL, URL: server})
	if err != nil {
		t.Fatalf("Provide: %v", err)
	}

	name := db.URL.DatabaseName()
	if !workName.MatchString(name) || !slices.Contains(databases(t), name) {
		t.Fatalf("work database %q is not on the server", name)
	}

	execAll(t, db.URL, "CREATE TABLE t (id int)")

	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}

	if slices.Contains(databases(t), name) {
		t.Errorf("work database %s remains after Release", name)
	}

	if err := db.Release(context.WithoutCancel(t.Context())); err != nil {
		t.Errorf("second Release: %v", err)
	}
}

// TestWorkDatabaseProviderFails は、MySQL でない DB の種類と、つなげない接続先を誤りにし、誤りにパスワードを出さないことを確かめる。
func TestWorkDatabaseProviderFails(t *testing.T) {
	t.Parallel()

	wrong, err := domain.NewDatabaseURL(domain.DialectMySQL,
		strings.Replace(server.Reveal(), "root:", "root:wrong-secret", 1))
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		req     usecase.DatabaseRequest
		wantErr error
	}{
		{
			name:    "MySQL でない",
			req:     usecase.DatabaseRequest{Dialect: domain.DialectPostgres, URL: server},
			wantErr: ErrUnsupportedDialect,
		},
		{name: "パスワードが違う", req: usecase.DatabaseRequest{Dialect: domain.DialectMySQL, URL: wrong}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := NewWorkDatabaseProvider().Provide(t.Context(), tt.req)
			if err == nil || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if strings.Contains(err.Error(), "wrong-secret") {
				t.Errorf("err shows the password: %v", err)
			}
		})
	}
}
