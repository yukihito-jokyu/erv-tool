import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { App } from "./app";
import type { Links } from "./page-data";
import type { Card, SqlFlow, SqlPart, Stage } from "./sql-flow-data";
import { flowSteps } from "./sql-flow-steps";

const links: Links = {
  er: "index.html",
  relations: "relations.html",
  history: "history.html",
  sqlFlow: "sql-flow.html",
};

function card(kind: Card["kind"], source: number, ids: string[]): Card {
  return {
    kind,
    source,
    columns: [{ source: kind === "read" ? source : -1, name: "id" }],
    rows: ids.map((id) => ({ values: [id], state: "plain", drop: "", clause: "", before: [], changed: [] })),
    total: ids.length,
  };
}

function stage(kind: Stage["kind"], clause: string, line: number, cards: Card[]): Stage {
  return { kind, clause, joined: -1, firstLine: line, lastLine: line, columns: [], order: null, cards };
}

// arm は、「SELECT <表>.id FROM <表>」の腕。line 行目にあり、読む・列を選ぶの 2 段階。
function arm(table: string, line: number, ids: string[]): SqlPart {
  return {
    kind: "arm",
    name: "",
    firstLine: line,
    lastLine: line,
    sources: [{ relation: table, alias: "", columns: ["id"] }],
    stages: [
      stage("read", "", line, [card("read", 0, ids)]),
      stage("select", `${table}.id`, line, [card("read", 0, ids), card("middle", -1, ids)]),
    ],
    parts: [],
  };
}

// union は、SELECT a.id FROM a / UNION / SELECT b.id FROM b の SQL の動き。腕は 1 行目と 3 行目にある。
const secondArmLine = 3;
const union: SqlFlow = {
  name: "union",
  version: "1",
  erHref: null,
  sql: "SELECT a.id FROM a\nUNION\nSELECT b.id FROM b",
  params: [],
  paramMarker: "$",
  unsplit: null,
  resultRowCount: 3,
  sources: [],
  stages: [
    stage("combine", "UNION", 1, [
      card("part", 0, ["1", "2"]),
      card("part", 1, ["2", "3"]),
      card("result", -1, ["1", "2", "3"]),
    ]),
  ],
  parts: [arm("a", 1, ["1", "2"]), arm("b", secondArmLine, ["2", "3"])],
};

beforeEach(() => {
  globalThis.history.replaceState(null, "", "/sql-flow.html");
});

afterEach(() => {
  cleanup();
});

describe("UNION と CTE の SQL の動き", () => {
  it("腕の段階を先に並べ、腕ごとの見出しの後に、最後に合わせる段階を置く", () => {
    render(<App data={{ screen: "sqlFlow", links, flows: [union] }} />);

    expect(screen.getByRole("heading", { level: 2, name: /処理の段階/u }).textContent).toBe("処理の段階 1 / 5");
    expect(Array.from(document.querySelectorAll(".sql-stages li"), (li) => li.textContent)).toStrictEqual([
      "1 つ目の SELECT1a を読む",
      "2列を選ぶ",
      "2 つ目の SELECT3b を読む",
      "4列を選ぶ",
      "本体5UNION で合わせる",
    ]);
  });

  it("合わせる段階では、腕ごとの結果のカードと結果を並べ、SQL 全体を目立たせる", () => {
    globalThis.history.replaceState(null, "", "/sql-flow.html#stage=5");
    render(<App data={{ screen: "sqlFlow", links, flows: [union] }} />);

    for (const [title, ids] of [
      ["1 つ目の SELECT の結果", "12"],
      ["2 つ目の SELECT の結果", "23"],
      ["結果", "123"],
    ] as const) {
      const region = screen.getByRole("region", { name: title });
      expect(
        within(region)
          .getAllByRole("row")
          .slice(1)
          .map((r) => r.textContent)
          .join(""),
      ).toBe(ids);
    }
    expect(screen.getByText("3 行")).toBeTruthy();
  });

  it("腕の最後の段階では、行を腕の結果として途中に出し、SQL の結果の箱は保留のままにする", () => {
    globalThis.history.replaceState(null, "", "/sql-flow.html#stage=2");
    render(<App data={{ screen: "sqlFlow", links, flows: [union] }} />);

    const region = screen.getByRole("region", { name: "1 つ目の SELECT の結果" });
    expect(within(region).getByText("途中")).toBeTruthy();
    expect(screen.getByRole("region", { name: "結果" }).textContent).toContain("最後の段階まで進むと出ます");
    expect(screen.queryByText("2 行")).toBeNull();
  });

  it("腕の段階では、その腕の表のカードと、腕の行を目立たせる", () => {
    globalThis.history.replaceState(null, "", "/sql-flow.html#stage=3");
    render(<App data={{ screen: "sqlFlow", links, flows: [union] }} />);

    expect(screen.getByRole("region", { name: "b" })).toBeTruthy();
    const code = screen.getByRole("list", { name: "SQL" });
    expect(Array.from(code.querySelectorAll(".sql-line--active"), (l) => l.textContent)).toStrictEqual([
      "3SELECT b.id FROM b",
    ]);

    fireEvent.click(screen.getByRole("button", { name: "次の段階" }));

    expect(globalThis.location.hash).toBe("#stage=4");
  });
});

describe("flowSteps", () => {
  it("CTE は「WITH 名前」、部分の中の部分は「›」でつないで呼ぶ", () => {
    const cte: SqlPart = {
      ...arm("a", 1, ["1"]),
      kind: "cte",
      name: "r",
      parts: [arm("a", 1, ["1"]), arm("b", 1, ["2"])],
    };
    const flow: SqlFlow = { ...union, parts: [cte], stages: [stage("read", "", 1, [])] };

    expect(flowSteps(flow).map((s) => `${s.group}:${s.stage.kind}`)).toStrictEqual([
      "WITH r › 1 つ目の SELECT:read",
      "WITH r › 1 つ目の SELECT:select",
      "WITH r › 2 つ目の SELECT:read",
      "WITH r › 2 つ目の SELECT:select",
      "WITH r:read",
      "WITH r:select",
      "本体:read",
    ]);
  });

  it("部分の無い SQL は、本体の段階だけで、呼び名を付けない", () => {
    const flow: SqlFlow = { ...union, parts: [], stages: [stage("read", "", 1, [])] };

    expect(flowSteps(flow).map((s) => s.group)).toStrictEqual([""]);
  });
});

// nested は、(SELECT a.id FROM a UNION SELECT b.id FROM b) / INTERSECT / SELECT c.id FROM c の SQL の動き。
// 1 つ目の腕は、括弧の中に腕 2 つと UNION で合わせる段階を持つ。段階は、中の腕 2 つ（4 段階）・UNION（5）・
// 2 つ目の腕（6・7）・INTERSECT（8）の順に並ぶ。
const nestedArm: SqlPart = {
  ...arm("a", 1, []),
  stages: [
    stage("combine", "UNION", 1, [
      card("part", 0, ["1", "2"]),
      card("part", 1, ["3"]),
      card("middle", -1, ["1", "2", "3"]),
    ]),
  ],
  parts: [arm("a", 1, ["1", "2"]), arm("b", 1, ["3"])],
};
const nested: SqlFlow = {
  ...union,
  sql: "(SELECT a.id FROM a UNION SELECT b.id FROM b)\nINTERSECT\nSELECT c.id FROM c",
  stages: [
    stage("combine", "INTERSECT", secondArmLine - 1, [
      card("part", 0, ["1", "2", "3"]),
      card("part", 1, ["1"]),
      card("result", -1, ["1"]),
    ]),
  ],
  parts: [nestedArm, arm("c", secondArmLine, ["1"])],
};

function cardTitles(): Array<string | null> {
  return Array.from(document.querySelectorAll(".sql-card-title"), (t) => t.textContent);
}

describe("入れ子の腕のカードの見出し", () => {
  it.each([
    ["中の 1 つ目の腕の最後", "2", ["a", "1 つ目の SELECT › 1 つ目の SELECT の結果", "結果"]],
    [
      "中の腕を UNION で合わせる",
      "5",
      [
        "1 つ目の SELECT › 1 つ目の SELECT の結果",
        "1 つ目の SELECT › 2 つ目の SELECT の結果",
        "1 つ目の SELECT の結果",
        "結果",
      ],
    ],
    ["本体の INTERSECT", "8", ["1 つ目の SELECT の結果", "2 つ目の SELECT の結果", "結果"]],
  ])("%s 段階のカードを、段階の一覧と同じ道筋で呼ぶ", (_name, n, want) => {
    globalThis.history.replaceState(null, "", `/sql-flow.html#stage=${n}`);
    render(<App data={{ screen: "sqlFlow", links, flows: [nested] }} />);

    expect(cardTitles()).toStrictEqual(want);
  });
});
