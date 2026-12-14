import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { places } from "./change-places";
import { change, column, table, v1022 } from "./diagram-fixture";
import type { DiagramTable, Panel } from "./page-data";
import { changeKinds } from "./change-kind";
import { VersionPanel } from "./version-panel";

afterEach(cleanup);

const panel: Panel = {
  file: "V1_0_22__add_invoices.sql",
  description: "注文から請求書を発行できるようにします。旧方式の legacy_bills は使われなくなったため削除します。",
  objectChanges: [],
};

function renderPanel(p: Panel, tables: DiagramTable[], selected: string | null = null) {
  const onSelect = vi.fn<(id: string) => void>();
  render(<VersionPanel panel={p} tables={tables} selected={selected} onSelect={onSelect} />);
  return { aside: screen.getByRole("complementary", { name: "版の説明" }), onSelect };
}

// cardTexts は、カードごとに、見出しと、本文の数・見出し・変更を上から順に返す。
function cardTexts(): string[][] {
  const list = screen.getByRole("list", { name: "テーブルの変更" });
  return Array.from(list.children, (card) => [
    card.querySelector(".change-card-head")?.textContent ?? "",
    ...Array.from(
      card.querySelectorAll(".change-card-counts, .change-card-section, .panel-items > li"),
      (el) => el.textContent,
    ),
  ]);
}

describe("版の説明のパネル", () => {
  it("V1_0_22：ファイル・目的・テーブルごとのカードを、デザインと同じ並びと中身で出す", () => {
    const { aside } = renderPanel(panel, v1022);

    expect(within(aside).getByText("V1_0_22__add_invoices.sql")).toBeTruthy();
    expect(within(aside).getByText(panel.description)).toBeTruthy();
    expect(cardTexts()).toStrictEqual([
      ["invoices+ テーブル追加", "列 6・制約 3・索引 0"],
      [
        "orders~ 列・索引の変更",
        "追加した列",
        "+ invoiced_at timestamp with time zone",
        "型を変えた列",
        "~ amount integer → bigint",
        "追加した索引",
        "+ ix_orders_invoiced_at (invoiced_at)",
      ],
      ["legacy_bills− テーブル削除"],
    ]);
    expect(within(aside).getByText("この版での変更はありません。")).toBeTruthy();
  });

  it("消したテーブルの名前と、型の前の値に取り消し線を引く", () => {
    renderPanel(panel, v1022);

    expect(screen.getByRole("button", { name: /^legacy_bills/u }).closest(".change-card--dropped")).toBeTruthy();
    expect(screen.getByText("integer").tagName).toBe("S");
  });

  it("選んだテーブルのカードを強調し、カードを押すとそのテーブルを選ぶ", () => {
    const { onSelect } = renderPanel(panel, v1022, "public.orders");

    const orders = screen.getByRole("button", { name: /^orders/u });
    expect(orders.getAttribute("aria-pressed")).toBe("true");
    expect(orders.closest("li")?.classList.contains("change-card--selected")).toBe(true);
    expect(screen.getByRole("button", { name: /^invoices/u }).getAttribute("aria-pressed")).toBe("false");

    fireEvent.click(screen.getByRole("button", { name: /^invoices/u }));
    expect(onSelect).toHaveBeenCalledWith("public.invoices");
  });

  it("目的もテーブルの変更も無い版は、無いことを書く", () => {
    renderPanel({ file: "V1_0_24__no_change.sql", description: "", objectChanges: [] }, []);

    expect(screen.getByText("先頭のコメントがありません。")).toBeTruthy();
    expect(screen.getByText("この版でのテーブルの変更はありません。")).toBeTruthy();
    expect(screen.getByText("この版での変更はありません。")).toBeTruthy();
  });

  it("目的の行の区切りを残す", () => {
    renderPanel({ ...panel, description: "1 行目\n2 行目" }, []);

    expect(screen.getByText(/^1 行目/u).textContent).toBe("1 行目\n2 行目");
  });

  it("関数・拡張と、テーブルのトリガーの変更を、下の「関数・トリガー・拡張」に出す", () => {
    const orders = table("orders", {
      changes: [{ ...change("trigger_added", "trg_orders_updated_at"), label: "orders.trg_orders_updated_at" }],
    });
    renderPanel(
      {
        ...panel,
        objectChanges: [
          change("function_changed", "public.set_updated_at()", "a", "b"),
          change("extension_changed", "pgcrypto", "1.3", "1.4"),
        ],
      },
      [orders, table("customers", { status: "neighbor", changes: [] })],
    );

    expect(cardTexts()).toStrictEqual([["orders~ トリガーの変更"]]);
    const items = within(screen.getByRole("list", { name: "関数・トリガー・拡張の変更" })).getAllByRole("listitem");
    expect(items.map((li) => li.textContent)).toStrictEqual([
      "+ トリガー orders.trg_orders_updated_at",
      "~ 関数 public.set_updated_at() 定義",
      "~ 拡張 pgcrypto 版 1.3 → 1.4",
    ]);
  });

  it("テーブルの変更を、見出しごとに決まった順で出す", () => {
    const contacts = table("contacts", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("phone", "text", { change: "changed", inKeys: true }),
        column("fax", "text", { change: "dropped", inKeys: true }),
      ],
      changes: [
        change("table_comment_changed", "", "連絡先", "取引先の連絡先"),
        change("constraint_added", "ck_contacts_phone"),
        change("column_dropped", "fax"),
        change("column_not_null_changed", "phone", "NULL", "NOT NULL"),
        change("column_renamed", "phone", "tel", "phone"),
      ],
    });
    renderPanel(panel, [contacts]);

    expect(cardTexts()).toStrictEqual([
      [
        "contacts~ 列・制約・テーブルの変更",
        "消した列",
        "− fax text",
        "名前を変えた列",
        "~ phone tel → phone",
        "そのほかを変えた列",
        "~ phone NULL NULL → NOT NULL",
        "追加した制約",
        "+ ck_contacts_phone",
        "テーブル",
        "~ コメント",
      ],
    ]);
  });

  it("行だけを変えたテーブルは、データの変わり方の札だけを出す", () => {
    renderPanel(panel, [table("categories", { status: "data", data: "insert", constraints: 0 })]);

    expect(cardTexts()).toStrictEqual([["categoriesデータ投入"]]);
  });
});

describe("同じ見た目の変更が並ぶ版", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  // 名前が空で親だけが違う継承と、引用符を外すと同じ名前になる関数（"a.b".c() と a."b.c"()）を、1 つの版に並べる。
  it("同じ種類と名前の変更が並んでも、React が key の重なりを警告しない", () => {
    const errors: unknown[][] = [];
    vi.spyOn(console, "error").mockImplementation((...args: unknown[]) => {
      errors.push(args);
    });
    renderPanel(
      { ...panel, objectChanges: [change("function_added", "a.b.c()"), change("function_added", "a.b.c()")] },
      [
        table("child", {
          changes: [change("inheritance_added", "", "", "public.p1"), change("inheritance_added", "", "", "public.p2")],
        }),
      ],
    );

    expect(errors).toStrictEqual([]);
    const items = within(screen.getByRole("list", { name: "関数・トリガー・拡張の変更" })).getAllByRole("listitem");
    expect(items.map((li) => li.textContent)).toStrictEqual(["+ 関数 a.b.c()", "+ 関数 a.b.c()"]);
  });
});

describe("テーブルのカード", () => {
  it("カードの明細を押しても、そのテーブルを選ぶ", () => {
    const { onSelect } = renderPanel(panel, v1022);

    fireEvent.click(screen.getByText("型を変えた列"));
    fireEvent.click(screen.getByText("列 6・制約 3・索引 0"));
    expect(onSelect.mock.calls).toStrictEqual([["public.orders"], ["public.invoices"]]);
  });

  it("同じ名前のビューに置き換えたテーブルは、消したことと足したことを両方出す", () => {
    renderPanel(panel, [
      table("reports", { status: "added", constraints: 0, changes: [change("table_dropped"), change("table_added")] }),
    ]);

    expect(cardTexts()).toStrictEqual([["reports− テーブル削除+ テーブル追加", "列 1・制約 0・索引 0"]]);
  });
});

describe("版の説明のパネルのトリガー", () => {
  it("足したテーブルと消したテーブルのトリガーも、下の「関数・トリガー・拡張」に出す", () => {
    renderPanel(panel, [
      table("customers", {
        status: "added",
        triggers: [{ name: "trg_customers_set_updated_at", label: "customers.trg_customers_set_updated_at" }],
        changes: [change("table_added")],
      }),
      table("tmp_imports", {
        status: "dropped",
        triggers: [{ name: "trg_tmp", label: "tmp_imports.trg_tmp" }],
        changes: [change("table_dropped")],
      }),
    ]);

    const items = within(screen.getByRole("list", { name: "関数・トリガー・拡張の変更" })).getAllByRole("listitem");
    expect(items.map((li) => li.textContent)).toStrictEqual([
      "+ トリガー customers.trg_customers_set_updated_at",
      "− トリガー tmp_imports.trg_tmp",
    ]);
  });

  it("トリガーは Go の書いた名前で出し、「.」のあるトリガーの名前とテーブルの名前が混ざらない", () => {
    renderPanel(panel, [
      table("t", { changes: [{ ...change("trigger_added", "a.b"), label: 't."a.b"' }] }),
      table("u", {
        status: "added",
        triggers: [{ name: "c.d", label: 'u."c.d"' }],
        changes: [change("table_added")],
      }),
    ]);

    const items = within(screen.getByRole("list", { name: "関数・トリガー・拡張の変更" })).getAllByRole("listitem");
    expect(items.map((li) => li.textContent)).toStrictEqual(['+ トリガー t."a.b"', '+ トリガー u."c.d"']);
  });
});

describe("変更の出し先", () => {
  it.each(changeKinds)("%s の出し先がある", (kind) => {
    expect(places[kind]).toBeDefined();
  });
});
