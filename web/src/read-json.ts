// 画面のデータ（page-data.ts）の JSON を、形を確かめながら読む部品。形が違えば PageDataError を投げる。

export class PageDataError extends Error {
  constructor(message: string) {
    super(`erv-data: ${message}`);
    this.name = "PageDataError";
  }
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function optionalString(record: Record<string, unknown>, key: string): string | null {
  const value = record[key];
  if (value === undefined || value === null) {
    return null;
  }
  if (typeof value !== "string") {
    throw new PageDataError(`${key} must be a string`);
  }
  return value;
}

export function oneOf<T extends string>(values: readonly T[], value: unknown, key: string): T {
  const found = values.find((v) => v === value);
  if (found === undefined) {
    throw new PageDataError(`unknown ${key}: ${String(value)}`);
  }
  return found;
}

export function stringField(record: Record<string, unknown>, key: string): string {
  const value = record[key];
  if (typeof value !== "string") {
    throw new PageDataError(`${key} must be a string`);
  }
  return value;
}

export function boolField(record: Record<string, unknown>, key: string): boolean {
  const value = record[key];
  if (typeof value !== "boolean") {
    throw new PageDataError(`${key} must be a boolean`);
  }
  return value;
}

export function records(value: unknown, key: string): Array<Record<string, unknown>> {
  if (!Array.isArray(value) || !value.every((v) => isRecord(v))) {
    throw new PageDataError(`${key} must be an array of objects`);
  }
  return value;
}

export function texts(value: unknown, key: string): string[] {
  if (!Array.isArray(value) || !value.every((v) => typeof v === "string")) {
    throw new PageDataError(`${key} must be an array of strings`);
  }
  return value;
}

export function count(value: unknown, key: string): number {
  if (typeof value !== "number" || !Number.isInteger(value) || value < 0) {
    throw new PageDataError(`${key} must be a non-negative integer`);
  }
  return value;
}
