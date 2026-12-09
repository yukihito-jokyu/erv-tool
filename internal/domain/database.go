package domain

import (
	"math"
	"net/url"
	"strconv"
	"strings"
)

// DefaultPostgresVersion は、database.version が無いときに Docker で立てる PostgreSQL の版（公式イメージ postgres の tag）。
// 18 は、マイナーの直しの版が出ていて手当ての期間（2030-11-14 まで）がある、いちばん新しいメジャー。
const DefaultPostgresVersion = "18.7-alpine3.24"

// maxHostLength は、ホスト名の長さの上限（DNS の名前の上限）。
const maxHostLength = 253

// databaseURLSchemes は、DB の種類ごとに受け付ける接続先の scheme。
var databaseURLSchemes = map[Dialect][]string{
	DialectPostgres: {"postgres", "postgresql"},
	DialectMySQL:    {"mysql"},
}

// DatabaseURL は、DB の接続先。パスワードを含みうるので、String は scheme・ホスト・DB 名だけを返す。
// 接続に使う元の文字列は Reveal で取り出す。
type DatabaseURL struct {
	u *url.URL
}

// NewDatabaseURL は、dialect の scheme を持ち、ホストのある URL かを確かめて DatabaseURL を作る。
// DB 名はパスでだけ受ける。問い合わせの dbname・database は、String に出ないうえ WithDatabase で替えられないので誤りにする。
// url.Parse の誤りは元の文字列（パスワードを含む）を持つので、包まずに ErrDatabaseURLInvalid を返す。
func NewDatabaseURL(dialect Dialect, raw string) (DatabaseURL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || !hasScheme(dialect, u.Scheme) {
		return DatabaseURL{}, ErrDatabaseURLInvalid
	}

	if q := u.Query(); q.Has("dbname") || q.Has("database") {
		return DatabaseURL{}, ErrDatabaseURLNameInQuery
	}

	return DatabaseURL{u: u}, nil
}

// IsZero は、接続先が無いかを返す。
func (d DatabaseURL) IsZero() bool {
	return d.u == nil
}

// String は、パスワード・ユーザー・問い合わせの部分を除いた接続先を返す。ログや誤りにはこれを出す。
func (d DatabaseURL) String() string {
	if d.u == nil {
		return ""
	}

	return d.u.Scheme + "://" + d.u.Host + d.u.EscapedPath()
}

// GoString は、%#v でもパスワードを出さないように String と同じものを返す。
func (d DatabaseURL) GoString() string {
	return d.String()
}

// Reveal は、パスワードを含む接続先を返す。DB へ接続するときにだけ使う。
func (d DatabaseURL) Reveal() string {
	if d.u == nil {
		return ""
	}

	return d.u.String()
}

// DatabaseName は、接続先の DB 名を返す。
func (d DatabaseURL) DatabaseName() string {
	if d.u == nil {
		return ""
	}

	return strings.TrimPrefix(d.u.Path, "/")
}

// WithDatabase は、DB 名を name に替えた接続先を返す。
func (d DatabaseURL) WithDatabase(name string) DatabaseURL {
	if d.u == nil {
		return d
	}

	u := *d.u
	u.Path = "/" + name
	u.RawPath = ""

	return DatabaseURL{u: &u}
}

// DatabaseOwner は、erv が作ったコンテナや作業用の DB の持ち主（ホスト名とプロセス番号）。
// 持ち主のプロセスがもういないものだけを、次の起動で消す。
type DatabaseOwner struct {
	host string
	pid  int
}

// NewDatabaseOwner は、ホスト名とプロセス番号を確かめて DatabaseOwner を作る。
func NewDatabaseOwner(host string, pid int) (DatabaseOwner, error) {
	if host == "" || len(host) > maxHostLength ||
		strings.ContainsFunc(host, func(r rune) bool { return r == ':' || r == '\'' || r <= ' ' || isInvisible(r) }) {
		return DatabaseOwner{}, ErrDatabaseOwnerHostInvalid
	}

	if pid < 1 || pid > math.MaxInt32 {
		return DatabaseOwner{}, ErrDatabaseOwnerPIDOutOfRange
	}

	return DatabaseOwner{host: host, pid: pid}, nil
}

// ParseDatabaseOwner は、String が返す「<ホスト名>:<プロセス番号>」の形を読む。
func ParseDatabaseOwner(s string) (DatabaseOwner, error) {
	host, pid, ok := strings.Cut(s, ":")
	if !ok {
		return DatabaseOwner{}, ErrDatabaseOwnerInvalid
	}

	n, err := strconv.Atoi(pid)
	if err != nil {
		return DatabaseOwner{}, ErrDatabaseOwnerInvalid
	}

	return NewDatabaseOwner(host, n)
}

// String は「<ホスト名>:<プロセス番号>」を返す。
func (o DatabaseOwner) String() string {
	return o.host + ":" + strconv.Itoa(o.pid)
}

// PID はプロセス番号を返す。
func (o DatabaseOwner) PID() int {
	return o.pid
}

// Reclaims は、o（今のプロセス）が other の持ち物を消してよいかを返す。
// 同じホストで、別のプロセスで、そのプロセスがもういない（alive が false）ときだけ消してよい。
// 別のホストのプロセスの生き死には分からないので消さない。
func (o DatabaseOwner) Reclaims(other DatabaseOwner, alive func(pid int) bool) bool {
	return other.host == o.host && other.pid != o.pid && !alive(other.pid)
}

func hasScheme(dialect Dialect, scheme string) bool {
	for _, s := range databaseURLSchemes[dialect] {
		if strings.EqualFold(s, scheme) {
			return true
		}
	}

	return false
}
