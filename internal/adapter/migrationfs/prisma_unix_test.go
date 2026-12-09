//go:build unix

package migrationfs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPrismaReaderReadNotRegularFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		fifo      string
		wantErr   error
		wantLines []string
	}{
		{
			name:      "FIFO の migration.sql は開かずに誤りにする",
			fifo:      "20240102000000_b/migration.sql",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"20240102000000_b/migration.sql: migration: not a regular file"},
		},
		{
			name:      "FIFO の migration_lock.toml は開かずに誤りにする",
			fifo:      "migration_lock.toml",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"migration_lock.toml: migration: not a regular file"},
		},
		{name: "フォルダの外の FIFO は読まない", fifo: "pipe.sql"},
		{name: "版のフォルダの中の、migration.sql でない FIFO は読まない", fifo: "20240101000000_a/pipe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"20240101000000_a/migration.sql": ""})

			mkfifo(t, filepath.Join(dir, filepath.FromSlash(tt.fifo)))

			err := readWithin(t, NewPrismaReader(), dir, 5*time.Second)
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

func mkfifo(t *testing.T, path string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("FIFO を作れない: %v", err)
	}
}
