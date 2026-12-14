// 変更履歴（#32）の場面。scenes.mjs の行の数の上限を超えないよう分けた。examples/postgres で書き出したサイトで開く。

const historyPage = "history.html";

const order = (page) => page.getByRole("group", { name: "並び順" });

const version = (page, name) => page.getByRole("region", { name });

// switchOrder は、古い順に切り替え、新しい順に戻す
async function switchOrder(page, pause) {
  await pause();
  await order(page).getByRole("button", { name: "古い順" }).click();
  await pause();
  await order(page).getByRole("button", { name: "新しい順" }).click();
  await pause();
}

// openDiagram は、1.0.22 の「ER 図を開く」でその版の ER 図へ移る
async function openDiagram(page, pause) {
  await pause();
  await page.getByRole("link", { name: "1.0.22 の ER 図を開く" }).click();
  await page.locator(".version-current").waitFor();
  await pause();
}

export const historyScenes = {
  // デザインの History と同じ 1440px の幅。① は並び順の切り替え、② は 1.0.22 の版（追加・削除・型変更の行）、③ は 1.0.20 の版（データ更新の行）
  history: {
    page: historyPage,
    viewport: { width: 1440, height: 1700 },
    marks: (page) => [order(page), version(page, "1.0.22"), version(page, "1.0.20")],
    corner: "bottom-right",
  },
  // 古い順。① は並び順の切り替え、② は最初の版
  "history-oldest": {
    page: historyPage,
    viewport: { width: 1440, height: 1000 },
    act: (page) => order(page).getByRole("button", { name: "古い順" }).click(),
    marks: (page) => [order(page), version(page, "1.0.15")],
    corner: "bottom-right",
  },
  // 版の左の欄と右の欄が 1 行に収まらず、縦に並ぶ狭い幅。① は 1.0.22 の版
  "history-narrow": {
    page: historyPage,
    viewport: { width: 390, height: 1400 },
    marks: (page) => [version(page, "1.0.22")],
    corner: "bottom-right",
  },
  "history-order-step": {
    page: historyPage,
    video: true,
    act: (page, pause) => switchOrder(page, pause),
    corner: "bottom-right",
  },
  "history-open-er": {
    page: historyPage,
    video: true,
    act: (page, pause) => openDiagram(page, pause),
    corner: "bottom-right",
  },
};
