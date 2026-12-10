package process_test

import (
	"os"
	"os/exec"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/infra/process"
)

func TestAlive(t *testing.T) {
	t.Parallel()

	exited := exec.Command("go", "version")
	if err := exited.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}

	tests := []struct {
		name string
		pid  int
		want bool
	}{
		{name: "自分", pid: os.Getpid(), want: true},
		{name: "終わったプロセス", pid: exited.Process.Pid, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := process.Alive(tt.pid); got != tt.want {
				t.Errorf("Alive(%d) = %v, want %v", tt.pid, got, tt.want)
			}
		})
	}
}
