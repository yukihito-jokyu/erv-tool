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

// fullRelations は、ER 図「全体」に描く関連。描くかは Go が決めた inFull に従う（リレーション定義の画面の行を押せるかと同じ
// 規則）。
export function fullRelations(tables: DiagramTable[]): Relation[] {
  return inDiagram(tables).filter(({ foreignKey }) => foreignKey.inFull);
}

// linkedIds は、差分のみに描く線の両端のテーブルの id を返す。
function linkedIds(tables: DiagramTable[]): Set<string> {
  return new Set(relations(tables).flatMap((r) => [r.from.id, r.to.id]));
}

function isTenant(table: DiagramTable | undefined, name: string | undefined): boolean {
  return table?.columns.some((c) => c.name === name && c.tenant) === true;
}

// tenantOnly は、線 fk の列の対が、どれもテナントの列を端に持つか。from は指す側、to は指される側のテーブル。
function tenantOnly(fk: ForeignKey, from: DiagramTable, to: DiagramTable | undefined): boolean {
  return fk.columns.every((name, i) => isTenant(from, name) || isTenant(to, fk.referencedColumns[i]));
}

// tenantEnd は、関連 r の端の列（複合なら全部）にテナントの列があるか。隠したテナントの列では、その端が箱に見えない。
export function tenantEnd({ from, foreignKey, to }: Relation): boolean {
  return (
    foreignKey.columns.some((name) => isTenant(from, name)) ||
    foreignKey.referencedColumns.some((name) => isTenant(to, name))
  );
}

// diffTables は、ER 図「差分のみ」に出すテーブル。描かない線（inferred が偽なら推定の線、tenants が偽なら隠したテナントの列
// だけを結ぶ線）を除き、描かない線だけで変わったテーブルと関わっていたテーブルも出さない。線の無い関わるテーブル（Go が線の端を
// 決められなかったもの）は、そのまま出す。
export function diffTables(tables: DiagramTable[], inferred: boolean, tenants = false): DiagramTable[] {
  const byId = new Map(tables.map((t) => [t.id, t]));
  const drawn = (fk: ForeignKey, from: DiagramTable) =>
    (inferred || fk.state !== "inferred") && (tenants || !tenantOnly(fk, from, byId.get(fk.table)));
  const shown = tables.map((t) => ({ ...t, foreignKeys: t.foreignKeys.filter((fk) => drawn(fk, t)) }));
  const before = linkedIds(tables);
  const after = linkedIds(shown);
  return shown.filter((t) => t.status !== "neighbor" || !before.has(t.id) || after.has(t.id));
}
