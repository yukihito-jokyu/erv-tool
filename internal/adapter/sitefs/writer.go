// Package sitefs は、書き出すサイトをファイルとして置く。
package sitefs

import (
	"context"
	"fmt"
	"os"

	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

// dirPerm は作るフォルダの権限。
const dirPerm = 0o750

var _ usecase.SiteWriter = (*Writer)(nil)

// Writer はサイトを書き出す。今は出力先のフォルダを作るだけ。
type Writer struct{}

// NewWriter は Writer を作る。
func NewWriter() *Writer {
	return &Writer{}
}

// Write は outputPath のフォルダを作る。既にあれば何もしない。
func (*Writer) Write(_ context.Context, outputPath string) error {
	if err := os.MkdirAll(outputPath, dirPerm); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	return nil
}
