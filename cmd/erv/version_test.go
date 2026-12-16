package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVersionFlagOfBuiltBinary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ldflags string
		want    string
	}{
		{name: "リリースのビルドは -ldflags で入れた版を出す", ldflags: "-X main.version=v1.2.3", want: "erv v1.2.3\n"},
		{name: "版の情報が無いビルドは devel を出す", want: "erv devel\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			bin := filepath.Join(t.TempDir(), "erv")
			//nolint:gosec // G204: テストの表が決めた -ldflags で go build を動かすだけで、シェルを通さない
			build := exec.Command("go", "build", "-buildvcs=false", "-ldflags", tt.ldflags, "-o", bin, ".")
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v: %s", err, out)
			}

			got, err := exec.Command(bin, "--version").Output()
			if err != nil {
				t.Fatalf("erv --version: %v", err)
			}

			if string(got) != tt.want {
				t.Errorf("erv --version = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestChooseVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		ldflagsVersion   string
		buildInfoVersion string
		want             string
	}{
		{name: "-ldflags の版をビルド情報より先に使う", ldflagsVersion: "v1.2.3", buildInfoVersion: "v1.2.2", want: "v1.2.3"},
		{name: "go install …@vX の版を使う", buildInfoVersion: "v1.2.3", want: "v1.2.3"},
		{
			name:             "手元の go build で Go が刻んだ疑似版を使う",
			buildInfoVersion: "v0.0.0-20261210000000-0123456789ab+dirty",
			want:             "v0.0.0-20261210000000-0123456789ab+dirty",
		},
		{name: "ビルド情報が (devel) なら devel", buildInfoVersion: "(devel)", want: "devel"},
		{name: "ビルド情報が無ければ devel", want: "devel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := chooseVersion(tt.ldflagsVersion, tt.buildInfoVersion); got != tt.want {
				t.Errorf("chooseVersion(%q, %q) = %q, want %q", tt.ldflagsVersion, tt.buildInfoVersion, got, tt.want)
			}
		})
	}
}
