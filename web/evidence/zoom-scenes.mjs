// ER 図の拡大・縮小の場面（#23）。scenes.mjs が scenes に入れる。札は、凡例・パネル・右下の操作と重ならない左下に置く

// examples/postgres の V1_0_22（scenes.mjs の diffVersionPage と同じ）
const diffVersionPage = "er-1.0.22.html";
const fullPage = `${diffVersionPage}#view=full`;

// zoomControls は、図の右下の拡大・縮小の操作（#23）
function zoomControls(page) {
  return page.getByRole("group", { name: "表示の大きさ" });
}

async function clickTimes(locator, pause, times) {
  for (let i = 0; i < times; i++) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 順に押す
    await locator.click();
    // oxlint-disable-next-line eslint/no-await-in-loop -- 順に押す
    await pause();
  }
}

const dragSteps = 12;
const half = 2;
const zoomInTimes = 2;
const zoomOutTimes = 3;
const arrowTimes = 4;
const drag = { dx: -240, dy: -160 };

async function dragDiagram(page) {
  const box = await page.getByRole("region", { name: "ER 図" }).boundingBox();
  const x = box.x + box.width / half;
  const y = box.y + box.height / half;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + drag.dx, y + drag.dy, { steps: dragSteps });
  await page.mouse.up();
}

// zoomAndDrag は、右下の操作で 2 段拡大し、ドラッグで動かし、3 段縮小し、全体を表示し、100% に戻す
async function zoomAndDrag(page, pause) {
  const controls = zoomControls(page);
  await pause();
  await clickTimes(controls.getByRole("button", { name: "拡大" }), pause, zoomInTimes);
  await dragDiagram(page);
  await pause();
  await clickTimes(controls.getByRole("button", { name: "縮小" }), pause, zoomOutTimes);
  await clickTimes(controls.getByRole("button", { name: "全体を表示" }), pause, 1);
  await clickTimes(controls.getByRole("button", { name: /等倍に戻す/u }), pause, 1);
}

async function pressTimes(page, pause, key, times) {
  for (let i = 0; i < times; i++) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 順に押す
    await page.keyboard.press(key);
    // oxlint-disable-next-line eslint/no-await-in-loop -- 順に押す
    await pause();
  }
}

// zoomByKeys は、図にフォーカスを移し、+ で 2 段拡大し、矢印のキーで動かし、- で 3 段縮小し、0 で 100% に戻す
async function zoomByKeys(page, pause) {
  await pause();
  await page.getByRole("region", { name: "ER 図" }).focus();
  await pause();
  await pressTimes(page, pause, "+", zoomInTimes);
  await pressTimes(page, pause, "ArrowDown", arrowTimes);
  await pressTimes(page, pause, "ArrowRight", arrowTimes);
  await pressTimes(page, pause, "-", zoomOutTimes);
  await pressTimes(page, pause, "0", 1);
}

// zoomThenStep は、2 段拡大してから次の版へ移り、前の版へ戻る。版を移ると 100% から始まる
async function zoomThenStep(page, pause) {
  await pause();
  await clickTimes(zoomControls(page).getByRole("button", { name: "拡大" }), pause, zoomInTimes);
  await clickTimes(page.getByRole("link", { name: "次の版" }), pause, 1);
  await clickTimes(page.getByRole("link", { name: "前の版" }), pause, 1);
}

// zoomFullThenStep は、全体の図で 2 段拡大してドラッグし、次の版へ移って戻る。全体の図では倍率と位置を持ち越す。最後に全体を表示する
async function zoomFullThenStep(page, pause) {
  const controls = zoomControls(page);
  await pause();
  await clickTimes(controls.getByRole("button", { name: "拡大" }), pause, zoomInTimes);
  await dragDiagram(page);
  await pause();
  await clickTimes(page.getByRole("link", { name: "次の版" }), pause, 1);
  await clickTimes(page.getByRole("link", { name: "前の版" }), pause, 1);
  await clickTimes(zoomControls(page).getByRole("button", { name: "全体を表示" }), pause, 1);
}

// 位置を # に書くまでの間（zoom-view.tsx の scrollSettle）より長く待つ
const settleMs = 400;
const scrolledTop = 100;

// columnsAfterScroll は、全体の図を下へスクロールし、位置を # に書く前に「すべての列」を選ぶ。位置を書いた後に次の版へ移る
async function columnsAfterScroll(page, pause) {
  await pause();
  await page.evaluate(async (top) => {
    const view = document.querySelector(".diagram-scroll");
    const scrolled = new Promise((resolve) => {
      view.addEventListener("scroll", resolve, { once: true });
    });
    view.scrollTop = top;
    await scrolled;
    document.querySelector(".seg--columns button:last-child").click();
  }, scrolledTop);
  await page.waitForTimeout(settleMs);
  await pause();
  await clickTimes(page.getByRole("link", { name: "次の版" }), pause, 1);
}

// zoomOutAtHome は、全体の図を下へスクロールして位置を # に書かせ、左上に戻した直後に縮小する。位置を書いた後に次の版へ移る
async function zoomOutAtHome(page, pause) {
  await pause();
  await page.evaluate((top) => {
    document.querySelector(".diagram-scroll").scrollTop = top;
  }, scrolledTop);
  await page.waitForFunction((top) => location.hash.includes(`y=${top}`), scrolledTop);
  await page.evaluate(async () => {
    const view = document.querySelector(".diagram-scroll");
    const scrolled = new Promise((resolve) => {
      view.addEventListener("scroll", resolve, { once: true });
    });
    view.scrollTop = 0;
    await scrolled;
    document.querySelector('.zoom-controls button[aria-label="縮小"]').click();
  });
  await page.waitForTimeout(settleMs);
  await pause();
  await clickTimes(page.getByRole("link", { name: "次の版" }), pause, 1);
}

// nextVersionTimes は、# の位置で開いた全体の図から次の版を押す回数
const nextVersionTimes = 5;

const hashZoom = "view=full&zoom=150&x=600&y=300";

// rewriteHash は、全体の図を開いたまま、アドレス欄の # を倍率と位置を変えたものに書き換える
async function rewriteHash(page, pause) {
  await pause();
  await page.evaluate(async (hash) => {
    const changed = new Promise((resolve) => {
      addEventListener("hashchange", resolve, { once: true });
    });
    location.hash = hash;
    await changed;
  }, hashZoom);
  await pause();
}

const homeHash = "view=full&zoom=150";
const scrolledDown = 250;

// rewriteHashBeforeSettle は、全体の図を下へスクロールし、位置を # に書く前に、# を左上の 150% に書き換える。位置を書く時間を過ぎるまで待つ
async function rewriteHashBeforeSettle(page, pause) {
  await pause();
  await page.evaluate(
    async ({ top, hash }) => {
      const view = document.querySelector(".diagram-scroll");
      const scrolled = new Promise((resolve) => {
        view.addEventListener("scroll", resolve, { once: true });
      });
      view.scrollTop = top;
      await scrolled;
      const changed = new Promise((resolve) => {
        addEventListener("hashchange", resolve, { once: true });
      });
      location.hash = hash;
      await changed;
    },
    { top: scrolledDown, hash: homeHash },
  );
  await page.waitForTimeout(settleMs);
  await pause();
}

const narrow = { width: 400, height: 800 };

// narrowWindow は、広い幅で開いた画面を、版の一覧が横 1 列になる幅に狭める
async function narrowWindow(page, pause) {
  await pause();
  await page.setViewportSize(narrow);
  await pause();
}

// narrowPage は、動画の場面で、ページの幅を版の一覧が横 1 列になる幅に狭める。録っている間に setViewportSize で
// 画面の大きさを変えると、録った動画のコマが変わらないため、ページの幅を変えて同じ並びの変化を起こす
async function narrowPage(page, pause) {
  await pause();
  await page.evaluate((width) => {
    document.documentElement.style.width = `${width}px`;
  }, narrow.width);
  await pause();
}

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

export const zoomScenes = {
  // ER 図の拡大・縮小（#23）。① は右下の操作。札は、凡例・パネル・右下の操作と重ならない左下に置く
  "er-zoom": {
    page: diffVersionPage,
    marks: (page) => [zoomControls(page)],
    corner: "bottom-left",
  },
  // 全体を表示を押したところ。① は図の全体、② は倍率
  "er-zoom-fit": {
    page: diffVersionPage,
    act: (page) => zoomControls(page).getByRole("button", { name: "全体を表示" }).click(),
    marks: (page) => [page.locator(".diagram"), zoomControls(page).getByRole("button", { name: /等倍に戻す/u })],
    corner: "bottom-left",
  },
  // パネルが図の下へ回る幅で、全体を表示を押したところ。① は図の全体、② は右下の操作
  "er-zoom-fit-narrow": {
    page: diffVersionPage,
    viewport: { width: 1000, height: 900 },
    act: (page) => zoomControls(page).getByRole("button", { name: "全体を表示" }).click(),
    marks: (page) => [page.locator(".diagram"), zoomControls(page)],
    corner: "bottom-left",
  },
  "er-zoom-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => zoomAndDrag(page, pause),
    corner: "bottom-left",
  },
  "er-zoom-keys-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => zoomByKeys(page, pause),
    corner: "bottom-left",
  },
  "er-zoom-version-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => zoomThenStep(page, pause),
    corner: "bottom-left",
  },
  // ER 図「全体」で全体を表示を押したところ（#23）。① は図の全体、② は右下の操作
  "er-full-zoom-fit": {
    page: fullPage,
    viewport: { width: 1440, height: 900 },
    act: (page) => zoomControls(page).getByRole("button", { name: "全体を表示" }).click(),
    marks: (page) => [page.locator(".diagram--full"), zoomControls(page)],
    corner: "bottom-left",
  },
  "er-full-zoom-step": {
    page: fullPage,
    video: true,
    act: (page, pause) => zoomFullThenStep(page, pause),
    corner: "bottom-left",
  },
  // 図が一覧の下へ回る狭い幅でも、図と右下の操作が最初の画面に入る。① は版の一覧、② は右下の操作
  "er-zoom-narrow": {
    page: diffVersionPage,
    viewport: { width: 700, height: 800 },
    marks: (page) => [page.getByRole("navigation", { name: "版(古い順)" }), zoomControls(page)],
    corner: "bottom-left",
  },
  // 1 回目の見直しの 1。スクロールした直後に「すべての列」を選び、次の版へ移ったところ。① は列の切り替え
  "er-full-columns-after-scroll": {
    page: fullPage,
    act: (page, pause) => columnsAfterScroll(page, pause),
    marks: (page) => [page.getByRole("group", { name: "箱に出す列" })],
    corner: "bottom-left",
  },
  "er-full-columns-after-scroll-step": {
    page: fullPage,
    video: true,
    act: (page, pause) => columnsAfterScroll(page, pause),
    corner: "bottom-left",
  },
  // 1 回目の見直しの 2。左上に戻した直後に縮小し、次の版へ移ったところ。① は倍率
  "er-full-zoom-out-at-home": {
    page: fullPage,
    act: (page, pause) => zoomOutAtHome(page, pause),
    marks: (page) => [zoomControls(page).getByRole("button", { name: /等倍に戻す/u })],
    corner: "bottom-left",
  },
  "er-full-zoom-out-at-home-step": {
    page: fullPage,
    video: true,
    act: (page, pause) => zoomOutAtHome(page, pause),
    corner: "bottom-left",
  },
  // 1 回目の見直しの 3。アドレス欄の # を 150% と位置に書き換えたところ。① は倍率
  "er-full-hash-zoom": {
    page: fullPage,
    act: (page, pause) => rewriteHash(page, pause),
    marks: (page) => [zoomControls(page).getByRole("button", { name: /等倍に戻す/u })],
    corner: "bottom-left",
  },
  "er-full-hash-zoom-step": {
    page: fullPage,
    video: true,
    act: (page, pause) => rewriteHash(page, pause),
    corner: "bottom-left",
  },
  // 2 回目の見直しの 2。下へスクロールした直後に # を左上の 150% に書き換え、位置を書く時間を過ぎたところ。① は図
  "er-full-hash-home-after-scroll": {
    page: fullPage,
    act: (page, pause) => rewriteHashBeforeSettle(page, pause),
    marks: (page) => [page.getByRole("region", { name: "ER 図" })],
    corner: "bottom-left",
  },
  "er-full-hash-home-after-scroll-step": {
    page: fullPage,
    video: true,
    act: (page, pause) => rewriteHashBeforeSettle(page, pause),
    corner: "bottom-left",
  },
  // 1 回目の見直しの 5。広い幅で開き、版の一覧が横 1 列になる幅に狭めたところ。① は版の一覧
  "er-list-narrowed": {
    page: diffVersionPage,
    act: (page, pause) => narrowWindow(page, pause),
    marks: (page) => [page.getByRole("navigation", { name: "版(古い順)" })],
    corner: "bottom-left",
  },
  "er-list-narrowed-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => narrowPage(page, pause),
    corner: "bottom-left",
  },
  // 3 回目の見直しの 1。全体の図を # の y=200 で開き、次の版を 5 回押す。中身の行の位置が変わっても、位置は 200 のまま
  "er-full-y200-step": {
    page: "er-1.0.15.html#view=full&zoom=100&x=0&y=200",
    video: true,
    act: (page, pause) => clickTimes(page.getByRole("link", { name: "次の版" }), pause, nextVersionTimes),
    corner: "bottom-left",
  },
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
