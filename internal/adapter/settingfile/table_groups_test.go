package settingfile

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

const tableGroupYAML = validYAML + `groups:
  - name: 取引先
    tables: [customers, contacts]
  - name: 注文と請求
    tables:
      - orders
      - "order_*"
`

func TestReaderReadTableGroups(t *testing.T) {
	t.Parallel()

	got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), tableGroupYAML))
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	var names []string
	for _, g := range got.TableGroups() {
		names = append(names, g.Name())
	}

	if want := []string{"取引先", "注文と請求"}; !slices.Equal(names, want) {
		t.Errorf("TableGroups() names = %v, want %v", names, want)
	}
}

func TestReaderReadTableGroupsNone(t *testing.T) {
	t.Parallel()

	for _, yaml := range []string{validYAML, validYAML + "groups:\n", validYAML + "groups: []\n"} {
		got, err := NewReader().Read(t.Context(), writeFile(t, t.TempDir(), yaml))
		if err != nil {
			t.Fatalf("err = %v", err)
		}

		if len(got.TableGroups()) != 0 {
			t.Errorf("TableGroups() = %v, want none", got.TableGroups())
		}
	}
}

func TestReaderReadTableGroupsInvalid(t *testing.T) {
	t.Parallel()

	const head = validYAML + "groups:\n"

	tests := []struct {
		name      string
		yaml      string
		wantLines []string
		wantErrs  []error
	}{
		{
			name:      "列でない",
			yaml:      head + "  name: a\n",
			wantLines: []string{"erv.yaml:10:3: groups: must be a sequence"},
			wantErrs:  []error{ErrNotSequence},
		},
		{
			name: "項目が項目の並びでなければ、後ろの項目の番号をずらさない",
			yaml: head + "  - a\n  - name: b\n    tables: []\n",
			wantLines: []string{
				"erv.yaml:10:5: groups[0]: must be a mapping",
				"erv.yaml:12:13: groups[1].tables: is required",
			},
			wantErrs: []error{ErrNotMapping, domain.ErrSettingValueRequired},
		},
		{
			name: "欠けた項目は列の項目の場所で返し、知らない項目は誤り",
			yaml: head + "  - schema: app\n",
			wantLines: []string{
				"erv.yaml:10:5: groups[0].name: is required",
				"erv.yaml:10:5: groups[0].schema: unknown field",
				"erv.yaml:10:5: groups[0].tables: is required",
			},
			wantErrs: []error{domain.ErrSettingValueRequired, ErrUnknownField},
		},
		{
			name: "型の誤り",
			yaml: head + "  - name: [a]\n    tables: orders\n  - name: b\n    tables: [1, \"\"]\n",
			wantLines: []string{
				"erv.yaml:10:11: groups[0].name: must be a string",
				"erv.yaml:11:13: groups[0].tables: must be a sequence",
				"erv.yaml:13:14: groups[1].tables[0]: must be a string; quote it like \"1\"",
				"erv.yaml:13:17: groups[1].tables[1]: is required",
			},
			wantErrs: []error{ErrNotString, ErrNotSequence, domain.ErrSettingValueRequired},
		},
		{
			name: "名前の重なりと、未分類の名前",
			yaml: head + "  - {name: a, tables: [t]}\n  - {name: a, tables: [u]}\n  - {name: 未分類, tables: [v]}\n",
			wantLines: []string{
				"erv.yaml:11:12: groups[1].name: must be unique among groups",
				"erv.yaml:12:12: groups[2].name: must not be 未分類, the group of tables in no group",
			},
			wantErrs: []error{domain.ErrTableGroupNameDuplicate, domain.ErrTableGroupNameReserved},
		},
		{
			name:      "別名",
			yaml:      head + "  - &g {name: a, tables: [t]}\n  - *g\n",
			wantLines: []string{"erv.yaml:11:5: groups[1]: aliases are not allowed"},
			wantErrs:  []error{ErrAlias},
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
