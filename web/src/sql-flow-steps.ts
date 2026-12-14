// SQL の動きの段階を、画面で順に進む 1 本の並びにする。CTE と腕（部分）の段階を、書いた順に本体の段階の前に置く。
// 段階の番号・# の stage・再生は、この並びの通し番号で数える。
import type { SqlFlow, SqlPart, SqlSource, Stage } from "./sql-flow-data";

// Step は、並びの段階 1 つ。sources と parts は、その段階を持つ SELECT（本体か部分）の FROM の項目と部分。
// group は、その SELECT の呼び名（「WITH recent」「2 つ目の SELECT」など）。部分の無い SQL の本体では空。
// ending は、部分の最後の段階なら、その部分の呼び名（行は SQL の結果ではなく部分の結果）。ほかでは空。
export type Step = { stage: Stage; sources: SqlSource[]; parts: SqlPart[]; group: string; ending: string };

// armNumber は、parts の index 番目の腕が、何番目の腕か（1 から）。
export function armNumber(parts: SqlPart[], index: number): number {
  return parts.slice(0, index + 1).filter((p) => p.kind === "arm").length;
}

// partLabel は、部分の呼び名。CTE は「WITH <名前>」、腕は「<n> つ目の SELECT」。
export function partLabel(parts: SqlPart[], index: number): string {
  const part = parts[index];
  if (part === undefined) {
    return "?";
  }
  return part.kind === "cte" ? `WITH ${part.name}` : `${armNumber(parts, index)} つ目の SELECT`;
}

function blockSteps(part: SqlPart, label: string, group: string): Step[] {
  const inner = part.parts.flatMap((p, i) => {
    const name = partLabel(part.parts, i);
    return blockSteps(p, name, `${group} › ${name}`);
  });
  const last = part.stages.length - 1;
  const own = part.stages.map((stage, i) => ({
    stage,
    sources: part.sources,
    parts: part.parts,
    group,
    ending: i === last ? label : "",
  }));
  return [...inner, ...own];
}

// flowSteps は、SQL の動きの段階を、部分の段階を先にした 1 本の並びにする。部分があれば、本体の段階の呼び名を「本体」にする。
export function flowSteps(flow: SqlFlow): Step[] {
  const inner = flow.parts.flatMap((part, i) => {
    const label = partLabel(flow.parts, i);
    return blockSteps(part, label, label);
  });
  const group = flow.parts.length > 0 ? "本体" : "";
  const own = flow.stages.map((stage) => ({ stage, sources: flow.sources, parts: flow.parts, group, ending: "" }));
  return [...inner, ...own];
}
