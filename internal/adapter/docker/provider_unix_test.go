//go:build unix

package docker

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// fakeDocker は、docker の命令の代わりに動くシェルスクリプト。受けた引数を FAKE_LOG に 1 行ずつ書き、
// 命令ごとの振る舞いを環境変数で変える。Docker が無くても、Provider が命令をどう並べ、失敗をどう扱うかを確かめられる。
// 眠るときは出力を閉じる。殺されたシェルの子の sleep が出力をつかんだままだと、Provider が sleep の終わりまで待たされる。
const fakeDocker = `#!/bin/sh
echo "$*" >> "$FAKE_LOG"
case "$1" in
ps) [ -n "$FAKE_ORPHAN" ] && printf 'erv-orphan\t%s\n' "$FAKE_ORPHAN"; exit 0 ;;
rm)
  if [ "$4" = erv-orphan ] && [ -n "$FAKE_RM_ORPHAN_FAILS" ]; then
    echo "Error response from daemon: removal of container erv-orphan is already in progress" >&2; exit 1
  fi
  exit 0 ;;
image) [ -n "$FAKE_IMAGE_SLEEP" ] && sleep "$FAKE_IMAGE_SLEEP" >/dev/null 2>&1; [ -z "$FAKE_IMAGE_MISSING" ] ;;
pull) [ -n "$FAKE_PULL_SLEEP" ] && sleep "$FAKE_PULL_SLEEP" >/dev/null 2>&1; exit 0 ;;
run) [ -n "$FAKE_RUN_SLEEP" ] && sleep "$FAKE_RUN_SLEEP" >/dev/null 2>&1; echo run-finished >> "$FAKE_LOG" ;;
exec) [ -z "$FAKE_EXEC_FAILS" ] ;;
inspect)
  [ -n "$FAKE_INSPECT_SLEEP" ] && sleep "$FAKE_INSPECT_SLEEP" >/dev/null 2>&1
  [ -n "$FAKE_GONE" ] && { echo "Error: No such object: $4" >&2; exit 1; }; echo "${FAKE_STATUS:-running}" ;;
port) echo "127.0.0.1:$FAKE_PORT" ;;
esac
`

func TestProviderSkipsOrphanItCannotRemove(t *testing.T) {
	t.Parallel()

	owner := testUnitOwner(t)
	f := newFake(t)
	ns, _, _ := strings.Cut(owner.String(), ":")

	p := NewProvider(f.docker, []string{
		"FAKE_LOG=" + f.log,
		"FAKE_PORT=" + listen(t),
		"FAKE_ORPHAN=" + ns + ":999999",
		"FAKE_RM_ORPHAN_FAILS=1",
	}, owner, func(pid int) bool { return pid != 999999 })

	db, err := p.Provide(t.Context(), usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "18"})
	if err != nil {
		t.Fatalf("Provide: %v (calls %v)", err, f.calls(t))
	}

	if err := db.Release(t.Context()); err != nil {
		t.Fatalf("Release: %v", err)
	}
}

// TestProviderFailsWhenContainerStops は、DB が接続を受けるのを待つ間にコンテナが止まったら、次に確かめる間隔
// （readyInterval）を待たずに、すぐ返ることを確かめる。
func TestProviderFailsWhenContainerStops(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		env     []string
		wantMsg string
	}{
		{name: "待つ間にコンテナが消えた", env: []string{"FAKE_GONE=1"}, wantMsg: "No such object"},
		{name: "待つ間にコンテナが止まった", env: []string{"FAKE_STATUS=exited"}, wantMsg: "is exited"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// 偽の時計（synctest）の中で動かす。偽の docker を待つ間は時計が進まないので、正しい実装の経過は 0 になる。
			// 時計が進むのは、タイマーや ctx の上限を待ったときだけなので、CPU の取り合いに左右されずに、少しでも
			// 待つ実装（上限まで、上限の手前まで、1 分おいてから確かめる、など）を落とせる。
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t)
				p := NewProvider(f.docker, append([]string{"FAKE_LOG=" + f.log, "FAKE_EXEC_FAILS=1"}, tt.env...),
					testUnitOwner(t), func(int) bool { return true })

				start := time.Now()
				_, err := p.Provide(
					t.Context(),
					usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "18"},
				)

				if elapsed := time.Since(start); elapsed >= readyInterval {
					t.Errorf(
						"Provide waited %v on the fake clock, want to return before the next check in %v",
						elapsed,
						readyInterval,
					)
				}

				if !errors.Is(err, ErrContainerStopped) || !strings.Contains(err.Error(), tt.wantMsg) {
					t.Fatalf("err = %v, want %v containing %q", err, ErrContainerStopped, tt.wantMsg)
				}

				want := []string{"ps", "image", "run", "run-finished", "exec", "inspect", "rm"}
				if got := f.calls(t); !slices.Equal(got, want) {
					t.Errorf("calls = %v, want %v", got, want)
				}
			})
		})
	}
}

func TestProviderFailsWhenPortIsUnreachable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		env  []string
	}{
		{name: "ポートに届かない"},
		// 待つ時間の上限が、コンテナが動いているかを確かめる docker inspect の最中に切れる。
		{name: "上限が docker inspect の最中に切れる", env: []string{"FAKE_INSPECT_SLEEP=1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFake(t)
			p := NewProvider(f.docker, append([]string{"FAKE_LOG=" + f.log, "FAKE_PORT=" + closedPort(t)}, tt.env...),
				testUnitOwner(t), func(int) bool { return true })
			p.portTimeout = 300 * time.Millisecond

			_, err := p.Provide(t.Context(), usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "18"})
			if !errors.Is(err, ErrPortUnreachable) || !strings.Contains(err.Error(), "database.url") {
				t.Fatalf("err = %v, want %v that suggests database.url", err, ErrPortUnreachable)
			}

			if calls := f.calls(t); calls[len(calls)-1] != "rm" {
				t.Errorf("calls = %v, want rm at the end", calls)
			}
		})
	}
}

func TestProviderOrdersCommands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		env  []string
		want []string
	}{
		{
			name: "イメージがあれば pull せずに立てる",
			want: []string{"ps", "image", "run", "run-finished", "exec", "port"},
		},
		{
			name: "イメージが無ければ先に pull する",
			env:  []string{"FAKE_IMAGE_MISSING=1"},
			want: []string{"ps", "image", "pull", "run", "run-finished", "exec", "port"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFake(t)
			p := NewProvider(f.docker, append([]string{"FAKE_LOG=" + f.log, "FAKE_PORT=" + listen(t)}, tt.env...),
				testUnitOwner(t), func(int) bool { return true })

			_, err := p.Provide(t.Context(), usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "18"})
			if err != nil {
				t.Fatalf("Provide: %v", err)
			}

			if got := f.calls(t); !slices.Equal(got, tt.want) {
				t.Errorf("calls = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestProviderLetsRunFinishOnCancel は、docker run の最中に ctx が切れても（SIGINT）、docker run を殺さずに終わらせてから
// 名前で消すことを確かめる。殺すと、デーモンが後からコンテナを作り終え、先に走った docker rm をすり抜けて残る。
func TestProviderLetsRunFinishOnCancel(t *testing.T) {
	t.Parallel()

	f := newFake(t)
	p := NewProvider(f.docker, []string{"FAKE_LOG=" + f.log, "FAKE_PORT=" + listen(t), "FAKE_RUN_SLEEP=1"},
		testUnitOwner(t), func(int) bool { return true })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go func() {
		for !slices.Contains(readCalls(f.log), "run") {
			time.Sleep(10 * time.Millisecond)
		}

		cancel()
	}()

	_, err := p.Provide(ctx, usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "18"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want %v", err, context.Canceled)
	}

	if got, want := f.calls(t), []string{"ps", "image", "run", "run-finished", "rm"}; !slices.Equal(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

// TestProviderBoundsRunOnlyAfterSignal は、docker run を待つ時間に上限を付けるのが、合図（ctx の取り消し）を
// 受けた後だけであることを確かめる。上限は 300 ミリ秒にし、偽の docker run はそれより長くかける。
// 上限で止めたことは、経過時間でなく、命令の記録に run-finished が無いことと誤りの文面で確かめる。
// 経過時間には偽の docker を起こす時間が入り、CPU を取り合うと数秒から数十秒に延びるからである。
func TestProviderBoundsRunOnlyAfterSignal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		runSleep string
		cancel   bool
		wantErr  error
		wantMsg  string
		want     []string
	}{
		{
			name:     "合図が無ければ、上限を過ぎても終わるまで待つ",
			runSleep: "1",
			want:     []string{"ps", "image", "run", "run-finished", "exec", "port"},
		},
		{
			name:     "合図を受けたら、上限で止めて名前で消す",
			runSleep: "5",
			cancel:   true,
			wantErr:  context.Canceled,
			wantMsg:  "did not finish within",
			want:     []string{"ps", "image", "run", "rm"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFake(t)
			p := NewProvider(
				f.docker,
				[]string{"FAKE_LOG=" + f.log, "FAKE_PORT=" + listen(t), "FAKE_RUN_SLEEP=" + tt.runSleep},
				testUnitOwner(t),
				func(int) bool { return true },
			)
			p.signalGrace = 300 * time.Millisecond

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancel {
				cancelOnCall(f.log, "run", cancel)
			}

			_, err := p.Provide(ctx, usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "18"})
			if !errors.Is(err, tt.wantErr) || (err != nil && !strings.Contains(err.Error(), tt.wantMsg)) {
				t.Fatalf("err = %v, want %v containing %q", err, tt.wantErr, tt.wantMsg)
			}

			if got := f.calls(t); !slices.Equal(got, tt.want) {
				t.Errorf("calls = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestProviderDoesNotBlamePullOnCancel は、イメージを用意する間に合図を受けたら、pull の失敗に見せず、
// ほかの段と同じく ctx が切れたことを返すことを確かめる。
func TestProviderDoesNotBlamePullOnCancel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		env      []string
		cancelAt string
	}{
		// イメージを確かめられなかったときは、pull を試さない。
		{name: "イメージを確かめる最中", env: []string{"FAKE_IMAGE_SLEEP=1"}, cancelAt: "image"},
		{name: "pull の最中", env: []string{"FAKE_IMAGE_MISSING=1", "FAKE_PULL_SLEEP=1"}, cancelAt: "pull"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFake(t)
			p := NewProvider(f.docker, append([]string{"FAKE_LOG=" + f.log}, tt.env...),
				testUnitOwner(t), func(int) bool { return true })

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			cancelOnCall(f.log, tt.cancelAt, cancel)

			_, err := p.Provide(ctx, usecase.DatabaseRequest{Dialect: domain.DialectPostgres, Version: "18"})
			if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "pull") {
				t.Errorf("err = %v, want %v without pull", err, context.Canceled)
			}
		})
	}
}

// cancelOnCall は、偽の docker が cmd を受けたら cancel を呼ぶ。命令の最中に合図を受けたときを模す。
func cancelOnCall(log, cmd string, cancel context.CancelFunc) {
	go func() {
		for !slices.Contains(readCalls(log), cmd) {
			time.Sleep(10 * time.Millisecond)
		}

		cancel()
	}()
}

// fake は、fakeDocker を置いたパスと、命令の記録を書くファイルを持つ。
type fake struct {
	docker string
	log    string
}

func newFake(t *testing.T) fake {
	t.Helper()

	dir := t.TempDir()
	docker := filepath.Join(dir, "docker")

	// 書き込みの間は fork させない。並べて動くテストが fork した子に書き込み中のファイルが引き継がれると、
	// Linux ではこのファイルの exec が text file busy で失敗する（golang/go#22315）。
	syscall.ForkLock.RLock()

	err := os.WriteFile(docker, []byte(fakeDocker), 0o700) //nolint:gosec // テストの偽の docker は実行できる必要がある

	syscall.ForkLock.RUnlock()

	if err != nil {
		t.Fatal(err)
	}

	return fake{docker: docker, log: filepath.Join(dir, "log")}
}

// calls は、偽の docker が受けた命令を、1 つ目の引数（サブコマンド）だけ並べて返す。
func (f fake) calls(t *testing.T) []string {
	t.Helper()

	return readCalls(f.log)
}

// readCalls は、偽の docker の記録を、1 行ごとの 1 つ目の語だけ並べて返す。まだ記録が無ければ空を返す。
func readCalls(log string) []string {
	data, err := os.ReadFile(log)
	if err != nil {
		return nil
	}

	var got []string

	for line := range strings.Lines(string(data)) {
		cmd, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		got = append(got, cmd)
	}

	return got
}

// listen は、ホストに出したポートの代わりに、接続を受ける TCP のポートを開く。
func listen(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = l.Close() })

	_, port, _ := strings.Cut(l.Addr().String(), ":")

	return port
}

func testUnitOwner(t *testing.T) domain.DatabaseOwner {
	t.Helper()

	owner, err := domain.NewDatabaseOwner("erv-unit", 4242)
	if err != nil {
		t.Fatal(err)
	}

	return owner
}

// closedPort は、接続を断られるポートを返す。開いてすぐ閉じたポートは、しばらく誰も使わない。
func closedPort(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	_, port, _ := strings.Cut(l.Addr().String(), ":")

	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	return port
}
