// 拡大・縮小の 4 回目の見直しの場面（#23）。scenes.mjs が scenes に入れる。札は、右下の操作と重ならない左下に置く

import {
  clickTimes,
  diffVersionPage,
  drag,
  dragDiagram,
  fullPage,
  half,
  narrow,
  pressTimes,
  zoomControls,
  zoomInTimes,
  zoomOutTimes,
} from "./zoom-scenes.mjs";

const slowSteps = 20;
// 1 歩ごとの間。位置を書く 200ms より短くし、ドラッグの途中では書かせない
const slowStepMs = 40;

// slowDragDiagram は、dragDiagram と同じだけ、動画で見えるようにゆっくりドラッグする
async function slowDragDiagram(page) {
  const box = await page.getByRole("region", { name: "ER 図" }).boundingBox();
  const x = box.x + box.width / half;
  const y = box.y + box.height / half;
  await page.mouse.move(x, y);
  await page.mouse.down();
  for (let i = 1; i <= slowSteps; i++) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 順に動かす
    await page.mouse.move(x + (drag.dx * i) / slowSteps, y + (drag.dy * i) / slowSteps);
    // oxlint-disable-next-line eslint/no-await-in-loop -- 順に動かす
    await page.waitForTimeout(slowStepMs);
  }
  await page.mouse.up();
}

// dragThenStep は、全体の図を 2 段拡大してドラッグし、位置を # に書く前に次の版を押す。移った版でもドラッグした位置で開く
async function dragThenStep(page, pause) {
  await pause();
  await clickTimes(zoomControls(page).getByRole("button", { name: "拡大" }), pause, zoomInTimes);
  // 位置を書く 200ms より前に押すよう、リンクの場所を先に測り、ドラッグを終えたらすぐマウスで押す
  const next = await page.getByRole("link", { name: "次の版" }).boundingBox();
  await slowDragDiagram(page);
  await page.mouse.click(next.x + next.width / half, next.y + next.height / half);
  await page.waitForURL(/er-1\.0\.23\.html/u);
  await pause();
}

const nearMax = "view=full&zoom=175";

// zoomInToMaxByKeys は、175% で「拡大」にフォーカスし、= で 200% にしてから、- を 2 回押す。上限でもフォーカスが残り、- が効く
async function zoomInToMaxByKeys(page, pause) {
  await pause();
  await zoomControls(page).getByRole("button", { name: "拡大" }).focus();
  await pause();
  await pressTimes(page, pause, "=", 1);
  await pressTimes(page, pause, "-", zoomOutTimes - 1);
}

// fitThenDrag は、全体を表示で図を収めてから、図を上へドラッグする。収まっているので動かない
async function fitThenDrag(page, pause) {
  await pause();
  await clickTimes(zoomControls(page).getByRole("button", { name: "全体を表示" }), pause, 1);
  await dragDiagram(page);
  await pause();
}

// examples/postgres の 11 の版の真ん中（1.0.20）
const middleVersionPage = "er-1.0.20.html";

export const zoomReviewScenes = {
  // 4 回目の見直しの 1。全体の図をドラッグした直後（位置を # に書く前）に次の版を押す。移った版でもドラッグした位置で開く
  "er-full-drag-then-step": {
    page: fullPage,
    video: true,
    act: (page, pause) => dragThenStep(page, pause),
    corner: "bottom-left",
  },
  // 4 回目の見直しの 2。「拡大」にフォーカスしたまま = で 200% にし、- を 2 回押す。上限でもフォーカスが残り、- で縮む
  "er-zoom-max-keys-step": {
    page: `${diffVersionPage}#${nearMax}`,
    video: true,
    act: (page, pause) => zoomInToMaxByKeys(page, pause),
    corner: "bottom-left",
  },
  // 4 回目の見直しの 3。幅 400px で真ん中の版を開いたところ。① は開いている版で、一覧の真ん中に来る
  "er-list-narrow-open": {
    page: middleVersionPage,
    viewport: narrow,
    marks: (page) => [page.getByRole("navigation", { name: "版(古い順)" }).locator('[aria-current="page"]')],
    corner: "bottom-left",
  },
  // 4 回目の見直しの 4。全体の図を全体を表示で収めてから、上へドラッグする。収まっているので動かない
  "er-full-fit-drag-step": {
    page: fullPage,
    video: true,
    act: (page, pause) => fitThenDrag(page, pause),
    corner: "bottom-left",
  },
};
