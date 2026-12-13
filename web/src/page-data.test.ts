import { describe, expect, it } from "vitest";

import type { DiagramTable, VersionItem } from "./page-data";
import { PageDataError, parsePageData } from "./page-data";

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

const orders: DiagramTable = {
  id: "public.orders",
  schema: "public",
  name: "orders",
  comment: "注文",
  status: "changed",
  data: "",
  columns: [
    { name: "id", type: "bigint", primaryKey: true, foreignKey: false, change: "", typeBefore: "" },
    { name: "amount", type: "bigint", primaryKey: false, foreignKey: false, change: "changed", typeBefore: "integer" },
  ],
  addedIndexes: [{ name: "ix_orders_amount", keys: ["amount"] }],
  indexChanged: true,
  foreignKeys: [{ columns: ["customer_id"], table: "public.customers", referencedColumns: ["id"] }],
};

const v1015: VersionItem = {
  version: "1_0_15",
  href: "er-1_0_15.html",
  summary: { schema: "tablesAdded", tables: 9, data: "" },
};
const v1016: VersionItem = {
  version: "1_0_16",
  href: "er-1_0_16.html",
  summary: { schema: "", tables: 0, data: "insert" },
};

describe("parsePageData", () => {
  it.each([
    {
      name: "ER 図の画面",
      text: JSON.stringify({ screen: "er", version: "1_0_22", prev: "er-1_0_21.html", links }),
      want: { screen: "er", version: "1_0_22", prev: "er-1_0_21.html", next: null, links, versions: [], diagram: [] },
    },
    {
      name: "版の無い ER 図の画面",
      text: JSON.stringify({ screen: "er", links }),
      want: { screen: "er", version: null, prev: null, next: null, links, versions: [], diagram: [] },
    },
    {
      name: "差分のテーブルを持つ ER 図の画面",
      text: JSON.stringify({ screen: "er", version: "1_0_22", links, versions: [], diagram: [orders] }),
      want: { screen: "er", version: "1_0_22", prev: null, next: null, links, versions: [], diagram: [orders] },
    },
    {
      name: "版の一覧を持つ ER 図の画面",
      text: JSON.stringify({ screen: "er", version: "1_0_16", links, versions: [v1015, v1016] }),
      want: { screen: "er", version: "1_0_16", prev: null, next: null, links, diagram: [], versions: [v1015, v1016] },
    },
    {
      name: "ほかの画面は版を持たない",
      text: JSON.stringify({ screen: "history", version: "1_0_22", links }),
      want: { screen: "history", links },
    },
  ])("$name を読む", ({ text, want }) => {
    expect(parsePageData(text)).toStrictEqual(want);
  });

  it.each([
    { name: "オブジェクトでない", text: "[]" },
    { name: "知らない画面", text: JSON.stringify({ screen: "full", links }) },
    { name: "リンクが欠けている", text: JSON.stringify({ screen: "er", links: { ...links, history: "" } }) },
    { name: "版が文字列でない", text: JSON.stringify({ screen: "er", version: 22, links }) },
    { name: "差分が配列でない", text: JSON.stringify({ screen: "er", links, versions: [], diagram: {} }) },
    {
      name: "知らないテーブルの状態",
      text: JSON.stringify({ screen: "er", links, versions: [], diagram: [{ ...orders, status: "renamed" }] }),
    },
    {
      name: "知らない列の変わり方",
      text: JSON.stringify({
        screen: "er",
        links,
        diagram: [{ ...orders, columns: [{ ...orders.columns[0], change: "moved" }] }],
      }),
    },
    {
      name: "外部キーの列が文字列の配列でない",
      text: JSON.stringify({
        screen: "er",
        links,
        diagram: [{ ...orders, foreignKeys: [{ columns: [1], table: "t", referencedColumns: [] }] }],
      }),
    },
    {
      name: "知らないスキーマの変わり方",
      text: JSON.stringify({
        screen: "er",
        links,
        versions: [{ ...v1015, summary: { ...v1015.summary, schema: "x" } }],
      }),
    },
    {
      name: "変わったテーブルの数が負",
      text: JSON.stringify({
        screen: "er",
        links,
        versions: [{ ...v1015, summary: { ...v1015.summary, tables: -1 } }],
      }),
    },
    { name: "要約が無い版", text: JSON.stringify({ screen: "er", links, versions: [{ ...v1015, summary: null }] }) },
  ])("$name なら PageDataError", ({ text }) => {
    expect(() => parsePageData(text)).toThrow(PageDataError);
  });
});
