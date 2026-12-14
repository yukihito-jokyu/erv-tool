import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { VersionItem } from "./page-data";
import { VersionList } from "./version-list";

afterEach(() => {
  cleanup();
  Reflect.deleteProperty(document, "fonts");
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const itemWidth = 140;
const listWidth = 400;
const at = 6;
const half = 2;

const versions: VersionItem[] = Array.from({ length: 10 }, (_, i) => ({
  version: `1_0_${i}`,
  href: `er-1_0_${i}.html`,
  summary: { schema: "others", tables: 0, data: "" },
}));

function indexOf(link: HTMLElement): number {
  return versions.findIndex((v) => link.getAttribute("href") === v.href);
}

function rect(left: number, width: number): DOMRect {
  return { left, width, right: left + width, top: 0, bottom: 0, height: 0, x: left, y: 0, toJSON: () => ({}) };
}

const centered = at * itemWidth + itemWidth / half - listWidth / half;

function measureStrip() {
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function measure(this: HTMLElement) {
    if (this.tagName === "OL") {
      return rect(0, listWidth);
    }
    return rect(indexOf(this) * itemWidth, itemWidth);
  });
}

// resizeObserver は、ResizeObserver の代わり。返す関数で、一覧の大きさが変わったことを知らせる
function resizeObserver() {
  const observers: FakeResizeObserver[] = [];
  class FakeResizeObserver {
    readonly callback: ResizeObserverCallback;
    readonly observe = vi.fn();
    readonly unobserve = vi.fn();
    readonly disconnect = vi.fn();
    constructor(callback: ResizeObserverCallback) {
      this.callback = callback;
      observers.push(this);
    }
  }
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
  return () => {
    for (const observer of observers) {
      observer.callback([], observer);
    }
  };
}

// overflow は、一覧の中身の幅を決める。横 1 列に並ぶと、中身が一覧より広くなる
function overflow(list: HTMLElement, wide: boolean) {
  Object.defineProperty(list, "clientWidth", { configurable: true, value: listWidth });
  Object.defineProperty(list, "scrollWidth", {
    configurable: true,
    value: wide ? versions.length * itemWidth : listWidth,
  });
}

// measureScrolledStrip は、一覧のスクロールの位置を引いた場所を返す。fonts.width は、字の形が読み込まれた後の版の幅
function measureScrolledStrip(list: () => HTMLElement | null, width: () => number) {
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function measure(this: HTMLElement) {
    if (this.tagName === "OL") {
      return rect(0, listWidth);
    }
    return rect(indexOf(this) * width() - (list()?.scrollLeft ?? 0), width());
  });
}

// fontsLoading は、document.fonts の代わり。返す関数で、字の形が読み込まれたことを知らせる
function fontsLoading() {
  let loaded = () => {};
  const ready = new Promise<void>((resolve) => {
    loaded = resolve;
  });
  Object.defineProperty(document, "fonts", { configurable: true, value: { ready } });
  return async () => {
    loaded();
    await act(async () => {
      await ready;
    });
  };
}

const loadedItemWidth = 160;

function centeredAt(width: number): number {
  return at * width + width / half - listWidth / half;
}

describe("版の一覧を横 1 列に並べる狭い幅（#23）", () => {
  it("開いている版が一覧の真ん中に来るよう、一覧を横にスクロールする", () => {
    measureStrip();
    render(<VersionList versions={versions} current={`1_0_${at}`} />);
    const list = screen.getByRole("list");
    expect(list.scrollLeft).toBe(centered);
  });

  it("縦に並べる幅から横 1 列に変わったときも、開いている版を真ん中に寄せる", () => {
    const resize = resizeObserver();
    render(<VersionList versions={versions} current={`1_0_${at}`} />);
    const list = screen.getByRole("list");
    overflow(list, false);
    list.scrollLeft = 0;
    act(resize);
    measureStrip();
    overflow(list, true);
    act(resize);
    expect(list.scrollLeft).toBe(centered);
  });

  it("横 1 列のまま大きさが変わっても、利用者が動かした位置を変えない", () => {
    const resize = resizeObserver();
    measureStrip();
    render(<VersionList versions={versions} current={`1_0_${at}`} />);
    const list = screen.getByRole("list");
    overflow(list, true);
    act(resize);
    list.scrollLeft = 0;
    act(resize);
    expect(list.scrollLeft).toBe(0);
  });

  it("字の形が読み込まれて版の幅が変わったら、開いている版を真ん中に寄せ直す", async () => {
    const loaded = fontsLoading();
    let width = itemWidth;
    measureScrolledStrip(
      () => document.querySelector("ol"),
      () => width,
    );
    render(<VersionList versions={versions} current={`1_0_${at}`} />);
    const list = screen.getByRole("list");
    expect(list.scrollLeft).toBe(centeredAt(itemWidth));
    width = loadedItemWidth;
    await loaded();
    expect(list.scrollLeft).toBe(centeredAt(loadedItemWidth));
  });

  it("字の形が読み込まれる前に利用者が一覧を動かしていたら、その位置を変えない", async () => {
    const loaded = fontsLoading();
    let width = itemWidth;
    measureScrolledStrip(
      () => document.querySelector("ol"),
      () => width,
    );
    render(<VersionList versions={versions} current={`1_0_${at}`} />);
    const list = screen.getByRole("list");
    list.scrollLeft = 0;
    width = loadedItemWidth;
    await loaded();
    expect(list.scrollLeft).toBe(0);
  });
});
