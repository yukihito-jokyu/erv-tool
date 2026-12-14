import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import type { HistoryChange, HistoryPageData, HistoryVersion } from "./page-data";

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

afterEach(cleanup);

// change は、Go が書き出す形の変更。label は、引用符の要らない名前の例なので、テーブルと名前を「.」でつないだものにする。
function change(fields: Partial<HistoryChange> & Pick<HistoryChange, "kind">): HistoryChange {
  const label = [fields.table ?? "", fields.name ?? ""].filter((s) => s !== "").join(".");
  return { schema: "public", table: "", name: "", label, before: "", after: "", ...fields };
}

function version(name: string, fields: Partial<HistoryVersion> = {}): HistoryVersion {
  return { version: name, href: `er-${name}.html`, description: "", changes: [], data: [], ...fields };
}

// examples/postgres の 1.0.19〜1.0.24 を Go が書き出す形（並びは Go の SchemaDiff.Changes の順）
const versions: HistoryVersion[] = [
  version("1.0.19", {
    description: "操作の記録を残せるようにします。",
    changes: [
      change({ kind: "table_added", table: "audit_logs" }),
      change({
        kind: "column_renamed",
        table: "contacts",
        name: "phone",
        label: "contacts.tel",
        before: "tel",
        after: "phone",
      }),
      change({ kind: "constraint_added", table: "contacts", name: "ck_contacts_phone" }),
      change({ kind: "column_added", table: "customers", name: "note" }),
    ],
  }),
  version("1.0.20", {
    description: "商品の分類名を新しい呼び方にそろえます。",
    data: [{ kind: "update", schema: "public", table: "categories", tableLabel: "categories", rows: 4 }],
  }),
  version("1.0.21", {
    description: "更新日時を自動で入れる関数を共通にします。",
    changes: [
      change({
        kind: "column_comment_changed",
        table: "orders",
        name: "status",
        before: "注文の状態",
        after: "注文の状態(draft / placed / cancelled)",
      }),
      change({ kind: "function_changed", schema: "", name: "public.set_updated_at()", before: "a", after: "b" }),
    ],
  }),
  version("1.0.22", {
    description: "注文から請求書を発行できるようにします。",
    changes: [
      change({ kind: "table_added", table: "invoices" }),
      change({ kind: "table_dropped", table: "legacy_bills" }),
      change({ kind: "column_type_changed", table: "orders", name: "amount", before: "integer", after: "bigint" }),
      change({ kind: "column_added", table: "orders", name: "invoiced_at" }),
      change({ kind: "index_added", table: "orders", name: "ix_orders_invoiced_at" }),
    ],
  }),
  version("1.0.23", {
    description: "使われなくなった一時テーブルを片付けます。",
    changes: [change({ kind: "table_dropped", table: "tmp_imports" })],
  }),
  version("1.0.24"),
];

function page(vs: HistoryVersion[] = versions): HistoryPageData {
  return { screen: "history", links, versions: vs };
}

function versionNames(): string[] {
  return screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
}

function rowsOf(name: string): string[] {
  const section = screen.getByRole("region", { name });
  return within(section)
    .getAllByRole("listitem")
    .map((li) => li.textContent);
}

describe("変更履歴の画面", () => {
  it("版ごとに、目的と変更の行をデザインと同じ形で出す", () => {
    render(<App data={page()} />);

    expect(rowsOf("1.0.19")).toStrictEqual([
      "+ テーブル追加 audit_logs",
      "~ 名前変更 contacts.tel tel → phone",
      "+ 制約追加 contacts.ck_contacts_phone",
      "+ 列追加 customers.note",
    ]);
    expect(rowsOf("1.0.20")).toStrictEqual(["データ更新 categories 4 行"]);
    expect(rowsOf("1.0.21")).toStrictEqual([
      "~ コメント変更 orders.status 注文の状態 → 注文の状態(draft / placed / cancelled)",
      "~ 関数変更 public.set_updated_at()",
    ]);
    expect(rowsOf("1.0.22")).toStrictEqual([
      "+ テーブル追加 invoices",
      "− テーブル削除 legacy_bills",
      "~ 型変更 orders.amount integer → bigint",
      "+ 列追加 orders.invoiced_at",
      "+ 索引追加 orders.ix_orders_invoiced_at",
    ]);
    const v1019 = screen.getByRole("region", { name: "1.0.19" });
    expect(within(v1019).getByText("操作の記録を残せるようにします。")).toBeDefined();
  });

  it("前の値は取り消し線で出す", () => {
    render(<App data={page()} />);

    const row = within(screen.getByRole("region", { name: "1.0.22" }))
      .getByText(/型変更/u)
      .closest("li");
    expect(row?.querySelector("s")?.textContent).toBe("integer");
  });

  it("変更も目的も無い版は、無いと書く", () => {
    render(<App data={page()} />);

    const v1024 = screen.getByRole("region", { name: "1.0.24" });
    expect(within(v1024).getByText("先頭のコメントがありません。")).toBeDefined();
    expect(within(v1024).getByText("この版でのスキーマとデータの変更はありません。")).toBeDefined();
  });

  it("はじめは新しい順に並べ、古い順に切り替えられる", () => {
    render(<App data={page()} />);

    const order = screen.getByRole("group", { name: "並び順" });
    expect(within(order).getByRole("button", { name: "新しい順" }).getAttribute("aria-pressed")).toBe("true");
    expect(versionNames()).toStrictEqual(["1.0.24", "1.0.23", "1.0.22", "1.0.21", "1.0.20", "1.0.19"]);

    fireEvent.click(within(order).getByRole("button", { name: "古い順" }));

    expect(within(order).getByRole("button", { name: "古い順" }).getAttribute("aria-pressed")).toBe("true");
    expect(versionNames()).toStrictEqual(["1.0.19", "1.0.20", "1.0.21", "1.0.22", "1.0.23", "1.0.24"]);

    fireEvent.click(within(order).getByRole("button", { name: "新しい順" }));

    expect(versionNames()).toStrictEqual(["1.0.24", "1.0.23", "1.0.22", "1.0.21", "1.0.20", "1.0.19"]);
  });

  it("「ER 図を開く」は、その版の ER 図のファイルを指す", () => {
    render(<App data={page()} />);

    const link = screen.getByRole("link", { name: "1.0.22 の ER 図を開く" });
    expect(link.textContent).toBe("ER 図を開く");
    expect(link.getAttribute("href")).toBe("er-1.0.22.html");
  });

  it("版が無ければ、無いと書く", () => {
    render(<App data={page([])} />);

    expect(screen.getByText("版がありません。")).toBeDefined();
    expect(screen.getByRole("link", { name: "ER 図" }).getAttribute("href")).toBe("index.html");
  });
});
