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
	// ErrPathNotInHistory は、スキーマのパスを変えたコミットが、HEAD の first-parent の履歴に1つも無いことを表す。
	ErrPathNotInHistory = errors.New("migration: path is not in the first-parent history of HEAD")
	// ErrGit は、git の命令が失敗したことを表す。
	ErrGit = errors.New("migration: git failed")
)

// catFileHeaderFields は、git cat-file --batch の、オブジェクトごとの見出しの行の欄の数（<オブジェクト> <type> <大きさ>）。
const catFileHeaderFields = 3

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

// commit は、版にするコミット。
type commit struct {
	hash  string
	short string
}

// Read は、src.Dir のフォルダのある git のリポジトリで、HEAD の first-parent の履歴のうち、
// src.Paths のどれかを変えたコミット（git rev-list --first-parent HEAD -- <パス>...）を、古い順に版にする。
//   - 版は古い順に 1 から振った数。名前はコミットの短いハッシュ
//   - 説明はコミットのメッセージの 1 行目。マージコミットで本文があれば、本文の 1 行目
//   - 流す文は、そのコミットの src.Paths の下の *.sql を全部つないだもの 1 つ。src.Paths の順に、同じパスの下は名前の順に
//     つなぐ。2 つ目のパスにも当たるファイルは 1 回だけ入れる。ファイルの間には改行を入れる
//   - src.Paths は src.Dir からの相対パス。作業ツリーとインデックスは見ないので、コミットしていない変更は入らない
//   - 中身が同じ版（コメントの変更の revert、名前の変更）も残す
//
// git が無い、フォルダがリポジトリの中にない、浅い clone、パスを変えたコミットが無い、のどれかなら誤りを返す。
// UTF-8 でないファイルがあれば、全部を *domain.InvalidMigrationsError で返す。
func (r *Reader) Read(ctx context.Context, src usecase.MigrationSource) (domain.Migrations, error) {
	if err := checkDir(src.Dir); err != nil {
		return domain.Migrations{}, err
	}

	if err := r.checkRepository(ctx, src.Dir); err != nil {
		return domain.Migrations{}, err
	}

	if err := r.checkPaths(ctx, src.Dir, src.Paths); err != nil {
		return domain.Migrations{}, err
	}

	commits, err := r.commits(ctx, src.Dir, src.Paths)
	if err != nil {
		return domain.Migrations{}, err
	}

	return r.migrations(ctx, src.Dir, src.Paths, commits)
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

// checkRepository は、dir が git のリポジトリの中にあり、浅い clone でないことを確かめる。
func (r *Reader) checkRepository(ctx context.Context, dir string) error {
	out, err := r.run(ctx, dir, nil, "rev-parse", "--is-shallow-repository")
	if errors.Is(err, ErrGit) {
		return &domain.FieldError{
			Field: domain.FieldMigrationsDir,
			Err:   fmt.Errorf("%s: %w: %w", dir, ErrNotGitRepository, err),
		}
	}

	if err != nil {
		return err
	}

	if strings.TrimSpace(string(out)) == "true" {
		return fmt.Errorf("%s: %w", dir, ErrShallowRepository)
	}

	return nil
}

// checkPaths は、どのパスにも、そのパスを変えたコミットが HEAD の first-parent の履歴にあることを確かめる。
// 1 つのパスの綴りの誤りで、そのパスのファイルが黙って抜けないよう、パスごとに確かめる。コミットが 1 つも無ければ、どのパスも誤り。
func (r *Reader) checkPaths(ctx context.Context, dir string, paths []string) error {
	hasHead, err := r.hasHead(ctx, dir)
	if err != nil {
		return err
	}

	var errs []error

	for i, p := range paths {
		found := false

		if hasHead {
			out, err := r.run(ctx, dir, nil, "rev-list", "--first-parent", "--max-count=1", "HEAD", "--", p)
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

// hasHead は、HEAD がコミットを指すかを返す。コミットの無いリポジトリでは偽。
func (r *Reader) hasHead(ctx context.Context, dir string) (bool, error) {
	_, err := r.run(ctx, dir, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}

	return err == nil, err
}

// commits は、HEAD の first-parent の履歴のうち、paths のどれかを変えたコミットを古い順に返す。
func (r *Reader) commits(ctx context.Context, dir string, paths []string) ([]commit, error) {
	// --format は、コミットごとに「commit <ハッシュ>」の行と、短いハッシュの行を出す。
	// 短いハッシュは、利用者の core.abbrev やリポジトリの大きさに依らないよう 7 桁にする（重なるときだけ git が伸ばす）。
	args := append(
		[]string{"rev-list", "--first-parent", "--reverse", "--abbrev=7", "--format=%h", "HEAD", "--"},
		paths...)

	out, err := r.run(ctx, dir, nil, args...)
	if err != nil {
		return nil, err
	}

	var (
		commits []commit
		hash    string
	)

	for line := range strings.Lines(string(out)) {
		line = strings.TrimSuffix(line, "\n")
		if h, ok := strings.CutPrefix(line, "commit "); ok {
			hash = h

			continue
		}

		commits = append(commits, commit{hash: hash, short: line})
	}

	return commits, nil
}

// schemaFile は、版に入れる 1 つのファイル。
type schemaFile struct {
	path string
	blob string
}

// migrations は、コミットごとにスキーマのファイルを読み、版にする。
func (r *Reader) migrations(
	ctx context.Context, dir string, paths []string, commits []commit,
) (domain.Migrations, error) {
	files := make([][]schemaFile, len(commits))
	hashes := make([]string, 0, len(commits))

	var blobs []string

	for i, c := range commits {
		fs, err := r.schemaFiles(ctx, dir, c.hash, paths)
		if err != nil {
			return domain.Migrations{}, err
		}

		files[i] = fs

		hashes = append(hashes, c.hash)

		for _, f := range fs {
			blobs = append(blobs, f.blob)
		}
	}

	objects, err := r.objects(ctx, dir, append(hashes, blobs...))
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
func (r *Reader) schemaFiles(ctx context.Context, dir, hash string, paths []string) ([]schemaFile, error) {
	var files []schemaFile

	seen := map[string]bool{}

	for _, p := range paths {
		out, err := r.run(ctx, dir, nil, "ls-tree", "-r", "-z", "--full-name", hash, "--", p)
		if err != nil {
			return nil, err
		}

		// ls-tree は、パスのバイトの順に並べて出す。
		for entry := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
			// 1 つの項目は「<mode> <type> <オブジェクト>\t<パス>」。
			meta, path, ok := strings.Cut(entry, "\t")
			fields := strings.Fields(meta)

			if !ok || len(fields) != 3 || !slices.Contains(regularFileModes, fields[0]) ||
				!strings.HasSuffix(path, ".sql") || seen[path] {
				continue
			}

			seen[path] = true
			files = append(files, schemaFile{path: path, blob: fields[2]})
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
		Description: description(objects[c.hash]),
		Statements:  []string{sql.String()},
	})
	if fe, ok := errors.AsType[*domain.MigrationFileError](err); ok {
		errs = append(errs, fe)
	}

	return m, errs
}

// description は、コミットの中身 raw（git cat-file の形）から、版の説明を取る。
// メッセージの 1 行目。マージコミット（親が 2 つ以上）で本文があれば、本文の 1 行目
// （GitHub の「Merge pull request #n from ...」では、本文の 1 行目が PR の題になる）。
func description(raw []byte) string {
	header, message, _ := strings.Cut(string(raw), "\n\n")

	parents := 0

	for line := range strings.Lines(header) {
		if strings.HasPrefix(line, "parent ") {
			parents++
		}
	}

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
	case parents > 1 && len(paragraphs) > 1:
		desc = paragraphs[1][0]
	default:
		desc = paragraphs[0][0]
	}

	return strings.ToValidUTF8(desc, "�")
}

// objects は、git のオブジェクト（コミットとファイルの中身）を、git cat-file --batch でまとめて読む。
func (r *Reader) objects(ctx context.Context, dir string, ids []string) (map[string][]byte, error) {
	objects := make(map[string][]byte, len(ids))
	if len(ids) == 0 {
		return objects, nil
	}

	out, err := r.run(ctx, dir, strings.NewReader(strings.Join(ids, "\n")+"\n"), "cat-file", "--batch")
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

// run は、dir で git を動かし、標準出力を返す。パスは書いたとおりの綴りで読み（--literal-pathspecs）、
// * や : で始まるパスを、git のパターンや指定として読まない。
// 失敗したら、git の誤りの出力を付けた ErrGit を返す。git が無ければ ErrGitNotFound を返す。
func (r *Reader) run(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	var stderr bytes.Buffer

	//nolint:gosec // G204: 動かすのは main.go で決めた git だけで、パスは「--」の後に渡すので、命令の選択肢にならない
	cmd := exec.CommandContext(ctx, r.git, append([]string{"-C", dir, "--literal-pathspecs"}, args...)...)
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
