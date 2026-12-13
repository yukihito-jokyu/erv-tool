import { describe, expect, it } from "vitest";

import { column, table, v1022 } from "./diagram-fixture";
import { layoutFull } from "./full-layout";
import type { DiagramGroup, DiagramTable } from "./page-data";

// groups は、examples/postgres に erv.yaml のデザインの 3 つのグループを書いたときの枠を縮めたもの。
const groups: DiagramGroup[] = [
  {
    name: "取引先",
    tables: [{ id: "public.customers", keyRows: 2, allRows: 8 }],
  },
  {
    name: "注文と請求",
    tables: [
      { id: "public.orders", keyRows: 6, allRows: 10 },
      { id: "public.order_items", keyRows: 3, allRows: 5 },
      { id: "public.legacy_bills", keyRows: 3, allRows: 3 },
      { id: "public.invoices", keyRows: 6, allRows: 6 },
    ],
  },
  { name: "未分類", tables: [{ id: "public.tenants", keyRows: 2, allRows: 2 }] },
];

const unchanged = (name: string, columns = [column("id", "bigint", { primaryKey: true })]): DiagramTable =>
  table(name, { status: "unchanged", columns });

// v1021 は V1_0_21 の版のテーブル。invoices はまだ無い。
const v1021: DiagramTable[] = [
  unchanged("customers"),
  unchanged("orders"),
  unchanged("order_items"),
  unchanged("legacy_bills"),
  unchanged("tenants"),
];
// v1022full は V1_0_22 の版のテーブル（差分のみのテーブルと変わっていないテーブル）。order_items と tenants は変わっていない。
const v1022full: DiagramTable[] = [...v1022, unchanged("order_items"), unchanged("tenants")];

// lines は、帯の見出しと箱を、上から「<帯> y=<上の端>」「<テーブル> x=<左の端> y=<上の端>」の順に並べる。
function lines(tables: DiagramTable[], columns: "keys" | "all"): string[] {
  const layout = layoutFull(groups, tables, columns);
  return [
    ...layout.bands.map((b) => ({ y: b.y, text: `${b.name} y=${b.y}` })),
    ...layout.boxes.map((b) => ({ y: b.y, text: `  ${b.table.name} x=${b.x} y=${b.y} h=${b.height}` })),
  ]
    .toSorted((a, b) => a.y - b.y)
    .map((line) => line.text)
    .concat(`width=${layout.width} height=${layout.height}`);
}

function places(tables: DiagramTable[]): Map<string, string> {
  return new Map(layoutFull(groups, tables, "keys").boxes.map((b) => [b.table.name, `${b.x},${b.y}`]));
}

describe("layoutFull", () => {
  it("帯ごとに 3 つずつ並べ、4 つ目から折り返す。行の高さは枠（全部の版の最大）で決める", () => {
    // 帯の見出しの 32px 下に箱を置き、箱の行の間は 32px、帯の最後の箱の下から次の見出しまで 28px。
    // 取引先の行は 2 行の枠（108px）、注文と請求の 2 つの行は 6 行の枠（220px）。箱の高さは版の行の数で決まる。
    expect(lines(v1022full, "keys")).toStrictEqual([
      "取引先 y=12",
      "  customers x=40 y=44 h=108",
      "注文と請求 y=180",
      "  orders x=40 y=212 h=220",
      "  order_items x=300 y=212 h=80",
      "  legacy_bills x=560 y=212 h=136",
      "  invoices x=40 y=464 h=220",
      "未分類 y=712",
      "  tenants x=40 y=744 h=80",
      "width=800 height=880",
    ]);
  });

  it("版を切り替えても箱を動かさず、まだ無いテーブルの枠は空ける", () => {
    const before = places(v1021);
    const after = places(v1022full);

    expect(before.has("invoices")).toBe(false);
    for (const [name, at] of before) {
      expect(after.get(name), name).toBe(at);
    }
  });

  it("すべての列では、すべての列の枠で行の高さを決める", () => {
    expect(lines(v1022full, "all")).toStrictEqual([
      "取引先 y=12",
      "  customers x=40 y=44 h=276",
      "注文と請求 y=348",
      "  orders x=40 y=380 h=332",
      "  order_items x=300 y=380 h=80",
      "  legacy_bills x=560 y=380 h=136",
      "  invoices x=40 y=744 h=220",
      "未分類 y=992",
      "  tenants x=40 y=1024 h=80",
      "width=800 height=1160",
    ]);
  });

  it("枠より箱の行が多ければ、重ならないよう箱に合わせる", () => {
    const small: DiagramGroup[] = [
      { name: "a", tables: [{ id: "public.orders", keyRows: 1, allRows: 1 }] },
      { name: "b", tables: [{ id: "public.tenants", keyRows: 1, allRows: 1 }] },
    ];
    const layout = layoutFull(small, v1022full, "keys");

    expect(layout.bands.map((b) => `${b.name} y=${b.y}`)).toStrictEqual(["a y=12", "b y=292"]);
  });
});
