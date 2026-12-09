package migrationfs

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrGolangMigrateFileName は、.sql のファイルの名前が golang-migrate の形に合わないか、up のファイルの拡張子が .sql でないことを表す。
var ErrGolangMigrateFileName = errors.New(
	"migration: file name must be <version>_<name>.up.sql or <version>_<name>.down.<ext>",
)

// golangMigrateNamePattern は golang-migrate のファイルの名前。golang-migrate の source.Regex（master a746b10）と同じ。
// RE2 の \d は [0-9] だけに当たる。1つ目が版、2つ目が名前、3つ目が向き、4つ目が拡張子。
var golangMigrateNamePattern = regexp.MustCompile(`^(\d+)_(.*)\.(down|up)\.(.*)$`)

// NewGolangMigrateReader は、golang-migrate 形式のマイグレーションのフォルダを読む Reader を作る。
// Read は dir の直下の <版>_<名前>.up.sql を読み、版の順に並べて返す。
// 名前の分け方は golang-migrate と同じで、版は最初の「_」の前の数、名前は向きの前まで（空でもよい）。
//   - golang-migrate と同じく、中のフォルダは読まない。シンボリックリンクはたどる
//   - <版>_<名前>.down.<拡張子> は開かない。down だけで up の無い版は並びに入れない
//   - 形に合わない .sql のファイル（.SQL など大文字を含む拡張子も）と、拡張子が .sql でない up のファイルは名前の誤りとして返す
//   - それ以外のファイル（README など）は読まない
func NewGolangMigrateReader() *Reader {
	return &Reader{format: format{
		candidate:      isGolangMigrateCandidate,
		parseName:      parseGolangMigrateName,
		descriptionSQL: wholeFile,
		statements:     wholeFileStatement,
	}}
}

func isGolangMigrateCandidate(name string) bool {
	fn, ok := matchGolangMigrateName(name)
	if ok {
		return fn.direction == "up"
	}

	return strings.EqualFold(filepath.Ext(name), ".sql")
}

func parseGolangMigrateName(name string) (fileName, bool, error) {
	fn, ok := matchGolangMigrateName(name)
	if !ok || fn.ext != "sql" {
		return fileName{}, false, ErrGolangMigrateFileName
	}

	return fileName{version: fn.version, name: fn.name}, true, nil
}

type golangMigrateName struct {
	version   string
	name      string
	direction string
	ext       string
}

func matchGolangMigrateName(name string) (golangMigrateName, bool) {
	m := golangMigrateNamePattern.FindStringSubmatch(name)
	if len(m) != golangMigrateNamePattern.NumSubexp()+1 {
		return golangMigrateName{}, false
	}

	return golangMigrateName{version: m[1], name: m[2], direction: m[3], ext: m[4]}, true
}
