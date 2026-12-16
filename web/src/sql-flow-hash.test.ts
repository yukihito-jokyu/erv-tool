import { describe, expect, it } from "vitest";

import { flowHash, readFlowPosition } from "./sql-flow-hash";

// stageCounts は、段階が 6 つの SQL と 2 つの SQL。
const designStages = 6;
const otherStages = 2;
const stageCounts = [designStages, otherStages];

describe("readFlowPosition と flowHash", () => {
  const cases: Array<{ hash: string; want: { flow: number; stage: number } }> = [
    { hash: "", want: { flow: 0, stage: 0 } },
    { hash: "#stage=3", want: { flow: 0, stage: 2 } },
    { hash: "#flow=2&stage=2", want: { flow: 1, stage: 1 } },
    { hash: "#flow=3", want: { flow: 0, stage: 0 } },
    { hash: "#stage=7", want: { flow: 0, stage: 0 } },
    { hash: "#stage=0", want: { flow: 0, stage: 0 } },
  ];

  it.each(cases)("$hash を読む", ({ hash, want }) => {
    expect(readFlowPosition(hash, stageCounts)).toStrictEqual(want);
  });

  it("最初の SQL の最初の段階では # を付けない", () => {
    expect(flowHash({ flow: 0, stage: 0 })).toBe("");
    expect(flowHash({ flow: 1, stage: 2 })).toBe("#flow=2&stage=3");
  });
});
