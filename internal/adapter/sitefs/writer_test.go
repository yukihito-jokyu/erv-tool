package sitefs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWriterWrite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prepare func(t *testing.T, dir string)
		wantErr error
	}{
		{name: "フォルダを作る", prepare: func(*testing.T, string) {}},
		{
			name: "既にあれば何もしない",
			prepare: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "a", "site"), dirPerm); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "同じ名前のファイルがあれば誤り",
			prepare: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.WriteFile(filepath.Join(dir, "a"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: syscall.ENOTDIR,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			tt.prepare(t, dir)

			out := filepath.Join(dir, "a", "site")

			err := NewWriter().Write(t.Context(), out)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if tt.wantErr != nil {
				return
			}

			if info, err := os.Stat(out); err != nil || !info.IsDir() {
				t.Errorf("stat %s: info = %v, err = %v", out, info, err)
			}
		})
	}
}
