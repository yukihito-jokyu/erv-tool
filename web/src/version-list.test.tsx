import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import type { ErPageData, VersionItem, VersionSummary } from "./page-data";
import { summaryText } from "./version-summary";

afterEach(cleanup);

// 版の一覧の要約の文の決まり（#19）。どの変わり方になるかは Go の TestNewVersionSummary が確かめる。
describe("summaryText", () => {
  it.each<{ name: string; summary: VersionSummary; want: string }>([
    {
      name: "テーブルを足しただけなら +N テーブル",
      summary: { schema: "tablesAdded", tables: 9, data: "" },
      want: "+9 テーブル",
    },
    {
      name: "テーブルを消しただけなら −N テーブル（U+2212）",
      summary: { schema: "tablesDropped", tables: 1, data: "" },
      want: "−1 テーブル",
    },
    { name: "索引だけなら索引の変更", summary: { schema: "indexes", tables: 1, data: "" }, want: "索引の変更" },
    { name: "列の型だけなら型変更", summary: { schema: "types", tables: 1, data: "" }, want: "型変更" },
    {
      name: "関数などを変えたら関数などの変更",
      summary: { schema: "others", tables: 1, data: "" },
      want: "関数などの変更",
    },
    {
      name: "ほかのテーブルの変更は N テーブル変更",
      summary: { schema: "tablesChanged", tables: 3, data: "" },
      want: "3 テーブル変更",
    },
    { name: "行を足しただけならデータ投入", summary: { schema: "", tables: 0, data: "insert" }, want: "データ投入" },
    { name: "行を変えたか消したらデータ更新", summary: { schema: "", tables: 0, data: "update" }, want: "データ更新" },
    {
      name: "どう変えたか分からなければデータの変更",
      summary: { schema: "", tables: 0, data: "unknown" },
      want: "データの変更",
    },
    {
      name: "スキーマとデータの両方を変えたら・でつなぐ",
      summary: { schema: "tablesAdded", tables: 1, data: "insert" },
      want: "+1 テーブル・データ投入",
    },
    { name: "どちらも変えなければ変更なし", summary: { schema: "", tables: 0, data: "" }, want: "変更なし" },
  ])("$name", ({ summary, want }) => {
    expect(summaryText(summary)).toBe(want);
  });
});

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

const versions: VersionItem[] = [
  { version: "1_0_15", href: "er-1_0_15.html", summary: { schema: "tablesAdded", tables: 9, data: "" } },
  { version: "1_0_16", href: "er-1_0_16.html", summary: { schema: "", tables: 0, data: "insert" } },
  { version: "1_0_24", href: "er-1_0_24.html", summary: { schema: "", tables: 0, data: "" } },
];

function erPage(version: string | null, list: VersionItem[]): ErPageData {
  return {
    screen: "er",
    version,
    prev: null,
    next: null,
    links,
    diagram: [],
    versions: list,
    panel: null,
    unchanged: [],
    groups: [],
    tenantColumns: false,
  };
}

function items(): Array<[string, string | null, string | null]> {
  const nav = screen.getByRole("navigation", { name: "版(古い順)" });
  return within(nav)
    .getAllByRole("link")
    .map((link) => [link.textContent, link.getAttribute("href"), link.getAttribute("aria-current")]);
}

describe("版の一覧", () => {
  it("全部の版を古い順に、要約を付けて、その版のファイルへのリンクにする。開いている版だけに印を付ける", () => {
    render(<App data={erPage("1_0_16", versions)} />);

    expect(items()).toStrictEqual([
      ["1_0_15+9 テーブル", "er-1_0_15.html", null],
      ["1_0_16データ投入", "er-1_0_16.html", "page"],
      ["1_0_24変更なし", "er-1_0_24.html", null],
    ]);
  });

  it("最新の版を置いた index.html でも、最新の版に印を付ける", () => {
    render(<App data={erPage("1_0_24", versions)} />);

    expect(items().map(([, href, current]) => [href, current])).toStrictEqual([
      ["er-1_0_15.html", null],
      ["er-1_0_16.html", null],
      ["er-1_0_24.html", "page"],
    ]);
  });

  it("版が無ければ一覧は空", () => {
    render(<App data={erPage(null, [])} />);

    expect(within(screen.getByRole("navigation", { name: "版(古い順)" })).queryAllByRole("link")).toStrictEqual([]);
  });
});
