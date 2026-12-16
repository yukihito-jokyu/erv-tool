// 関連を選ぶ（#29）の場面。scenes.mjs の行の数の上限を超えないよう分けた。examples/postgres で書き出したサイトで開く。

import { clickTimes } from "./zoom-scenes.mjs";

// 1.0.22 は、order_items が推定の関連で orders を指し、orders.customer_id が記録の根拠を持つ外部キーで、
// orders.billing_ref が記録だけの確認済みで invoices を指す版
const page1022 = "er-1.0.22.html";

const inferredLine = /^order_items\.order_id から orders\.id へ/u;
const foreignKeyLine = /^orders\.customer_id から customers\.id へ/u;
const recordedLine = /^orders\.billing_ref から invoices\.invoice_no へ/u;

const box = (page, name) => page.getByRole("article", { name: new RegExp(`^${name}`, "u") });
const panel = (page) => page.getByRole("complementary", { name: "関連の詳細" });
const chosenRow = (page, name, column) => box(page, name).locator(".diagram-row--chosen", { hasText: column });

const samples = 40;

// clickLine は、名前が pattern に合う線を、線の上で箱に隠れていない所をマウスで押して選ぶ。当たりは線に沿った path なので、
// g の真ん中を押すと線から外れることがある。同じ名前の線が並ぶときは、nth で何本目（0 から）かを決める
export async function clickLine(page, pattern, nth) {
  const lines = page.getByRole("button", { name: pattern });
  const button = nth === undefined ? lines : lines.nth(nth);
  const point = await button.evaluate((g, steps) => {
    const path = g.querySelector("path");
    const length = path.getTotalLength();
    for (let i = 1; i < steps; i++) {
      const p = path.getPointAtLength((length * i) / steps);
      const m = path.getScreenCTM();
      const x = m.a * p.x + m.c * p.y + m.e;
      const y = m.b * p.x + m.d * p.y + m.f;
      if (document.elementFromPoint(x, y) === path) {
        return { x, y };
      }
    }
    return null;
  }, samples);
  if (point === null) {
    throw new Error(`capture: no clickable point on line ${String(pattern)}`);
  }
  await page.mouse.click(point.x, point.y);
}

// clickFirstMiddle は、名前が pattern に合う線のうち最初の線（外部キーの並びで 1 本目）を、線の長さの真ん中でマウスで押す。
// 同じ名前の線が重なる・並ぶ場面で、押した所の当たりがどの線のものかを見る（#146 の見直し）
// 線の違いが見えるよう、先に「拡大」を zoomInTimes 回押す
const zoomInTimes = 4;
const halves = 2;

async function clickFirstMiddle(page, pattern, pause) {
  await clickTimes(page.getByRole("button", { name: "拡大", exact: true }), pause, zoomInTimes);
  const point = await page
    .getByRole("button", { name: pattern })
    .first()
    .evaluate((g, half) => {
      const path = g.querySelector("path");
      const p = path.getPointAtLength(path.getTotalLength() / half);
      const m = path.getScreenCTM();
      return { x: m.a * p.x + m.c * p.y + m.e, y: m.b * p.x + m.d * p.y + m.f };
    }, halves);
  await page.mouse.click(point.x, point.y);
}

// allLines は、名前が pattern に合う線をすべて囲む枠。capture.mjs は marks の boundingBox だけを使う
function allLines(page, pattern) {
  const buttons = page.getByRole("button", { name: pattern });
  return {
    toString: () => `lines ${String(pattern)}`,
    boundingBox: () =>
      buttons.evaluateAll((list) => {
        const rects = list.map((g) => g.getBoundingClientRect());
        const x = Math.min(...rects.map((r) => r.left));
        const y = Math.min(...rects.map((r) => r.top));
        const right = Math.max(...rects.map((r) => r.right));
        const bottom = Math.max(...rects.map((r) => r.bottom));
        return { x, y, width: right - x, height: bottom - y };
      }),
  };
}

// 同じ行に戻る線が 2 本（nodes.id が自分を指す fk_nodes_a・fk_nodes_b）と、同じ両端の線が 4 本（edges.id から nodes.id への
// fk_edges_a〜d）の場面は、#146 の見直しの再現のスキーマで書き出したサイト（版 1）で開く
const selfLoopLine = /^nodes\.id から nodes\.id へ/u;
const adjacentLine = /^edges\.id から nodes\.id へ/u;

// selectStep は、差分のみで推定の線・外部キーの線を順に選び、Esc で版の説明に戻る。全体に切り替えて推定の線を選び、戻るボタンで戻る
async function selectStep(page, pause) {
  await pause();
  await clickLine(page, inferredLine);
  await pause();
  await clickLine(page, foreignKeyLine);
  await pause();
  await page.keyboard.press("Escape");
  await pause();
  await page.getByRole("button", { name: "全体", exact: true }).click();
  await pause();
  await clickLine(page, inferredLine);
  await pause();
  await page.getByRole("button", { name: /の説明に戻る/u }).click();
  await pause();
}

export const relationSelectScenes = {
  "relation-select-full": {
    page: `${page1022}#view=full`,
    viewport: { width: 1440, height: 1000 },
    act: (page) => clickLine(page, inferredLine),
    marks: (page) => [chosenRow(page, "order_items", "order_id"), chosenRow(page, "orders", "id"), panel(page)],
    corner: "bottom-left",
  },
  "relation-select-foreign-key": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    act: (page) => clickLine(page, foreignKeyLine),
    marks: (page) => [chosenRow(page, "orders", "customer_id"), chosenRow(page, "customers", "id"), panel(page)],
    corner: "bottom-left",
  },
  "relation-select-recorded": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    act: (page) => clickLine(page, recordedLine),
    marks: (page) => [chosenRow(page, "orders", "billing_ref"), chosenRow(page, "invoices", "invoice_no"), panel(page)],
    corner: "bottom-left",
  },
  "relation-select-self-loops": {
    page: "er-1.html",
    viewport: { width: 1920, height: 1000 },
    act: (page, pause) => clickFirstMiddle(page, selfLoopLine, pause),
    marks: (page) => [allLines(page, selfLoopLine), panel(page)],
    corner: "bottom-left",
  },
  "relation-select-adjacent": {
    page: "er-1.html",
    viewport: { width: 1920, height: 1000 },
    act: (page, pause) => clickFirstMiddle(page, adjacentLine, pause),
    marks: (page) => [allLines(page, adjacentLine), panel(page)],
    corner: "bottom-left",
  },
  "relation-select-step": {
    page: page1022,
    video: true,
    act: (page, pause) => selectStep(page, pause),
    corner: "bottom-left",
  },
};
