package migrationfs

import (
	"context"
	"errors"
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

const golangMigrateNameErr = ": migration: file name must be <version>_<name>.up.sql or <version>_<name>.down.<ext>"

func TestGolangMigrateReaderRead(t *testing.T) {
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

			ms, err := NewGolangMigrateReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestGolangMigrateReaderReadInvalid(t *testing.T) {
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
			wantErrs: []error{ErrGolangMigrateFileName},
			wantLines: []string{
				"2_x.sql" + golangMigrateNameErr,
				"3-x.up.sql" + golangMigrateNameErr,
				"4_x.UP.sql" + golangMigrateNameErr,
				"5_x.up.SQL" + golangMigrateNameErr,
				"6_x.up.txt" + golangMigrateNameErr,
				"7_x.up.sql.bak" + golangMigrateNameErr,
				"V8__flyway.sql" + golangMigrateNameErr,
				"create.sql" + golangMigrateNameErr,
				"x.up.sql" + golangMigrateNameErr,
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
			wantErrs:  []error{ErrGolangMigrateFileName},
			wantLines: []string{`"x\n1_looks_fine.up.sql"` + golangMigrateNameErr},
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
			wantErrs: []error{ErrGolangMigrateFileName, domain.ErrMigrationVersionDuplicate},
			wantLines: []string{
				"01_b.up.sql, 1_a.up.sql" + dupErr,
				"bad.sql" + golangMigrateNameErr,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			_, err := NewGolangMigrateReader().Read(t.Context(), source(dir, domain.DialectPostgres))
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

func TestGolangMigrateReaderReadUnreadable(t *testing.T) {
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

	_, err := NewGolangMigrateReader().Read(t.Context(), source(dir, domain.DialectPostgres))
	if !errors.Is(err, ErrUnreadable) || !errors.Is(err, ErrGolangMigrateFileName) {
		t.Errorf("err = %v, want ErrUnreadable and ErrGolangMigrateFileName", err)
	}

	want := []string{
		"2_b.up.sql" + unreadable + "permission denied",
		"7_denied.up.sql" + unreadable + "permission denied",
		"9_broken.up.sql" + unreadable + "no such file or directory",
		"bad.sql" + golangMigrateNameErr,
	}
	if got := relativeLines(t, dir, err); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGolangMigrateReaderReadListOnlyDir(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root は権限の無いフォルダも辿れる")
	}

	dir := writeFiles(t, map[string]string{"1_a.up.sql": "", "2_b.up.sql": "", "README": ""})
	chmod(t, dir, 0o400)

	_, err := NewGolangMigrateReader().Read(t.Context(), source(dir, domain.DialectPostgres))

	ie, ok := errors.AsType[*domain.InvalidMigrationsError](err)
	if !ok {
		t.Fatalf("err = %v, want *domain.InvalidMigrationsError", err)
	}

	want := []string{dir + ": migration: cannot read: permission denied"}
	if got := ie.DiagnosticLines(); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGolangMigrateReaderReadSymlink(t *testing.T) {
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

			ms, err := NewGolangMigrateReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestGolangMigrateReaderReadRoot(t *testing.T) {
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

			ms, err := NewGolangMigrateReader().Read(t.Context(), source(tt.root(t, dir), domain.DialectPostgres))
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

func TestGolangMigrateReaderReadRelativeRoot(t *testing.T) {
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

	ms, err := NewGolangMigrateReader().Read(t.Context(), source(rel, domain.DialectPostgres))
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	want := []string{migrationLine("1_a.up.sql", "1", "a", "a")}
	if got := migrationLines(t, rel, ms); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGolangMigrateReaderReadCanceled(t *testing.T) {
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

			ms, err := NewGolangMigrateReader().Read(ctx, source(dir, domain.DialectPostgres))
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want context.Canceled", err)
			}

			if ms.Len() != 0 {
				t.Errorf("Len() = %d, want 0", ms.Len())
			}
		})
	}
}

func TestGolangMigrateReaderReadMissingDir(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "none")

	_, err := NewGolangMigrateReader().Read(t.Context(), source(dir, domain.DialectPostgres))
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
