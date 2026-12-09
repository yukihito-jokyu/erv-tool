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

// MigrationSource は、MigrationReader が読むマイグレーションの元。
type MigrationSource struct {
	// Dir はマイグレーションのフォルダ。宣言型（declarative）では、git を動かすフォルダ。
	Dir string
	// Paths は、宣言型のスキーマのパス（Dir からの相対パス）。ほかの形式では空。
	Paths []string
	// Dialect は流す先の DB の種類。形式が DB ごとに流すものを選ぶとき（Liquibase の dbms）と、
	// 形式の設定の DB の種類と食い違わないか確かめるとき（Prisma の migration_lock.toml）に使う。
	Dialect domain.Dialect
}

// MigrationReader はマイグレーションを読み、版の順に並べて返す。
type MigrationReader interface {
	Read(ctx context.Context, src MigrationSource) (domain.Migrations, error)
}
