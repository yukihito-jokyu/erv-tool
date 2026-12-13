import { afterEach, describe, expect, it } from "vitest";

import type { Extension, Stage } from "./evidence";
import { circled, drawOverlay, evidencePath, overlayFor, parseRound } from "./evidence";

describe("evidencePath", () => {
  it.each([
    { name: "実装後", p: { round: 0, stage: "impl", seq: 1, scene: "er", ext: "png" }, want: "0/impl-1-er.png" },
    {
      name: "修正前の動画",
      p: { round: 1, stage: "before", seq: 2, scene: "version-step", ext: "mp4" },
      want: "1/before-2-version-step.mp4",
    },
    {
      name: "修正後の GIF",
      p: { round: 2, stage: "after", seq: 12, scene: "er-diff-only", ext: "gif" },
      want: "2/after-12-er-diff-only.gif",
    },
  ] as const)("$name のパスを組む", ({ p, want }) => {
    expect(evidencePath(p)).toBe(want);
  });

  const ok = { round: 0, stage: "impl" as Stage, seq: 1, scene: "er", ext: "png" as Extension };
  it.each([
    { name: "回が負", p: { ...ok, round: -1 } },
    { name: "回が小数", p: { ...ok, round: 0.5 } },
    { name: "回が 100", p: { ...ok, round: 100 } },
    { name: "通し番号が 0", p: { ...ok, seq: 0 } },
    { name: "場面に大文字", p: { ...ok, scene: "Er" } },
    { name: "場面に日本語", p: { ...ok, scene: "差分" } },
    { name: "場面が - で始まる", p: { ...ok, scene: "-er" } },
    { name: "場面に / がある", p: { ...ok, scene: "er/../x" } },
    { name: "知らない時点", p: { ...ok, stage: "review" as Stage } },
    { name: "知らない拡張子", p: { ...ok, ext: "webm" as Extension } },
  ])("$name なら投げる", ({ p }) => {
    expect(() => evidencePath(p)).toThrow(/^evidence: /u);
  });
});

describe("parseRound", () => {
  it.each([
    { text: "0", want: 0 },
    { text: "7", want: 7 },
    { text: "99", want: 99 },
  ])("$text は $want", ({ text, want }) => {
    expect(parseRound(text)).toBe(want);
  });

  it.each([
    { name: "空", text: "" },
    { name: "空白だけ", text: " " },
    { name: "前後に空白", text: " 1 " },
    { name: "100", text: "100" },
    { name: "負", text: "-1" },
    { name: "小数", text: "1.5" },
    { name: "指数", text: "1e1" },
    { name: "16 進", text: "0x1" },
    { name: "0 で始まる", text: "01" },
    { name: "全角の数字", text: "１" },
  ])("$name なら投げる", ({ text }) => {
    expect(() => parseRound(text)).toThrow(/^evidence: /u);
  });
});

describe("circled", () => {
  it.each([
    { n: 1, want: "①" },
    { n: 2, want: "②" },
    { n: 20, want: "⑳" },
  ])("$n は $want", ({ n, want }) => {
    expect(circled(n)).toBe(want);
  });

  it.each([{ n: 0 }, { n: 21 }, { n: 1.5 }])("$n は投げる", ({ n }) => {
    expect(() => circled(n)).toThrow(/^evidence: /u);
  });
});

function px(v: string | undefined) {
  return Number(v?.replace(/px$/u, ""));
}

function badge() {
  return document.querySelector<HTMLElement>("[data-evidence-badge]");
}

describe("drawOverlay", () => {
  afterEach(() => {
    document.body.replaceChildren();
  });

  it.each([
    { stage: "impl", label: "実装後", color: "rgb(29, 78, 216)" },
    { stage: "before", label: "修正前", color: "rgb(185, 28, 28)" },
    { stage: "after", label: "修正後", color: "rgb(21, 128, 61)" },
  ] as const)("$stage の札は $label を白い太字で書く", ({ stage, label, color }) => {
    drawOverlay(overlayFor(stage, "top-right", []));
    const b = badge();
    expect(b?.textContent).toBe(label);
    expect(b?.style.backgroundColor).toBe(color);
    expect(b?.style.color).toBe("rgb(255, 255, 255)");
    expect(b?.style.fontWeight).toBe("700");
  });

  it.each([
    { corner: "top-right", want: { top: "12px", right: "12px" } },
    { corner: "top-left", want: { top: "12px", left: "12px" } },
    { corner: "bottom-right", want: { bottom: "12px", right: "12px" } },
    { corner: "bottom-left", want: { bottom: "12px", left: "12px" } },
  ] as const)("札を $corner に置く", ({ corner, want }) => {
    drawOverlay(overlayFor("impl", corner, []));
    const s = badge()?.style;
    for (const [k, v] of Object.entries(want)) {
      expect(s?.getPropertyValue(k)).toBe(v);
    }
  });

  it("ヘッダがあれば、上の隅の札はヘッダの下に置く", () => {
    const header = document.createElement("header");
    header.getBoundingClientRect = () => DOMRect.fromRect({ x: 0, y: 0, width: 1280, height: 64 });
    document.body.append(header);
    drawOverlay(overlayFor("impl", "top-right", []));
    expect(badge()?.style.top).toBe("76px");
  });

  it.each([
    { corner: "top-right", want: { top: "12px" } },
    { corner: "bottom-left", want: { bottom: "12px" } },
  ] as const)("下へスクロールしてヘッダが画面の上へ出ていても、$corner の札を画面の中に置く", ({ corner, want }) => {
    const header = document.createElement("header");
    header.getBoundingClientRect = () => DOMRect.fromRect({ x: 0, y: -136, width: 1280, height: 64 });
    document.body.append(header);
    drawOverlay(overlayFor("impl", corner, []));
    const s = badge()?.style;
    for (const [k, v] of Object.entries(want)) {
      expect(s?.getPropertyValue(k)).toBe(v);
    }
  });

  it("枠を順に①②と番号を振って描く", () => {
    drawOverlay(
      overlayFor("before", "top-right", [
        { x: 10, y: 20, width: 100, height: 40 },
        { x: 200, y: 300, width: 50, height: 50 },
      ]),
    );
    expect(document.body.textContent).toContain("①");
    expect(document.body.textContent).toContain("②");
    expect(document.body.textContent).not.toContain("③");
  });

  const edge = 4;
  it.each([
    {
      name: "右下の隅",
      rect: { x: window.innerWidth - edge, y: window.innerHeight - edge, width: edge, height: edge },
    },
    { name: "左上の隅", rect: { x: 0, y: 0, width: edge, height: edge } },
  ])("$name の枠でも、番号の丸を画面の中に収める", ({ rect }) => {
    drawOverlay(overlayFor("before", "top-right", [rect]));
    const s = [...document.querySelectorAll<HTMLElement>("#erv-evidence-overlay span")].find(
      (e) => e.textContent === "①",
    )?.style;
    expect(px(s?.left)).toBeGreaterThanOrEqual(0);
    expect(px(s?.top)).toBeGreaterThanOrEqual(0);
    expect(px(s?.left) + px(s?.width)).toBeLessThanOrEqual(window.innerWidth);
    expect(px(s?.top) + px(s?.height)).toBeLessThanOrEqual(window.innerHeight);
  });

  it("描き直すと前の札と枠を消す", () => {
    drawOverlay(overlayFor("impl", "top-right", [{ x: 0, y: 0, width: 1, height: 1 }]));
    drawOverlay(overlayFor("after", "top-right", []));
    expect(document.querySelectorAll("[data-evidence-badge]")).toHaveLength(1);
    expect(badge()?.textContent).toBe("修正後");
    expect(document.body.textContent).not.toContain("①");
  });
});
