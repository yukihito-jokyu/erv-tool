package golangmigrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// notUTF8 は UTF-8 でない SQL。down に置き、開けば誤りになることで、開いていないことを確かめる。
const notUTF8 = "-- \x82\xa0\n"

const nameErr = ": migration: file name must be <version>_<name>.up.sql or <version>_<name>.down.<ext>"

func TestReaderRead(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{name: "空のフォルダ", files: map[string]string{}, want: []string{}},
		{
			name: "版の数の順に並べ、説明を up から取る",
			files: map[string]string{
				"10_add_b.up.sql":      "-- b を足す。\nCREATE TABLE b (id int);\n",
				"10_add_b.down.sql":    notUTF8,
				"9_add_a.up.sql":       "-- a を足す。\n-- 2行目\nCREATE TABLE a (id int);\n",
				"9_add_a.down.sql":     "-- a を消す。\nDROP TABLE a;\n",
				"11_no_comment.up.sql": "SELECT 1;\n",
			},
			want: []string{
				migrationLine("9_add_a.up.sql", "9", "add_a", "a を足す。\n2行目"),
				migrationLine("10_add_b.up.sql", "10", "add_b", "b を足す。"),
				migrationLine("11_no_comment.up.sql", "11", "no_comment", ""),
			},
		},
		{
			name: "日時の版",
			files: map[string]string{
				"20240102030405_b.up.sql": "",
				"1500360784_a.up.sql":     "",
			},
			want: []string{
				migrationLine("1500360784_a.up.sql", "1500360784", "a", ""),
				migrationLine("20240102030405_b.up.sql", "20240102030405", "b", ""),
			},
		},
		{
			name: "版は最初の _ の前、名前は向きの前まで",
			files: map[string]string{
				"1_2_x.up.sql":    "",
				"2_.up.sql":       "",
				"3_a.b.up.sql":    "",
				"0004_pad.up.sql": "",
			},
			want: []string{
				migrationLine("1_2_x.up.sql", "1", "2_x", ""),
				migrationLine("2_.up.sql", "2", "", ""),
				migrationLine("3_a.b.up.sql", "3", "a.b", ""),
				migrationLine("0004_pad.up.sql", "0004", "pad", ""),
			},
		},
		{
			name: "down のファイルは開かず、down だけの版は並びに入れない",
			files: map[string]string{
				"1_a.up.sql":        "",
				"2_only.down.sql":   notUTF8,
				"3_x.up.down.sql":   notUTF8,
				"4_odd.down.txt":    notUTF8,
				"5_a.down.sql.bak":  notUTF8,
				"1_a.down.sql":      notUTF8,
				"01_other.down.sql": notUTF8,
			},
			want: []string{migrationLine("1_a.up.sql", "1", "a", "")},
		},
		{
			name: ".sql でないファイル、隠しファイル、中のフォルダは読まない",
			files: map[string]string{
				"1_a.up.sql":         "",
				"README.md":          "# migrations\n",
				"notes":              "x",
				".2_b.up.sql":        "",
				".hidden.sql":        "",
				"sub/3_c.up.sql":     "",
				"old.sql/4_d.up.sql": "",
			},
			want: []string{migrationLine("1_a.up.sql", "1", "a", "")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			ms, err := NewReader().Read(t.Context(), dir)
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestReaderReadInvalid(t *testing.T) {
	t.Parallel()

	const dupErr = ": migration: version is duplicated"

	tests := []struct {
		name      string
		files     map[string]string
		wantErrs  []error
		wantLines []string
	}{
		{
			name: "形に合わない .sql と、拡張子が .sql でない up",
			files: map[string]string{
				"1_a.up.sql":       "",
				"create.sql":       "",
				"2_x.sql":          "",
				"x.up.sql":         "",
				"3-x.up.sql":       "",
				"4_x.UP.sql":       "",
				"5_x.up.SQL":       "",
				"6_x.up.txt":       "",
				"7_x.up.sql.bak":   "",
				"V8__flyway.sql":   "",
				"9_x.down.sql":     "",
				"10_x.up.down.txt": "",
			},
			wantErrs: []error{ErrFileName},
			wantLines: []string{
				"2_x.sql" + nameErr,
				"3-x.up.sql" + nameErr,
				"4_x.UP.sql" + nameErr,
				"5_x.up.SQL" + nameErr,
				"6_x.up.txt" + nameErr,
				"7_x.up.sql.bak" + nameErr,
				"V8__flyway.sql" + nameErr,
				"create.sql" + nameErr,
				"x.up.sql" + nameErr,
			},
		},
		{
			name:      "数として同じ版の重なり",
			files:     map[string]string{"1_a.up.sql": "", "0001_b.up.sql": "", "2_c.up.sql": ""},
			wantErrs:  []error{domain.ErrMigrationVersionDuplicate},
			wantLines: []string{"0001_b.up.sql, 1_a.up.sql" + dupErr},
		},
		{
			name:     "版が大きすぎる",
			files:    map[string]string{"18446744073709551616_x.up.sql": "", "18446744073709551615_y.up.sql": ""},
			wantErrs: []error{domain.ErrMigrationVersionTooLarge},
			wantLines: []string{
				"18446744073709551616_x.up.sql: migration: version part must be at most 18446744073709551615",
			},
		},
		{
			name:      "ファイルの名前の改行で誤りの行が割れない",
			files:     map[string]string{"x\n1_looks_fine.up.sql": ""},
			wantErrs:  []error{ErrFileName},
			wantLines: []string{`"x\n1_looks_fine.up.sql"` + nameErr},
		},
		{
			name:      "UTF-8 でない up",
			files:     map[string]string{"1_a.up.sql": notUTF8, "2_b.up.sql": "-- b\n"},
			wantErrs:  []error{domain.ErrMigrationSQLNotUTF8},
			wantLines: []string{"1_a.up.sql: migration: sql must be UTF-8"},
		},
		{
			name:     "形の誤りと重なりをまとめて返す",
			files:    map[string]string{"1_a.up.sql": "", "01_b.up.sql": "", "bad.sql": "", "2_c.up.sql": ""},
			wantErrs: []error{ErrFileName, domain.ErrMigrationVersionDuplicate},
			wantLines: []string{
				"01_b.up.sql, 1_a.up.sql" + dupErr,
				"bad.sql" + nameErr,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			_, err := NewReader().Read(t.Context(), dir)
			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("err = %v, want %v", err, want)
				}
			}

			got := relativeLines(t, dir, err)
			if !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}
		})
	}
}

func TestReaderReadUnreadable(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root は権限の無いファイルも読める")
	}

	const unreadable = ": migration: cannot read: "

	dir := writeFiles(t, map[string]string{
		"1_a.up.sql":        "",
		"2_b.up.sql":        "",
		"2_b.down.sql":      "",
		"locked/3_c.up.sql": "",
		"bad.sql":           "",
	})
	writeLinksIn(t, dir, map[string]string{
		"9_broken.up.sql":   "nowhere",
		"8_broken.down.sql": "nowhere",
		"gone":              "nowhere",
		"7_denied.up.sql":   "locked/3_c.up.sql",
	})
	chmod(t, filepath.Join(dir, "2_b.up.sql"), 0o000)
	chmod(t, filepath.Join(dir, "2_b.down.sql"), 0o000)
	chmod(t, filepath.Join(dir, "locked"), 0o000)

	_, err := NewReader().Read(t.Context(), dir)
	if !errors.Is(err, ErrUnreadable) || !errors.Is(err, ErrFileName) {
		t.Errorf("err = %v, want ErrUnreadable and ErrFileName", err)
	}

	want := []string{
		"2_b.up.sql" + unreadable + "permission denied",
		"7_denied.up.sql" + unreadable + "permission denied",
		"9_broken.up.sql" + unreadable + "no such file or directory",
		"bad.sql" + nameErr,
	}
	if got := relativeLines(t, dir, err); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReaderReadListOnlyDir(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root は権限の無いフォルダも辿れる")
	}

	dir := writeFiles(t, map[string]string{"1_a.up.sql": "", "2_b.up.sql": "", "README": ""})
	chmod(t, dir, 0o400)

	_, err := NewReader().Read(t.Context(), dir)

	ie, ok := errors.AsType[*domain.InvalidMigrationsError](err)
	if !ok {
		t.Fatalf("err = %v, want *domain.InvalidMigrationsError", err)
	}

	want := []string{dir + ": migration: cannot read: permission denied"}
	if got := ie.DiagnosticLines(); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReaderReadSymlink(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		links map[string]string
		want  []string
	}{
		{
			name:  "ファイルへのリンクを読む",
			files: map[string]string{"other/1_a.up.sql": "-- a\n"},
			links: map[string]string{"m/1_a.up.sql": "../other/1_a.up.sql"},
			want:  []string{migrationLine("1_a.up.sql", "1", "a", "a")},
		},
		{
			name:  "フォルダへのリンクは中を読まない",
			files: map[string]string{"m/1_a.up.sql": "", "other/2_b.up.sql": ""},
			links: map[string]string{"m/linked": "../other", "m/3_x.up.sql": "../other"},
			want:  []string{migrationLine("1_a.up.sql", "1", "a", "")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			writeFilesIn(t, base, tt.files)
			writeLinksIn(t, base, tt.links)

			dir := filepath.Join(base, "m")

			ms, err := NewReader().Read(t.Context(), dir)
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestReaderReadRoot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		root    func(t *testing.T, dir string) string
		want    int
		wantErr error
	}{
		{
			name: "フォルダへのシンボリックリンクはたどる",
			root: func(t *testing.T, dir string) string {
				t.Helper()

				return symlink(t, dir, filepath.Join(filepath.Dir(dir), "link"))
			},
			want: 1,
		},
		{
			name: "ファイルはフォルダでない",
			root: func(t *testing.T, dir string) string {
				t.Helper()

				return filepath.Join(dir, "1_a.up.sql")
			},
			wantErr: ErrNotDirectory,
		},
		{
			name: "ファイルへのシンボリックリンクはフォルダでない",
			root: func(t *testing.T, dir string) string {
				t.Helper()

				return symlink(t, filepath.Join(dir, "1_a.up.sql"), filepath.Join(filepath.Dir(dir), "1_link.up.sql"))
			},
			wantErr: ErrNotDirectory,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := filepath.Join(t.TempDir(), "m")
			writeFilesIn(t, dir, map[string]string{"1_a.up.sql": "", "1_a.down.sql": ""})

			ms, err := NewReader().Read(t.Context(), tt.root(t, dir))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if fe, ok := errors.AsType[*domain.FieldError](err); tt.wantErr != nil &&
				(!ok || fe.Field != domain.FieldMigrationsDir) {
				t.Errorf("err = %v, want *domain.FieldError of %s", err, domain.FieldMigrationsDir)
			}

			if ms.Len() != tt.want {
				t.Errorf("Len() = %d, want %d", ms.Len(), tt.want)
			}
		})
	}
}

func TestReaderReadRelativeRoot(t *testing.T) {
	t.Parallel()

	dir := writeFiles(t, map[string]string{"1_a.up.sql": "-- a\n"})

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	rel, err := filepath.Rel(cwd, dir)
	if err != nil {
		t.Fatal(err)
	}

	ms, err := NewReader().Read(t.Context(), rel)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	want := []string{migrationLine("1_a.up.sql", "1", "a", "a")}
	if got := migrationLines(t, rel, ms); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReaderReadCanceled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
	}{
		{name: "ファイルのあるフォルダ", files: map[string]string{"1_a.up.sql": "", "2_b.up.sql": ""}},
		{name: "空のフォルダ", files: map[string]string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			ms, err := NewReader().Read(ctx, dir)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want context.Canceled", err)
			}

			if ms.Len() != 0 {
				t.Errorf("Len() = %d, want 0", ms.Len())
			}
		})
	}
}

func TestReaderReadMissingDir(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "none")

	_, err := NewReader().Read(t.Context(), dir)
	if !errors.Is(err, fs.ErrNotExist) || !errors.Is(err, ErrUnreadable) {
		t.Errorf("err = %v, want fs.ErrNotExist and ErrUnreadable", err)
	}

	fe, ok := errors.AsType[*domain.FieldError](err)
	if !ok || fe.Field != domain.FieldMigrationsDir {
		t.Fatalf("err = %v, want *domain.FieldError of %s", err, domain.FieldMigrationsDir)
	}

	if want := "migrations.dir: " + dir + ": migration: cannot read: no such file or directory"; fe.Error() != want {
		t.Errorf("Error() = %q, want %q", fe.Error(), want)
	}
}

func migrationLines(t *testing.T, dir string, ms domain.Migrations) []string {
	t.Helper()

	lines := []string{}
	for _, m := range ms.All() {
		lines = append(
			lines,
			migrationLine(relPath(t, dir, m.File()), m.Version().String(), m.Name(), m.Description()),
		)
	}

	return lines
}

func migrationLine(file, version, name, description string) string {
	return fmt.Sprintf("%s %s %s %q", file, version, name, description)
}

func relativeLines(t *testing.T, dir string, err error) []string {
	t.Helper()

	ie, ok := errors.AsType[*domain.InvalidMigrationsError](err)
	if !ok {
		t.Fatalf("err = %v, want *domain.InvalidMigrationsError", err)
	}

	lines := make([]string, 0, len(ie.Errors))
	for _, line := range ie.DiagnosticLines() {
		lines = append(lines, strings.ReplaceAll(line, dir+string(filepath.Separator), ""))
	}

	return lines
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	writeFilesIn(t, dir, files)

	return dir
}

func writeFilesIn(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func writeLinksIn(t *testing.T, dir string, links map[string]string) {
	t.Helper()

	for link, target := range links {
		path := filepath.Join(dir, filepath.FromSlash(link))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		symlink(t, filepath.FromSlash(target), path)
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(path, info.Mode().Perm()); err != nil {
			t.Error(err)
		}
	})
}

func symlink(t *testing.T, target, link string) string {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	return link
}

func relPath(t *testing.T, dir, path string) string {
	t.Helper()

	rel, err := filepath.Rel(dir, path)
	if err != nil {
		t.Fatal(err)
	}

	return filepath.ToSlash(rel)
}
