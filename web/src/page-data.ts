// Go（internal/adapter/sitefs）が HTML の <script id="erv-data"> に埋める、1 つの画面のデータ。

export type ScreenId = "er" | "relations" | "history" | "sqlFlow";

// Links は画面ごとの書き出したファイル。ファイルの名前は Go が決める。
export type Links = Record<ScreenId, string>;

// TableStatus は、ER 図「差分のみ」に出すテーブルが版でどう変わったか。neighbor は、変わっていないが、
// 変わったテーブルと外部キーで関わるテーブル。
export type TableStatus = "added" | "changed" | "data" | "dropped" | "neighbor";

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
};

export type DiagramIndex = { name: string; keys: string[] };

// ForeignKey の table は、指す先のテーブルの DiagramTable.id。
export type ForeignKey = { columns: string[]; table: string; referencedColumns: string[] };

// DiagramTable は、ER 図「差分のみ」に出すテーブル 1 つ。Go の sitefs の diagramTable と同じ形。
export type DiagramTable = {
  id: string;
  schema: string;
  name: string;
  comment: string;
  status: TableStatus;
  data: DataSummary;
  columns: DiagramColumn[];
  addedIndexes: DiagramIndex[];
  indexChanged: boolean;
  foreignKeys: ForeignKey[];
};

// SchemaSummary は、版の一覧の要約に出す、版のスキーマの変わり方。空はスキーマを変えていないこと。
// 決まりは Go の domain.NewVersionSummary にある。
export type SchemaSummary = "" | "tablesAdded" | "tablesDropped" | "indexes" | "types" | "others" | "tablesChanged";

// VersionSummary は、版の要約。tables は、版で足した・消した・変えたテーブルの数。
export type VersionSummary = { schema: SchemaSummary; tables: number; data: DataSummary };

// VersionItem は、版の一覧の 1 行。href は、その版の ER 図のファイル。
export type VersionItem = { version: string; href: string; summary: VersionSummary };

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
};

export type OtherPageData = {
  screen: Exclude<ScreenId, "er">;
  links: Links;
};

export type PageData = ErPageData | OtherPageData;

const screenIds: readonly ScreenId[] = ["er", "relations", "history", "sqlFlow"];
const tableStatuses: readonly TableStatus[] = ["added", "changed", "data", "dropped", "neighbor"];
const columnChanges: readonly ColumnChange[] = ["", "added", "changed", "dropped"];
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

export class PageDataError extends Error {
  constructor(message: string) {
    super(`erv-data: ${message}`);
    this.name = "PageDataError";
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isScreenId(value: unknown): value is ScreenId {
  return screenIds.some((id) => id === value);
}

function optionalString(record: Record<string, unknown>, key: string): string | null {
  const value = record[key];
  if (value === undefined || value === null) {
    return null;
  }
  if (typeof value !== "string") {
    throw new PageDataError(`${key} must be a string`);
  }
  return value;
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

function oneOf<T extends string>(values: readonly T[], value: unknown, key: string): T {
  const found = values.find((v) => v === value);
  if (found === undefined) {
    throw new PageDataError(`unknown ${key}: ${String(value)}`);
  }
  return found;
}

function stringField(record: Record<string, unknown>, key: string): string {
  const value = record[key];
  if (typeof value !== "string") {
    throw new PageDataError(`${key} must be a string`);
  }
  return value;
}

function boolField(record: Record<string, unknown>, key: string): boolean {
  const value = record[key];
  if (typeof value !== "boolean") {
    throw new PageDataError(`${key} must be a boolean`);
  }
  return value;
}

function records(value: unknown, key: string): Array<Record<string, unknown>> {
  if (!Array.isArray(value) || !value.every((v) => isRecord(v))) {
    throw new PageDataError(`${key} must be an array of objects`);
  }
  return value;
}

function texts(value: unknown, key: string): string[] {
  if (!Array.isArray(value) || !value.every((v) => typeof v === "string")) {
    throw new PageDataError(`${key} must be an array of strings`);
  }
  return value;
}

function parseColumn(c: Record<string, unknown>): DiagramColumn {
  return {
    name: stringField(c, "name"),
    type: stringField(c, "type"),
    primaryKey: boolField(c, "primaryKey"),
    foreignKey: boolField(c, "foreignKey"),
    change: oneOf(columnChanges, c.change, "column change"),
    typeBefore: stringField(c, "typeBefore"),
  };
}

function parseTable(t: Record<string, unknown>): DiagramTable {
  return {
    id: stringField(t, "id"),
    schema: stringField(t, "schema"),
    name: stringField(t, "name"),
    comment: stringField(t, "comment"),
    status: oneOf(tableStatuses, t.status, "table status"),
    data: oneOf(dataSummaries, t.data, "data summary"),
    columns: records(t.columns, "columns").map((c) => parseColumn(c)),
    addedIndexes: records(t.addedIndexes, "addedIndexes").map((ix) => ({
      name: stringField(ix, "name"),
      keys: texts(ix.keys, "keys"),
    })),
    indexChanged: boolField(t, "indexChanged"),
    foreignKeys: records(t.foreignKeys, "foreignKeys").map((fk) => ({
      columns: texts(fk.columns, "columns"),
      table: stringField(fk, "table"),
      referencedColumns: texts(fk.referencedColumns, "referencedColumns"),
    })),
  };
}

function parseDiagram(value: unknown): DiagramTable[] {
  if (value === undefined) {
    return [];
  }
  return records(value, "diagram").map((t) => parseTable(t));
}

function parseVersions(value: unknown): VersionItem[] {
  if (value === undefined) {
    return [];
  }
  return records(value, "versions").map((v) => {
    if (!isRecord(v.summary)) {
      throw new PageDataError("summary must be an object");
    }
    const { tables } = v.summary;
    if (typeof tables !== "number" || !Number.isInteger(tables) || tables < 0) {
      throw new PageDataError("summary.tables must be a non-negative integer");
    }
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
      diagram: parseDiagram(value.diagram),
      versions: parseVersions(value.versions),
    };
  }
  return { screen, links };
}
