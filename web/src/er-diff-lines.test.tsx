import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import css from "./app.css?raw";
import { column, table, v1022 } from "./diagram-fixture";
import { ErDiff } from "./er-diff";
import { Legend } from "./legend";
import type { ForeignKey, Multiplicity } from "./page-data";

afterEach(cleanup);

const selection = { selected: null, onSelect: vi.fn<(id: string) => void>() };

function rowOf(box: string, name: string): Element | undefined {
  return Array.from(screen.getByRole("article", { name: box }).children).find(
    (r) => r.querySelector(".diagram-col-name")?.textContent === name,
  );
}

// foreignKey は、own から target の referencedColumn を指す外部キー。名前は引用符の要らないものなので、label は名前のまま。
function foreignKey(
  own: string,
  target: string,
  referencedColumn: string,
  referenced: Multiplicity = "one",
): ForeignKey {
  return {
    key: "",
    columns: [own],
    columnLabels: [own],
    table: `public.${target}`,
    referencedColumns: [referencedColumn],
    referencedColumnLabels: [referencedColumn],
    referencing: "many",
    referenced,
    dropped: false,
    inFull: true,
    state: "confirmed",
    detail: null,
  };
}

function linkOf(box: string, name: string): string {
  const row = rowOf(box, name);
  return [...(row?.classList ?? [])].filter((c) => c.startsWith("diagram-row--link")).join(" ");
}

describe("ER 図「差分のみ」の関連の線", () => {
  it("V1_0_22：線を箱の下に描き、線ごとに読み上げの名前を付ける", () => {
    render(<ErDiff tables={v1022} tenants={false} selection={selection} />);

    const lines = screen.getAllByRole("img");
    expect(lines.map((line) => line.getAttribute("aria-label"))).toStrictEqual([
      "invoices.customer_id から customers.id へ、確認済み、N:1・必須",
      "orders.customer_id から customers.id へ、確認済み、N:1・任意",
      "削除した legacy_bills.customer_id から customers.id へ、確認済み、N:1・必須",
    ]);
    const [firstBox] = screen.getAllByRole("article");
    for (const line of lines) {
      expect(firstBox === undefined ? 0 : line.compareDocumentPosition(firstBox)).toBe(
        Node.DOCUMENT_POSITION_FOLLOWING,
      );
    }
  });

  it("V1_0_22：線の両端の列を、線の出入りする側で強調する。削除の線の端は削除の色にする", () => {
    render(<ErDiff tables={v1022} tenants={false} selection={selection} />);

    expect(linkOf("invoices 請求書（追加）", "customer_id")).toBe("diagram-row--link-right");
    expect(linkOf("legacy_bills 旧請求(廃止)（削除）", "customer_id")).toBe(
      "diagram-row--link-right diagram-row--link-dropped",
    );
    expect(linkOf("customers 取引先", "id")).toBe("diagram-row--link-left");
    expect(linkOf("orders 注文（変更）", "id")).toBe("");
  });

  it("V1_0_22：足したテーブルの線の端の列にも、変えたテーブルと同じ薄い地を付ける", () => {
    const style = document.createElement("style");
    style.textContent = css;
    document.head.append(style);
    try {
      render(<ErDiff tables={v1022} tenants={false} selection={selection} />);

      const background = (box: string) => {
        const row = rowOf(box, "customer_id");
        return row === undefined ? "" : getComputedStyle(row).backgroundColor;
      };
      expect(background("invoices 請求書（追加）")).toBe(background("orders 注文（変更）"));
      expect(background("invoices 請求書（追加）")).not.toBe("rgba(0, 0, 0, 0)");
    } finally {
      style.remove();
    }
  });

  it("同じ版で消した列に入る線は、その列の行を削除の色で強調する", () => {
    const parent = table("live_parent", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("code", "bigint", { change: "dropped", inKeys: true }),
      ],
    });
    const child = table("old_child", {
      status: "dropped",
      columns: [column("parent_code", "bigint", { foreignKey: true, inKeys: true })],
      foreignKeys: [foreignKey("parent_code", "live_parent", "code")],
    });
    render(<ErDiff tables={[parent, child]} tenants={false} selection={selection} />);

    expect(linkOf("live_parent（変更）", "code")).toBe("diagram-row--link-left diagram-row--link-dropped");
  });

  it.each([
    { tenants: false, want: [] },
    { tenants: true, want: ["customers.tenant_id から tenants.id へ、確認済み、N:1・必須"] },
  ])("テナントの列を出すのが $tenants なら、テナントの列から出る線は $want", ({ tenants, want }) => {
    const tenantsTable = table("tenants", { status: "neighbor" });
    const customers = table("customers", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("tenant_id", "bigint", { foreignKey: true, inKeys: true, tenant: true }),
        column("code", "text", { change: "added", inKeys: true }),
      ],
      foreignKeys: [foreignKey("tenant_id", "tenants", "id")],
    });
    render(<ErDiff tables={[customers, tenantsTable]} tenants={tenants} selection={selection} />);

    expect(screen.queryAllByRole("img").map((line) => line.getAttribute("aria-label"))).toStrictEqual(want);
  });

  it("指される側も 0 以上（期間付きの外部キー）の線は、N:N と読む", () => {
    const parent = table("parent", { status: "neighbor" });
    const child = table("child", {
      status: "added",
      columns: [column("id", "bigint", { primaryKey: true, foreignKey: true, inKeys: true })],
      foreignKeys: [foreignKey("id", "parent", "id", "many")],
    });
    render(<ErDiff tables={[child, parent]} tenants={false} selection={selection} />);

    expect(screen.getByRole("img").getAttribute("aria-label")).toBe("child.id から parent.id へ、確認済み、N:N・任意");
  });

  it("凡例に多重度の記号を並べる", () => {
    render(<Legend />);

    expect(
      within(screen.getByRole("list", { name: "多重度" }))
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toStrictEqual(["0 以上(多)", "0 か 1(任意)", "必ず 1(必須)"]);
  });
});
