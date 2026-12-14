// リレーション定義の画面（#31）のデータ。Go の sitefs の relationRow・relationCounts と同じ形。

import { boolField, count, isRecord, oneOf, PageDataError, records, stringField, texts } from "./read-json";

// RelationRowState は、関連の状態。confirmed は確認済み、inferred は推定、excluded は除外（関連の記録で参照ではないとした）。
export type RelationRowState = "confirmed" | "inferred" | "excluded";

// RelationComparison は、推定との比較。agreed は一致、missed は漏れ、wrong は誤り。空は比べていない（画面では「―」）。
export type RelationComparison = "" | "agreed" | "missed" | "wrong";

// RelationRow は、最後の版の関連 1 つ。key は ER 図の線（ForeignKey.key）と同じ鍵。grounds は確かめた根拠（外部キーの制約、
// 記録の根拠の順。推定では空）。since は列を足した版で、分からなければ空。drawn は、最後の版の ER 図「全体」に線を描くか。
// tableSchema・tableName・referencedTableSchema・referencedTableName は、テーブルの実際のスキーマと名前（表示の名前は引用符を
// 重ねることがある）。スキーマの無い DB（MySQL）ではスキーマが空。
export type RelationRow = {
  key: string;
  tableLabel: string;
  tableSchema: string;
  tableName: string;
  columnLabels: string[];
  referencedTableLabel: string;
  referencedTableSchema: string;
  referencedTableName: string;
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
    tableSchema: stringField(r, "tableSchema"),
    tableName: stringField(r, "tableName"),
    columnLabels: texts(r.columnLabels, "columnLabels"),
    referencedTableLabel: stringField(r, "referencedTableLabel"),
    referencedTableSchema: stringField(r, "referencedTableSchema"),
    referencedTableName: stringField(r, "referencedTableName"),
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

// fold は、大文字と小文字を区別せずに比べるための形。小文字にしてから大文字にする。大文字から小文字にすると、語末の
// Σ が ς になり、σ や Σ で探せない。
function fold(text: string): string {
  return text.toLowerCase().toUpperCase();
}

// qualified は、実際のスキーマと名前を「<スキーマ>.<名前>」にしたもの。スキーマが空なら名前だけ。
function qualified(schema: string, name: string): string {
  return schema === "" ? name : `${schema}.${name}`;
}

// shownRows は、rows のうち、状態が filter で、指している列か指されている先のテーブルの、表示の名前か実際の
// 「<スキーマ>.<名前>」に query を含むもの（実際の名前やスキーマ名だけでも合う）。名前は大文字と小文字を区別せずに比べ、
// query の前後の空白は無視する。
export function shownRows(rows: RelationRow[], filter: StateFilter, query: string): RelationRow[] {
  const q = fold(query.trim());
  const names = (r: RelationRow) => [
    r.tableLabel,
    qualified(r.tableSchema, r.tableName),
    r.referencedTableLabel,
    qualified(r.referencedTableSchema, r.referencedTableName),
  ];
  return rows.filter(
    (r) => (filter === "all" || r.state === filter) && names(r).some((name) => fold(name).includes(q)),
  );
}
