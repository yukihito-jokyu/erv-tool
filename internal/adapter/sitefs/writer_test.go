package sitefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

var (
	dataPattern = regexp.MustCompile(`(?s)<script id="erv-data" type="application/json">(.*?)</script>`)
	// refPattern は、HTML の href・src と、CSS の url() で読むもの。
	refPattern = regexp.MustCompile(`(?:href|src)="([^"]*)"|url\("?([^")]*)"?\)`)
)

func TestWriterWritePages(t *testing.T) {
	t.Parallel()

	// want は、ER 図の HTML ごとの「版 前 次」。
	tests := []struct {
		name     string
		versions []usecase.VersionOutput
		want     map[string]string
	}{
		{
			name: "版が無ければ index.html だけ",
			want: map[string]string{"index.html": "  "},
		},
		{
			name:     "版が 1 つなら前も次も無い",
			versions: versions("1"),
			want:     map[string]string{"er-1.html": "1  ", "index.html": "1  "},
		},
		{
			name:     "版ごとに前と次の版を指し、最新の版を index.html にも置く",
			versions: versions("1_0_15", "1_0_16", "1_0_22"),
			want: map[string]string{
				"er-1_0_15.html": "1_0_15  er-1_0_16.html",
				"er-1_0_16.html": "1_0_16 er-1_0_15.html er-1_0_22.html",
				"er-1_0_22.html": "1_0_22 er-1_0_16.html ",
				"index.html":     "1_0_22 er-1_0_16.html ",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pages := readPages(t, write(t, tt.versions))

			got := map[string]string{}

			for name, d := range pages {
				if d.Links != siteLinks {
					t.Errorf("%s: links = %+v, want %+v", name, d.Links, siteLinks)
				}

				if d.Screen == "er" {
					got[name] = strings.Join([]string{d.Version, d.Prev, d.Next}, " ")
				}
			}

			if !maps.Equal(got, tt.want) {
				t.Errorf("er pages = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestWriterWriteOpensOffline は、書き出したフォルダの中だけで画面が開け、画面どうしのリンクがつながることを確かめる。
// HTML と CSS が読むもの、画面のデータのリンクが、どれもフォルダの中のファイルを相対パスで指す。
func TestWriterWriteOpensOffline(t *testing.T) {
	t.Parallel()

	root, err := os.OpenRoot(write(t, versions("1", "2")))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = root.Close() })

	refs := slices.Concat(dataRefs(t, root.FS()), fileRefs(t, root.FS()))
	if len(refs) == 0 {
		t.Fatal("no references found")
	}

	for _, r := range refs {
		if strings.Contains(r.to, ":") || strings.HasPrefix(r.to, "/") {
			t.Errorf("%s: %q is not a relative path in the folder", r.from, r.to)

			continue
		}

		target := path.Join(path.Dir(r.from), r.to)
		if info, err := fs.Stat(root.FS(), target); err != nil || info.IsDir() {
			t.Errorf("%s: %q does not point to a file: %v", r.from, r.to, err)
		}
	}
}

func TestWriterWriteFontLicense(t *testing.T) {
	t.Parallel()

	out := write(t, nil)

	tests := []struct {
		file string
		want []string
	}{
		{file: "LICENSE", want: []string{`Reserved Font Name "PlemolJP"`, "SIL OPEN FONT LICENSE Version 1.1"}},
		{file: "LICENSE_IBM-Plex", want: []string{`Reserved Font Name "Plex"`, "SIL OPEN FONT LICENSE Version 1.1"}},
		{file: "LICENSE_Hack", want: []string{"Source Foundry Authors", "MIT License", "Bitstream Vera License"}},
	}
	for _, tt := range tests {
		b, err := os.ReadFile(filepath.Join(out, "fonts", tt.file))
		if err != nil {
			t.Fatalf("read %s: %v", tt.file, err)
		}

		for _, w := range tt.want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s does not contain %q", tt.file, w)
			}
		}
	}
}

func TestWriterWriteOutputDir(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// prepare は、out（<一時フォルダ>/a/site）を書き出す前に置くもの。
		prepare func(t *testing.T, out string)
		wantErr error
		// wantKept は、書き出しの後も残っているはずのファイルの中身。
		wantKept map[string]string
	}{
		{name: "フォルダが無ければ作る", prepare: func(*testing.T, string) {}},
		{
			name: "前に書き出したファイルは上書きし、ほかのファイルは残す",
			prepare: func(t *testing.T, out string) {
				t.Helper()
				writeFiles(t, out, map[string]string{"index.html": "old", "notes.txt": "old"})
			},
			wantKept: map[string]string{"notes.txt": "old"},
		},
		{
			name: "同じ名前のファイルがあれば誤り",
			prepare: func(t *testing.T, out string) {
				t.Helper()
				writeFiles(t, filepath.Dir(filepath.Dir(out)), map[string]string{"a": ""})
			},
			wantErr: syscall.ENOTDIR,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out := filepath.Join(t.TempDir(), "a", "site")
			tt.prepare(t, out)

			err := NewWriter().Write(t.Context(), usecase.Site{OutputPath: out, Versions: versions("1")})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if tt.wantErr != nil {
				return
			}

			if d := readPages(t, out)["index.html"]; d.Version != "1" {
				t.Errorf("index.html version = %q, want 1", d.Version)
			}

			assertFiles(t, out, tt.wantKept)
		})
	}
}

// ref は、from（フォルダからのパス）が読む、またはリンクする to。
type ref struct {
	from string
	to   string
}

func versions(names ...string) []usecase.VersionOutput {
	out := make([]usecase.VersionOutput, 0, len(names))
	for _, n := range names {
		out = append(out, usecase.VersionOutput{Version: n})
	}

	return out
}

// write は、一時フォルダにサイトを書き出し、そのパスを返す。
func write(t *testing.T, vs []usecase.VersionOutput) string {
	t.Helper()

	out := t.TempDir()
	if err := NewWriter().Write(t.Context(), usecase.Site{OutputPath: out, Versions: vs}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	return out
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	if err := os.MkdirAll(dir, dirPerm); err != nil {
		t.Fatal(err)
	}

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// assertFiles は、dir の中のファイルの中身が want のとおりかを確かめる。
func assertFiles(t *testing.T, dir string, want map[string]string) {
	t.Helper()

	for name, content := range want {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != content {
			t.Errorf("%s = %q, %v, want %q", name, b, err, content)
		}
	}
}

// readPages は、out の HTML ごとに、埋めた画面のデータを読む。どのサイトにもある画面が無ければ誤りにする。
func readPages(t *testing.T, out string) map[string]pageData {
	t.Helper()

	names, err := filepath.Glob(filepath.Join(out, "*.html"))
	if err != nil {
		t.Fatal(err)
	}

	pages := map[string]pageData{}
	for _, name := range names {
		pages[filepath.Base(name)] = readData(t, name)
	}

	for _, want := range []string{"history.html", "index.html", "relations.html", "sql-flow.html"} {
		if _, ok := pages[want]; !ok {
			t.Errorf("pages = %v, want %s", slices.Sorted(maps.Keys(pages)), want)
		}
	}

	return pages
}

func readData(t *testing.T, name string) pageData {
	t.Helper()

	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}

	return parseData(t, name, b)
}

func parseData(t *testing.T, name string, b []byte) pageData {
	t.Helper()

	m := dataPattern.FindSubmatch(b)
	if len(m) != 2 { // 全体と、JSON の 1 つの組
		t.Fatalf("%s: no erv-data", name)
	}

	var d pageData
	if err := json.Unmarshal(m[1], &d); err != nil {
		t.Fatalf("%s: erv-data %s: %v", name, m[1], err)
	}

	return d
}

// dataRefs は、HTML に埋めた画面のデータのリンク（ヘッダのリンクと版の前後）を集める。
func dataRefs(t *testing.T, fsys fs.FS) []ref {
	t.Helper()

	names, err := fs.Glob(fsys, "*.html")
	if err != nil {
		t.Fatal(err)
	}

	var refs []ref

	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}

		d := parseData(t, name, b)
		for _, to := range []string{d.Links.ER, d.Links.Relations, d.Links.History, d.Links.SQLFlow, d.Prev, d.Next} {
			if to != "" {
				refs = append(refs, ref{from: name, to: to})
			}
		}
	}

	return refs
}

// fileRefs は、HTML の href・src と、CSS の url() を集める。
func fileRefs(t *testing.T, fsys fs.FS) []ref {
	t.Helper()

	var refs []ref

	err := fs.WalkDir(fsys, ".", func(name string, _ fs.DirEntry, err error) error {
		if err != nil || (path.Ext(name) != ".html" && path.Ext(name) != ".css") {
			return err
		}

		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}

		for _, m := range refPattern.FindAllStringSubmatch(string(b), -1) {
			refs = append(refs, ref{from: name, to: m[1] + m[2]})
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return refs
}
