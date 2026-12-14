import { describe, expect, it } from "vitest";

import { column, table, v1022 } from "./diagram-fixture";
import { boxWidth, layoutDiff } from "./diff-layout";
import type { DiagramTable, ForeignKey } from "./page-data";
import type { Row } from "./diff-layout";
import type { Line, LinkedRow } from "./relation-lines";
import { linkedRows, routeLines } from "./relation-lines";
import { fullRelations, relations } from "./relations";

function fk(columns: string[], target: string, extra: Partial<ForeignKey> = {}): ForeignKey {
  return {
    columns,
    columnLabels: columns,
    table: `public.${target}`,
    referencedColumns: ["id"],
    referencedColumnLabels: extra.referencedColumns ?? ["id"],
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

// listLinks は、id のテーブルの、線がつながる行を「<列の変わり方> <列> <側>[ dropped]」で並べる。
function listLinks(got: Line[], id: string): string[] {
  return [...(linkedRows(got).get(id) ?? new Map<Row, LinkedRow>())].map(
    ([row, link]) =>
      `${row.kind === "column" ? `${row.column.change || "same"} ${row.column.name}` : row.kind} ${link.side}${link.dropped ? " dropped" : ""}`,
  );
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

  it("全体では、関わるだけのテーブルどうしも含めて描き、版で消えた外部キーと図に無いテーブルを指すものは描かない", () => {
    const a = table("a", { status: "neighbor", foreignKeys: [fk(["b_id"], "b"), fk(["x_id"], "x")] });
    const b = table("b", { status: "unchanged" });
    const c = table("c", { foreignKeys: [fk(["a_id"], "a"), fk(["old_b_id"], "b", { dropped: true })] });

    expect(fullRelations([c, a, b]).map((r) => `${r.from.name} -> ${r.to.name}`)).toStrictEqual(["c -> a", "a -> b"]);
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

  it("読み上げの列は Go の書いた名前で出し、「.」のある列の名前とテーブルの名前が混ざらない", () => {
    const c = table("c", {
      status: "added",
      columns: [column("id", "bigint", { primaryKey: true, inKeys: true }), column("p.id", "bigint", { inKeys: true })],
      foreignKeys: [
        fk(["p.id"], "p", { columnLabels: ['"p.id"'], referencedColumns: ["a.b"], referencedColumnLabels: ['"a.b"'] }),
      ],
    });
    const p = table("p", {
      status: "neighbor",
      columns: [column("a.b", "bigint", { primaryKey: true, inKeys: true })],
    });

    expect(lines([c, p]).map((l) => l.label)).toStrictEqual(['c."p.id" から p."a.b" へ、外部キー、N:1・必須']);
  });
});

describe("routeLines：複合の外部キー", () => {
  // orders の行の真ん中は id が 106、その次が 134、その次が 162。線は customer_id の行から、customers の id の行へつなぐ
  it.each([
    {
      name: "テナントの列を先頭に含むときは、隠したテナントの列の代わりに、両端で箱に出ている対の列をつなぐ",
      first: "tenant_id",
      y: "134 -> 134",
    },
    {
      name: "対の列が片方の箱にしか出ていなければ、両端で出ている次の対の列をつなぐ",
      first: "shop_id",
      y: "162 -> 162",
    },
  ])("$name", ({ first, y }) => {
    const customers = table("customers", {
      status: "neighbor",
      columns: [
        column("tenant_id", "bigint", { primaryKey: true, inKeys: true, tenant: true }),
        column("id", "bigint", { primaryKey: true, inKeys: true }),
      ],
    });
    const orders = table("orders", {
      status: "added",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column(first, "bigint", { foreignKey: true, inKeys: true, tenant: first === "tenant_id" }),
        column("customer_id", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk([first, "customer_id"], "customers", { referencedColumns: ["tenant_id", "id"] })],
    });

    expect(lines([orders, customers]).map((l) => `${l.label} | ${l.from.y} -> ${l.to.y}`)).toStrictEqual([
      `orders.(${first}, customer_id) から customers.(tenant_id, id) へ、外部キー、N:1・必須 | ${y}`,
    ]);
  });
});

describe("routeLines：自分を指す線と、消したものにつながる線", () => {
  it("同じ列を指す自分への外部キーは、右の縁から出て、同じ行の右の縁へ高さのある輪で戻る。両端の記号を重ねない", () => {
    const loop = table("self_loop", {
      status: "added",
      columns: [column("id", "bigint", { primaryKey: true, foreignKey: true, inKeys: true })],
      foreignKeys: [fk(["id"], "self_loop", { referencing: "zeroOrOne" })],
    });

    // id の行の真ん中は 40 + 52 + 14 = 106。出る端を 7px 上に、入る端を 7px 下にずらす
    const [line] = lines([loop]);
    expect(line === undefined ? "" : describeLine(line)).toBe(
      "self_loop.id から self_loop.id へ、外部キー、1:1・必須 | right 244,99 -> right 244,113",
    );
    expect(line?.path).toBe("M244 99H256C272 89 272 123 256 113H244");
    expect(line?.marks).toBe("M249 93V105 M254 107V119M249 107V119");
  });

  it("版で消えた外部キーは、両端のテーブルが残っていても削除の線にし、外部キーだった列から出す", () => {
    const ref = table("ref", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("parent_id", "bigint", { inKeys: true }),
        column("note", "text"),
      ],
      foreignKeys: [fk(["parent_id"], "parent", { dropped: true })],
    });
    const parent = table("parent", { status: "neighbor" });

    const [line] = lines([ref, parent]);
    expect(line === undefined ? "" : describeLine(line)).toBe(
      "削除した ref.parent_id から parent.id へ、外部キー、N:1・必須 | right 244,134 -> left 314,134",
    );
    expect(line?.dropped).toBe(true);
  });

  it("消したテーブルの線は、同じ版で消した指される列の行に入り、その行を強調する", () => {
    const parent = table("live_parent", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("code", "bigint", { change: "dropped", inKeys: true }),
      ],
    });
    const child = table("old_child", {
      status: "dropped",
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("parent_code", "bigint", { foreignKey: true, inKeys: true }),
      ],
      foreignKeys: [fk(["parent_code"], "live_parent", { referencedColumns: ["code"] })],
    });

    const got = lines([parent, child]);
    expect(got.map((l) => describeLine(l))).toStrictEqual([
      "削除した old_child.parent_code から live_parent.code へ、外部キー、N:1・必須 | right 244,134 -> left 314,134",
    ]);
    expect(listLinks(got, "public.live_parent")).toStrictEqual(["dropped code left dropped"]);
  });

  it("外部キーの列を消すと、削除の線は消した列の行から出る", () => {
    const c = table("c", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("p_id", "bigint", { change: "dropped", inKeys: true }),
      ],
      foreignKeys: [fk(["p_id"], "p", { dropped: true })],
    });
    const p = table("p", { status: "neighbor" });

    const [line] = lines([c, p]);
    expect(line === undefined ? "" : describeLine(line)).toBe(
      "削除した c.p_id から p.id へ、外部キー、N:1・必須 | right 244,134 -> left 314,134",
    );
    expect(listLinks(lines([c, p]), "public.c")).toStrictEqual(["dropped p_id right dropped"]);
  });

  it("消して足し直した列では、削除の線は消した列の行に、ほかの線は足した列の行に入る", () => {
    const p = table("p", {
      columns: [
        column("id", "bigint", { primaryKey: true, inKeys: true }),
        column("code", "text", { change: "added", inKeys: true }),
        column("code", "bigint", { change: "dropped", inKeys: true }),
      ],
    });
    const live = table("live", {
      status: "added",
      columns: [column("p_code", "text", { foreignKey: true, inKeys: true })],
      foreignKeys: [fk(["p_code"], "p", { referencedColumns: ["code"] })],
    });
    const gone = table("gone", {
      status: "dropped",
      columns: [column("p_code", "bigint", { foreignKey: true, inKeys: true })],
      foreignKeys: [fk(["p_code"], "p", { referencedColumns: ["code"] })],
    });

    // p の code の行は、足した列が上から 2 行目（40 + 52 + 28 + 14）、消した列が 3 行目（+ 28）
    const got = lines([p, live, gone]);
    expect(got.map((l) => `${l.relation.from.name} ${String(l.to.y)}`)).toStrictEqual(["live 134", "gone 162"]);
    expect(listLinks(got, "public.p")).toStrictEqual(["added code left", "dropped code left dropped"]);
  });
});

describe("linkedRows", () => {
  it("線の両端の列に、線の出入りする側を付ける。削除の線だけがつながる列は削除にする", () => {
    const got = lines(v1022);

    expect(listLinks(got, "public.invoices")).toStrictEqual(["same customer_id right"]);
    expect(listLinks(got, "public.legacy_bills")).toStrictEqual(["same customer_id right dropped"]);
    expect(listLinks(got, "public.customers")).toStrictEqual(["same id left"]);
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

    expect(listLinks(lines([tree, child]), "public.tree")).toStrictEqual(["same parent_id right", "same id both"]);
  });
});
