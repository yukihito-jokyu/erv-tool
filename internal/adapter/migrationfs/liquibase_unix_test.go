//go:build unix

package migrationfs

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLiquibaseReaderReadNotRegularFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		fifo      string
		wantErr   error
		wantLines []string
	}{
		{
			name:      ".sql の FIFO は開かずに誤りにする",
			fifo:      "pipe.sql",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"pipe.sql: migration: not a regular file"},
		},
		{
			name:      ".xml の FIFO も開かずに誤りにする",
			fifo:      "pipe.xml",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"pipe.xml: migration: not a regular file"},
		},
		{name: "候補でない名前の FIFO は読まない", fifo: "pipe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"a.sql": lbHeader + "--changeset x:1\nSELECT 1;\n"})
			if err := syscall.Mkfifo(filepath.Join(dir, tt.fifo), 0o600); err != nil {
				t.Skipf("FIFO を作れない: %v", err)
			}

			err := readWithin(t, NewLiquibaseReader(), dir, 5*time.Second)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if tt.wantErr == nil {
				return
			}

			if got := relativeLines(t, dir, err); !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}
		})
	}
}
