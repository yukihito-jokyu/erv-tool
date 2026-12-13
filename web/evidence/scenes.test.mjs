import { describe, expect, it } from "vitest";

import { scenes } from "./scenes.mjs";

function siteOf(versions) {
  let at = versions - 1;
  const shown = [at];
  const links = {
    前の版: { present: () => at > 0, step: -1 },
    次の版: { present: () => at < versions - 1, step: 1 },
  };
  const page = {
    getByRole(role, { name }) {
      const link = links[name];
      const present = () => role === "link" && link.present();
      return {
        count: () => Promise.resolve(present() ? 1 : 0),
        click: () => {
          if (!present()) {
            return Promise.reject(new Error(`no ${role} "${name}" at version ${at}`));
          }
          at += link.step;
          shown.push(at);
          return Promise.resolve();
        },
      };
    },
  };
  return { page, shown };
}

const pause = () => Promise.resolve();

describe("version-step", () => {
  it.each([
    { versions: 5, want: "4 3 2 3 4" },
    { versions: 3, want: "2 1 0 1 2" },
    { versions: 2, want: "1 0 1" },
  ])("版が $versions つなら $want の順に移る", async ({ versions, want }) => {
    const { page, shown } = siteOf(versions);
    await scenes["version-step"].act(page, pause);
    expect(shown.join(" ")).toBe(want);
  });

  it("版が 1 つなら、移れないことを書いて投げる", async () => {
    const { page } = siteOf(1);
    await expect(scenes["version-step"].act(page, pause)).rejects.toThrow(/^capture: version-step /u);
  });
});

function listOf(versions) {
  const clicked = [];
  const page = {
    getByRole: () => ({
      getByRole: () => ({
        count: () => Promise.resolve(versions),
        nth: (at) => ({
          click: () => {
            clicked.push(at);
            return Promise.resolve();
          },
        }),
      }),
    }),
  };
  return { page, clicked };
}

describe("version-list-step", () => {
  it.each([
    { versions: 5, want: "0 2 4" },
    { versions: 3, want: "0 1 2" },
    { versions: 2, want: "0 1" },
  ])("版が $versions つなら $want の順に押す", async ({ versions, want }) => {
    const { page, clicked } = listOf(versions);
    await scenes["version-list-step"].act(page, pause);
    expect(clicked.join(" ")).toBe(want);
  });

  it("版が 1 つなら、押せないことを書いて投げる", async () => {
    const { page } = listOf(1);
    await expect(scenes["version-list-step"].act(page, pause)).rejects.toThrow(/^capture: version-list-step /u);
  });
});
