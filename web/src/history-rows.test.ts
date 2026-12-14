import { describe, expect, it } from "vitest";

import { changeRow, dataRow } from "./history-rows";
import type { HistoryChange, HistoryData } from "./page-data";

function change(fields: Partial<HistoryChange> & Pick<HistoryChange, "kind" | "label">): HistoryChange {
  return { schema: "public", table: "", name: "", before: "", after: "", ...fields };
}

describe("changeRow", () => {
  it.each([
    {
      name: "足したテーブルは、public を付けずにテーブルの名前だけ",
      change: change({ kind: "table_added", table: "invoices", label: "invoices" }),
      want: { tone: "added", badge: "+ テーブル追加", target: "invoices", values: null, note: "" },
    },
    {
      name: "public 以外のスキーマは付ける",
      change: change({
        kind: "table_dropped",
        schema: "billing",
        table: "legacy_bills",
        label: "billing.legacy_bills",
      }),
      want: { tone: "dropped", badge: "− テーブル削除", target: "billing.legacy_bills", values: null, note: "" },
    },
    {
      name: "足した列はテーブルと列の名前",
      change: change({ kind: "column_added", table: "orders", name: "invoiced_at", label: "orders.invoiced_at" }),
      want: { tone: "added", badge: "+ 列追加", target: "orders.invoiced_at", values: null, note: "" },
    },
    {
      name: "型の変更は前後の型を出す",
      change: change({
        kind: "column_type_changed",
        table: "orders",
        name: "amount",
        label: "orders.amount",
        before: "integer",
        after: "bigint",
      }),
      want: {
        tone: "changed",
        badge: "~ 型変更",
        target: "orders.amount",
        values: { before: "integer", after: "bigint" },
        note: "",
      },
    },
    {
      name: "列の名前の変更は前の名前で指し、前後の名前を出す",
      change: change({
        kind: "column_renamed",
        table: "contacts",
        name: "phone",
        before: "tel",
        after: "phone",
        label: "contacts.tel",
      }),
      want: {
        tone: "changed",
        badge: "~ 名前変更",
        target: "contacts.tel",
        values: { before: "tel", after: "phone" },
        note: "",
      },
    },
    {
      name: "列のコメントの変更は前後のコメントを出す",
      change: change({
        kind: "column_comment_changed",
        table: "orders",
        name: "status",
        before: "a",
        after: "b",
        label: "orders.status",
      }),
      want: {
        tone: "changed",
        badge: "~ コメント変更",
        target: "orders.status",
        values: { before: "a", after: "b" },
        note: "",
      },
    },
    {
      name: "関数はテーブルに属さないので名前だけ。定義は長いので出さない",
      change: change({
        kind: "function_changed",
        schema: "",
        name: "public.set_updated_at()",
        label: "public.set_updated_at()",
        before: "x",
        after: "y",
      }),
      want: { tone: "changed", badge: "~ 関数変更", target: "public.set_updated_at()", values: null, note: "" },
    },
    {
      name: "名前に「.」のあるテーブルも割らずに出す",
      change: change({ kind: "index_added", schema: "", table: "a.b", name: "ix", label: "`a.b`.ix" }),
      want: { tone: "added", badge: "+ 索引追加", target: "`a.b`.ix", values: null, note: "" },
    },
    {
      name: "Go の書いた名前で出し、public の「.」のある名前とスキーマを付けた名前を見分ける",
      change: change({
        kind: "column_added",
        schema: "public",
        table: "audit.parent",
        name: "note",
        label: '"audit.parent".note',
      }),
      want: { tone: "added", badge: "+ 列追加", target: '"audit.parent".note', values: null, note: "" },
    },
    {
      name: "列の名前に「.」があっても、Go の書いた名前で出し、テーブルの名前と混ざらない",
      change: change({ kind: "column_added", table: "t", name: "a.b", label: 't."a.b"' }),
      want: { tone: "added", badge: "+ 列追加", target: 't."a.b"', values: null, note: "" },
    },
  ])("$name", ({ change: c, want }) => {
    expect(changeRow(c)).toStrictEqual(want);
  });
});

describe("dataRow", () => {
  it.each<{ name: string; data: HistoryData; want: ReturnType<typeof dataRow> }>([
    {
      name: "変えた行の数を出す",
      data: { kind: "update", schema: "public", table: "categories", tableLabel: "categories", rows: 4 },
      want: { tone: "data", badge: "データ更新", target: "categories", values: null, note: "4 行" },
    },
    {
      name: "足した行",
      data: { kind: "insert", schema: "public", table: "tenants", tableLabel: "tenants", rows: 1 },
      want: { tone: "data", badge: "データ投入", target: "tenants", values: null, note: "1 行" },
    },
    {
      name: "テーブルと行数が分からなければ、分からないと書く",
      data: { kind: "delete", schema: "", table: "", tableLabel: "", rows: null },
      want: { tone: "data", badge: "データ削除", target: "テーブル不明", values: null, note: "行数不明" },
    },
    {
      name: "どう変えたかが分からない",
      data: { kind: "unknown", schema: "public", table: "orders", tableLabel: "orders", rows: null },
      want: { tone: "data", badge: "データの変更", target: "orders", values: null, note: "行数不明" },
    },
    {
      name: "テーブルは Go の書いた名前で出す",
      data: { kind: "insert", schema: "public", table: "audit.parent", tableLabel: '"audit.parent"', rows: 1 },
      want: { tone: "data", badge: "データ投入", target: '"audit.parent"', values: null, note: "1 行" },
    },
  ])("$name", ({ data, want }) => {
    expect(dataRow(data)).toStrictEqual(want);
  });
});
