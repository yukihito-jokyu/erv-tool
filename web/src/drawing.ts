// 図に描く関連の線を、ER 図の部品の外からも求める（#29）。選んだ線を描いているかを、画面が見るのに使う。

import { boxWidth, layoutDiff } from "./diff-layout";
import { fullBoxWidth, layoutFull } from "./full-layout";
import type { DiagramGroup, DiagramTable, ErPageData } from "./page-data";
import type { Line } from "./relation-lines";
import { routeLines } from "./relation-lines";
import { diffTables, fullRelations, relations, withInferred } from "./relations";
import type { ColumnMode, ViewState } from "./view-state";

// diffDrawing は、ER 図「差分のみ」の箱の配置と、描く関連の線。描かない線だけで関わるテーブルは出さない（#28）。
export function diffDrawing(tables: DiagramTable[], inferred: boolean, tenants: boolean) {
  const shown = diffTables(tables, inferred, tenants);
  const layout = layoutDiff(shown, tenants);
  return { layout, lines: routeLines(relations(shown), layout.boxes, boxWidth) };
}

// fullDrawing は、ER 図「全体」の箱の配置と、描く関連の線。推定の線を隠しても、箱は動かさない（#28）。
export function fullDrawing(
  groups: DiagramGroup[],
  tables: DiagramTable[],
  view: { columns: ColumnMode; tenants: boolean; inferred: boolean },
) {
  const layout = layoutFull(groups, tables, view.columns, view.tenants);
  return { layout, lines: routeLines(fullRelations(withInferred(tables, view.inferred)), layout.boxes, fullBoxWidth) };
}

// fullTables は、ER 図「全体」に出すテーブル。版で消したテーブルは出さず、その枠を空けておく（#16）。
export function fullTables(data: ErPageData): DiagramTable[] {
  return [...data.diagram.filter((t) => t.status !== "dropped"), ...data.unchanged];
}

// drawnLines は、view の表示で図に描く関連の線。
export function drawnLines(data: ErPageData, view: ViewState): Line[] {
  if (view.view === "diff") {
    return diffDrawing(data.diagram, view.inferred, view.tenants).lines;
  }
  return fullDrawing(data.groups, fullTables(data), view).lines;
}
