import type { Selection } from "./er-diff";
import { TableBox } from "./er-diff";
import { fullBoxWidth, layoutFull } from "./full-layout";
import type { DiagramGroup, DiagramTable } from "./page-data";
import { routeLines } from "./relation-lines";
import { RelationLines } from "./relation-svg";
import { fullRelations, withInferred } from "./relations";
import type { ColumnMode } from "./view-state";
import type { Zoom } from "./zoom";
import { ZoomView } from "./zoom-view";

// ErFull は、ER 図「全体」を描く。全部のテーブルを帯（グループ）ごとに出し、版の関連をすべて線で箱の下に描く（#22）。
// inferred が偽なら推定の関連を描かない（#28）。箱の場所と高さは変えない。
// 線の両端の列の強調は、関連を選んだときだけにする（デザインの Full。#29）。
// 変わったテーブルの箱は、差分のみと同じく押すと選ぶ。拡大・縮小とドラッグは ZoomView に任せ、倍率とスクロールの位置は
// zoom で受け取り、onZoom で返す（#23。版を移っても持ち越す）。
export function ErFull({
  groups,
  tables,
  columns,
  tenants,
  inferred = true,
  selection,
  zoom,
  onZoom,
}: {
  groups: DiagramGroup[];
  tables: DiagramTable[];
  columns: ColumnMode;
  tenants: boolean;
  inferred?: boolean;
  selection: Selection;
  zoom: Zoom;
  onZoom: (zoom: Zoom) => void;
}) {
  if (tables.length === 0) {
    return <p className="diagram-empty">この版にテーブルはありません。</p>;
  }
  const layout = layoutFull(groups, tables, columns, tenants);
  const lines = routeLines(fullRelations(withInferred(tables, inferred)), layout.boxes, fullBoxWidth);
  return (
    <ZoomView
      width={layout.width}
      height={layout.height}
      label="ER 図"
      start={zoom}
      onChange={onZoom}
      diagramClassName="diagram--full"
    >
      <RelationLines lines={lines} width={layout.width} height={layout.height} />
      {layout.bands.map((band) => (
        <h2 key={band.name} className="diagram-band" style={{ top: band.y }} title={band.name}>
          {band.name}
        </h2>
      ))}
      {layout.boxes.map((box) => (
        <TableBox key={box.table.id} box={box} selection={selection} />
      ))}
    </ZoomView>
  );
}
