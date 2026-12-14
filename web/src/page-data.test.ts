import { describe, expect, it } from "vitest";

import type { DiagramTable, Panel, VersionItem } from "./page-data";
import { PageDataError, parsePageData } from "./page-data";

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

const orders: DiagramTable = {
  id: "public.orders",
  schema: "public",
  name: "orders",
  label: "orders",
  comment: "注文",
  kind: "table",
  status: "changed",
  data: "",
  columns: [
    {
      name: "id",
      type: "bigint",
      primaryKey: true,
      foreignKey: false,
      change: "",
      typeBefore: "",
      inKeys: true,
      tenant: false,
    },
    {
      name: "amount",
      type: "bigint",
      primaryKey: false,
      foreignKey: false,
      change: "changed",
      typeBefore: "integer",
      inKeys: true,
      tenant: false,
    },
  ],
  addedIndexes: [{ name: "ix_orders_amount", keys: ["amount"] }],
  indexChanged: true,
  foreignKeys: [
    {
      columns: ["customer_id"],
      columnLabels: ["customer_id"],
      table: "public.customers",
      referencedColumns: ["id"],
      referencedColumnLabels: ["id"],
      referencing: "many",
      referenced: "one",
      dropped: false,
      state: "confirmed",
      detail: null,
    },
  ],
  constraints: 2,
  triggers: [{ name: "trg_orders_updated_at", label: "orders.trg_orders_updated_at" }],
  changes: [
    { kind: "column_type_changed", name: "amount", label: "orders.amount", before: "integer", after: "bigint" },
    { kind: "index_added", name: "ix_orders_amount", label: "orders.ix_orders_amount", before: "", after: "" },
  ],
};

const panel: Panel = {
  file: "V1_0_22__add_invoices.sql",
  description: "注文から請求書を発行できるようにします。",
  objectChanges: [{ kind: "function_changed", name: "public.f()", label: "public.f()", before: "a", after: "b" }],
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

const readCases = [
  {
    name: "ER 図の画面",
    text: JSON.stringify({ screen: "er", version: "1_0_22", prev: "er-1_0_21.html", links }),
    want: {
      screen: "er",
      version: "1_0_22",
      prev: "er-1_0_21.html",
      next: null,
      links,
      versions: [],
      diagram: [],
      panel: null,
      unchanged: [],
      groups: [],
      tenantColumns: false,
    },
  },
  {
    name: "版の無い ER 図の画面",
    text: JSON.stringify({ screen: "er", links }),
    want: {
      screen: "er",
      version: null,
      prev: null,
      next: null,
      links,
      versions: [],
      diagram: [],
      panel: null,
      unchanged: [],
      groups: [],
      tenantColumns: false,
    },
  },
  {
    name: "差分のテーブルを持つ ER 図の画面",
    text: JSON.stringify({ screen: "er", version: "1_0_22", links, versions: [], diagram: [orders] }),
    want: {
      screen: "er",
      version: "1_0_22",
      prev: null,
      next: null,
      links,
      versions: [],
      diagram: [orders],
      panel: null,
      unchanged: [],
      groups: [],
      tenantColumns: false,
    },
  },
  {
    name: "版の一覧を持つ ER 図の画面",
    text: JSON.stringify({ screen: "er", version: "1_0_16", links, versions: [v1015, v1016] }),
    want: {
      screen: "er",
      version: "1_0_16",
      prev: null,
      next: null,
      links,
      diagram: [],
      versions: [v1015, v1016],
      panel: null,
      unchanged: [],
      groups: [],
      tenantColumns: false,
    },
  },
  {
    name: "版の説明のパネルを持つ ER 図の画面",
    text: JSON.stringify({ screen: "er", version: "1_0_22", links, panel }),
    want: {
      screen: "er",
      version: "1_0_22",
      prev: null,
      next: null,
      links,
      diagram: [],
      versions: [],
      panel,
      unchanged: [],
      groups: [],
      tenantColumns: false,
    },
  },
  {
    name: "テナントの列の型を持つ ER 図の画面",
    text: JSON.stringify({ screen: "er", version: "1_0_22", links, tenantColumns: true }),
    want: {
      screen: "er",
      version: "1_0_22",
      prev: null,
      next: null,
      links,
      diagram: [],
      versions: [],
      panel: null,
      unchanged: [],
      groups: [],
      tenantColumns: true,
    },
  },
  {
    name: "ほかの画面は版を持たない",
    text: JSON.stringify({ screen: "relations", version: "1_0_22", links }),
    want: { screen: "relations", links },
  },
];

describe("parsePageData", () => {
  it.each(readCases)("$name を読む", ({ text, want }) => {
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
      name: "知らない多重度",
      text: JSON.stringify({
        screen: "er",
        links,
        diagram: [{ ...orders, foreignKeys: [{ ...orders.foreignKeys[0], referenced: "many-to-many" }] }],
      }),
    },
    {
      name: "知らない関連の状態",
      text: JSON.stringify({
        screen: "er",
        links,
        diagram: [{ ...orders, foreignKeys: [{ ...orders.foreignKeys[0], state: "excluded" }] }],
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
    {
      name: "知らない変更の種類",
      text: JSON.stringify({
        screen: "er",
        links,
        diagram: [{ ...orders, changes: [{ kind: "table_moved", name: "", before: "", after: "" }] }],
      }),
    },
    {
      name: "テーブルの変更が無い",
      text: JSON.stringify({ screen: "er", links, diagram: [{ ...orders, changes: null }] }),
    },
    {
      name: "トリガーが無い",
      text: JSON.stringify({ screen: "er", links, diagram: [{ ...orders, triggers: undefined }] }),
    },
    {
      name: "列にテナントの列の印が無い",
      text: JSON.stringify({
        screen: "er",
        links,
        diagram: [{ ...orders, columns: [{ ...orders.columns[0], tenant: undefined }] }],
      }),
    },
    {
      name: "テナントの列の型の有無が真偽値でない",
      text: JSON.stringify({ screen: "er", links, tenantColumns: "yes" }),
    },
    {
      name: "枠にテナントの列を隠したときの行の数が無い",
      text: JSON.stringify({
        screen: "er",
        links,
        groups: [{ name: "a", tables: [{ id: "t", keyRows: 1, allRows: 1, allRowsNoTenant: 1 }] }],
      }),
    },
    { name: "制約の数が負", text: JSON.stringify({ screen: "er", links, diagram: [{ ...orders, constraints: -1 }] }) },
    { name: "パネルがオブジェクトでない", text: JSON.stringify({ screen: "er", links, panel: "x" }) },
    {
      name: "パネルに説明が無い",
      text: JSON.stringify({ screen: "er", links, panel: { ...panel, description: null } }),
    },
    {
      name: "テーブルに属さない変更が配列でない",
      text: JSON.stringify({ screen: "er", links, panel: { ...panel, objectChanges: {} } }),
    },
  ])("$name なら PageDataError", ({ text }) => {
    expect(() => parsePageData(text)).toThrow(PageDataError);
  });
});
