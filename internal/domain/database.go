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

// DefaultMySQLVersion は、database.version が無いときに Docker で立てる MySQL の版（公式イメージ mysql の tag）。
// 9.7 は、直しの版が出ていて手当ての期間（Premier が 2031-04、Extended が 2034-04 まで）がある、いちばん新しい LTS。
// 3 桁の tag（9.7.4）は直しの版（9.7.4.1）が出ると動くので、4 桁で止める。
const DefaultMySQLVersion = "9.7.4.1-oraclelinux9"

// maxNamespaceLength は、持ち主の名前空間の印の長さの上限。Docker のラベルの値に収まる長さにする。
const maxNamespaceLength = 253

// namespaceChars は、持ち主の名前空間の印に使える文字。
const namespaceChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_."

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

// DatabaseOwner は、erv が立てたコンテナの持ち主。プロセス番号と、その番号でプロセスを引く範囲（PID 名前空間）の印を持つ。
// 名前空間の印は、同じ OS の起動の同じ PID 名前空間でだけ同じ値になる（infra/process.PIDNamespace）。
// ホスト名は別の機械や --hostname のコンテナでも重なるので、生き死にの判断に使わない。
type DatabaseOwner struct {
	namespace string
	pid       int
}

// NewDatabaseOwner は、名前空間の印とプロセス番号を確かめて DatabaseOwner を作る。
// 印が空なのは、名前空間を確かめられない OS で、その持ち主は誰の持ち物も消さず、誰にも消されない。
func NewDatabaseOwner(namespace string, pid int) (DatabaseOwner, error) {
	if len(namespace) > maxNamespaceLength || strings.Trim(namespace, namespaceChars) != "" {
		return DatabaseOwner{}, ErrDatabaseOwnerNamespaceInvalid
	}

	if pid < 1 || pid > math.MaxInt32 {
		return DatabaseOwner{}, ErrDatabaseOwnerPIDOutOfRange
	}

	return DatabaseOwner{namespace: namespace, pid: pid}, nil
}

// ParseDatabaseOwner は、String が返す「<名前空間>:<プロセス番号>」の形を読む。
func ParseDatabaseOwner(s string) (DatabaseOwner, error) {
	namespace, pid, ok := strings.Cut(s, ":")
	if !ok {
		return DatabaseOwner{}, ErrDatabaseOwnerInvalid
	}

	n, err := strconv.Atoi(pid)
	if err != nil {
		return DatabaseOwner{}, ErrDatabaseOwnerInvalid
	}

	return NewDatabaseOwner(namespace, n)
}

// String は「<名前空間>:<プロセス番号>」を返す。
func (o DatabaseOwner) String() string {
	return o.namespace + ":" + strconv.Itoa(o.pid)
}

// PID はプロセス番号を返す。
func (o DatabaseOwner) PID() int {
	return o.pid
}

// Reclaims は、o（今のプロセス）が other の持ち物を消してよいかを返す。
// 同じ名前空間で、別のプロセスで、そのプロセスがもういない（alive が false）ときだけ消してよい。
// 別の名前空間（別の機械・別の起動・別の PID 名前空間のコンテナ）や、名前空間が分からない持ち主の pid は、
// こちらで引いても生き死にが分からないので消さない。
func (o DatabaseOwner) Reclaims(other DatabaseOwner, alive func(pid int) bool) bool {
	return o.namespace != "" && other.namespace == o.namespace && other.pid != o.pid && !alive(other.pid)
}

func hasScheme(dialect Dialect, scheme string) bool {
	for _, s := range databaseURLSchemes[dialect] {
		if strings.EqualFold(s, scheme) {
			return true
		}
	}

	return false
}
