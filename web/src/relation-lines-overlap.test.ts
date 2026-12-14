import { describe, expect, it } from "vitest";

import { column, table } from "./diagram-fixture";
import { boxWidth, layoutDiff } from "./diff-layout";
import type { DiagramTable, ForeignKey } from "./page-data";
import { linkedRows, routeLines } from "./relation-lines";
import { relations } from "./relations";

function fk(extra: Partial<ForeignKey>): ForeignKey {
  return {
    key: "",
    columns: ["customer_id"],
    columnLabels: ["customer_id"],
    table: "public.customers",
    referencedColumns: ["id"],
    referencedColumnLabels: ["id"],
    referencing: "many",
    referenced: "one",
    dropped: false,
    inFull: true,
    state: "confirmed",
    detail: null,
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

// hitGaps は、線を上から順に並べ、隣り合う線の縦の間と、押す当たりの太さを返す。当たりが隣の線の真ん中を覆わないなら、間は太さの半分より広い
function hitGaps(list: DiagramTable[]): Array<{ gap: number; hit: number }> {
  const got = routeLines(relations(list), layoutDiff(list).boxes, boxWidth).toSorted((a, b) => a.from.y - b.from.y);
  return got.slice(1).map((line, i) => ({ gap: line.from.y - (got[i]?.from.y ?? 0), hit: line.hitWidth }));
}

// 当たりの太さの半分が、線から外へ覆う幅
const halves = 2;

describe("routeLines：線を押す当たり", () => {
  const alone = 12;
  const shared = 4;

  it("1 本だけの線の当たりは 12px の太さのまま", () => {
    const list = tables([fk({})]);
    expect(routeLines(relations(list), layoutDiff(list).boxes, boxWidth).map((l) => l.hitWidth)).toStrictEqual([alone]);
  });

  it("同じ両端の線が 4 本なら、当たりを線の間まで細くし、隣の線の真ん中を覆わない", () => {
    const gaps = hitGaps(tables(Array.from({ length: shared }, () => fk({}))));

    expect(gaps).toHaveLength(shared - 1);
    for (const { gap, hit } of gaps) {
      expect(hit).toBeGreaterThan(0);
      expect(gap).toBeGreaterThan(hit / halves);
    }
  });
});

function selfLoops(count: number): DiagramTable[] {
  const fks = Array.from({ length: count }, () => fk({ table: "public.nodes", columns: ["id"], columnLabels: ["id"] }));
  return [
    table("nodes", {
      status: "added",
      columns: [column("id", "bigint", { primaryKey: true, foreignKey: true, inKeys: true })],
      foreignKeys: fks,
    }),
  ];
}

describe("routeLines：同じ行に戻る線が 2 本以上", () => {
  const loops = 2;

  it("1 本目は 1 本だけのときと同じ輪にし、2 本目はその外を回る輪にして、重ねない", () => {
    const [alone] = route(selfLoops(1));
    const [inner, outer] = route(selfLoops(loops));

    expect(inner).toStrictEqual(alone);
    expect(outer?.path).not.toBe(inner?.path);
    expect(outer?.ys).not.toBe(inner?.ys);
  });

  it("当たりは、隣の輪の真ん中を覆わない太さにする", () => {
    const gaps = hitGaps(selfLoops(loops));

    expect(gaps).toHaveLength(loops - 1);
    for (const { gap, hit } of gaps) {
      expect(hit).toBeGreaterThan(0);
      expect(gap).toBeGreaterThan(hit / halves);
    }
  });
});

// links は、線がつながる行を「<テーブル> <列> <側>[ dropped][ inferred]」で並べる
function links(list: DiagramTable[]): string[] {
  const lines = routeLines(relations(list), layoutDiff(list).boxes, boxWidth);
  return [...linkedRows(lines)].flatMap(([id, rows]) =>
    [...rows].map(
      ([row, link]) =>
        `${id} ${row.kind === "column" ? row.column.name : row.kind} ${link.side}${link.dropped ? " dropped" : ""}${link.inferred ? " inferred" : ""}`,
    ),
  );
}

describe("linkedRows：同じ行につながる削除の線・推定の線・確認済みの線", () => {
  const removed = fk({ dropped: true });
  const inferred = fk({ state: "inferred", referenced: "zeroOrOne" });
  const confirmed = fk({});

  it.each([
    { name: "削除の線と推定の線なら推定", foreignKeys: [removed, inferred], want: " inferred" },
    { name: "推定の線と削除の線なら推定", foreignKeys: [inferred, removed], want: " inferred" },
    { name: "削除の線と確認済みの線なら確認済み", foreignKeys: [removed, confirmed], want: "" },
    { name: "推定の線と確認済みの線なら確認済み", foreignKeys: [inferred, confirmed], want: "" },
    { name: "削除の線だけなら削除", foreignKeys: [removed], want: " dropped" },
  ])("$name", ({ foreignKeys, want }) => {
    expect(links(tables(foreignKeys))).toStrictEqual([
      `public.orders customer_id right${want}`,
      `public.customers id left${want}`,
    ]);
  });
});
