// SQL の動きの画面のデータ。Go の sitefs の sqlFlow と同じ形。段階・カード・行の状態は Go（domain.SQLStages.Cards）が決め、
// 画面はそれを描くだけにする。

// StageKind は段階の種類。combine は UNION・INTERSECT・EXCEPT で腕の行を合わせる段階、update・delete は UPDATE・DELETE の文そのものを流して書き換える・消す段階、whole は段階に分けずに
// 1 段階で流したもの。
export type StageKind =
  "read" | "join" | "filter" | "group" | "having" | "select" | "order" | "combine" | "update" | "delete" | "whole";

// CardKind は、テーブルのカードの種類。read は FROM の項目を読んだ行、part は合わせる段階で腕 1 つの結果、
// middle は途中の段階の行、result は結果。
export type CardKind = "read" | "part" | "middle" | "result";

// RowState は、カードの行の状態。matched は条件に合う行、made は途中でできた行、excluded は対象外、dropped は外れた行、
// updated は書き換えた行、deleted は消した行。
export type RowState = "plain" | "matched" | "made" | "excluded" | "dropped" | "updated" | "deleted";

// DropReason は外れた理由の種類。空は外れていない行。
export type DropReason = "" | "no-partner" | "condition" | "having" | "outside-limit";

// SqlSource は FROM と JOIN に書いたもの 1 つ。columns は、SQL が別名（無ければ表の名前）を付けて使う列の名前。
export type SqlSource = { relation: string; alias: string; columns: string[] };

// SqlColumn の source は、列を持つ FROM の項目の番号（sources の順）。SELECT の列なら -1。
export type SqlColumn = { source: number; name: string };

// CardRow の values は列の順の値で、null は NULL。clause は外れた理由の句（SQL に書いたとおり）。
// before と changed は、書き換えた行の、書き換える前の値（列の順）と、値が変わった列の番号。ほかの行では空。
export type CardRow = {
  values: Array<string | null>;
  state: RowState;
  drop: DropReason;
  clause: string;
  before: Array<string | null>;
  changed: number[];
};

// Card の source は read のカードで読んだ FROM の項目の番号、part のカードで腕の部分の番号（parts の順。ほかは -1）。total は、行の数の上限で切る前の行の数。
export type Card = { kind: CardKind; source: number; columns: SqlColumn[]; rows: CardRow[]; total: number };

export type OrderKey = { expr: string; desc: boolean };

// Order は、並べて絞る段階の並べ方と、LIMIT・OFFSET の値（無ければ空）。
export type Order = { keys: OrderKey[]; limit: string; offset: string };

// Stage の clause は段階の句。joined は結合の段階で付けた FROM の項目の番号（ほかは -1）。firstLine・lastLine は句のある
// SQL の行（1 から）。columns は結合と条件の段階で句が別名を付けて使う列（分からなければ空）。order は並べて絞る段階で
// 読めたときだけある。
export type Stage = {
  kind: StageKind;
  clause: string;
  joined: number;
  firstLine: number;
  lastLine: number;
  columns: SqlColumn[];
  order: Order | null;
  cards: Card[];
};

// SqlPart は、本体の前に段階に分けた部分 1 つ。kind は cte（WITH の問い合わせ）か arm（UNION・INTERSECT・EXCEPT の腕）、
// name は CTE の名前（腕では空）。sources・stages は部分を 1 つの SELECT として分けたもの、parts は部分の中の部分。
export type SqlPart = {
  kind: "cte" | "arm";
  name: string;
  firstLine: number;
  lastLine: number;
  sources: SqlSource[];
  stages: Stage[];
  parts: SqlPart[];
};

// ParamMarker は SQL のパラメータの書き方。$ は $1 から番号を付ける書き方（PostgreSQL）、? は出てくる順に値を当てる
// 書き方（MySQL）。
export type ParamMarker = "$" | "?";

// SqlFlow の erHref は version の ER 図のファイル（無ければ null）。params は、paramMarker が $ なら $1 から順、? なら
// SQL に出てくる ? の順の値で、null は NULL。
// unsplit は段階に分けなかった理由（分けたら null）。resultRowCount は結果の行数で、Go が言い切れなければ null。
export type SqlFlow = {
  name: string;
  version: string;
  erHref: string | null;
  sql: string;
  params: Array<string | null>;
  paramMarker: ParamMarker;
  unsplit: string | null;
  resultRowCount: number | null;
  sources: SqlSource[];
  stages: Stage[];
  // parts は、stages の前に段階に分けた CTE と腕。Go は無ければ省くので、無ければ空にする。
  parts: SqlPart[];
};

export class SqlFlowDataError extends Error {
  constructor(message: string) {
    super(`sql flow data: ${message}`);
    this.name = "SqlFlowDataError";
  }
}

const stageKinds: readonly StageKind[] = [
  "read",
  "join",
  "filter",
  "group",
  "having",
  "select",
  "order",
  "combine",
  "update",
  "delete",
  "whole",
];
const cardKinds: readonly CardKind[] = ["read", "part", "middle", "result"];
const partKinds: ReadonlyArray<SqlPart["kind"]> = ["cte", "arm"];
const rowStates: readonly RowState[] = ["plain", "matched", "made", "excluded", "dropped", "updated", "deleted"];
const dropReasons: readonly DropReason[] = ["", "no-partner", "condition", "having", "outside-limit"];
const paramMarkers: readonly ParamMarker[] = ["$", "?"];

type Json = Record<string, unknown>;

function isRecord(value: unknown): value is Json {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function list(value: unknown, key: string): unknown[] {
  if (!Array.isArray(value)) {
    throw new SqlFlowDataError(`${key} must be an array`);
  }
  return value;
}

function objects(value: unknown, key: string): Json[] {
  return list(value, key).map((item) => {
    if (!isRecord(item)) {
      throw new SqlFlowDataError(`${key} must hold objects`);
    }
    return item;
  });
}

function text(record: Json, key: string): string {
  const value = record[key] ?? "";
  if (typeof value !== "string") {
    throw new SqlFlowDataError(`${key} must be a string`);
  }
  return value;
}

function optionalText(record: Json, key: string): string | null {
  return record[key] === undefined ? null : text(record, key);
}

function integer(record: Json, key: string): number {
  const value = record[key];
  if (typeof value !== "number" || !Number.isInteger(value)) {
    throw new SqlFlowDataError(`${key} must be an integer`);
  }
  return value;
}

function nullableInteger(record: Json, key: string): number | null {
  return record[key] === null ? null : integer(record, key);
}

function oneOf<T extends string>(values: readonly T[], record: Json, key: string): T {
  const value = record[key] ?? "";
  const found = values.find((v) => v === value);
  if (found === undefined) {
    throw new SqlFlowDataError(`unknown ${key}: ${String(value)}`);
  }
  return found;
}

function nullableTexts(value: unknown, key: string): Array<string | null> {
  return list(value, key).map((v) => {
    if (v !== null && typeof v !== "string") {
      throw new SqlFlowDataError(`${key} must hold strings or null`);
    }
    return v;
  });
}

// integers は、整数の列を読む。Go は空の列を省くので、無ければ空にする。
function integers(value: unknown, key: string): number[] {
  if (value === undefined) {
    return [];
  }
  return list(value, key).map((v) => {
    if (typeof v !== "number" || !Number.isInteger(v)) {
      throw new SqlFlowDataError(`${key} must hold integers`);
    }
    return v;
  });
}

function parseColumns(value: unknown): SqlColumn[] {
  return objects(value, "columns").map((col) => ({ source: integer(col, "source"), name: text(col, "name") }));
}

function parseCard(c: Json): Card {
  return {
    kind: oneOf(cardKinds, c, "kind"),
    source: integer(c, "source"),
    columns: parseColumns(c.columns),
    rows: objects(c.rows, "rows").map((r) => ({
      values: nullableTexts(r.values, "values"),
      state: oneOf(rowStates, r, "state"),
      drop: oneOf(dropReasons, r, "drop"),
      clause: text(r, "clause"),
      before: r.before === undefined ? [] : nullableTexts(r.before, "before"),
      changed: integers(r.changed, "changed"),
    })),
    total: integer(c, "total"),
  };
}

function parseOrder(value: unknown): Order | null {
  if (value === undefined) {
    return null;
  }
  if (!isRecord(value)) {
    throw new SqlFlowDataError("order must be an object");
  }
  return {
    keys: objects(value.keys, "keys").map((k) => ({ expr: text(k, "expr"), desc: k.desc === true })),
    limit: text(value, "limit"),
    offset: text(value, "offset"),
  };
}

function parseStage(s: Json): Stage {
  return {
    kind: oneOf(stageKinds, s, "kind"),
    clause: text(s, "clause"),
    joined: integer(s, "joined"),
    firstLine: integer(s, "firstLine"),
    lastLine: integer(s, "lastLine"),
    columns: parseColumns(s.columns),
    order: parseOrder(s.order),
    cards: objects(s.cards, "cards").map((c) => parseCard(c)),
  };
}

function parseSources(value: unknown): SqlSource[] {
  return objects(value, "sources").map((s) => ({
    relation: text(s, "relation"),
    alias: text(s, "alias"),
    columns: list(s.columns, "columns").map((c) => {
      if (typeof c !== "string") {
        throw new SqlFlowDataError("columns must hold strings");
      }
      return c;
    }),
  }));
}

// parseParts は、部分を読む。Go は部分が無ければ省くので、無ければ空にする。
function parseParts(value: unknown): SqlPart[] {
  if (value === undefined) {
    return [];
  }
  return objects(value, "parts").map((p) => ({
    kind: oneOf(partKinds, p, "kind"),
    name: text(p, "name"),
    firstLine: integer(p, "firstLine"),
    lastLine: integer(p, "lastLine"),
    sources: parseSources(p.sources),
    stages: objects(p.stages, "stages").map((s) => parseStage(s)),
    parts: parseParts(p.parts),
  }));
}

// parseSqlFlows は、画面のデータの sqlFlows を読む。Go は SQL の動きが無ければ省くので、無ければ空にする。
export function parseSqlFlows(value: unknown): SqlFlow[] {
  if (value === undefined) {
    return [];
  }
  return objects(value, "sqlFlows").map((f) => ({
    name: text(f, "name"),
    version: text(f, "version"),
    erHref: optionalText(f, "erHref"),
    sql: text(f, "sql"),
    params: nullableTexts(f.params, "params"),
    paramMarker: oneOf(paramMarkers, f, "paramMarker"),
    unsplit: optionalText(f, "unsplit"),
    resultRowCount: nullableInteger(f, "resultRowCount"),
    sources: parseSources(f.sources),
    stages: objects(f.stages, "stages").map((s) => parseStage(s)),
    parts: parseParts(f.parts),
  }));
}
