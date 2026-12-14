import type { Change, ChangeKind, DiagramColumn, DiagramTable, ForeignKey } from "./page-data";

// テストで使う、examples/postgres の V1_0_22 の差分（erv build の出力を縮めたもの）。
// inKeys は erv build と同じく、主キー・外部キー・変わった列と、足したテーブルと消したテーブルの列で true にする。
// tenant は、examples/postgres の設定（tenantColumns: [tenant_id]）と同じく、変わっていない tenant_id で true にする。

export function column(name: string, type: string, extra: Partial<DiagramColumn> = {}): DiagramColumn {
  return {
    name,
    type,
    primaryKey: false,
    foreignKey: false,
    change: "",
    typeBefore: "",
    inKeys: false,
    tenant: false,
    ...extra,
  };
}

export function change(kind: ChangeKind, name = "", before = "", after = ""): Change {
  return { kind, name, label: name, before, after };
}

export function table(name: string, extra: Partial<DiagramTable> = {}): DiagramTable {
  return {
    id: `public.${name}`,
    schema: "public",
    name,
    label: name,
    comment: "",
    kind: "table",
    status: "changed",
    data: "",
    columns: [column("id", "bigint", { primaryKey: true, inKeys: true })],
    addedIndexes: [],
    indexChanged: false,
    foreignKeys: [],
    constraints: 1,
    triggers: [],
    changes: [],
    ...extra,
  };
}

// newForeignKey は、確認済みで必須の、詳細の無い関連の線 1 つ（id を指す）。extra で上書きする。
export function newForeignKey(extra: Partial<ForeignKey> = {}): ForeignKey {
  return {
    key: "",
    columns: [],
    columnLabels: [],
    table: "",
    referencedColumns: ["id"],
    referencedColumnLabels: ["id"],
    referencing: "many",
    referenced: "one",
    dropped: false,
    inFull: true,
    state: "confirmed",
    detail: null,
    ...extra,
  };
}

const toCustomers: ForeignKey = newForeignKey({
  columns: ["customer_id"],
  columnLabels: ["customer_id"],
  table: "public.customers",
  detail: {
    inference: "列名 customer_id から customers を指すと推定",
    grounds: ["外部キーの制約 fk_orders_customer_id", "OrderService の取引先の取得"],
    since: "1.0.20",
    requests: [],
    recordNotes: [],
  },
});

export const v1022: DiagramTable[] = [
  table("invoices", {
    comment: "請求書",
    status: "added",
    columns: [
      column("id", "bigint", { primaryKey: true, inKeys: true }),
      column("invoice_no", "text", { inKeys: true }),
      column("customer_id", "bigint", { foreignKey: true, inKeys: true }),
      column("issued_on", "date", { inKeys: true }),
      column("total_amount", "bigint", { inKeys: true }),
      column("status", "text", { inKeys: true }),
    ],
    foreignKeys: [toCustomers],
    constraints: 3,
    changes: [change("table_added")],
  }),
  table("orders", {
    comment: "注文",
    columns: [
      column("id", "bigint", { primaryKey: true, inKeys: true }),
      column("customer_id", "bigint", { foreignKey: true, inKeys: true }),
      column("status", "text"),
      column("amount", "bigint", { change: "changed", typeBefore: "integer", inKeys: true }),
      column("ordered_at", "timestamp with time zone"),
      column("created_at", "timestamp with time zone"),
      column("updated_at", "timestamp with time zone"),
      column("billing_ref", "text"),
      column("invoiced_at", "timestamp with time zone", { change: "added", inKeys: true }),
    ],
    addedIndexes: [{ name: "ix_orders_invoiced_at", keys: ["invoiced_at"] }],
    indexChanged: true,
    foreignKeys: [{ ...toCustomers, referenced: "zeroOrOne" }],
    constraints: 2,
    changes: [
      change("column_type_changed", "amount", "integer", "bigint"),
      change("column_added", "invoiced_at"),
      change("index_added", "ix_orders_invoiced_at"),
    ],
  }),
  table("legacy_bills", {
    comment: "旧請求(廃止)",
    status: "dropped",
    columns: [
      column("id", "bigint", { primaryKey: true, inKeys: true }),
      column("customer_id", "bigint", { foreignKey: true, inKeys: true }),
      column("amount", "integer", { inKeys: true }),
    ],
    foreignKeys: [{ ...toCustomers, inFull: false }],
    constraints: 2,
    changes: [change("table_dropped")],
  }),
  table("customers", {
    comment: "取引先",
    status: "neighbor",
    columns: [
      column("id", "bigint", { primaryKey: true, inKeys: true }),
      column("tenant_id", "bigint", { tenant: true }),
      column("code", "text"),
      column("name", "text"),
      column("email", "text"),
      column("created_at", "timestamp with time zone"),
      column("updated_at", "timestamp with time zone"),
      column("note", "text"),
    ],
  }),
];
