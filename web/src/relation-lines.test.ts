import { describe, expect, it } from "vitest";

import { column, table, v1022 } from "./diagram-fixture";
import { boxWidth, layoutDiff } from "./diff-layout";
import type { DiagramTable, ForeignKey } from "./page-data";
import type { Line } from "./relation-lines";
import { linkedRows, routeLines } from "./relation-lines";
import { relations } from "./relations";

function fk(columns: string[], target: string, extra: Partial<ForeignKey> = {}): ForeignKey {
  return {
    columns,
    table: `public.${target}`,
    referencedColumns: ["id"],
    referencing: "many",
    referenced: "one",
    dropped: false,
    ...extra,
  };
}

function lines(tables: DiagramTable[]): Line[] {
  const layout = layoutDiff(tables);
  return routeLines(relations(tables), layout.boxes, boxWidth);
}

function describeLine(line: Line): string {
  const { from, to } = line;
  return `${line.label} | ${from.side} ${from.x},${from.y} -> ${to.side} ${to.x},${to.y}`;
}

describe("relations", () => {
  it("変わったテーブルが端にある外部キーだけを線にする。関わるだけのテーブルどうしと、図に無いテーブルを指すものは描かない", () => {
    const a = table("a", { status: "neighbor", foreignKeys: [fk(["b_id"], "b"), fk(["x_id"], "x")] });
    const b = table("b", { status: "neighbor" });
    const c = table("c", { status: "added", foreignKeys: [fk(["a_id"], "a"), fk(["gone_id"], "gone")] });

    expect(relations([c, a, b]).map((r) => `${r.from.name} -> ${r.to.name}`)).toStrictEqual(["c -> a"]);
  });
});

describe("routeLines", () => {
  it("V1_0_22：外部キーの行の右から出て、主キーの行の左に入る。削除したテーブルの線は削除と読む", () => {
    expect(lines(v1022).map((l) => describeLine(l))).toStrictEqual([
      "invoices.customer_id から customers.id へ、外部キー、N:1・必須 | right 244,162 -> left 314,403",
      "orders.customer_id から customers.id へ、外部キー、N:1・任意 | right 244,394 -> left 314,403",
      "削除した legacy_bills.customer_id から customers.id へ、外部キー、N:1・必須 | right 244,654 -> left 314,403",
    ]);
    expect(lines(v1022).map((l) => l.dropped)).toStrictEqual([false, false, true]);
  });

  it("線は箱の外へ 12px 出てから、間の真ん中で曲がる S 字にする", () => {
    const [invoices] = lines(v1022);
    expect(invoices?.path).toBe("M244 162H256C279 162 279 403 302 403H314");
  });

  it.each([
    {
      name: "0 以上は鳥の足、必ず 1 は 2 本の縦棒",
      foreignKey: fk(["p_id"], "p"),
      marks: "M254 134L244 127M254 134L244 141 M304 128V140M309 128V140",
      circles: [],
      label: "c.p_id から p.id へ、外部キー、N:1・必須",
    },
    {
      name: "0 か 1 は、箱の側の縦棒と、外側の丸",
      foreignKey: fk(["p_id"], "p", { referencing: "zeroOrOne", referenced: "zeroOrOne" }),
      marks: "M249 128V140 M309 128V140",
      circles: [
        { x: 258, y: 134 },
        { x: 300, y: 134 },
      ],
      label: "c.p_id から p.id へ、外部キー、1:1・任意",
    },
  ])("$name", ({ foreignKey, marks, circles, label }) => {
    const c = table("c", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("p_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [foreignKey],
    });
    const p = table("p", { status: "neighbor" });

    const [line] = lines([c, p]);
    expect(line?.marks).toBe(marks);
    expect(line?.circles).toStrictEqual(circles);
    expect(line?.label).toBe(label);
  });

  it("指す先が左にあるときは、箱の左から出て、指す先の右に入る", () => {
    const a = table("a", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("b_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk(["b_id"], "b")],
    });
    const b = table("b", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("a_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk(["a_id"], "a")],
    });

    const back = lines([a, b]).find((l) => l.relation.from.name === "b");
    expect(back === undefined ? "" : describeLine(back)).toBe(
      "b.a_id から a.id へ、外部キー、N:1・必須 | left 314,134 -> right 244,106",
    );
    expect(back?.path).toBe("M314 134H302C279 134 279 106 256 106H244");
    expect(back?.marks).toBe("M304 134L314 127M304 134L314 141 M254 100V112M249 100V112");
  });

  it("自分を指す外部キーは、箱の右から出て右へ戻る", () => {
    const tree = table("tree", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("parent_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk(["parent_id"], "tree")],
    });

    const [line] = lines([tree]);
    expect(line === undefined ? "" : describeLine(line)).toBe(
      "tree.parent_id から tree.id へ、外部キー、N:1・必須 | right 244,134 -> right 244,106",
    );
    expect(line?.path).toBe("M244 134H256C268 134 268 106 256 106H244");
  });

  it("複数列の外部キーは 1 本にし、読み上げの名前に列をすべて並べる", () => {
    const c = table("c", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("p_id", "bigint", { foreignKey: true, inKeys: true }),
        column("p_no", "integer", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk(["p_id", "p_no"], "p", { referencedColumns: ["id", "no"] })],
    });
    const p = table("p", {
      status: "neighbor",
      columns: [column("id", "bigint", { primaryKey: true, inKeys: true }), column("no", "integer")],
    });

    expect(lines([c, p]).map((l) => l.label)).toStrictEqual(["c.(p_id, p_no) から p.(id, no) へ、外部キー、N:1・必須"]);
  });
});

describe("linkedRows", () => {
  it("線の両端の列に、線の出入りする側を付ける。削除の線だけがつながる列は削除にする", () => {
    const rows = linkedRows(lines(v1022));
    const listRows = (id: string) =>
      [...(rows.get(id) ?? new Map())].map(([name, link]) => `${name} ${link.side}${link.dropped ? " dropped" : ""}`);

    expect(listRows("public.invoices")).toStrictEqual(["customer_id right"]);
    expect(listRows("public.legacy_bills")).toStrictEqual(["customer_id right dropped"]);
    expect(listRows("public.customers")).toStrictEqual(["id left"]);
  });

  it("両側に線がつながる列は both にする", () => {
    const tree = table("tree", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("parent_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk(["parent_id"], "tree")],
    });
    const child = table("child", {
      status: "neighbor",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("tree_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk(["tree_id"], "tree")],
    });

    expect(
      linkedRows(lines([tree, child]))
        .get("public.tree")
        ?.get("id"),
    ).toStrictEqual({ side: "both", dropped: false });
  });
});
