import type { Selection } from "./er-diff";
import { TableBox } from "./er-diff";
import { fullBoxWidth, layoutFull } from "./full-layout";
import type { DiagramGroup, DiagramTable } from "./page-data";
import { routeLines } from "./relation-lines";
import { RelationLines } from "./relation-svg";
import { fullRelations } from "./relations";
import type { ColumnMode } from "./view-state";

// ErFull は、ER 図「全体」を描く。全部のテーブルを帯（グループ）ごとに出し、版の外部キーをすべて線で箱の下に描く（#22）。
// 線の両端の列の強調は、関連を選んだときだけにする（デザインの Full。#29）。
// 変わったテーブルの箱は、差分のみと同じく押すと選ぶ。
export function ErFull({
  groups,
  tables,
  columns,
  tenants,
  selection,
}: {
  groups: DiagramGroup[];
  tables: DiagramTable[];
  columns: ColumnMode;
  tenants: boolean;
  selection: Selection;
}) {
  if (tables.length === 0) {
    return <p className="diagram-empty">この版にテーブルはありません。</p>;
  }
  const layout = layoutFull(groups, tables, columns, tenants);
  const lines = routeLines(fullRelations(tables), layout.boxes, fullBoxWidth);
  return (
    <div className="diagram-scroll">
      <div className="diagram diagram--full" style={{ width: layout.width, height: layout.height }}>
        <RelationLines lines={lines} width={layout.width} height={layout.height} />
        {layout.bands.map((band) => (
          <h2 key={band.name} className="diagram-band" style={{ top: band.y }} title={band.name}>
            {band.name}
          </h2>
        ))}
        {layout.boxes.map((box) => (
          <TableBox key={box.table.id} box={box} selection={selection} />
        ))}
      </div>
    </div>
  );
}
