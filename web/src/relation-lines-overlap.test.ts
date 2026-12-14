import { describe, expect, it } from "vitest";

import { column, table } from "./diagram-fixture";
import { boxWidth, layoutDiff } from "./diff-layout";
import type { DiagramTable, ForeignKey } from "./page-data";
import { routeLines } from "./relation-lines";
import { relations } from "./relations";

function fk(extra: Partial<ForeignKey>): ForeignKey {
  return {
    columns: ["customer_id"],
    columnLabels: ["customer_id"],
    table: "public.customers",
    referencedColumns: ["id"],
    referencedColumnLabels: ["id"],
    referencing: "many",
    referenced: "one",
    dropped: false,
    state: "confirmed",
    ...extra,
  };
}

function tables(foreignKeys: ForeignKey[]): DiagramTable[] {
  const orders = table("orders", {
    columns: [column("customer_id", "bigint", { inKeys: true })],
    foreignKeys,
  });
  const customers = table("customers", {
    status: "neighbor",
    columns: [column("id", "bigint", { primaryKey: true, inKeys: true })],
  });
  return [orders, customers];
}

function route(list: DiagramTable[]) {
  return routeLines(relations(list), layoutDiff(list).boxes, boxWidth).map((l) => ({
    path: l.path,
    ys: `${l.from.y} -> ${l.to.y}`,
  }));
}

describe("routeLines：同じ両端の線", () => {
  it("消した外部キーと同じ列の組の推定の線は、行の中で上下にずらし、削除の実線と推定の破線を見分けられるようにする", () => {
    const [removed, inferred] = route(tables([fk({ dropped: true }), fk({ state: "inferred" })]));

    expect(removed?.path).not.toBe(inferred?.path);
    // 行の真ん中は 106。先の線を 7px 上に、後の線を 7px 下にずらす
    expect([removed?.ys, inferred?.ys]).toStrictEqual(["99 -> 99", "113 -> 113"]);
  });

  it("推定の線が無ければ、削除の線は行の真ん中のまま", () => {
    const [alone] = route(tables([fk({ dropped: true })]));
    const [withInferred] = route(tables([fk({ dropped: true }), fk({ state: "inferred" })]));

    expect(alone?.ys).toBe("106 -> 106");
    expect(withInferred?.ys).not.toBe(alone?.ys);
  });
});
