import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { App } from "./app";
import { column, table } from "./diagram-fixture";
import type { ErPageData, ForeignKey } from "./page-data";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  globalThis.history.replaceState(null, "", "/");
});

const nodes = table("nodes", {
  status: "added",
  columns: [column("id", "bigint", { primaryKey: true, inKeys: true })],
});

const fk = (constraint: string): ForeignKey => ({
  key: "",
  columns: ["node_id"],
  columnLabels: ["node_id"],
  table: "public.nodes",
  referencedColumns: ["id"],
  referencedColumnLabels: ["id"],
  referencing: "many",
  referenced: "zeroOrOne",
  dropped: false,
  inFull: true,
  state: "confirmed",
  detail: {
    inference: "列名 node_id から nodes を指すと推定",
    grounds: [`外部キーの制約 ${constraint}`],
    since: "1",
    requests: [
      {
        action: "confirm",
        text: `- 確かめた根拠: 外部キーの制約 ${constraint}\n`,
      },
    ],
    recordNotes: ["最後の版に外部キーの制約があるので、除外にはできません"],
  },
});

const edges = table("edges", {
  status: "added",
  columns: [
    column("id", "bigint", { primaryKey: true, inKeys: true }),
    column("node_id", "bigint", { foreignKey: true, inKeys: true }),
  ],
  foreignKeys: [fk("fk_edges_a"), fk("fk_edges_b")],
});

const data: ErPageData = {
  screen: "er",
  version: "1",
  prev: null,
  next: null,
  links: { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" },
  versions: [],
  diagram: [edges, nodes],
  panel: { file: "V1__init.sql", description: "", objectChanges: [] },
  unchanged: [],
  groups: [],
  tenantColumns: false,
};

const panel = () => screen.getByRole("complementary", { name: "関連の詳細" });

describe("同じ列の組を結ぶ別の外部キーの線へ切り替えたとき（#30）", () => {
  it("前の線でコピーした知らせと、前の線の依頼文の欄を消す", async () => {
    vi.stubGlobal("navigator", {
      ...navigator,
      clipboard: { writeText: () => Promise.reject(new Error("NotAllowedError")) },
    });

    render(<App data={data} />);

    const [first, second, ...rest] = screen.getAllByRole("button", {
      name: /^edges\.node_id から nodes\.id へ.*を選ぶ$/u,
    });
    if (first === undefined || second === undefined) {
      throw new Error("want 2 lines");
    }
    expect(rest).toHaveLength(0);

    // 1 本目（fk_edges_a）で「確認済みにする」を押す。クリップボードを拒むので、依頼文の欄が出る
    fireEvent.click(first);
    expect(within(panel()).getByText("外部キーの制約 fk_edges_a")).toBeDefined();

    await act(async () => {
      fireEvent.click(within(panel()).getByRole("button", { name: "確認済みにする" }));
      await Promise.resolve();
    });

    expect(within(panel()).getByRole("status").textContent).toContain("コピーできませんでした");
    expect((within(panel()).getByRole("textbox") as HTMLTextAreaElement).value).toContain("fk_edges_a");

    // 2 本目（fk_edges_b）を選ぶ
    fireEvent.click(second);
    expect(within(panel()).getByText("外部キーの制約 fk_edges_b")).toBeDefined();

    // 別の制約の線なので、fk_edges_a の依頼文を残さない（#12）
    expect(within(panel()).getByRole("status").textContent).toBe("");
    expect(within(panel()).queryByRole("textbox")).toBeNull();
  });
});
