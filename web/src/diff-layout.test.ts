import { describe, expect, it } from "vitest";

import { column, table, v1022 } from "./diagram-fixture";
import type { Row } from "./diff-layout";
import { layoutDiff, visibleRows } from "./diff-layout";
import type { DiagramTable } from "./page-data";

function describeRow(row: Row): string {
  switch (row.kind) {
    case "column": {
      return row.column.name;
    }
    case "more": {
      return `ほか ${row.count} 列`;
    }
    case "index": {
      return `IX+ ${row.index.name}`;
    }
  }
}

function find(tables: DiagramTable[], name: string): DiagramTable {
  const t = tables.find((x) => x.name === name);
  if (t === undefined) {
    throw new Error(name);
  }
  return t;
}

describe("visibleRows", () => {
  it.each([
    {
      name: "変えたテーブルは、キーと変わった列を出し、ほかを「ほか N 列」にまとめ、足した索引を後に置く",
      table: find(v1022, "orders"),
      want: ["id", "customer_id", "amount", "invoiced_at", "ほか 5 列", "IX+ ix_orders_invoiced_at"],
    },
    {
      name: "足したテーブルは、すべての列を出す",
      table: find(v1022, "invoices"),
      want: ["id", "invoice_no", "customer_id", "issued_on", "total_amount", "status"],
    },
    {
      name: "消したテーブルは、すべての列を出す",
      table: find(v1022, "legacy_bills"),
      want: ["id", "customer_id", "amount"],
    },
    {
      name: "関わるテーブルは、キーだけを出す",
      table: find(v1022, "customers"),
      want: ["id", "ほか 7 列"],
    },
    {
      name: "出す列は erv build が決めた inKeys に従う",
      table: table("t", {
        status: "neighbor",
        columns: [
          column("id", "bigint", { primaryKey: true }),
          column("code", "text", { inKeys: true }),
          column("note", "text"),
        ],
      }),
      want: ["code", "ほか 2 列"],
    },
    {
      name: "まとめる列が無ければ「ほか」を出さない",
      table: table("t", { status: "neighbor" }),
      want: ["id"],
    },
  ])("$name", ({ table: t, want }) => {
    expect(visibleRows(t).map((row) => describeRow(row))).toStrictEqual(want);
  });
});

// positions は、箱ごとの「<名前> x=<左> y=<上> h=<高さ>」を名前の順に並べ、最後に図の大きさを置く。
function positions(tables: DiagramTable[]): string[] {
  const layout = layoutDiff(tables);
  const boxes = layout.boxes.map((b) => `${b.table.name} x=${b.x} y=${b.y} h=${b.height}`).toSorted();
  return [...boxes, `size ${layout.width}x${layout.height}`];
}

describe("layoutDiff", () => {
  it("V1_0_22：変わったテーブルを中央の列に積み、指されるテーブルを右に、つながる行の高さに寄せて置く", () => {
    // customers の id の行（上から 66px）を、invoices（162）・orders（394）・legacy_bills（654）の customer_id の行の平均に寄せる
    expect(positions(v1022)).toStrictEqual([
      "customers x=314 y=337 h=108",
      "invoices x=24 y=40 h=220",
      "legacy_bills x=24 y=560 h=136",
      "orders x=24 y=300 h=220",
      "size 558x736",
    ]);
  });

  it("変わったテーブルを指すテーブルは左に置く", () => {
    const items = table("order_items", {
      status: "neighbor",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("order_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [
        {
          columns: ["order_id"],
          table: "public.orders",
          referencedColumns: ["id"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
      ],
    });
    const orders = table("orders", {
      columns: [column("id", "bigint", { primaryKey: true, change: "changed", inKeys: true })],
    });

    // order_items の order_id の行（上から 94px）を、orders の id の行（40 + 66）に寄せる。上の端より上には置かない
    expect(positions([orders, items])).toStrictEqual([
      "order_items x=24 y=40 h=108",
      "orders x=314 y=40 h=80",
      "size 558x188",
    ]);
  });

  it("変わったテーブルどうしが指し合うときは、中央の列を指す向きで分ける（指す側が左）", () => {
    const parent = table("parent", { status: "added" });
    const child = table("child", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("parent_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [
        {
          columns: ["parent_id"],
          table: "public.parent",
          referencedColumns: ["id"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
      ],
    });
    const self = table("tree", {
      foreignKeys: [
        {
          columns: ["id"],
          table: "public.tree",
          referencedColumns: ["id"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
      ],
    });

    expect(positions([child, parent, self])).toStrictEqual([
      "child x=24 y=40 h=108",
      "parent x=314 y=40 h=80",
      "tree x=314 y=160 h=80",
      "size 558x280",
    ]);
  });

  it("変わったテーブルどうしが輪になって指し合っても、空の列を作らない", () => {
    const a = table("a", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("b_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [
        {
          columns: ["b_id"],
          table: "public.b",
          referencedColumns: ["id"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
      ],
    });
    const b = table("b", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("a_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [
        {
          columns: ["a_id"],
          table: "public.a",
          referencedColumns: ["id"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
      ],
    });

    expect(positions([a, b])).toStrictEqual(["a x=24 y=40 h=108", "b x=314 y=40 h=108", "size 558x188"]);
  });

  it("右に置く箱が重なるときは、下へずらす", () => {
    const a = table("a", { status: "neighbor" });
    const b = table("b", { status: "neighbor" });
    const c = table("c", {
      columns: [
        column("a_id", "bigint", { foreignKey: true, inKeys: true }),
        column("b_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [
        {
          columns: ["a_id"],
          table: "public.a",
          referencedColumns: ["id"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
        {
          columns: ["b_id"],
          table: "public.b",
          referencedColumns: ["id"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
      ],
    });

    expect(positions([c, a, b])).toStrictEqual([
      "a x=314 y=40 h=80",
      "b x=314 y=160 h=80",
      "c x=24 y=40 h=108",
      "size 558x280",
    ]);
  });

  it("主キーでない列を指す外部キーは、指される列も箱に出す", () => {
    const codes = table("codes", {
      status: "neighbor",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("code", "text"),
        column("label", "text"),
      ],
    });
    const items = table("items", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("code", "text", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [
        {
          columns: ["code"],
          table: "public.codes",
          referencedColumns: ["code"],
          referencing: "many",
          referenced: "one",
          dropped: false,
        },
      ],
    });

    const box = layoutDiff([items, codes]).boxes.find((b) => b.table.name === "codes");
    expect(box?.rows.map((row) => describeRow(row))).toStrictEqual(["id", "code", "ほか 1 列"]);
  });

  it("テーブルが無ければ何も置かない", () => {
    expect(positions([])).toStrictEqual(["size 0x0"]);
  });
});
