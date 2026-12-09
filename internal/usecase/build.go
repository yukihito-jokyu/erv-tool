package usecase

import (
	"context"
	"fmt"
)

// BuildInput は erv build に渡す値。
type BuildInput struct {
	ConfigPath string
}

// BuildOutput は erv build の結果。
type BuildOutput struct {
	OutputPath string
}

// BuildUsecase は設定を読み、サイトを書き出す。
type BuildUsecase struct {
	reader SettingReader
	writer SiteWriter
}

// NewBuildUsecase は BuildUsecase を作る。
func NewBuildUsecase(reader SettingReader, writer SiteWriter) *BuildUsecase {
	return &BuildUsecase{reader: reader, writer: writer}
}

// Build は設定を読み、サイトを書き出す。
func (u *BuildUsecase) Build(ctx context.Context, in BuildInput) (BuildOutput, error) {
	setting, err := u.reader.Read(ctx, in.ConfigPath)
	if err != nil {
		return BuildOutput{}, fmt.Errorf("read setting: %w", err)
	}

	if err := u.writer.Write(ctx, setting.OutputPath()); err != nil {
		return BuildOutput{}, fmt.Errorf("write site: %w", err)
	}

	return BuildOutput{OutputPath: setting.OutputPath()}, nil
}
