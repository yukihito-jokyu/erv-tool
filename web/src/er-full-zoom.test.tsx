import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { App } from "./app";
import { v1022 } from "./diagram-fixture";
import type { ErPageData } from "./page-data";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  globalThis.history.replaceState(null, "", "/");
});

const afterScroll = 1000;
// スクロールが止まったとみなす 200ms より短い間
const whileScrolling = 100;

const data: ErPageData = {
  screen: "er",
  version: "1_0_22",
  prev: "er-1_0_21.html",
  next: null,
  links: { er: "index.html", relations: "relations.html", history: "history.html", sqlFlow: "sql-flow.html" },
  versions: [
    { version: "1_0_21", href: "er-1_0_21.html", summary: { schema: "others", tables: 0, data: "" } },
    { version: "1_0_22", href: "er-1_0_22.html", summary: { schema: "tablesChanged", tables: 3, data: "" } },
  ],
  diagram: v1022,
  panel: { file: "V1_0_22__add_invoices.sql", description: "", objectChanges: [] },
  unchanged: [],
  tenantColumns: true,
  groups: [
    {
      name: "取引先",
      tables: [{ id: "public.customers", keyRows: 2, allRows: 8, keyRowsNoTenant: 2, allRowsNoTenant: 8 }],
    },
    {
      name: "注文と請求",
      tables: [
        { id: "public.orders", keyRows: 6, allRows: 10, keyRowsNoTenant: 6, allRowsNoTenant: 10 },
        { id: "public.legacy_bills", keyRows: 3, allRows: 3, keyRowsNoTenant: 3, allRowsNoTenant: 3 },
        { id: "public.invoices", keyRows: 6, allRows: 6, keyRowsNoTenant: 6, allRowsNoTenant: 6 },
      ],
    },
  ],
};

function renderAt(hash: string) {
  globalThis.history.replaceState(null, "", `/${hash}`);
  render(<App data={data} />);
  return screen.getByRole("region", { name: "ER 図" });
}

function percent(): string {
  return screen.getByRole("button", { name: /等倍に戻す/u }).textContent ?? "";
}

function scrollOfDiagram(): { left: number; top: number } {
  const view = screen.getByRole("region", { name: "ER 図" });
  return { left: view.scrollLeft, top: view.scrollTop };
}

function versionLink(): string {
  const list = screen.getByRole("navigation", { name: "版(古い順)" });
  return (
    within(list)
      .getByRole("link", { name: /1_0_21|1\.0\.21/u })
      .getAttribute("href") ?? ""
  );
}

// リンクを辿るときに読まれる href を、リンクのクリックで取る。jsdom はリンクを辿らない
function hrefWhenFollowed(link: HTMLElement, press: (link: HTMLElement) => void): string {
  let followed = "";
  const read = (event: Event) => {
    followed = link.getAttribute("href") ?? "";
    event.preventDefault();
  };
  link.addEventListener("click", read);
  press(link);
  link.removeEventListener("click", read);
  return followed;
}

describe("ER 図「全体」の倍率とスクロールの位置を、# に載せて版を移っても持ち越す", () => {
  it("# の倍率とスクロールの位置で開く", () => {
    const view = renderAt("#view=full&zoom=50&x=10&y=20");
    expect(percent()).toBe("50%");
    expect({ left: view.scrollLeft, top: view.scrollTop }).toStrictEqual({ left: 10, top: 20 });
  });

  it("倍率を変えると、# と版のリンクに載せる", () => {
    renderAt("#view=full");
    fireEvent.click(screen.getByRole("button", { name: "縮小" }));
    expect(globalThis.location.hash).toBe("#view=full&zoom=90");
    expect(versionLink()).toBe("er-1_0_21.html#view=full&zoom=90");
  });

  it("スクロールが止まると、その位置を # に載せる", () => {
    vi.useFakeTimers();
    const view = renderAt("#view=full");
    view.scrollLeft = 80;
    view.scrollTop = 40;
    fireEvent.scroll(view);
    act(() => {
      vi.advanceTimersByTime(afterScroll);
    });
    expect(globalThis.location.hash).toBe("#view=full&x=80&y=40");
  });

  it("スクロールが止まる前に列を切り替えても、位置を # に載せるときに列を戻さない", () => {
    vi.useFakeTimers();
    const view = renderAt("#view=full");
    view.scrollTop = 100;
    fireEvent.scroll(view);
    fireEvent.click(screen.getByRole("button", { name: "すべての列" }));
    act(() => {
      vi.advanceTimersByTime(afterScroll);
    });
    expect(globalThis.location.hash).toBe("#view=full&columns=all&y=100");
    expect(screen.getByRole("button", { name: "すべての列" }).getAttribute("aria-pressed")).toBe("true");
  });

  it("左上に戻した直後に縮小しても、止まった位置を載せるときに縮小した倍率を残す", () => {
    vi.useFakeTimers();
    const view = renderAt("#view=full&y=100");
    view.scrollTop = 0;
    fireEvent.scroll(view);
    fireEvent.click(screen.getByRole("button", { name: "縮小" }));
    act(() => {
      vi.advanceTimersByTime(afterScroll);
    });
    expect(globalThis.location.hash).toBe("#view=full&zoom=90");
    expect(versionLink()).toBe("er-1_0_21.html#view=full&zoom=90");
  });

  it("開いたまま # の倍率と位置を書き換えると、図に効かせる", () => {
    renderAt("#view=full");
    act(() => {
      globalThis.history.replaceState(null, "", "/#view=full&zoom=150&x=30&y=40");
      globalThis.dispatchEvent(new HashChangeEvent("hashchange"));
    });
    expect(percent()).toBe("150%");
    expect(scrollOfDiagram()).toStrictEqual({ left: 30, top: 40 });
  });

  it("スクロールが止まる前に # を左上の別の倍率へ書き換えると、左上へ戻し、古い位置で # を書き換えない", () => {
    vi.useFakeTimers();
    const view = renderAt("#view=full");
    view.scrollTop = 250;
    fireEvent.scroll(view);
    act(() => {
      globalThis.history.replaceState(null, "", "/#view=full&zoom=150");
      globalThis.dispatchEvent(new HashChangeEvent("hashchange"));
    });
    expect(percent()).toBe("150%");
    expect(scrollOfDiagram()).toStrictEqual({ left: 0, top: 0 });
    act(() => {
      vi.advanceTimersByTime(afterScroll);
    });
    expect(globalThis.location.hash).toBe("#view=full&zoom=150");
  });

  it("スクロールが止まる前にテナントの列を出しても、位置とテナントの列を両方 # に載せる", () => {
    vi.useFakeTimers();
    const view = renderAt("#view=full&zoom=150");
    view.scrollTop = 100;
    fireEvent.scroll(view);
    fireEvent.click(screen.getByRole("checkbox", { name: "テナントの列" }));
    act(() => {
      vi.advanceTimersByTime(afterScroll);
    });
    expect(globalThis.location.hash).toBe("#view=full&tenants=shown&zoom=150&y=100");
    expect(versionLink()).toBe("er-1_0_21.html#view=full&tenants=shown&zoom=150&y=100");
  });

  it("差分のみに切り替えると、倍率を載せず、差分のみは 100% で開く", () => {
    renderAt("#view=full&zoom=50");
    fireEvent.click(screen.getByRole("button", { name: "差分のみ" }));
    expect(globalThis.location.hash).toBe("");
    expect(percent()).toBe("100%");
  });
});

describe("スクロールが止まる前に版のリンクを押しても、今の位置で版を移る（#23）", () => {
  it.each([
    { how: "マウスで押した", press: (link: HTMLElement) => fireEvent.click(link) },
    { how: "Enter で開いた（click だけが届く）", press: (link: HTMLElement) => fireEvent.click(link, { detail: 0 }) },
  ])("スクロールが止まる前に版のリンクを $how とき、今の位置を載せたリンクを辿る", ({ press }) => {
    vi.useFakeTimers();
    const view = renderAt("#view=full&zoom=150&x=100&y=300");
    view.scrollLeft = 220;
    view.scrollTop = 410;
    fireEvent.scroll(view);
    const want = "er-1_0_21.html#view=full&zoom=150&x=220&y=410";
    expect(hrefWhenFollowed(screen.getByRole("link", { name: "前の版" }), press)).toBe(want);
    expect(versionLink()).toBe(want);
  });

  it("スクロールが止まる前に版のリンクにボタンを押し下げると（中ボタンや右クリックのメニュー）、今の位置を載せる", () => {
    vi.useFakeTimers();
    const view = renderAt("#view=full");
    view.scrollTop = 120;
    fireEvent.scroll(view);
    fireEvent.pointerDown(screen.getByRole("link", { name: "前の版" }), { button: 1 });
    expect(screen.getByRole("link", { name: "前の版" }).getAttribute("href")).toBe("er-1_0_21.html#view=full&y=120");
  });

  it("スクロールしている間は、止まるまで # を書かない", () => {
    vi.useFakeTimers();
    const view = renderAt("#view=full");
    view.scrollTop = 120;
    fireEvent.scroll(view);
    act(() => {
      vi.advanceTimersByTime(whileScrolling);
    });
    expect(globalThis.location.hash).toBe("#view=full");
  });
});
