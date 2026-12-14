// テナントの列（#24）の場面。scenes.mjs の行の数の上限を超えないよう分けた。
// examples/postgres の設定（tenantColumns: [tenant_id]）で書き出したサイトで開く。

// 1.0.15 はテーブルを作った版で、customers の tenant_id が出る・隠れる
const tenantPage = "er-1.0.15.html";
// 1.0.22 の全体・すべての列。customers と audit_logs が tenant_id を持つ
const fullAllPage = "er-1.0.22.html#view=full&columns=all";

const tenantCheck = (page) => page.getByRole("checkbox", { name: "テナントの列" }).locator("..");

// stepAround は、前の版へ 1 歩戻り、次の版へ 1 歩進む
async function stepAround(page, pause) {
  await page.getByRole("link", { name: "前の版" }).click();
  await pause();
  await page.getByRole("link", { name: "次の版" }).click();
  await pause();
}

// tenantStep は、テナントの列を出して前後の版へ移り、隠してもう一度移る。出す・隠すのどちらでも、版を移っても箱は動かない
async function tenantStep(page, pause) {
  const check = page.getByRole("checkbox", { name: "テナントの列" });
  await pause();
  await check.click();
  await pause();
  await stepAround(page, pause);
  await check.click();
  await pause();
  await stepAround(page, pause);
}

const fullMarks = (page) => [
  tenantCheck(page),
  page.getByRole("article", { name: /^customers/u }),
  page.getByRole("article", { name: /^audit_logs/u }),
];

export const tenantScenes = {
  // 既定はテナントの列を隠す。① は「テナントの列」、② は tenant_id を「ほか 1 列」にまとめた customers の箱
  "tenant-diff-hidden": {
    page: tenantPage,
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [tenantCheck(page), page.getByRole("article", { name: /^customers/u })],
    corner: "bottom-left",
  },
  // テナントの列を出す。① は「テナントの列」、② は tenant_id を出した customers の箱
  "tenant-diff-shown": {
    page: `${tenantPage}#tenants=shown`,
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [tenantCheck(page), page.getByRole("article", { name: /^customers/u })],
    corner: "bottom-left",
  },
  // 全体のすべての列で隠す・出す。① は「テナントの列」、② は customers、③ は audit_logs の箱
  "tenant-full-hidden": {
    page: fullAllPage,
    viewport: { width: 1440, height: 2000 },
    marks: fullMarks,
    corner: "bottom-left",
  },
  "tenant-full-shown": {
    page: `${fullAllPage}&tenants=shown`,
    viewport: { width: 1440, height: 2000 },
    marks: fullMarks,
    corner: "bottom-left",
  },
  // ヘッダが折り返す狭い幅。① は「テナントの列」
  "tenant-narrow": {
    page: tenantPage,
    viewport: { width: 700, height: 900 },
    marks: (page) => [tenantCheck(page)],
    corner: "bottom-right",
  },
  "tenant-step": {
    page: fullAllPage,
    video: true,
    act: (page, pause) => tenantStep(page, pause),
    corner: "bottom-left",
  },
};
