import type { DiagramTable } from "./page-data";

// label は、テーブルの名前。PostgreSQL の既定の public と、スキーマの無い DB（MySQL）では、スキーマを付けない。
export function label(table: Pick<DiagramTable, "schema" | "name">): string {
  return table.schema === "" || table.schema === "public" ? table.name : `${table.schema}.${table.name}`;
}
