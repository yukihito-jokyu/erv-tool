import { describe, expect, it } from "vitest";

import type { ViewState } from "./view-state";
import { readViewState, viewHash, withView } from "./view-state";

const home = { scale: 1, left: 0, top: 0 };

describe("表示の切り替えを URL の # に載せる", () => {
  it.each<{ hash: string; want: ViewState }>([
    { hash: "", want: { view: "diff", columns: "keys", zoom: home } },
    { hash: "#view=full", want: { view: "full", columns: "keys", zoom: home } },
    { hash: "view=full&columns=all", want: { view: "full", columns: "all", zoom: home } },
    { hash: "#view=other&columns=none", want: { view: "diff", columns: "keys", zoom: home } },
    // 全体の図の倍率（%）とスクロールの位置（#23）
    {
      hash: "#view=full&zoom=67&x=120&y=300",
      want: { view: "full", columns: "keys", zoom: { scale: 0.67, left: 120, top: 300 } },
    },
    // 段の間の倍率（全体を表示）も読む。範囲の外・数でない・負の値は既定にする
    { hash: "#view=full&zoom=73", want: { view: "full", columns: "keys", zoom: { scale: 0.73, left: 0, top: 0 } } },
    { hash: "#view=full&zoom=500&x=-3&y=1e9", want: { view: "full", columns: "keys", zoom: home } },
    { hash: "#view=full&zoom=abc&x=1.5", want: { view: "full", columns: "keys", zoom: home } },
    // 差分のみでは倍率を読まない
    { hash: "#zoom=50&x=10", want: { view: "diff", columns: "keys", zoom: home } },
  ])("$hash を読む", ({ hash, want }) => {
    expect(readViewState(hash)).toStrictEqual(want);
  });

  it.each<{ state: ViewState; want: string }>([
    { state: { view: "diff", columns: "keys", zoom: home }, want: "" },
    { state: { view: "full", columns: "keys", zoom: home }, want: "#view=full" },
    { state: { view: "full", columns: "all", zoom: home }, want: "#view=full&columns=all" },
    {
      state: { view: "full", columns: "keys", zoom: { scale: 0.5, left: 40, top: 0 } },
      want: "#view=full&zoom=50&x=40",
    },
  ])("$want に書き、読み直すと同じになる", ({ state, want }) => {
    expect(viewHash(state)).toBe(want);
    expect(readViewState(viewHash(state))).toStrictEqual(state);
  });

  it("差分のみでは、倍率とスクロールの位置を書かない", () => {
    expect(viewHash({ view: "diff", columns: "keys", zoom: { scale: 0.5, left: 40, top: 10 } })).toBe("");
  });

  it("リンクの # を、今の表示に置き換える", () => {
    expect(withView("er-1.0.22.html#view=full", { view: "diff", columns: "keys", zoom: home })).toBe("er-1.0.22.html");
    expect(withView("er-1.0.22.html", { view: "full", columns: "all", zoom: home })).toBe(
      "er-1.0.22.html#view=full&columns=all",
    );
  });
});
