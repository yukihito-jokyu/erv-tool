import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import { column, table, v1022 } from "./diagram-fixture";
import { rowHeight } from "./diff-layout";
import type { ErPageData, ForeignKey, Links } from "./page-data";

const customers = v1022.find((t) => t.name === "customers") ?? table("customers");

const links: Links = {
  er: "index.html",
  relations: "relations.html",
  history: "history.html",
  sqlFlow: "sql-flow.html",
};

afterEach(() => {
  cleanup();
  globalThis.history.replaceState(null, "", "/");
});

// data は、V1_0_22 の画面。差分のみのテーブルに、変わっていない tenants と、ビューの order_totals を足した。
const data: ErPageData = {
  screen: "er",
  version: "1_0_22",
  prev: "er-1_0_21.html",
  next: "er-1_0_23.html",
  links,
  versions: [
    { version: "1_0_21", href: "er-1_0_21.html", summary: { schema: "others", tables: 0, data: "" } },
    { version: "1_0_22", href: "er-1_0_22.html", summary: { schema: "tablesChanged", tables: 3, data: "" } },
  ],
  diagram: v1022,
  panel: { file: "V1_0_22__add_invoices.sql", description: "", objectChanges: [] },
  unchanged: [
    table("tenants", {
      status: "unchanged",
      columns: [column("id", "bigint", { primaryKey: true, inKeys: true }), column("name", "text")],
    }),
    table("order_totals", {
      comment: "取引先ごとの注文の合計",
      kind: "view",
      status: "unchanged",
      columns: [column("customer_id", "bigint"), column("total", "bigint")],
      constraints: 0,
    }),
  ],
  groups: [
    {
      name: "取引先",
      tables: [{ id: "public.customers", keyRows: 2, allRows: 8, keyRowsNoTenant: 2, allRowsNoTenant: 8 }],
    },
    {
      name: "注文と請求",
      tables: [
        { id: "public.orders", keyRows: 6, allRows: 10, keyRowsNoTenant: 6, allRowsNoTenant: 10 },
        { id: "public.legacy_bills", keyRows: 3, allRows: 3, keyRowsNoTenant: 3, allRowsNoTenant: 3 },
        { id: "public.invoices", keyRows: 6, allRows: 6, keyRowsNoTenant: 6, allRowsNoTenant: 6 },
      ],
    },
    {
      name: "未分類",
      tables: [
        { id: "public.tenants", keyRows: 2, allRows: 2, keyRowsNoTenant: 2, allRowsNoTenant: 2 },
        { id: "public.order_totals", keyRows: 1, allRows: 2, keyRowsNoTenant: 1, allRowsNoTenant: 2 },
      ],
    },
  ],
  tenantColumns: true,
};

// longBandRepeat は、「受注管理」を並べて、設定で書ける最も長い 100 文字の帯の名前にする回数。
const longBandRepeat = 25;

// tallCustomers は、customers の枠の高さを、主キーと変更でテナントの列を隠すと 3 行、出すと 5 行にした帯。
const grownRows = 2;
const tallCustomers = data.groups.map((g, i) =>
  i === 0 ? { ...g, tables: g.tables.map((t) => ({ ...t, keyRows: 5, keyRowsNoTenant: 3 })) } : g,
);

function topOf(name: RegExp): number {
  return Number(screen.getByRole("article", { name }).style.top.replace("px", ""));
}

function rowsOf(name: string): string[] {
  return Array.from(screen.getByRole("article", { name }).children, (row) => row.textContent).slice(1);
}

function pressed(group: string): string {
  return (
    within(screen.getByRole("group", { name: group }))
      .getAllByRole("button")
      .find((b) => b.getAttribute("aria-pressed") === "true")?.textContent ?? ""
  );
}

describe("ER 図「全体」", () => {
  it("既定は差分のみで、全体に切り替えると全部のテーブルを帯ごとに出す", () => {
    render(<App data={data} />);
    expect(pressed("表示範囲")).toBe("差分のみ");
    expect(screen.queryByRole("article", { name: "tenants" })).toBeNull();
    expect(screen.queryByRole("group", { name: "箱に出す列" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "全体" }));

    expect(pressed("表示範囲")).toBe("全体");
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("1_0_22全体・5 テーブル");
    expect(
      within(screen.getByRole("main"))
        .getAllByRole("heading", { level: 2 })
        .map((h) => h.textContent),
    ).toStrictEqual(["取引先", "注文と請求", "未分類"]);
    expect(screen.getByRole("article", { name: "tenants" })).toBeDefined();
    expect(screen.queryByRole("list", { name: "凡例" })).toBeNull();
    expect(pressed("箱に出す列")).toBe("主キーと変更");
  });

  it("版で消したテーブルの枠は空けておき、ほかの箱は動かさない", () => {
    render(<App data={data} />);
    const diff = screen.getByRole("article", { name: /^legacy_bills/u });
    expect(diff.className).toContain("diagram-table--dropped");

    fireEvent.click(screen.getByRole("button", { name: "全体" }));

    expect(screen.queryByRole("article", { name: /^legacy_bills/u })).toBeNull();
    const orders = screen.getByRole("article", { name: /^orders/u }).style;
    const invoices = screen.getByRole("article", { name: /^invoices/u }).style;
    expect([invoices.left, invoices.top]).toStrictEqual(["560px", orders.top]);
  });

  it("版の外部キーをすべて線で描き、消したテーブルへの線と版で消えた外部キーと隠したテナントの列から出る線は描かない。線の両端は強調しない", () => {
    const toTenants: ForeignKey = {
      key: "",
      columns: ["tenant_id"],
      columnLabels: ["tenant_id"],
      table: "public.tenants",
      referencedColumns: ["id"],
      referencedColumnLabels: ["id"],
      referencing: "many",
      referenced: "zeroOrOne",
      dropped: false,
      inFull: true,
      state: "confirmed",
      detail: null,
    };
    const foreignKeys: Record<string, ForeignKey[]> = {
      customers: [toTenants],
      orders: [...(v1022.find((t) => t.name === "orders")?.foreignKeys ?? []), { ...toTenants, dropped: true }],
    };
    const diagram = v1022.map((t) =>
      Object.assign(structuredClone(t), { foreignKeys: foreignKeys[t.name] ?? t.foreignKeys }),
    );
    render(<App data={{ ...data, diagram }} />);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));

    const tenantLine = "customers.tenant_id から tenants.id へ、確認済み、N:1・任意";
    expect(screen.getAllByRole("img").map((line) => line.getAttribute("aria-label"))).toStrictEqual([
      "invoices.customer_id から customers.id へ、確認済み、N:1・必須",
      "orders.customer_id から customers.id へ、確認済み、N:1・任意",
    ]);

    fireEvent.click(screen.getByRole("checkbox", { name: "テナントの列" }));
    fireEvent.click(screen.getByRole("button", { name: "すべての列" }));

    expect(screen.getAllByRole("img").map((line) => line.getAttribute("aria-label"))).toContain(tenantLine);
    expect(document.querySelectorAll('[class*="diagram-row--link"]')).toHaveLength(0);
  });

  it("帯の見出しは 1 行に収め、名前の全体を title で見せる", () => {
    const name = "受注管理".repeat(longBandRepeat);
    render(<App data={{ ...data, groups: data.groups.map((g, i) => (i === 0 ? { ...g, name } : g)) }} />);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));

    expect(screen.getByRole("heading", { level: 2, name }).title).toBe(name);
  });

  it("列を「すべての列」にすると、変わっていない列も出す", () => {
    render(<App data={data} />);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));
    expect(rowsOf("customers 取引先")).toStrictEqual(["PKidbigint", "ほか 7 列"]);

    fireEvent.click(screen.getByRole("button", { name: "すべての列" }));

    expect(rowsOf("customers 取引先")).toHaveLength(customers.columns.length);
    expect(rowsOf("customers 取引先")[1]).toBe("codetext");
    expect(rowsOf("customers 取引先").at(-1)).toBe("ほか 1 列");
  });

  it("ビューに VIEW の印を付け、変わっていないテーブルは選べない", () => {
    render(<App data={data} />);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));

    const view = screen.getByRole("article", { name: "order_totals 取引先ごとの注文の合計" });
    expect(within(view).getByTitle("ビュー").textContent).toBe("VIEW");
    expect(within(screen.getByRole("article", { name: "tenants" })).queryByRole("button")).toBeNull();
    expect(screen.getByRole("button", { name: "orders を選ぶ" })).toBeDefined();
  });

  it("切り替えを URL の # に書き、前後の版と版の一覧のリンクで持ち越す", () => {
    render(<App data={data} />);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));
    fireEvent.click(screen.getByRole("button", { name: "すべての列" }));

    const hash = "#view=full&columns=all";
    expect(globalThis.location.hash).toBe(hash);
    expect(screen.getByRole("link", { name: "前の版" }).getAttribute("href")).toBe(`er-1_0_21.html${hash}`);
    expect(screen.getByRole("link", { name: "次の版" }).getAttribute("href")).toBe(`er-1_0_23.html${hash}`);
    const list = screen.getByRole("navigation", { name: "版(古い順)" });
    expect(
      within(list)
        .getAllByRole("link")
        .map((a) => a.getAttribute("href")),
    ).toStrictEqual([`er-1_0_21.html${hash}`, `er-1_0_22.html${hash}`]);

    fireEvent.click(screen.getByRole("button", { name: "差分のみ" }));
    expect(globalThis.location.hash).toBe("#columns=all");
  });

  it("利用者が # を書き換えたら、表示を読み直す", () => {
    render(<App data={data} />);
    expect(pressed("表示範囲")).toBe("差分のみ");

    act(() => {
      globalThis.history.replaceState(null, "", "/#view=full");
      globalThis.dispatchEvent(new HashChangeEvent("hashchange"));
    });

    expect(pressed("表示範囲")).toBe("全体");
  });

  it("URL の # に全体があれば、開いたときから全体を出す", () => {
    globalThis.history.replaceState(null, "", "/#view=full&columns=all");
    render(<App data={data} />);

    expect(pressed("表示範囲")).toBe("全体");
    expect(pressed("箱に出す列")).toBe("すべての列");
    expect(rowsOf("tenants")).toStrictEqual(["PKidbigint", "nametext"]);
  });
});

describe("ER 図「全体」のテナントの列", () => {
  it("「テナントの列」を入れると、テナントの列を出し、箱の場所は変えない", () => {
    render(<App data={data} />);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));
    fireEvent.click(screen.getByRole("button", { name: "すべての列" }));
    const check = screen.getByRole("checkbox", { name: "テナントの列" });
    expect((check as HTMLInputElement).checked).toBe(false);
    const before = screen.getByRole("article", { name: /^orders/u }).style.top;

    fireEvent.click(check);

    expect((check as HTMLInputElement).checked).toBe(true);
    expect(rowsOf("customers 取引先")[1]).toBe("tenant_idbigint");
    expect(rowsOf("customers 取引先")).not.toContain("ほか 1 列");
    expect(screen.getByRole("article", { name: /^orders/u }).style.top).toBe(before);
    expect(globalThis.location.hash).toBe("#view=full&columns=all&tenants=shown");
    expect(screen.getByRole("link", { name: "次の版" }).getAttribute("href")).toBe(
      "er-1_0_23.html#view=full&columns=all&tenants=shown",
    );
  });

  it("全体の枠の高さは、テナントの列を出すか隠すかで、Go が渡した方の最大を使う", () => {
    render(<App data={{ ...data, groups: tallCustomers }} />);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));
    const hidden = topOf(/^orders/u);

    fireEvent.click(screen.getByRole("checkbox", { name: "テナントの列" }));

    expect(topOf(/^orders/u)).toBe(hidden + grownRows * rowHeight);
  });

  it("設定にテナントの列の型が無ければ、「テナントの列」を出さない", () => {
    render(<App data={{ ...data, tenantColumns: false }} />);

    expect(screen.queryByRole("checkbox", { name: "テナントの列" })).toBeNull();
  });
});
