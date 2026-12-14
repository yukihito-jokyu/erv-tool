import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import { column, table, v1022 } from "./diagram-fixture";
import type { DiagramTable, ErPageData, ForeignKey } from "./page-data";

afterEach(() => {
  cleanup();
  globalThis.history.replaceState(null, "", "/");
});

const toOrders: ForeignKey = {
  key: "",
  columns: ["order_id"],
  columnLabels: ["order_id"],
  table: "public.orders",
  referencedColumns: ["id"],
  referencedColumnLabels: ["id"],
  referencing: "many",
  referenced: "zeroOrOne",
  dropped: false,
  state: "inferred",
  detail: {
    inference: "列名 order_id から orders を指すと推定",
    grounds: [],
    since: "1.0.15",
    requests: [],
    recordNotes: [],
  },
};

// orderItems は、V1_0_22 で変わった orders を、外部キーの無い order_id で指すと推定した、関わるだけのテーブル（デザインの Full）。
const orderItems = table("order_items", {
  comment: "注文の明細",
  status: "neighbor",
  columns: [
    column("id", "bigint", { primaryKey: true, inKeys: true }),
    column("order_id", "bigint", { inKeys: true }),
    column("quantity", "integer"),
  ],
  foreignKeys: [toOrders],
});

const diagram: DiagramTable[] = [...v1022, orderItems];

const data: ErPageData = {
  screen: "er",
  version: "1.0.22",
  prev: null,
  next: null,
  links: { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" },
  versions: [],
  diagram,
  panel: { file: "V1_0_22__add_invoices.sql", description: "請求書を発行する。", objectChanges: [] },
  unchanged: [],
  groups: [
    {
      name: "注文と請求",
      tables: [
        { id: "public.customers", keyRows: 2, allRows: 8, keyRowsNoTenant: 2, allRowsNoTenant: 8 },
        { id: "public.orders", keyRows: 6, allRows: 10, keyRowsNoTenant: 6, allRowsNoTenant: 10 },
        { id: "public.order_items", keyRows: 3, allRows: 3, keyRowsNoTenant: 3, allRowsNoTenant: 3 },
        { id: "public.invoices", keyRows: 6, allRows: 6, keyRowsNoTenant: 6, allRowsNoTenant: 6 },
      ],
    },
  ],
  tenantColumns: false,
};

const inferredLine = "order_items.order_id から orders.id へ、推定、N:1・任意";
const ordersLine = "orders.customer_id から customers.id へ、確認済み、N:1・任意";

function pick(label: string) {
  fireEvent.click(screen.getByRole("button", { name: `${label} を選ぶ` }));
}

function facts(): Record<string, string> {
  const panel = screen.getByRole("complementary", { name: "関連の詳細" });
  const out: Record<string, string> = {};
  for (const term of within(panel).getAllByRole("term")) {
    out[term.textContent ?? ""] = term.nextElementSibling?.textContent ?? "";
  }
  return out;
}

function lineClasses(label: string): string[] {
  return Array.from(screen.getByRole("img", { name: label }).classList);
}

function row(box: string, name: string): Element | undefined {
  return Array.from(screen.getByRole("article", { name: box }).children).find(
    (r) => r.querySelector(".diagram-col-name")?.textContent === name,
  );
}

function boxClasses(box: string): string[] {
  return Array.from(screen.getByRole("article", { name: box }).classList);
}

// withTenantLine は、t に、テナントの列 tenant_id から出る線 line を持たせる。線の端の tenant_id は、Go が「主キーと変更」でも
// 出す列にする
function withTenantLine(t: DiagramTable, line: ForeignKey): DiagramTable {
  const columns = t.columns.map((c) => (c.name === "tenant_id" ? { ...c, inKeys: true } : c));
  return { ...t, columns, foreignKeys: [line] };
}

describe("ER 図で関連を選ぶ", () => {
  it("差分のみ：推定の線を押すと、右に状態・関連の数・erv の推定・根拠・列の追加の版を出す", () => {
    render(<App data={data} />);

    pick(inferredLine);

    expect(screen.queryByRole("complementary", { name: "版の説明" })).toBeNull();
    const panel = screen.getByRole("complementary", { name: "関連の詳細" });
    expect(within(panel).getByRole("heading").textContent).toBe("order_items.order_id→ orders.id");
    expect(facts()).toStrictEqual({
      状態: "推定",
      関連の数: "N:1・任意",
      "erv の推定": "列名 order_id から orders を指すと推定",
      確かめた根拠: "まだありません",
      列の追加: "1.0.15",
    });
  });

  it("選んだ線を太くし、ほかの線と、両端でない箱を薄くする。両端の箱と列を強調する", () => {
    render(<App data={data} />);

    pick(inferredLine);

    expect(lineClasses(inferredLine)).toContain("diagram-line--selected");
    expect(lineClasses(ordersLine)).toContain("diagram-line--faded");
    expect(boxClasses("order_items 注文の明細")).toContain("diagram-table--relation-end");
    expect(boxClasses("orders 注文（変更）")).toContain("diagram-table--relation-end");
    expect(boxClasses("invoices 請求書（追加）")).toContain("diagram-table--faded");
    expect(row("order_items 注文の明細", "order_id")?.classList.contains("diagram-row--chosen")).toBe(true);
    expect(row("orders 注文（変更）", "id")?.classList.contains("diagram-row--chosen")).toBe(true);
    expect(row("orders 注文（変更）", "customer_id")?.classList.contains("diagram-row--chosen")).toBe(false);
    expect(screen.getByRole("button", { name: `${inferredLine} を選ぶ` }).getAttribute("aria-pressed")).toBe("true");
  });

  it("外部キーの線は、制約と記録の根拠を並べる", () => {
    render(<App data={data} />);

    pick(ordersLine);

    expect(facts()).toStrictEqual({
      状態: "確認済み",
      関連の数: "N:1・任意",
      "erv の推定": "列名 customer_id から customers を指すと推定",
      確かめた根拠: "外部キーの制約 fk_orders_customer_idOrderService の取引先の取得",
      列の追加: "1.0.20",
    });
  });

  it("列を足した版が分からなければ、列の追加を出さない", () => {
    const unknown = {
      ...toOrders,
      detail: {
        inference: "列名からはこの関連を推定していません",
        grounds: [],
        since: "",
        requests: [],
        recordNotes: [],
      },
    };
    render(<App data={{ ...data, diagram: [...v1022, { ...orderItems, foreignKeys: [unknown] }] }} />);

    pick(inferredLine);

    expect(Object.keys(facts())).toStrictEqual(["状態", "関連の数", "erv の推定", "確かめた根拠"]);
  });

  it("詳細の無い線（消したテーブルの線と、詳細を持たない線）は選べない", () => {
    const noDetail = { ...toOrders, detail: null };
    render(<App data={{ ...data, diagram: [...v1022, { ...orderItems, foreignKeys: [noDetail] }] }} />);

    const names = screen.getAllByRole("button", { name: / を選ぶ$/u }).map((b) => b.getAttribute("aria-label"));
    expect(names.some((name) => name?.startsWith("削除した ") === true)).toBe(false);
    expect(names).not.toContain(`${inferredLine} を選ぶ`);
    expect(names).toContain(`${ordersLine} を選ぶ`);
  });

  it("Esc か戻るボタンで版の説明に戻る。もう一度押すと外す", () => {
    render(<App data={data} />);

    pick(inferredLine);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();
    expect(lineClasses(ordersLine)).not.toContain("diagram-line--faded");

    pick(inferredLine);
    fireEvent.click(screen.getByRole("button", { name: "1.0.22 の説明に戻る（Esc）" }));
    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();

    pick(inferredLine);
    pick(inferredLine);
    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();
  });

  it("Enter と Space でも選べる", () => {
    render(<App data={data} />);

    fireEvent.keyDown(screen.getByRole("button", { name: `${inferredLine} を選ぶ` }), { key: "Enter" });
    expect(screen.getByRole("complementary", { name: "関連の詳細" })).toBeDefined();

    fireEvent.keyDown(screen.getByRole("button", { name: `${ordersLine} を選ぶ` }), { key: " " });
    expect(facts().状態).toBe("確認済み");
  });

  it("箱を選ぶと関連の選択を外し、関連を選ぶと箱の選択を外す", () => {
    render(<App data={data} />);

    pick(inferredLine);
    fireEvent.click(screen.getByRole("button", { name: "orders を選ぶ" }));
    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();
    expect(boxClasses("orders 注文（変更）")).toContain("diagram-table--selected");

    pick(inferredLine);
    expect(boxClasses("orders 注文（変更）")).not.toContain("diagram-table--selected");
  });

  it("選んだ線を「推定の関連」で隠すと、版の説明に戻る", () => {
    render(<App data={data} />);

    pick(inferredLine);
    fireEvent.click(screen.getByRole("checkbox", { name: "推定の関連" }));

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();
    expect(document.querySelector(".diagram-table--faded")).toBeNull();

    fireEvent.click(screen.getByRole("checkbox", { name: "推定の関連" }));
    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();
  });

  it("全体：線を押すと詳細を出し、選んだ線の両端の列だけを強調する", () => {
    globalThis.history.replaceState(null, "", "/#view=full");
    render(<App data={data} />);
    expect(document.querySelector(".diagram-row--chosen")).toBeNull();

    pick(inferredLine);

    expect(facts().状態).toBe("推定");
    expect(row("order_items 注文の明細", "order_id")?.classList.contains("diagram-row--chosen")).toBe(true);
    const chosen = Array.from(document.querySelectorAll(".diagram-row--chosen"), (r) => {
      const box = r.closest("article")?.getAttribute("aria-label") ?? "";
      return `${box}: ${r.querySelector(".diagram-col-name")?.textContent ?? ""}`;
    });
    expect(chosen).toStrictEqual(["orders 注文（変更）: id", "order_items 注文の明細: order_id"]);
  });

  it("選んだまま表示範囲を変えても、その線を描いていれば詳細を出したままにする", () => {
    render(<App data={data} />);

    pick(inferredLine);
    fireEvent.click(screen.getByRole("button", { name: "全体" }));

    expect(facts().状態).toBe("推定");
  });
});

describe("ER 図で関連を選ぶ：テナントの列の線", () => {
  const tenantLine = "customers.tenant_id から tenants.id へ、推定、N:1・任意";
  const toTenants = { ...toOrders, columns: ["tenant_id"], columnLabels: ["tenant_id"], table: "public.tenants" };
  const customers = diagram.find((t) => t.name === "customers");
  const tenants = table("tenants", {
    status: "unchanged",
    columns: [column("id", "bigint", { primaryKey: true, inKeys: true })],
  });
  const withTenants: ErPageData = {
    ...data,
    diagram: diagram.map((t) => (t === customers ? withTenantLine(t, toTenants) : t)),
    unchanged: [tenants],
    groups: [
      ...data.groups,
      {
        name: "テナント",
        tables: [{ id: "public.tenants", keyRows: 1, allRows: 1, keyRowsNoTenant: 1, allRowsNoTenant: 1 }],
      },
    ],
    tenantColumns: true,
  };

  it("全体で選び、「テナントの列」を隠すと、版の説明に戻る", () => {
    globalThis.history.replaceState(null, "", "/#view=full&tenants=shown");
    render(<App data={withTenants} />);

    pick(tenantLine);
    expect(facts().状態).toBe("推定");
    fireEvent.click(screen.getByRole("checkbox", { name: "テナントの列" }));

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();
  });

  it("全体で選び、その線を描かない差分のみに変えると、版の説明に戻る", () => {
    globalThis.history.replaceState(null, "", "/#view=full&tenants=shown");
    render(<App data={withTenants} />);

    pick(tenantLine);
    fireEvent.click(screen.getByRole("button", { name: "差分のみ" }));

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeDefined();
  });
});

describe("リレーション定義の行から開く", () => {
  const linked: ErPageData = {
    ...data,
    diagram: [...v1022, { ...orderItems, foreignKeys: [{ ...toOrders, key: '"public"."order_items" "k&#"' }] }],
  };

  it("# の relation の鍵の線を選んで開き、# からは relation を消して表示だけを残す", () => {
    globalThis.history.replaceState(
      null,
      "",
      `/#${new URLSearchParams({ view: "full", relation: '"public"."order_items" "k&#"' }).toString()}`,
    );
    render(<App data={linked} />);

    expect(facts()["erv の推定"]).toBe("列名 order_id から orders を指すと推定");
    expect(lineClasses(inferredLine)).toContain("diagram-line--selected");
    expect(screen.getByRole("group", { name: "表示範囲" }).querySelector('[aria-pressed="true"]')?.textContent).toBe(
      "全体",
    );
    expect(globalThis.location.hash).toBe("#view=full");
  });

  it("鍵の線が無ければ何も選ばず、版の説明を出す", () => {
    globalThis.history.replaceState(null, "", "/#view=full&relation=missing");
    render(<App data={linked} />);

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeTruthy();
    expect(screen.queryByRole("complementary", { name: "関連の詳細" })).toBeNull();
    expect(globalThis.location.hash).toBe("#view=full");
  });
});
