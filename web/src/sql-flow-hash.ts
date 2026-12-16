// SQL の動きの画面で見ている SQL と段階。URL の # に「flow=<何番目の SQL>&stage=<何番目の段階>」（どちらも 1 から）で載せ、
// 開き直しても、リンクを渡しても同じ段階を見せる。最初の SQL の最初の段階では # を付けない。

export type FlowPosition = { flow: number; stage: number };

function readIndex(text: string | null): number {
  if (text === null || !/^[1-9]\d{0,5}$/u.test(text)) {
    return 0;
  }
  return Number(text) - 1;
}

// readFlowPosition は、# から見ている SQL と段階（0 から）を読む。stageCounts は SQL ごとの段階の数で、外れた値は最初にする。
export function readFlowPosition(hash: string, stageCounts: number[]): FlowPosition {
  const params = new URLSearchParams(hash.replace(/^#/u, ""));
  const flow = readIndex(params.get("flow"));
  if (flow >= stageCounts.length) {
    return { flow: 0, stage: 0 };
  }
  const stage = readIndex(params.get("stage"));
  return { flow, stage: stage < (stageCounts[flow] ?? 0) ? stage : 0 };
}

// flowHash は、見ている位置を # にする。最初の SQL の最初の段階なら空。
export function flowHash(position: FlowPosition): string {
  const params = new URLSearchParams();
  if (position.flow > 0) {
    params.set("flow", String(position.flow + 1));
  }
  if (position.stage > 0) {
    params.set("stage", String(position.stage + 1));
  }
  const text = params.toString();
  return text === "" ? "" : `#${text}`;
}
