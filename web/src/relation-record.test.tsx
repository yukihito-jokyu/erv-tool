import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { App } from "./app";
import { column, table, v1022 } from "./diagram-fixture";
import type { DiagramTable, ErPageData, ForeignKey } from "./page-data";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  globalThis.history.replaceState(null, "", "/");
});

const confirmText = 'order_items.order_id を確認済みにする依頼文\n```yaml\n  - table: "order_items"\n```\n';
const excludeText = "order_items.order_id を除外する依頼文\n";

// toOrders は、推定の線。確認済みにする・除外するの両方を頼める。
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
  detail: {
    inference: "列名 order_id から orders を指すと推定",
    grounds: [],
    since: "1.0.15",
    requests: [
      { action: "confirm", text: confirmText },
      { action: "exclude", text: excludeText },
    ],
    recordNotes: [],
  },
};

const orderItems = table("order_items", {
  comment: "注文の明細",
  status: "neighbor",
  columns: [column("id", "bigint", { primaryKey: true, inKeys: true }), column("order_id", "bigint", { inKeys: true })],
  foreignKeys: [toOrders],
});

// withForeignKeyNote は、v1022 の orders の外部キーの線を、確認済みにするだけを頼め、除外できないわけを持つ線にする。
function withForeignKeyNote(tables: DiagramTable[]): DiagramTable[] {
  return tables.map((t) => ({
    ...t,
    foreignKeys: t.foreignKeys.map((fk) =>
      fk.detail === null
        ? fk
        : {
            ...fk,
            detail: {
              ...fk.detail,
              requests: [{ action: "confirm" as const, text: "orders.customer_id を確認済みにする依頼文\n" }],
              recordNotes: ["最後の版に外部キーの制約があるので、除外にはできません"],
            },
          },
    ),
  }));
}

const data: ErPageData = {
  screen: "er",
  version: "1.0.22",
  prev: null,
  next: null,
  links: { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" },
  versions: [],
  diagram: [...withForeignKeyNote(v1022), orderItems],
  panel: { file: "V1_0_22__add_invoices.sql", description: "請求書を発行する。", objectChanges: [] },
  unchanged: [],
  groups: [],
  tenantColumns: false,
};

const inferredLine = "order_items.order_id から orders.id へ、推定、N:1・任意";
const ordersLine = "orders.customer_id から customers.id へ、確認済み、N:1・任意";

function pick(label: string) {
  fireEvent.click(screen.getByRole("button", { name: `${label} を選ぶ` }));
}

function panel(): HTMLElement {
  return screen.getByRole("complementary", { name: "関連の詳細" });
}

async function press(name: string) {
  await act(async () => {
    fireEvent.click(within(panel()).getByRole("button", { name }));
    await Promise.resolve();
  });
}

function stubClipboard(writeText: (text: string) => Promise<void>) {
  vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
}

describe("関連の詳細で、確認済みにする・除外する（#30）", () => {
  it("推定の線では両方のボタンを出し、押すと Go が作った依頼文をコピーして知らせる。画面の中身は変えない", async () => {
    const writeText = vi.fn((_text: string) => Promise.resolve());
    stubClipboard(writeText);
    render(<App data={data} />);
    pick(inferredLine);
    const before = panel().querySelector("dl")?.textContent;

    await press("確認済みにする");

    expect(writeText).toHaveBeenCalledWith(confirmText);
    expect(within(panel()).getByRole("status").textContent).toBe(
      "「確認済みにする」の依頼文と下書きをコピーしました。AI に貼って頼んでください。",
    );
    expect(within(panel()).queryByRole("textbox")).toBeNull();
    expect(panel().querySelector("dl")?.textContent).toBe(before);
    expect(screen.getByRole("button", { name: `${inferredLine} を選ぶ` }).getAttribute("aria-pressed")).toBe("true");

    await press("除外する");

    expect(writeText).toHaveBeenLastCalledWith(excludeText);
    expect(within(panel()).getByRole("status").textContent).toContain("「除外する」の依頼文と下書きをコピーしました");
  });

  it.each([
    { name: "書き込みを拒まれた", stub: () => stubClipboard(() => Promise.reject(new Error("NotAllowedError"))) },
    {
      name: "navigator.clipboard が無い",
      stub: () => vi.stubGlobal("navigator", { ...navigator, clipboard: undefined }),
    },
  ])("$name なら、コピーしたとは出さず、依頼文を選べる形で見せる", async ({ stub }) => {
    stub();
    render(<App data={data} />);
    pick(inferredLine);

    await press("確認済みにする");

    const status = within(panel()).getByRole("status").textContent;
    expect(status).toContain("「確認済みにする」の依頼文をコピーできませんでした");
    expect(status).not.toContain("コピーしました");
    const text = within(panel()).getByRole("textbox", { name: "「確認済みにする」の依頼文と下書き" });
    expect((text as HTMLTextAreaElement).value).toBe(confirmText);
    expect((text as HTMLTextAreaElement).readOnly).toBe(true);
  });

  it("頼めない操作のボタンは出さず、Go が書いたわけを出す", () => {
    render(<App data={data} />);

    pick(ordersLine);

    expect(within(panel()).getByRole("button", { name: "確認済みにする" })).toBeDefined();
    expect(within(panel()).queryByRole("button", { name: "除外する" })).toBeNull();
    expect(within(panel()).getByText("最後の版に外部キーの制約があるので、除外にはできません")).toBeDefined();
  });

  it("頼める操作もわけも無ければ、ボタンと説明を出さない", () => {
    const none: ForeignKey = {
      ...toOrders,
      detail: {
        inference: "列名 order_id から orders を指すと推定",
        grounds: [],
        since: "",
        requests: [],
        recordNotes: [],
      },
    };
    render(<App data={{ ...data, diagram: [...v1022, { ...orderItems, foreignKeys: [none] }] }} />);

    pick(inferredLine);

    expect(within(panel()).queryByRole("button", { name: "確認済みにする" })).toBeNull();
    expect(within(panel()).queryByText(/押すと、AI への確認の依頼文/u)).toBeNull();
  });

  it("別の線を選ぶと、前の線でコピーした知らせを消す", async () => {
    stubClipboard(() => Promise.resolve());
    render(<App data={data} />);
    pick(inferredLine);
    await press("確認済みにする");

    pick(ordersLine);

    expect(within(panel()).getByRole("status").textContent).toBe("");
  });
});
