// リレーション定義の画面（#31）のデータ。Go の sitefs の relationRow・relationCounts と同じ形。

import { boolField, count, isRecord, oneOf, PageDataError, records, stringField, texts } from "./read-json";

// RelationRowState は、関連の状態。confirmed は確認済み、inferred は推定、excluded は除外（関連の記録で参照ではないとした）。
export type RelationRowState = "confirmed" | "inferred" | "excluded";

// RelationComparison は、推定との比較。agreed は一致、missed は漏れ、wrong は誤り。空は比べていない（画面では「―」）。
export type RelationComparison = "" | "agreed" | "missed" | "wrong";

// RelationRow は、最後の版の関連 1 つ。key は ER 図の線（ForeignKey.key）と同じ鍵。grounds は確かめた根拠（外部キーの制約、
// 記録の根拠の順。推定では空）。since は列を足した版で、分からなければ空。drawn は、最後の版の ER 図「全体」に線を描くか。
export type RelationRow = {
  key: string;
  tableLabel: string;
  columnLabels: string[];
  referencedTableLabel: string;
  referencedColumnLabels: string[];
  state: RelationRowState;
  comparison: RelationComparison;
  grounds: string[];
  since: string;
  drawn: boolean;
};

// RelationCounts は、最後の版の関連の状態ごとの数。all は確認済み・推定・除外の合計。
export type RelationCounts = Record<"all" | RelationRowState, number>;

const rowStates: readonly RelationRowState[] = ["confirmed", "inferred", "excluded"];
const comparisons: readonly RelationComparison[] = ["", "agreed", "missed", "wrong"];

// parseRelations は、関連を読む。Go は関連が無ければ省くので、無ければ空にする。
export function parseRelations(value: unknown): RelationRow[] {
  if (value === undefined) {
    return [];
  }
  return records(value, "relations").map((r) => ({
    key: stringField(r, "key"),
    tableLabel: stringField(r, "tableLabel"),
    columnLabels: texts(r.columnLabels, "columnLabels"),
    referencedTableLabel: stringField(r, "referencedTableLabel"),
    referencedColumnLabels: texts(r.referencedColumnLabels, "referencedColumnLabels"),
    state: oneOf(rowStates, r.state, "relation state"),
    comparison: oneOf(comparisons, r.comparison, "relation comparison"),
    grounds: texts(r.grounds, "grounds"),
    since: stringField(r, "since"),
    drawn: boolField(r, "drawn"),
  }));
}

export function parseRelationCounts(value: unknown): RelationCounts {
  if (!isRecord(value)) {
    throw new PageDataError("relationCounts must be an object");
  }
  return {
    all: count(value.all, "relationCounts.all"),
    confirmed: count(value.confirmed, "relationCounts.confirmed"),
    inferred: count(value.inferred, "relationCounts.inferred"),
    excluded: count(value.excluded, "relationCounts.excluded"),
  };
}

// StateFilter は、リレーション定義の画面の、状態で絞るボタン。all は絞らない。
export type StateFilter = "all" | RelationRowState;

// shownRows は、rows のうち、状態が filter で、指している列か指されている先のテーブルの名前に query を含むもの。
// 名前は大文字と小文字を区別せずに比べ、query の前後の空白は無視する。
export function shownRows(rows: RelationRow[], filter: StateFilter, query: string): RelationRow[] {
  const q = query.trim().toLowerCase();
  return rows.filter(
    (r) =>
      (filter === "all" || r.state === filter) &&
      (r.tableLabel.toLowerCase().includes(q) || r.referencedTableLabel.toLowerCase().includes(q)),
  );
}
