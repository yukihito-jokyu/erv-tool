// 撮る場面（#25）。名前はパスの <場面> になる。修正前と修正後は、同じ場面を同じ順に撮る。
// page は書き出したフォルダからのパス。marks は枠を描く所で、①②の順になる。act は撮る前の操作で、video の場面では録る操作になる。
// 札が見せたい所と重なる場面は、corner で空いている隅（top-left・bottom-right・bottom-left）に移す。
// 画面の幅を変えて撮る画像の場面は、viewport に { width, height } を書く。省くと capture.mjs の幅で撮る。

const maxBackSteps = 2;

// 押せる「前の版」があるうちだけ left 歩まで戻り、戻った歩数を返す。版が少ないサイトでも、押せないリンクを押して止まらない
async function back(prev, pause, left) {
  if (left === 0 || (await prev.count()) === 0) {
    return 0;
  }
  await prev.click();
  await pause();
  return 1 + (await back(prev, pause, left - 1));
}

async function forward(next, pause, left) {
  if (left === 0) {
    return;
  }
  await next.click();
  await pause();
  await forward(next, pause, left - 1);
}

// examples/postgres の V1_0_22。差分のみの図に、追加・変更・削除のテーブルと、それらが指すテーブルが出る版（#18）
const diffVersionPage = "er-1.0.22.html";

// stepBackAndForth は、前の版へ maxBackSteps 歩まで戻り、戻った分だけ次の版へ進む
async function stepBackAndForth(page, pause) {
  const prev = page.getByRole("link", { name: "前の版" });
  const next = page.getByRole("link", { name: "次の版" });
  await pause();
  const steps = await back(prev, pause, maxBackSteps);
  if (steps === 0) {
    throw new Error("capture: version-step needs a site with 2 or more versions");
  }
  await forward(next, pause, steps);
}

const minListVersions = 2;
const halves = 2;

// pickFromList は、左の版の一覧の最初・真ん中・最後の版を順に押す（#19）。版が少なく位置が重なるときは、同じ版を続けて押さない
async function pickFromList(page, pause) {
  const items = page.getByRole("navigation", { name: "版(古い順)" }).getByRole("link");
  const count = await items.count();
  if (count < minListVersions) {
    throw new Error("capture: version-list-step needs a site with 2 or more versions");
  }
  await pause();
  for (const at of new Set([0, Math.floor(count / halves), count - 1])) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 版を順に移る
    await items.nth(at).click();
    // oxlint-disable-next-line eslint/no-await-in-loop -- 版を順に移る
    await pause();
  }
}

const panelName = "版の説明";

// panelCard は、パネルの、name のテーブルのカードの見出し（#20）
function panelCard(page, name) {
  return page
    .getByRole("complementary", { name: panelName })
    .getByRole("button", { name: new RegExp(`^${name}`, "u") });
}

// selectAndRelease は、図の箱とパネルのカードを押して選び、もう一度押して外し、最後に Esc で外す（#20）
async function selectAndRelease(page, pause) {
  await pause();
  for (const name of ["orders", "invoices", "invoices"]) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 箱を順に押す
    await page.getByRole("button", { name: `${name} を選ぶ` }).click();
    // oxlint-disable-next-line eslint/no-await-in-loop -- 箱を順に押す
    await pause();
  }
  await panelCard(page, "legacy_bills").click();
  await pause();
  await page.keyboard.press("Escape");
  await pause();
}

// panelCardBody は、パネルの、name のテーブルのカードの、見出しの後ろの明細（PR #134 の見直し 1 回目）
function panelCardBody(page, name) {
  return panelCard(page, name).locator("xpath=following-sibling::*[1]");
}

// selectFromCardBody は、カードの明細を押して選び、もう一度押して外し、ほかのカードの明細を押して選び直す
async function selectFromCardBody(page, pause) {
  await pause();
  for (const name of ["orders", "orders", "invoices"]) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 明細を順に押す
    await panelCardBody(page, name).click();
    // oxlint-disable-next-line eslint/no-await-in-loop -- 明細を順に押す
    await pause();
  }
}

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
// 動画で押す回数と、ドラッグで動かす量
const zoomInTimes = 2;
const zoomOutTimes = 3;
const arrowTimes = 4;
const drag = { dx: -240, dy: -160 };

// dragDiagram は、図の真ん中から drag だけマウスでドラッグする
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

export const scenes = {
  er: {
    page: "index.html",
    marks: (page) => [page.locator(".version-step"), page.getByRole("navigation", { name: "ほかの画面" })],
    corner: "bottom-right",
  },
  "er-diff-only": {
    page: diffVersionPage,
    marks: (page) => [
      page.getByRole("list", { name: "凡例" }),
      page.getByRole("article", { name: "orders 注文（変更）" }),
      page.getByRole("article", { name: "customers 取引先" }),
    ],
    corner: "bottom-right",
  },
  "er-diff-invoices": {
    page: diffVersionPage,
    marks: (page) => [page.getByRole("article", { name: /^invoices 請求書/u })],
    corner: "bottom-right",
  },
  // er-diff-cycle・er-diff-head・er-diff-long-type は、PR #132 の見直しで撮った。examples/postgres の写しに、互いを指すテーブル（1.0.27。① は図の広さ）、
  // スキーマ付きの長い名前と札（1.0.28）、型の欄より長い型への変更（1.0.29）の版を足して書き出したサイトで開く
  "er-diff-cycle": {
    page: "er-1.0.27.html",
    viewport: { width: 1280, height: 900 },
    marks: (page) => [
      page.locator(".diagram"),
      page.getByRole("article", { name: /^cycle_a/u }),
      page.getByRole("article", { name: /^cycle_b/u }),
    ],
    corner: "bottom-right",
  },
  "er-diff-head": {
    page: "er-1.0.28.html",
    marks: (page) => [
      page.getByRole("article", { name: /^billing\.invoice_line_items/u }).locator(".diagram-head"),
      page.getByRole("article", { name: /^customer_billing_addresses/u }).locator(".diagram-head"),
    ],
    corner: "bottom-right",
  },
  "er-diff-long-type": {
    page: "er-1.0.29.html",
    marks: (page) => {
      const rows = page.getByRole("article", { name: /^events/u }).locator(".diagram-row--changed");
      return [rows.nth(0), rows.nth(1)];
    },
    corner: "bottom-right",
  },
  "er-diff-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => stepBackAndForth(page, pause),
    corner: "bottom-right",
  },
  // 左の版の一覧（#19）。① は一覧、② は開いている版の印
  "version-list": {
    page: diffVersionPage,
    marks: (page) => [
      page.getByRole("navigation", { name: "版(古い順)" }),
      page.locator('.version-item[aria-current="page"]'),
    ],
    corner: "bottom-right",
  },
  // 図が一覧の右に収まらず、一覧の下へ回る狭い幅。① は一覧
  "version-list-narrow": {
    page: diffVersionPage,
    viewport: { width: 700, height: 800 },
    marks: (page) => [page.getByRole("navigation", { name: "版(古い順)" })],
    corner: "bottom-right",
  },
  "version-list-step": {
    page: "index.html",
    video: true,
    act: (page, pause) => pickFromList(page, pause),
  },
  // 右の版の説明のパネル（#20）。① はパネル、② は orders のカード
  "version-panel": {
    page: diffVersionPage,
    marks: (page) => [page.getByRole("complementary", { name: panelName }), panelCard(page, "orders").locator("..")],
    corner: "bottom-left",
  },
  // 図の orders の箱を押して選んだところ。① は選んだ箱、② は強調したカード
  "version-panel-select": {
    page: diffVersionPage,
    act: (page) => page.getByRole("button", { name: "orders を選ぶ" }).click(),
    marks: (page) => [
      page.getByRole("article", { name: "orders 注文（変更）" }),
      panelCard(page, "orders").locator(".."),
    ],
    corner: "bottom-left",
  },
  // 一覧・図・パネルが 1 行に収まらない幅では、パネルを図の下に全幅で置く。① はパネル
  "version-panel-narrow": {
    page: diffVersionPage,
    viewport: { width: 1000, height: 1500 },
    marks: (page) => [page.getByRole("complementary", { name: panelName })],
    corner: "bottom-right",
  },
  "version-panel-select-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => selectAndRelease(page, pause),
    corner: "bottom-left",
  },
  // version-panel-card-body-step・version-panel-1180・version-panel-replaced は、PR #134 の見直し 1 回目で撮った。
  // examples/postgres の写しに、reports を足す版（1.0.26）と、同じ名前のビューに置き換える版（1.0.27）を足して書き出したサイトで開く
  "version-panel-card-body-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => selectFromCardBody(page, pause),
    corner: "bottom-left",
  },
  // 一覧の 232px・図の 560px と左右の余白 48px・パネルの 360px が 1 行に収まらない、1200px より少し狭い幅。① はパネル
  "version-panel-1180": {
    page: diffVersionPage,
    viewport: { width: 1180, height: 1500 },
    marks: (page) => [page.getByRole("complementary", { name: panelName })],
    corner: "top-left",
  },
  // テーブルを同じ名前のビューに置き換えた版。① は図の reports の箱、② は reports のカード
  "version-panel-replaced": {
    page: "er-1.0.27.html",
    viewport: { width: 1280, height: 900 },
    marks: (page) => [page.getByRole("article", { name: /^reports/u }), panelCard(page, "reports").locator("..")],
    corner: "bottom-left",
  },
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
  relations: {
    page: "relations.html",
    marks: (page) => [page.getByRole("link", { name: "ER 図" })],
  },
  history: {
    page: "history.html",
    marks: (page) => [page.getByRole("link", { name: "ER 図" })],
  },
  "sql-flow": {
    page: "sql-flow.html",
    marks: (page) => [page.getByRole("link", { name: "ER 図" })],
  },
  "version-step": {
    page: "index.html",
    video: true,
    act: (page, pause) => stepBackAndForth(page, pause),
  },
};

// --scenes を省いたときに撮る場面。erv の主な画面と、版を前後に移る操作
export const mainScenes = ["er", "relations", "history", "sql-flow", "version-step"];
