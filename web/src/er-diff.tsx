import type { Box, Row } from "./diff-layout";
import { layoutDiff } from "./diff-layout";
import type { DiagramColumn, DiagramTable, TableStatus } from "./page-data";

const marks: Record<TableStatus, string> = { added: "+ ", changed: "~ ", data: "", dropped: "− ", neighbor: "" };
const statusNames: Record<TableStatus, string> = {
  added: "追加",
  changed: "変更",
  data: "",
  dropped: "削除",
  neighbor: "",
};
const dataNames = { "": "", insert: "データ投入", update: "データ更新", unknown: "データの変更" } as const;
const changeMarks = { "": "", added: "+", changed: "~", dropped: "−" } as const;

// label は、テーブルの名前。PostgreSQL の既定の public と、スキーマの無い DB（MySQL）では、スキーマを付けない。
function label(table: DiagramTable): string {
  return table.schema === "" || table.schema === "public" ? table.name : `${table.schema}.${table.name}`;
}

function badge(table: DiagramTable): string {
  switch (table.status) {
    case "dropped": {
      return "削除";
    }
    case "data": {
      return dataNames[table.data];
    }
    case "changed": {
      return table.indexChanged ? "索引" : "";
    }
    case "added":
    case "neighbor": {
      return "";
    }
  }
}

function boxName(table: DiagramTable): string {
  const state = table.status === "data" ? dataNames[table.data] : statusNames[table.status];
  const name = [label(table), table.comment].filter((s) => s !== "").join(" ");
  return state === "" ? name : `${name}（${state}）`;
}

// columnMark は、列の行の左の印。主キーと外部キーは PK・FK、ほかは足したテーブル・消したテーブルと列の変わり方の記号。
function columnMark(table: DiagramTable, column: DiagramColumn): string {
  if (column.primaryKey) {
    return "PK";
  }
  if (column.foreignKey) {
    return "FK";
  }
  if (table.status === "added" || table.status === "dropped") {
    return marks[table.status].trim();
  }
  return changeMarks[column.change];
}

// rowKey は、箱の中で行を見分ける。同じ版で消して足し直した列は同じ名前で 2 行になるので、変わり方も含める。
function rowKey(row: Row): string {
  switch (row.kind) {
    case "column": {
      return `column:${row.column.change}:${row.column.name}`;
    }
    case "index": {
      return `index:${row.index.name}`;
    }
    case "more": {
      return "more";
    }
  }
}

function RowView({ table, row }: { table: DiagramTable; row: Row }) {
  switch (row.kind) {
    case "more": {
      return <div className="diagram-row diagram-row--more">ほか {row.count} 列</div>;
    }
    case "index": {
      return (
        <div className="diagram-row diagram-row--index">
          <span className="diagram-mark diagram-mark--key">IX+</span>
          <span className="diagram-col-name">({row.index.keys.join(", ")})</span>
        </div>
      );
    }
    case "column": {
      const { column } = row;
      const mark = columnMark(table, column);
      return (
        <div className={`diagram-row diagram-row--${column.change || "same"}`}>
          <span className={mark.length > 1 ? "diagram-mark diagram-mark--key" : "diagram-mark"}>{mark}</span>
          <span className="diagram-col-name" title={column.name}>
            {column.name}
          </span>
          {column.typeBefore === "" ? (
            <span className="diagram-col-type" title={column.type}>
              {column.type}
            </span>
          ) : (
            <span
              className="diagram-col-type diagram-col-type--changed"
              title={`${column.typeBefore} → ${column.type}`}
            >
              <span className="diagram-type-before">{column.typeBefore}</span>
              <span className="diagram-type-after"> → {column.type}</span>
            </span>
          )}
        </div>
      );
    }
  }
}

function TableBox({ box }: { box: Box }) {
  const { table } = box;
  const tag = badge(table);
  return (
    <article
      className={`diagram-table diagram-table--${table.status}`}
      aria-label={boxName(table)}
      style={{ left: box.x, top: box.y }}
    >
      <div className="diagram-head">
        <div className="diagram-title">
          <div className="diagram-name" title={label(table)}>
            {marks[table.status]}
            {label(table)}
          </div>
          {table.comment !== "" && (
            <div className="diagram-comment" title={table.comment}>
              {table.comment}
            </div>
          )}
        </div>
        {tag !== "" && <span className="diagram-badge">{tag}</span>}
      </div>
      {box.rows.map((row) => (
        <RowView key={rowKey(row)} table={table} row={row} />
      ))}
    </article>
  );
}

export function Legend() {
  return (
    <ul className="legend" aria-label="凡例">
      <li>
        <span className="legend-swatch legend-swatch--added" />+ 追加
      </li>
      <li>
        <span className="legend-swatch legend-swatch--changed" />~ 変更
      </li>
      <li>
        <span className="legend-swatch legend-swatch--data" />
        データ投入
      </li>
      <li>
        <span className="legend-swatch legend-swatch--dropped" />− 削除
      </li>
    </ul>
  );
}

// ErDiff は、ER 図「差分のみ」を描く。関連の線は #22 で描く。
export function ErDiff({ tables }: { tables: DiagramTable[] }) {
  if (tables.length === 0) {
    return <p className="diagram-empty">この版で変わったテーブルはありません。</p>;
  }
  const layout = layoutDiff(tables);
  return (
    <div className="diagram-scroll">
      <div className="diagram" style={{ width: layout.width, height: layout.height }}>
        {layout.boxes.map((box) => (
          <TableBox key={box.table.id} box={box} />
        ))}
      </div>
    </div>
  );
}
