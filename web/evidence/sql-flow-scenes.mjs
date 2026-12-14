// SQL の動きの画面（#37）の場面。examples/postgres の設定（デザインの SQL と仮の行）で書き出したサイトで開く。

const stepCount = 5;
const stage3Index = 2;

async function stepThrough(page, pause) {
  await pause();
  for (let i = 0; i < stepCount; i += 1) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 段階を順に進む
    await page.getByRole("button", { name: "次の段階" }).click();
    // oxlint-disable-next-line eslint/no-await-in-loop -- 段階を順に進む
    await pause();
  }
  await page.locator(".sql-stage").nth(stage3Index).click();
  await pause();
}

const stageMarks = (page) => [
  page.locator('.sql-stage[aria-current="step"]'),
  page.locator(".sql-line--active"),
  page.getByRole("region", { name: "customers c" }),
  page.getByRole("region", { name: "o と c を結合した行" }),
];

export const sqlFlowScenes = {
  "sql-flow-stage-3": {
    page: "sql-flow.html#stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: stageMarks,
    corner: "bottom-left",
  },
  "sql-flow-stage-6": {
    page: "sql-flow.html#stage=6",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator('.sql-stage[aria-current="step"]'),
      page.locator(".sql-line--active"),
      page.getByRole("region", { name: "結果" }),
      page.getByText(/^\d+ 行$/u),
    ],
    corner: "bottom-left",
  },
  "sql-flow-narrow": {
    page: "sql-flow.html#stage=3",
    viewport: { width: 900, height: 1500 },
    marks: stageMarks,
    corner: "bottom-left",
  },
  "sql-flow-step": {
    page: "sql-flow.html",
    video: true,
    act: (page, pause) => stepThrough(page, pause),
    corner: "bottom-left",
  },
};
