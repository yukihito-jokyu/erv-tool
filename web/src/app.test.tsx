import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import { column, table, v1022 } from "./diagram-fixture";
import type { Links, PageData } from "./page-data";

const links: Links = {
  er: "index.html",
  relations: "relations.html",
  history: "history.html",
  sqlFlow: "sql-flow.html",
};

afterEach(cleanup);

// rowsOf は、テーブルの箱の見出しと行の文字を、上から順に返す。
function rowsOf(box: HTMLElement): string[] {
  return Array.from(box.children, (row) => row.textContent);
}

describe("ER 図の画面", () => {
  const cases: Array<{
    name: string;
    data: PageData;
    title: string;
    prev: string | null;
    next: string | null;
  }> = [
    {
      name: "途中の版は前と後の版へのリンクを持つ",
      data: {
        screen: "er",
        version: "1_0_22",
        prev: "er-1_0_21.html",
        next: "er-1_0_23.html",
        links,
        versions: [],
        diagram: [],
        panel: null,
      },
      title: "1_0_22",
      prev: "er-1_0_21.html",
      next: "er-1_0_23.html",
    },
    {
      name: "最初の版は前へ進めない",
      data: {
        screen: "er",
        version: "1_0_15",
        prev: null,
        next: "er-1_0_16.html",
        links,
        versions: [],
        diagram: [],
        panel: null,
      },
      title: "1_0_15",
      prev: null,
      next: "er-1_0_16.html",
    },
    {
      name: "最後の版は後へ進めない",
      data: {
        screen: "er",
        version: "1_0_25",
        prev: "er-1_0_24.html",
        next: null,
        links,
        versions: [],
        diagram: [],
        panel: null,
      },
      title: "1_0_25",
      prev: "er-1_0_24.html",
      next: null,
    },
    {
      name: "版が無ければどちらへも進めない",
      data: { screen: "er", version: null, prev: null, next: null, links, versions: [], diagram: [], panel: null },
      title: "版がありません",
      prev: null,
      next: null,
    },
  ];

  it.each(cases)("$name", ({ data, title, prev, next }) => {
    render(<App data={data} />);

    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(title);
    for (const [label, href] of [
      ["前の版", prev],
      ["次の版", next],
    ] as const) {
      if (href === null) {
        expect(screen.getByRole("button", { name: label }).hasAttribute("disabled")).toBe(true);
      } else {
        expect(screen.getByRole("link", { name: label }).getAttribute("href")).toBe(href);
      }
    }
  });

  it("ほかの画面へのリンクを並べる", () => {
    render(
      <App
        data={{
          screen: "er",
          version: "1_0_22",
          prev: null,
          next: null,
          links,
          versions: [],
          diagram: [],
          panel: null,
        }}
      />,
    );

    const nav = screen.getByRole("navigation", { name: "ほかの画面" });
    const hrefs = within(nav)
      .getAllByRole("link")
      .map((link) => [link.textContent, link.getAttribute("href")]);
    expect(hrefs).toStrictEqual([
      ["リレーション定義", "relations.html"],
      ["変更履歴", "history.html"],
      ["SQL の動き", "sql-flow.html"],
    ]);
  });
});

describe("ER 図のほかの画面", () => {
  const cases: Array<{ data: PageData; title: string }> = [
    { data: { screen: "relations", links }, title: "リレーション定義" },
    { data: { screen: "history", links }, title: "変更履歴" },
    { data: { screen: "sqlFlow", links }, title: "SQL の動き" },
  ];

  it.each(cases)("$title は ER 図へ戻るリンクを持つ", ({ data, title }) => {
    render(<App data={data} />);

    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(title);
    expect(screen.getByRole("link", { name: "ER 図" }).getAttribute("href")).toBe("index.html");
  });
});

describe("ER 図「差分のみ」", () => {
  it("V1_0_22：変わったテーブルと指されるテーブルを、状態の記号・列の変更・索引の追加とともに出す", () => {
    render(
      <App
        data={{
          screen: "er",
          version: "1_0_22",
          prev: null,
          next: null,
          links,
          versions: [],
          diagram: v1022,
          panel: null,
        }}
      />,
    );

    const boxes = screen.getAllByRole("article").map((box) => box.getAttribute("aria-label"));
    expect(boxes).toStrictEqual([
      "invoices 請求書（追加）",
      "orders 注文（変更）",
      "legacy_bills 旧請求(廃止)（削除）",
      "customers 取引先",
    ]);

    const orders = screen.getByRole("article", { name: "orders 注文（変更）" });
    expect(rowsOf(orders)).toStrictEqual([
      "~ orders注文索引",
      "PKidbigint",
      "FKcustomer_idbigint",
      "~amountinteger → bigint",
      "+invoiced_attimestamp with time zone",
      "ほか 5 列",
      "IX+(invoiced_at)",
    ]);

    const invoices = screen.getByRole("article", { name: "invoices 請求書（追加）" });
    expect(rowsOf(invoices)[0]).toBe("+ invoices請求書");
    expect(rowsOf(invoices)[2]).toBe("+invoice_notext");

    const legacy = screen.getByRole("article", { name: "legacy_bills 旧請求(廃止)（削除）" });
    expect(rowsOf(legacy)).toStrictEqual([
      "− legacy_bills旧請求(廃止)削除",
      "PKidbigint",
      "FKcustomer_idbigint",
      "−amountinteger",
    ]);

    const legend = screen.getByRole("list", { name: "凡例" });
    expect(
      within(legend)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toStrictEqual(["+ 追加", "~ 変更", "データ投入", "− 削除"]);
  });

  it("行だけを変えたテーブルは、データ投入かデータ更新の札を付ける", () => {
    const diagram = [
      table("categories", { comment: "商品の分類", status: "data", data: "insert" }),
      table("tenants", { status: "data", data: "update" }),
    ];
    render(
      <App
        data={{ screen: "er", version: "1_0_16", prev: null, next: null, links, versions: [], diagram, panel: null }}
      />,
    );

    expect(rowsOf(screen.getByRole("article", { name: "categories 商品の分類（データ投入）" }))[0]).toBe(
      "categories商品の分類データ投入",
    );
    expect(rowsOf(screen.getByRole("article", { name: "tenants（データ更新）" }))[0]).toBe("tenantsデータ更新");
  });

  it("消して足し直した同じ名前の列は、足した列と消した列の 2 行にする", () => {
    const diagram = [
      table("t", {
        columns: [
          column("id", "bigint", { primaryKey: true }),
          column("x", "text", { change: "added" }),
          column("x", "integer", { change: "dropped" }),
        ],
      }),
    ];
    render(
      <App data={{ screen: "er", version: "1", prev: null, next: null, links, versions: [], diagram, panel: null }} />,
    );

    expect(rowsOf(screen.getByRole("article", { name: "t（変更）" })).slice(1)).toStrictEqual([
      "PKidbigint",
      "+xtext",
      "−xinteger",
    ]);
  });
});

describe("ER 図「差分のみ」の見出し", () => {
  it("public 以外のスキーマのテーブルは、スキーマを付けて出す", () => {
    const diagram = [table("events", { id: "audit.events", schema: "audit", status: "added" })];
    render(
      <App data={{ screen: "er", version: "1", prev: null, next: null, links, versions: [], diagram, panel: null }} />,
    );

    expect(screen.getByRole("article", { name: "audit.events（追加）" })).toBeDefined();
  });

  it("見出しの名前とコメントは、省いたときも全体を title で見せる", () => {
    const diagram = [
      table("invoice_line_items", {
        id: "billing.invoice_line_items",
        schema: "billing",
        comment: "請求書の明細",
        indexChanged: true,
      }),
    ];
    render(
      <App data={{ screen: "er", version: "1", prev: null, next: null, links, versions: [], diagram, panel: null }} />,
    );

    const box = screen.getByRole("article", { name: "billing.invoice_line_items 請求書の明細（変更）" });
    expect(within(box).getByTitle("billing.invoice_line_items").textContent).toBe("~ billing.invoice_line_items");
    expect(within(box).getByTitle("請求書の明細").textContent).toBe("請求書の明細");
  });

  it("変わったテーブルが無い版は、そう書く", () => {
    render(
      <App
        data={{
          screen: "er",
          version: "1_0_24",
          prev: null,
          next: null,
          links,
          versions: [],
          diagram: [],
          panel: null,
        }}
      />,
    );

    expect(screen.getByText("この版で変わったテーブルはありません。")).toBeDefined();
    expect(screen.queryAllByRole("article")).toStrictEqual([]);
  });
});
