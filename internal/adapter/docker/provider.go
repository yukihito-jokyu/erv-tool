// Package docker は、使い捨ての DB を docker の命令で立てて消す。
package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// コンテナに付けるラベル。erv が立てたものの印と、持ち主（domain.DatabaseOwner）。
const (
	LabelErv   = "erv"
	LabelOwner = "erv.owner"
)

const (
	// readyTimeout は、立てた DB が接続を受けるまで待つ時間の上限。
	readyTimeout = 2 * time.Minute
	// cleanupTimeout は、立てかけたコンテナを消すのを待つ時間の上限。
	cleanupTimeout = 30 * time.Second
	// signalGrace は、合図を受けた後、docker run が終わるのを待つ時間の上限。合図が無ければ上限なしで待つ。
	signalGrace = 30 * time.Second
	// portTimeout は、コンテナの中で DB が接続を受けるようになってから、ホストに出したポートにつながるまで待つ時間の上限。
	// colima では転送が始まるまで 2 秒ほどかかった。届かないまま 2 分待たせないよう、それより十分長い程度にする。
	portTimeout = 15 * time.Second
	// readyInterval は、接続を受けるかを確かめる間隔。
	readyInterval = 100 * time.Millisecond
)

var (
	// ErrUnsupportedDialect は、Docker で立てられない DB の種類であることを表す。
	ErrUnsupportedDialect = errors.New("docker: unsupported dialect")
	// ErrNotReady は、立てた DB が時間内に接続を受けなかったことを表す。
	ErrNotReady = errors.New("docker: database did not become ready")
	// ErrCommand は、docker の命令が失敗したことを表す。
	ErrCommand = errors.New("docker: command failed")
	// ErrPortUnreachable は、コンテナの DB は接続を受けているのに、ホストに出したポートに erv から届かないことを表す。
	ErrPortUnreachable = errors.New("docker: cannot reach the port published on the docker host")
	// ErrContainerStopped は、DB が接続を受けるのを待つ間に、コンテナが止まったか無くなったことを表す。
	ErrContainerStopped = errors.New("docker: container stopped before the database became ready")
)

var _ usecase.DatabaseProvider = (*Provider)(nil)

// engine は、DB の種類ごとの、公式イメージの立て方。
type engine struct {
	image string
	// port は、コンテナの中で DB が接続を受けるポート。
	port string
	// adminEnv は、管理者のパスワードをイメージに渡す環境変数。
	adminEnv string
	// ready は、コンテナの中で、TCP 越しに DB が接続を受けるかを確かめる命令。
	// どちらのイメージも、初期化の途中の一時のサーバーは TCP を受けないので、早まって使い始めない。
	ready []string
	// url は、管理者のパスワードと、ホストに出したポートから、接続先を作る。
	url func(password, hostPort string) string
	// args は、イメージの後ろに付けて、DB のサーバーに渡す引数。
	args []string
}

// engines は、Docker で立てられる DB の種類。
var engines = map[domain.Dialect]engine{
	domain.DialectPostgres: {
		image:    "postgres",
		port:     "5432",
		adminEnv: "POSTGRES_PASSWORD",
		ready:    []string{"pg_isready", "--quiet", "--host", "127.0.0.1", "--username", "postgres"},
		url: func(password, hostPort string) string {
			return "postgres://postgres:" + password + "@" + hostPort + "/postgres?sslmode=disable"
		},
	},
	// MySQL の接続先は DB 名を持たない。作業用の DB は、その上に作る。
	// mysqladmin ping は、サーバーが動いていれば、パスワードを渡さずに断られても成功を返す。
	domain.DialectMySQL: {
		image:    "mysql",
		port:     "3306",
		adminEnv: "MYSQL_ROOT_PASSWORD",
		ready:    []string{"mysqladmin", "ping", "--silent", "--host", "127.0.0.1", "--protocol", "tcp"},
		url: func(password, hostPort string) string {
			return "mysql://root:" + password + "@" + hostPort + "/"
		},
		// erv は performance_schema を読まない。切ると、立てたサーバーの使うメモリが半分ほど（9.7.4 で約 430MiB から
		// 約 190MiB）になり、メモリの少ない Docker でも、ほかのコンテナと並べて立てられる。
		args: []string{"--performance-schema=OFF"},
	},
}

// Provider は、DB を docker の命令でコンテナとして立て、後片付けで消す。
// 立てる前に、同じ PID 名前空間で持ち主のプロセスがもういない erv のコンテナ（SIGKILL で残ったもの）を消す。
type Provider struct {
	docker      string
	env         []string
	owner       domain.DatabaseOwner
	alive       func(pid int) bool
	portTimeout time.Duration
	signalGrace time.Duration
}

// NewProvider は Provider を作る。docker は docker の命令の名前かパス、env は docker の命令に渡す環境変数。
// owner は今のプロセス、alive はプロセスがいるかを返す関数。
func NewProvider(docker string, env []string, owner domain.DatabaseOwner, alive func(pid int) bool) *Provider {
	return &Provider{
		docker: docker, env: env, owner: owner, alive: alive,
		portTimeout: portTimeout, signalGrace: signalGrace,
	}
}

// Provide は、req.Dialect の DB の、req.Version の版のコンテナを立て、接続を受けるまで待って接続先を返す。
// 途中で失敗したり ctx が切れたりしたら、立てかけたコンテナを消してから返す。
func (p *Provider) Provide(ctx context.Context, req usecase.DatabaseRequest) (usecase.Database, error) {
	e, ok := engines[req.Dialect]
	if !ok {
		return usecase.Database{}, fmt.Errorf("%w: %s", ErrUnsupportedDialect, req.Dialect)
	}

	if err := p.removeOrphans(ctx); err != nil {
		return usecase.Database{}, err
	}

	name := "erv-" + randomName()
	release := func(ctx context.Context) error { return p.remove(ctx, name) }

	db, err := p.start(ctx, e, req.Dialect, name, req.Version)
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()

		if rerr := release(cleanupCtx); rerr != nil {
			return usecase.Database{}, errors.Join(err, rerr)
		}

		return usecase.Database{}, err
	}

	db.Release = release

	return db, nil
}

func (p *Provider) start(
	ctx context.Context, e engine, dialect domain.Dialect, name, version string,
) (usecase.Database, error) {
	password := randomName()
	image := e.image + ":" + version

	if err := p.pullIfMissing(ctx, image); err != nil {
		return usecase.Database{}, err
	}

	// docker run は ctx が切れても殺さず、終わるまで待つ。途中で殺すと、デーモンが後からコンテナを作り終え、
	// 後片付けの docker rm が先に走ってすり抜ける。イメージは先に用意したので、待つのは作って動かす間だけ。
	// 合図が無ければ上限なしで待ち、合図を受けたら signalGrace で止める。
	runCtx, cancel := afterSignal(ctx, p.signalGrace)
	defer cancel()

	// パスワードは引数でなく環境変数で docker に渡し、プロセスの一覧に出さない。
	runArgs := append([]string{
		"run", "--detach", "--pull", "never", "--name", name,
		"--label", LabelErv, "--label", LabelOwner + "=" + p.owner.String(),
		"--publish", "127.0.0.1::" + e.port, "--env", e.adminEnv,
		image,
	}, e.args...)

	_, err := p.run(runCtx, []string{e.adminEnv + "=" + password}, runArgs...)
	if err != nil {
		if runCtx.Err() != nil {
			return usecase.Database{}, fmt.Errorf(
				"docker: %s: docker run did not finish within %v after the signal: %w", name, p.signalGrace, ctx.Err())
		}

		return usecase.Database{}, err
	}

	if ctx.Err() != nil {
		return usecase.Database{}, fmt.Errorf("docker: %s: %w", name, ctx.Err())
	}

	err = p.waitReady(ctx, name, e.ready)
	if err != nil {
		return usecase.Database{}, err
	}

	out, err := p.run(ctx, nil, "port", name, e.port+"/tcp")
	if err != nil {
		return usecase.Database{}, err
	}

	hostPort, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if _, _, splitErr := net.SplitHostPort(hostPort); splitErr != nil {
		return usecase.Database{}, fmt.Errorf("%w: docker port %s: unexpected output %q", ErrCommand, name, hostPort)
	}

	err = p.waitPort(ctx, name, hostPort)
	if err != nil {
		return usecase.Database{}, err
	}

	url, err := domain.NewDatabaseURL(dialect, e.url(password, hostPort))
	if err != nil {
		return usecase.Database{}, fmt.Errorf("docker: database url: %w", err)
	}

	return usecase.Database{URL: url}, nil
}

// pullIfMissing は、イメージが手元に無ければ pull する。pull は長くかかりうるので、ctx が切れたら止め、
// 切れたことを返す（pull の失敗に見せない）。コンテナはまだ無いので、止めても残るものは無い。
func (p *Provider) pullIfMissing(ctx context.Context, image string) error {
	if _, err := p.run(ctx, nil, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}

	// 合図で ctx が切れて確かめられなかったときは、pull を試さず（誤りが pull の失敗に見えないよう）切れたことを返す。
	if ctx.Err() != nil {
		return fmt.Errorf("docker: %s: %w", image, ctx.Err())
	}

	if _, err := p.run(ctx, nil, "pull", "--quiet", image); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker: %s: %w", image, ctx.Err())
		}

		return err
	}

	return nil
}

// waitReady は、コンテナの中で TCP 越しに ready の命令が通るまで待つ。
// 初期化の途中の一時のサーバーは TCP を受けないので、早まって使い始めない。
func (p *Provider) waitReady(ctx context.Context, name string, ready []string) error {
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()

	for {
		_, err := p.run(ctx, nil, append([]string{"exec", name}, ready...)...)
		if err == nil {
			return nil
		}

		if stopErr := p.checkRunning(ctx, name); stopErr != nil {
			return stopErr
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %s: %w", ErrNotReady, name, errors.Join(err, ctx.Err()))
		case <-time.After(readyInterval):
		}
	}
}

// checkRunning は、コンテナが動いているかを確かめ、止まったか無くなったなら ErrContainerStopped を返す。
// 待つ間に誰かがコンテナを消したり、DB が起動に失敗して止まったりしたとき、上限まで待たずに返るために使う。
// ctx が切れて確かめられなかったときは ErrNotReady を返す。
func (p *Provider) checkRunning(ctx context.Context, name string) error {
	out, err := p.run(ctx, nil, "inspect", "--format", "{{.State.Status}}", name)

	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%w: %s: %w", ErrNotReady, name, ctx.Err())
	case err != nil:
		return fmt.Errorf("%w: %s: %w", ErrContainerStopped, name, err)
	case strings.TrimSpace(out) != "running":
		return fmt.Errorf("%w: %s is %s", ErrContainerStopped, name, strings.TrimSpace(out))
	default:
		return nil
	}
}

// waitPort は、ホストに出したポートに TCP でつながるまで待つ。
// colima などでは、コンテナの中で接続を受けるようになっても、ホストへの転送が少し遅れて始まる。
// portTimeout の間つながらなければ ErrPortUnreachable を返す。コンテナが動いているかは親の ctx で確かめ、
// 上限が docker inspect の最中に切れても、親の ctx が切れていなければ ErrPortUnreachable にする。
// docker.sock を渡したコンテナの中で erv を動かすと、ポートは Docker のホストに出るので、コンテナの 127.0.0.1 からは届かない。
func (p *Provider) waitPort(ctx context.Context, name, hostPort string) error {
	parent := ctx

	ctx, cancel := context.WithTimeout(ctx, p.portTimeout)
	defer cancel()

	var dialer net.Dialer

	for {
		conn, err := dialer.DialContext(ctx, "tcp", hostPort)
		if err == nil {
			if closeErr := conn.Close(); closeErr != nil {
				return fmt.Errorf("close: %w", closeErr)
			}

			return nil
		}

		if stopErr := p.checkRunning(parent, name); stopErr != nil {
			return stopErr
		}

		select {
		case <-ctx.Done():
			if parent.Err() != nil {
				return fmt.Errorf("%w: %s: %w", ErrNotReady, name, errors.Join(err, parent.Err()))
			}

			return fmt.Errorf(
				"%w: %s at %s: %w (if erv runs in a container, the port is published on the docker host, "+
					"not in the container; set database.url to a database erv can reach)",
				ErrPortUnreachable, name, hostPort, err)

		case <-time.After(readyInterval):
		}
	}
}

// removeOrphans は、erv のコンテナのうち、同じ PID 名前空間で持ち主のプロセスがもういないものを消す。
// 持ち主のラベルが読めないものと、別の名前空間のもの（別の機械や、docker.sock を渡されたコンテナの erv）は消さない。
func (p *Provider) removeOrphans(ctx context.Context) error {
	out, err := p.run(ctx, nil, "ps", "--all", "--filter", "label="+LabelErv,
		"--format", `{{.Names}}	{{.Label "`+LabelOwner+`"}}`)
	if err != nil {
		return err
	}

	for line := range strings.Lines(out) {
		name, label, _ := strings.Cut(strings.TrimSpace(line), "\t")

		owner, err := domain.ParseDatabaseOwner(label)
		if err != nil || !p.owner.Reclaims(owner, p.alive) {
			continue
		}

		// 消せなくても続ける。同時に動く別の erv が消している最中（removal already in progress）などで、
		// 自分のコンテナを立てるのには差し支えない。消し残しは次の起動でまた消す。
		_ = p.remove(ctx, name) //nolint:errcheck // 残りを消せなくても build を止めない（上の説明）
	}

	return nil
}

// remove は、コンテナと、イメージが宣言した無名のボリュームを消す。無いコンテナを消しても誤りにしない。
func (p *Provider) remove(ctx context.Context, name string) error {
	_, err := p.run(ctx, nil, "rm", "--force", "--volumes", name)

	return err
}

func (p *Provider) run(ctx context.Context, extraEnv []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, p.docker, args...) //nolint:gosec // 引数は erv が組み立てたもので、シェルを通さない
	cmd.Env = slices.Concat(p.env, extraEnv)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%w: docker %s: %w: %s", ErrCommand, args[0], err, msg)
		}

		return "", fmt.Errorf("%w: docker %s: %w", ErrCommand, args[0], err)
	}

	return stdout.String(), nil
}

// afterSignal は、ctx が切れても切れず、ctx が切れてから grace たつと切れる ctx を返す。
// 合図を受けても最後まで走らせたいが、いつまでも待たせたくない命令に使う。
func afterSignal(ctx context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	inner, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(grace)
		defer timer.Stop()

		select {
		case <-timer.C:
			cancel()
		case <-inner.Done():
		}
	})

	return inner, func() {
		stop()
		cancel()
	}
}

// randomName は、コンテナの名前とパスワードに使う、推測できない小文字の英数字を返す。
func randomName() string {
	return strings.ToLower(rand.Text())
}
