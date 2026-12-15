package usecase_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
	"github.com/yukihito-jokyu/erv-tool/internal/usecase"
)

func TestSQLFlowUsecaseCollectParts(t *testing.T) {
	t.Parallel()

	const sql = "SELECT a.id FROM a UNION ALL SELECT b.id FROM b"

	ids := func(t *testing.T, ids ...string) answer {
		t.Helper()

		return answer{res: queryResult(t, []string{"id"}, ids...)}
	}
	read := func(t *testing.T, ids ...string) answer {
		t.Helper()

		rows := make([]string, 0, len(ids))
		for _, id := range ids {
			rows = append(rows, id+"|NULL")
		}

		return answer{res: queryResult(t, []string{"id", "erv:end"}, rows...)}
	}
	// float4 は、列の型を float4 にした ids。
	float4 := func(t *testing.T, ids ...string) answer {
		t.Helper()

		res := queryResult(t, []string{"id"}, ids...)

		typed, err := domain.NewSQLTypedResult(res.Columns(), []string{"float4"}, res.Rows(), int64(len(ids)))
		if err != nil {
			t.Fatal(err)
		}

		return answer{res: typed}
	}

	tests := []struct {
		name    string
		answers func(t *testing.T) []answer
		// want は「段階の種類:行の数」を並べたもの。parts は、部分ごとの「種類 段階の種類:行の数 …」。
		want        string
		parts       []string
		cards       string
		wantUnsplit error
		wantQueries int
	}{
		{
			name: "腕を単独で流してから腕の段階を流し、最後に合わせる段階を流す",
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{
					ids(t, "1", "2"),
					ids(t, "1"), read(t, "1"), ids(t, "1"),
					ids(t, "2"), read(t, "2"), ids(t, "2"),
					ids(t, "1", "2"),
				}
			},
			want: "combine:2", parts: []string{"arm read:1 select:1", "arm read:1 select:1"},
			cards: "part:0 part:1 result:-1", wantQueries: 8,
		},
		{
			name: "腕の行を合わせたものが合わせる段階の行と違えば、1 段階にする",
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{
					ids(t, "1", "2"),
					ids(t, "5"), read(t, "5"), ids(t, "5"),
					ids(t, "2"), read(t, "2"), ids(t, "2"),
					ids(t, "1", "2"),
				}
			},
			want: "whole:2", wantUnsplit: domain.ErrSQLStageMismatch, wantQueries: 8,
		},
		{
			name: "腕を単独で流した列の型が、合わせた列の型と違えば、値が合っても 1 段階にする",
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{
					ids(t, "1", "2"),
					float4(t, "1"), read(t, "1"), ids(t, "1"),
					ids(t, "2"), read(t, "2"), ids(t, "2"),
					ids(t, "1", "2"),
				}
			},
			want: "whole:2", wantUnsplit: domain.ErrSQLStageMismatch, wantQueries: 8,
		},
		{
			name: "腕を単独で流した SQL を DB が断ったら、1 段階にする",
			answers: func(t *testing.T) []answer {
				t.Helper()

				return []answer{ids(t, "1", "2"), {err: errRejected}}
			},
			want: "whole:2", wantUnsplit: domain.ErrSQLQueryRejected, wantQueries: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runner := &fakeQueryRunner{answers: tt.answers(t)}

			out, err := usecase.NewSQLFlowUsecase(&fakeRowsWriter{}, runner).Collect(t.Context(), flowInput(t, sql))
			if err != nil {
				t.Fatal(err)
			}

			checkCollected(t, out, tt.want, "", tt.wantUnsplit)

			if got := describeParts(out.Parts); strings.Join(got, "|") != strings.Join(tt.parts, "|") {
				t.Errorf("parts = %q, want %q", got, tt.parts)
			}

			cards := describeCards(out.Stages[0].Cards)
			if cards != tt.cards || len(runner.queries) != tt.wantQueries || out.ResultRowCount == nil ||
				*out.ResultRowCount != 2 {
				t.Errorf("cards %q, queries %q, result rows %v", cards, runner.queries, out.ResultRowCount)
			}
		})
	}
}

func describeParts(parts []usecase.SQLFlowPartOutput) []string {
	var out []string

	for _, p := range parts {
		line := []string{p.Kind}
		for _, s := range p.Stages {
			line = append(line, fmt.Sprintf("%s:%d", s.Kind, len(s.Sets[0].Rows)))
		}

		out = append(out, strings.Join(line, " "))
	}

	return out
}

// describeCards は、カードを「種類:Source」にして並べる。1 段階にしたもの（カードの種類が result だけ）は空にする。
func describeCards(cards []usecase.SQLCardOutput) string {
	if len(cards) == 1 && cards[0].Kind == "result" {
		return ""
	}

	out := make([]string, 0, len(cards))
	for _, c := range cards {
		out = append(out, fmt.Sprintf("%s:%d", c.Kind, c.Source))
	}

	return strings.Join(out, " ")
}
