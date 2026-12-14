import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import { column, table, v1022 } from "./diagram-fixture";
import type { DiagramTable, ErPageData, ForeignKey } from "./page-data";
import { diffTables, fullRelations, withInferred } from "./relations";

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
  inFull: true,
  state: "inferred",
  detail: null,
};

// orderItems は、V1_0_22 で変わった orders を、外部キーの無い order_id で指すと推定した、関わるだけのテーブル（デザインの差分のみ）。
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
  version: "1_0_22",
  prev: "er-1_0_21.html",
  next: "er-1_0_23.html",
  links: { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" },
  versions: [],
  diagram,
  panel: null,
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

function lineLabels(): Array<string | null> {
  return screen.getAllByRole("img").map((line) => line.getAttribute("aria-label"));
}

function boxes(): string[] {
  return screen.getAllByRole("article").map((box) => box.getAttribute("aria-label") ?? "");
}

function itemsTop(): string {
  return screen.getByRole("article", { name: "order_items 注文の明細" }).style.top;
}

describe("relations：推定の関連を隠す", () => {
  it("隠すと推定の線を除き、推定の線だけで関わっていたテーブルを出さない。線の無い関わるテーブルは残す", () => {
    const lonely = table("lonely", { status: "neighbor" });
    const tables = [...diagram, lonely];

    expect(diffTables(tables, true)).toStrictEqual(tables);
    expect(diffTables(tables, false).map((t) => t.name)).toStrictEqual([
      "invoices",
      "orders",
      "legacy_bills",
      "customers",
      "lonely",
    ]);
  });

  it("テナントの列を隠すと、テナントの列だけを結ぶ線を除き、その線だけで関わっていたテーブルを出さない", () => {
    const tenants = table("tenants", { status: "neighbor" });
    const customers = table("customers", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("tenant_id", "bigint", { inKeys: true, tenant: true }),
      ],
      foreignKeys: [
        {
          ...toOrders,
          columns: ["tenant_id"],
          columnLabels: ["tenant_id"],
          table: "public.tenants",
        },
      ],
    });

    expect(diffTables([customers, tenants], true, false).map((t) => t.name)).toStrictEqual(["customers"]);
    expect(diffTables([customers, tenants], true, true).map((t) => t.name)).toStrictEqual(["customers", "tenants"]);
  });

  it("全体では、隠すと推定の線だけを除き、テーブルはそのまま", () => {
    const full = diagram.filter((t) => t.status !== "dropped");
    const shown = withInferred(full, false);

    expect(shown.map((t) => t.name)).toStrictEqual(full.map((t) => t.name));
    expect(fullRelations(shown).map((r) => `${r.from.name} -> ${r.to.name}`)).toStrictEqual([
      "invoices -> customers",
      "orders -> customers",
    ]);
    expect(fullRelations(full).map((r) => `${r.from.name} -> ${r.to.name}`)).toStrictEqual([
      "invoices -> customers",
      "orders -> customers",
      "order_items -> orders",
    ]);
  });
});

describe("ER 図の「推定の関連」", () => {
  it("差分のみ：推定の線を破線の印で描いて推定と読み、両端の列を推定の色で強調する", () => {
    render(<App data={data} />);

    expect(lineLabels()).toContain("order_items.order_id から orders.id へ、推定、N:1・任意");
    const line = screen.getByRole("img", { name: /^order_items\.order_id/u });
    expect(line.classList.contains("diagram-line--inferred")).toBe(true);
    const confirmed = screen.getByRole("img", { name: /^invoices\.customer_id/u });
    expect(confirmed.classList.contains("diagram-line--inferred")).toBe(false);

    const row = Array.from(screen.getByRole("article", { name: "order_items 注文の明細" }).children).find(
      (r) => r.querySelector(".diagram-col-name")?.textContent === "order_id",
    );
    expect(row?.classList.contains("diagram-row--link-inferred")).toBe(true);
    expect(row?.querySelector(".diagram-mark")?.textContent).toBe("");
  });

  it("差分のみ：外すと推定の線と、推定だけで関わるテーブルを消し、# に載せて版のリンクで持ち越す", () => {
    render(<App data={data} />);
    const check = screen.getByRole("checkbox", { name: "推定の関連" });
    expect((check as HTMLInputElement).checked).toBe(true);

    fireEvent.click(check);

    expect((check as HTMLInputElement).checked).toBe(false);
    expect(lineLabels().some((label) => label?.includes("推定") === true)).toBe(false);
    expect(boxes()).not.toContain("order_items 注文の明細");
    expect(globalThis.location.hash).toBe("#inferred=hidden");
    expect(screen.getByRole("link", { name: "次の版" }).getAttribute("href")).toBe("er-1_0_23.html#inferred=hidden");
  });

  it("全体：外すと推定の線だけを消し、箱の場所は変えない", () => {
    globalThis.history.replaceState(null, "", "/#view=full");
    render(<App data={data} />);
    const before = itemsTop();
    expect(lineLabels()).toContain("order_items.order_id から orders.id へ、推定、N:1・任意");

    fireEvent.click(screen.getByRole("checkbox", { name: "推定の関連" }));

    expect(lineLabels().some((label) => label?.includes("推定") === true)).toBe(false);
    expect(itemsTop()).toBe(before);
    expect(globalThis.location.hash).toBe("#view=full&inferred=hidden");
  });

  it("# で隠してあれば、開いたときから隠す", () => {
    globalThis.history.replaceState(null, "", "/#inferred=hidden");
    render(<App data={data} />);

    expect((screen.getByRole("checkbox", { name: "推定の関連" }) as HTMLInputElement).checked).toBe(false);
    expect(boxes()).not.toContain("order_items 注文の明細");
  });

  it("凡例に、確認済みの実線と推定の破線を並べる", () => {
    render(<App data={data} />);

    const legend = screen.getByRole("list", { name: "関連の線" });
    expect(Array.from(legend.children, (li) => li.textContent)).toStrictEqual(["確認済み", "推定"]);
    expect(legend.querySelector(".legend-line--inferred")).not.toBeNull();
  });

  it("版が無ければ「推定の関連」を出さない", () => {
    render(<App data={{ ...data, version: null }} />);

    expect(screen.queryByRole("checkbox", { name: "推定の関連" })).toBeNull();
  });
});
