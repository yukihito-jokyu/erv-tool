import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import type { RelationRow, RelationsPageData } from "./page-data";

afterEach(cleanup);

function relation(extra: Partial<RelationRow>): RelationRow {
  return {
    key: "",
    tableLabel: "",
    tableSchema: "public",
    tableName: "",
    columnLabels: [],
    referencedTableLabel: "",
    referencedTableSchema: "public",
    referencedTableName: "",
    referencedColumnLabels: ["id"],
    state: "confirmed",
    comparison: "agreed",
    grounds: [],
    since: "1.0.15",
    drawn: true,
    ...extra,
  };
}

// examples/postgres の最後の版（1.0.22）の関連に、デザインの除外・誤りの行と 2 列の外部キーを足したもの。並びは Go が決めた
// 新しく追加された順
const relations: RelationRow[] = [
  relation({
    key: "billing",
    tableLabel: "orders",
    columnLabels: ["billing_ref"],
    referencedTableLabel: "invoices",
    referencedColumnLabels: ["invoice_no"],
    comparison: "missed",
    grounds: ["列名からは推定できず、コードで発見"],
    since: "1.0.21",
  }),
  relation({
    key: "audit",
    tableLabel: "audit_logs",
    columnLabels: ["target_id"],
    referencedTableLabel: "targets",
    state: "excluded",
    comparison: "wrong",
    grounds: ["種類ごとに別テーブルを指すため参照ではない"],
    since: "",
    drawn: false,
  }),
  relation({
    key: "items",
    tableLabel: "order_items",
    columnLabels: ["order_id"],
    referencedTableLabel: "orders",
    state: "inferred",
    comparison: "",
  }),
  relation({
    key: '"public"."orders" "fk&#1"',
    tableLabel: "orders",
    columnLabels: ["customer_id"],
    referencedTableLabel: "customers",
    grounds: ["外部キーの制約 fk&#1", "OrderService の取引先の取得"],
  }),
  relation({
    key: "pair",
    tableLabel: "sales.lines",
    columnLabels: ["order_id", "line_no"],
    referencedTableLabel: "sales.order_lines",
    referencedColumnLabels: ["order_id", "no"],
    grounds: ["外部キーの制約 fk_lines"],
  }),
];

const data: RelationsPageData = {
  screen: "relations",
  links: { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" },
  relations,
  counts: { all: 5, confirmed: 3, inferred: 1, excluded: 1 },
};

function cells(): string[][] {
  const [, body] = screen.getAllByRole("rowgroup");
  return within(body as HTMLElement)
    .queryAllByRole("row")
    .map((row) => Array.from(row.children, (cell) => cell.textContent));
}

function stateButtons(): string[] {
  return within(screen.getByRole("group", { name: "状態で絞る" }))
    .getAllByRole("button")
    .map((b) => b.textContent);
}

function search(text: string) {
  fireEvent.change(screen.getByRole("searchbox", { name: "テーブル名で絞る" }), { target: { value: text } });
}

describe("リレーション定義", () => {
  it("状態ごとの数をデザインと同じ「すべて N」の形でボタンに出し、関連を Go の並びのまま 6 つの欄で出す", () => {
    render(<App data={data} />);

    expect(stateButtons()).toStrictEqual(["すべて 5", "確認済み 3", "推定 1", "除外 1"]);
    expect(Array.from(screen.getAllByRole("columnheader"), (h) => h.textContent)).toStrictEqual([
      "指している列",
      "指されている先",
      "状態",
      "推定との比較",
      "根拠・理由",
      "追加した版",
    ]);
    expect(cells()).toStrictEqual([
      ["orders.billing_ref", "invoices.invoice_no", "確認済み", "漏れ", "列名からは推定できず、コードで発見", "1.0.21"],
      [
        "audit_logs.target_id",
        "targets.id",
        "除外",
        "誤り",
        "種類ごとに別テーブルを指すため参照ではない",
        "分からない",
      ],
      ["order_items.order_id", "orders.id", "推定", "―", "まだ確かめていません", "1.0.15"],
      [
        "orders.customer_id",
        "customers.id",
        "確認済み",
        "一致",
        "外部キーの制約 fk&#1OrderService の取引先の取得",
        "1.0.15",
      ],
      [
        "sales.lines.(order_id, line_no)",
        "sales.order_lines.(order_id, no)",
        "確認済み",
        "一致",
        "外部キーの制約 fk_lines",
        "1.0.15",
      ],
    ]);
  });

  it("ER 図に線を描く関連は、全体の図でその関連を選んで開くリンクにし、除外の関連はリンクにしない", () => {
    render(<App data={data} />);

    const links = screen.getAllByRole("link").filter((a) => a.closest("table") !== null);
    expect(links.map((a) => a.textContent)).toStrictEqual([
      "orders.billing_ref",
      "order_items.order_id",
      "orders.customer_id",
      "sales.lines.(order_id, line_no)",
    ]);
    const href = links[2]?.getAttribute("href") ?? "";
    const params = new URLSearchParams(href.slice(href.indexOf("#") + 1));
    expect(href.startsWith("index.html#")).toBe(true);
    expect([params.get("view"), params.get("relation")]).toStrictEqual(["full", '"public"."orders" "fk&#1"']);
    expect(screen.getByText(/押しても移りません/u)).toBeTruthy();
  });

  it.each([
    { name: "状態で絞る", filter: "推定 1", query: "", want: ["order_items.order_id"] },
    {
      name: "指している列のテーブルの名前で、大文字と小文字を区別せずに絞る",
      filter: "",
      query: " AUDIT ",
      want: ["audit_logs.target_id"],
    },
    {
      name: "指されている先のテーブルの名前でも絞る",
      filter: "",
      query: "invoices",
      want: ["orders.billing_ref"],
    },
    {
      name: "状態とテーブルの名前の両方で絞る",
      filter: "確認済み 3",
      query: "order",
      want: ["orders.billing_ref", "orders.customer_id", "sales.lines.(order_id, line_no)"],
    },
  ])("$name", ({ filter, query, want }) => {
    render(<App data={data} />);

    if (filter !== "") {
      fireEvent.click(screen.getByRole("button", { name: filter }));
    }
    search(query);

    expect(cells().map((row) => row[0])).toStrictEqual(want);
    expect(stateButtons()).toStrictEqual(["すべて 5", "確認済み 3", "推定 1", "除外 1"]);
  });

  it("絞って何も無ければそう出し、関連が無い版では関連が無いと出す", () => {
    const { unmount } = render(<App data={data} />);
    search("payments");
    expect(cells()).toStrictEqual([]);
    expect(screen.getByText("条件に合う関連がありません。")).toBeTruthy();
    unmount();

    render(<App data={{ ...data, relations: [], counts: { all: 0, confirmed: 0, inferred: 0, excluded: 0 } }} />);
    expect(stateButtons()).toStrictEqual(["すべて 0", "確認済み 0", "推定 0", "除外 0"]);
    expect(screen.getByText("関連がありません。")).toBeTruthy();
    expect(screen.queryByText(/押しても移りません/u)).toBeNull();
  });
});

describe("リレーション定義のテーブル名で絞る", () => {
  // 引用符を含むテーブル（表示は "order""items"）と、語末のシグマのあるテーブル（ΟΣ。小文字にすると ος）
  const named: RelationRow[] = [
    relation({
      key: "quoted",
      tableLabel: '"order""items"',
      tableName: 'order"items',
      columnLabels: ["parent_id"],
      referencedTableLabel: "parents",
      referencedTableName: "parents",
    }),
    relation({
      key: "child",
      tableLabel: "children",
      tableName: "children",
      columnLabels: ["item_id"],
      referencedTableLabel: '"order""items"',
      referencedTableName: 'order"items',
    }),
    relation({
      key: "greek",
      tableLabel: "ΟΣ",
      tableName: "ΟΣ",
      columnLabels: ["parent_id"],
      referencedTableLabel: "parents",
      referencedTableName: "parents",
    }),
    relation({
      key: "schemas",
      tableLabel: '"a""b"."c""d"',
      tableSchema: 'a"b',
      tableName: 'c"d',
      columnLabels: ["x_id"],
      referencedTableLabel: 'billing."e.f"',
      referencedTableSchema: "billing",
      referencedTableName: "e.f",
    }),
  ];

  it.each([
    { query: 'order"items', want: ['"order""items".parent_id', "children.item_id"] },
    { query: '"order""items"', want: ['"order""items".parent_id', "children.item_id"] },
    { query: 'ORDER"I', want: ['"order""items".parent_id', "children.item_id"] },
    { query: "Σ", want: ["ΟΣ.parent_id"] },
    { query: "σ", want: ["ΟΣ.parent_id"] },
    { query: "ς", want: ["ΟΣ.parent_id"] },
    { query: "οσ", want: ["ΟΣ.parent_id"] },
    { query: 'a"b', want: ['"a""b"."c""d".x_id'] },
    { query: 'A"B.C"D', want: ['"a""b"."c""d".x_id'] },
    { query: "billing.e.f", want: ['"a""b"."c""d".x_id'] },
    { query: "public.parents", want: ['"order""items".parent_id', "ΟΣ.parent_id"] },
  ])(
    "テーブルの実際の名前・実際の「<スキーマ>.<名前>」・表示の名前で、大文字と小文字を畳んで絞る（$query）",
    ({ query, want }) => {
      render(<App data={{ ...data, relations: named }} />);
      search(query);

      expect(cells().map((row) => row[0])).toStrictEqual(want);
    },
  );
});
