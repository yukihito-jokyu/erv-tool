// Go（internal/adapter/sitefs）が HTML の <script id="erv-data"> に埋める、1 つの画面のデータ。

export type ScreenId = "er" | "relations" | "history" | "sqlFlow";

// Links は画面ごとの書き出したファイル。ファイルの名前は Go が決める。
export type Links = Record<ScreenId, string>;

export type ErPageData = {
  screen: "er";
  // version は表示する版。版が 1 つも無ければ null。
  version: string | null;
  // prev・next は前と後の版の ER 図のファイル。無ければ null。
  prev: string | null;
  next: string | null;
  links: Links;
};

export type OtherPageData = {
  screen: Exclude<ScreenId, "er">;
  links: Links;
};

export type PageData = ErPageData | OtherPageData;

const screenIds: readonly ScreenId[] = ["er", "relations", "history", "sqlFlow"];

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
    };
  }
  return { screen, links };
}
