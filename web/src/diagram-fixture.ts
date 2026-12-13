import type { DiagramColumn, DiagramTable } from "./page-data";

// テストで使う、examples/postgres の V1_0_22 の差分（erv build の出力を縮めたもの）。

export function column(name: string, type: string, extra: Partial<DiagramColumn> = {}): DiagramColumn {
  return { name, type, primaryKey: false, foreignKey: false, change: "", typeBefore: "", ...extra };
}

export function table(name: string, extra: Partial<DiagramTable> = {}): DiagramTable {
  return {
    id: `public.${name}`,
    schema: "public",
    name,
    comment: "",
    status: "changed",
    data: "",
    columns: [column("id", "bigint", { primaryKey: true })],
    addedIndexes: [],
    indexChanged: false,
    foreignKeys: [],
    ...extra,
  };
}

const toCustomers = { columns: ["customer_id"], table: "public.customers", referencedColumns: ["id"] };

export const v1022: DiagramTable[] = [
  table("invoices", {
    comment: "請求書",
    status: "added",
    columns: [
      column("id", "bigint", { primaryKey: true }),
      column("invoice_no", "text"),
      column("customer_id", "bigint", { foreignKey: true }),
      column("issued_on", "date"),
      column("total_amount", "bigint"),
      column("status", "text"),
    ],
    foreignKeys: [toCustomers],
  }),
  table("orders", {
    comment: "注文",
    columns: [
      column("id", "bigint", { primaryKey: true }),
      column("customer_id", "bigint", { foreignKey: true }),
      column("status", "text"),
      column("amount", "bigint", { change: "changed", typeBefore: "integer" }),
      column("ordered_at", "timestamp with time zone"),
      column("created_at", "timestamp with time zone"),
      column("updated_at", "timestamp with time zone"),
      column("billing_ref", "text"),
      column("invoiced_at", "timestamp with time zone", { change: "added" }),
    ],
    addedIndexes: [{ name: "ix_orders_invoiced_at", keys: ["invoiced_at"] }],
    indexChanged: true,
    foreignKeys: [toCustomers],
  }),
  table("legacy_bills", {
    comment: "旧請求(廃止)",
    status: "dropped",
    columns: [
      column("id", "bigint", { primaryKey: true }),
      column("customer_id", "bigint", { foreignKey: true }),
      column("amount", "integer"),
    ],
    foreignKeys: [toCustomers],
  }),
  table("customers", {
    comment: "取引先",
    status: "neighbor",
    columns: [
      column("id", "bigint", { primaryKey: true }),
      column("tenant_id", "bigint"),
      column("code", "text"),
      column("name", "text"),
      column("email", "text"),
      column("created_at", "timestamp with time zone"),
      column("updated_at", "timestamp with time zone"),
      column("note", "text"),
    ],
  }),
];
