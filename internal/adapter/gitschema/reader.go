// Package gitschema は、宣言型のスキーマ（完成形の schema.sql など）を、git の履歴から版として読む。
package gitschema

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	// ErrGitNotFound は、git の命令が見つからないことを表す。
	ErrGitNotFound = errors.New("migration: git command not found")
	// ErrUnreadable は、migrations.dir のフォルダが読めないことを表す。
	ErrUnreadable = errors.New("migration: cannot read")
	// ErrNotDirectory は、migrations.dir の値がフォルダでないことを表す。
	ErrNotDirectory = errors.New("migration: not a directory")
	// ErrNotGitRepository は、migrations.dir のフォルダが git のリポジトリの中にないことを表す。
	ErrNotGitRepository = errors.New("migration: not in a git repository")
	// ErrShallowRepository は、リポジトリが浅い clone で、履歴の全部が無いことを表す。
	ErrShallowRepository = errors.New(
		"migration: the git repository is a shallow clone; " +
			"fetch the whole history (fetch-depth: 0 in actions/checkout)",
	)
	// ErrPathOutsideRepository は、スキーマのパスが、git のリポジトリの外を指すことを表す。
	ErrPathOutsideRepository = errors.New("migration: path is outside the git repository")
	// ErrPathNotInHistory は、スキーマのパスを変えたコミットが、HEAD の first-parent の履歴に1つも無いことを表す。
	ErrPathNotInHistory = errors.New("migration: path is not in the first-parent history of HEAD")
	// ErrGit は、git の命令が失敗したことを表す。
	ErrGit = errors.New("migration: git failed")
)

// catFileHeaderFields は、git cat-file --batch の、オブジェクトごとの見出しの行の欄の数（<オブジェクト> <type> <大きさ>）。
const catFileHeaderFields = 3

// checkAttrFields は、git check-attr -z が、パスごとに \0 で区切って出す欄の数（パス・属性・値）。
const checkAttrFields = 3

// revListFields は、git rev-list の --format で、コミットごとに \0 で区切って出す欄の数（短いハッシュ・親・メッセージ）。
const revListFields = 3

// regularFileModes は、読むファイルの git の mode（普通のファイルと、実行できるファイル）。
// シンボリックリンク（120000）とサブモジュール（160000）は読まない。
var regularFileModes = []string{"100644", "100755"}

var _ usecase.MigrationReader = (*Reader)(nil)

// Reader は、git の履歴から宣言型のスキーマの版を読む。
type Reader struct {
	git string
	env []string
}

// NewReader は Reader を作る。git は git の命令の名前かパス。env は git に渡す環境（「名前=値」の列）で、
// リポジトリと pathspec を決める変数は、Read が除いてから渡す。
func NewReader(git string, env []string) *Reader {
	return &Reader{git: git, env: env}
}

type commit struct {
	hash        string
	short       string
	description string
}

// Read は、src.Dir のフォルダのある git のリポジトリで、HEAD の first-parent の履歴のうち、
// src.Paths のどれかを変えたコミット（git rev-list --first-parent HEAD -- <パス>...）を、古い順に版にする。
//   - 版は古い順に 1 から振った数。名前はコミットの短いハッシュ
//   - 説明はコミットのメッセージの 1 行目（題）。GitHub・GitLab・Bitbucket の既定の形のマージコミットで本文があれば、本文の 1 行目
//   - 流す文は、そのコミットの src.Paths の下の *.sql の中身を、ファイルごとに 1 つずつ（psql にファイルを 1 つずつ渡すのと同じ）。
//     src.Paths の順に、同じパスの下は名前の順に並べる。2 つ目のパスにも当たるファイルは 1 回だけ入れる。各ファイルの先頭の BOM は除く
//   - src.Paths は src.Dir からの相対パス。作業ツリーとインデックスは見ないので、コミットしていない変更は入らない
//   - 中身が同じ版（コメントの変更の revert、名前の変更）も残す
//   - git には、リポジトリと pathspec を決める環境変数（フックの中で git が渡す GIT_DIR など）を渡さない。
//     そのため、どこから動かしても src.Dir から見つかるリポジトリを読む
//
// git が無い、フォルダがリポジトリの中にない、浅い clone、パスがリポジトリの外を指す、パスを変えたコミットが無い、
// のどれかなら誤りを返す。パスの誤りは、パスごとに全部 *InvalidPathsError で返す。
// UTF-8 でないファイルがあれば、全部を *domain.InvalidMigrationsError で返す。
func (r *Reader) Read(ctx context.Context, src usecase.MigrationSource) (domain.Migrations, error) {
	if err := checkDir(src.Dir); err != nil {
		return domain.Migrations{}, err
	}

	g, err := r.open(ctx, src.Dir)
	if err != nil {
		return domain.Migrations{}, err
	}

	prefix, gitDir, err := g.checkRepository(ctx)
	if err != nil {
		return domain.Migrations{}, err
	}

	specs, err := g.checkPaths(ctx, prefix, gitDir, src.Paths)
	if err != nil {
		return domain.Migrations{}, err
	}

	commits, err := g.commits(ctx, src.Paths)
	if err != nil {
		return domain.Migrations{}, err
	}

	return g.migrations(ctx, src.Paths, specs, commits)
}

func checkDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return &domain.FieldError{Field: domain.FieldMigrationsDir, Err: fmt.Errorf("%w: %w", ErrUnreadable, err)}
	}

	if !info.IsDir() {
		return &domain.FieldError{Field: domain.FieldMigrationsDir, Err: fmt.Errorf("%s: %w", dir, ErrNotDirectory)}
	}

	return nil
}

// pathspecEnvVars は、git の --local-env-vars に入らないが、どのリポジトリや refs を読むかと、パスの読み方を変える環境変数。
var pathspecEnvVars = []string{
	"GIT_LITERAL_PATHSPECS",
	"GIT_GLOB_PATHSPECS",
	"GIT_NOGLOB_PATHSPECS",
	"GIT_ICASE_PATHSPECS",
	"GIT_CEILING_DIRECTORIES",
	"GIT_REFERENCE_BACKEND",
}

// repo は、1 回の Read で git を動かすフォルダと、git に渡す環境。
type repo struct {
	git string
	dir string
	env []string
}

// open は、dir で git を動かす repo を作る。git に渡す環境からは、git rev-parse --local-env-vars が返す、
// リポジトリに結び付いた変数（GIT_DIR・GIT_WORK_TREE・GIT_INDEX_FILE など）と、pathspecEnvVars を除く。
// 変数の一覧は、動かす git の版に合わせるため、その git に聞く（git submodule が別のリポジトリで git を動かすときと同じ）。
func (r *Reader) open(ctx context.Context, dir string) (*repo, error) {
	// env が nil だと、exec.Cmd はこの道具の環境を渡すので、空の列にする。
	g := &repo{git: r.git, dir: dir, env: append([]string{}, r.env...)}

	out, err := g.run(ctx, nil, "rev-parse", "--local-env-vars")
	if err != nil {
		return nil, err
	}

	drop := append(strings.Fields(string(out)), pathspecEnvVars...)
	env := []string{}

	for _, kv := range r.env {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(drop, name) {
			env = append(env, kv)
		}
	}

	g.env = env

	return g, nil
}

// checkRepository は、フォルダが git のリポジトリの中にあり、浅い clone でないことを確かめ、
// リポジトリの一番上からフォルダへのパス（「app/db/」の形。一番上や、作業ツリーの無いリポジトリでは空）と、
// git のフォルダ（.git など）の絶対パスを返す。
func (g *repo) checkRepository(ctx context.Context) (string, string, error) {
	out, err := g.run(ctx, nil, "rev-parse", "--is-shallow-repository", "--absolute-git-dir", "--show-prefix")
	if errors.Is(err, ErrGit) {
		return "", "", &domain.FieldError{
			Field: domain.FieldMigrationsDir,
			Err:   fmt.Errorf("%s: %w: %w", g.dir, ErrNotGitRepository, err),
		}
	}

	if err != nil {
		return "", "", err
	}

	shallow, rest, _ := strings.Cut(string(out), "\n")
	if shallow == "true" {
		return "", "", fmt.Errorf("%s: %w", g.dir, ErrShallowRepository)
	}

	gitDir, prefix, _ := strings.Cut(rest, "\n")

	return strings.TrimSuffix(prefix, "\n"), gitDir, nil
}

// checkPaths は、どのパスもリポジトリの中を指し、そのパスを変えたコミットが HEAD の first-parent の履歴にあることを確かめる。
// 1 つのパスの綴りの誤りで、そのパスのファイルが黙って抜けないよう、パスごとに確かめ、誤りを全部返す。
// コミットが 1 つも無ければ、どのパスも誤り。prefix は、リポジトリの一番上からフォルダへのパス。gitDir は git のフォルダ。
// 誤りが無ければ、各パスを、リポジトリの一番上からのパス（repoPath）の、git が当てる綴りにして返す。
func (g *repo) checkPaths(ctx context.Context, prefix, gitDir string, paths []string) ([]string, error) {
	hasHead, err := g.hasHead(ctx)
	if err != nil {
		return nil, err
	}

	var errs []*domain.FieldError

	specs := make([]string, len(paths))

	for i, p := range paths {
		spec, ok := repoPath(prefix, p)
		if !ok {
			errs = append(errs, &domain.FieldError{
				Field: domain.FieldMigrationsPath(i),
				Err:   fmt.Errorf("%s: %w", p, ErrPathOutsideRepository),
			})

			continue
		}

		specs[i] = spec
		found := false

		if hasHead {
			out, runErr := g.run(ctx, nil, "rev-list", "--first-parent", "--max-count=1", "HEAD", "--", p)
			if runErr != nil {
				return nil, runErr
			}

			found = len(bytes.TrimSpace(out)) > 0
		}

		if !found {
			errs = append(errs, &domain.FieldError{
				Field: domain.FieldMigrationsPath(i),
				Err:   fmt.Errorf("%s: %w", p, ErrPathNotInHistory),
			})
		}
	}

	if len(errs) > 0 {
		return nil, &InvalidPathsError{Errors: errs}
	}

	return g.matchedPaths(ctx, gitDir, specs)
}

// matchedPaths は、リポジトリの一番上からのパス specs を、git が pathspec として当てる綴りにして返す。
// macOS で core.precomposeUnicode が真なら、git は引数のパスを NFC に直してから当てる。
// ls-tree が出すパスとバイトで比べられるよう、直すのは git に任せる。git check-attr は、引数を同じく直し、
// 直したパスを、属性（ここでは誰も使わない erv）と一緒にそのまま出す。
// check-attr は作業ツリーが要り、フォルダが .git の中にあるときや、core.worktree が無いフォルダを指すときに落ちる。
// そのため、git のフォルダ gitDir を作業ツリーとして渡す。パスは「..」で始まらないので、作業ツリーの外に出ない。
func (g *repo) matchedPaths(ctx context.Context, gitDir string, specs []string) ([]string, error) {
	args := append([]string{"--git-dir=" + gitDir, "--work-tree=" + gitDir, "check-attr", "-z", "erv", "--"}, specs...)

	out, err := g.run(ctx, nil, args...)
	if err != nil {
		return nil, err
	}

	// 出力は、パスごとに「<パス>\0<属性>\0<値>\0」。
	parts := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(parts) != len(specs)*checkAttrFields {
		return nil, fmt.Errorf("%w: unexpected check-attr output %q", ErrGit, out)
	}

	matched := make([]string, len(specs))
	for i := range matched {
		matched[i] = parts[i*checkAttrFields]
	}

	return matched, nil
}

// repoPath は、フォルダからのパス p を、リポジトリの一番上からのパスにする（一番上は「.」）。
// p がリポジトリの外を指せば偽を返す。prefix は、リポジトリの一番上からフォルダへのパス。
func repoPath(prefix, p string) (string, bool) {
	q := path.Clean(prefix + p)

	return q, q != ".." && !strings.HasPrefix(q, "../")
}

// hasHead は、HEAD がコミットを指すかを返す。コミットの無いリポジトリでは偽。
func (g *repo) hasHead(ctx context.Context) (bool, error) {
	_, err := g.run(ctx, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}

	return err == nil, err
}

// commits は、HEAD の first-parent の履歴のうち、paths のどれかを変えたコミットを古い順に返す。
func (g *repo) commits(ctx context.Context, paths []string) ([]commit, error) {
	// --format は、コミットごとに「commit <ハッシュ>」の行に続けて、「<短いハッシュ>\0<親のハッシュ>\0<メッセージ>\0」と改行を出す。
	// 短いハッシュは、利用者の core.abbrev やリポジトリの大きさに依らないよう 7 桁にする（重なるときだけ git が伸ばす）。
	// メッセージは、command の i18n.logOutputEncoding で、コミットの encoding から UTF-8 に変えたもの。
	args := append(
		[]string{"rev-list", "--first-parent", "--reverse", "--abbrev=7", "--format=%h%x00%P%x00%B%x00", "HEAD", "--"},
		paths...)

	out, err := g.run(ctx, nil, args...)
	if err != nil {
		return nil, err
	}

	parts := strings.Split(string(out), "\x00")
	if len(parts)%revListFields != 1 {
		return nil, fmt.Errorf("%w: unexpected rev-list output", ErrGit)
	}

	commits := make([]commit, 0, len(parts)/revListFields)

	for i := 0; i+revListFields <= len(parts); i += revListFields {
		line, short, _ := strings.Cut(strings.TrimPrefix(parts[i], "\n"), "\n")

		hash, ok := strings.CutPrefix(line, "commit ")
		if !ok {
			return nil, fmt.Errorf("%w: unexpected rev-list output %q", ErrGit, line)
		}

		commits = append(commits, commit{
			hash:        hash,
			short:       short,
			description: description(len(strings.Fields(parts[i+1])), parts[i+2]),
		})
	}

	return commits, nil
}

type schemaFile struct {
	path string
	blob string
}

// migrations は、コミットごとにスキーマのファイルを読み、版にする。specs は、paths をリポジトリの一番上からのパスにしたもの。
func (g *repo) migrations(
	ctx context.Context, paths, specs []string, commits []commit,
) (domain.Migrations, error) {
	files := make([][]schemaFile, len(commits))

	var blobs []string

	for i, c := range commits {
		fs, err := g.schemaFiles(ctx, c.hash, paths, specs)
		if err != nil {
			return domain.Migrations{}, err
		}

		files[i] = fs

		for _, f := range fs {
			blobs = append(blobs, f.blob)
		}
	}

	contents, err := g.blobs(ctx, blobs)
	if err != nil {
		return domain.Migrations{}, err
	}

	ms := make([]domain.Migration, 0, len(commits))

	var errs []*domain.MigrationFileError

	for i, c := range commits {
		m, fileErrs := newMigration(i+1, c, files[i], contents)
		errs = append(errs, fileErrs...)
		ms = append(ms, m)
	}

	if len(errs) > 0 {
		return domain.Migrations{}, &domain.InvalidMigrationsError{Errors: errs}
	}

	migrations, err := domain.NewMigrations(ms)
	if err != nil {
		return domain.Migrations{}, fmt.Errorf("new migrations: %w", err)
	}

	return migrations, nil
}

// schemaFiles は、コミット hash の paths の下の *.sql を、paths の順に、同じパスの下は名前の順に返す。
// ls-tree は全部のパスを渡して 1 回だけ動かし、出た項目を、specs（paths をリポジトリの一番上からのパスにしたもの）の
// 最初に当たるものに振り分ける。ls-tree は、2 つのパスに当たるファイルも 1 回だけ出す。
func (g *repo) schemaFiles(ctx context.Context, hash string, paths, specs []string) ([]schemaFile, error) {
	out, err := g.run(ctx, nil, append([]string{"ls-tree", "-r", "-z", "--full-name", hash, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}

	groups := make([][]schemaFile, len(specs))

	// ls-tree は、パスのバイトの順に並べて出す。
	for entry := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		// 1 つの項目は「<mode> <type> <オブジェクト>\t<パス>」。
		meta, name, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)

		if !ok || len(fields) != 3 || !slices.Contains(regularFileModes, fields[0]) ||
			!strings.HasSuffix(name, ".sql") {
			continue
		}

		i := slices.IndexFunc(specs, func(spec string) bool {
			return spec == "." || name == spec || strings.HasPrefix(name, spec+"/")
		})
		if i < 0 {
			// git と、repoPath のパスの読み方がずれている。ファイルを黙って落とさない。
			return nil, fmt.Errorf("%w: ls-tree output %q matches none of %q", ErrGit, name, specs)
		}

		groups[i] = append(groups[i], schemaFile{path: name, blob: fields[2]})
	}

	return slices.Concat(groups...), nil
}

// newMigration は、n 番目の版を作る。UTF-8 でないファイルは、ファイルごとの誤りにする。
func newMigration(
	n int,
	c commit,
	files []schemaFile,
	contents map[string]blob,
) (domain.Migration, []*domain.MigrationFileError) {
	var (
		statements []string
		names      []string
		errs       []*domain.MigrationFileError
	)

	for _, f := range files {
		content := contents[f.blob]
		names = append(names, f.path)

		if !content.utf8 {
			errs = append(errs, &domain.MigrationFileError{
				Files: []string{c.short + ":" + f.path},
				Err:   domain.ErrMigrationSQLNotUTF8,
			})

			continue
		}

		statements = append(statements, content.sql)
	}

	file := c.short
	if len(names) > 0 {
		file += ":" + strings.Join(names, ", ")
	}

	m, err := domain.NewMigration(domain.MigrationParams{
		File:        file,
		Version:     strconv.Itoa(n),
		Name:        c.short,
		Description: c.description,
		Statements:  statements,
	})
	if fe, ok := errors.AsType[*domain.MigrationFileError](err); ok {
		errs = append(errs, fe)
	}

	return m, errs
}

// gitLabMergeSubject は、GitLab の既定のマージの題（Merge branch '<元>' into '<先>'）。
// git merge の既定の題（Merge branch 'x' into y）は、先に引用符が無いので当たらない。
var gitLabMergeSubject = regexp.MustCompile(`^Merge branch '.+' into '.+'$`)

// bitbucketMergeSubject は、Bitbucket Cloud の既定のマージの題（Merged in <元> (pull request #<番号>)）。
var bitbucketMergeSubject = regexp.MustCompile(`^Merged in \S+ \(pull request #\d+\)$`)

// description は、親の数が parents のコミットのメッセージ message から、版の説明を取る。
// メッセージの 1 行目（題）。ただし、マージコミット（親が 2 つ以上）で本文があり、題がホスティングの既定の形なら、
// 本文の 1 行目にする。既定の形では、本文の 1 行目が PR（マージリクエスト）の題になる。
//   - GitHub：題が「Merge pull request 」で始まる
//   - GitLab：題が「Merge branch '<元>' into '<先>'」で、本文の 2 つ目以降の段落が「See merge request 」で始まる
//   - Bitbucket：題が「Merged in <元> (pull request #<番号>)」
//
// ほかのマージの本文は、Co-Authored-By・Signed-off-by・git merge --log の一覧・衝突のファイルなどで、説明にならない。
// UTF-8 でないバイト（git がコミットの encoding から変えられなかったもの）は U+FFFD にする。
func description(parents int, message string) string {
	var paragraphs [][]string

	blank := true

	for line := range strings.Lines(message) {
		line = strings.TrimSpace(line)

		switch {
		case line == "":
			blank = true
		case blank:
			paragraphs = append(paragraphs, []string{line})
			blank = false
		default:
			paragraphs[len(paragraphs)-1] = append(paragraphs[len(paragraphs)-1], line)
		}
	}

	var desc string

	switch {
	case len(paragraphs) == 0:
	case parents > 1 && hostedMerge(paragraphs):
		desc = paragraphs[1][0]
	default:
		desc = paragraphs[0][0]
	}

	return strings.ToValidUTF8(desc, "�")
}

// hostedMerge は、段落に分けたメッセージ paragraphs（1 つ以上）が、本文のある、ホスティングの既定の形のマージのメッセージかを返す。
func hostedMerge(paragraphs [][]string) bool {
	subject, body := paragraphs[0][0], paragraphs[1:]
	if len(body) == 0 {
		return false
	}

	switch {
	case strings.HasPrefix(subject, "Merge pull request "), bitbucketMergeSubject.MatchString(subject):
		return true
	case gitLabMergeSubject.MatchString(subject):
		// GitLab は、本文の 1 行目（マージリクエストの題）の後の段落に、See merge request を置く。
		// その後に、Merged-by・Approved-by などの段落が続くこともある。
		return slices.ContainsFunc(body[1:], func(p []string) bool {
			return strings.HasPrefix(p[0], "See merge request ")
		})

	default:
		return false
	}
}

type blob struct {
	utf8 bool
	// sql は、UTF-8 の中身から先頭の BOM を除いたもの（goose・Liquibase の読み手と同じ）。UTF-8 でなければ空。
	sql string
}

// blobs は、ファイルの中身 ids を git cat-file --batch で読む。同じ id は 1 回だけ読み、版をまたいで同じ文字列を使う。
// 出力は 1 つずつ読み、全部を 1 つのバッファに持たない。
func (g *repo) blobs(ctx context.Context, ids []string) (map[string]blob, error) {
	blobs := make(map[string]blob, len(ids))

	var unique []string

	for _, id := range ids {
		if _, ok := blobs[id]; !ok {
			blobs[id] = blob{}
			unique = append(unique, id)
		}
	}

	if len(unique) == 0 {
		return blobs, nil
	}

	args := []string{"cat-file", "--batch"}

	var stderr bytes.Buffer

	cmd := g.command(ctx, args...)
	cmd.Stdin = strings.NewReader(strings.Join(unique, "\n") + "\n")
	cmd.Stderr = &stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("git cat-file: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, gitErr(args, err, &stderr)
	}

	readErr := readBlobs(bufio.NewReader(stdout), unique, blobs)
	if readErr != nil {
		// git が書き終えて終われるよう、残りを読み捨てる。
		_, drainErr := io.Copy(io.Discard, stdout)
		readErr = errors.Join(readErr, drainErr)
	}

	if err := cmd.Wait(); err != nil {
		return nil, gitErr(args, err, &stderr)
	}

	if readErr != nil {
		return nil, readErr
	}

	return blobs, nil
}

// readBlobs は、git cat-file --batch の出力 br から、ids の順に中身を読み、blobs に入れる。
func readBlobs(br *bufio.Reader, ids []string, blobs map[string]blob) error {
	for _, id := range ids {
		// 1 つのオブジェクトは「<オブジェクト> <type> <大きさ>\n<中身>\n」。
		header, err := br.ReadString('\n')
		if err != nil {
			return fmt.Errorf("%w: read cat-file output: %w", ErrGit, err)
		}

		fields := strings.Fields(header)
		if len(fields) != catFileHeaderFields {
			return fmt.Errorf("%w: unexpected cat-file output %q", ErrGit, header)
		}

		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			return fmt.Errorf("%w: unexpected cat-file output %q: %w", ErrGit, header, err)
		}

		var content strings.Builder

		content.Grow(int(size))

		if _, err := io.CopyN(&content, br, size); err != nil {
			return fmt.Errorf("%w: read cat-file output: %w", ErrGit, err)
		}

		if _, err := br.Discard(1); err != nil {
			return fmt.Errorf("%w: read cat-file output: %w", ErrGit, err)
		}

		if sql := content.String(); utf8.ValidString(sql) {
			blobs[id] = blob{utf8: true, sql: strings.TrimPrefix(sql, "\uFEFF")}
		}
	}

	return nil
}

// command は、フォルダで git を動かす命令を作る。パスは書いたとおりの綴りで読み（--literal-pathspecs）、
// * や : で始まるパスを、git のパターンや指定として読まない。コミットのメッセージは、利用者の設定に依らず UTF-8 で出させる。
func (g *repo) command(ctx context.Context, args ...string) *exec.Cmd {
	//nolint:gosec // G204: 動かすのは main.go で決めた git だけで、パスは「--」の後に渡すので、命令の選択肢にならない
	cmd := exec.CommandContext(ctx, g.git, append([]string{
		"-C", g.dir, "--literal-pathspecs", "-c", "i18n.logOutputEncoding=UTF-8",
	}, args...)...)
	cmd.Env = g.env

	return cmd
}

// run は、失敗したら、git の誤りの出力を付けた ErrGit を返す。git が無ければ ErrGitNotFound を返す。
func (g *repo) run(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	var stderr bytes.Buffer

	cmd := g.command(ctx, args...)
	cmd.Stdin = stdin
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, gitErr(args, err, &stderr)
	}

	return out, nil
}

// gitErr は、git の命令 args の誤り err を包む。0 でない終了コードなら、git の誤りの出力 stderr を付けた ErrGit にし、
// git が無ければ ErrGitNotFound にする。
func gitErr(args []string, err error, stderr *bytes.Buffer) error {
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrGitNotFound, err)
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return &gitError{args: args, exitErr: exitErr, stderr: strings.TrimSpace(stderr.String())}
	}

	return fmt.Errorf("git %s: %w", args[0], err)
}

// InvalidPathsError は、スキーマのパス（migrations.paths）の誤りを全部持つ。
type InvalidPathsError struct {
	Errors []*domain.FieldError
}

// Error は誤りを1行に1つずつ並べて返す。
func (e *InvalidPathsError) Error() string {
	return strings.Join(e.DiagnosticLines(), "\n")
}

// DiagnosticLines は誤りを1つずつ文字列にして返す。
func (e *InvalidPathsError) DiagnosticLines() []string {
	lines := make([]string, 0, len(e.Errors))
	for _, fe := range e.Errors {
		lines = append(lines, fe.Error())
	}

	return lines
}

// Unwrap は誤りを返す。errors.Is で ErrXxx を判定できる。
func (e *InvalidPathsError) Unwrap() []error {
	errs := make([]error, 0, len(e.Errors))
	for _, fe := range e.Errors {
		errs = append(errs, fe)
	}

	return errs
}

// gitError は、git の命令が 0 でない終了コードで終わったことを表す。
type gitError struct {
	args    []string
	exitErr *exec.ExitError
	stderr  string
}

// Error は、命令と、git の誤りの出力を返す。
func (e *gitError) Error() string {
	msg := fmt.Sprintf("%s: git %s: %s", ErrGit.Error(), e.args[0], e.exitErr.Error())
	if e.stderr != "" {
		msg += ": " + e.stderr
	}

	return msg
}

// Unwrap は、ErrGit と、終了コードを持つ *exec.ExitError を返す。
func (e *gitError) Unwrap() []error {
	return []error{ErrGit, e.exitErr}
}
