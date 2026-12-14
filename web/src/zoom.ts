// ER 図の拡大・縮小の倍率（#23）。倍率は 1 が等倍で、拡大と縮小は zoomLevels の段を 1 つずつ移る。

export type Size = { width: number; height: number };

// Zoom は、図の倍率と、スクロールの位置（左上からの px）
export type Zoom = { scale: number; left: number; top: number };

export const homeZoom: Zoom = { scale: 1, left: 0, top: 0 };

// 段は、ブラウザの拡大の段に近い 25% から 200% まで
const zoomSteps = {
  "25%": 0.25,
  "33%": 0.33,
  "50%": 0.5,
  "67%": 0.67,
  "80%": 0.8,
  "90%": 0.9,
  "100%": 1,
  "110%": 1.1,
  "125%": 1.25,
  "150%": 1.5,
  "175%": 1.75,
  "200%": 2,
};
const zoomLevels = Object.values(zoomSteps);

export const minZoom = zoomSteps["25%"];
export const maxZoom = zoomSteps["200%"];

// 全体を表示で段の間の倍率になっても、浮動小数の誤差で同じ段に留まらないよう、この差までは同じ倍率とみなす
const epsilon = 0.001;
const hundred = 100;

export function zoomIn(scale: number): number {
  return zoomLevels.find((level) => level > scale + epsilon) ?? maxZoom;
}

export function zoomOut(scale: number): number {
  return zoomLevels.findLast((level) => level < scale - epsilon) ?? minZoom;
}

export function canZoomIn(scale: number): boolean {
  return scale < maxZoom - epsilon;
}

export function canZoomOut(scale: number): boolean {
  return scale > minZoom + epsilon;
}

// fitZoom は、content の全体が view に収まる倍率。100% より大きくはせず、minZoom より小さくもしない。
// 切り捨てて 1% 刻みにし、丸めで収まらずスクロールが出るのを避ける。view が測れない（0）ときは 100%。
export function fitZoom(view: Size, content: Size): number {
  if (view.width <= 0 || view.height <= 0 || content.width <= 0 || content.height <= 0) {
    return 1;
  }
  const fit = Math.min(view.width / content.width, view.height / content.height, 1);
  return Math.max(Math.floor(fit * hundred) / hundred, minZoom);
}

// keepAnchor は、倍率を from から to に変えたあと、表示の場所の anchor（左上からの距離）の点に、変える前と同じ図の点が
// 来るスクロールの位置。scroll は変える前のスクロールの位置。
export function keepAnchor(scroll: number, anchor: number, from: number, to: number): number {
  return Math.max(((scroll + anchor) * to) / from - anchor, 0);
}

export function percentText(scale: number): string {
  return `${Math.round(scale * hundred)}%`;
}
