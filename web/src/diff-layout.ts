// ER 図「差分のみ」の配置（#16 の A3c）。左に変わったテーブルを指すテーブル、中央に変わったテーブル、右に変わったテーブルが
// 指すテーブルを置く。左右の箱は、つながる中央の行の高さに寄せる。変わったテーブルどうしが指し合うときだけ、
// 中央の列を指す向きで分ける（指す側が左）。寸法はデザイン「erv 画面デザイン」の差分のみから取った。

import type { DiagramColumn, DiagramIndex, DiagramTable } from "./page-data";
import { relations } from "./relations";
import type { ColumnMode } from "./view-state";

export const boxWidth = 220;
export const headerHeight = 52;
export const rowHeight = 28;
const columnGap = 70;
const boxGap = 40;
const marginX = 24;
const marginY = 40;
// rowMiddle は、行の上の端から縦の真ん中まで（rowHeight の半分）。
const rowMiddle = 14;

export type Row =
  { kind: "column"; column: DiagramColumn } | { kind: "more"; count: number } | { kind: "index"; index: DiagramIndex };

export type Box = { table: DiagramTable; rows: Row[]; x: number; y: number; height: number };

export type DiffLayout = { boxes: Box[]; width: number; height: number };

// visibleRows は、箱に出す行を返す。columns が "all" ならすべての列を、"keys" なら Go が決めた inKeys の列だけを出し、
// 残りを「ほか N 列」にまとめる。足した索引は列の後に置く。行の数は Go の domain.DiagramTable.RowCount と同じ形で数える
// （ER 図「全体」の枠の高さに使う）。差分のみでは、関連の線が入る列 linked も出す。
export function visibleRows(
  table: DiagramTable,
  columns: ColumnMode = "keys",
  linked: ReadonlySet<string> = new Set(),
): Row[] {
  const shown = table.columns.filter((c) => columns === "all" || c.inKeys || linked.has(c.name));
  const rows: Row[] = shown.map((column) => ({ kind: "column", column }));
  const hidden = table.columns.length - shown.length;
  if (hidden > 0) {
    rows.push({ kind: "more", count: hidden });
  }
  for (const index of table.addedIndexes) {
    rows.push({ kind: "index", index });
  }
  return rows;
}

// boxHeight は、見出しの下に rows 行ある箱の高さを返す。
export function boxHeight(rows: number): number {
  return headerHeight + rows * rowHeight;
}

// rowCenter は、box の列 name の行の、縦の真ん中を返す。行に出ていなければ undefined。
function rowCenter(box: Box, name: string): number | undefined {
  const i = box.rows.findIndex((r) => r.kind === "column" && r.column.name === name);
  return i < 0 ? undefined : box.y + headerHeight + i * rowHeight + rowMiddle;
}

// depths は、変わったテーブルどうしの外部キーをたどり、指す側ほど大きい深さを返す。自分を指す外部キーと輪は数えない。
// 輪を閉じる外部キーは、たどり中のテーブルに -1 を返して +1 を打ち消す。深さ d のテーブルには深さ d-1 の指す先が必ずあり、空の列ができない。
function depths(center: DiagramTable[]): Map<string, number> {
  const byId = new Map(center.map((t) => [t.id, t]));
  const out = new Map<string, number>();
  const visiting = new Set<string>();

  const depth = (t: DiagramTable): number => {
    const known = out.get(t.id);
    if (known !== undefined) {
      return known;
    }
    if (visiting.has(t.id)) {
      return -1;
    }
    visiting.add(t.id);
    let d = 0;
    for (const fk of t.foreignKeys) {
      const target = byId.get(fk.table);
      if (target !== undefined && target.id !== t.id) {
        d = Math.max(d, depth(target) + 1);
      }
    }
    visiting.delete(t.id);
    out.set(t.id, d);
    return d;
  };

  for (const t of center) {
    depth(t);
  }
  return out;
}

type RowsOf = (table: DiagramTable) => Row[];

function stack(tables: DiagramTable[], x: number, rowsOf: RowsOf): Box[] {
  let y = marginY;
  return tables.map((table) => {
    const rows = rowsOf(table);
    const box = { table, rows, x, y, height: boxHeight(rows.length) };
    y += box.height + boxGap;
    return box;
  });
}

function mean(values: number[]): number {
  return values.reduce((sum, v) => sum + v, 0) / values.length;
}

type Anchor = { own: string; target: Box; targetColumn: string };

// align は、tables の箱を、anchors が指す中央の行の高さに寄せて x に置く。重なる箱は下へずらす。
function align(tables: DiagramTable[], x: number, rowsOf: RowsOf, anchors: (t: DiagramTable) => Anchor[]): Box[] {
  const wanted = tables.map((table) => {
    const rows = rowsOf(table);
    const box: Box = { table, rows, x, y: 0, height: boxHeight(rows.length) };
    const offsets: number[] = [];
    const targets: number[] = [];
    for (const a of anchors(table)) {
      const own = rowCenter(box, a.own);
      const target = rowCenter(a.target, a.targetColumn);
      if (own !== undefined && target !== undefined) {
        offsets.push(own);
        targets.push(target);
      }
    }
    return { box, y: targets.length === 0 ? marginY : Math.round(mean(targets) - mean(offsets)) };
  });
  wanted.sort((a, b) => a.y - b.y);

  const placed: Box[] = [];
  let next = marginY;
  for (const { box, y } of wanted) {
    const top = Math.max(y, next);
    placed.push({ ...box, y: top });
    next = top + box.height + boxGap;
  }
  return placed;
}

function pairs(columns: string[], referenced: string[]): Array<[string, string]> {
  return columns.flatMap((c, i) => {
    const r = referenced[i];
    return r === undefined ? [] : [[c, r] as [string, string]];
  });
}

// anchorsFrom は、中央の箱 target の外部キーのうち id のテーブルを指すものを、指される側から見た組にする。
function anchorsFrom(target: Box, id: string): Anchor[] {
  return target.table.foreignKeys
    .filter((fk) => fk.table === id)
    .flatMap((fk) =>
      pairs(fk.columns, fk.referencedColumns).map(([targetColumn, own]) => ({ own, target, targetColumn })),
    );
}

// layoutDiff は、ER 図「差分のみ」の箱の場所を決める。tables は Go が渡した順（変わったテーブル、関わるテーブル）。
export function layoutDiff(tables: DiagramTable[]): DiffLayout {
  if (tables.length === 0) {
    return { boxes: [], width: 0, height: 0 };
  }

  const linked = new Map<string, Set<string>>();
  for (const { foreignKey, to } of relations(tables)) {
    linked.set(to.id, new Set([...(linked.get(to.id) ?? []), ...foreignKey.referencedColumns]));
  }
  const rowsOf: RowsOf = (t) => visibleRows(t, "keys", linked.get(t.id));

  const center = tables.filter((t) => t.status !== "neighbor");
  const centerIds = new Set(center.map((t) => t.id));
  const neighbors = tables.filter((t) => t.status === "neighbor");
  const left = neighbors.filter((t) => t.foreignKeys.some((fk) => centerIds.has(fk.table)));
  const right = neighbors.filter((t) => !left.includes(t));

  const depthOf = depths(center);
  const maxDepth = Math.max(0, ...depthOf.values());
  const leftColumns = left.length > 0 ? 1 : 0;
  const columnX = (i: number) => marginX + i * (boxWidth + columnGap);

  const centerBoxes: Box[] = [];
  for (let d = maxDepth; d >= 0; d--) {
    const x = columnX(leftColumns + maxDepth - d);
    centerBoxes.push(
      ...stack(
        center.filter((t) => depthOf.get(t.id) === d),
        x,
        rowsOf,
      ),
    );
  }
  const boxOf = new Map(centerBoxes.map((b) => [b.table.id, b]));

  const leftBoxes = align(left, columnX(0), rowsOf, (t) =>
    t.foreignKeys.flatMap((fk) => {
      const target = boxOf.get(fk.table);
      if (target === undefined) {
        return [];
      }
      return pairs(fk.columns, fk.referencedColumns).map(([own, targetColumn]) => ({ own, target, targetColumn }));
    }),
  );

  const rightX = columnX(leftColumns + maxDepth + 1);
  const rightBoxes = align(right, rightX, rowsOf, (t) => centerBoxes.flatMap((target) => anchorsFrom(target, t.id)));

  const boxes = [...leftBoxes, ...centerBoxes, ...rightBoxes];
  const columns = leftColumns + maxDepth + 1 + (right.length > 0 ? 1 : 0);
  return {
    boxes,
    width: marginX + columns * boxWidth + (columns - 1) * columnGap + marginX,
    height: Math.max(...boxes.map((b) => b.y + b.height)) + marginY,
  };
}
