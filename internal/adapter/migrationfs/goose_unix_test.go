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

func TestGooseReaderReadNotRegularFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		fifo      string
		wantErr   error
		wantLines []string
	}{
		{
			name:      ".sql の FIFO は開かずに誤りにする",
			fifo:      "1_pipe.sql",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"1_pipe.sql: migration: not a regular file"},
		},
		{
			name:      "版の付いた .go の FIFO も開かずに誤りにする",
			fifo:      "1_pipe.go",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"1_pipe.go: migration: not a regular file"},
		},
		{name: "版の無い .go の FIFO は読まない", fifo: "pipe.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"2_a.sql": "-- +goose Up\n"})
			if err := syscall.Mkfifo(filepath.Join(dir, tt.fifo), 0o600); err != nil {
				t.Skipf("FIFO を作れない: %v", err)
			}

			err := readWithin(t, NewGooseReader(), dir, 5*time.Second)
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
