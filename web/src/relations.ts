// 図に描く関連（#22）。差分のみの配置（diff-layout.ts）と線（relation-lines.ts）が同じものを使う。

import type { DiagramTable, ForeignKey } from "./page-data";

// Relation は、図に描く外部キー 1 つ。from が指す側、to が指される側のテーブル。
export type Relation = { from: DiagramTable; foreignKey: ForeignKey; to: DiagramTable };

// relations は、tables の外部キーのうち、指す先が図にあり、どちらかの端が変わったテーブル（関わるだけでない）のものを返す。
export function relations(tables: DiagramTable[]): Relation[] {
  const byId = new Map(tables.map((t) => [t.id, t]));
  return tables.flatMap((from) =>
    from.foreignKeys.flatMap((foreignKey) => {
      const to = byId.get(foreignKey.table);
      if (to === undefined || (from.status === "neighbor" && to.status === "neighbor")) {
        return [];
      }
      return [{ from, foreignKey, to }];
    }),
  );
}
