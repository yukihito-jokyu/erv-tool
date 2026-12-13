import { describe, expect, it } from "vitest";

import { PageDataError, parsePageData } from "./page-data";

const links = { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" };

describe("parsePageData", () => {
  it.each([
    {
      name: "ER 図の画面",
      text: JSON.stringify({ screen: "er", version: "1_0_22", prev: "er-1_0_21.html", links }),
      want: { screen: "er", version: "1_0_22", prev: "er-1_0_21.html", next: null, links },
    },
    {
      name: "版の無い ER 図の画面",
      text: JSON.stringify({ screen: "er", links }),
      want: { screen: "er", version: null, prev: null, next: null, links },
    },
    {
      name: "ほかの画面は版を持たない",
      text: JSON.stringify({ screen: "history", version: "1_0_22", links }),
      want: { screen: "history", links },
    },
  ])("$name を読む", ({ text, want }) => {
    expect(parsePageData(text)).toStrictEqual(want);
  });

  it.each([
    { name: "オブジェクトでない", text: "[]" },
    { name: "知らない画面", text: JSON.stringify({ screen: "full", links }) },
    { name: "リンクが欠けている", text: JSON.stringify({ screen: "er", links: { ...links, history: "" } }) },
    { name: "版が文字列でない", text: JSON.stringify({ screen: "er", version: 22, links }) },
  ])("$name なら PageDataError", ({ text }) => {
    expect(() => parsePageData(text)).toThrow(PageDataError);
  });
});
