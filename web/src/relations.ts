// 図に描く関連（#22）。線（relation-lines.ts）に渡す。推定の関連は、ヘッダの「推定の関連」で隠せる（#28）。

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

// withInferred は、inferred が偽なら、tables の関連の線から推定の線を除いたテーブルを返す。真なら tables のまま。
export function withInferred(tables: DiagramTable[], inferred: boolean): DiagramTable[] {
  if (inferred) {
    return tables;
  }
  return tables.map((t) => ({ ...t, foreignKeys: t.foreignKeys.filter((fk) => fk.state !== "inferred") }));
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

// linkedIds は、差分のみに描く線の両端のテーブルの id を返す。
function linkedIds(tables: DiagramTable[]): Set<string> {
  return new Set(relations(tables).flatMap((r) => [r.from.id, r.to.id]));
}

// diffTables は、ER 図「差分のみ」に出すテーブル。inferred が偽なら推定の線を除き、推定の線だけで変わったテーブルと
// 関わっていたテーブルも出さない。線の無い関わるテーブル（Go が線の端を決められなかったもの）は、そのまま出す。
export function diffTables(tables: DiagramTable[], inferred: boolean): DiagramTable[] {
  const shown = withInferred(tables, inferred);
  if (shown === tables) {
    return tables;
  }
  const before = linkedIds(tables);
  const after = linkedIds(shown);
  return shown.filter((t) => t.status !== "neighbor" || !before.has(t.id) || after.has(t.id));
}
