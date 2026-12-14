package domain

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// RecordAction は、ER 図で選んだ関連の線から頼む、記録の操作（#30）。
type RecordAction string

const (
	// RecordConfirm は「確認済みにする」。
	RecordConfirm RecordAction = "confirm"
	// RecordExclude は「除外する」。
	RecordExclude RecordAction = "exclude"
)

// 頼めない操作があるときに、関連の詳細に出す文。
const (
	noteMultiColumn = "2 列以上の関連は、記録ファイルに書けません"
	noteNotInLast   = "最後の版にこの関連のテーブルか列が無いので、記録できません。記録は最後の版のスキーマと照らします"
	noteUnwritable  = "名前に記録ファイルに書けない字があるか、名前が長すぎるので、記録できません"
	noteForeignKey  = "最後の版に外部キーの制約があるので、除外にはできません"
	noteConfirmed   = "記録ファイルで確認済みにしてあります"
	noteExcluded    = "記録ファイルで除外にしてあります"
	noteInherited   = "親のテーブルの外部キーを写した関連なので、ここからは記録できません"
)

// noteFull は、記録ファイルの記録が上限に達していて、記録を足す下書きを頼めないときに出す文。
var noteFull = "記録ファイルの記録が上限の " + strconv.Itoa(MaxRelationRecords) + " 件に達しているので、記録を足せません"

// RecordRequest は、選んだ関連を確認済みか除外として記録するよう AI に頼む依頼文と、関連の記録ファイルに貼る下書き（#30）。
// 下書きは、貼ってから最後の版のスキーマと照らしても誤りにならないものだけを作る（根拠の reason は空で、書いてもらう）。
type RecordRequest struct {
	action RecordAction
	record RelationRecordParams
	from   TableName
	to     TableName
	// replaces は、同じ関連の記録（逆の状態）が記録ファイルに既にあり、足さずに置き換えてもらうか。
	replaces bool
	// inference と grounds は、依頼文に書く「erv の推定」と「確かめた根拠」（RelationDetail と同じもの）。
	inference string
	grounds   []string
}

// Action は、頼む操作を返す。
func (q RecordRequest) Action() RecordAction {
	return q.action
}

// Replaces は、同じ関連の記録が既にあり、下書きで置き換えてもらうかを返す。
func (q RecordRequest) Replaces() bool {
	return q.replaces
}

// Draft は、関連の記録ファイルの relations: の下に貼る下書きを返す（RelationRecordParams.Draft）。
func (q RecordRequest) Draft() string {
	return q.record.Draft()
}

// Text は、AI に貼る依頼文を返す。関連・erv の推定・確かめた根拠・頼みたいこと・記録ファイルの場所・書いてほしい根拠と、
// 下書きを並べる。名前は dialect の書き方で出す。
func (q RecordRequest) Text(dialect Dialect) string {
	from := q.from.Label(dialect) + "." + dialect.DisplayName(q.record.Column)
	to := q.to.Label(dialect) + "." + dialect.DisplayName(q.record.ReferencedColumn)

	grounds := "まだありません"
	if len(q.grounds) > 0 {
		grounds = strings.Join(q.grounds, "、")
	}

	want := from + " の値が " + to + " を指す（関連がある）ことを確かめ、確認済みとして記録する"
	reason := "関連があると言える根拠"
	current := RelationExcluded

	if q.action == RecordExclude {
		want = from + " が " + to + " を指していない（関連ではない）ことを確かめ、除外として記録する"
		reason = "関連ではないと言える根拠"
		current = RelationConfirmed
	}

	place := "erv build が読む設定ファイル（既定は erv.yaml）と同じフォルダにある " + RelationRecordsFile
	write := "確かめられたら、" + place + " の relations: の下に、次の下書きを足してください。" +
		"字下げは、ファイルにある項目に合わせてください。ファイルが無ければ、1 行目を relations: にして作ってください。"

	if q.replaces {
		write = "確かめられたら、" + place + " にあるこの関連の記録（今は state: " + string(current) +
			"）を、次の下書きに置き換えてください。同じ関連の記録を 2 つにすると、erv build が止まります。"
	}

	lines := []string{
		"erv の ER 図で選んだ関連を、コードを調べて確かめてください。",
		"",
		"- 関連: " + from + " → " + to,
		"- erv の推定: " + q.inference,
		"- 確かめた根拠: " + grounds,
		"- 頼みたいこと: " + want,
		"",
		write,
		"reason には、" + reason + "を書いてください。そう言えるコードの場所（ファイルと関数など）と、そこから分かることです。" +
			"reason が空のままでは、erv build が止まります。",
		"確かめられなかったときと、頼みたいことと違うと分かったときは、記録を書かずに、分かったことを教えてください。",
		"",
		"```yaml",
		strings.TrimSuffix(q.Draft(), "\n"),
		"```",
	}

	return strings.Join(lines, "\n") + "\n"
}

// Draft は、関連の記録 p を、関連の記録ファイルの relations: の下に貼る 1 項目の YAML にして返す。
// 値はすべて二重引用符で囲み、YAML の二重引用符の中の書き方で逃がすので、引用符・コロン・# や、null・true のような名前も
// 文字列のまま読める。Schema と ReferencedSchema は、空なら書かない。
func (p RelationRecordParams) Draft() string {
	values := map[string]string{
		RelationRecordKeySchema:           p.Schema,
		RelationRecordKeyTable:            p.Table,
		RelationRecordKeyColumn:           p.Column,
		RelationRecordKeyReferencedSchema: p.ReferencedSchema,
		RelationRecordKeyReferencedTable:  p.ReferencedTable,
		RelationRecordKeyReferencedColumn: p.ReferencedColumn,
		RelationRecordKeyState:            p.State,
		RelationRecordKeyReason:           p.Reason,
	}

	var b strings.Builder

	prefix := "  - "

	for _, key := range RelationRecordKeys {
		v := values[key]
		if v == "" && (key == RelationRecordKeySchema || key == RelationRecordKeyReferencedSchema) {
			continue
		}

		b.WriteString(prefix + key + ": " + strconv.Quote(v) + "\n")

		prefix = "    "
	}

	return b.String()
}

// recordRequests は、版の関連 r を記録するよう頼む依頼と、頼めない操作のわけを返す。last は最後の版のスキーマ、
// pinned は最後の版に合わせた記録、count は記録ファイルにある記録の数。下書きは、記録ファイルの読み手と同じ検証
// （NewRelationRecords の件数と項目、最後の版との Check）に通るものだけを作る。同じ関連の記録が既にあれば、逆の状態にだけ、
// 置き換える下書きを作る。置き換えは件数が増えないので、記録が上限に達していても頼める。
func recordRequests(r Relation, last Schema, pinned []resolvedRecord, count int) ([]RecordRequest, []string) {
	if len(r.columns) != 1 || len(r.referencedColumns) != 1 {
		return nil, []string{noteMultiColumn}
	}

	p := RelationRecordParams{
		Schema: r.table.namespace, Table: r.table.name, Column: r.columns[0],
		ReferencedSchema: r.referencedTable.namespace, ReferencedTable: r.referencedTable.name,
		ReferencedColumn: r.referencedColumns[0],
	}

	names := []string{p.Schema, p.Table, p.Column, p.ReferencedSchema, p.ReferencedTable, p.ReferencedColumn}
	for _, name := range names {
		if !utf8.ValidString(name) {
			return nil, []string{noteUnwritable}
		}
	}

	key := [4]string{r.table.Key(), p.Column, r.referencedTable.Key(), p.ReferencedColumn}
	existing := RelationState("")

	if i := slices.IndexFunc(pinned, func(rec resolvedRecord) bool { return rec.key() == key }); i >= 0 {
		existing = pinned[i].state
	}

	var (
		out   []RecordRequest
		notes []string
		// full は、記録を足す下書きが、記録ファイルの記録の数を上限より多くするか。blocked は、そのために頼めない操作があったか。
		full    = existing == "" && checkRelationRecordsCount(count+1) != nil
		blocked bool
	)

	for _, action := range []RecordAction{RecordConfirm, RecordExclude} {
		state := RelationConfirmed
		if action == RecordExclude {
			state = RelationExcluded
		}

		p.State = string(state)
		p.Reason = "-"

		records, err := NewRelationRecords([]RelationRecordParams{p})
		if err != nil {
			return nil, []string{noteUnwritable}
		}

		err = records.Check(last)

		switch {
		case errors.Is(err, ErrRelationRecordExcludedForeignKey):
			notes = append(notes, noteForeignKey)

			continue

		case err != nil:
			return nil, []string{noteNotInLast}

		case existing == state:
			notes = append(notes, recordedNote(state))

			continue

		case full:
			blocked = true

			continue
		}

		p.Reason = ""
		out = append(out, RecordRequest{
			action: action, record: p, from: r.table, to: r.referencedTable, replaces: existing != "",
		})
	}

	if blocked {
		notes = append(notes, noteFull)
	}

	return out, notes
}

// recordedNote は、同じ状態の記録が既にあるときの文を返す。
func recordedNote(state RelationState) string {
	if state == RelationExcluded {
		return noteExcluded
	}

	return noteConfirmed
}
