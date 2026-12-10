package domain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/yukihito-jokyu/erv-tool/internal/domain"
)

func TestNewSnapshot(t *testing.T) {
	t.Parallel()

	schema, err := domain.NewSchema(domain.SchemaParams{Tables: []domain.TableParams{{
		Namespace: "public", Name: "users", Kind: domain.TableKindTable,
		Columns: []domain.ColumnParams{{Number: 1, Name: "id", Type: "integer"}},
	}}})
	if err != nil {
		t.Fatalf("NewSchema: %v", err)
	}

	tests := []struct {
		name        string
		version     domain.MigrationVersion
		wantVersion string
		wantTables  int
		wantErr     error
	}{
		{name: "版とスキーマを持つ", version: mustVersion(t, "1_0_15"), wantVersion: "1.0.15", wantTables: 1},
		{name: "版がゼロ値なら誤り", wantErr: domain.ErrSnapshotVersionRequired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewSnapshot(tt.version, schema)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if got.Version().String() != tt.wantVersion || len(got.Schema().Tables()) != tt.wantTables {
				t.Errorf("snapshot = %s with %d tables, want %s with %d",
					got.Version(), len(got.Schema().Tables()), tt.wantVersion, tt.wantTables)
			}
		})
	}
}

func TestNewSnapshots(t *testing.T) {
	t.Parallel()

	snap := func(version string) domain.Snapshot {
		s, err := domain.NewSnapshot(mustVersion(t, version), domain.Schema{})
		if err != nil {
			t.Fatalf("NewSnapshot: %v", err)
		}

		return s
	}

	tests := []struct {
		name    string
		items   []domain.Snapshot
		want    []string
		wantErr error
	}{
		{name: "空", want: []string{}},
		{
			name:  "版の順に並ぶ",
			items: []domain.Snapshot{snap("1.0.9"), snap("1.0.10"), snap("2")},
			want:  []string{"1.0.9", "1.0.10", "2"},
		},
		{
			name: "版の順でなければ誤り", items: []domain.Snapshot{snap("1.0.10"), snap("1.0.9")},
			wantErr: domain.ErrSnapshotVersionOrder,
		},
		{
			name: "同じ版が2つあれば誤り", items: []domain.Snapshot{snap("1"), snap("1.0")},
			wantErr: domain.ErrSnapshotVersionOrder,
		},
		{
			name: "ゼロ値があれば誤り", items: []domain.Snapshot{snap("1"), {}},
			wantErr: domain.ErrSnapshotVersionRequired,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.NewSnapshots(tt.items)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			versions := make([]string, 0, got.Len())
			for _, s := range got.All() {
				versions = append(versions, s.Version().String())
			}

			if tt.wantErr == nil && !slices.Equal(versions, tt.want) {
				t.Errorf("versions = %v, want %v", versions, tt.want)
			}
		})
	}
}
