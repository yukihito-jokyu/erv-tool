import { describe, expect, it } from "vitest";

import type { ViewState } from "./view-state";
import { readViewState, viewHash, withView } from "./view-state";

describe("表示の切り替えを URL の # に載せる", () => {
  it.each<{ hash: string; want: ViewState }>([
    { hash: "", want: { view: "diff", columns: "keys", tenants: false } },
    { hash: "#view=full", want: { view: "full", columns: "keys", tenants: false } },
    { hash: "view=full&columns=all", want: { view: "full", columns: "all", tenants: false } },
    { hash: "#tenants=shown", want: { view: "diff", columns: "keys", tenants: true } },
    { hash: "#view=other&columns=none&tenants=1", want: { view: "diff", columns: "keys", tenants: false } },
  ])("$hash を読む", ({ hash, want }) => {
    expect(readViewState(hash)).toStrictEqual(want);
  });

  it.each<{ state: ViewState; want: string }>([
    { state: { view: "diff", columns: "keys", tenants: false }, want: "" },
    { state: { view: "full", columns: "keys", tenants: false }, want: "#view=full" },
    { state: { view: "full", columns: "all", tenants: false }, want: "#view=full&columns=all" },
    { state: { view: "full", columns: "all", tenants: true }, want: "#view=full&columns=all&tenants=shown" },
  ])("$want に書き、読み直すと同じになる", ({ state, want }) => {
    expect(viewHash(state)).toBe(want);
    expect(readViewState(viewHash(state))).toStrictEqual(state);
  });

  it("リンクの # を、今の表示に置き換える", () => {
    expect(withView("er-1.0.22.html#view=full", { view: "diff", columns: "keys", tenants: false })).toBe(
      "er-1.0.22.html",
    );
    expect(withView("er-1.0.22.html", { view: "diff", columns: "keys", tenants: true })).toBe(
      "er-1.0.22.html#tenants=shown",
    );
  });
});
