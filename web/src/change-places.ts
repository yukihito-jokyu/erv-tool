// 版の説明のパネル（#20）で、スキーマの変更を種類ごとにどこへ出すか。種類の決まりは Go の domain.ChangeKind にある。

import type { Change, ChangeKind, DiagramTable } from "./page-data";

// Section は、テーブルのカードの中の見出し。並びはこの順。
export const sections = [
  "columnsAdded",
  "columnsDropped",
  "columnsRenamed",
  "columnTypes",
  "columnsChanged",
  "constraintsAdded",
  "constraintsDropped",
  "constraintsChanged",
  "indexesAdded",
  "indexesDropped",
  "indexesChanged",
  "table",
] as const;

export type Section = (typeof sections)[number];

export const sectionNames: Record<Section, string> = {
  columnsAdded: "追加した列",
  columnsDropped: "消した列",
  columnsRenamed: "名前を変えた列",
  columnTypes: "型を変えた列",
  columnsChanged: "そのほかを変えた列",
  constraintsAdded: "追加した制約",
  constraintsDropped: "消した制約",
  constraintsChanged: "変えた制約",
  indexesAdded: "追加した索引",
  indexesDropped: "消した索引",
  indexesChanged: "変えた索引",
  table: "テーブル",
};

// Group は、変えたテーブルのカードの札（「~ 列・索引の変更」）に並べる、変えたものの分け方。並びはこの順。
export const groups = ["列", "制約", "索引", "トリガー", "テーブル"] as const;

export type Group = (typeof groups)[number];

export type Mark = "+" | "−" | "~";

// Place は、変更 1 つの出し先。
//   - card：テーブルのカードの section の見出しの下。note は何を変えたか（「NULL」など）で、values なら前後の値も出す
//   - trigger：下の「関数・トリガー・拡張」に、テーブルの名前を付けて出す。カードの札にはトリガーとして数える
//   - object：下の「関数・トリガー・拡張」に出す。テーブルに属さない変更
//   - status：テーブルの追加と削除。カードの札で表す
export type Place =
  | { where: "card"; section: Section; group: Group; mark: Mark; note: string; values: boolean }
  | { where: "trigger"; mark: Mark; note: string; values: boolean }
  | { where: "object"; noun: string; mark: Mark; note: string; values: boolean }
  | { where: "status" };

function card(section: Section, group: Group, mark: Mark, note = ""): Place {
  return { where: "card", section, group, mark, note, values: false };
}

// cardValues は、前後の値も出すカードの変更の出し先。
function cardValues(section: Section, group: Group, mark: Mark, note = ""): Place {
  return { where: "card", section, group, mark, note, values: true };
}

function object(noun: string, mark: Mark, note = "", values = false): Place {
  return { where: "object", noun, mark, note, values };
}

export const places: Record<ChangeKind, Place> = {
  table_added: { where: "status" },
  table_dropped: { where: "status" },
  table_comment_changed: card("table", "テーブル", "~", "コメント"),
  view_definition_changed: card("table", "テーブル", "~", "ビューの定義"),
  table_collation_changed: cardValues("table", "テーブル", "~", "照合順序"),
  table_persistence_changed: cardValues("table", "テーブル", "~", "ログの有無"),
  table_partitioning_changed: card("table", "テーブル", "~", "パーティションの分け方"),
  partition_added: card("table", "テーブル", "+", "パーティション"),
  partition_dropped: card("table", "テーブル", "−", "パーティション"),
  partition_changed: card("table", "テーブル", "~", "パーティションの範囲"),
  partition_attached: cardValues("table", "テーブル", "+", "親のパーティション"),
  partition_detached: cardValues("table", "テーブル", "−", "親のパーティション"),
  inheritance_added: cardValues("table", "テーブル", "+", "継承する親"),
  inheritance_dropped: cardValues("table", "テーブル", "−", "継承する親"),
  column_added: card("columnsAdded", "列", "+"),
  column_dropped: card("columnsDropped", "列", "−"),
  column_renamed: cardValues("columnsRenamed", "列", "~", ""),
  column_type_changed: cardValues("columnTypes", "列", "~", ""),
  column_not_null_changed: cardValues("columnsChanged", "列", "~", "NULL"),
  column_default_changed: cardValues("columnsChanged", "列", "~", "既定値"),
  column_comment_changed: card("columnsChanged", "列", "~", "コメント"),
  column_collation_changed: cardValues("columnsChanged", "列", "~", "照合順序"),
  column_generation_changed: card("columnsChanged", "列", "~", "生成列"),
  column_extra_changed: cardValues("columnsChanged", "列", "~", "属性"),
  constraint_added: card("constraintsAdded", "制約", "+"),
  constraint_dropped: card("constraintsDropped", "制約", "−"),
  constraint_changed: card("constraintsChanged", "制約", "~", "定義"),
  index_added: card("indexesAdded", "索引", "+"),
  index_dropped: card("indexesDropped", "索引", "−"),
  index_changed: card("indexesChanged", "索引", "~", "定義"),
  trigger_added: { where: "trigger", mark: "+", note: "", values: false },
  trigger_dropped: { where: "trigger", mark: "−", note: "", values: false },
  trigger_changed: { where: "trigger", mark: "~", note: "定義", values: false },
  trigger_state_changed: { where: "trigger", mark: "~", note: "動くか", values: true },
  enum_added: object("列挙型", "+"),
  enum_dropped: object("列挙型", "−"),
  enum_values_changed: object("列挙型", "~", "値", true),
  sequence_added: object("シーケンス", "+"),
  sequence_dropped: object("シーケンス", "−"),
  sequence_changed: object("シーケンス", "~", "定義"),
  sequence_owner_changed: object("シーケンス", "~", "持つ列", true),
  function_added: object("関数", "+"),
  function_dropped: object("関数", "−"),
  function_changed: object("関数", "~", "定義"),
  extension_added: object("拡張", "+"),
  extension_dropped: object("拡張", "−"),
  extension_changed: object("拡張", "~", "版", true),
  extension_schema_changed: object("拡張", "~", "スキーマ", true),
};

// hasCard は、テーブルがパネルにカードを持つか。変わったテーブルと関わるだけのテーブルと、変わっていないテーブルにはカードが無い。
export function hasCard(table: DiagramTable): boolean {
  return table.status !== "neighbor" && table.status !== "unchanged";
}

// triggerChanges は、テーブルのトリガーの変更を返す。足したテーブルと消したテーブルのトリガーは、違いに出ないので、
// テーブルのトリガーを足したか消したものにする。
export function triggerChanges(table: DiagramTable): Change[] {
  if (table.status === "added" || table.status === "dropped") {
    const kind = table.status === "added" ? "trigger_added" : "trigger_dropped";
    return table.triggers.map(({ name, label }) => ({ kind, name, label, before: "", after: "" }));
  }
  return table.changes.filter((c) => places[c.kind].where === "trigger");
}

// CardSection は、カードの見出し 1 つと、その下の変更。
export type CardSection = { section: Section; changes: Change[] };

// cardSections は、テーブルの変更を、カードの見出しごとに並べる。見出しの無いものと変更の無い見出しは除く。
export function cardSections(table: DiagramTable): CardSection[] {
  return sections
    .map((section) => ({
      section,
      changes: table.changes.filter((c) => {
        const place = places[c.kind];
        return place.where === "card" && place.section === section;
      }),
    }))
    .filter((s) => s.changes.length > 0);
}

// changedGroups は、変えたテーブルの、変えたものの分け方を、groups の順に返す。
export function changedGroups(table: DiagramTable): Group[] {
  const found = new Set<Group>();
  for (const c of table.changes) {
    const place = places[c.kind];
    if (place.where === "card") {
      found.add(place.group);
    } else if (place.where === "trigger") {
      found.add("トリガー");
    }
  }
  return groups.filter((g) => found.has(g));
}
