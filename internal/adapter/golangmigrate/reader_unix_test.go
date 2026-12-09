//go:build unix

package golangmigrate

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReaderReadNotRegularFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		fifo      string
		wantErr   error
		wantLines []string
	}{
		{
			name:      "up の FIFO は開かずに誤りにする",
			fifo:      "1_pipe.up.sql",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"1_pipe.up.sql: migration: not a regular file"},
		},
		{
			name:      "形に合わない .sql の FIFO も開かずに誤りにする",
			fifo:      "pipe.sql",
			wantErr:   ErrNotRegularFile,
			wantLines: []string{"pipe.sql: migration: not a regular file"},
		},
		{name: "down の FIFO は読まない", fifo: "1_pipe.down.sql"},
		{name: ".sql でない FIFO は読まない", fifo: "README"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"2_a.up.sql": ""})
			if err := syscall.Mkfifo(filepath.Join(dir, tt.fifo), 0o600); err != nil {
				t.Skipf("FIFO を作れない: %v", err)
			}

			err := readWithin(t, dir, 5*time.Second)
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

// readWithin は dir を読み、limit を過ぎても終わらなければテストを落とす。
func readWithin(t *testing.T, dir string, limit time.Duration) error {
	t.Helper()

	done := make(chan error, 1)

	go func() {
		_, err := NewReader().Read(t.Context(), dir)
		done <- err
	}()

	select {
	case err := <-done:
		return err
	case <-time.After(limit):
		t.Fatal("Read が止まったまま終わらない")

		return nil
	}
}
