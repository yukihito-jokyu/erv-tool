package domain

import "slices"

// Snapshot は、ある版のマイグレーションまでを流した後のスキーマ。版はマイグレーション（Migration）を指す。
type Snapshot struct {
	version MigrationVersion
	schema  Schema
}

// NewSnapshot は、version の版まで流した後のスキーマ schema を Snapshot にする。
// version が ParseMigrationVersion で作ったものでなければ（ゼロ値なら）ErrSnapshotVersionRequired を返す。
func NewSnapshot(version MigrationVersion, schema Schema) (Snapshot, error) {
	if version.text == "" {
		return Snapshot{}, ErrSnapshotVersionRequired
	}

	return Snapshot{version: version, schema: schema}, nil
}

// Version は版を返す。
func (s Snapshot) Version() MigrationVersion {
	return s.version
}

// Schema は、その版まで流した後のスキーマを返す。
func (s Snapshot) Schema() Schema {
	return s.schema
}

// Snapshots は、版の順に並んだスナップショット。同じ版は2つ無い。
type Snapshots struct {
	items []Snapshot
}

// NewSnapshots は、版の順に並んだ items を Snapshots にする。
// NewSnapshot で作っていないもの（ゼロ値）があれば ErrSnapshotVersionRequired を、
// 版が前のものより後でなければ ErrSnapshotVersionOrder を返す。並べ替えはしない。流した順と違えば誤りにするため。
func NewSnapshots(items []Snapshot) (Snapshots, error) {
	for i, s := range items {
		if s.version.text == "" {
			return Snapshots{}, ErrSnapshotVersionRequired
		}

		if i > 0 && items[i-1].version.Compare(s.version) >= 0 {
			return Snapshots{}, ErrSnapshotVersionOrder
		}
	}

	return Snapshots{items: slices.Clone(items)}, nil
}

// All は版の順に並んだスナップショットを返す。
func (s Snapshots) All() []Snapshot {
	return slices.Clone(s.items)
}

// Len はスナップショットの数を返す。
func (s Snapshots) Len() int {
	return len(s.items)
}
