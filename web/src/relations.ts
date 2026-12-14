// 図に描く関連（#22）。線（relation-lines.ts）に渡す。

import type { DiagramTable, ForeignKey } from "./page-data";

// Relation は、図に描く外部キー 1 つ。from が指す側、to が指される側のテーブル。
export type Relation = { from: DiagramTable; foreignKey: ForeignKey; to: DiagramTable };

// inDiagram は、tables の外部キーのうち、指す先が図にあるものを返す。
function inDiagram(tables: DiagramTable[]): Relation[] {
  const byId = new Map(tables.map((t) => [t.id, t]));
  return tables.flatMap((from) =>
    from.foreignKeys.flatMap((foreignKey) => {
      const to = byId.get(foreignKey.table);
      return to === undefined ? [] : [{ from, foreignKey, to }];
    }),
  );
}

// relations は、ER 図「差分のみ」に描く関連。指す先が図にあり、どちらかの端が変わったテーブル（関わるだけでない）のもの。
export function relations(tables: DiagramTable[]): Relation[] {
  return inDiagram(tables).filter(({ from, to }) => from.status !== "neighbor" || to.status !== "neighbor");
}

// fullRelations は、ER 図「全体」に描く関連。版の外部キーのうち、指す先が図にあるものすべて。全体は版の姿を出すので、
// 版で消えた外部キーは描かない。
export function fullRelations(tables: DiagramTable[]): Relation[] {
  return inDiagram(tables).filter(({ foreignKey }) => !foreignKey.dropped);
}
