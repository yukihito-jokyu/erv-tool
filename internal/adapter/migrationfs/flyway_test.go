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

func TestFlywayReaderRead(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{name: "空のフォルダ", files: map[string]string{}, want: []string{}},
		{
			name: "版の数の順に並べ、説明を取る",
			files: map[string]string{
				"V1_0_10__add_b.sql":   "-- b を足す。\nCREATE TABLE b (id int);\n",
				"V1_0_9__add_a.sql":    "-- a を足す。\n-- 2行目\nCREATE TABLE a (id int);\n",
				"V1_1__no_comment.sql": "SELECT 1;\n",
			},
			want: []string{
				migrationLine("V1_0_9__add_a.sql", "1.0.9", "add_a", "a を足す。\n2行目"),
				migrationLine("V1_0_10__add_b.sql", "1.0.10", "add_b", "b を足す。"),
				migrationLine("V1_1__no_comment.sql", "1.1", "no_comment", ""),
			},
		},
		{
			name: ".sql でないファイルは読まない",
			files: map[string]string{
				"V1__a.sql":     "-- a\n",
				"README.md":     "# migrations\n",
				"V2__b.sql.bak": "-- old\n",
				"notes":         "x",
			},
			want: []string{migrationLine("V1__a.sql", "1", "a", "a")},
		},
		{
			name:  "繰り返しの R__ は並びに入れない",
			files: map[string]string{"V1__a.sql": "", "R__views.sql": "-- view\n"},
			want:  []string{migrationLine("V1__a.sql", "1", "a", "")},
		},
		{
			name: "Flyway のコールバックは並びに入れない",
			files: map[string]string{
				"V1__a.sql":                  "",
				"afterMigrate.sql":           "",
				"afterMigrateApplied.sql":    "",
				"beforeEachMigrate__log.sql": "",
				"sub/beforeConnect__x.sql":   "",
			},
			want: []string{migrationLine("V1__a.sql", "1", "a", "")},
		},
		{
			name:  "フォルダの中のフォルダも読む",
			files: map[string]string{"V2__b.sql": "", "sub/V1__a.sql": ""},
			want: []string{
				migrationLine("sub/V1__a.sql", "1", "a", ""),
				migrationLine("V2__b.sql", "2", "b", ""),
			},
		},
		{
			name:  "隠しファイルと隠しフォルダは読まない",
			files: map[string]string{"V1__a.sql": "", ".V2__b.sql": "", ".git/V3__c.sql": "", ".hidden/x.sql": ""},
			want:  []string{migrationLine("V1__a.sql", "1", "a", "")},
		},
		{
			name:  "名前の無い版と繰り返し",
			files: map[string]string{"V2.sql": "", "V3__.sql": "", "R__.sql": "", "R.sql": ""},
			want:  []string{migrationLine("V2.sql", "2", "", ""), migrationLine("V3__.sql", "3", "", "")},
		},
		{
			name:  "名前の中の __ は名前に入れる",
			files: map[string]string{"V1__a__b.sql": ""},
			want:  []string{migrationLine("V1__a__b.sql", "1", "a__b", "")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			ms, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestFlywayReaderReadInvalid(t *testing.T) {
	t.Parallel()

	const (
		nameErr = ": migration: file name must be V<version>__<name>.sql or R__<name>.sql"
		dupErr  = ": migration: version is duplicated"
	)

	tests := []struct {
		name      string
		files     map[string]string
		wantErrs  []error
		wantLines []string
	}{
		{
			name: "形に合わない .sql",
			files: map[string]string{
				"V1__a.sql":          "",
				"create.sql":         "",
				"v2__lower.sql":      "",
				"Rx.sql":             "",
				"U1__undo.sql":       "",
				"V5__upper.SQL":      "",
				"AfterClean.sql":     "",
				"afterMigrate.SQL":   "",
				"afterMigrateX.sql":  "",
				"afterMigrate_x.sql": "",
			},
			wantErrs: []error{ErrFlywayFileName},
			wantLines: []string{
				"AfterClean.sql" + nameErr,
				"Rx.sql" + nameErr,
				"U1__undo.sql" + nameErr,
				"V5__upper.SQL" + nameErr,
				"afterMigrate.SQL" + nameErr,
				"afterMigrateX.sql" + nameErr,
				"afterMigrate_x.sql" + nameErr,
				"create.sql" + nameErr,
				"v2__lower.sql" + nameErr,
			},
		},
		{
			name:     "版が数でない",
			files:    map[string]string{"V1a__a.sql": "", "V__b.sql": "", "V4_a.sql": "", "V.sql": ""},
			wantErrs: []error{domain.ErrMigrationVersionInvalid},
			wantLines: []string{
				"V.sql: migration: version must be numbers separated by . or _",
				"V1a__a.sql: migration: version must be numbers separated by . or _",
				"V4_a.sql: migration: version must be numbers separated by . or _",
				"V__b.sql: migration: version must be numbers separated by . or _",
			},
		},
		{
			name:      "数として同じ版の重なり",
			files:     map[string]string{"V1_0_1__a.sql": "", "V1.0.1__b.sql": ""},
			wantErrs:  []error{domain.ErrMigrationVersionDuplicate},
			wantLines: []string{"V1.0.1__b.sql, V1_0_1__a.sql" + dupErr},
		},
		{
			name:      "ファイルの名前の改行で誤りの行が割れない",
			files:     map[string]string{"V1a__x\nV2__looks_fine.sql": ""},
			wantErrs:  []error{domain.ErrMigrationVersionInvalid},
			wantLines: []string{`"V1a__x\nV2__looks_fine.sql": migration: version must be numbers separated by . or _`},
		},
		{
			name:      "UTF-8 でないファイル",
			files:     map[string]string{"V1__a.sql": "-- \x82\xa0\n", "V2__b.sql": "-- b\n"},
			wantErrs:  []error{domain.ErrMigrationSQLNotUTF8},
			wantLines: []string{"V1__a.sql: migration: sql must be UTF-8"},
		},
		{
			name:     "形の誤りと重なりをまとめて返す",
			files:    map[string]string{"V1__a.sql": "", "V01__b.sql": "", "bad.sql": "", "V2__c.sql": ""},
			wantErrs: []error{ErrFlywayFileName, domain.ErrMigrationVersionDuplicate},
			wantLines: []string{
				"V01__b.sql, V1__a.sql" + dupErr,
				"bad.sql" + nameErr,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, tt.files)

			_, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectPostgres))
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

func TestFlywayReaderReadRelativeRootAndAbsoluteLink(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	writeFilesIn(t, base, map[string]string{"m/V1__a.sql": "", "other/V2__b.sql": ""})
	writeLinksIn(t, base, map[string]string{
		"m/loop": filepath.Join(base, "m"),
		"m/abs":  filepath.Join(base, "other"),
		"m/rel":  "../other",
	})

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	dir, err := filepath.Rel(cwd, filepath.Join(base, "m"))
	if err != nil {
		t.Fatal(err)
	}

	ms, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectPostgres))
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	want := []string{migrationLine("V1__a.sql", "1", "a", ""), migrationLine("abs/V2__b.sql", "2", "b", "")}
	if got := migrationLines(t, dir, ms); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFlywayReaderReadUnreadable(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root は権限の無いファイルも読める")
	}

	const unreadable = ": migration: cannot read: "

	dir := writeFiles(t, map[string]string{
		"V1__a.sql":        "",
		"V2__b.sql":        "",
		"locked/V3__c.sql": "",
		"bad.sql":          "",
		"listonly/README":  "",
		"listonly/V4.sql":  "",
		"listonly/sub/x":   "",
	})
	writeLinksIn(t, dir, map[string]string{
		"V9__broken.sql": "nowhere",
		"gone":           "nowhere",
		"V8__denied.sql": "locked/V3__c.sql",
	})
	chmod(t, filepath.Join(dir, "V2__b.sql"), 0o000)
	chmod(t, filepath.Join(dir, "locked"), 0o000)
	chmod(t, filepath.Join(dir, "listonly"), 0o400)

	_, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectPostgres))
	if !errors.Is(err, ErrUnreadable) || !errors.Is(err, ErrFlywayFileName) {
		t.Errorf("err = %v, want ErrUnreadable and ErrFlywayFileName", err)
	}

	want := []string{
		"V2__b.sql" + unreadable + "permission denied",
		"V8__denied.sql" + unreadable + "permission denied",
		"V9__broken.sql" + unreadable + "no such file or directory",
		"bad.sql: migration: file name must be V<version>__<name>.sql or R__<name>.sql",
		"gone" + unreadable + "no such file or directory",
		"listonly" + unreadable + "permission denied",
		"locked" + unreadable + "permission denied",
	}
	if got := relativeLines(t, dir, err); !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFlywayReaderReadSymlink(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		links map[string]string
		want  []string
	}{
		{
			name:  "フォルダへのリンクをたどる",
			files: map[string]string{"m/V1__a.sql": "", "other/V2__b.sql": ""},
			links: map[string]string{"m/linked": "../other"},
			want:  []string{migrationLine("V1__a.sql", "1", "a", ""), migrationLine("linked/V2__b.sql", "2", "b", "")},
		},
		{
			name:  "ファイルへのリンクを読む",
			files: map[string]string{"other/V1__a.sql": "-- a\n"},
			links: map[string]string{"m/V1__a.sql": "../other/V1__a.sql"},
			want:  []string{migrationLine("V1__a.sql", "1", "a", "a")},
		},
		{
			name:  "同じフォルダへのリンクは1回だけ読む",
			files: map[string]string{"m/V1__a.sql": "", "other/V2__b.sql": ""},
			links: map[string]string{"m/l1": "../other", "m/l2": "../other"},
			want:  []string{migrationLine("V1__a.sql", "1", "a", ""), migrationLine("l1/V2__b.sql", "2", "b", "")},
		},
		{
			name:  "上のフォルダへのリンクで回り続けない",
			files: map[string]string{"m/sub/V1__a.sql": ""},
			links: map[string]string{"m/sub/up": "..", "m/self": "."},
			want:  []string{migrationLine("sub/V1__a.sql", "1", "a", "")},
		},
		{
			name:  "隠しフォルダへのリンクは読まない",
			files: map[string]string{"m/V1__a.sql": "", "other/V2__b.sql": ""},
			links: map[string]string{"m/.linked": "../other"},
			want:  []string{migrationLine("V1__a.sql", "1", "a", "")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			writeFilesIn(t, base, tt.files)
			writeLinksIn(t, base, tt.links)

			dir := filepath.Join(base, "m")

			ms, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestFlywayReaderReadSameDirSpelledDifferently(t *testing.T) {
	t.Parallel()

	const (
		nfc = "\u30c7\u30fc\u30bf"       // データ（デ を1文字で書く）
		nfd = "\u30c6\u3099\u30fc\u30bf" // データ（テ と濁点に分けて書く）
	)

	tests := []struct {
		name  string
		files map[string]string
		links map[string]string
		root  string
		probe string
		want  []string
	}{
		{
			name:  "大文字と小文字の違うリンク",
			files: map[string]string{"m/sub/V1__a.sql": ""},
			links: map[string]string{"m/link": "SUB"},
			root:  "m",
			probe: "m/SUB",
			want:  []string{migrationLine("link/V1__a.sql", "1", "a", "")},
		},
		{
			name:  "大文字と小文字の違う migrations.dir と、戻るリンク",
			files: map[string]string{"m/V1__a.sql": ""},
			links: map[string]string{"m/back": "../m"},
			root:  "M",
			probe: "M",
			want:  []string{migrationLine("V1__a.sql", "1", "a", "")},
		},
		{
			name:  "NFC のフォルダへ NFD で書いたリンク",
			files: map[string]string{"m/" + nfc + "/V1__a.sql": ""},
			links: map[string]string{"m/link": nfd},
			root:  "m",
			probe: "m/" + nfd,
			want:  []string{migrationLine("link/V1__a.sql", "1", "a", "")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			writeFilesIn(t, base, tt.files)

			if _, err := os.Stat(filepath.Join(base, filepath.FromSlash(tt.probe))); err != nil {
				t.Skipf("この場所のファイルシステムは綴りの違いを同じ名前として扱わない: %v", err)
			}

			writeLinksIn(t, base, tt.links)

			dir := filepath.Join(base, tt.root)

			ms, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectPostgres))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got := migrationLines(t, dir, ms); !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestFlywayReaderReadRoot(t *testing.T) {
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

				return filepath.Join(dir, "V1__a.sql")
			},
			wantErr: ErrNotDirectory,
		},
		{
			name: "ファイルへのシンボリックリンクはフォルダでない",
			root: func(t *testing.T, dir string) string {
				t.Helper()

				return symlink(t, filepath.Join(dir, "V1__a.sql"), filepath.Join(filepath.Dir(dir), "V1__link.sql"))
			},
			wantErr: ErrNotDirectory,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := filepath.Join(t.TempDir(), "m")
			writeFilesIn(t, dir, map[string]string{"V1__a.sql": ""})

			ms, err := NewFlywayReader().Read(t.Context(), source(tt.root(t, dir), domain.DialectPostgres))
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

func TestFlywayReaderReadCanceled(t *testing.T) {
	t.Parallel()

	dir := writeFiles(t, map[string]string{"V1__a.sql": "", "sub/V2__b.sql": ""})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	ms, err := NewFlywayReader().Read(ctx, source(dir, domain.DialectPostgres))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}

	if ms.Len() != 0 {
		t.Errorf("Len() = %d, want 0", ms.Len())
	}
}

func TestFlywayReaderReadMissingDir(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "none")

	_, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectPostgres))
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

func TestFlywayReaderReadMySQLDelimiter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		sql       string
		want      []string
		wantLines []int
	}{
		{
			name:      "DELIMITER が無ければ、ファイルの全体を 1 つで流す",
			sql:       "CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n",
			want:      []string{"CREATE TABLE a (id int);\nCREATE TABLE b (id int);\n"},
			wantLines: []int{1},
		},
		{
			name: "DELIMITER の間は区切りで分ける",
			sql: "CREATE TABLE a (id int);\nDELIMITER //\nCREATE PROCEDURE p() BEGIN SELECT 1; END //\n" +
				"DELIMITER ;\nCALL p();\n",
			want: []string{
				"CREATE TABLE a (id int);\n",
				"CREATE PROCEDURE p() BEGIN SELECT 1; END ",
				"CALL p();\n",
			},
			wantLines: []int{1, 3, 5},
		},
		{
			name:      "DELIMITER の行だけなら、流す文が無い",
			sql:       "DELIMITER //\n\nDELIMITER ;\n",
			want:      nil,
			wantLines: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := writeFiles(t, map[string]string{"V1__a.sql": tt.sql})

			ms, err := NewFlywayReader().Read(t.Context(), source(dir, domain.DialectMySQL))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			m := ms.All()[0]
			if !slices.Equal(m.Statements(), tt.want) || !slices.Equal(m.StatementLines(), tt.wantLines) {
				t.Errorf(
					"statements = %q at %v, want %q at %v",
					m.Statements(),
					m.StatementLines(),
					tt.want,
					tt.wantLines,
				)
			}
		})
	}
}
