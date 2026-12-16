import type { Selection } from "./er-diff";
import { TableBox } from "./er-diff";
import { fullDrawing } from "./drawing";
import type { DiagramGroup, DiagramTable } from "./page-data";
import { boxFocus, chosenLine, focusRows } from "./relation-focus";
import type { RelationSelection } from "./relation-svg";
import { RelationLines } from "./relation-svg";
import type { ColumnMode } from "./view-state";
import type { Zoom } from "./zoom";
import { ZoomView } from "./zoom-view";

// ErFull は、ER 図「全体」を描く。全部のテーブルを帯（グループ）ごとに出し、版の関連をすべて線で箱の下に描く（#22）。
// inferred が偽なら推定の関連を描かない（#28）。箱の場所と高さは変えない。
// 線の両端の列の強調は、関連を選んだときの、選んだ線の両端だけにする（デザインの Full。#29）。
// 変わったテーブルの箱は、差分のみと同じく押すと選ぶ。拡大・縮小とドラッグは ZoomView に任せ、倍率とスクロールの位置は
// zoom で受け取り、onZoom で返す（#23。版を移っても持ち越す）。
export function ErFull({
  groups,
  tables,
  columns,
  tenants,
  inferred = true,
  selection,
  relationSelection,
  zoom,
  onZoom,
}: {
  groups: DiagramGroup[];
  tables: DiagramTable[];
  columns: ColumnMode;
  tenants: boolean;
  inferred?: boolean;
  selection: Selection;
  relationSelection?: RelationSelection | undefined;
  zoom: Zoom;
  onZoom: (zoom: Zoom) => void;
}) {
  if (tables.length === 0) {
    return <p className="diagram-empty">この版にテーブルはありません。</p>;
  }
  const { layout, lines } = fullDrawing(groups, tables, { columns, tenants, inferred });
  const focus = focusRows(chosenLine(lines, relationSelection?.selected ?? null));
  return (
    <ZoomView
      width={layout.width}
      height={layout.height}
      label="ER 図"
      start={zoom}
      onChange={onZoom}
      diagramClassName="diagram--full"
    >
      <RelationLines lines={lines} width={layout.width} height={layout.height} selection={relationSelection} />
      {layout.bands.map((band) => (
        <h2 key={band.name} className="diagram-band" style={{ top: band.y }} title={band.name}>
          {band.name}
        </h2>
      ))}
      {layout.boxes.map((box) => (
        <TableBox key={box.table.id} box={box} selection={selection} focus={boxFocus(focus, box.table.id)} />
      ))}
    </ZoomView>
  );
}
