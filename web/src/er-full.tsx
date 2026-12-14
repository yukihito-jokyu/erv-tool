import type { Selection } from "./er-diff";
import { TableBox } from "./er-diff";
import { layoutFull } from "./full-layout";
import type { DiagramGroup, DiagramTable } from "./page-data";
import type { ColumnMode } from "./view-state";

// ErFull は、ER 図「全体」を描く。全部のテーブルを帯（グループ）ごとに出す。関連の線は #22 で描く。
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
  return (
    <div className="diagram-scroll">
      <div className="diagram diagram--full" style={{ width: layout.width, height: layout.height }}>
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
