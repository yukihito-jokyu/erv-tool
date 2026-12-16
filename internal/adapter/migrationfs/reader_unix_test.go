//go:build unix

package migrationfs

import (
	"testing"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// readWithin は r で dir を読み、limit を過ぎても終わらなければテストを落とす。
func readWithin(t *testing.T, r *Reader, dir string, limit time.Duration) error {
	t.Helper()

	done := make(chan error, 1)

	go func() {
		_, err := r.Read(t.Context(), source(dir, domain.DialectPostgres))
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
