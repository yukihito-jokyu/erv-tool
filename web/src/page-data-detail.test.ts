import { describe, expect, it } from "vitest";

import { newForeignKey, table } from "./diagram-fixture";
import type { ErPageData, ForeignKey } from "./page-data";
import { PageDataError, parsePageData } from "./page-data";

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

const plain = newForeignKey({ columns: ["customer_id"], columnLabels: ["customer_id"], table: "public.customers" });

const detailed: ForeignKey = {
  ...plain,
  state: "inferred",
  detail: {
    inference: "列名 customer_id から customers を指すと推定",
    grounds: ["コードで結合"],
    since: "1.0.20",
    requests: [
      { action: "confirm", text: "確認済みにする依頼文" },
      { action: "exclude", text: "除外する依頼文" },
    ],
    recordNotes: ["記録ファイルで除外にしてあります"],
  },
};

function page(foreignKeys: unknown[]): string {
  return JSON.stringify({ screen: "er", version: "1.0.22", links, diagram: [{ ...table("orders"), foreignKeys }] });
}

describe("parsePageData：関連の線の詳細（#29）と記録の依頼（#30）", () => {
  it("詳細を読み、詳細の項目が無い線は null にする", () => {
    // JSON にすると、undefined の項目は消える（Go が詳細を省いた線と同じ形）
    const data = parsePageData(page([{ ...plain, detail: undefined }, detailed])) as ErPageData;

    expect(data.diagram[0]?.foreignKeys).toStrictEqual([plain, detailed]);
  });

  it.each([
    { name: "詳細がオブジェクトでない", value: { ...detailed, detail: "x" } },
    { name: "根拠が文字列の配列でない", value: { ...detailed, detail: { ...detailed.detail, grounds: "x" } } },
    { name: "列を足した版が無い", value: { ...detailed, detail: { ...detailed.detail, since: undefined } } },
    { name: "依頼が配列でない", value: { ...detailed, detail: { ...detailed.detail, requests: "x" } } },
    {
      name: "依頼の操作が知らないもの",
      value: { ...detailed, detail: { ...detailed.detail, requests: [{ action: "delete", text: "x" }] } },
    },
    { name: "依頼文が無い", value: { ...detailed, detail: { ...detailed.detail, requests: [{ action: "confirm" }] } } },
    {
      name: "頼めないわけが文字列の配列でない",
      value: { ...detailed, detail: { ...detailed.detail, recordNotes: [1] } },
    },
  ])("$name なら PageDataError", ({ value }) => {
    expect(() => parsePageData(page([value]))).toThrow(PageDataError);
  });
});
