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

// revListFields は、git rev-list の --format で、コミットごとに \0 で区切って出す欄の数（短いハッシュ・親・メッセージ）。
const revListFields = 3

// regularFileModes は、読むファイルの git の mode（普通のファイルと、実行できるファイル）。
// シンボリックリンク（120000）とサブモジュール（160000）は読まない。
var regularFileModes = []string{"100644", "100755"}

var _ usecase.MigrationReader = (*Reader)(nil)

// Reader は、git の履歴から宣言型のスキーマの版を読む。
type Reader struct {
	git string
}

// NewReader は Reader を作る。git は git の命令の名前かパス。
func NewReader(git string) *Reader {
	return &Reader{git: git}
}

type commit struct {
	hash        string
	short       string
	description string
}

// Read は、src.Dir のフォルダのある git のリポジトリで、HEAD の first-parent の履歴のうち、
// src.Paths のどれかを変えたコミット（git rev-list --first-parent HEAD -- <パス>...）を、古い順に版にする。
//   - 版は古い順に 1 から振った数。名前はコミットの短いハッシュ
//   - 説明はコミットのメッセージの 1 行目（題）。題が「Merge pull request 」で始まるマージコミットで本文があれば、本文の 1 行目
//   - 流す文は、そのコミットの src.Paths の下の *.sql を全部つないだもの 1 つ。src.Paths の順に、同じパスの下は名前の順に
//     つなぐ。2 つ目のパスにも当たるファイルは 1 回だけ入れる。ファイルの間には改行を入れる
//   - src.Paths は src.Dir からの相対パス。作業ツリーとインデックスは見ないので、コミットしていない変更は入らない
//   - 中身が同じ版（コメントの変更の revert、名前の変更）も残す
//   - git には、リポジトリと pathspec を決める環境変数（フックの中で git が渡す GIT_DIR など）を渡さない。
//     そのため、どこから動かしても src.Dir から見つかるリポジトリを読む
//
// git が無い、フォルダがリポジトリの中にない、浅い clone、パスを変えたコミットが無い、のどれかなら誤りを返す。
// UTF-8 でないファイルがあれば、全部を *domain.InvalidMigrationsError で返す。
func (r *Reader) Read(ctx context.Context, src usecase.MigrationSource) (domain.Migrations, error) {
	if err := checkDir(src.Dir); err != nil {
		return domain.Migrations{}, err
	}

	g, err := r.open(ctx, src.Dir)
	if err != nil {
		return domain.Migrations{}, err
	}

	prefix, err := g.checkRepository(ctx)
	if err != nil {
		return domain.Migrations{}, err
	}

	if err = g.checkPaths(ctx, prefix, src.Paths); err != nil {
		return domain.Migrations{}, err
	}

	commits, err := g.commits(ctx, src.Paths)
	if err != nil {
		return domain.Migrations{}, err
	}

	return g.migrations(ctx, src.Paths, commits)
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

// pathspecEnvVars は、git の --local-env-vars に入らないが、どのリポジトリを読むかと、パスの読み方を変える環境変数。
var pathspecEnvVars = []string{
	"GIT_LITERAL_PATHSPECS",
	"GIT_GLOB_PATHSPECS",
	"GIT_NOGLOB_PATHSPECS",
	"GIT_ICASE_PATHSPECS",
	"GIT_CEILING_DIRECTORIES",
}

// repo は、1 回の Read で git を動かすフォルダと、git に渡す環境。
type repo struct {
	git string
	dir string
	// env は git に渡す環境。nil なら、この道具の環境をそのまま渡す。
	env []string
}

// open は、dir で git を動かす repo を作る。git に渡す環境からは、git rev-parse --local-env-vars が返す、
// リポジトリに結び付いた変数（GIT_DIR・GIT_WORK_TREE・GIT_INDEX_FILE など）と、pathspecEnvVars を除く。
// 変数の一覧は、動かす git の版に合わせるため、その git に聞く（git submodule が別のリポジトリで git を動かすときと同じ）。
func (r *Reader) open(ctx context.Context, dir string) (*repo, error) {
	g := &repo{git: r.git, dir: dir}

	out, err := g.run(ctx, nil, "rev-parse", "--local-env-vars")
	if err != nil {
		return nil, err
	}

	drop := append(strings.Fields(string(out)), pathspecEnvVars...)
	env := []string{}

	for _, kv := range g.command(ctx).Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(drop, name) {
			env = append(env, kv)
		}
	}

	g.env = env

	return g, nil
}

// checkRepository は、フォルダが git のリポジトリの中にあり、浅い clone でないことを確かめ、
// リポジトリの一番上からフォルダへのパス（「app/db/」の形。一番上や、作業ツリーの無いリポジトリでは空）を返す。
func (g *repo) checkRepository(ctx context.Context) (string, error) {
	out, err := g.run(ctx, nil, "rev-parse", "--is-shallow-repository", "--show-prefix")
	if errors.Is(err, ErrGit) {
		return "", &domain.FieldError{
			Field: domain.FieldMigrationsDir,
			Err:   fmt.Errorf("%s: %w: %w", g.dir, ErrNotGitRepository, err),
		}
	}

	if err != nil {
		return "", err
	}

	shallow, prefix, _ := strings.Cut(string(out), "\n")
	if shallow == "true" {
		return "", fmt.Errorf("%s: %w", g.dir, ErrShallowRepository)
	}

	return strings.TrimSuffix(prefix, "\n"), nil
}

// checkPaths は、どのパスもリポジトリの中を指し、そのパスを変えたコミットが HEAD の first-parent の履歴にあることを確かめる。
// 1 つのパスの綴りの誤りで、そのパスのファイルが黙って抜けないよう、パスごとに確かめ、誤りを全部返す。
// コミットが 1 つも無ければ、どのパスも誤り。prefix は、リポジトリの一番上からフォルダへのパス。
func (g *repo) checkPaths(ctx context.Context, prefix string, paths []string) error {
	hasHead, err := g.hasHead(ctx)
	if err != nil {
		return err
	}

	var errs []error

	for i, p := range paths {
		if _, ok := repoPath(prefix, p); !ok {
			errs = append(errs, &domain.FieldError{
				Field: domain.FieldMigrationsPath(i),
				Err:   fmt.Errorf("%s: %w", p, ErrPathOutsideRepository),
			})

			continue
		}

		found := false

		if hasHead {
			out, err := g.run(ctx, nil, "rev-list", "--first-parent", "--max-count=1", "HEAD", "--", p)
			if err != nil {
				return err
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

	return errors.Join(errs...)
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

// migrations は、コミットごとにスキーマのファイルを読み、版にする。
func (g *repo) migrations(ctx context.Context, paths []string, commits []commit) (domain.Migrations, error) {
	files := make([][]schemaFile, len(commits))

	var blobs []string

	for i, c := range commits {
		fs, err := g.schemaFiles(ctx, c.hash, paths)
		if err != nil {
			return domain.Migrations{}, err
		}

		files[i] = fs

		for _, f := range fs {
			blobs = append(blobs, f.blob)
		}
	}

	objects, err := g.objects(ctx, blobs)
	if err != nil {
		return domain.Migrations{}, err
	}

	ms := make([]domain.Migration, 0, len(commits))

	var errs []*domain.MigrationFileError

	for i, c := range commits {
		m, fileErrs := newMigration(i+1, c, files[i], objects)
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
func (g *repo) schemaFiles(ctx context.Context, hash string, paths []string) ([]schemaFile, error) {
	var files []schemaFile

	seen := map[string]bool{}

	for _, p := range paths {
		out, err := g.run(ctx, nil, "ls-tree", "-r", "-z", "--full-name", hash, "--", p)
		if err != nil {
			return nil, err
		}

		// ls-tree は、パスのバイトの順に並べて出す。
		for entry := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
			// 1 つの項目は「<mode> <type> <オブジェクト>\t<パス>」。
			meta, name, ok := strings.Cut(entry, "\t")
			fields := strings.Fields(meta)

			if !ok || len(fields) != 3 || !slices.Contains(regularFileModes, fields[0]) ||
				!strings.HasSuffix(name, ".sql") || seen[name] {
				continue
			}

			seen[name] = true
			files = append(files, schemaFile{path: name, blob: fields[2]})
		}
	}

	return files, nil
}

// newMigration は、n 番目の版を作る。UTF-8 でないファイルは、ファイルごとの誤りにする。
func newMigration(
	n int,
	c commit,
	files []schemaFile,
	objects map[string][]byte,
) (domain.Migration, []*domain.MigrationFileError) {
	var (
		sql   strings.Builder
		names []string
		errs  []*domain.MigrationFileError
	)

	for _, f := range files {
		content := objects[f.blob]
		names = append(names, f.path)

		if !utf8.Valid(content) {
			errs = append(errs, &domain.MigrationFileError{
				Files: []string{c.short + ":" + f.path},
				Err:   domain.ErrMigrationSQLNotUTF8,
			})

			continue
		}

		// 前のファイルの最後の行が「--」のコメントでも、次のファイルの 1 行目を消さないよう、改行で区切る。
		if sql.Len() > 0 && !strings.HasSuffix(sql.String(), "\n") {
			sql.WriteString("\n")
		}

		sql.Write(content)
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
		Statements:  []string{sql.String()},
	})
	if fe, ok := errors.AsType[*domain.MigrationFileError](err); ok {
		errs = append(errs, fe)
	}

	return m, errs
}

// description は、親の数が parents のコミットのメッセージ message から、版の説明を取る。
// メッセージの 1 行目（題）。ただし、マージコミット（親が 2 つ以上）で、題が「Merge pull request 」で始まり、本文があれば、
// 本文の 1 行目にする（GitHub の PR のマージでは、本文の 1 行目が PR の題になる）。ほかのマージの本文は、
// Co-Authored-By・Signed-off-by・git merge --log の一覧・衝突のファイルなどで、説明にならない。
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
	case parents > 1 && len(paragraphs) > 1 && strings.HasPrefix(paragraphs[0][0], "Merge pull request "):
		desc = paragraphs[1][0]
	default:
		desc = paragraphs[0][0]
	}

	return strings.ToValidUTF8(desc, "�")
}

// objects は、git のオブジェクト（ファイルの中身）を、git cat-file --batch でまとめて読む。
func (g *repo) objects(ctx context.Context, ids []string) (map[string][]byte, error) {
	objects := make(map[string][]byte, len(ids))
	if len(ids) == 0 {
		return objects, nil
	}

	out, err := g.run(ctx, strings.NewReader(strings.Join(ids, "\n")+"\n"), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}

	br := bufio.NewReader(bytes.NewReader(out))

	for _, id := range ids {
		// 1 つのオブジェクトは「<オブジェクト> <type> <大きさ>\n<中身>\n」。
		header, err := br.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("%w: read cat-file output: %w", ErrGit, err)
		}

		fields := strings.Fields(header)
		if len(fields) != catFileHeaderFields {
			return nil, fmt.Errorf("%w: unexpected cat-file output %q", ErrGit, header)
		}

		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("%w: unexpected cat-file output %q: %w", ErrGit, header, err)
		}

		content := make([]byte, size+1)
		if _, err := io.ReadFull(br, content); err != nil {
			return nil, fmt.Errorf("%w: read cat-file output: %w", ErrGit, err)
		}

		objects[id] = content[:size]
	}

	return objects, nil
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

// run は git を動かし、標準出力を返す。
// 失敗したら、git の誤りの出力を付けた ErrGit を返す。git が無ければ ErrGitNotFound を返す。
func (g *repo) run(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	var stderr bytes.Buffer

	cmd := g.command(ctx, args...)
	cmd.Stdin = stdin
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%w: %w", ErrGitNotFound, err)
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil, &gitError{args: args, exitErr: exitErr, stderr: strings.TrimSpace(stderr.String())}
	}

	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}

	return out, nil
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
