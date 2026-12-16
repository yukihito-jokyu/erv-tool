// 画面の画像と動画の証跡の形（#25）。札の色、置き場所のパス、枠の連番を決める。
// drawOverlay はブラウザの中で動かすので、外の名前を使わずに閉じた関数にする。

export const stages = {
  impl: { label: "実装後", color: "#1d4ed8" },
  before: { label: "修正前", color: "#b91c1c" },
  after: { label: "修正後", color: "#15803d" },
} as const;

export type Stage = keyof typeof stages;

export const extensions = ["png", "gif", "mp4"] as const;

export type Extension = (typeof extensions)[number];

export type Corner = "top-right" | "top-left" | "bottom-right" | "bottom-left";

const maxRound = 99;
const maxSeq = 99;
const maxMark = 20;
const circledOne = 0x24_60;

export function isStage(value: string): value is Stage {
  return Object.hasOwn(stages, value);
}

// <見直しの回>/<時点>-<通し番号>-<場面>.<拡張子>。修正前と修正後は、同じ回のフォルダに同じ番号と場面で並ぶ
export function evidencePath(p: { round: number; stage: Stage; seq: number; scene: string; ext: Extension }): string {
  if (!Number.isInteger(p.round) || p.round < 0 || p.round > maxRound) {
    throw new Error(`evidence: round must be an integer from 0 to ${maxRound}: ${p.round}`);
  }
  if (!Number.isInteger(p.seq) || p.seq < 1 || p.seq > maxSeq) {
    throw new Error(`evidence: seq must be an integer from 1 to ${maxSeq}: ${p.seq}`);
  }
  if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/u.test(p.scene)) {
    throw new Error(`evidence: scene must be lowercase letters, digits and single hyphens: ${p.scene}`);
  }
  if (!isStage(p.stage)) {
    throw new Error(`evidence: unknown stage: ${String(p.stage)}`);
  }
  if (!extensions.includes(p.ext)) {
    throw new Error(`evidence: unknown extension: ${String(p.ext)}`);
  }
  return `${p.round}/${p.stage}-${p.seq}-${p.scene}.${p.ext}`;
}

// 命令の引数の回。Number は空白を 0 と読むため、0 で始まらない 0〜99 の数字だけを受ける
export function parseRound(text: string): number {
  if (!/^(?:0|[1-9][0-9]?)$/u.test(text)) {
    throw new Error(`evidence: round must be an integer from 0 to ${maxRound}: ${JSON.stringify(text)}`);
  }
  return Number(text);
}

// 枠の連番。文で「画像の②」と指せるよう、丸数字にする
export function circled(n: number): string {
  if (!Number.isInteger(n) || n < 1 || n > maxMark) {
    throw new Error(`evidence: mark number must be an integer from 1 to ${maxMark}: ${n}`);
  }
  return String.fromCodePoint(circledOne + n - 1);
}

export type Rect = { x: number; y: number; width: number; height: number };

export type Overlay = {
  label: string;
  color: string;
  corner: Corner;
  marks: Array<Rect & { text: string }>;
};

export function overlayFor(stage: Stage, corner: Corner, rects: Rect[]): Overlay {
  return {
    label: stages[stage].label,
    color: stages[stage].color,
    corner,
    marks: rects.map((r, i) => ({ ...r, text: circled(i + 1) })),
  };
}

// 札と枠を、画面の上に固定した層として描く。上の隅は、ページのヘッダが見えていればその下に置く（ヘッダのボタンを隠さない）。
// ヘッダは通常のフローなので、下へスクロールすると下端が負になる。そのときは画面の上端から測る
export function drawOverlay(o: Overlay): void {
  const id = "erv-evidence-overlay";
  const gap = 12;
  const pad = 4;
  const half = 13;
  const chip = half + half;
  document.querySelector(`#${id}`)?.remove();
  const layer = document.createElement("div");
  layer.id = id;
  layer.style.cssText = "position:fixed;inset:0;pointer-events:none;z-index:2147483647";

  for (const m of o.marks) {
    const frame = document.createElement("div");
    frame.style.cssText = `position:fixed;left:${m.x - pad}px;top:${m.y - pad}px;width:${m.width + pad + pad}px;height:${m.height + pad + pad}px;box-sizing:border-box;border:3px solid #dc2626;border-radius:6px`;
    const num = document.createElement("span");
    num.textContent = m.text;
    num.style.cssText = `position:fixed;left:${Math.min(Math.max(0, m.x - pad - half), innerWidth - chip)}px;top:${Math.min(Math.max(0, m.y - pad - half), innerHeight - chip)}px;width:${chip}px;height:${chip}px;border-radius:50%;background:#fff;color:#dc2626;font-weight:700;font-size:${chip}px;line-height:1;text-align:center`;
    layer.append(frame, num);
  }

  const badge = document.createElement("div");
  badge.dataset.evidenceBadge = "";
  badge.textContent = o.label;
  const header = Math.max(0, document.querySelector("header")?.getBoundingClientRect().bottom ?? 0);
  const [vertical, horizontal] = o.corner.split("-");
  const v = vertical === "top" ? `top:${header + gap}px` : `bottom:${gap}px`;
  const h = horizontal === "right" ? `right:${gap}px` : `left:${gap}px`;
  badge.style.cssText = `position:fixed;${v};${h};padding:6px 14px;background:${o.color};color:#fff;font-weight:700;font-size:18px;line-height:1.4`;
  layer.append(badge);

  document.body.append(layer);
}
