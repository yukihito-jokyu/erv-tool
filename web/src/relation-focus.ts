// 図で関連を選んだときの、箱と行の見え方（#29。デザインの Full）。選んだ線の両端の箱と列を強調し、ほかの箱を薄くする。

import type { Row } from "./diff-layout";
import type { ForeignKey } from "./page-data";
import type { Line, LinkedRow } from "./relation-lines";
import { linkedRows } from "./relation-lines";

// BoxFocus は、関連を選んだときの箱 1 つの見え方。end は選んだ線の端の箱で、rows はその箱の線の端の列の行。faded は端でない箱。
export type BoxFocus = { kind: "end"; rows: ReadonlyMap<Row, LinkedRow> } | { kind: "faded" };

// chosenLine は、lines のうち、外部キーが selected の線を返す。選んでいないか、その線を描いていなければ undefined。
export function chosenLine(lines: Line[], selected: ForeignKey | null): Line | undefined {
  return selected === null ? undefined : lines.find((line) => line.relation.foreignKey === selected);
}

// focusRows は、選んだ線 line の両端の列の行を、テーブルの id ごとに返す。line が無ければ null。
export function focusRows(line: Line | undefined): Map<string, Map<Row, LinkedRow>> | null {
  return line === undefined ? null : linkedRows([line]);
}

// boxFocus は、focusRows の結果 rows から、テーブル id の箱の見え方を返す。関連を選んでいなければ null。
export function boxFocus(rows: Map<string, Map<Row, LinkedRow>> | null, id: string): BoxFocus | null {
  if (rows === null) {
    return null;
  }
  const ends = rows.get(id);
  return ends === undefined ? { kind: "faded" } : { kind: "end", rows: ends };
}
