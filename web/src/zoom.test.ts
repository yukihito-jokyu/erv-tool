import { describe, expect, it } from "vitest";

import { canZoomIn, canZoomOut, fitZoom, keepAnchor, maxZoom, minZoom, zoomIn, zoomOut } from "./zoom";

describe("zoomIn・zoomOut", () => {
  it.each([
    { scale: 1, inTo: 1.1, outTo: 0.9 },
    { scale: 0.25, inTo: 0.33, outTo: 0.25 },
    { scale: 2, inTo: 2, outTo: 1.75 },
    // 全体を表示で段の間の倍率になったら、次の段へ進む
    { scale: 0.73, inTo: 0.8, outTo: 0.67 },
    { scale: 0.2, inTo: 0.25, outTo: 0.25 },
  ])("$scale から拡大で $inTo、縮小で $outTo", ({ scale, inTo, outTo }) => {
    expect(zoomIn(scale)).toBe(inTo);
    expect(zoomOut(scale)).toBe(outTo);
  });

  it("下限と上限でそれ以上は動かせない", () => {
    expect(canZoomOut(minZoom)).toBe(false);
    expect(canZoomIn(minZoom)).toBe(true);
    expect(canZoomIn(maxZoom)).toBe(false);
    expect(canZoomOut(maxZoom)).toBe(true);
  });
});

describe("fitZoom", () => {
  it.each([
    { name: "横が収まらない", view: { width: 600, height: 800 }, content: { width: 1200, height: 400 }, want: 0.5 },
    { name: "縦が収まらない", view: { width: 800, height: 300 }, content: { width: 400, height: 1000 }, want: 0.3 },
    {
      name: "割り切れない倍率は切り捨てて収める",
      view: { width: 700, height: 900 },
      content: { width: 960, height: 400 },
      want: 0.72,
    },
    {
      name: "ちょうど収まる倍率は、浮動小数の誤差で 1% 下げない",
      view: { width: 464, height: 780 },
      content: { width: 800, height: 1244 },
      want: 0.58,
    },
    {
      name: "わずかに足りない倍率は切り捨てる",
      view: { width: 463, height: 780 },
      content: { width: 800, height: 1244 },
      want: 0.57,
    },
    {
      name: "小さい図は 100% より大きくしない",
      view: { width: 1000, height: 800 },
      content: { width: 300, height: 200 },
      want: 1,
    },
    {
      name: "とても大きい図は下限で止める",
      view: { width: 400, height: 300 },
      content: { width: 8000, height: 8000 },
      want: minZoom,
    },
    {
      name: "表示の場所が測れないときは 100%",
      view: { width: 0, height: 0 },
      content: { width: 800, height: 600 },
      want: 1,
    },
  ])("$name", ({ view, content, want }) => {
    expect(fitZoom(view, content)).toBe(want);
  });
});

describe("keepAnchor", () => {
  it.each([
    { name: "拡大", scroll: 100, anchor: 200, from: 1, to: 2, want: 400 },
    { name: "縮小", scroll: 400, anchor: 200, from: 2, to: 1, want: 100 },
    { name: "負にはしない", scroll: 0, anchor: 200, from: 1, to: 0.5, want: 0 },
  ])("$name：倍率を変えても、anchor の点に同じ所が来るスクロールの位置", ({ scroll, anchor, from, to, want }) => {
    expect(keepAnchor(scroll, anchor, from, to)).toBe(want);
  });
});
