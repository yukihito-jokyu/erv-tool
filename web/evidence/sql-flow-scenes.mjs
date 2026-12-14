// SQL の動きの画面（#37）の場面。examples/postgres の設定（デザインの SQL と仮の行）で書き出したサイトで開く。
// 札は、凡例と右のパネルに重ならない左下に置く。

const stepCount = 5;
// stage3 は、段階の一覧の段階 3 のボタンの番号（0 から）
const stage3 = 2;

// stepThrough は、最初の段階から最後の段階まで「次の段階」で進み、段階の一覧で段階 3 に戻る
async function stepThrough(page, pause) {
  await pause();
  for (let i = 0; i < stepCount; i += 1) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 段階を順に進む
    await page.getByRole("button", { name: "次の段階" }).click();
    // oxlint-disable-next-line eslint/no-await-in-loop -- 段階を順に進む
    await pause();
  }
  await page.locator(".sql-stage").nth(stage3).click();
  await pause();
}

const stageMarks = (page) => [
  page.locator('.sql-stage[aria-current="step"]'),
  page.locator(".sql-line--active"),
  page.getByRole("region", { name: "customers c" }),
  page.getByRole("region", { name: "o と c を結合した行" }),
];

export const sqlFlowScenes = {
  // デザインの段階 3。① 段階の一覧の今の段階、② SQL の該当する行、③ 条件に合う行と対象外の customers、④ 条件で外れた行
  "sql-flow-stage-3": {
    page: "sql-flow.html#stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: stageMarks,
    corner: "bottom-left",
  },
  // 最後の段階 6。① 段階の一覧、② SQL の該当する行、③ 結果のカード、④ 結果の行数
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
  // 幅の狭い画面の段階 3。右のパネルはカードの下に回る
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
