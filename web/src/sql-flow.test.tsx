import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { App } from "./app";
import type { Links } from "./page-data";
import { parseSqlFlows } from "./sql-flow-data";
import fixture from "./sql-flow-fixture.json";

const links: Links = {
  er: "index.html",
  relations: "relations.html",
  history: "history.html",
  sqlFlow: "sql-flow.html",
};
const flows = parseSqlFlows(fixture);

// デザインの例の行の数。orders は 5 行で、段階 2 で残るのは 4 行。SQL の使わない列を隠すカードは 3 つ。
const ordersKept = 3;
const joinedRows = 4;
const cardsWithHiddenColumns = 3;

beforeEach(() => {
  globalThis.history.replaceState(null, "", "/sql-flow.html");
});

afterEach(cleanup);

// rowsOf は、カードの行を「状態 値…」の形で返す。外れた行は理由も付く。
function rowsOf(title: string): string[] {
  const card = screen.getByRole("region", { name: title });
  return within(card)
    .getAllByRole("row")
    .slice(1)
    .map((row) => `${row.className.replace("sql-row sql-row--", "")} ${row.textContent}`);
}

function activeLines(): string[] {
  const code = screen.getByRole("list", { name: "SQL" });
  return Array.from(code.querySelectorAll(".sql-line--active"), (line) => line.textContent);
}

describe("SQL の動きの画面", () => {
  it("段階 3：デザインと同じく、条件に合う行・対象外・外れた行と、SQL の 4 行目を出す", () => {
    globalThis.history.replaceState(null, "", "/sql-flow.html#stage=3");
    render(<App data={{ screen: "sqlFlow", links, flows }} />);

    expect(screen.getByRole("heading", { level: 2, name: /処理の段階/u }).textContent).toBe("処理の段階 3 / 6");
    expect(screen.getByRole("button", { current: "step" }).textContent).toBe("3条件 c.tenant_id = $1");
    expect(rowsOf("customers c")).toStrictEqual(["matched 117青葉商事", "matched 127北星工業", "excluded 139南風物産"]);
    expect(rowsOf("orders o").slice(ordersKept)).toStrictEqual([
      "dropped 104143000NULL× 結合の相手が無い",
      "excluded 105139900NULL",
    ]);
    expect(rowsOf("o と c を結合した行").at(-1)).toBe("dropped 105139× c.tenant_id = $1");
    expect(activeLines()).toStrictEqual(["4WHERE c.tenant_id = $1"]);
    expect(screen.getByRole("region", { name: "結果" }).textContent).toContain("最後の段階まで進むと出ます");
    expect(screen.getByText("テーブルの形は 1.0.25")).toBeTruthy();
    expect(screen.getByRole("link", { name: "1.0.25 の ER 図を開く" }).getAttribute("href")).toBe(
      "er-1.0.25.html#view=full",
    );
  });

  it("次の段階へ進むと、# と SQL の行も変わり、最後の段階で結果と行数を出す", () => {
    globalThis.history.replaceState(null, "", "/sql-flow.html#stage=5");
    render(<App data={{ screen: "sqlFlow", links, flows }} />);

    fireEvent.click(screen.getByRole("button", { name: "次の段階" }));

    expect(globalThis.location.hash).toBe("#stage=6");
    expect(activeLines()).toStrictEqual(["7ORDER BY total DESC LIMIT 10;"]);
    expect(rowsOf("結果")).toStrictEqual(["plain 青葉商事20500", "plain 北星工業4200"]);
    expect(screen.getByText("2 行")).toBeTruthy();
    expect((screen.getByRole("button", { name: "次の段階" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("段階の一覧で段階を選ぶと、カードを切り替える。すべての列で、隠した列も出す", () => {
    render(<App data={{ screen: "sqlFlow", links, flows }} />);

    expect(screen.queryByRole("region", { name: "o と c を結合した行" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "2customers を結合する" }));

    expect(rowsOf("o と c を結合した行")).toHaveLength(joinedRows);
    expect(screen.getAllByText(/^ほか \d+ 列$/u)).toHaveLength(cardsWithHiddenColumns);

    fireEvent.click(screen.getByRole("checkbox", { name: "すべての列" }));

    expect(screen.queryAllByText(/^ほか \d+ 列$/u)).toHaveLength(0);
  });

  it("SQL の動きが無ければ、書き方を案内する", () => {
    render(<App data={{ screen: "sqlFlow", links, flows: [] }} />);

    expect(screen.getByText(/erv.yaml の sqlFlows/u)).toBeTruthy();
  });
});
