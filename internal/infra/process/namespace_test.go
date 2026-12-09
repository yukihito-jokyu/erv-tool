package process_test

import (
	"regexp"
	"runtime"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/infra/process"
)

func TestPIDNamespace(t *testing.T) {
	t.Parallel()

	// 名前空間を確かめられる OS では、OS の名前と、起動ごとに替わる値の印を返す。
	want := map[string]*regexp.Regexp{
		"linux":  regexp.MustCompile(`^linux-[0-9a-f-]{36}-\d+$`),
		"darwin": regexp.MustCompile(`^darwin-[0-9A-F-]{36}$`),
	}

	got := process.PIDNamespace()

	pattern, ok := want[runtime.GOOS]
	if !ok {
		if got != "" {
			t.Errorf("PIDNamespace() = %q, want empty on %s", got, runtime.GOOS)
		}

		return
	}

	if !pattern.MatchString(got) {
		t.Errorf("PIDNamespace() = %q, want to match %s", got, pattern)
	}

	if again := process.PIDNamespace(); again != got {
		t.Errorf("PIDNamespace() = %q then %q, want the same", got, again)
	}
}
