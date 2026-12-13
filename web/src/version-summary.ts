import type { DataSummary, VersionSummary } from "./page-data";

// dataNames は、行の変わり方の名前。図の札と版の一覧の要約で同じ名前を使う。
export const dataNames: Record<DataSummary, string> = {
  "": "",
  insert: "データ投入",
  update: "データ更新",
  unknown: "データの変更",
};

// summaryText は、版の一覧に出す版の要約の文（#19）。どの変わり方にするかは Go の domain.NewVersionSummary が決め、
// ここでは文にするだけにする。スキーマとデータの両方が変わった版は「・」でつなぐ。どちらも変わらなければ「変更なし」。
export function summaryText({ schema, tables, data }: VersionSummary): string {
  const schemaText = {
    "": "",
    tablesAdded: `+${tables} テーブル`,
    tablesDropped: `−${tables} テーブル`,
    indexes: "索引の変更",
    types: "型変更",
    others: "関数などの変更",
    tablesChanged: `${tables} テーブル変更`,
  }[schema];
  const parts = [schemaText, dataNames[data]].filter((part) => part !== "");
  return parts.length === 0 ? "変更なし" : parts.join("・");
}
