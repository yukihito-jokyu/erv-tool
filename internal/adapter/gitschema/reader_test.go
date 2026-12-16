package gitschema

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// version は、読んだ版のうち、確かめるところ。
type version struct {
	version     string
	name        string
	file        string
	description string
	statements  []string
}

func TestReaderRead(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// setup はリポジトリを組み、Read に渡すフォルダ（リポジトリからの相対）とパス、読めるはずの版を返す。
		setup func(r *testRepo) (dir string, paths []string, want []version)
	}{
		{
			name: "パスを変えたコミットだけを、古い順に版にする",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")

				h1 := r.commit("表 a を作る")
				r.write("seeds/a.sql", "INSERT INTO a VALUES (1);\n")
				r.commit("a の初めのデータを入れる")
				r.write("schema.sql", "CREATE TABLE a (id bigint);\n")

				h2 := r.commit("a の id を bigint にする\n\n本文は説明にしない。")

				return ".", []string{"schema.sql"}, []version{
					{"1", h1, h1 + ":schema.sql", "表 a を作る", []string{"CREATE TABLE a (id int);\n"}},
					{"2", h2, h2 + ":schema.sql", "a の id を bigint にする", []string{"CREATE TABLE a (id bigint);\n"}},
				}
			},
		},
		{
			name: "枝の上のコミットは版にせず、マージを版にする",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")

				h1 := r.commit("表 a を作る")
				r.git("switch", "-q", "-c", "feature")
				r.write("schema.sql", "CREATE TABLE a (id int);\nCREATE TABLE b (\n")
				r.commit("WIP 書きかけ")
				r.write("schema.sql", "CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n")
				r.commit("表 b を作る")
				r.git("switch", "-q", "main")
				r.write("other.txt", "x\n")
				r.commit("スキーマを変えない")

				h2 := r.merge("feature", "Merge pull request #7 from me/feature\n\n表 b を足す\n\n詳しい説明。")
				r.git("switch", "-q", "-c", "feature2")
				r.write("schema.sql", "CREATE TABLE a (id int);\nCREATE TABLE b (id int);\nCREATE TABLE c (id int);\n")
				r.commit("表 c を作る")
				r.git("switch", "-q", "main")

				h3 := r.merge("feature2", "Merge branch 'feature2'")

				ab := "CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n"

				return ".", []string{"schema.sql"}, []version{
					{"1", h1, h1 + ":schema.sql", "表 a を作る", []string{"CREATE TABLE a (id int);\n"}},
					{"2", h2, h2 + ":schema.sql", "表 b を足す", []string{ab}},
					{
						"3",
						h3,
						h3 + ":schema.sql",
						"Merge branch 'feature2'",
						[]string{ab + "CREATE TABLE c (id int);\n"},
					},
				}
			},
		},
		{
			name: "名前の変更と分割をまたいで、複数のパスを読む。中身が同じ版も残す",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("schema.sql", "CREATE FUNCTION f() ...;\nCREATE TABLE a (id int);\n")

				h1 := r.commit("表 a を作る")
				r.write("db/README.md", "スキーマを置く\n")
				r.git("mv", "schema.sql", "db/schema.sql")

				h2 := r.commit("schema.sql を db/ へ移す")
				r.git("rm", "-q", "db/schema.sql")
				r.write("db/schema/10_tables.sql", "CREATE TABLE a (id int);\n")
				r.write("db/schema/00_functions.sql", "CREATE FUNCTION f() ...;\n")
				r.write("db/schema/README.md", "SQL でないファイルは読まない\n")

				h3 := r.commit("関数と表のファイルに分ける")

				whole := "CREATE FUNCTION f() ...;\nCREATE TABLE a (id int);\n"

				return ".", []string{"schema.sql", "db"}, []version{
					{"1", h1, h1 + ":schema.sql", "表 a を作る", []string{whole}},
					{"2", h2, h2 + ":db/schema.sql", "schema.sql を db/ へ移す", []string{whole}},
					{
						"3", h3, h3 + ":db/schema/00_functions.sql, db/schema/10_tables.sql",
						"関数と表のファイルに分ける",
						[]string{"CREATE FUNCTION f() ...;\n", "CREATE TABLE a (id int);\n"},
					},
				}
			},
		},
		{
			name: "ファイルごとに 1 つの文にし、パスの順に、同じパスの下は名前の順に並べる。2 つのパスに当たるファイルは 1 回だけ",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("db/a.sql", "CREATE TABLE a (id int); -- 改行で終わらない")
				r.write("db/b.sql", "CREATE TABLE b (id int);\n")
				r.write("db/z_types.sql", "CREATE TYPE t AS ENUM ('x');")

				h1 := r.commit("型と表を作る")

				return ".", []string{"db/z_types.sql", "db"}, []version{
					{
						"1",
						h1,
						h1 + ":db/z_types.sql, db/a.sql, db/b.sql",
						"型と表を作る",
						[]string{
							"CREATE TYPE t AS ENUM ('x');",
							"CREATE TABLE a (id int); -- 改行で終わらない",
							"CREATE TABLE b (id int);\n",
						},
					},
				}
			},
		},
		{
			name: "コミットしていない変更は読まない",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")

				h1 := r.commit("表 a を作る")
				r.write("schema.sql", "CREATE TABLE a (id bigint);\n")
				r.git("add", "schema.sql")
				r.write("schema.sql", "CREATE TABLE a (id text);\n")
				r.write("new.sql", "CREATE TABLE n (id int);\n")

				return ".", []string{"schema.sql"}, []version{
					{"1", h1, h1 + ":schema.sql", "表 a を作る", []string{"CREATE TABLE a (id int);\n"}},
				}
			},
		},
		{
			name: "パスはフォルダからの相対。: や * で始まるパスも、パターンでなく書いたとおりの名前として読む",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("app/db/schema.sql", "CREATE TABLE a (id int);\n")
				r.write("app/db/*.sql", "CREATE TABLE star (id int);\n")
				r.write("app/db/:(exclude)x.sql", "CREATE TABLE colon (id int);\n")
				r.write("app/schema.sql", "CREATE TABLE other (id int);\n")

				h1 := r.commit("表を作る")

				return "app/db", []string{":(exclude)x.sql", "*.sql"}, []version{{
					"1", h1, h1 + ":app/db/:(exclude)x.sql, app/db/*.sql", "表を作る",
					[]string{"CREATE TABLE colon (id int);\n", "CREATE TABLE star (id int);\n"},
				}}
			},
		},
		{
			name: "パスに .. と . を使える",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.write("db/b.sql", "CREATE TABLE b (id int);\n")
				r.write("seeds/a.sql", "INSERT INTO a VALUES (1);\n")

				h1 := r.commit("表を作る")

				return "db", []string{"../schema.sql", "."}, []version{{
					"1", h1, h1 + ":schema.sql, db/b.sql", "表を作る",
					[]string{"CREATE TABLE a (id int);\n", "CREATE TABLE b (id int);\n"},
				}}
			},
		},
		{
			name: "フォルダが .git の中（作業ツリーの外）なら、パスはリポジトリの一番上からの相対",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("db/a.sql", "CREATE TABLE a (id int);\n")

				h1 := r.commit("表 a を作る")

				return ".git", []string{"db"}, []version{
					{"1", h1, h1 + ":db/a.sql", "表 a を作る", []string{"CREATE TABLE a (id int);\n"}},
				}
			},
		},
		{
			name: "最後に ; の無いファイルを、次のファイルとつながない。各ファイルの先頭の BOM を除く",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("db/01_users.sql", "\uFEFFCREATE TABLE users (id int PRIMARY KEY)\n")
				r.write("db/02_orders.sql", "\uFEFFCREATE TABLE orders (id int REFERENCES users (id));\n")

				h1 := r.commit("表を分けて作る")

				return ".", []string{"db"}, []version{{
					"1", h1, h1 + ":db/01_users.sql, db/02_orders.sql", "表を分けて作る",
					[]string{
						"CREATE TABLE users (id int PRIMARY KEY)\n",
						"CREATE TABLE orders (id int REFERENCES users (id));\n",
					},
				}}
			},
		},
		{
			name: "パスを消したコミットは、中身の無い版にする",
			setup: func(r *testRepo) (string, []string, []version) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")

				h1 := r.commit("表 a を作る")
				r.git("rm", "-q", "schema.sql")
				r.write("keep.txt", "x\n")

				h2 := r.commit("スキーマを消す")

				return ".", []string{"schema.sql"}, []version{
					{"1", h1, h1 + ":schema.sql", "表 a を作る", []string{"CREATE TABLE a (id int);\n"}},
					{"2", h2, h2, "スキーマを消す", nil},
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newTestRepo(t)
			dir, paths, want := tt.setup(r)

			ms, err := NewReader("git", nil).Read(t.Context(), source(filepath.Join(r.dir, dir), paths))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := versions(ms); !slices.EqualFunc(got, want, equalVersion) {
				t.Errorf("versions =\n%q\nwant\n%q", got, want)
			}
		})
	}
}

func TestReaderReadDescription(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// setup は、schema.sql を変えるコミットを作る。読んだ最後の版の説明が want になる。
		setup func(r *testRepo)
		want  string
	}{
		{
			name:  "マージの題が Merge pull request で始まり、本文があれば、本文の 1 行目",
			setup: mergeSchema("Merge pull request #12 from me/b4\n\nAdd b4 column\n\nlong explanation"),
			want:  "Add b4 column",
		},
		{
			name:  "本文の無い Merge pull request のマージは題",
			setup: mergeSchema("Merge pull request #12 from me/b4"),
			want:  "Merge pull request #12 from me/b4",
		},
		{
			name: "マージでないコミットは、題が Merge pull request で始まっても題",
			setup: func(r *testRepo) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commit("Merge pull request #12 from me/b4\n\nAdd b4 column")
			},
			want: "Merge pull request #12 from me/b4",
		},
		{
			name: "GitLab の既定のマージは、本文の 1 行目（マージリクエストの題）",
			setup: mergeSchema(
				"Merge branch 'feat-x' into 'main'\n\nAdd tags table\n\nCloses #3\n\nSee merge request grp/proj!3",
			),
			want: "Add tags table",
		},
		{
			name: "GitLab の既定のマージで、See merge request の後に Approved-by などの段落があっても、本文の 1 行目",
			setup: mergeSchema(
				"Merge branch 'feat-x' into 'main'\n\nAdd tags table\n\n" +
					"See merge request https://gitlab.example.invalid/grp/proj/-/merge_requests/3\n\n" +
					"Merged-by: a <a@example.invalid>\nApproved-by: a <a@example.invalid>",
			),
			want: "Add tags table",
		},
		{
			name:  "GitLab の題でも、See merge request の段落が無ければ題",
			setup: mergeSchema("Merge branch 'feat-x' into 'main'\n\nCo-authored-by: a <a@example.invalid>"),
			want:  "Merge branch 'feat-x' into 'main'",
		},
		{
			name:  "本文が See merge request だけの GitLab のマージは題",
			setup: mergeSchema("Merge branch 'feat-x' into 'main'\n\nSee merge request grp/proj!3"),
			want:  "Merge branch 'feat-x' into 'main'",
		},
		{
			name:  "git merge の Merge branch 'x' into y（y に引用符が無い）は題",
			setup: mergeSchema("Merge branch 'feat-x' into main\n\n* feat-x:\n  work\n\nSee merge request grp/proj!3"),
			want:  "Merge branch 'feat-x' into main",
		},
		{
			name:  "Bitbucket の既定のマージは、本文の 1 行目（プルリクエストの題）",
			setup: mergeSchema("Merged in feat-y (pull request #5)\n\nAdd notes table\n\nApproved-by: someone"),
			want:  "Add notes table",
		},
		{
			name:  "本文の無い Bitbucket のマージは題",
			setup: mergeSchema("Merged in feat-y (pull request #5)"),
			want:  "Merged in feat-y (pull request #5)",
		},
		{
			name: "マージでないコミットは、題が Merged in で始まっても題",
			setup: func(r *testRepo) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commit("Merged in feat-y (pull request #5)\n\nAdd notes table")
			},
			want: "Merged in feat-y (pull request #5)",
		},
		{
			name:  "Co-Authored-By の付いたマージは題",
			setup: mergeSchema("Merge branch 'b1'\n\nCo-Authored-By: Someone <s@example.invalid>"),
			want:  "Merge branch 'b1'",
		},
		{
			name:  "git merge --log のマージは題",
			setup: mergeSchema("Merge branch 'b2'\n\n* b2:\n  branch b2 work"),
			want:  "Merge branch 'b2'",
		},
		{
			name:  "git merge --signoff のマージは題",
			setup: mergeSchema("Merge branch 'b3'\n\nSigned-off-by: t <t@example.invalid>"),
			want:  "Merge branch 'b3'",
		},
		{
			name:  "衝突を直したマージは題",
			setup: mergeSchema("Merge branch 'b6'\n\n# Conflicts:\n#\tschema.sql"),
			want:  "Merge branch 'b6'",
		},
		{
			name:  "題を手で書いたマージは題",
			setup: mergeSchema("Add b5 (merge with hand-written subject)\n\nThis merge adds b5."),
			want:  "Add b5 (merge with hand-written subject)",
		},
		{
			name: "題が 2 行にわたるときは 1 行目",
			setup: func(r *testRepo) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commit("subject line one\ncontinues on line two\n\nbody")
			},
			want: "subject line one",
		},
		{
			name: "メッセージが空なら空",
			setup: func(r *testRepo) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.git("add", "-A")
				r.git("commit", "-q", "--no-verify", "--allow-empty-message", "-m", "")
			},
			want: "",
		},
		{
			name: "メッセージの encoding が UTF-8 でなくても、UTF-8 にして返す",
			setup: func(r *testRepo) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commitEncoded("Shift_JIS", "\x97\xf1\x82\xf0\x91\xab\x82\xb7\n")
			},
			want: "列を足す",
		},
		{
			name: "UTF-8 にできないバイトは U+FFFD にする",
			setup: func(r *testRepo) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commitEncoded("x-erv-no-such-encoding", "a\xffb\n")
			},
			want: "a\uFFFDb",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newTestRepo(t)
			tt.setup(r)

			ms, err := NewReader("git", nil).Read(t.Context(), source(r.dir, []string{"schema.sql"}))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			got := versions(ms)
			if len(got) == 0 || got[len(got)-1].description != tt.want {
				t.Errorf("versions = %q, want the last description %q", got, tt.want)
			}
		})
	}
}

// TestReaderReadPrecomposedPath は、git がパスの綴りを変えて当てても（macOS の core.precomposeUnicode）、
// ファイルを、git が当てたパスに振り分けることを確かめる。git が綴りを変えるのは macOS だけなので、
// ほかの OS と、設定を切った macOS では、git と同じく、NFD で書いたパスは履歴に無い。
func TestReaderReadPrecomposedPath(t *testing.T) {
	t.Parallel()

	const (
		nfc = "\u30ac"       // ガ（1 文字）
		nfd = "\u30ab\u3099" // カと濁点（2 文字）
	)

	tests := []struct {
		name       string
		precompose string
		paths      []string
		// wantFile は、git が NFD のパスを NFC に直して当てるときの File の、短いハッシュの後ろ。
		wantFile string
	}{
		{"NFD のフォルダと . の順", "true", []string{nfd, "."}, nfc + "/x.sql, a.sql, z.sql"},
		{"NFD のフォルダだけ", "true", []string{nfd}, nfc + "/x.sql"},
		{"NFD のファイル", "true", []string{"z.sql", nfd + "/x.sql", "."}, "z.sql, " + nfc + "/x.sql, a.sql"},
		{"設定を切ると、NFD のパスは履歴に無い", "false", []string{nfd, "."}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newTestRepo(t)
			r.git("config", "core.precomposeUnicode", tt.precompose)
			r.write(nfc+"/x.sql", "CREATE TABLE x (id int);\n")
			r.write("a.sql", "CREATE TABLE a (id int);\n")
			r.write("z.sql", "CREATE TABLE z (id int);\n")

			h1 := r.commit("表を作る")

			ms, err := NewReader("git", nil).Read(t.Context(), source(r.dir, tt.paths))
			if runtime.GOOS != "darwin" || tt.wantFile == "" {
				i := slices.IndexFunc(tt.paths, func(p string) bool { return strings.HasPrefix(p, nfd) })
				assertError(t, err, []error{ErrPathNotInHistory}, []string{domain.FieldMigrationsPath(i)}, nfd)

				return
			}

			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := versions(ms); len(got) != 1 || got[0].file != h1+":"+tt.wantFile {
				t.Errorf("versions = %q, want the file %q", got, h1+":"+tt.wantFile)
			}
		})
	}
}

// TestReaderReadGitCalls は、git の呼び方を、git を包むスクリプトの記録で確かめる。
// ls-tree はコミットごとに 1 回にし、版をまたいで同じファイルの中身は cat-file に 1 回だけ頼む。
func TestReaderReadGitCalls(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		paths []string
	}{
		{"パスが 1 つ", []string{"db"}},
		{"パスが 3 つで、重なる", []string{"db/small.sql", "db", "schema.sql"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newTestRepo(t)
			r.write("db/big.sql", "CREATE TABLE big (id int);\n")
			r.write("schema.sql", "CREATE TABLE s (id int);\n")

			const commits = 3
			for i := range commits {
				r.write("db/small.sql", fmt.Sprintf("CREATE TABLE t%d (id int);\n", i))
				r.commit(fmt.Sprintf("表 t%d を作る", i))
			}

			git, calls, stdin := recordingGit(t)

			// スクリプトが、開発の環境の git と tee を見つけられるよう、PATH だけは渡す。
			env := []string{"PATH=" + os.Getenv("PATH")}

			ms, err := NewReader(git, env).Read(t.Context(), source(r.dir, tt.paths))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if ms.Len() != commits {
				t.Fatalf("versions = %d, want %d", ms.Len(), commits)
			}

			assertGitCalls(t, calls, stdin, commits)
		})
	}
}

// TestReaderReadGitEnv は、渡した環境に、リポジトリを決める変数（フックの中で git が渡すものなど）があっても、
// src.Dir のリポジトリを読むことを確かめる。
func TestReaderReadGitEnv(t *testing.T) {
	t.Parallel()

	r := newTestRepo(t)
	r.write("app/db/a.sql", "CREATE TABLE a (id int);\n")

	h1 := r.commit("表 a を作る")

	decoy := newTestRepo(t)
	decoy.write("db/a.sql", "CREATE TABLE decoy (id int);\n")
	decoy.commit("別のリポジトリ")

	want := []version{
		{"1", h1, h1 + ":app/db/a.sql", "表 a を作る", []string{"CREATE TABLE a (id int);\n"}},
	}

	tests := []struct {
		name  string
		key   string
		value string
	}{
		// リンクした worktree の pre-commit フックでは、git が GIT_DIR と GIT_INDEX_FILE を渡す。
		{"GIT_DIR", "GIT_DIR", filepath.Join(decoy.dir, ".git")},
		{"GIT_WORK_TREE", "GIT_WORK_TREE", decoy.dir},
		{"GIT_INDEX_FILE", "GIT_INDEX_FILE", filepath.Join(decoy.dir, ".git", "index")},
		{"GIT_OBJECT_DIRECTORY", "GIT_OBJECT_DIRECTORY", filepath.Join(decoy.dir, ".git", "objects")},
		{"GIT_COMMON_DIR", "GIT_COMMON_DIR", filepath.Join(decoy.dir, ".git")},
		{"GIT_GLOB_PATHSPECS", "GIT_GLOB_PATHSPECS", "1"},
		{"GIT_NOGLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "1"},
		{"GIT_ICASE_PATHSPECS", "GIT_ICASE_PATHSPECS", "1"},
		{"GIT_LITERAL_PATHSPECS", "GIT_LITERAL_PATHSPECS", "0"},
		{"GIT_CEILING_DIRECTORIES", "GIT_CEILING_DIRECTORIES", r.dir},
		{"GIT_REFERENCE_BACKEND", "GIT_REFERENCE_BACKEND", "files://" + filepath.Join(decoy.dir, ".git")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := []string{tt.key + "=" + tt.value}

			ms, err := NewReader("git", env).Read(t.Context(), source(filepath.Join(r.dir, "app"), []string{"db"}))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := versions(ms); !slices.EqualFunc(got, want, equalVersion) {
				t.Errorf("versions =\n%q\nwant\n%q", got, want)
			}
		})
	}
}

// TestReaderReadEnvSource は、git に渡す環境を、この道具の環境からでなく、NewReader に渡したものから取ることを確かめる。
// 壊れた設定ファイルを GIT_CONFIG_GLOBAL で指すと、git は落ちる。t.Setenv を使うので、並べて動かさない。
func TestReaderReadEnvSource(t *testing.T) {
	r := newTestRepo(t)
	r.write("schema.sql", "CREATE TABLE a (id int);\n")
	r.commit("表 a を作る")

	broken := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(broken, []byte("[erv\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	tests := []struct {
		name       string
		processEnv string
		readerEnv  []string
		wantErr    error
	}{
		{"この道具の環境の GIT_CONFIG_GLOBAL は読まない", broken, nil, nil},
		{"渡した環境の GIT_CONFIG_GLOBAL を git に渡す", "", []string{"GIT_CONFIG_GLOBAL=" + broken}, ErrGit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", tt.processEnv)

			_, err := NewReader("git", tt.readerEnv).Read(t.Context(), source(r.dir, []string{"schema.sql"}))
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestReaderReadError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		git        string
		setup      func(t *testing.T, r *testRepo) (dir string, paths []string)
		wantErrs   []error
		wantFields []string
		wantText   string
	}{
		{
			name: "git の命令が無い",
			git:  "erv-test-no-such-git",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				return r.dir, []string{"schema.sql"}
			},
			wantErrs: []error{ErrGitNotFound, exec.ErrNotFound},
		},
		{
			name: "フォルダが無い",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				return filepath.Join(r.dir, "nope"), []string{"schema.sql"}
			},
			wantErrs:   []error{ErrUnreadable, fs.ErrNotExist},
			wantFields: []string{domain.FieldMigrationsDir},
		},
		{
			name: "フォルダでない",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				r.write("schema.sql", "x\n")

				return filepath.Join(r.dir, "schema.sql"), []string{"schema.sql"}
			},
			wantErrs:   []error{ErrNotDirectory},
			wantFields: []string{domain.FieldMigrationsDir},
		},
		{
			name: "リポジトリの中にない",
			setup: func(t *testing.T, _ *testRepo) (string, []string) {
				t.Helper()

				return t.TempDir(), []string{"schema.sql"}
			},
			wantErrs:   []error{ErrNotGitRepository, ErrGit},
			wantFields: []string{domain.FieldMigrationsDir},
		},
		{
			name: "浅い clone は fetch-depth: 0 を勧める",
			setup: func(t *testing.T, r *testRepo) (string, []string) {
				t.Helper()

				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commit("表 a を作る")
				r.write("other.txt", "x\n")
				r.commit("スキーマを変えない")

				clone := filepath.Join(t.TempDir(), "clone")
				r.git("clone", "-q", "--depth", "1", "file://"+r.dir, clone)

				return clone, []string{"schema.sql"}
			},
			wantErrs: []error{ErrShallowRepository},
			wantText: "fetch-depth: 0",
		},
		{
			name: "パスを変えたコミットが無いパスは、パスごとに返す",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commit("表 a を作る")

				return r.dir, []string{"schema.sql", "shcema.sql"}
			},
			wantErrs:   []error{ErrPathNotInHistory},
			wantFields: []string{"migrations.paths[1]"},
			wantText:   "shcema.sql",
		},
		{
			name: "リポジトリの外に出るパスは、パスごとの誤りにし、ほかのパスの誤りと一緒に返す",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				r.write("app/db/a.sql", "CREATE TABLE a (id int);\n")
				r.commit("表 a を作る")

				return filepath.Join(
					r.dir,
					"app",
				), []string{
					"db",
					"../..",
					"nope",
					"../../" + filepath.Base(r.dir) + "/app",
				}
			},
			wantErrs:   []error{ErrPathOutsideRepository, ErrPathNotInHistory},
			wantFields: []string{"migrations.paths[1]", "migrations.paths[2]", "migrations.paths[3]"},
			wantText:   "../..",
		},
		{
			name: "git が出したファイルを、どのパスにも振り分けられなければ、黙って落とさず誤りにする",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				r.write("schema.sql", "CREATE TABLE a (id int);\n")
				r.commit("表 a を作る")

				// 設定は絶対パスを誤りにするので、ここでは読み手に直に渡す。
				return r.dir, []string{filepath.Join(r.dir, "schema.sql")}
			},
			wantErrs: []error{ErrGit},
			wantText: "schema.sql",
		},
		{
			name: "コミットの無いリポジトリでは、どのパスも無い",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				return r.dir, []string{"schema.sql"}
			},
			wantErrs:   []error{ErrPathNotInHistory},
			wantFields: []string{"migrations.paths[0]"},
		},
		{
			name: "UTF-8 でないファイルは、コミットとファイルの誤りにする",
			setup: func(_ *testing.T, r *testRepo) (string, []string) {
				r.write("schema.sql", "-- \xff\n")
				r.commit("壊れた文字")

				return r.dir, []string{"schema.sql"}
			},
			wantErrs: []error{domain.ErrMigrationSQLNotUTF8},
			wantText: ":schema.sql: migration: sql must be UTF-8",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newTestRepo(t)
			dir, paths := tt.setup(t, r)

			git := tt.git
			if git == "" {
				git = "git"
			}

			_, err := NewReader(git, nil).Read(t.Context(), source(dir, paths))
			assertError(t, err, tt.wantErrs, tt.wantFields, tt.wantText)
		})
	}
}

// TestReaderReadPathErrorLines は、パスの誤りを、CLI が 1 行に 1 つずつ同じ形で出せるよう、DiagnosticLines で返すことを確かめる。
func TestReaderReadPathErrorLines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		paths []string
		want  []string
	}{
		{
			name:  "誤りが 1 つ",
			paths: []string{"schema.sql", "shcema.sql"},
			want: []string{
				"migrations.paths[1]: shcema.sql: migration: path is not in the first-parent history of HEAD",
			},
		},
		{
			name:  "誤りが 2 つ",
			paths: []string{"schema.sql", "../..", "shcema.sql"},
			want: []string{
				"migrations.paths[1]: ../..: migration: path is outside the git repository",
				"migrations.paths[2]: shcema.sql: migration: path is not in the first-parent history of HEAD",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := newTestRepo(t)
			r.write("schema.sql", "CREATE TABLE a (id int);\n")
			r.commit("表 a を作る")

			_, err := NewReader("git", nil).Read(t.Context(), source(r.dir, tt.paths))

			var dl interface{ DiagnosticLines() []string }
			if !errors.As(err, &dl) {
				t.Fatalf("err = %v, want DiagnosticLines", err)
			}

			if got := dl.DiagnosticLines(); !slices.Equal(got, tt.want) {
				t.Errorf("lines =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

// mergeSchema は、枝で schema.sql を変え、main へ message で --no-ff のマージをする setup を返す。
func mergeSchema(message string) func(r *testRepo) {
	return func(r *testRepo) {
		r.write("schema.sql", "CREATE TABLE a (id int);\n")
		r.commit("表 a を作る")
		r.git("switch", "-q", "-c", "side")
		r.write("schema.sql", "CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n")
		r.commit("表 b を作る")
		r.git("switch", "-q", "main")
		r.merge("side", message)
	}
}

// assertGitCalls は、記録から、ls-tree を commits 回動かし、cat-file に同じ id を重ねて頼んでいないことを確かめる。
func assertGitCalls(t *testing.T, calls, stdin string, commits int) {
	t.Helper()

	if got := strings.Count(readFile(t, calls), " ls-tree "); got != commits {
		t.Errorf("ls-tree calls = %d, want %d", got, commits)
	}

	ids := strings.Fields(readFile(t, stdin))
	if unique := slices.Compact(slices.Sorted(slices.Values(ids))); len(unique) != len(ids) {
		t.Errorf("cat-file ids = %q, want no repeats", ids)
	}
}

// recordingGit は、引数を calls に、cat-file の標準入力を stdin に書き足してから git を動かすスクリプトを作り、そのパスを返す。
func recordingGit(t *testing.T) (string, string, string) {
	t.Helper()

	dir := t.TempDir()
	git := filepath.Join(dir, "git")
	calls := filepath.Join(dir, "calls")
	stdin := filepath.Join(dir, "stdin")

	script := "#!/bin/sh\n" +
		"printf '%s\\n' \" $*\" >> '" + calls + "'\n" +
		"case \" $* \" in\n" +
		"*' cat-file '*) tee -a '" + stdin + "' | git \"$@\" ;;\n" +
		"*) exec git \"$@\" ;;\n" +
		"esac\n"

	// 書き込みの間は fork させない。並べて動くテストが fork した子に書き込み中のファイルが引き継がれると、
	// Linux ではこのファイルの exec が text file busy で失敗する（golang/go#22315）。
	syscall.ForkLock.RLock()

	err := os.WriteFile(git, []byte(script), 0o700) //nolint:gosec // G306: git の代わりに動かすので、実行できる権限が要る

	syscall.ForkLock.RUnlock()

	if err != nil {
		t.Fatalf("write: %v", err)
	}

	return git, calls, stdin
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	return string(b)
}

// assertError は、err が wantErrs のどれにも当たり、wantText を含むかを確かめる。
// wantFields が空でなければ、err の中の項目の誤りが、その項目の誤りちょうどかも確かめる。
func assertError(t *testing.T, err error, wantErrs []error, wantFields []string, wantText string) {
	t.Helper()

	if err == nil {
		t.Fatal("err = nil")
	}

	for _, want := range wantErrs {
		if !errors.Is(err, want) {
			t.Errorf("err = %v, want %v", err, want)
		}
	}

	if got := fields(err); wantFields != nil && !slices.Equal(got, wantFields) {
		t.Errorf("err = %v, fields = %q, want %q", err, got, wantFields)
	}

	if !strings.Contains(err.Error(), wantText) {
		t.Errorf("err = %v, want to contain %q", err, wantText)
	}
}

// fields は、err の中の項目の誤りの項目を、errors.Join の順に返す。
func fields(err error) []string {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var got []string
		for _, e := range joined.Unwrap() {
			got = append(got, fields(e)...)
		}

		return got
	}

	if fe, ok := errors.AsType[*domain.FieldError](err); ok {
		return []string{fe.Field}
	}

	return nil
}

func versions(ms domain.Migrations) []version {
	got := make([]version, 0, ms.Len())
	for _, m := range ms.All() {
		got = append(got, version{m.Version().String(), m.Name(), m.File(), m.Description(), m.Statements()})
	}

	return got
}

func equalVersion(a, b version) bool {
	return a.version == b.version && a.name == b.name && a.file == b.file && a.description == b.description &&
		slices.Equal(a.statements, b.statements)
}

func source(dir string, paths []string) usecase.MigrationSource {
	return usecase.MigrationSource{Dir: dir, Paths: paths, Dialect: domain.DialectPostgres}
}

// testRepo は、テストのための git のリポジトリ。利用者の git の設定は読まない。
type testRepo struct {
	t   *testing.T
	dir string
}

func newTestRepo(t *testing.T) *testRepo {
	t.Helper()

	r := &testRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")

	return r
}

// git は、リポジトリで git を動かし、標準出力を返す。git が無ければテストを落とす（飛ばさない）。
func (r *testRepo) git(args ...string) string {
	r.t.Helper()

	//nolint:gosec // G204: テストのリポジトリを組むために、テストが決めた引数で git を動かすだけ
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = []string{
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=erv",
		"GIT_AUTHOR_EMAIL=erv@example.invalid",
		"GIT_COMMITTER_NAME=erv",
		"GIT_COMMITTER_EMAIL=erv@example.invalid",
	}

	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr = ee.Stderr
		}

		r.t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, stderr)
	}

	return string(out)
}

func (r *testRepo) write(path, content string) {
	r.t.Helper()

	full := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		r.t.Fatalf("mkdir: %v", err)
	}

	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		r.t.Fatalf("write: %v", err)
	}
}

// commit は、作業ツリーの変更を全部コミットし、短いハッシュを返す。
func (r *testRepo) commit(message string) string {
	r.t.Helper()

	r.git("add", "-A")
	r.git("commit", "-q", "--no-verify", "-m", message)

	return r.head()
}

// commitEncoded は、作業ツリーの変更を全部コミットする。メッセージ message はそのままのバイトで書き、
// コミットの encoding の見出しを encoding にする。
func (r *testRepo) commitEncoded(encoding, message string) {
	r.t.Helper()

	msg := filepath.Join(r.dir, ".git", "erv-test-message")
	if err := os.WriteFile(msg, []byte(message), 0o600); err != nil {
		r.t.Fatalf("write: %v", err)
	}

	r.git("add", "-A")
	r.git("-c", "i18n.commitEncoding="+encoding, "commit", "-q", "--no-verify", "-F", msg)
}

// merge は、branch を --no-ff でマージし、短いハッシュを返す。
func (r *testRepo) merge(branch, message string) string {
	r.t.Helper()

	r.git("merge", "-q", "--no-ff", "--no-commit", branch)
	r.git("commit", "-q", "--no-verify", "-m", message)

	return r.head()
}

func (r *testRepo) head() string {
	r.t.Helper()

	return strings.TrimSpace(r.git("rev-parse", "--short", "HEAD"))
}
