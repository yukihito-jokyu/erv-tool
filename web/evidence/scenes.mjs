// 撮る場面（#25）。名前はパスの <場面> になる。修正前と修正後は、同じ場面を同じ順に撮る。
// page は書き出したフォルダからのパス。marks は枠を描く所で、①②の順になる。act は撮る前の操作で、video の場面では録る操作になる。
// 札が見せたい所と重なる場面は、corner で空いている隅（top-left・bottom-right・bottom-left）に移す。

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

export const scenes = {
  er: {
    page: "index.html",
    marks: (page) => [page.locator(".version-step"), page.getByRole("navigation", { name: "ほかの画面" })],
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
  "er-diff-step": {
    page: diffVersionPage,
    video: true,
    act: (page, pause) => stepBackAndForth(page, pause),
    corner: "bottom-right",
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
