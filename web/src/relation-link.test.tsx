import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import { column, newForeignKey, table, v1022 } from "./diagram-fixture";
import type { DiagramTable, ErPageData, ForeignKey } from "./page-data";

// リレーション定義の画面の行から、ER 図でその関連を選んで開く（#31）。

afterEach(() => {
  cleanup();
  globalThis.history.replaceState(null, "", "/");
});

const detail = (text: string): ForeignKey["detail"] => ({
  inference: text,
  grounds: [],
  since: "1.0.15",
  requests: [],
  recordNotes: [],
});

const toOrders = newForeignKey({
  key: '"public"."order_items" "k&#"',
  columns: ["order_id"],
  columnLabels: ["order_id"],
  table: "public.orders",
  referenced: "zeroOrOne",
  state: "inferred",
  detail: detail("列名 order_id から orders を指すと推定"),
});

const toTenants = newForeignKey({
  key: "tenant-key",
  columns: ["tenant_id"],
  columnLabels: ["tenant_id"],
  table: "public.tenants",
  referenced: "zeroOrOne",
  state: "inferred",
  detail: detail("列名 tenant_id から tenants を指すと推定"),
});

const orderItems = table("order_items", {
  comment: "注文の明細",
  status: "neighbor",
  columns: [column("id", "bigint", { primaryKey: true, inKeys: true }), column("order_id", "bigint", { inKeys: true })],
  foreignKeys: [toOrders],
});

// withTenantLine は、customers に、テナントの列 tenant_id から tenants への線を持たせる。線の端の列は、Go が「主キーと変更」でも
// 出す列にする
function withTenantLine(t: DiagramTable): DiagramTable {
  if (t.name !== "customers") {
    return t;
  }
  const columns = t.columns.map((c) => (c.name === "tenant_id" ? { ...c, inKeys: true } : c));
  return { ...t, columns, foreignKeys: [toTenants] };
}

// slot は、行の数を問わない枠。箱の高さはこの試験では見ない
const slot = (id: string) => ({ id, keyRows: 1, allRows: 1, keyRowsNoTenant: 1, allRowsNoTenant: 1 });

const data: ErPageData = {
  screen: "er",
  version: "1.0.22",
  prev: null,
  next: null,
  links: { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" },
  versions: [],
  diagram: [...v1022.map((t) => withTenantLine(t)), orderItems],
  panel: { file: "V1_0_22__add_invoices.sql", description: "請求書を発行する。", objectChanges: [] },
  unchanged: [table("tenants", { status: "unchanged" })],
  groups: [
    {
      name: "注文と請求",
      tables: [
        slot("public.customers"),
        slot("public.orders"),
        slot("public.order_items"),
        slot("public.invoices"),
        slot("public.tenants"),
      ],
    },
  ],
  tenantColumns: true,
};

function openAt(hash: string) {
  globalThis.history.replaceState(null, "", `/#${hash}`);
  render(<App data={data} />);
}

function inference(): string {
  const panel = screen.getByRole("complementary", { name: "関連の詳細" });
  return within(panel).getByText("erv の推定").nextElementSibling?.textContent ?? "";
}

function tenantsShown(): boolean {
  const box = screen.getByRole("checkbox", { name: "テナントの列" });
  return box instanceof HTMLInputElement && box.checked;
}

describe("リレーション定義の行から開く", () => {
  it("# の relation の鍵の線を全体の図で選んで開き、# からは relation を消して表示だけを残す", () => {
    openAt(new URLSearchParams({ view: "full", relation: '"public"."order_items" "k&#"' }).toString());

    expect(inference()).toBe("列名 order_id から orders を指すと推定");
    expect(screen.getByRole("button", { name: "全体" }).getAttribute("aria-pressed")).toBe("true");
    expect(tenantsShown()).toBe(false);
    expect(globalThis.location.hash).toBe("#view=full");
  });

  it("テナントの列から出る関連は、隠したテナントの列では線を描かないので、テナントの列を出して開く", () => {
    openAt("view=full&relation=tenant-key");

    expect(inference()).toBe("列名 tenant_id から tenants を指すと推定");
    expect(tenantsShown()).toBe(true);
    expect(globalThis.location.hash).toBe("#view=full&tenants=shown");
  });

  // dropped は、版で消したテーブル（テナントの列から出る線を持つ）。gone は、指す先が全体に無い外部キー。どちらも Go が全体に
  // 描かない（inFull が偽）とした線で、端がテナントの列でも、テナントの列を出さずに開く
  it.each([
    { name: "版で消したテーブルの外部キー", key: "dropped-key" },
    { name: "指す先が全体に無い外部キー", key: "gone-key" },
  ])("$name は全体に線が無いので、何も選ばず、テナントの列も出さない", ({ key }) => {
    const fromTenant = { columns: ["tenant_id"], columnLabels: ["tenant_id"], inFull: false };
    const dropped = table("old_temp", {
      status: "dropped",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("tenant_id", "bigint", { tenant: true }),
      ],
      foreignKeys: [newForeignKey({ ...fromTenant, key: "dropped-key", table: "public.tenants" })],
    });
    const gone = table("contacts", {
      status: "unchanged",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("tenant_id", "bigint", { tenant: true }),
      ],
      foreignKeys: [newForeignKey({ ...fromTenant, key: "gone-key", table: "public.gone" })],
    });
    globalThis.history.replaceState(null, "", `/#view=full&relation=${key}`);
    render(<App data={{ ...data, diagram: [...data.diagram, dropped], unchanged: [...data.unchanged, gone] }} />);

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeTruthy();
    expect(screen.queryByRole("complementary", { name: "関連の詳細" })).toBeNull();
    expect(tenantsShown()).toBe(false);
    expect(globalThis.location.hash).toBe("#view=full");
  });

  // # の表示（差分のみ・推定の関連を隠す）では、テナントの列を出してもその線を描かない。何も選ばないので、表示も変えない（#12）
  it.each([
    { name: "差分のみ", hash: "relation=tenant-key", after: "" },
    {
      name: "推定の関連を隠した全体",
      hash: "view=full&inferred=hidden&relation=tenant-key",
      after: "#view=full&inferred=hidden",
    },
  ])("$name の表示で描かない線は、何も選ばず、テナントの列も出さない", ({ hash, after }) => {
    openAt(hash);

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeTruthy();
    expect(screen.queryByRole("complementary", { name: "関連の詳細" })).toBeNull();
    expect(tenantsShown()).toBe(false);
    expect(globalThis.location.hash).toBe(after);
  });

  // 複合の外部キーは、テナントでない列の対だけでも線を描く。端の列にテナントの列があれば、隠したままでは端が見えないので、
  // テナントの列を出して開く
  it("端の列にテナントの列がある複合の外部キーは、隠したままでも線を描けるが、テナントの列を出して開く", () => {
    const tenantColumn = column("tenant_id", "bigint", { tenant: true, inKeys: true });
    const parent = table("parents", {
      columns: [column("id", "bigint", { primaryKey: true, inKeys: true }), tenantColumn],
    });
    const child = table("children", {
      columns: [column("parent_ref", "bigint", { foreignKey: true, inKeys: true }), tenantColumn],
      foreignKeys: [
        newForeignKey({
          key: "composite-key",
          columns: ["parent_ref", "tenant_id"],
          columnLabels: ["parent_ref", "tenant_id"],
          table: "public.parents",
          referencedColumns: ["id", "tenant_id"],
          referencedColumnLabels: ["id", "tenant_id"],
          detail: detail("外部キーの制約 composite_fk"),
        }),
      ],
    });
    globalThis.history.replaceState(null, "", "/#view=full&relation=composite-key");
    render(
      <App
        data={{
          ...data,
          diagram: [...data.diagram, parent, child],
          groups: [{ name: "親子", tables: [slot("public.parents"), slot("public.children")] }, ...data.groups],
        }}
      />,
    );

    expect(inference()).toBe("外部キーの制約 composite_fk");
    expect(tenantsShown()).toBe(true);
    expect(globalThis.location.hash).toBe("#view=full&tenants=shown");
  });

  // 版で消した外部キーは、差分のみに削除の線として描くが、選べない（#29）。選べない線は無いものと同じに扱う
  it("版で消した外部キーの線は選べないので、何も選ばず、テナントの列も出さない", () => {
    const removed = newForeignKey({
      key: "removed-key",
      columns: ["tenant_id"],
      columnLabels: ["tenant_id"],
      table: "public.tenants",
      dropped: true,
      inFull: false,
      detail: detail("外部キーの制約 removed_fk"),
    });
    const diagram = data.diagram.map((t) =>
      t.name === "customers" ? { ...t, status: "changed" as const, foreignKeys: [...t.foreignKeys, removed] } : t,
    );
    globalThis.history.replaceState(null, "", "/#relation=removed-key");
    const tenants = table("tenants", {
      status: "neighbor",
      columns: [column("id", "bigint", { primaryKey: true, inKeys: true })],
    });
    render(<App data={{ ...data, diagram: [...diagram, tenants], unchanged: [] }} />);

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeTruthy();
    expect(screen.queryByRole("complementary", { name: "関連の詳細" })).toBeNull();
    expect(tenantsShown()).toBe(false);
    expect(globalThis.location.hash).toBe("");
  });

  it("鍵の線が無ければ何も選ばず、版の説明を出す", () => {
    openAt("view=full&relation=missing");

    expect(screen.getByRole("complementary", { name: "版の説明" })).toBeTruthy();
    expect(screen.queryByRole("complementary", { name: "関連の詳細" })).toBeNull();
    expect(globalThis.location.hash).toBe("#view=full");
  });
});
