import type { ReactNode } from "react";
import { useId } from "react";

import type { Box, Row } from "./diff-layout";
import { hasCard } from "./change-places";
import { boxWidth, layoutDiff } from "./diff-layout";
import type { DiagramColumn, DiagramTable, TableKind, TableStatus } from "./page-data";
import type { Line, LinkedRow } from "./relation-lines";
import { linkedRows, routeLines } from "./relation-lines";
import { relations } from "./relations";
import { label } from "./table-label";
import { dataNames } from "./version-summary";

const marks: Record<TableStatus, string> = {
  added: "+ ",
  changed: "~ ",
  data: "",
  dropped: "− ",
  neighbor: "",
  unchanged: "",
};
const statusNames: Record<TableStatus, string> = {
  added: "追加",
  changed: "変更",
  data: "",
  dropped: "削除",
  neighbor: "",
  unchanged: "",
};
// kindMarks は、ビューの箱の見出しの印。ふつうのテーブルには付けない。
const kindMarks: Record<TableKind, { text: string; title: string } | null> = {
  table: null,
  view: { text: "VIEW", title: "ビュー" },
  materialized_view: { text: "MVIEW", title: "マテリアライズドビュー" },
};
const changeMarks = { "": "", added: "+", changed: "~", dropped: "−" } as const;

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
    case "neighbor":
    case "unchanged": {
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

// RowShell は、行の入れ物。選べる箱では、行を押しても見出しの選ぶボタン selectFor を押したことにする。
function RowShell({
  className,
  selectFor,
  children,
}: {
  className: string;
  selectFor: string | null;
  children: ReactNode;
}) {
  return selectFor === null ? (
    <div className={className}>{children}</div>
  ) : (
    <label className={className} htmlFor={selectFor}>
      {children}
    </label>
  );
}

function linkClass(link: LinkedRow | undefined): string {
  if (link === undefined) {
    return "";
  }
  return ` diagram-row--link-${link.side}${link.dropped ? " diagram-row--link-dropped" : ""}`;
}

function RowView({
  table,
  row,
  selectFor,
  links,
}: {
  table: DiagramTable;
  row: Row;
  selectFor: string | null;
  links: ReadonlyMap<string, LinkedRow> | undefined;
}) {
  switch (row.kind) {
    case "more": {
      return (
        <RowShell className="diagram-row diagram-row--more" selectFor={selectFor}>
          ほか {row.count} 列
        </RowShell>
      );
    }
    case "index": {
      return (
        <RowShell className="diagram-row diagram-row--index" selectFor={selectFor}>
          <span className="diagram-mark diagram-mark--key">IX+</span>
          <span className="diagram-col-name">({row.index.keys.join(", ")})</span>
        </RowShell>
      );
    }
    case "column": {
      const { column } = row;
      const mark = columnMark(table, column);
      const link = column.change === "dropped" ? undefined : links?.get(column.name);
      return (
        <RowShell
          className={`diagram-row diagram-row--${column.change || "same"}${linkClass(link)}`}
          selectFor={selectFor}
        >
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
        </RowShell>
      );
    }
  }
}

// Selection は、図とパネルで選んだテーブル。selected はテーブルの id で、選んでいなければ null。onSelect は id を選ぶか、
// 選んでいるものなら外す。
export type Selection = { selected: string | null; onSelect: (id: string) => void };

// TableBox は、テーブルの箱 1 つ。差分のみと全体で使う。
export function TableBox({
  box,
  selection,
  links,
}: {
  box: Box;
  selection: Selection;
  links?: ReadonlyMap<string, LinkedRow> | undefined;
}) {
  const { table } = box;
  const tag = badge(table);
  const kind = kindMarks[table.kind];
  const selectable = hasCard(table);
  const selected = selectable && selection.selected === table.id;
  const selectId = useId();
  return (
    <article
      className={`diagram-table diagram-table--${table.status}${selected ? " diagram-table--selected" : ""}`}
      aria-label={boxName(table)}
      style={{ left: box.x, top: box.y }}
    >
      <div className="diagram-head">
        {selectable && (
          <button
            id={selectId}
            type="button"
            className="diagram-select"
            aria-label={`${label(table)} を選ぶ`}
            aria-pressed={selected}
            title={[label(table), table.comment].filter((s) => s !== "").join("\n")}
            onClick={() => {
              selection.onSelect(table.id);
            }}
          />
        )}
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
        {kind !== null && (
          <span className="diagram-badge diagram-badge--kind" title={kind.title}>
            {kind.text}
          </span>
        )}
        {tag !== "" && <span className="diagram-badge">{tag}</span>}
      </div>
      {box.rows.map((row) => (
        <RowView key={rowKey(row)} table={table} row={row} selectFor={selectable ? selectId : null} links={links} />
      ))}
    </article>
  );
}

const multiplicityGlyphs = [
  { name: "0 以上(多)", d: "M0 7H28M18 7L28 1M18 7L28 13", circle: false },
  { name: "0 か 1(任意)", d: "M0 7H28M23 1V13", circle: true },
  { name: "必ず 1(必須)", d: "M0 7H28M18 1V13M23 1V13", circle: false },
];

export function Legend() {
  return (
    <div className="legends">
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
      <ul className="legend" aria-label="多重度">
        {multiplicityGlyphs.map((g) => (
          <li key={g.name}>
            <svg className="legend-line" width="28" height="14" aria-hidden="true">
              <path d={g.d} />
              {g.circle && <circle cx="14" cy="7" r="3.5" />}
            </svg>
            {g.name}
          </li>
        ))}
      </ul>
    </div>
  );
}

// RelationLines は、関連の線を描く。箱より先に置き、箱の下に描く（#16）。線ごとに svg を分け、読み上げの名前を付ける。
function RelationLines({ lines, width, height }: { lines: Line[]; width: number; height: number }) {
  return lines.map((line, i) => (
    <svg
      key={`${String(i)}:${line.relation.from.id}:${line.relation.foreignKey.columns.join(",")}`}
      role="img"
      aria-label={line.label}
      className={line.dropped ? "diagram-line diagram-line--dropped" : "diagram-line"}
      width={width}
      height={height}
    >
      <path d={line.path} />
      <path d={line.marks} />
      {line.circles.map((c) => (
        <circle key={`${String(c.x)},${String(c.y)}`} cx={c.x} cy={c.y} r="4" />
      ))}
    </svg>
  ));
}

// ErDiff は、ER 図「差分のみ」を描く。関連の線は箱の下に描き、線の両端の列を強調する（#22）。
// 変わったテーブルの箱を押すと選び、もう一度押すと外す（#20）。
// 関わるだけのテーブルはパネルにカードが無いので選べない。
export function ErDiff({ tables, selection }: { tables: DiagramTable[]; selection: Selection }) {
  if (tables.length === 0) {
    return <p className="diagram-empty">この版で変わったテーブルはありません。</p>;
  }
  const layout = layoutDiff(tables);
  const lines = routeLines(relations(tables), layout.boxes, boxWidth);
  const links = linkedRows(lines);
  return (
    <div className="diagram-scroll">
      <div className="diagram" style={{ width: layout.width, height: layout.height }}>
        <RelationLines lines={lines} width={layout.width} height={layout.height} />
        {layout.boxes.map((box) => (
          <TableBox key={box.table.id} box={box} selection={selection} links={links.get(box.table.id)} />
        ))}
      </div>
    </div>
  );
}
