// Package postgres は、渡された PostgreSQL の接続先に、使い捨ての作業用の DB を作って消す。
package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

const (
	// NamePrefix は、erv が作る作業用の DB の名前の頭。
	NamePrefix = "erv_"
	// cleanupTimeout は、印を付けられなかった DB を消すのを待つ時間の上限。
	cleanupTimeout = 30 * time.Second
	// OwnerMarker は、作業用の DB のコメントの頭。後ろに持ち主（domain.DatabaseOwner）が続く。
	OwnerMarker = "erv.owner="
)

var (
	// ErrUnsupportedDialect は、PostgreSQL でない接続先を渡されたことを表す。
	ErrUnsupportedDialect = errors.New("postgres: unsupported dialect")
	// ErrNotOwned は、消そうとした DB に、今のプロセスの持ち主の印が無いことを表す。
	ErrNotOwned = errors.New("postgres: database is not owned by this process")
)

var _ usecase.DatabaseProvider = (*WorkDatabaseProvider)(nil)

// WorkDatabaseProvider は、渡された接続先のサーバーに作業用の DB を作り、後片付けで消す。
//
// 消してよい DB の決まり：名前が NamePrefix で始まり、コメントが OwnerMarker と持ち主のものだけを消す。
// そのうえで、今のプロセスが作ったもの（後片付け）か、同じホストで持ち主のプロセスがもういないもの
// （SIGKILL で残ったもの。作る前に消す）に限る。渡された接続先の DB そのものには何も作らず、消さない。
type WorkDatabaseProvider struct {
	owner domain.DatabaseOwner
	alive func(pid int) bool
}

// NewWorkDatabaseProvider は WorkDatabaseProvider を作る。owner は今のプロセス、alive はプロセスがいるかを返す関数。
func NewWorkDatabaseProvider(owner domain.DatabaseOwner, alive func(pid int) bool) *WorkDatabaseProvider {
	return &WorkDatabaseProvider{owner: owner, alive: alive}
}

// Provide は、req.URL につなぎ、持ち主の印を付けた作業用の DB を作って、その DB への接続先を返す。
// 誤りには、パスワードを除いた接続先だけを出す。
func (p *WorkDatabaseProvider) Provide(ctx context.Context, req usecase.DatabaseRequest) (usecase.Database, error) {
	if req.Dialect != domain.DialectPostgres {
		return usecase.Database{}, fmt.Errorf("%w: %s", ErrUnsupportedDialect, req.Dialect)
	}

	conn, err := connect(ctx, req.URL)
	if err != nil {
		return usecase.Database{}, err
	}
	defer conn.Close(context.WithoutCancel(ctx))

	if err := p.dropOrphans(ctx, conn); err != nil {
		return usecase.Database{}, fmt.Errorf("postgres: %s: drop orphaned work databases: %w", req.URL, err)
	}

	name := NamePrefix + randomName()
	if err := p.create(ctx, conn, name); err != nil {
		return usecase.Database{}, fmt.Errorf("postgres: %s: create work database: %w", req.URL, err)
	}

	return usecase.Database{
		URL: req.URL.WithDatabase(name),
		Release: func(ctx context.Context) error {
			conn, err := connect(ctx, req.URL)
			if err != nil {
				return err
			}
			defer conn.Close(ctx)

			if err := drop(ctx, conn, name, p.owner); err != nil {
				return fmt.Errorf("postgres: %s: drop work database %s: %w", req.URL, name, err)
			}

			return nil
		},
	}, nil
}

// create は、作業用の DB を作り、持ち主の印をコメントに付ける。印を付けられなければ作った DB を消す。
func (p *WorkDatabaseProvider) create(ctx context.Context, conn *pgx.Conn, name string) error {
	ident := pgx.Identifier{name}.Sanitize()

	if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		return fmt.Errorf("create: %w", err)
	}

	// COMMENT は値を引数で受けないので、文字列のリテラルにする。持ち主のホスト名は引用符を含まない（domain で確かめる）。
	if _, err := conn.Exec(ctx, "COMMENT ON DATABASE "+ident+" IS '"+OwnerMarker+p.owner.String()+"'"); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()

		_, dropErr := conn.Exec(cleanupCtx, dropStatement(name))

		return errors.Join(fmt.Errorf("comment: %w", err), dropErr)
	}

	return nil
}

// dropOrphans は、erv の印のある作業用の DB のうち、同じホストで持ち主のプロセスがもういないものを消す。
func (p *WorkDatabaseProvider) dropOrphans(ctx context.Context, conn *pgx.Conn) error {
	rows, err := conn.Query(ctx,
		`SELECT datname, shobj_description(oid, 'pg_database') FROM pg_database
		 WHERE starts_with(datname, $1) AND starts_with(shobj_description(oid, 'pg_database'), $2)`,
		NamePrefix, OwnerMarker)
	if err != nil {
		return fmt.Errorf("list: %w", err)
	}

	type found struct {
		name  string
		owner domain.DatabaseOwner
	}

	var orphans []found

	for rows.Next() {
		var name, comment string
		if err := rows.Scan(&name, &comment); err != nil {
			return fmt.Errorf("list: %w", err)
		}

		owner, err := domain.ParseDatabaseOwner(strings.TrimPrefix(comment, OwnerMarker))
		if err == nil && p.owner.Reclaims(owner, p.alive) {
			orphans = append(orphans, found{name: name, owner: owner})
		}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("list: %w", err)
	}

	errs := make([]error, 0, len(orphans))
	for _, o := range orphans {
		errs = append(errs, drop(ctx, conn, o.name, o.owner))
	}

	return errors.Join(errs...)
}

// drop は、名前の頭とコメントの持ち主の印が owner と合うときだけ DB を消す。無ければ何もしない。
// 消す DB への接続が残っていても消す（WITH (FORCE)、PostgreSQL 13 から）。
func drop(
	ctx context.Context,
	conn *pgx.Conn,
	name string,
	owner domain.DatabaseOwner,
) error {
	if !strings.HasPrefix(name, NamePrefix) {
		return fmt.Errorf("%w: %s", ErrNotOwned, name)
	}

	var comment *string

	err := conn.QueryRow(ctx,
		"SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname = $1", name).Scan(&comment)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("read owner of %s: %w", name, err)
	}

	if comment == nil || *comment != OwnerMarker+owner.String() {
		return fmt.Errorf("%w: %s", ErrNotOwned, name)
	}

	if _, err := conn.Exec(ctx, dropStatement(name)); err != nil {
		return fmt.Errorf("drop %s: %w", name, err)
	}

	return nil
}

// dropStatement は、DB を消す SQL を返す。消す DB への接続が残っていても消す（WITH (FORCE)、PostgreSQL 13 から）。
func dropStatement(name string) string {
	return "DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize() + " WITH (FORCE)"
}

// connect は url につなぐ。pgx の誤りはパスワードを出さないが、念のため接続先は String（パスワードを除いたもの）で示す。
func connect(ctx context.Context, url domain.DatabaseURL) (*pgx.Conn, error) {
	conn, err := pgx.Connect(ctx, url.Reveal())
	if err != nil {
		return nil, fmt.Errorf("postgres: connect to %s: %w", url, err)
	}

	return conn, nil
}

// randomName は、作業用の DB の名前に使う、推測できない小文字の英数字を返す。
func randomName() string {
	return strings.ToLower(rand.Text())
}
