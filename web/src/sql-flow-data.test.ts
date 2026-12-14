import { describe, expect, it } from "vitest";

import { SqlFlowDataError, parseSqlFlows } from "./sql-flow-data";
import fixture from "./sql-flow-fixture.json";

describe("parseSqlFlows", () => {
  it("examples/postgres を erv build した SQL の動きを読む", () => {
    const [flow] = parseSqlFlows(fixture);
    if (flow === undefined) {
      throw new Error("no flow");
    }

    expect([flow.name, flow.erHref, flow.unsplit]).toStrictEqual([
      "未請求の注文を取引先ごとに集計する",
      "er-1.0.25.html",
      null,
    ]);
    expect(flow.params).toStrictEqual(["7"]);
    expect(flow.stages.map((s) => s.kind)).toStrictEqual(["read", "join", "filter", "filter", "group", "order"]);
    expect(flow.stages.map((s) => s.order)).toContainEqual({
      keys: [{ expr: "total", desc: true }],
      limit: "10",
      offset: "",
    });
    expect(flow.sources.map((s) => s.columns)).toContainEqual(["name", "id", "tenant_id"]);
    expect(flow.resultRowCount).toBe(fixture[0]?.resultRowCount);
    expect(flow.stages[0]?.cards[0]?.rows[0]).toMatchObject({ before: [], changed: [] });
  });

  it("書き換えた行の、書き換える前の値と変わった列を読む", () => {
    const row = { values: ["billed"], state: "updated", before: ["placed"], changed: [0] };
    const card = { kind: "result", source: -1, columns: [{ source: 0, name: "status" }], rows: [row], total: 1 };
    const stage = { kind: "update", clause: "", joined: -1, firstLine: 1, lastLine: 1, columns: [], cards: [card] };
    const [flow] = parseSqlFlows([{ ...fixture[0], stages: [stage] }]);

    expect(flow?.stages[0]?.cards[0]?.rows[0]).toStrictEqual({
      values: ["billed"],
      state: "updated",
      drop: "",
      clause: "",
      before: ["placed"],
      changed: [0],
    });
  });

  it("行数を言い切れなければ、行数を null にする", () => {
    const [flow] = parseSqlFlows([{ ...fixture[0], resultRowCount: null }]);

    expect(flow?.resultRowCount).toBeNull();
  });

  it("無ければ空にする", () => {
    const page: { sqlFlows?: unknown } = {};

    expect(parseSqlFlows(page.sqlFlows)).toStrictEqual([]);
  });

  const broken: Array<{ name: string; value: unknown }> = [
    { name: "列でない", value: {} },
    { name: "知らない段階の種類", value: [{ ...fixture[0], stages: [{ ...fixture[0]?.stages[0], kind: "union" }] }] },
    { name: "値が文字でも null でもない", value: [{ ...fixture[0], params: [true] }] },
    { name: "行数が整数でも null でもない", value: [{ ...fixture[0], resultRowCount: "1" }] },
  ];

  it.each(broken)("$name なら SqlFlowDataError を投げる", ({ value }) => {
    expect(() => parseSqlFlows(value)).toThrow(SqlFlowDataError);
  });
});
