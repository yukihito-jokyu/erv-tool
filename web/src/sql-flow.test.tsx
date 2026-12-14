import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "./app";
import type { Links } from "./page-data";
import type { Card, CardRow, SqlFlow, Stage } from "./sql-flow-data";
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

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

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

  it("段階に分けずに流さなかった SQL は、結果に流さなかった理由だけを出す", () => {
    const unsplit: SqlFlow = {
      name: "q",
      version: "1.0.25",
      erHref: "er-1.0.25.html",
      sql: "SELECT 1",
      params: [],
      paramMarker: "$",
      unsplit: "sql stage: unsupported: dialect oracle",
      resultRowCount: null,
      sources: [],
      stages: [],
      parts: [],
    };
    render(<App data={{ screen: "sqlFlow", links, flows: [unsplit] }} />);

    expect(screen.getByRole("heading", { level: 2, name: "結果" }).parentElement?.textContent).toBe(
      "結果SQL を流していません（sql stage: unsupported: dialect oracle）",
    );
  });

  it("パラメータの名前は、$ の SQL では $1、? の SQL（MySQL）では何番目の ? かにする", () => {
    const { unmount } = render(<App data={{ screen: "sqlFlow", links, flows }} />);
    expect(screen.getByText("$1").nextSibling?.textContent).toBe("7");
    unmount();

    const [flow] = flows;
    if (flow === undefined) {
      throw new Error("no flow");
    }
    const mysql: SqlFlow = { ...flow, sql: flow.sql.replace("$1", "?"), paramMarker: "?" };
    render(<App data={{ screen: "sqlFlow", links, flows: [mysql] }} />);

    expect(screen.getByText("1 番目の ?").nextSibling?.textContent).toBe("7");
    expect(screen.queryByText("$1")).toBeNull();
  });

  it("SELECT の SQL の動きには、書き換えた行・消した行の凡例を出さない", () => {
    render(<App data={{ screen: "sqlFlow", links, flows }} />);

    expect(screen.queryByText("書き換えた行")).toBeNull();
    expect(screen.queryByText("消した行")).toBeNull();
  });

  it("SQL の動きが無ければ、書き方を案内する", () => {
    render(<App data={{ screen: "sqlFlow", links, flows: [] }} />);

    expect(screen.getByText(/erv.yaml の sqlFlows/u)).toBeTruthy();
  });
});

const playStep = 1600;
const lastStage = 6;
// stepsAfterBack は、前の段階へ戻った後に待つ、再生の歩の数。
const stepsAfterBack = 2;

function play(): void {
  fireEvent.click(screen.getByRole("button", { name: "再生" }));
}

// wait は、再生の steps 歩ぶん待つ。次の歩のタイマーは描き直した後に張るので、1 歩ずつ進める。
function wait(steps: number): void {
  for (let i = 0; i < steps; i += 1) {
    act(() => {
      vi.advanceTimersByTime(playStep);
    });
  }
}

function stageNumber(): string | undefined {
  return screen.getByRole("heading", { level: 2, name: /処理の段階/u }).textContent?.replace("処理の段階 ", "");
}

describe("再生", () => {
  const scenes: Array<{ name: string; toLast: () => void }> = [
    {
      name: "再生で最後の段階に着く",
      toLast: () => {
        play();
        wait(lastStage);
      },
    },
    {
      name: "再生の途中で、一覧の最後の段階を選ぶ",
      toLast: () => {
        play();
        fireEvent.click(screen.getByRole("button", { name: /^6/u }));
      },
    },
  ];

  it.each(scenes)("$name と再生は止まり、前の段階へ戻っても進まない", ({ toLast }) => {
    vi.useFakeTimers();
    render(<App data={{ screen: "sqlFlow", links, flows }} />);

    toLast();

    expect(stageNumber()).toBe("6 / 6");
    expect(screen.getByRole("button", { name: "再生" }).getAttribute("aria-pressed")).toBe("false");

    fireEvent.click(screen.getByRole("button", { name: "前の段階" }));
    wait(stepsAfterBack);

    expect(stageNumber()).toBe("5 / 6");
    expect(screen.getByRole("button", { name: "再生" }).getAttribute("aria-pressed")).toBe("false");
  });

  it("再生すると段階を 1 つずつ進む", () => {
    vi.useFakeTimers();
    render(<App data={{ screen: "sqlFlow", links, flows }} />);

    play();
    wait(1);

    expect(stageNumber()).toBe("2 / 6");
    expect(screen.getByRole("button", { name: "止める" }).getAttribute("aria-pressed")).toBe("true");
  });
});

// UPDATE・DELETE の SQL の動き。orders（id・customer_id・status・amount）の 101・102 を読み、102 を書き換える・消す。
const changeColumns = ["id", "customer_id", "status", "amount"].map((name) => ({ source: 0, name }));
const statusColumn = 2;

function changeCard(kind: Card["kind"], rows: CardRow[]): Card {
  return { kind, source: kind === "read" ? 0 : -1, columns: changeColumns, rows, total: rows.length };
}

function cardRow(values: string[], state: CardRow["state"], before: string[] = [], changed: number[] = []): CardRow {
  return { values, state, drop: "", clause: "", before, changed };
}

function changeFlow(kind: "update" | "delete", result: CardRow[], read: CardRow[]): SqlFlow {
  const base = { joined: -1, firstLine: 1, lastLine: 1, columns: [], order: null };
  const plain = [cardRow(["101", "11", "placed", "12000"], "plain"), cardRow(["102", "11", "placed", "8500"], "plain")];
  const stages: Stage[] = [
    { ...base, kind: "read", clause: "", cards: [changeCard("read", plain)] },
    {
      ...base,
      kind,
      clause: kind === "update" ? "status = 'billed'" : "",
      cards: [changeCard("read", read), changeCard("result", result)],
    },
  ];
  return {
    name: kind,
    version: "1.0.25",
    erHref: null,
    sql:
      kind === "update"
        ? "UPDATE orders o SET status = 'billed' WHERE o.id = 102"
        : "DELETE FROM orders o WHERE o.id = 102",
    params: [],
    paramMarker: "$",
    unsplit: null,
    resultRowCount: 1,
    sources: [{ relation: "orders", alias: "o", columns: kind === "update" ? ["id", "status"] : ["id"] }],
    stages,
    parts: [],
  };
}

const wholeStage: Stage = {
  kind: "whole",
  clause: "",
  joined: -1,
  firstLine: 1,
  lastLine: 1,
  columns: [],
  order: null,
  cards: [],
};

describe("UPDATE・DELETE の SQL の動き", () => {
  it("書き換えた行は、前の値を打ち消し線で添えて新しい値を出し、書き換えた行の数を出す", () => {
    const flow = changeFlow(
      "update",
      [
        cardRow(["101", "11", "placed", "12000"], "plain"),
        cardRow(["102", "11", "billed", "8500"], "updated", ["102", "11", "placed", "8500"], [statusColumn]),
      ],
      [cardRow(["101", "11", "placed", "12000"], "excluded"), cardRow(["102", "11", "placed", "8500"], "updated")],
    );
    globalThis.history.replaceState(null, "", "/sql-flow.html#stage=2");
    render(<App data={{ screen: "sqlFlow", links, flows: [flow] }} />);

    expect(screen.getByRole("button", { current: "step" }).textContent).toBe("2orders を書き換える");
    expect(rowsOf("書き換えた後の orders")).toStrictEqual(["plain 101placed", "updated 102placed billed"]);
    expect(screen.getByRole("region", { name: "書き換えた後の orders" }).querySelector("s")?.textContent).toBe(
      "placed",
    );
    expect(rowsOf("orders o")).toStrictEqual(["excluded 101placed", "updated 102placed"]);
    expect(screen.getByText("書き換えた行")).toBeTruthy();
    expect(screen.getByText("消した行")).toBeTruthy();
    expect(screen.getByText("1 行を書き換えた")).toBeTruthy();
  });

  it("消した行は、値を残して消した行にし、消した行の数を出す", () => {
    const flow = changeFlow(
      "delete",
      [cardRow(["101", "11", "placed", "12000"], "plain"), cardRow(["102", "11", "placed", "8500"], "deleted")],
      [cardRow(["101", "11", "placed", "12000"], "excluded"), cardRow(["102", "11", "placed", "8500"], "deleted")],
    );
    globalThis.history.replaceState(null, "", "/sql-flow.html#stage=2");
    render(<App data={{ screen: "sqlFlow", links, flows: [flow] }} />);

    expect(screen.getByRole("button", { current: "step" }).textContent).toBe("2orders から消す");
    expect(rowsOf("消した後の orders")).toStrictEqual(["plain 101", "deleted 102"]);
    expect(screen.getByText("1 行を消した")).toBeTruthy();
  });

  it("Go がカードと行数を出さない段階（段階に分けなかった UPDATE など）は、行が無いと言い切らない", () => {
    const whole: SqlFlow = {
      ...changeFlow("update", [], []),
      unsplit: "RETURNING",
      resultRowCount: null,
      sources: [],
      stages: [{ ...wholeStage, cards: [] }],
    };
    render(<App data={{ screen: "sqlFlow", links, flows: [whole] }} />);

    expect(screen.getByRole("heading", { level: 2, name: "結果" }).parentElement?.textContent).toBe(
      "結果段階に分けずに流しました（RETURNING）",
    );
    expect(screen.queryByText("行がありません")).toBeNull();
    expect(screen.getByText("この SQL の行は出せません。")).toBeTruthy();
  });

  it("段階に分けずに流した SQL でも、Go が結果のカードと行数を出せば出す（CTE の名前が update の SELECT）", () => {
    const select: SqlFlow = {
      ...changeFlow("update", [], []),
      sql: "WITH update AS (SELECT 42 AS n) SELECT n FROM update",
      unsplit: "not a plain SELECT",
      sources: [],
      stages: [
        {
          ...wholeStage,
          cards: [
            {
              kind: "result",
              source: -1,
              columns: [{ source: -1, name: "n" }],
              rows: [cardRow(["42"], "plain")],
              total: 1,
            },
          ],
        },
      ],
    };
    render(<App data={{ screen: "sqlFlow", links, flows: [select] }} />);

    expect(screen.getByText("1 行")).toBeTruthy();
    expect(screen.getByRole("region", { name: "結果" }).textContent).toContain("42");
  });
});
