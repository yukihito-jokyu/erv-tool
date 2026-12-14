// ER 図の関連の線（#22）。線は外部キーの行の横から出て、指す先の行の横に入る S 字にする（#16）。
// 両端には多重度の記号を描く。寸法はデザイン「erv 画面デザイン」の差分のみから取った。箱の幅を引数に取り、どの配置でも使える。

import type { Box } from "./diff-layout";
import { headerHeight, rowHeight } from "./diff-layout";
import type { DiagramTable, Multiplicity } from "./page-data";
import type { Relation } from "./relations";
import { label } from "./table-label";

export type Side = "left" | "right";

// End は、線の端。x は箱の縁、y は行の縦の真ん中。side は箱のどちらの縁か。
export type End = { x: number; y: number; side: Side; multiplicity: Multiplicity };

export type Point = { x: number; y: number };

// Line は、描く線 1 本。path は線、marks は多重度の記号の線、circles は 0 か 1 の丸の中心。
export type Line = {
  relation: Relation;
  dropped: boolean;
  from: End;
  to: End;
  path: string;
  marks: string;
  circles: Point[];
  label: string;
};

// LinkedRow は、線がつながる列。side は線が出入りする側で、両側なら both。dropped は削除の線だけがつながること。
export type LinkedRow = { side: Side | "both"; dropped: boolean };

type PlacedBox = Pick<Box, "table" | "rows" | "x" | "y">;

// 箱の外へまっすぐ出す長さと、自分を指す線が箱の外へ膨らむ幅。
const stub = 12;
const loop = 24;
// 多重度の記号の寸法。鳥の足は箱から 10px で開き幅 ±7、縦棒は箱から 5px と 10px で高さ ±6、丸は箱から 14px で半径 4。
const footLength = 10;
const footSpread = 7;
const nearBar = 5;
const farBar = 10;
const barHalf = 6;
const circleAt = 14;
const halves = 2;

// rowY は、箱の列 name の行の縦の真ん中を返す。行に出ていなければ見出しの真ん中にする。
function rowY(box: PlacedBox, name: string | undefined): number {
  const i = box.rows.findIndex((r) => r.kind === "column" && r.column.change !== "dropped" && r.column.name === name);
  return i < 0 ? box.y + headerHeight / halves : box.y + headerHeight + i * rowHeight + rowHeight / halves;
}

// sides は、指す側と指される側の箱の、線が出入りする側を返す。横に並ばない（同じ列の）ときは、どちらも右にする。
function sides(from: PlacedBox, to: PlacedBox, width: number): [Side, Side] {
  if (from.x + width <= to.x) {
    return ["right", "left"];
  }
  if (to.x + width <= from.x) {
    return ["left", "right"];
  }
  return ["right", "right"];
}

// outward は、箱の side の縁から外へ向かう向き。
function outward(side: Side): number {
  return side === "right" ? 1 : -1;
}

function curve(from: End, to: End): string {
  const a = from.x + stub * outward(from.side);
  const b = to.x + stub * outward(to.side);
  let middle = (from.x + to.x) / halves;
  if (from.side === to.side) {
    middle = from.side === "right" ? Math.max(from.x, to.x) + loop : Math.min(from.x, to.x) - loop;
  }
  return `M${from.x} ${from.y}H${a}C${middle} ${from.y} ${middle} ${to.y} ${b} ${to.y}H${to.x}`;
}

function bar(x: number, y: number): string {
  return `M${x} ${y - barHalf}V${y + barHalf}`;
}

// mark は、端 end の多重度の記号の線と、0 か 1 の丸の中心を返す。
function mark(end: End): { path: string; circle: Point | null } {
  const d = outward(end.side);
  const { x, y } = end;
  switch (end.multiplicity) {
    case "many": {
      const tip = x + footLength * d;
      return { path: `M${tip} ${y}L${x} ${y - footSpread}M${tip} ${y}L${x} ${y + footSpread}`, circle: null };
    }
    case "one": {
      return { path: bar(x + farBar * d, y) + bar(x + nearBar * d, y), circle: null };
    }
    case "zeroOrOne": {
      return { path: bar(x + nearBar * d, y), circle: { x: x + circleAt * d, y } };
    }
  }
}

function columnsText(table: DiagramTable, columns: string[]): string {
  const list = columns.length === 1 ? (columns[0] ?? "") : `(${columns.join(", ")})`;
  return `${label(table)}.${list}`;
}

// lineLabel は、線の読み上げの名前。「<指す側> から <指される側> へ、外部キー、N:1・必須」の形にする。
function lineLabel({ from, foreignKey, to }: Relation, dropped: boolean): string {
  const count = foreignKey.referencing === "many" ? "N:1" : "1:1";
  const required = foreignKey.referenced === "one" ? "必須" : "任意";
  const head = dropped ? "削除した " : "";
  return `${head}${columnsText(from, foreignKey.columns)} から ${columnsText(to, foreignKey.referencedColumns)} へ、外部キー、${count}・${required}`;
}

// routeLines は、relations の線を、boxes の箱の場所から引く。箱の無いテーブルの線は描かない。width は箱の幅。
export function routeLines(list: Relation[], boxes: PlacedBox[], width: number): Line[] {
  const boxOf = new Map(boxes.map((b) => [b.table.id, b]));
  return list.flatMap((relation) => {
    const fromBox = boxOf.get(relation.from.id);
    const toBox = boxOf.get(relation.to.id);
    if (fromBox === undefined || toBox === undefined) {
      return [];
    }
    const [fromSide, toSide] = sides(fromBox, toBox, width);
    const edge = (box: PlacedBox, side: Side) => (side === "right" ? box.x + width : box.x);
    const { foreignKey } = relation;
    const from: End = {
      x: edge(fromBox, fromSide),
      y: rowY(fromBox, foreignKey.columns[0]),
      side: fromSide,
      multiplicity: foreignKey.referencing,
    };
    const to: End = {
      x: edge(toBox, toSide),
      y: rowY(toBox, foreignKey.referencedColumns[0]),
      side: toSide,
      multiplicity: foreignKey.referenced,
    };
    const dropped = relation.from.status === "dropped" || relation.to.status === "dropped";
    const ends = [mark(from), mark(to)];
    return [
      {
        relation,
        dropped,
        from,
        to,
        path: curve(from, to),
        marks: ends.map((e) => e.path).join(" "),
        circles: ends.flatMap((e) => (e.circle === null ? [] : [e.circle])),
        label: lineLabel(relation, dropped),
      },
    ];
  });
}

// linkedRows は、線の両端の列を、テーブルの id ごと・列の名前ごとに返す。削除でない線が 1 本でもつながる列は、削除にしない。
export function linkedRows(lines: Line[]): Map<string, Map<string, LinkedRow>> {
  const out = new Map<string, Map<string, LinkedRow>>();
  const link = (table: DiagramTable, columns: string[], side: Side, dropped: boolean) => {
    const rows = out.get(table.id) ?? new Map<string, LinkedRow>();
    out.set(table.id, rows);
    for (const name of columns) {
      const known = rows.get(name);
      rows.set(
        name,
        known === undefined
          ? { side, dropped }
          : { side: known.side === side ? side : "both", dropped: known.dropped && dropped },
      );
    }
  };
  for (const line of lines) {
    const { from, foreignKey, to } = line.relation;
    link(from, foreignKey.columns, line.from.side, line.dropped);
    link(to, foreignKey.referencedColumns, line.to.side, line.dropped);
  }
  return out;
}
