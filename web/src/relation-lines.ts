// ER 図の関連の線（#22）。線は外部キーの行の横から出て、指す先の行の横に入る S 字にする（#16）。
// 両端には多重度の記号を描く。寸法はデザイン「erv 画面デザイン」の差分のみから取った。箱の幅を引数に取り、どの配置でも使える。

import type { Box, Row } from "./diff-layout";
import { headerHeight, rowHeight } from "./diff-layout";
import type { DiagramTable, ForeignKey, Multiplicity } from "./page-data";
import type { Relation } from "./relations";

export type Side = "left" | "right";

// End は、線の端。x は箱の縁、y は行の縦の真ん中。side は箱のどちらの縁か。rows は、端の外部キーの列の行。
export type End = { x: number; y: number; side: Side; multiplicity: Multiplicity; rows: Row[] };

export type Point = { x: number; y: number };

// Line は、描く線 1 本。path は線、marks は多重度の記号の線、circles は 0 か 1 の丸の中心。inferred は推定の関連の線（#28）。
// selectable は、押して詳細を出せる線（#29）。削除の線と、Go が詳細を持たせなかった線は選べない。hitWidth は、押す当たりの
// 太さ。隣の線を覆わないよう、線の間より太くしない。
export type Line = {
  relation: Relation;
  dropped: boolean;
  inferred: boolean;
  selectable: boolean;
  hitWidth: number;
  from: End;
  to: End;
  path: string;
  marks: string;
  circles: Point[];
  label: string;
};

// LinkedRow は、線がつながる列の行。side は線が出入りする側で、両側なら both。dropped は削除の線だけがつながること。inferred は、
// 行の色を決める線（削除でない線があればそれ、無ければ削除の線）がすべて推定であること。
export type LinkedRow = { side: Side | "both"; dropped: boolean; inferred: boolean };

type PlacedBox = Pick<Box, "table" | "rows" | "x" | "y">;

const stub = 12;
const loop = 24;
// 同じ行に戻る線は、出る端を上に、入る端を下にずらし、両端の記号を重ねない。輪は上下に loopBulge ふくらませて、
// 記号の外に見える大きさにする。横は、ほかの輪と同じく箱から loop まで（図の左右の余白の中）に収める。
const loopSpread = 7;
const loopReach = 16;
const loopBulge = 10;
// 同じ行に戻る線が 2 本以上なら、2 本目からは端を loopNest まで上下に広げ、輪を外へ大きくして、前の輪の外を回す。端は行の中に収める。
const loopNest = 5;
// 線を押す当たりの太さ（#29）。
const hitStroke = 12;
// 多重度の記号の寸法。鳥の足は箱から 10px で開き幅 ±7、縦棒は箱から 5px と 10px で高さ ±6、丸は箱から 14px で半径 4。
const footLength = 10;
const footSpread = 7;
const nearBar = 5;
const farBar = 10;
const barHalf = 6;
const circleAt = 14;
const halves = 2;

// columnRow は、box の行のうち、線の端の列 name がつながる行。削除の線は消した列の行を、ほかの線は消していない列の行を
// 先に探し、無ければもう一方を使う。同じ版で消して足し直した列は、同じ名前で 2 行になるため。
function columnRow(box: PlacedBox, name: string, dropped: boolean): Row | undefined {
  const find = (droppedRow: boolean) =>
    box.rows.find(
      (r) => r.kind === "column" && r.column.name === name && (r.column.change === "dropped") === droppedRow,
    );
  return find(dropped) ?? find(!dropped);
}

function rowY(box: PlacedBox, row: Row): number {
  return box.y + headerHeight + box.rows.indexOf(row) * rowHeight + rowHeight / halves;
}

function sides(from: PlacedBox, to: PlacedBox, width: number): [Side, Side] {
  if (from.x + width <= to.x) {
    return ["right", "left"];
  }
  if (to.x + width <= from.x) {
    return ["left", "right"];
  }
  return ["right", "right"];
}

function outward(side: Side): number {
  return side === "right" ? 1 : -1;
}

// curve は、from から to への線。sameRow は、同じ行の同じ縁に戻る線。nest は、その輪を前の輪の外へ広げた幅。
function curve(from: End, to: End, sameRow: boolean, nest: number): string {
  const a = from.x + stub * outward(from.side);
  const b = to.x + stub * outward(to.side);
  if (sameRow) {
    const reach = a + (loopReach + nest * halves) * outward(from.side);
    const bulge = loopBulge + nest;
    return `M${from.x} ${from.y}H${a}C${reach} ${from.y - bulge} ${reach} ${to.y + bulge} ${b} ${to.y}H${to.x}`;
  }
  let middle = (from.x + to.x) / halves;
  if (from.side === to.side) {
    middle = from.side === "right" ? Math.max(from.x, to.x) + loop : Math.min(from.x, to.x) - loop;
  }
  return `M${from.x} ${from.y}H${a}C${middle} ${from.y} ${middle} ${to.y} ${b} ${to.y}H${to.x}`;
}

function bar(x: number, y: number): string {
  return `M${x} ${y - barHalf}V${y + barHalf}`;
}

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

// columnsText は、線の一方の端を「<テーブル>.<列>」の形にする。列が 2 つ以上なら「<テーブル>.(<列>, <列>)」。
export function columnsText(table: DiagramTable, columns: string[]): string {
  const list = columns.length === 1 ? (columns[0] ?? "") : `(${columns.join(", ")})`;
  return `${table.label}.${list}`;
}

function countOf(multiplicity: Multiplicity): string {
  return multiplicity === "many" ? "N" : "1";
}

export const stateNames = { confirmed: "確認済み", inferred: "推定" } as const;

// multiplicityText は、関連の数を「N:1・必須」の形にする。指される側が必ず 1 なら必須、そうでなければ任意。
export function multiplicityText(foreignKey: ForeignKey): string {
  const count = `${countOf(foreignKey.referencing)}:${countOf(foreignKey.referenced)}`;
  return `${count}・${foreignKey.referenced === "one" ? "必須" : "任意"}`;
}

// lineLabel は、線の読み上げの名前。「<指す側> から <指される側> へ、確認済み、N:1・必須」の形にする（デザインの差分のみ）。
function lineLabel({ from, foreignKey, to }: Relation, dropped: boolean): string {
  const head = dropped ? "削除した " : "";
  return `${head}${columnsText(from, foreignKey.columnLabels)} から ${columnsText(to, foreignKey.referencedColumnLabels)} へ、${stateNames[foreignKey.state]}、${multiplicityText(foreignKey)}`;
}

// placeEnds は、線の両端の箱と、線をつなぐ行を返す。行は、外部キーの列と指される列の対のうち、両端の箱に出ている最初の
// 対の行（隠したテナントの列の対は飛ばす）。箱か、そうした対が無ければ undefined。
function placeEnds(
  { from, to, foreignKey }: Relation,
  boxOf: Map<string, PlacedBox>,
  dropped: boolean,
): { fromBox: PlacedBox; toBox: PlacedBox; fromRow: Row; toRow: Row } | undefined {
  const fromBox = boxOf.get(from.id);
  const toBox = boxOf.get(to.id);
  if (fromBox === undefined || toBox === undefined) {
    return undefined;
  }
  for (const [i, column] of foreignKey.columns.entries()) {
    const fromRow = columnRow(fromBox, column, dropped);
    const toRow = columnRow(toBox, foreignKey.referencedColumns[i] ?? "", dropped);
    if (fromRow !== undefined && toRow !== undefined) {
      return { fromBox, toBox, fromRow, toRow };
    }
  }
  return undefined;
}

type Placed = {
  relation: Relation;
  dropped: boolean;
  from: End;
  to: End;
  sameRow: boolean;
  nest: number;
  hitWidth: number;
};

// spreadLoops は、同じ行に戻る線の組を、前の輪の外を回る輪にする。1 本目は 1 本だけのときと同じ輪のまま。
function spreadLoops(group: Placed[]): void {
  const step = loopNest / (group.length - 1);
  for (const [i, p] of group.entries()) {
    p.nest = i * step;
    p.from.y -= p.nest;
    p.to.y += p.nest;
    p.hitWidth = Math.min(hitStroke, step);
  }
}

// spreadShared は、両端が同じ場所の線が 2 本以上あるとき（消した外部キーと、同じ列の組の推定の関連、同じ列を指す自分への
// 外部キーなど）、線と記号を重ねない。同じ行に戻る線は輪を重ねて外へ広げ（spreadLoops）、ほかの線は両端を行の中で上下にずらす。
// ずらす幅は、同じ行に戻る線と同じ ±loopSpread に収める。押す当たりは、隣の線を覆わないよう、線の間より太くしない。
function spreadShared(placed: Placed[]): void {
  const groups = new Map<string, Placed[]>();
  for (const p of placed) {
    const key = [`${p.from.x},${p.from.y}`, `${p.to.x},${p.to.y}`].toSorted().join(" ");
    groups.set(key, [...(groups.get(key) ?? []), p]);
  }
  for (const group of groups.values()) {
    if (group.length === 1) {
      continue;
    }
    if (group[0]?.sameRow === true) {
      spreadLoops(group);
      continue;
    }
    const step = (loopSpread * halves) / (group.length - 1);
    for (const [i, p] of group.entries()) {
      const shift = i * step - loopSpread;
      p.from.y += shift;
      p.to.y += shift;
      p.hitWidth = Math.min(hitStroke, step);
    }
  }
}

// place は、relation の線の両端。箱が無いか、両端の箱に出ている列の対が無ければ undefined。
function place(relation: Relation, boxOf: Map<string, PlacedBox>, width: number): Placed | undefined {
  const { foreignKey } = relation;
  const dropped = foreignKey.dropped || relation.from.status === "dropped" || relation.to.status === "dropped";
  const placed = placeEnds(relation, boxOf, dropped);
  if (placed === undefined) {
    return undefined;
  }
  const { fromBox, toBox, fromRow, toRow } = placed;
  const [fromSide, toSide] = sides(fromBox, toBox, width);
  const edge = (box: PlacedBox, side: Side) => (side === "right" ? box.x + width : box.x);
  const rowsOf = (box: PlacedBox, columns: string[]) => columns.flatMap((name) => columnRow(box, name, dropped) ?? []);
  const from: End = {
    x: edge(fromBox, fromSide),
    y: rowY(fromBox, fromRow),
    side: fromSide,
    multiplicity: foreignKey.referencing,
    rows: rowsOf(fromBox, foreignKey.columns),
  };
  const to: End = {
    x: edge(toBox, toSide),
    y: rowY(toBox, toRow),
    side: toSide,
    multiplicity: foreignKey.referenced,
    rows: rowsOf(toBox, foreignKey.referencedColumns),
  };
  const sameRow = from.x === to.x && from.y === to.y;
  if (sameRow) {
    from.y -= loopSpread;
    to.y += loopSpread;
  }
  return { relation, dropped, from, to, sameRow, nest: 0, hitWidth: hitStroke };
}

// routeLines は、relations の線を、boxes の箱の場所から引く。width は箱の幅。箱の無いテーブルの線と、両端の箱に出ている
// 列の対が無い線（隠したテナントの列だけから出る線など）は描かない。見出しに刺さる線にしない。
export function routeLines(list: Relation[], boxes: PlacedBox[], width: number): Line[] {
  const boxOf = new Map(boxes.map((b) => [b.table.id, b]));
  const placed = list.flatMap((relation) => place(relation, boxOf, width) ?? []);
  spreadShared(placed);
  return placed.map(({ relation, dropped, from, to, sameRow, nest, hitWidth }) => {
    const ends = [mark(from), mark(to)];
    return {
      relation,
      dropped,
      inferred: relation.foreignKey.state === "inferred",
      selectable: !dropped && relation.foreignKey.detail !== null,
      hitWidth,
      from,
      to,
      path: curve(from, to, sameRow, nest),
      marks: ends.map((e) => e.path).join(" "),
      circles: ends.flatMap((e) => (e.circle === null ? [] : [e.circle])),
      label: lineLabel(relation, dropped),
    };
  });
}

// strongest は、同じ行につながる 2 本の線の状態を合わせる。削除でない線は削除の線より強く、確認済みは推定より強い。
function strongest(a: Omit<LinkedRow, "side">, b: Omit<LinkedRow, "side">): Omit<LinkedRow, "side"> {
  if (a.dropped !== b.dropped) {
    return a.dropped ? b : a;
  }
  return { dropped: a.dropped, inferred: a.inferred && b.inferred };
}

// linkedRows は、線の両端の列の行を、テーブルの id ごと・行ごとに返す。行の状態は、つながる線のうち確認済みの生きた線があれば
// 確認済み、無くて推定の生きた線があれば推定、削除の線だけなら削除にする（#12）。
export function linkedRows(lines: Line[]): Map<string, Map<Row, LinkedRow>> {
  const out = new Map<string, Map<Row, LinkedRow>>();
  const link = (table: DiagramTable, end: End, { dropped, inferred }: Line) => {
    const rows = out.get(table.id) ?? new Map<Row, LinkedRow>();
    out.set(table.id, rows);
    for (const row of end.rows) {
      const known = rows.get(row);
      rows.set(
        row,
        known === undefined
          ? { side: end.side, dropped, inferred }
          : { side: known.side === end.side ? end.side : "both", ...strongest(known, { dropped, inferred }) },
      );
    }
  };
  for (const line of lines) {
    link(line.relation.from, line.from, line);
    link(line.relation.to, line.to, line);
  }
  return out;
}
