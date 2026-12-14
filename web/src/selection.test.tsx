import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import { v1022 } from "./diagram-fixture";
import type { Links } from "./page-data";

const links: Links = {
  er: "index.html",
  relations: "relations.html",
  history: "history.html",
  sqlFlow: "sql-flow.html",
};

afterEach(cleanup);

function selectedBoxes(): string[] {
  return Array.from(document.querySelectorAll(".diagram-table--selected"), (el) => el.getAttribute("aria-label") ?? "");
}

function pressedCards(): string[] {
  const cards = screen.getByRole("list", { name: "テーブルの変更" });
  return within(cards)
    .getAllByRole("button")
    .filter((b) => b.getAttribute("aria-pressed") === "true")
    .map((b) => b.querySelector(".change-card-name")?.textContent ?? "");
}

describe("ER 図の画面で選んだテーブル", () => {
  const panel = { file: "V1_0_22__add_invoices.sql", description: "請求書を発行する。", objectChanges: [] };

  function renderV1022() {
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
          panel,
          unchanged: [],
          groups: [],
          tenantColumns: false,
        }}
      />,
    );
  }

  it("箱を押すと、その箱とパネルのカードを強調する。もう一度押すと外す", () => {
    renderV1022();
    expect(selectedBoxes()).toStrictEqual([]);

    fireEvent.click(screen.getByRole("button", { name: "orders を選ぶ" }));
    expect(selectedBoxes()).toStrictEqual(["orders 注文（変更）"]);
    expect(pressedCards()).toStrictEqual(["orders"]);

    fireEvent.click(screen.getByRole("button", { name: "invoices を選ぶ" }));
    expect(pressedCards()).toStrictEqual(["invoices"]);

    fireEvent.click(screen.getByRole("button", { name: "invoices を選ぶ" }));
    expect(selectedBoxes()).toStrictEqual([]);
    expect(pressedCards()).toStrictEqual([]);
  });

  it("カードを押しても選べる。Esc で外す", () => {
    renderV1022();

    fireEvent.click(
      within(screen.getByRole("list", { name: "テーブルの変更" })).getByRole("button", { name: /^legacy_bills/u }),
    );
    expect(selectedBoxes()).toStrictEqual(["legacy_bills 旧請求(廃止)（削除）"]);

    fireEvent.keyDown(document, { key: "Escape" });
    expect(selectedBoxes()).toStrictEqual([]);
  });

  it("箱の行を押しても選べる", () => {
    renderV1022();

    fireEvent.click(screen.getByText("invoice_no"));
    expect(selectedBoxes()).toStrictEqual(["invoices 請求書（追加）"]);
  });

  it("カードの明細を押しても選べる。もう一度押すと外す", () => {
    renderV1022();

    fireEvent.click(screen.getByText("ix_orders_invoiced_at"));
    expect(selectedBoxes()).toStrictEqual(["orders 注文（変更）"]);
    expect(pressedCards()).toStrictEqual(["orders"]);

    fireEvent.click(screen.getByText("ix_orders_invoiced_at"));
    expect(selectedBoxes()).toStrictEqual([]);
  });

  it("関わるだけのテーブルはカードが無いので選べない", () => {
    renderV1022();

    expect(screen.queryByRole("button", { name: "customers を選ぶ" })).toBeNull();
  });

  it("箱の見出しと行の文字は、選ぶボタンを足しても変わらない", () => {
    renderV1022();

    const box = screen.getByRole("article", { name: "legacy_bills 旧請求(廃止)（削除）" });
    expect(box.querySelector(".diagram-head")?.textContent).toBe("− legacy_bills旧請求(廃止)削除");
  });
});
