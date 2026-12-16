import { describe, expect, it } from "vitest";

import type { Card, SqlSource, Stage } from "./sql-flow-data";
import { parseSqlFlows } from "./sql-flow-data";
import fixture from "./sql-flow-fixture.json";
import { cardTitle, dropLabel, stageName, visibleColumns } from "./sql-flow-text";

const [flow] = parseSqlFlows(fixture);
const sources = flow?.sources ?? [];

function stage(kind: Stage["kind"], extra: Partial<Stage> = {}): Stage {
  return { kind, clause: "", joined: -1, firstLine: 1, lastLine: 1, columns: [], order: null, cards: [], ...extra };
}

describe("stageName", () => {
  it("デザインの段階の一覧と同じ名前にする", () => {
    expect(flow?.stages.map((s) => stageName(s, sources))).toStrictEqual([
      "orders と customers を読む",
      "customers を結合する",
      "条件 c.tenant_id = $1",
      "条件 o.invoiced_at IS NULL",
      "c.name でまとめる",
      "total の大きい順に 10 件に絞る",
    ]);
  });

  const orders: Array<{ order: Stage["order"]; clause: string; want: string }> = [
    {
      order: {
        keys: [
          { expr: "a", desc: false },
          { expr: "b", desc: true },
        ],
        limit: "",
        offset: "",
      },
      clause: "",
      want: "a の小さい順、b の大きい順に並べる",
    },
    { order: { keys: [], limit: "5", offset: "10" }, clause: "", want: "10 件を飛ばして 5 件に絞る" },
    { order: { keys: [], limit: "", offset: "2" }, clause: "", want: "2 件を飛ばす" },
    { order: null, clause: "ORDER BY a NULLS FIRST", want: "並べて絞る ORDER BY a NULLS FIRST" },
    { order: { keys: [], limit: "", offset: "" }, clause: "LIMIT ALL", want: "絞らない LIMIT ALL" },
  ];

  it.each(orders)("並べて絞る段階は $want", ({ order, clause, want }) => {
    expect(stageName(stage("order", { order, clause }), sources)).toBe(want);
  });

  it("副問い合わせは別名で呼ぶ", () => {
    const sub: SqlSource[] = [{ relation: "(SELECT 1 AS id)", alias: "q", columns: [] }];
    const read: Card = { kind: "read", source: 0, columns: [], rows: [], total: 0 };

    expect(stageName(stage("read", { cards: [read] }), sub)).toBe("q を読む");
  });
});

describe("UPDATE・DELETE の段階とカード", () => {
  const target: SqlSource[] = [{ relation: "orders", alias: "o", columns: [] }];
  const result: Card = { kind: "result", source: -1, columns: [], rows: [], total: 0 };

  it("書き換える・消す段階は対象の名前で呼び、結果のカードは書き換えた後・消した後の対象にする", () => {
    expect(stageName(stage("update", { clause: "status = 'billed'" }), target)).toBe("orders を書き換える");
    expect(stageName(stage("delete"), target)).toBe("orders から消す");
    expect(cardTitle(result, stage("update"), target)).toBe("書き換えた後の orders");
    expect(cardTitle(result, stage("delete"), target)).toBe("消した後の orders");
    expect(cardTitle(result, stage("select"), target)).toBe("結果");
  });

  it("書き換えた行で値が変わった列は、SQL が使わない列（トリガーが書き換えた列）でも出す", () => {
    const columnNames = ["id", "status", "amount", "updated_at"];
    const updatedAt = columnNames.indexOf("updated_at");
    const columns = columnNames.map((name) => ({ source: 0, name }));
    const row = {
      values: [],
      state: "updated" as const,
      drop: "" as const,
      clause: "",
      before: [],
      changed: [updatedAt],
    };
    const card: Card = { kind: "result", source: -1, columns, rows: [row], total: 1 };
    const used: SqlSource[] = [{ relation: "orders", alias: "o", columns: ["status"] }];

    expect(visibleColumns(card, stage("update"), used, false)).toStrictEqual([0, 1, updatedAt]);
  });
});

describe("cardTitle の読むカード", () => {
  const read: Card = { kind: "read", source: 0, columns: [], rows: [], total: 0 };
  const titles: Array<{ source: SqlSource; want: string }> = [
    { source: { relation: "orders", alias: "o", columns: [] }, want: "orders o" },
    { source: { relation: "orders", alias: "", columns: [] }, want: "orders" },
    { source: { relation: "(SELECT id FROM orders)", alias: "sub", columns: [] }, want: "sub" },
  ];

  it.each(titles)("$source.relation $source.alias は $want", ({ source, want }) => {
    expect(cardTitle(read, stage("read", { cards: [read] }), [source])).toBe(want);
  });
});

function names(card: Card | undefined, all: boolean): Array<string | undefined> {
  const stage3 = flow?.stages[2];
  return card === undefined || stage3 === undefined
    ? []
    : visibleColumns(card, stage3, sources, all).map((i) => card.columns[i]?.name);
}

describe("cardTitle と visibleColumns", () => {
  const stage3 = flow?.stages[2];
  const cards = stage3?.cards ?? [];

  it("段階 3 は、読む行の 2 つのカードと、o と c を結合した行のカード", () => {
    expect(cards.map((c) => (stage3 === undefined ? "" : cardTitle(c, stage3, sources)))).toStrictEqual([
      "orders o",
      "customers c",
      "o と c を結合した行",
    ]);
  });

  it("読む行は FROM の項目の最初の列と SQL が使う列を、途中の行は最初の列と段階の句が使う列を出す", () => {
    expect(names(cards[0], false)).toStrictEqual(["id", "customer_id", "amount", "invoiced_at"]);
    expect(names(cards[1], false)).toStrictEqual(["id", "tenant_id", "name"]);
    expect(names(cards[1], true)).toHaveLength(cards[1]?.columns.length ?? -1);
    expect(names(cards[2], false)).toStrictEqual(["id", "id", "tenant_id"]);
  });
});

describe("dropLabel", () => {
  it("結合の相手が無い行と件数の外の行は言葉に、条件で外れた行は条件の句にする", () => {
    expect(dropLabel("no-partner", "JOIN customers c ON c.id = o.customer_id")).toBe("結合の相手が無い");
    expect(dropLabel("outside-limit", "LIMIT 10")).toBe("件数の外");
    expect(dropLabel("condition", "c.tenant_id = $1")).toBe("c.tenant_id = $1");
  });
});
