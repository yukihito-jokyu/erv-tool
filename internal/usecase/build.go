package usecase

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// BuildInput は erv build に渡す値。
type BuildInput struct {
	ConfigPath string
}

// BuildOutput は erv build の結果。
type BuildOutput struct {
	MigrationsPath string
	OutputPath     string
	// Versions は、版ごとに流した結果。版の順に並ぶ。
	Versions []VersionOutput
}

// VersionOutput は、1 つの版を流した結果。
type VersionOutput struct {
	Version string
	// File は、マイグレーションのフォルダからの相対パス。フォルダの中に無いもの（宣言型の <コミット>:<ファイル> など）はそのまま。
	File string
	// Description は、版の説明（マイグレーションの先頭のコメント。domain.Migration.Description）。無ければ空。
	Description string
	// Elapsed は、版の SQL を流すのにかかった時間。接続を開く時間と、流した後にスキーマを読む時間は含めない。
	Elapsed time.Duration
	// Tables からは、流した後のスキーマにあるものの数。Tables はビューも含み、Columns などは全部のテーブルの合計。
	Tables      int
	Columns     int
	Constraints int
	Indexes     int
	Triggers    int
	Functions   int
	Extensions  int
	// Changes は、1 つ前の版のスキーマからの変更。最初の版は、空のスキーマからの変更（全部の追加）。
	Changes []ChangeOutput
	// ObjectChanges は、Changes のうち、テーブルに属さないもの（列挙型・シーケンス・関数・拡張）の変更。無ければ nil。
	ObjectChanges []ChangeOutput
	// DataSummary は、版の文が変えた行のまとめ。"insert"（足しただけ。データ投入）・"update"（変えたか消した。データ更新）・
	// "unknown"（変えたか消したものが無く、どう変えたかが分からないものがある）のどれかで、行を変えていなければ空。
	DataSummary string
	// DataChanges は、版の文が変えた行を、種類とテーブルの組ごとにまとめたもの。並びは最初に出た順。無ければ nil。
	DataChanges []DataChangeOutput
	// SchemaSummary は、版の一覧の要約に出すスキーマの変わり方（domain.SchemaSummary）。スキーマを変えていなければ空。
	SchemaSummary string
	// SummaryTables は、版で足した・消した・変えたテーブルの数。
	SummaryTables int
	// Diagram は、ER 図「差分のみ」に出すテーブル。版で足した・変えた・行だけを変えた・消したテーブル、
	// その後にそれらと外部キーで関わるテーブルの順に並ぶ。変わったテーブルが無ければ nil。
	Diagram []DiagramTableOutput
	// Unchanged は、版のスキーマのテーブルのうち Diagram に無いもの（Status は "unchanged"）。名前の順に並ぶ。
	// ER 図「全体」は Diagram と合わせて出す。無ければ nil。
	Unchanged []DiagramTableOutput
	// Relations は、版のスキーマの関連（外部キー、関連の記録、列名からの推定）。列を足した版の新しい順に並び、同じ版の中は
	// テーブルの名前の順、同じテーブルの中では列の順に並ぶ。無ければ nil。
	Relations []RelationOutput
	// RelationCounts は、Relations の状態ごとの数。
	RelationCounts RelationCountsOutput
}

// DiagramGroupOutput は、ER 図「全体」の帯 1 つ。
type DiagramGroupOutput struct {
	// Name は、帯の見出し。設定のグループの名前か、どのグループにも入らないテーブルの「未分類」。
	Name string
	// Tables は、帯に置くテーブルの枠を、置く順に並べたもの。全部の版を通して同じ。
	Tables []DiagramSlotOutput
}

// DiagramSlotOutput は、ER 図「全体」のテーブル 1 つの枠。
type DiagramSlotOutput struct {
	// ID は、DiagramTableOutput.ID。
	ID string
	// KeyRows・AllRows は、全部の版（テーブルを消した版を除く）を通した、箱の見出しの下の行の数の最大。列の表示が「主キーと変更」と「すべての列」のとき。
	// テナントの列を出したときの数で、KeyRowsNoTenant・AllRowsNoTenant は隠したときの数。
	KeyRows         int
	AllRows         int
	KeyRowsNoTenant int
	AllRowsNoTenant int
}

// DiagramTableOutput は、ER 図「差分のみ」に出すテーブル 1 つ。
type DiagramTableOutput struct {
	// ID は、スキーマと名前を 1 つずつ引用符で囲んで「.」でつないだもの（"<スキーマ>"."<名前>"）。
	// 名前に「.」があっても別のテーブルと同じにならない。ForeignKeyOutput.Table が指す。
	ID     string
	Schema string
	Name   string
	// Label は、画面に出す名前。public と空のスキーマは省き、「.」か引用符の字を含む部分だけを引用符で囲む
	// （domain.TableName.Label）。
	Label   string
	Comment string
	// Kind は "table"・"view"・"materialized_view" のどれか。
	Kind string
	// Status は "added"・"changed"・"data"（行だけを変えた）・"dropped"・"neighbor"（変わったテーブルと外部キーで関わる）・
	// "unchanged"（ER 図「全体」だけに出す、変わっていないテーブル）のどれか。
	Status string
	// Data は、Status が "data" のときの行の変わり方。"insert"・"update"・"unknown" のどれかで、ほかの状態では空。
	Data string
	// Columns は、テーブルの列の順に並び、その後に消した列が続く。消したテーブルでは前の版の列。
	Columns []DiagramColumnOutput
	// AddedIndexes は、版で足した索引。
	AddedIndexes []DiagramIndexOutput
	// IndexChanged は、版で索引を足したか、消したか、変えたか。
	IndexChanged bool
	// ForeignKeys は、テーブルから出る関連の線。外部キー（消したテーブルでは前の版のもの）の後に、外部キーの制約の無い
	// 確認済みと推定の関連が続く。除外した関連は入れない。
	ForeignKeys []ForeignKeyOutput
	// Constraints は、テーブルの制約（主キー・UNIQUE・外部キー・CHECK）の数。消したテーブルでは前の版のもの。
	Constraints int
	// Triggers は、テーブルのトリガー。消したテーブルでは前の版のもの。足したテーブルと消したテーブルのトリガーは
	// Changes に出ないので、版の説明のパネルはこれで出す。無ければ nil。
	Triggers []TriggerOutput
	// Changes は、版でのテーブルのスキーマの変更。行だけを変えたテーブルと関わるだけのテーブルでは nil。
	Changes []ChangeOutput
}

// DiagramColumnOutput は、図に出すテーブルの列 1 つ。
type DiagramColumnOutput struct {
	Name       string
	Type       string
	PrimaryKey bool
	ForeignKey bool
	// Change は "added"・"changed"・"dropped" のどれかで、変わっていなければ空。
	Change string
	// TypeBefore は、型を変えた列の前の型。型を変えていなければ空。
	TypeBefore string
	// InKeys は、列の表示が「主キーと変更」のときも箱に出す列か。
	InKeys bool
	// Tenant は、ヘッダの「テナントの列」を隠したとき、箱から外す列か。
	Tenant bool
}

// DiagramIndexOutput は、索引 1 つ。
type DiagramIndexOutput struct {
	Name string
	// Keys は、キーの列の名前（domain.Dialect.DisplayNameInList）か式。キーの順に並ぶ。
	Keys []string
}

// TriggerOutput は、テーブルのトリガー 1 つ。Label は、画面に出す「<テーブル>.<トリガー>」（ChangeOutput.Label と同じ決まり）。
type TriggerOutput struct {
	Name  string
	Label string
}

// ForeignKeyOutput は、関連の線 1 つ。外部キーか、外部キーの制約の無い確認済みか推定の関連。
// ColumnLabels・ReferencedColumnLabels は、Columns・ReferencedColumns を画面に出す形
// （domain.Dialect.DisplayNameInList）にしたもの。
type ForeignKeyOutput struct {
	// Key は、線の関連の鍵。版の関連のうち同じ関連の RelationOutput.Key と同じ値になる。
	Key          string
	Columns      []string
	ColumnLabels []string
	// Table は、指す先のテーブルの DiagramTableOutput.ID。
	Table                  string
	ReferencedColumns      []string
	ReferencedColumnLabels []string
	// Referencing は、指す側の端の多重度。"many"（0 以上）か "zeroOrOne"（0 か 1）。
	Referencing string
	// Referenced は、指される側の端の多重度。"one"（必ず 1）・"zeroOrOne"（0 か 1）・"many"（0 以上）のどれか。
	Referenced string
	// Dropped は、版で消えた外部キー（前の版にあって版に無い）か。
	Dropped bool
	// State は、"confirmed"（確認済み。外部キーと、記録で確認済みとした関連）か "inferred"（列名からの推定）。
	State string
	// Detail は、ER 図で線を選んだときに出す詳細（#29）。版で消えた外部キーと、消したテーブルの外部キーでは nil。
	Detail *RelationDetailOutput
}

// RelationDetailOutput は、ER 図で選んだ関連の線の詳細（domain.RelationDetail）。
type RelationDetailOutput struct {
	// Inference は「erv の推定」。推定の理由か、推定していないことを書いた文。
	Inference string
	// Grounds は「確かめた根拠」。外部キーの制約と、関連の記録に書いた根拠の順。無ければ nil。
	Grounds []string
	// Since は、関連の列を足した版。分からなければ空。
	Since string
	// Requests は、「確認済みにする」「除外する」でコピーする依頼文（#30）。頼めない操作は含まない。無ければ nil。
	Requests []RecordRequestOutput
	// RecordNotes は、頼めない操作のわけ。無ければ nil。
	RecordNotes []string
}

// RecordRequestOutput は、選んだ関連を記録するよう AI に頼む依頼文 1 つ（domain.RecordRequest）。
type RecordRequestOutput struct {
	// Action は "confirm"（確認済みにする）か "exclude"（除外する）。
	Action string
	// Text は、依頼文と、関連の記録ファイルに貼る下書き。
	Text string
}

// DataChangeOutput は、版の文が 1 つのテーブルの行を変えたこと。
type DataChangeOutput struct {
	// Kind は "insert"・"update"・"delete"・"unknown"（行をどう変えたかが分からない。DO・CALL、
	// 足したか直したかを区別できない INSERT … ON CONFLICT DO UPDATE など）のどれか。
	Kind string
	// Table は「<スキーマ>.<名前>」（domain.Dialect.DisplayName）。テーブルが分からなければ空。
	Table string
	// TableSchema・TableName は、Table のスキーマと名前。テーブルが分からなければ両方とも空。
	TableSchema string
	TableName   string
	// TableLabel は、画面に出すテーブルの名前（DiagramTableOutput.Label と同じ決まり）。テーブルが分からなければ空。
	TableLabel string
	// Rows は変えた行の数。行数が分からなければ（TRUNCATE、DO・CALL など）0。
	Rows int64
}

// ChangeOutput は、隣り合う版のスキーマの変更 1 つ。
type ChangeOutput struct {
	// Kind は変更の種類（table_added・column_renamed・column_type_changed など）。
	Kind string
	// Table は、変わったもののテーブル（<スキーマ>.<名前>。domain.Dialect.DisplayName）。列挙型・シーケンス・関数・拡張では空。
	Table string
	// TableSchema・TableName は、Table のスキーマと名前。列挙型・シーケンス・関数・拡張では両方とも空。
	TableSchema string
	TableName   string
	// Name は、変わったもの（列・制約・索引・トリガー・列挙型・シーケンス・関数・拡張）の名前。テーブルそのものの変更では空。
	// 名前の変更では後の名前。テーブルに属すものは名前そのもの。列挙型・シーケンス・関数は、スキーマを付けて
	// domain.Dialect.DisplayName で書いたもので、関数は <スキーマ>.<名前>(<引数の型>)。
	Name string
	// Label は、画面に出す変わったもの。テーブルに属すものは「<DiagramTableOutput.Label>.<名前>」、テーブルそのものの変更は
	// テーブルの Label、属さないものは Name。列の名前の変更は前の名前で指す（後の名前は前後の値に出る）。
	Label string
	// QualifiedName は、CLI に出す変わったもの。テーブルに属すものは「<Table>.<名前>」、テーブルそのものの変更は Table、
	// 属さないものは Name。名前の変更では後の名前で指す。
	QualifiedName string
	// Before・After は、変わる前と後の値（名前・型・コメント・定義・版など）。追加と削除では空。
	Before string
	After  string
}

// MigrationReaders は、マイグレーションの形式ごとの読み手。
type MigrationReaders struct {
	Flyway        MigrationReader
	GolangMigrate MigrationReader
	Goose         MigrationReader
	Liquibase     MigrationReader
	Prisma        MigrationReader
	Declarative   MigrationReader
}

// Databases は、マイグレーションを流す使い捨ての DB に関わる実装。
// マイグレーションは、いつもサーバー（Docker で立てたものか、設定の接続先）の上に Server で作った作業用の DB に流す。
type Databases struct {
	// Docker は、Docker でコンテナを立てる。設定に接続先が無いときに使う。DB の種類は DatabaseRequest で渡す。
	Docker DatabaseProvider
	// Dialects は、DB の種類ごとの、作業用の DB を作り、流し、読む実装。
	Dialects map[domain.Dialect]DialectDatabases
}

// DialectDatabases は、1 つの DB の種類の、作業用の DB を作り、流し、読む実装。
type DialectDatabases struct {
	// Server は、渡された接続先のサーバーに作業用の DB を作る。
	Server DatabaseProvider
	// Runner は、作業用の DB にマイグレーションを流す。
	Runner MigrationRunner
	// Schemas は、作業用の DB のスキーマを読む。
	Schemas SchemaReader
	// SampleRows・Queries は、SQL の動きの仮の行を入れ、SELECT を流す。SQL の動きを出せない DB の種類では nil。
	SampleRows SampleRowsWriter
	Queries    SQLQueryRunner
}

// releaseTimeout は、使い捨ての DB の後片付けを待つ時間の上限。
const releaseTimeout = 30 * time.Second

// BuildUsecase は設定とマイグレーションを読み、版ごとに流してスキーマを読み、サイトを書き出す。
type BuildUsecase struct {
	reader     SettingReader
	migrations MigrationReaders
	databases  Databases
	writer     SiteWriter
	now        func() time.Time
}

// NewBuildUsecase は BuildUsecase を作る。now は、版を流した時間を測るのに使う。
func NewBuildUsecase(
	reader SettingReader, migrations MigrationReaders, databases Databases, writer SiteWriter, now func() time.Time,
) *BuildUsecase {
	return &BuildUsecase{reader: reader, migrations: migrations, databases: databases, writer: writer, now: now}
}

// Build は設定とマイグレーションを読み、版ごとに流してスキーマを読み、サイトを書き出す。
func (u *BuildUsecase) Build(ctx context.Context, in BuildInput) (BuildOutput, error) {
	setting, err := u.reader.Read(ctx, in.ConfigPath)
	if err != nil {
		return BuildOutput{}, fmt.Errorf("read setting: %w", err)
	}

	records, err := u.reader.ReadRelationRecords(ctx, setting.RelationRecordsPath())
	if err != nil {
		return BuildOutput{}, fmt.Errorf("read relation records: %w", err)
	}

	migrations, err := u.readMigrations(ctx, setting)
	if err != nil {
		return BuildOutput{}, err
	}

	if versionErr := setting.CheckSQLFlowVersions(migrations); versionErr != nil {
		return BuildOutput{}, fmt.Errorf("read setting: %w", u.reader.Locate(ctx, in.ConfigPath, versionErr))
	}

	dbs, ok := u.databases.Dialects[setting.Dialect()]
	if !ok {
		return BuildOutput{}, fmt.Errorf("build: %w: %s", domain.ErrUnsupportedDialect, setting.Dialect())
	}

	var (
		versions []VersionOutput
		groups   []DiagramGroupOutput
	)

	err = u.withServer(ctx, setting, func(server domain.DatabaseURL) error {
		snapshots, runs, snapErr := u.snapshot(ctx, setting, dbs, server, migrations)
		if snapErr != nil {
			return snapErr
		}

		if checkErr := checkRecords(records, snapshots); checkErr != nil {
			return fmt.Errorf("check relation records: %w",
				u.reader.LocateRelationRecords(ctx, setting.RelationRecordsPath(), checkErr))
		}

		versions, groups = summarize(setting, migrations, snapshots, runs, records)

		flows, flowErr := u.collectSQLFlows(ctx, setting, dbs, server, migrations)
		if flowErr != nil {
			return flowErr
		}

		site := Site{
			OutputPath: setting.OutputPath(), Versions: versions, Groups: groups,
			TenantColumns: setting.TenantColumns().Any(), SQLFlows: flows,
		}
		if writeErr := u.writer.Write(ctx, site); writeErr != nil {
			return fmt.Errorf("write site: %w", writeErr)
		}

		return nil
	})
	if err != nil {
		return BuildOutput{}, err
	}

	return BuildOutput{
		MigrationsPath: setting.MigrationsPath(),
		OutputPath:     setting.OutputPath(),
		Versions:       versions,
	}, nil
}

// checkRecords は、関連の記録を最後の版のスキーマと照らす。記録は今のコードを調べて書くので、最後の版と照らす。
// 版が無ければ、空のスキーマと照らす（記録があれば、テーブルが無い誤りになる）。
func checkRecords(records domain.RelationRecords, snapshots domain.Snapshots) error {
	var last domain.Schema
	if all := snapshots.All(); len(all) > 0 {
		last = all[len(all)-1].Schema()
	}

	return records.Check(last)
}

func (u *BuildUsecase) readMigrations(ctx context.Context, setting domain.BuildSetting) (domain.Migrations, error) {
	var reader MigrationReader

	switch setting.MigrationsFormat() {
	case domain.MigrationFormatFlyway:
		reader = u.migrations.Flyway
	case domain.MigrationFormatGolangMigrate:
		reader = u.migrations.GolangMigrate
	case domain.MigrationFormatGoose:
		reader = u.migrations.Goose
	case domain.MigrationFormatLiquibase:
		reader = u.migrations.Liquibase
	case domain.MigrationFormatPrisma:
		reader = u.migrations.Prisma
	case domain.MigrationFormatDeclarative:
		reader = u.migrations.Declarative
	default:
		return domain.Migrations{}, fmt.Errorf("read migrations: %w: %q",
			domain.ErrUnsupportedMigrationFormat, setting.MigrationsFormat())
	}

	migrations, err := reader.Read(ctx, MigrationSource{
		Dir:     setting.MigrationsPath(),
		Paths:   setting.MigrationsPaths(),
		Dialect: setting.Dialect(),
	})
	if err != nil {
		return domain.Migrations{}, fmt.Errorf("read migrations: %w", err)
	}

	return migrations, nil
}

// versionRun は、1 つの版の SQL を流した結果。
type versionRun struct {
	// elapsed は、SQL を流すのにかかった時間。
	elapsed time.Duration
	// data は、SQL の文が変えた行。
	data         domain.DataChanges
	mysqlVersion domain.MySQLVersion
}

// snapshot は、版の順にマイグレーションを流し、1 つ流すごとにスキーマを読む。
// 前の版に重ねる形式は全部の版を 1 つの作業用の DB に順に流し、宣言型は版ごとに新しい作業用の DB に流す。
// 最初に失敗した版で止まる。版ごとに流した結果も、スナップショットと同じ順に返す。
func (u *BuildUsecase) snapshot(
	ctx context.Context, setting domain.BuildSetting, dbs DialectDatabases, server domain.DatabaseURL,
	migrations domain.Migrations,
) (domain.Snapshots, []versionRun, error) {
	all := migrations.All()

	groups := [][]domain.Migration{all}
	if !setting.MigrationsFormat().Cumulative() {
		groups = make([][]domain.Migration, 0, len(all))
		for _, m := range all {
			groups = append(groups, []domain.Migration{m})
		}
	}

	items := make([]domain.Snapshot, 0, len(all))
	runs := make([]versionRun, 0, len(all))

	for _, group := range groups {
		err := withDatabase(ctx, dbs.Server, DatabaseRequest{Dialect: setting.Dialect(), URL: server},
			func(db Database) error {
				s, r, err := u.applyAll(ctx, dbs, setting.Dialect(), db.URL, group)
				items = append(items, s...)
				runs = append(runs, r...)

				return err
			})
		if err != nil {
			return domain.Snapshots{}, nil, err
		}
	}

	snapshots, err := domain.NewSnapshots(items)
	if err != nil {
		return domain.Snapshots{}, nil, fmt.Errorf("snapshot: %w", err)
	}

	return snapshots, runs, nil
}

// applyAll は、ms を順に url の DB に流し、1 つ流すごとにスキーマを読む。失敗したら、それまでの結果と誤りを返す。
func (u *BuildUsecase) applyAll(
	ctx context.Context, dbs DialectDatabases, kind domain.Dialect, url domain.DatabaseURL, ms []domain.Migration,
) ([]domain.Snapshot, []versionRun, error) {
	items := make([]domain.Snapshot, 0, len(ms))
	runs := make([]versionRun, 0, len(ms))

	for _, m := range ms {
		s, r, err := u.apply(ctx, dbs, kind, url, m)
		if err != nil {
			return items, runs, err
		}

		items = append(items, s)
		runs = append(runs, r)
	}

	return items, runs, nil
}

// apply は、m を url の DB に流し、流した後のスキーマを読む。流した結果も返す。
// 流せなければ、ファイルと版を付けた誤り（*domain.MigrationFileError）を返す。
// MySQL では、前の版の列と合わせる手がかりに、版の SQL に書いた列の名前の変更をスナップショットに添える。
func (u *BuildUsecase) apply(
	ctx context.Context, dbs DialectDatabases, kind domain.Dialect, url domain.DatabaseURL, m domain.Migration,
) (domain.Snapshot, versionRun, error) {
	r, err := u.run(ctx, dbs.Runner, url, m)
	if err != nil {
		return domain.Snapshot{}, versionRun{}, fmt.Errorf("apply migration: %w",
			&domain.MigrationFileError{Files: []string{m.File()}, Err: fmt.Errorf("version %s: %w", m.Version(), err)})
	}

	schema, err := dbs.Schemas.Read(ctx, url)
	if err != nil {
		return domain.Snapshot{}, versionRun{}, fmt.Errorf("read schema: version %s: %w", m.Version(), err)
	}

	var renames []domain.ColumnRename
	if kind == domain.DialectMySQL {
		renames = domain.MySQLColumnRenames(m.Statements(), r.mysqlVersion)
	}

	snapshot, err := domain.NewSnapshotWithColumnRenames(m.Version(), schema, renames)
	if err != nil {
		return domain.Snapshot{}, versionRun{}, fmt.Errorf("snapshot: %w", err)
	}

	return snapshot, r, nil
}

// run は、1 本の接続で m の文を順に流し、流すのにかかった時間と、文が変えた行（取り消した分を除く）を返す。
// 接続を開く時間と閉じる時間は含めない。
// m.InTransaction() なら、文の全部を 1 つのトランザクションで囲んで流す。
func (u *BuildUsecase) run(
	ctx context.Context, runner MigrationRunner, url domain.DatabaseURL, m domain.Migration,
) (versionRun, error) {
	session, err := runner.Connect(ctx, url)
	if err != nil {
		return versionRun{}, err
	}

	exec := func() error { return execAll(ctx, session, m.Statements(), m.StatementLines()) }

	start := u.now()

	var execErr error
	if m.InTransaction() {
		execErr = session.Transaction(ctx, exec)
	} else {
		execErr = exec()
	}

	elapsed := u.now().Sub(start)
	closeErr := session.Close(ctx)

	// 流せなかったときは、その誤りだけを返す。閉じる誤り（失敗した文の中で開いたトランザクションなど）は、その結果なので添えない。
	if execErr != nil {
		return versionRun{}, execErr
	}

	if closeErr != nil {
		return versionRun{}, closeErr
	}

	data, err := domain.NewDataChanges(session.DataChanges())
	if err != nil {
		return versionRun{}, fmt.Errorf("data changes: %w", err)
	}

	return versionRun{elapsed: elapsed, data: data, mysqlVersion: session.MySQLVersion}, nil
}

// execAll は statements を順に流す。lines は文ごとの、ファイルの中で文が始まる行。
// 文が 2 つ以上あれば、誤りに何番目の文かを付ける。
func execAll(ctx context.Context, session MigrationSession, statements []string, lines []int) error {
	for i, sql := range statements {
		err := session.Exec(ctx, sql, lines[i])
		if err == nil {
			continue
		}

		if len(statements) > 1 {
			return fmt.Errorf("statement %d of %d: %w", i+1, len(statements), err)
		}

		return err
	}

	return nil
}

// summarize は、版ごとの結果を版の順に並べ、ER 図「全体」の帯を決める。migrations・snapshots・runs は同じ順に並んでいる。
// ファイルは、マイグレーションのフォルダからの相対パスにする。
func summarize(
	setting domain.BuildSetting, migrations domain.Migrations, snapshots domain.Snapshots, runs []versionRun,
	records domain.RelationRecords,
) ([]VersionOutput, []DiagramGroupOutput) {
	all := migrations.All()
	dialect := setting.Dialect()
	diffs := snapshots.Diffs(setting.MigrationsFormat(), dialect)
	relations := snapshots.Relations(diffs, records)
	out := make([]VersionOutput, 0, snapshots.Len())
	full := make([][]domain.DiagramTable, 0, snapshots.Len())
	tenants := setting.TenantColumns()

	var before domain.Schema

	for i, s := range snapshots.All() {
		diagram := domain.NewDiffDiagram(before, s.Schema(), diffs[i], runs[i].data, relations[i])
		unchanged := domain.UnchangedTables(s.Schema(), diagram)
		full = append(full, append(diagram.Tables(), unchanged...))
		summary := domain.NewVersionSummary(diffs[i], runs[i].data)
		before = s.Schema()

		changes := changeOutputs(diffs[i].Changes(), dialect)
		v := VersionOutput{
			Version:        s.Version().String(),
			File:           relativeFile(setting.MigrationsPath(), all[i].File()),
			Description:    all[i].Description(),
			Elapsed:        runs[i].elapsed,
			Tables:         len(s.Schema().Tables()),
			Functions:      len(s.Schema().Functions()),
			Extensions:     len(s.Schema().Extensions()),
			Changes:        changes,
			ObjectChanges:  objectChanges(changes),
			DataSummary:    string(summary.Data()),
			DataChanges:    dataChangeOutputs(runs[i].data, dialect),
			SchemaSummary:  string(summary.Schema()),
			SummaryTables:  summary.Tables(),
			Diagram:        diagramOutputs(diagram.Tables(), tenants, dialect),
			Unchanged:      diagramOutputs(unchanged, tenants, dialect),
			Relations:      relationOutputs(relations[i], dialect),
			RelationCounts: relationCountsOutput(relations[i]),
		}

		for _, t := range s.Schema().Tables() {
			v.Columns += len(t.Columns())
			v.Constraints += len(t.Constraints())
			v.Indexes += len(t.Indexes())
			v.Triggers += len(t.Triggers())
		}

		out = append(out, v)
	}

	return out, groupOutputs(domain.NewDiagramSlots(setting.TableGroups(), tenants, full))
}

// groupOutputs は、ER 図「全体」の帯を結果の形にする。帯が無ければ nil を返す。
func groupOutputs(slots domain.DiagramSlots) []DiagramGroupOutput {
	var out []DiagramGroupOutput

	for _, g := range slots.Groups() {
		o := DiagramGroupOutput{Name: g.Name()}
		for _, s := range g.Slots() {
			o.Tables = append(o.Tables, DiagramSlotOutput{
				ID:              s.Table().Key(),
				KeyRows:         s.Rows(domain.DiagramRowsKeys, true),
				AllRows:         s.Rows(domain.DiagramRowsAll, true),
				KeyRowsNoTenant: s.Rows(domain.DiagramRowsKeys, false),
				AllRowsNoTenant: s.Rows(domain.DiagramRowsAll, false),
			})
		}

		out = append(out, o)
	}

	return out
}

// diagramOutputs は、図に出すテーブルを版の結果の形にする。tenants はテナントの列の型。無ければ nil を返す。
func diagramOutputs(
	tables []domain.DiagramTable, tenants domain.TenantColumns, dialect domain.Dialect,
) []DiagramTableOutput {
	var out []DiagramTableOutput

	for _, dt := range tables {
		out = append(out, diagramTableOutput(dt, tenants, dialect))
	}

	return out
}

// diagramTableOutput は、図に出すテーブル 1 つを版の結果の形にする。
func diagramTableOutput(
	dt domain.DiagramTable,
	tenants domain.TenantColumns,
	dialect domain.Dialect,
) DiagramTableOutput {
	t := dt.Table()
	o := DiagramTableOutput{
		ID:           t.Name().Key(),
		Schema:       t.Name().Namespace(),
		Name:         t.Name().Name(),
		Label:        t.Name().Label(dialect),
		Comment:      t.Comment(),
		Kind:         string(t.Kind()),
		Status:       string(dt.Status()),
		Data:         string(dt.Data()),
		IndexChanged: dt.IndexChanged(),
		Constraints:  len(t.Constraints()),
	}

	for _, tr := range t.Triggers() {
		o.Triggers = append(o.Triggers, TriggerOutput{Name: tr.Name(), Label: subLabel(o.Label, dialect, tr.Name())})
	}

	if changes := dt.Changes(); len(changes) > 0 {
		o.Changes = changeOutputs(changes, dialect)
	}

	for _, c := range dt.Columns() {
		typeBefore, _ := c.TypeBefore()
		o.Columns = append(o.Columns, DiagramColumnOutput{
			Name: c.Column().
				Name(),
			Type:       c.Column().Type(),
			PrimaryKey: c.PrimaryKey(),
			ForeignKey: c.ForeignKey(),
			Change:     string(c.Change()),
			TypeBefore: typeBefore,
			InKeys:     dt.InKeys(c),
			Tenant:     tenants.Hides(c),
		})
	}

	for _, ix := range dt.AddedIndexes() {
		keys := make([]string, 0, len(ix.Keys()))
		for _, k := range ix.Keys() {
			key := k.Expression()
			if k.Column() != "" {
				key = dialect.DisplayNameInList(k.Column())
			}

			keys = append(keys, key)
		}

		o.AddedIndexes = append(o.AddedIndexes, DiagramIndexOutput{Name: ix.Name(), Keys: keys})
	}

	for _, fk := range dt.ForeignKeys() {
		c := fk.Constraint()
		o.ForeignKeys = append(o.ForeignKeys, ForeignKeyOutput{
			Key: relationKey(
				t.Name(),
				c.Name(),
				c.Columns(),
				c.ReferencedTable(),
				c.ReferencedColumns(),
			),
			Columns:                c.Columns(),
			ColumnLabels:           displayNames(dialect, c.Columns()),
			Table:                  c.ReferencedTable().Key(),
			ReferencedColumns:      c.ReferencedColumns(),
			ReferencedColumnLabels: displayNames(dialect, c.ReferencedColumns()),
			Referencing:            string(fk.Referencing()),
			Referenced:             string(fk.Referenced()),
			Dropped:                fk.Dropped(),
			State:                  string(domain.RelationConfirmed),
		})

		if d, ok := fk.Detail(); ok {
			o.ForeignKeys[len(o.ForeignKeys)-1].Detail = relationDetailOutput(d, dialect)
		}
	}

	for _, d := range dt.Relations() {
		r := d.Relation()
		o.ForeignKeys = append(o.ForeignKeys, ForeignKeyOutput{
			Key: relationKey(
				r.Table(),
				r.Constraint(),
				r.Columns(),
				r.ReferencedTable(),
				r.ReferencedColumns(),
			),
			Columns:                r.Columns(),
			ColumnLabels:           displayNames(dialect, r.Columns()),
			Table:                  r.ReferencedTable().Key(),
			ReferencedColumns:      r.ReferencedColumns(),
			ReferencedColumnLabels: displayNames(dialect, r.ReferencedColumns()),
			Referencing:            string(d.Referencing()),
			Referenced:             string(d.Referenced()),
			State:                  string(r.State()),
			Detail:                 relationDetailOutput(d.Detail(), dialect),
		})
	}

	return o
}

func relationDetailOutput(d domain.RelationDetail, dialect domain.Dialect) *RelationDetailOutput {
	o := &RelationDetailOutput{Inference: d.Inference(), Since: d.Since().String()}
	if grounds := d.Grounds(); len(grounds) > 0 {
		o.Grounds = grounds
	}

	for _, q := range d.Requests() {
		o.Requests = append(o.Requests, RecordRequestOutput{Action: string(q.Action()), Text: q.Text(dialect)})
	}

	if notes := d.RecordNotes(); len(notes) > 0 {
		o.RecordNotes = notes
	}

	return o
}

// dataChangeOutputs は、data を版の結果の形にする。無ければ nil を返す。
func dataChangeOutputs(data domain.DataChanges, dialect domain.Dialect) []DataChangeOutput {
	var out []DataChangeOutput

	for _, c := range data.All() {
		o := DataChangeOutput{Kind: string(c.Kind())}

		if table, ok := c.Table(); ok {
			o.Table = dialect.DisplayName(table.Namespace(), table.Name())
			o.TableSchema, o.TableName = table.Namespace(), table.Name()
			o.TableLabel = table.Label(dialect)
		}

		if rows, ok := c.Rows(); ok {
			o.Rows = rows
		}

		out = append(out, o)
	}

	return out
}

// objectChanges は、changes のうちテーブルに属さないものを返す。無ければ nil を返す。
func objectChanges(changes []ChangeOutput) []ChangeOutput {
	var out []ChangeOutput

	for _, c := range changes {
		if c.Table == "" {
			out = append(out, c)
		}
	}

	return out
}

func changeOutputs(changes []domain.Change, dialect domain.Dialect) []ChangeOutput {
	out := make([]ChangeOutput, 0, len(changes))
	for _, c := range changes {
		o := ChangeOutput{
			Kind: string(c.Kind()), Name: c.Name(), Label: c.Name(), QualifiedName: c.Name(),
			Before: c.Before(), After: c.After(),
		}
		if table := c.Table(); table != (domain.TableName{}) {
			o.Table = dialect.DisplayName(table.Namespace(), table.Name())
			o.TableSchema, o.TableName = table.Namespace(), table.Name()

			own := c.Name()
			if c.Kind() == domain.ChangeColumnRenamed {
				own = c.Before()
			}

			o.Label = subLabel(table.Label(dialect), dialect, own)
			o.QualifiedName = subLabel(o.Table, dialect, c.Name())
		}

		out = append(out, o)
	}

	return out
}

// subLabel は、テーブルの表示の名前 table に、テーブルに属すものの名前 name を表示の形にして「.」でつなぐ。name が空なら
// table を返す。
func subLabel(table string, dialect domain.Dialect, name string) string {
	if name == "" {
		return table
	}

	return table + "." + dialect.DisplayName(name)
}

// displayNames は、列の並び names を 1 つずつ表示の形（domain.Dialect.DisplayNameInList）にする。
func displayNames(dialect domain.Dialect, names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, dialect.DisplayNameInList(n))
	}

	return out
}

// relativeFile は、file が dir の中にあれば dir からの相対パスを、無ければ file をそのまま返す。
func relativeFile(dir, file string) string {
	rel, err := filepath.Rel(dir, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return file
	}

	return rel
}

// withServer は、マイグレーションを流すサーバーの接続先を use に渡す。
// 設定に接続先があればそれを渡す。無ければ Docker でコンテナを立てて渡し、use の後に消す。
func (u *BuildUsecase) withServer(
	ctx context.Context, setting domain.BuildSetting, use func(domain.DatabaseURL) error,
) error {
	if !setting.UsesDocker() {
		return use(setting.DatabaseURL())
	}

	req := DatabaseRequest{Dialect: setting.Dialect(), Version: setting.DatabaseVersion()}

	return withDatabase(ctx, u.databases.Docker, req, func(db Database) error { return use(db.URL) })
}

// withDatabase は、provider で使い捨ての DB を用意して use に渡し、use の後に必ず消す。
// 後片付けは、ctx が切れていても（SIGINT・SIGTERM の後も）動くよう、切れない ctx に時間の上限を付けて呼ぶ。
func withDatabase(ctx context.Context, provider DatabaseProvider, req DatabaseRequest, use func(Database) error) error {
	db, err := provider.Provide(ctx, req)
	if err != nil {
		return fmt.Errorf("provide database: %w", err)
	}

	// use が panic しても DB を残さないよう、消すのは defer で行う。
	var useErr, releaseErr error

	func() {
		defer func() { releaseErr = release(ctx, db) }()

		useErr = use(db)
	}()

	if releaseErr != nil {
		return errors.Join(useErr, fmt.Errorf("release database: %w", releaseErr))
	}

	return useErr
}

// release は、db を消す。ctx が取り消されていても、releaseTimeout まで待つ。
func release(ctx context.Context, db Database) error {
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()

	return db.Release(releaseCtx)
}
