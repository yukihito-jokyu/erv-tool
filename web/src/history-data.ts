// 変更履歴（#32）の画面のデータ。Go の sitefs の historyVersion と同じ形。

import type { ChangeKind } from "./change-kind";
import { changeKinds } from "./change-kind";
import { count, oneOf, records, stringField } from "./read-json";

// HistoryChange は、変更履歴に出すスキーマの変更 1 つ。schema・table は変わったもののテーブルで、tableLabel はその画面に
// 出す名前（DiagramTable の label と同じ決まり）。テーブルに属さないもの（列挙型・シーケンス・関数・拡張）では空。
// name・before・after は Change と同じ。Go の sitefs の historyChange と同じ形。
export type HistoryChange = {
  kind: ChangeKind;
  schema: string;
  table: string;
  tableLabel: string;
  name: string;
  before: string;
  after: string;
};

// HistoryDataKind は、版の文がテーブルの行をどう変えたか。unknown は、どう変えたかが分からないこと。
export type HistoryDataKind = "insert" | "update" | "delete" | "unknown";

// HistoryData は、版の文が 1 つのテーブルの行を変えたこと。tableLabel は画面に出すテーブルの名前。テーブルが分からなければ
// table・tableLabel は空、行数が分からなければ rows は null。
export type HistoryData = {
  kind: HistoryDataKind;
  schema: string;
  table: string;
  tableLabel: string;
  rows: number | null;
};

// HistoryVersion は、変更履歴の版 1 つ。href は、その版の ER 図のファイル。description は先頭のコメント（無ければ空）。
export type HistoryVersion = {
  version: string;
  href: string;
  description: string;
  changes: HistoryChange[];
  data: HistoryData[];
};

const historyDataKinds: readonly HistoryDataKind[] = ["insert", "update", "delete", "unknown"];

function parseRows(value: unknown): number | null {
  return value === null ? null : count(value, "rows");
}

export function parseHistory(value: unknown): HistoryVersion[] {
  if (value === undefined) {
    return [];
  }
  return records(value, "history").map((v) => ({
    version: stringField(v, "version"),
    href: stringField(v, "href"),
    description: stringField(v, "description"),
    changes: records(v.changes, "changes").map((c) => ({
      kind: oneOf(changeKinds, c.kind, "change kind"),
      schema: stringField(c, "schema"),
      table: stringField(c, "table"),
      tableLabel: stringField(c, "tableLabel"),
      name: stringField(c, "name"),
      before: stringField(c, "before"),
      after: stringField(c, "after"),
    })),
    data: records(v.data, "data").map((d) => ({
      kind: oneOf(historyDataKinds, d.kind, "data kind"),
      schema: stringField(d, "schema"),
      table: stringField(d, "table"),
      tableLabel: stringField(d, "tableLabel"),
      rows: parseRows(d.rows),
    })),
  }));
}
