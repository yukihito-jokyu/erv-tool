import { describe, expect, it } from "vitest";

import { PageDataError, parsePageData } from "./page-data";

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

const relationCounts = { all: 1, confirmed: 0, inferred: 0, excluded: 1 };

const relationRow = {
  key: '"public"."contacts" ("customer_id") "public"."customers" ("id")',
  tableLabel: "contacts",
  tableSchema: "public",
  tableName: "contacts",
  columnLabels: ["customer_id"],
  referencedTableLabel: "customers",
  referencedTableSchema: "public",
  referencedTableName: "customers",
  referencedColumnLabels: ["id"],
  state: "excluded",
  comparison: "wrong",
  grounds: ["取引先の削除後も残す控え"],
  since: "1.0.15",
  drawn: false,
};

describe("リレーション定義の画面のデータを読む", () => {
  it.each([
    {
      name: "版を持たず、関連が無ければ空にする",
      text: JSON.stringify({ screen: "relations", version: "1_0_22", links, relationCounts }),
      want: { screen: "relations", links, relations: [], counts: relationCounts },
    },
    {
      name: "関連と数",
      text: JSON.stringify({ screen: "relations", links, relations: [relationRow], relationCounts }),
      want: { screen: "relations", links, relations: [relationRow], counts: relationCounts },
    },
  ])("$name", ({ text, want }) => {
    expect(parsePageData(text)).toStrictEqual(want);
  });

  it.each([
    { name: "数が無い", text: JSON.stringify({ screen: "relations", links }) },
    {
      name: "数が負",
      text: JSON.stringify({ screen: "relations", links, relationCounts: { ...relationCounts, all: -1 } }),
    },
    {
      name: "知らない推定との比較",
      text: JSON.stringify({
        screen: "relations",
        links,
        relations: [{ ...relationRow, comparison: "maybe" }],
        relationCounts,
      }),
    },
    {
      name: "線を描くかが真偽値でない",
      text: JSON.stringify({
        screen: "relations",
        links,
        relations: [{ ...relationRow, drawn: "no" }],
        relationCounts,
      }),
    },
  ])("$name なら投げる", ({ text }) => {
    expect(() => parsePageData(text)).toThrow(PageDataError);
  });
});
