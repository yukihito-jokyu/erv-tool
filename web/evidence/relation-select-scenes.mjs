// 関連を選ぶ（#29）の場面。scenes.mjs の行の数の上限を超えないよう分けた。examples/postgres で書き出したサイトで開く。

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
// g の真ん中を押すと線から外れることがある
async function clickLine(page, pattern) {
  const button = page.getByRole("button", { name: pattern });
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
  // 全体で推定の線を選ぶ（デザインの Full）。① と ② は太くした線の両端の列、③ は関連の詳細
  "relation-select-full": {
    page: `${page1022}#view=full`,
    viewport: { width: 1440, height: 1000 },
    act: (page) => clickLine(page, inferredLine),
    marks: (page) => [chosenRow(page, "order_items", "order_id"), chosenRow(page, "orders", "id"), panel(page)],
    corner: "bottom-left",
  },
  // 差分のみで外部キーの線を選ぶ。図の全体が入る幅で撮る。① と ② は両端の列、③ は関連の詳細（根拠に制約と記録の根拠が並ぶ）
  "relation-select-foreign-key": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    act: (page) => clickLine(page, foreignKeyLine),
    marks: (page) => [chosenRow(page, "orders", "customer_id"), chosenRow(page, "customers", "id"), panel(page)],
    corner: "bottom-left",
  },
  // 差分のみで記録だけの確認済みの線を選ぶ。図の全体が入る幅で撮る。① と ② は両端の列、③ は関連の詳細（推定していないことと記録の根拠）
  "relation-select-recorded": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    act: (page) => clickLine(page, recordedLine),
    marks: (page) => [chosenRow(page, "orders", "billing_ref"), chosenRow(page, "invoices", "invoice_no"), panel(page)],
    corner: "bottom-left",
  },
  "relation-select-step": {
    page: page1022,
    video: true,
    act: (page, pause) => selectStep(page, pause),
    corner: "bottom-left",
  },
};
