package domain

import (
	"cmp"
	"slices"
)

// notInferred は、列名からその関連を推定していないときの「erv の推定」。推定できなかった列、別の先を推定した列、推定の対象で
// ない列（ビュー・パーティションの子・親から受け継いだ列）のどれでも言える文にする（#12）。
const notInferred = "列名からはこの関連を推定していません"

// groundsConstraint は、外部キーの関連の「確かめた根拠」に出す、制約の前に付ける語。
const groundsConstraint = "外部キーの制約 "

// RelationDetail は、ER 図で選んだ関連の線の右に出す詳細（#29）。状態と関連の数は線の state と多重度で出す。
type RelationDetail struct {
	inference string
	grounds   []string
	since     MigrationVersion
}

// Inference は「erv の推定」を返す。列名から推定していれば推定の理由（Relation.Reason）、していなければそう書いた文。
func (d RelationDetail) Inference() string {
	return d.inference
}

// Grounds は「確かめた根拠」を返す。外部キーの制約と、関連の記録に書いた根拠の順。無ければ空（推定だけの関連）。
func (d RelationDetail) Grounds() []string {
	return slices.Clone(d.grounds)
}

// Since は、関連の列を足した版（Relation.Since）を返す。分からなければゼロ値（パーティションの子が親から写した外部キー）。
func (d RelationDetail) Since() MigrationVersion {
	return d.since
}

// Detail は、ER 図で選んだときに出す関連 r の詳細を返す。状態が確認済みか推定の関連に使う。
func (r Relation) Detail() RelationDetail {
	d := RelationDetail{inference: cmp.Or(r.Reason(), notInferred), since: r.since}

	if r.constraint != "" {
		d.grounds = append(d.grounds, groundsConstraint+r.constraint)
	}

	if r.evidence != "" {
		d.grounds = append(d.grounds, r.evidence)
	}

	return d
}

// withDetails は、テーブル t の外部キー fks に、版の関連 relations のうち同じテーブルの同じ制約の関連の詳細を付けて返す。
// 版の関連に無い外部キー（パーティションの子が親から写したもの）は、制約だけを根拠にし、列を足した版を出さない。
// 推定の対象でない列なので、推定していないと言える。
func withDetails(t Table, fks []DiagramForeignKey, relations []Relation) []DiagramForeignKey {
	out := slices.Clone(fks)

	for i, fk := range out {
		if fk.dropped {
			continue
		}

		r := Relation{state: RelationConfirmed, constraint: fk.constraint.name}
		same := func(r Relation) bool { return r.table == t.name && r.constraint == fk.constraint.name }

		if j := slices.IndexFunc(relations, same); j >= 0 {
			r = relations[j]
		}

		out[i].detail, out[i].detailed = r.Detail(), true
	}

	return out
}
