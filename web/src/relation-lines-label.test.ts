import { describe, expect, it } from "vitest";

import { column, table } from "./diagram-fixture";
import { boxWidth, layoutDiff } from "./diff-layout";
import { routeLines } from "./relation-lines";
import { relations } from "./relations";

describe("routeLines の読み上げの名前", () => {
  it("列は Go の書いた名前で出し、「.」のある列の名前とテーブルの名前が混ざらない", () => {
    const c = table("c", {
      status: "added",
      columns: [column("id", "bigint", { primaryKey: true, inKeys: true }), column("p.id", "bigint", { inKeys: true })],
      foreignKeys: [
        {
          key: "",
          columns: ["p.id"],
          columnLabels: ['"p.id"'],
          table: "public.p",
          referencedColumns: ["a.b"],
          referencedColumnLabels: ['"a.b"'],
          referencing: "many",
          referenced: "one",
          dropped: false,
          inFull: true,
          state: "confirmed",
          detail: null,
        },
      ],
    });
    const p = table("p", {
      status: "neighbor",
      columns: [column("a.b", "bigint", { primaryKey: true, inKeys: true })],
    });
    const tables = [c, p];

    const got = routeLines(relations(tables), layoutDiff(tables).boxes, boxWidth).map((l) => l.label);

    expect(got).toStrictEqual(['c."p.id" から p."a.b" へ、確認済み、N:1・必須']);
  });
});
