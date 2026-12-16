package domain

import (
	"cmp"
	"slices"
)

// notInferred は、列名からその関連を推定していないときの「erv の推定」。推定できなかった列、別の先を推定した列、推定の対象で
// ない列（ビュー・パーティションの子・親から受け継いだ列）のどれでも言える文にする（#12）。
const notInferred = "列名からはこの関連を推定していません"

const groundsConstraint = "外部キーの制約 "

// RelationDetail は、ER 図で選んだ関連の線の右に出す詳細（#29）。状態と関連の数は線の state と多重度で出す。
type RelationDetail struct {
	inference   string
	grounds     []string
	since       MigrationVersion
	requests    []RecordRequest
	recordNotes []string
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

// Requests は、「確認済みにする」「除外する」で AI に頼む依頼を、確認済みにする、除外するの順に返す（#30）。
// 頼めない操作は含まない。
func (d RelationDetail) Requests() []RecordRequest {
	return slices.Clone(d.requests)
}

// RecordNotes は、頼めない操作のわけ（「最後の版に外部キーの制約があるので、除外にはできません」など）を返す。
func (d RelationDetail) RecordNotes() []string {
	return slices.Clone(d.recordNotes)
}

// Detail は、ER 図で選んだときに出す関連 r の詳細を返す。状態が確認済みか推定の関連に使う。
func (r Relation) Detail() RelationDetail {
	d := RelationDetail{
		inference: cmp.Or(r.Reason(), notInferred), since: r.since, recordNotes: slices.Clone(r.recordNotes),
	}

	if r.constraint != "" {
		d.grounds = append(d.grounds, groundsConstraint+r.constraint)
	}

	if r.evidence != "" {
		d.grounds = append(d.grounds, r.evidence)
	}

	for _, q := range r.requests {
		q.inference, q.grounds = d.inference, slices.Clone(d.grounds)
		d.requests = append(d.requests, q)
	}

	return d
}

// withDetails は、テーブル t の外部キー fks に、版の関連 relations のうち同じテーブルの同じ制約の関連の詳細を付けて返す。
// 版の関連に無い外部キー（パーティションの子が親から写したもの）は、制約だけを根拠にし、列を足した版を出さない。
// 推定の対象でない列なので、推定していないと言える。記録は親のテーブルの関連で使うので、ここからは頼まない。
func withDetails(t Table, fks []DiagramForeignKey, relations []Relation) []DiagramForeignKey {
	out := slices.Clone(fks)

	for i, fk := range out {
		if fk.dropped {
			continue
		}

		r := Relation{state: RelationConfirmed, constraint: fk.constraint.name, recordNotes: []string{noteInherited}}
		same := func(r Relation) bool { return r.table == t.name && r.constraint == fk.constraint.name }

		if j := slices.IndexFunc(relations, same); j >= 0 {
			r = relations[j]
		}

		out[i].detail, out[i].detailed = r.Detail(), true
	}

	return out
}
