import { describe, expect, it } from "vitest";

import { PageDataError, parsePageData } from "./page-data";

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

const version = { version: "1", href: "er-1.html", description: "", changes: [], data: [] };

function historyText(history: unknown[]): string {
  return JSON.stringify({ screen: "history", links, history });
}

describe("parsePageData の変更履歴", () => {
  it("版ごとの説明・スキーマの変更・データの変更を読む", () => {
    const changes = [
      {
        kind: "column_renamed",
        schema: "public",
        table: "a.b",
        tableLabel: '"a.b"',
        name: "c",
        before: "b",
        after: "c",
      },
    ];
    const data = [
      { kind: "update", schema: "public", table: "categories", tableLabel: "categories", rows: 4 },
      { kind: "delete", schema: "", table: "", tableLabel: "", rows: null },
    ];
    const v = { version: "1.0.20", href: "er-1.0.20.html", description: "分類名をそろえます。", changes, data };

    expect(parsePageData(historyText([v]))).toStrictEqual({ screen: "history", links, versions: [v] });
  });

  it("版が無ければ空にする", () => {
    expect(parsePageData(JSON.stringify({ screen: "history", links }))).toStrictEqual({
      screen: "history",
      links,
      versions: [],
    });
  });

  it.each([
    {
      name: "知らないデータの変わり方",
      history: [{ ...version, data: [{ kind: "merge", schema: "", table: "", rows: null }] }],
    },
    { name: "行数が負", history: [{ ...version, data: [{ kind: "insert", schema: "", table: "", rows: -1 }] }] },
    { name: "行数が文字列", history: [{ ...version, data: [{ kind: "insert", schema: "", table: "", rows: "4" }] }] },
    {
      name: "知らない変更の種類",
      history: [
        { ...version, changes: [{ kind: "table_renamed", schema: "", table: "t", name: "", before: "", after: "" }] },
      ],
    },
    { name: "変更が配列でない", history: [{ ...version, changes: {} }] },
    { name: "版の ER 図のファイルが無い", history: [{ ...version, href: undefined }] },
  ])("$name なら PageDataError", ({ history }) => {
    expect(() => parsePageData(historyText(history))).toThrow(PageDataError);
  });
});
