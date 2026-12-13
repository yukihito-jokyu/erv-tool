import { describe, expect, it } from "vitest";

import type { ViewState } from "./view-state";
import { readViewState, viewHash, withView } from "./view-state";

describe("表示の切り替えを URL の # に載せる", () => {
  it.each<{ hash: string; want: ViewState }>([
    { hash: "", want: { view: "diff", columns: "keys" } },
    { hash: "#view=full", want: { view: "full", columns: "keys" } },
    { hash: "view=full&columns=all", want: { view: "full", columns: "all" } },
    { hash: "#view=other&columns=none", want: { view: "diff", columns: "keys" } },
  ])("$hash を読む", ({ hash, want }) => {
    expect(readViewState(hash)).toStrictEqual(want);
  });

  it.each<{ state: ViewState; want: string }>([
    { state: { view: "diff", columns: "keys" }, want: "" },
    { state: { view: "full", columns: "keys" }, want: "#view=full" },
    { state: { view: "full", columns: "all" }, want: "#view=full&columns=all" },
  ])("$want に書き、読み直すと同じになる", ({ state, want }) => {
    expect(viewHash(state)).toBe(want);
    expect(readViewState(viewHash(state))).toStrictEqual(state);
  });

  it("リンクの # を、今の表示に置き換える", () => {
    expect(withView("er-1.0.22.html#view=full", { view: "diff", columns: "keys" })).toBe("er-1.0.22.html");
    expect(withView("er-1.0.22.html", { view: "full", columns: "all" })).toBe("er-1.0.22.html#view=full&columns=all");
  });
});
