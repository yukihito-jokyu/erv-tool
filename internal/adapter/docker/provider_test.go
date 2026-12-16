package docker

import (
	"errors"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

func TestProviderProvideFails(t *testing.T) {
	t.Parallel()

	owner, err := domain.NewDatabaseOwner("host", 1)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		docker  string
		dialect domain.Dialect
		wantErr error
	}{
		{
			name:    "Docker で立てられない DB の種類",
			docker:  "docker",
			dialect: domain.Dialect("sqlite"),
			wantErr: ErrUnsupportedDialect,
		},
		{
			name:    "docker の命令が無い",
			docker:  "erv-no-such-docker",
			dialect: domain.DialectPostgres,
			wantErr: ErrCommand,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := NewProvider(tt.docker, nil, owner, func(int) bool { return true })

			_, err := p.Provide(t.Context(), usecase.DatabaseRequest{Dialect: tt.dialect, Version: "18"})
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
