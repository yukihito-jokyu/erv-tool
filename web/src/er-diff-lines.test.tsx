import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { v1022 } from "./diagram-fixture";
import { ErDiff, Legend } from "./er-diff";

afterEach(cleanup);

const selection = { selected: null, onSelect: vi.fn<(id: string) => void>() };

// linkOf は、箱 box の列 name の行に付いた、線の両端の列の class を返す。
function linkOf(box: string, name: string): string {
  const row = Array.from(screen.getByRole("article", { name: box }).children).find(
    (r) => r.querySelector(".diagram-col-name")?.textContent === name,
  );
  return [...(row?.classList ?? [])].filter((c) => c.startsWith("diagram-row--link")).join(" ");
}

describe("ER 図「差分のみ」の関連の線", () => {
  it("V1_0_22：線を箱の下に描き、線ごとに読み上げの名前を付ける", () => {
    render(<ErDiff tables={v1022} selection={selection} />);

    const lines = screen.getAllByRole("img");
    expect(lines.map((line) => line.getAttribute("aria-label"))).toStrictEqual([
      "invoices.customer_id から customers.id へ、外部キー、N:1・必須",
      "orders.customer_id から customers.id へ、外部キー、N:1・任意",
      "削除した legacy_bills.customer_id から customers.id へ、外部キー、N:1・必須",
    ]);
    const [firstBox] = screen.getAllByRole("article");
    for (const line of lines) {
      expect(firstBox === undefined ? 0 : line.compareDocumentPosition(firstBox)).toBe(
        Node.DOCUMENT_POSITION_FOLLOWING,
      );
    }
  });

  it("V1_0_22：線の両端の列を、線の出入りする側で強調する。削除の線の端は削除の色にする", () => {
    render(<ErDiff tables={v1022} selection={selection} />);

    expect(linkOf("invoices 請求書（追加）", "customer_id")).toBe("diagram-row--link-right");
    expect(linkOf("legacy_bills 旧請求(廃止)（削除）", "customer_id")).toBe(
      "diagram-row--link-right diagram-row--link-dropped",
    );
    expect(linkOf("customers 取引先", "id")).toBe("diagram-row--link-left");
    expect(linkOf("orders 注文（変更）", "id")).toBe("");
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
