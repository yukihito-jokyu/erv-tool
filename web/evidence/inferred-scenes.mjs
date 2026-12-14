// 推定の関連（#28）の場面。scenes.mjs の行の数の上限を超えないよう分けた。
// examples/postgres で書き出したサイトで開く。inferred-excluded だけは、例の写しの erv-relations.yaml に
// order_items.product_id → products.id の除外を足して書き出したサイトで開く。

// 1.0.22 は、変わった orders を order_items が推定の関連で指し、orders.billing_ref が記録だけの確認済みで invoices を指す版
const inferredPage = "er-1.0.22.html";

const inferredCheck = (page) => page.getByRole("checkbox", { name: "推定の関連" }).locator("..");
const box = (page, name) => page.getByRole("article", { name: new RegExp(`^${name}`, "u") });

const margin = 10;

// between は、a の行と b の行のあいだ（2 つの箱のあいだで、行の上下に margin 広げた帯）。線の位置が変わっても、同じ枠を描く
function between(a, b) {
  return {
    boundingBox: async () => {
      const [p, q] = await Promise.all([a.boundingBox(), b.boundingBox()]);
      if (p === null || q === null) {
        return null;
      }
      const left = Math.min(p.x + p.width, q.x + q.width);
      return { x: left, y: p.y - margin, width: Math.max(p.x, q.x) - left, height: p.height + margin + margin };
    },
    toString: () => `between(${a}, ${b})`,
  };
}

// spanning は、a と b を囲む枠。2 つの箱の行を、あいだの線と一緒に 1 つの枠で囲む
function spanning(a, b) {
  return {
    boundingBox: async () => {
      const [p, q] = await Promise.all([a.boundingBox(), b.boundingBox()]);
      if (p === null || q === null) {
        return null;
      }
      const x = Math.min(p.x, q.x);
      const y = Math.min(p.y, q.y);
      return {
        x,
        y,
        width: Math.max(p.x + p.width, q.x + q.width) - x,
        height: Math.max(p.y + p.height, q.y + q.height) - y,
      };
    },
    toString: () => `spanning(${a}, ${b})`,
  };
}

// 外部キー制約だけを消し、同じ列の組が推定になる版。① は orders.customer_id と customers.id のあいだの、削除と推定の線
const overlapMarks = (page) => [
  between(
    box(page, "orders").locator(".diagram-row", { hasText: "customer_id" }),
    box(page, "customers").locator(".diagram-row", { hasText: "id" }),
  ),
];

// inferredStep は、推定の関連を外して前後の版へ移り、入れ直す。外したことは版を移っても持ち越す
async function inferredStep(page, pause) {
  const check = page.getByRole("checkbox", { name: "推定の関連" });
  await pause();
  await check.click();
  await pause();
  await page.getByRole("link", { name: "前の版" }).click();
  await pause();
  await page.getByRole("link", { name: "次の版" }).click();
  await pause();
  await check.click();
  await pause();
}

export const inferredScenes = {
  // 差分のみ。① は「推定の関連」、② は線の凡例、③ は推定の破線で orders を指す order_items、④ は記録だけの確認済みの線の端の billing_ref
  "inferred-diff": {
    page: inferredPage,
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      inferredCheck(page),
      page.getByRole("list", { name: "関連の線" }),
      box(page, "order_items"),
      box(page, "orders").locator(".diagram-row", { hasText: "billing_ref" }),
    ],
    corner: "bottom-left",
  },
  // 差分のみで推定の関連を外す。① は「推定の関連」、② は図（order_items と推定の線が消える）
  "inferred-diff-hidden": {
    page: `${inferredPage}#inferred=hidden`,
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [inferredCheck(page), page.locator(".diagram")],
    corner: "bottom-left",
  },
  // 全体。① は「推定の関連」、② は推定の線の出る order_items、③ は contacts
  "inferred-full": {
    page: `${inferredPage}#view=full`,
    viewport: { width: 1440, height: 1600 },
    marks: (page) => [inferredCheck(page), box(page, "order_items"), box(page, "contacts")],
    corner: "bottom-left",
  },
  // 全体で推定の関連を外す。箱の場所は変わらない。① から ③ は inferred-full と同じ
  "inferred-full-hidden": {
    page: `${inferredPage}#view=full&inferred=hidden`,
    viewport: { width: 1440, height: 1600 },
    marks: (page) => [inferredCheck(page), box(page, "order_items"), box(page, "contacts")],
    corner: "bottom-left",
  },
  // ヘッダが折り返す狭い幅。① は「推定の関連」、② は線の凡例
  "inferred-narrow": {
    page: inferredPage,
    viewport: { width: 760, height: 900 },
    marks: (page) => [inferredCheck(page), page.getByRole("list", { name: "関連の線" })],
    corner: "bottom-right",
  },
  "inferred-step": {
    page: inferredPage,
    video: true,
    act: (page, pause) => inferredStep(page, pause),
    corner: "bottom-left",
  },
  // inferred-dropped-overlap と -hidden は、2 版のスキーマ（版 2 で orders.customer_id → customers.id の外部キー制約だけを消す）
  // から書き出したサイトで開く。差分のみ
  "inferred-dropped-overlap": {
    page: "er-2.html",
    viewport: { width: 900, height: 500 },
    marks: overlapMarks,
    corner: "bottom-right",
  },
  // 推定の関連を外す。① は同じ所で、削除の線だけが残る
  "inferred-dropped-overlap-hidden": {
    page: "er-2.html#inferred=hidden",
    viewport: { width: 900, height: 500 },
    marks: overlapMarks,
    corner: "bottom-right",
  },
  // 同じサイトの差分のみ。① は orders.customer_id と customers.id の行（つながるのは削除の線と推定の線だけなので、推定の色で強調する）
  "inferred-dropped-row-highlight": {
    page: "er-2.html",
    viewport: { width: 900, height: 500 },
    marks: (page) => [
      spanning(
        box(page, "orders").locator(".diagram-row", { hasText: "customer_id" }),
        box(page, "customers").locator(".diagram-row", { hasText: "id" }),
      ),
    ],
    corner: "bottom-right",
  },
  // 除外を足したサイトの 1.0.17。① は order_items（product_id の除外の線を描かず、products も出ない）
  "inferred-excluded": {
    page: "er-1.0.17.html",
    viewport: { width: 1440, height: 900 },
    marks: (page) => [box(page, "order_items")],
    corner: "bottom-left",
  },
};
