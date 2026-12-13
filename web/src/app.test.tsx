import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import type { Links, PageData } from "./page-data";

const links: Links = {
  er: "index.html",
  relations: "relations.html",
  history: "history.html",
  sqlFlow: "sql-flow.html",
};

afterEach(cleanup);

describe("ER 図の画面", () => {
  const cases: Array<{
    name: string;
    data: PageData;
    title: string;
    prev: string | null;
    next: string | null;
  }> = [
    {
      name: "途中の版は前と後の版へのリンクを持つ",
      data: { screen: "er", version: "1_0_22", prev: "er-1_0_21.html", next: "er-1_0_23.html", links },
      title: "1_0_22",
      prev: "er-1_0_21.html",
      next: "er-1_0_23.html",
    },
    {
      name: "最初の版は前へ進めない",
      data: { screen: "er", version: "1_0_15", prev: null, next: "er-1_0_16.html", links },
      title: "1_0_15",
      prev: null,
      next: "er-1_0_16.html",
    },
    {
      name: "最後の版は後へ進めない",
      data: { screen: "er", version: "1_0_25", prev: "er-1_0_24.html", next: null, links },
      title: "1_0_25",
      prev: "er-1_0_24.html",
      next: null,
    },
    {
      name: "版が無ければどちらへも進めない",
      data: { screen: "er", version: null, prev: null, next: null, links },
      title: "版がありません",
      prev: null,
      next: null,
    },
  ];

  it.each(cases)("$name", ({ data, title, prev, next }) => {
    render(<App data={data} />);

    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(title);
    for (const [label, href] of [
      ["前の版", prev],
      ["次の版", next],
    ] as const) {
      if (href === null) {
        expect(screen.getByRole("button", { name: label }).hasAttribute("disabled")).toBe(true);
      } else {
        expect(screen.getByRole("link", { name: label }).getAttribute("href")).toBe(href);
      }
    }
  });

  it("ほかの画面へのリンクを並べる", () => {
    render(<App data={{ screen: "er", version: "1_0_22", prev: null, next: null, links }} />);

    const nav = screen.getByRole("navigation", { name: "ほかの画面" });
    const hrefs = within(nav)
      .getAllByRole("link")
      .map((link) => [link.textContent, link.getAttribute("href")]);
    expect(hrefs).toStrictEqual([
      ["リレーション定義", "relations.html"],
      ["変更履歴", "history.html"],
      ["SQL の動き", "sql-flow.html"],
    ]);
  });
});

describe("ER 図のほかの画面", () => {
  const cases: Array<{ data: PageData; title: string }> = [
    { data: { screen: "relations", links }, title: "リレーション定義" },
    { data: { screen: "history", links }, title: "変更履歴" },
    { data: { screen: "sqlFlow", links }, title: "SQL の動き" },
  ];

  it.each(cases)("$title は ER 図へ戻るリンクを持つ", ({ data, title }) => {
    render(<App data={data} />);

    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(title);
    expect(screen.getByRole("link", { name: "ER 図" }).getAttribute("href")).toBe("index.html");
  });
});
