import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { VersionItem } from "./page-data";
import { VersionList } from "./version-list";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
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

// rect は、横に並んだ i 番目の版の、一覧の左の端からの場所
function rect(left: number, width: number): DOMRect {
  return { left, width, right: left + width, top: 0, bottom: 0, height: 0, x: left, y: 0, toJSON: () => ({}) };
}

describe("版の一覧を横 1 列に並べる狭い幅（#23）", () => {
  it("開いている版が一覧の真ん中に来るよう、一覧を横にスクロールする", () => {
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function measure(this: HTMLElement) {
      if (this.tagName === "OL") {
        return rect(0, listWidth);
      }
      return rect(indexOf(this) * itemWidth, itemWidth);
    });
    render(<VersionList versions={versions} current={`1_0_${at}`} />);
    const list = screen.getByRole("list");
    // 6 番目の版は 840px から 980px。真ん中の 910px を、幅 400px の一覧の真ん中の 200px に合わせる
    expect(list.scrollLeft).toBe(at * itemWidth + itemWidth / half - listWidth / half);
  });
});
