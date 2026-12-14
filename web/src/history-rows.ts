// 変更履歴（#32）の、版の変更 1 つを 1 行にする決まり。変更の種類と並びは Go の domain.ChangeKind・SchemaDiff.Changes が決め、
// ここでは種類ごとの印・名前と、前後の値を出すかだけを決める。

import type { ChangeKind, HistoryChange, HistoryData, HistoryDataKind } from "./page-data";
import { label } from "./table-label";

// Tone は、行の札の色。added は追加、dropped は削除、changed は変更、data はデータの変更。
export type Tone = "added" | "dropped" | "changed" | "data";

// HistoryRow は、変更履歴の 1 行。badge は札（「+ テーブル追加」など）、target は変わったもの、values は前後の値
// （出さない種類では null）、note は後ろに添える薄い字（「4 行」など。無ければ空）。
export type HistoryRow = {
  tone: Tone;
  badge: string;
  target: string;
  values: { before: string; after: string } | null;
  note: string;
};

type Kind = { tone: Exclude<Tone, "data">; text: string; values: boolean };

const added = (text: string): Kind => ({ tone: "added", text, values: false });
const dropped = (text: string): Kind => ({ tone: "dropped", text, values: false });
const changed = (text: string, values = false): Kind => ({ tone: "changed", text, values });

// kinds は、変更の種類ごとの札の名前と、前後の値を出すか。前後の値は、短い値（名前・型・コメント・版など）だけを出し、
// 定義（関数・ビュー・制約・索引・トリガー）は長いので出さない。
const kinds: Record<ChangeKind, Kind> = {
  table_added: added("テーブル追加"),
  table_dropped: dropped("テーブル削除"),
  table_comment_changed: changed("コメント変更", true),
  view_definition_changed: changed("ビューの定義変更"),
  table_collation_changed: changed("照合順序変更", true),
  table_persistence_changed: changed("ログの有無変更", true),
  table_partitioning_changed: changed("パーティションの分け方変更"),
  partition_added: added("パーティション追加"),
  partition_dropped: dropped("パーティション削除"),
  partition_changed: changed("パーティションの範囲変更"),
  partition_attached: { ...added("親のパーティション追加"), values: true },
  partition_detached: { ...dropped("親のパーティション削除"), values: true },
  inheritance_added: { ...added("継承する親追加"), values: true },
  inheritance_dropped: { ...dropped("継承する親削除"), values: true },
  column_added: added("列追加"),
  column_dropped: dropped("列削除"),
  column_renamed: changed("名前変更", true),
  column_type_changed: changed("型変更", true),
  column_not_null_changed: changed("NULL 変更", true),
  column_default_changed: changed("既定値変更", true),
  column_comment_changed: changed("コメント変更", true),
  column_collation_changed: changed("照合順序変更", true),
  column_generation_changed: changed("生成列変更"),
  column_extra_changed: changed("属性変更", true),
  constraint_added: added("制約追加"),
  constraint_dropped: dropped("制約削除"),
  constraint_changed: changed("制約変更"),
  index_added: added("索引追加"),
  index_dropped: dropped("索引削除"),
  index_changed: changed("索引変更"),
  trigger_added: added("トリガー追加"),
  trigger_dropped: dropped("トリガー削除"),
  trigger_changed: changed("トリガー変更"),
  trigger_state_changed: changed("トリガーの有効変更", true),
  enum_added: added("列挙型追加"),
  enum_dropped: dropped("列挙型削除"),
  enum_values_changed: changed("列挙型の値変更", true),
  sequence_added: added("シーケンス追加"),
  sequence_dropped: dropped("シーケンス削除"),
  sequence_changed: changed("シーケンス変更"),
  sequence_owner_changed: changed("シーケンスの持つ列変更", true),
  function_added: added("関数追加"),
  function_dropped: dropped("関数削除"),
  function_changed: changed("関数変更"),
  extension_added: added("拡張追加"),
  extension_dropped: dropped("拡張削除"),
  extension_changed: changed("拡張の版変更", true),
  extension_schema_changed: changed("拡張のスキーマ変更", true),
};

const marks: Record<Kind["tone"], string> = { added: "+", dropped: "−", changed: "~" };

// target は、変わったもの。テーブルに属すものは「<テーブル>.<名前>」、テーブルそのものはテーブル、属さないものは名前にする。
// 列の名前の変更は、前の名前で指す（後の名前は前後の値に出る）。
function target({ kind, schema, table, name, before }: HistoryChange): string {
  const own = kind === "column_renamed" ? before : name;
  if (table === "") {
    return own;
  }
  const tableLabel = label({ schema, name: table });
  return own === "" ? tableLabel : `${tableLabel}.${own}`;
}

export function changeRow(change: HistoryChange): HistoryRow {
  const kind = kinds[change.kind];
  return {
    tone: kind.tone,
    badge: `${marks[kind.tone]} ${kind.text}`,
    target: target(change),
    values: kind.values ? { before: change.before, after: change.after } : null,
    note: "",
  };
}

const dataNames: Record<HistoryDataKind, string> = {
  insert: "データ投入",
  update: "データ更新",
  delete: "データ削除",
  unknown: "データの変更",
};

// dataRow は、データの変更 1 つ。テーブルや行数が分からなければ、推し量らずに分からないと書く（#12）。
export function dataRow({ kind, schema, table, rows }: HistoryData): HistoryRow {
  return {
    tone: "data",
    badge: dataNames[kind],
    target: table === "" ? "テーブル不明" : label({ schema, name: table }),
    values: null,
    note: rows === null ? "行数不明" : `${rows} 行`,
  };
}
