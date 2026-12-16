// Go（internal/adapter/sitefs）が HTML の <script id="erv-data"> に埋める、1 つの画面のデータ。

import type { ChangeKind } from "./change-kind";
import { changeKinds } from "./change-kind";
import type { HistoryVersion } from "./history-data";
import type { RelationDetail } from "./relation-detail";
import { parseDetail } from "./relation-detail";
import { parseHistory } from "./history-data";
import type { RelationCounts, RelationRow } from "./relations-data";
import { parseRelationCounts, parseRelations } from "./relations-data";
import {
  boolField,
  count,
  isRecord,
  oneOf,
  optionalString,
  PageDataError,
  records,
  stringField,
  texts,
} from "./read-json";
import type { SqlFlow } from "./sql-flow-data";
import { parseSqlFlows } from "./sql-flow-data";

export type { ChangeKind } from "./change-kind";
export type { HistoryChange, HistoryData, HistoryDataKind, HistoryVersion } from "./history-data";
export type { RelationComparison, RelationCounts, RelationRow, RelationRowState } from "./relations-data";
export { PageDataError } from "./read-json";

export type ScreenId = "er" | "relations" | "history" | "sqlFlow";

// Links は画面ごとの書き出したファイル。ファイルの名前は Go が決める。
export type Links = Record<ScreenId, string>;

// TableStatus は、ER 図に出すテーブルが版でどう変わったか。neighbor は、変わっていないが、
// 変わったテーブルと外部キーで関わるテーブル。unchanged は、ER 図「全体」だけに出す、変わっていないテーブル。
export type TableStatus = "added" | "changed" | "data" | "dropped" | "neighbor" | "unchanged";

// TableKind は、テーブルの種類。ビューも列を持つ箱として出す。
export type TableKind = "table" | "view" | "materialized_view";

// ColumnChange は、列が版でどう変わったか。空は変わっていない列（足したテーブルと消したテーブルの列も空）。
export type ColumnChange = "" | "added" | "changed" | "dropped";

// DataSummary は、行だけを変えたテーブルの行の変わり方。ほかの状態では空。
export type DataSummary = "" | "insert" | "update" | "unknown";

export type DiagramColumn = {
  name: string;
  type: string;
  primaryKey: boolean;
  foreignKey: boolean;
  change: ColumnChange;
  // typeBefore は、型を変えた列の前の型。変えていなければ空。
  typeBefore: string;
  // inKeys は、列の表示が「主キーと変更」のときも箱に出す列か。決まりは Go の domain.DiagramTable.InKeys にある。
  inKeys: boolean;
  // tenant は、ヘッダの「テナントの列」を隠したとき、箱から外す列か。決まりは Go の domain.TenantColumns.Hides にある。
  tenant: boolean;
};

export type DiagramIndex = { name: string; keys: string[] };

// Multiplicity は、関連の一方の端の多重度。many は 0 以上、zeroOrOne は 0 か 1、one は必ず 1。
export type Multiplicity = "many" | "zeroOrOne" | "one";

// RelationState は、関連の線の状態。confirmed は確認済み（外部キーと、関連の記録で確認済みとした関連）、inferred は列名からの推定。
// 除外した関連は Go が出さない。
export type RelationState = "confirmed" | "inferred";

// ForeignKey は、テーブルから出る関連の線 1 つ。外部キーと、外部キーの制約の無い確認済みか推定の関連（#28）。
// table は指す先の DiagramTable.id。columnLabels・referencedColumnLabels は、columns・referencedColumns を画面に出す形にしたもの
// （Go の domain.Dialect.DisplayName）。referencing・referenced は指す側・指される側の端の多重度で、Go が決める。
// dropped は、版で消えた外部キー（前の版にあって版に無い）。state は確認済みか推定か。detail は選んだときに出す詳細で、
// 版で消えた外部キーと消したテーブルの外部キーでは Go が省くので null。key は関連の鍵で、リレーション定義の画面の行
// （RelationRow.key）から選ぶ線を探すのに使う（#31）。inFull は、ER 図「全体」にこの線を描くかで、Go が決める（リレーション
// 定義の画面の行を押せるか RelationRow.drawn と同じ規則）。
export type ForeignKey = {
  key: string;
  columns: string[];
  columnLabels: string[];
  table: string;
  referencedColumns: string[];
  referencedColumnLabels: string[];
  dropped: boolean;
  inFull: boolean;
  state: RelationState;
  detail: RelationDetail | null;
} & Record<"referencing" | "referenced", Multiplicity>;

// Change は、スキーマの変更 1 つ。name は変わったものの名前で、テーブルそのものの変更では空。label は画面に出す変わったもの
// （テーブルに属すものは「<テーブル>.<名前>」。Go の usecase.ChangeOutput.Label）。before・after は変わる前と後の値
// （名前・型・定義・版など）で、追加と削除では空。Go の sitefs の change と同じ形。
export type Change = { kind: ChangeKind; name: string; label: string; before: string; after: string };

// Trigger は、テーブルのトリガー 1 つ。label は画面に出す「<テーブル>.<トリガー>」。Go の sitefs の trigger と同じ形。
export type Trigger = { name: string; label: string };

// DiagramTable は、ER 図「差分のみ」に出すテーブル 1 つ。Go の sitefs の diagramTable と同じ形。
// constraints は制約（主キー・UNIQUE・外部キー・CHECK）の数。triggers はトリガー（消したテーブルでは前の版のもの）。changes は版でのスキーマの変更で、行だけを変えたテーブルと
// 関わるだけのテーブルでは空。
export type DiagramTable = {
  id: string;
  schema: string;
  name: string;
  // label は画面に出す名前。public と空のスキーマを省き、「.」か引用符の字を含む部分だけを引用符で囲んだもの（Go の
  // domain.TableName.Label）。名前に「.」があっても、別のテーブルと同じ文字にならない。
  label: string;
  comment: string;
  kind: TableKind;
  status: TableStatus;
  data: DataSummary;
  columns: DiagramColumn[];
  addedIndexes: DiagramIndex[];
  indexChanged: boolean;
  foreignKeys: ForeignKey[];
  constraints: number;
  triggers: Trigger[];
  changes: Change[];
};

// Panel は、右の版の説明のパネルに出すもの。file はマイグレーションのフォルダからのパス、description は先頭のコメント
// （無ければ空）、objectChanges はテーブルに属さないもの（列挙型・シーケンス・関数・拡張）の変更。
export type Panel = { file: string; description: string; objectChanges: Change[] };

// SchemaSummary は、版の一覧の要約に出す、版のスキーマの変わり方。空はスキーマを変えていないこと。
// 決まりは Go の domain.NewVersionSummary にある。
export type SchemaSummary = "" | "tablesAdded" | "tablesDropped" | "indexes" | "types" | "others" | "tablesChanged";

// VersionSummary は、版の要約。tables は、版で足した・消した・変えたテーブルの数。
export type VersionSummary = { schema: SchemaSummary; tables: number; data: DataSummary };

// VersionItem は、版の一覧の 1 行。href は、その版の ER 図のファイル。
export type VersionItem = { version: string; href: string; summary: VersionSummary };

// DiagramSlot は、ER 図「全体」のテーブル 1 つの枠。keyRows・allRows は、全部の版（テーブルを消した版を除く）を通した、箱の見出しの下の行の数の最大
// （列の表示が「主キーと変更」と「すべての列」のとき）で、テナントの列を出したときの数。keyRowsNoTenant・allRowsNoTenant は隠したときの数。
// id は DiagramTable.id。
export type DiagramSlot = {
  id: string;
  keyRows: number;
  allRows: number;
  keyRowsNoTenant: number;
  allRowsNoTenant: number;
};

// DiagramGroup は、ER 図「全体」の帯 1 つ。tables は置く順に並ぶ。どの版の画面も同じものを持つ。
export type DiagramGroup = { name: string; tables: DiagramSlot[] };

export type ErPageData = {
  screen: "er";
  version: string | null;
  prev: string | null;
  next: string | null;
  links: Links;
  // diagram は、ER 図「差分のみ」に出すテーブル。Go は空なら省くので、無ければ空にする。
  diagram: DiagramTable[];
  // versions は、全部の版を古い順に並べたもの。Go は版が無ければ省くので、無ければ空にする。
  versions: VersionItem[];
  // panel は、右の版の説明のパネル。Go は版が無ければ省くので、無ければ null にする。
  panel: Panel | null;
  // unchanged は、ER 図「全体」に diagram（消したテーブルを除く）と合わせて出す、版で変わっていないテーブル。Go は空なら省くので、無ければ空にする。
  unchanged: DiagramTable[];
  // groups は、ER 図「全体」の帯と枠。Go は空なら省くので、無ければ空にする。
  groups: DiagramGroup[];
  // tenantColumns は、設定にテナントの列の型があるか。無ければヘッダに「テナントの列」の切り替えを出さない。Go は偽なら省く。
  tenantColumns: boolean;
};

export type HistoryPageData = {
  screen: "history";
  links: Links;
  // versions は、全部の版を古い順に並べたもの。Go は版が無ければ省くので、無ければ空にする。
  versions: HistoryVersion[];
};

// RelationsPageData は、リレーション定義の画面（#31）。relations は最後の版の関連を、列を足した版の新しい順に並べたもの
// （Go が並べる）で、Go は無ければ省くので、無ければ空にする。counts は最後の版の状態ごとの数。
export type RelationsPageData = { screen: "relations"; links: Links; relations: RelationRow[]; counts: RelationCounts };

// SqlFlowPageData は、SQL の動きの画面。flows は設定に書いた順の SQL で、Go は無ければ省くので、無ければ空にする。
export type SqlFlowPageData = { screen: "sqlFlow"; links: Links; flows: SqlFlow[] };

export type PageData = ErPageData | HistoryPageData | RelationsPageData | SqlFlowPageData;

const screenIds: readonly ScreenId[] = ["er", "relations", "history", "sqlFlow"];
const tableStatuses: readonly TableStatus[] = ["added", "changed", "data", "dropped", "neighbor", "unchanged"];
const tableKinds: readonly TableKind[] = ["table", "view", "materialized_view"];
const columnChanges: readonly ColumnChange[] = ["", "added", "changed", "dropped"];
const multiplicities: readonly Multiplicity[] = ["many", "zeroOrOne", "one"];
const relationStates: readonly RelationState[] = ["confirmed", "inferred"];
const dataSummaries: readonly DataSummary[] = ["", "insert", "update", "unknown"];
const schemaSummaries: readonly SchemaSummary[] = [
  "",
  "tablesAdded",
  "tablesDropped",
  "indexes",
  "types",
  "others",
  "tablesChanged",
];

function isScreenId(value: unknown): value is ScreenId {
  return screenIds.some((id) => id === value);
}

function parseLinks(value: unknown): Links {
  if (!isRecord(value)) {
    throw new PageDataError("links must be an object");
  }
  const href = (id: ScreenId): string => {
    const link = value[id];
    if (typeof link !== "string" || link === "") {
      throw new PageDataError(`links.${id} must be a non-empty string`);
    }
    return link;
  };
  return { er: href("er"), relations: href("relations"), history: href("history"), sqlFlow: href("sqlFlow") };
}

function parseColumn(c: Record<string, unknown>): DiagramColumn {
  return {
    name: stringField(c, "name"),
    type: stringField(c, "type"),
    primaryKey: boolField(c, "primaryKey"),
    foreignKey: boolField(c, "foreignKey"),
    change: oneOf(columnChanges, c.change, "column change"),
    typeBefore: stringField(c, "typeBefore"),
    inKeys: boolField(c, "inKeys"),
    tenant: boolField(c, "tenant"),
  };
}

function parseChanges(value: unknown, key: string): Change[] {
  return records(value, key).map((c) => ({
    kind: oneOf(changeKinds, c.kind, "change kind"),
    name: stringField(c, "name"),
    label: stringField(c, "label"),
    before: stringField(c, "before"),
    after: stringField(c, "after"),
  }));
}

function parseTable(t: Record<string, unknown>): DiagramTable {
  return {
    id: stringField(t, "id"),
    schema: stringField(t, "schema"),
    name: stringField(t, "name"),
    label: stringField(t, "label"),
    comment: stringField(t, "comment"),
    kind: oneOf(tableKinds, t.kind, "table kind"),
    status: oneOf(tableStatuses, t.status, "table status"),
    data: oneOf(dataSummaries, t.data, "data summary"),
    columns: records(t.columns, "columns").map((c) => parseColumn(c)),
    addedIndexes: records(t.addedIndexes, "addedIndexes").map((ix) => ({
      name: stringField(ix, "name"),
      keys: texts(ix.keys, "keys"),
    })),
    indexChanged: boolField(t, "indexChanged"),
    foreignKeys: records(t.foreignKeys, "foreignKeys").map((fk) => ({
      key: stringField(fk, "key"),
      columns: texts(fk.columns, "columns"),
      columnLabels: texts(fk.columnLabels, "columnLabels"),
      table: stringField(fk, "table"),
      referencedColumns: texts(fk.referencedColumns, "referencedColumns"),
      referencedColumnLabels: texts(fk.referencedColumnLabels, "referencedColumnLabels"),
      referencing: oneOf(multiplicities, fk.referencing, "multiplicity"),
      referenced: oneOf(multiplicities, fk.referenced, "multiplicity"),
      dropped: boolField(fk, "dropped"),
      inFull: boolField(fk, "inFull"),
      state: oneOf(relationStates, fk.state, "relation state"),
      detail: parseDetail(fk.detail),
    })),
    constraints: count(t.constraints, "constraints"),
    triggers: records(t.triggers, "triggers").map((tr) => ({
      name: stringField(tr, "name"),
      label: stringField(tr, "label"),
    })),
    changes: parseChanges(t.changes, "changes"),
  };
}

function parsePanel(value: unknown): Panel | null {
  if (value === undefined) {
    return null;
  }
  if (!isRecord(value)) {
    throw new PageDataError("panel must be an object");
  }
  return {
    file: stringField(value, "file"),
    description: stringField(value, "description"),
    objectChanges: parseChanges(value.objectChanges, "objectChanges"),
  };
}

function parseTables(value: unknown, key: string): DiagramTable[] {
  if (value === undefined) {
    return [];
  }
  return records(value, key).map((t) => parseTable(t));
}

function parseGroups(value: unknown): DiagramGroup[] {
  if (value === undefined) {
    return [];
  }
  return records(value, "groups").map((g) => ({
    name: stringField(g, "name"),
    tables: records(g.tables, "tables").map((s) => ({
      id: stringField(s, "id"),
      keyRows: count(s.keyRows, "keyRows"),
      allRows: count(s.allRows, "allRows"),
      keyRowsNoTenant: count(s.keyRowsNoTenant, "keyRowsNoTenant"),
      allRowsNoTenant: count(s.allRowsNoTenant, "allRowsNoTenant"),
    })),
  }));
}

function parseVersions(value: unknown): VersionItem[] {
  if (value === undefined) {
    return [];
  }
  return records(value, "versions").map((v) => {
    if (!isRecord(v.summary)) {
      throw new PageDataError("summary must be an object");
    }
    const tables = count(v.summary.tables, "summary.tables");
    return {
      version: stringField(v, "version"),
      href: stringField(v, "href"),
      summary: {
        schema: oneOf(schemaSummaries, v.summary.schema, "schema summary"),
        tables,
        data: oneOf(dataSummaries, v.summary.data, "data summary"),
      },
    };
  });
}

// parsePageData は、埋め込まれた JSON の文字列を画面のデータとして読む。形が違えば PageDataError を投げる。
export function parsePageData(text: string): PageData {
  const value: unknown = JSON.parse(text);
  if (!isRecord(value)) {
    throw new PageDataError("must be an object");
  }
  const { screen } = value;
  if (!isScreenId(screen)) {
    throw new PageDataError(`unknown screen: ${String(screen)}`);
  }
  const links = parseLinks(value.links);
  if (screen === "er") {
    return {
      screen,
      version: optionalString(value, "version"),
      prev: optionalString(value, "prev"),
      next: optionalString(value, "next"),
      links,
      diagram: parseTables(value.diagram, "diagram"),
      versions: parseVersions(value.versions),
      panel: parsePanel(value.panel),
      unchanged: parseTables(value.unchanged, "unchanged"),
      groups: parseGroups(value.groups),
      tenantColumns: value.tenantColumns === undefined ? false : boolField(value, "tenantColumns"),
    };
  }
  if (screen === "history") {
    return { screen, links, versions: parseHistory(value.history) };
  }
  if (screen === "sqlFlow") {
    return { screen, links, flows: parseSqlFlows(value.sqlFlows) };
  }
  return {
    screen,
    links,
    relations: parseRelations(value.relations),
    counts: parseRelationCounts(value.relationCounts),
  };
}
