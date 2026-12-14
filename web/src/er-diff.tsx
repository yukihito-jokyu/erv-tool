import type { ReactNode } from "react";
import { useId } from "react";

import type { Box, Row } from "./diff-layout";
import { hasCard } from "./change-places";
import { diffDrawing } from "./drawing";
import type { DiagramColumn, DiagramTable, TableKind, TableStatus } from "./page-data";
import type { LinkedRow } from "./relation-lines";
import { linkedRows } from "./relation-lines";
import type { BoxFocus } from "./relation-focus";
import { boxFocus, chosenLine, focusRows } from "./relation-focus";
import type { RelationSelection } from "./relation-svg";
import { RelationLines } from "./relation-svg";
import { dataNames } from "./version-summary";
import { ZoomView } from "./zoom-view";

export { Legend } from "./legend";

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
  const name = [table.label, table.comment].filter((s) => s !== "").join(" ");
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
  return ` diagram-row--link-${link.side}${link.dropped ? " diagram-row--link-dropped" : ""}${link.inferred ? " diagram-row--link-inferred" : ""}`;
}

// chosenClass は、選んだ関連の線（#29）の端の列の行の印。線が出入りする側に縁を付ける。
function chosenClass(chosen: LinkedRow | undefined): string {
  return chosen === undefined ? "" : ` diagram-row--chosen diagram-row--chosen-${chosen.side}`;
}

function RowView({
  table,
  row,
  selectFor,
  links,
  chosen,
}: {
  table: DiagramTable;
  row: Row;
  selectFor: string | null;
  links: ReadonlyMap<Row, LinkedRow> | undefined;
  chosen: ReadonlyMap<Row, LinkedRow> | undefined;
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
      const link = links?.get(row);
      return (
        <RowShell
          className={`diagram-row diagram-row--${column.change || "same"}${linkClass(link)}${chosenClass(chosen?.get(row))}`}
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

function focusClass(focus: BoxFocus | null): string {
  if (focus === null) {
    return "";
  }
  return focus.kind === "end" ? " diagram-table--relation-end" : " diagram-table--faded";
}

// TableBox は、テーブルの箱 1 つ。差分のみと全体で使う。focus は、関連を選んだときの見え方（#29）。
export function TableBox({
  box,
  selection,
  links,
  focus = null,
}: {
  box: Box;
  selection: Selection;
  links?: ReadonlyMap<Row, LinkedRow> | undefined;
  focus?: BoxFocus | null;
}) {
  const { table } = box;
  const tag = badge(table);
  const kind = kindMarks[table.kind];
  const selectable = hasCard(table);
  const selected = selectable && selection.selected === table.id;
  const selectId = useId();
  const chosen = focus?.kind === "end" ? focus.rows : undefined;
  return (
    <article
      className={`diagram-table diagram-table--${table.status}${selected ? " diagram-table--selected" : ""}${focusClass(focus)}`}
      aria-label={boxName(table)}
      style={{ left: box.x, top: box.y }}
    >
      <div className="diagram-head">
        {selectable && (
          <button
            id={selectId}
            type="button"
            className="diagram-select"
            aria-label={`${table.label} を選ぶ`}
            aria-pressed={selected}
            title={[table.label, table.comment].filter((s) => s !== "").join("\n")}
            onClick={() => {
              selection.onSelect(table.id);
            }}
          />
        )}
        <div className="diagram-title">
          <div className="diagram-name" title={table.label}>
            {marks[table.status]}
            {table.label}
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
        <RowView
          key={rowKey(row)}
          table={table}
          row={row}
          selectFor={selectable ? selectId : null}
          links={links}
          chosen={chosen}
        />
      ))}
    </article>
  );
}

// ErDiff は、ER 図「差分のみ」を描く。関連の線は箱の下に描き、線の両端の列を強調する（#22）。
// 変わったテーブルの箱を押すと選び、もう一度押すと外す（#20）。拡大・縮小とドラッグは ZoomView に任せる（#23）。
// 関わるだけのテーブルはパネルにカードが無いので選べない。tenants は、テナントの列を箱に出すか。inferred は、推定の関連を描くか
// （#28）。描かない線（推定と、隠したテナントの列の線）だけで関わるテーブルは出さず、箱を並べ直す。
// 線を押すと関連を選び、選んだ線と両端の箱と列を強調する（#29）。
export function ErDiff({
  tables,
  tenants,
  inferred = true,
  selection,
  relationSelection,
}: {
  tables: DiagramTable[];
  tenants: boolean;
  inferred?: boolean;
  selection: Selection;
  relationSelection?: RelationSelection | undefined;
}) {
  if (tables.length === 0) {
    return <p className="diagram-empty">この版で変わったテーブルはありません。</p>;
  }
  const { layout, lines } = diffDrawing(tables, inferred, tenants);
  const links = linkedRows(lines);
  const focus = focusRows(chosenLine(lines, relationSelection?.selected ?? null));
  return (
    <ZoomView width={layout.width} height={layout.height} label="ER 図">
      <RelationLines lines={lines} width={layout.width} height={layout.height} selection={relationSelection} />
      {layout.boxes.map((box) => (
        <TableBox
          key={box.table.id}
          box={box}
          selection={selection}
          links={links.get(box.table.id)}
          focus={boxFocus(focus, box.table.id)}
        />
      ))}
    </ZoomView>
  );
}
