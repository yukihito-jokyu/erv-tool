package usecase

import (
	"context"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

// SettingReader は erv build の設定ファイルを読む。
type SettingReader interface {
	Read(ctx context.Context, path string) (domain.BuildSetting, error)
}

// SiteWriter はサイトを書き出す。
type SiteWriter interface {
	Write(ctx context.Context, outputPath string) error
}

// MigrationReader はマイグレーションのフォルダを読み、版の順に並べて返す。
type MigrationReader interface {
	Read(ctx context.Context, dir string) (domain.Migrations, error)
}
