// ER 図「全体」の配置（#16 の A2）。帯（グループ）ごとに、枠を置く順に 3 つずつ並べる格子にする。
// 枠の場所と高さは、Go が全部の版を通して決めた枠（DiagramGroup）だけから決め、版のテーブルには依らない。
// だから版を切り替えても箱が動かず、まだ無いテーブルと消えたテーブルの枠は空いたままになる。
// 寸法はデザイン「erv 画面デザイン」の全体から取った。

import type { Box } from "./diff-layout";
import { boxHeight, visibleRows } from "./diff-layout";
import type { DiagramGroup, DiagramSlot, DiagramTable } from "./page-data";
import type { ColumnMode } from "./view-state";

export const fullBoxWidth = 200;
export const perRow = 3;
const columnGap = 60;
const marginX = 40;
// 最初の帯の見出しの上の端。
const firstBandTop = 12;
// 帯の見出しの上の端から、箱の上の端まで。
const headToBox = 32;
// 帯の中で、箱の行の下の端から次の行の上の端まで。
const rowGap = 32;
// 帯の最後の箱の下の端から、次の帯の見出し（最後の帯では図の下の端）まで。
const bandGap = 28;

export type Band = { name: string; y: number };

export type FullLayout = { bands: Band[]; boxes: Box[]; width: number; height: number };

export const fullWidth = marginX + perRow * fullBoxWidth + (perRow - 1) * columnGap + marginX;

function slotRows(slot: DiagramSlot, columns: ColumnMode): number {
  return columns === "all" ? slot.allRows : slot.keyRows;
}

function chunks<T>(items: T[], size: number): T[][] {
  const out: T[][] = [];
  for (let i = 0; i < items.length; i += size) {
    out.push(items.slice(i, i + size));
  }
  return out;
}

// layoutFull は、ER 図「全体」の帯の見出しと箱の場所を決める。groups は全部の版で同じ枠、tables は版のテーブル
// （差分のみのテーブルと変わっていないテーブル）。枠の無いテーブルは出さない（Go は版のテーブルすべてに枠を作る）。
export function layoutFull(groups: DiagramGroup[], tables: DiagramTable[], columns: ColumnMode): FullLayout {
  const byId = new Map(tables.map((t) => [t.id, t]));
  const bands: Band[] = [];
  const boxes: Box[] = [];
  let y = firstBandTop;

  for (const group of groups) {
    bands.push({ name: group.name, y });
    let top = y + headToBox;
    for (const row of chunks(group.tables, perRow)) {
      // MUST KILL: 行の数の決まりが Go の DiagramTable.RowCount と visibleRows に二重にあり、ずれたときに備えて箱の高さで枠を広げている。決まりを 1 か所にする。
      let height = 0;
      for (const [i, slot] of row.entries()) {
        let rows = slotRows(slot, columns);
        const table = byId.get(slot.id);
        if (table !== undefined) {
          const shown = visibleRows(table, columns);
          const x = marginX + i * (fullBoxWidth + columnGap);
          boxes.push({ table, rows: shown, x, y: top, height: boxHeight(shown.length) });
          rows = Math.max(rows, shown.length);
        }
        height = Math.max(height, boxHeight(rows));
      }
      top += height + rowGap;
    }
    y = top - rowGap + bandGap;
  }

  return { bands, boxes, width: fullWidth, height: groups.length === 0 ? 0 : y };
}
