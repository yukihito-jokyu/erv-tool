package usecase

import (
	"context"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// SettingReader は erv build の設定ファイルを読む。
type SettingReader interface {
	Read(ctx context.Context, path string) (domain.BuildSetting, error)
	// Locate は、設定を読んだ後に見つかった設定の誤り（*domain.FieldError をまとめたもの）に、設定ファイルの中の場所を付けて返す。
	Locate(ctx context.Context, path string, err error) error
	// ReadRelationRecords は、path の関連の記録ファイルを読む。ファイルが無ければ、記録は無い（誤りにしない）。
	ReadRelationRecords(ctx context.Context, path string) (domain.RelationRecords, error)
	// LocateRelationRecords は、記録をスキーマと照らした誤り（domain.RelationRecords.Check の誤り）に、
	// path の記録ファイルの中の場所を付けて返す。
	LocateRelationRecords(ctx context.Context, path string, err error) error
}

// Site は、書き出すサイトの中身。
type Site struct {
	OutputPath string
	// Versions は、版ごとに流した結果。版の順に並ぶ。
	Versions []VersionOutput
	// Groups は、ER 図「全体」の帯。並べる順に並ぶ。
	Groups []DiagramGroupOutput
	// TenantColumns は、設定にテナントの列の型があるか。無ければ、画面に「テナントの列」の切り替えを出さない。
	TenantColumns bool
	// SQLFlows は、設定の SQL の動きの段階ごとの行。設定に書いた順に並ぶ。
	SQLFlows []SQLFlowOutput
}

// SiteWriter はサイトを書き出す。
type SiteWriter interface {
	Write(ctx context.Context, site Site) error
}

// MigrationSource は、MigrationReader が読むマイグレーションの元。
type MigrationSource struct {
	// Dir はマイグレーションのフォルダ。宣言型（declarative）では、git を動かすフォルダ。
	Dir string
	// Paths は、宣言型のスキーマのパス（Dir からの相対パス）。ほかの形式では空。
	Paths []string
	// Dialect は流す先の DB の種類。形式が DB ごとに流すものを選ぶとき（Liquibase の dbms）と、
	// 形式の設定の DB の種類と食い違わないか確かめるとき（Prisma の migration_lock.toml）に使う。
	Dialect domain.Dialect
}

// MigrationReader はマイグレーションを読み、版の順に並べて返す。
type MigrationReader interface {
	Read(ctx context.Context, src MigrationSource) (domain.Migrations, error)
}

// DatabaseRequest は、DatabaseProvider に用意を頼む DB。
type DatabaseRequest struct {
	Dialect domain.Dialect
	// Version は、Docker で立てるときの版（公式イメージの tag）。
	Version string
	// URL は、渡された接続先。Docker で立てるときは無い（IsZero）。
	URL domain.DatabaseURL
}

// Database は、用意した DB の接続先と後片付け。
type Database struct {
	URL domain.DatabaseURL
	// Release は、用意した DB を消す。呼び出し元の ctx が切れていても後片付けできるよう、切れない ctx で呼ぶ。
	Release func(ctx context.Context) error
}

// DatabaseProvider は、マイグレーションを流す使い捨ての DB を用意する。
type DatabaseProvider interface {
	Provide(ctx context.Context, req DatabaseRequest) (Database, error)
}

// SchemaReader は、DB の今のスキーマを読む。
type SchemaReader interface {
	Read(ctx context.Context, url domain.DatabaseURL) (domain.Schema, error)
}

// MigrationRunner は、マイグレーションの SQL を流す接続を開く。
type MigrationRunner interface {
	Connect(ctx context.Context, url domain.DatabaseURL) (MigrationSession, error)
}

// MigrationSession は、1 つの版を流す 1 本の接続。
// 版ごとに開き直す。前の版の SET などの接続の状態を、次の版に持ち越さないため。
type MigrationSession struct {
	// Exec は、sql を 1 つの問い合わせとして DB に送る。Transaction の外では、erv はトランザクションで囲まない。
	// sql に複数の文があれば、DB が 1 つのトランザクションとして流す（PostgreSQL の simple query）。
	// line は、sql が始まるファイルの中の行。DB が誤りの場所を返したら、誤りにファイルの中の行を「line <行>: 」の形で付ける。
	Exec func(ctx context.Context, sql string, line int) error
	// MySQLVersion は、MySQL のサーバーの版。版の SQL の実行コメント /*!NNNNN … */ を、サーバーが読むものだけ読むのに使う。
	// ほかの DB ではゼロ値。
	MySQLVersion domain.MySQLVersion
	// DataChanges は、Exec で流した文が変えた行（文ごとに DB が返す行数と、文の対象のテーブル）のうち、取り消していない
	// もの（ROLLBACK・ROLLBACK TO の文や、Transaction の取り消しで取り消した文の分を除いたもの）を、流した順に返す。
	// 行を変えない文の分は無い。DB に問い合わせないので、Close の後でも呼べる。
	DataChanges func() []domain.DataChange
	// Transaction は、トランザクションを始めて run を呼び、run が誤りを返さなければ確定する。誤りを返せば取り消す。
	// run の中の文が、囲んだために断られたら（PostgreSQL の CREATE INDEX CONCURRENTLY、前の版の enum に足した値の使用、
	// COMMIT を中に持つ手続きの CALL など）、
	// 取り消してから、囲まずに run をもう一度呼ぶ。取り消したので、前の文を二重に流さない。
	Transaction func(ctx context.Context, run func() error) error
	// Close は接続を閉じる。マイグレーションがトランザクションを開いたまま（BEGIN だけで COMMIT が無い）なら、
	// 流したものを取り消して誤りを返す。閉じると黙って取り消され、スキーマが違って見えるため。
	Close func(ctx context.Context) error
}

// SampleRowsWriter は、仮の行を DB に入れる。1 行でも入らなければ、何も入れずに誤りを返す。
type SampleRowsWriter interface {
	Write(ctx context.Context, url domain.DatabaseURL, rows domain.SampleRows) error
}

// SQLQueryRunner は、SQL の動きの SELECT を流す接続を開く。
type SQLQueryRunner interface {
	Connect(ctx context.Context, url domain.DatabaseURL) (SQLQuerySession, error)
}

// SQLQuerySession は、SQL の動き 1 つの SELECT を流す 1 本の接続。
// 流したものは 1 つのトランザクションの中に置き、SQL ごとに取り消す。SELECT が呼ぶ関数が DB を書き換えても、
// 次の SQL に見せず、DB にも残さないため。
type SQLQuerySession struct {
	// Query は sql を params で流し、列の名前と、DB が文字にした値の行を返す。
	// DB が SQL を断ったら domain.ErrSQLQueryRejected を、パラメータの型が決まらなければ domain.ErrSQLParamType も包む。
	// 流した SQL の変更は、成功しても断られても取り消す。断られた後も、同じ接続で次の SQL を流せる。
	Query func(ctx context.Context, sql string, params []domain.SQLParam) (domain.SQLQueryResult, error)
	// QueryThen は、Query と同じく sql を流し、その変更を取り消す前に、同じ savepoint の中で then（パラメータ無し）を流す。
	// sql と then の結果を返す。sql の変更が DB に何を残したかを then で読むため。
	QueryThen func(
		ctx context.Context, sql string, params []domain.SQLParam, then string,
	) (domain.SQLQueryResult, domain.SQLQueryResult, error)
	// Close は流したものを取り消し、接続を閉じる。
	Close func(ctx context.Context) error
	// SQLMode は、MySQL の接続の sql_mode。SQL を、DB と同じ字句の読み方で段階に分けるのに使う。PostgreSQL ではゼロ値。
	SQLMode domain.SQLMode
}
