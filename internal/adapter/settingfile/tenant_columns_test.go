package settingfile

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestReaderReadTenantColumns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		yaml string
		want bool
	}{
		{name: "書いた", yaml: validYAML + "tenantColumns: [tenant_id, \"*_tenant_id\"]\n", want: true},
		{name: "項目が無い", yaml: validYAML, want: false},
		{name: "null", yaml: validYAML + "tenantColumns:\n", want: false},
		{name: "空の列", yaml: validYAML + "tenantColumns: []\n", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), tt.yaml))
			if err != nil {
				t.Fatalf("err = %v", err)
			}

			if got.TenantColumns().Any() != tt.want {
				t.Errorf("TenantColumns().Any() = %v, want %v", got.TenantColumns().Any(), tt.want)
			}
		})
	}
}

func TestReaderReadTenantColumnsInvalid(t *testing.T) {
	t.Parallel()

	const head = validYAML + "tenantColumns:"

	tests := []struct {
		name      string
		yaml      string
		wantLines []string
		wantErrs  []error
	}{
		{
			name:      "列でない",
			yaml:      head + " tenant_id\n",
			wantLines: []string{"erv.yaml:9:16: tenantColumns: must be a sequence"},
			wantErrs:  []error{ErrNotSequence},
		},
		{
			name: "項目の誤り",
			yaml: head + "\n  - 1\n  - \"\"\n  - \"tenant\\u200bid\"\n",
			wantLines: []string{
				"erv.yaml:10:5: tenantColumns[0]: must be a string; quote it like \"1\"",
				"erv.yaml:11:5: tenantColumns[1]: is required",
				"erv.yaml:12:5: tenantColumns[2]: must not contain control or invisible characters",
			},
			wantErrs: []error{ErrNotString, domain.ErrSettingValueRequired, domain.ErrColumnPatternHasControlChar},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			_, err := NewReader().Read(t.Context(), writeFile(t, dir, tt.yaml))

			if got := diagnosticLines(t, err, dir); !slices.Equal(got, tt.wantLines) {
				t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
			}

			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("errors.Is(err, %v) = false", want)
				}
			}
		})
	}
}
