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

async function stepToEnd(page, pause) {
  await pause();
  // oxlint-disable-next-line eslint/no-await-in-loop -- 進めるかは今の段階で決まるので、順に確かめる
  while (await page.getByRole("button", { name: "次の段階" }).isEnabled()) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- 段階を順に進む
    await page.getByRole("button", { name: "次の段階" }).click();
    // oxlint-disable-next-line eslint/no-await-in-loop -- 段階を順に進む
    await pause();
  }
  await pause();
}

// playToEndThenBack は、再生して最後の段階で止まるのを待ち、前の段階へ戻ってから、再生の 2 歩ぶん待つ。
async function playToEndThenBack(page, pause) {
  await pause();
  await page.getByRole("button", { name: "再生" }).click();
  await page.locator(".sql-stage").last().and(page.locator('[aria-current="step"]')).waitFor();
  await pause();
  await page.getByRole("button", { name: "前の段階" }).click();
  await pause();
  await pause();
  await pause();
}

const stageMarks = (page) => [
  page.locator('.sql-stage[aria-current="step"]'),
  page.locator(".sql-line--active"),
  page.getByRole("region", { name: "customers c" }),
  page.getByRole("region", { name: "o と c を結合した行" }),
];

const canvasAndResult = (page) => [
  page.locator(".sql-main .sql-canvas, .sql-main .sql-empty"),
  page.locator(".sql-result"),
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
  // 下の 3 つは、examples/postgres の設定に SQL の動きを足して書き出したサイトで開く。2 つ目は FROM が副問い合わせの SQL、
  // 3 つ目は段階に分けない SQL（MySQL と同じ、段階が 0 件の形）。
  "sql-flow-play-back": {
    page: "sql-flow.html",
    video: true,
    act: (page, pause) => playToEndThenBack(page, pause),
    corner: "bottom-left",
  },
  "sql-flow-subquery-card": {
    page: "sql-flow.html#flow=2&stage=1",
    marks: (page) => [page.locator(".sql-card-title").first()],
    corner: "bottom-left",
  },
  // examples/postgres の設定に、結合の無い SQL（SELECT o.id FROM orders o WHERE o.id = 101）の動きを足して書き出したサイトで開く。
  // ① は条件で外れた注文 102 の読む行、② は条件の段階の行のカード（PR #142 の見直し 2 回目）
  "sql-flow-first-filter": {
    page: "sql-flow.html#flow=2&stage=2",
    marks: (page) => [page.locator(".sql-card--read .sql-row").nth(1), page.locator(".sql-card--middle")],
    corner: "bottom-left",
  },
  "sql-flow-no-stages": {
    page: "sql-flow.html#flow=3",
    marks: (page) => [page.locator(".sql-result")],
    corner: "bottom-left",
  },
  // 下の 3 つは、examples/postgres の設定に、UPDATE（2 つ目。UPDATE orders o SET status = 'billed' FROM customers c WHERE …）と
  // DELETE（3 つ目。DELETE FROM orders o WHERE o.customer_id = $1）の動きを足して書き出したサイトで開く（#38）。
  // ① は凡例の「書き換えた行」か「消した行」、② は読む行のカードの書き換えた・消した行、③ は結果のカード、④ は右の行数
  "sql-flow-update": {
    page: "sql-flow.html#flow=2&stage=6",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator(".sql-legend-item").filter({ hasText: /^書き換えた行$/u }),
      page.locator(".sql-card--read .sql-row--updated").first(),
      page.getByRole("region", { name: "書き換えた後の orders" }),
      page.getByText(/^\d+ 行を書き換えた$/u),
    ],
    corner: "bottom-left",
  },
  "sql-flow-delete": {
    page: "sql-flow.html#flow=3&stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator(".sql-legend-item").filter({ hasText: /^消した行$/u }),
      page.locator(".sql-card--read .sql-row--deleted").first(),
      page.getByRole("region", { name: "消した後の orders" }),
      page.getByText(/^\d+ 行を消した$/u),
    ],
    corner: "bottom-left",
  },
  // 下の 4 つは、上の UPDATE・DELETE の設定に、主キーの無い表 dup_rows とシーケンス flow_seq を作る版 1.0.26 を足し、
  // 4 つ目に同じ値の 2 行の 2 行目だけを ctid で書き換える UPDATE、5 つ目に nextval を条件に呼ぶ UPDATE、6 つ目に CTE の名前が
  // update の SELECT（WITH update AS (SELECT 42 AS n) SELECT n FROM update）、7 つ目に利用者の RETURNING のある UPDATE の
  // 動きを足して書き出したサイトで開く（PR #148 の見直し 1 回目）。① は真ん中の行のカード（行を出せないときはその言葉）、
  // ② は右の結果
  "sql-flow-cte-update": {
    page: "sql-flow.html#flow=6",
    viewport: { width: 1440, height: 1000 },
    marks: canvasAndResult,
    corner: "bottom-left",
  },
  "sql-flow-duplicate-update": {
    page: "sql-flow.html#flow=4&stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: canvasAndResult,
    corner: "bottom-left",
  },
  "sql-flow-volatile-update": {
    page: "sql-flow.html#flow=5&stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: canvasAndResult,
    corner: "bottom-left",
  },
  "sql-flow-returning-update": {
    page: "sql-flow.html#flow=7",
    viewport: { width: 1440, height: 1000 },
    marks: canvasAndResult,
    corner: "bottom-left",
  },
  // 上の 7 つの動きの設定に、8 つ目として RETURNING の無い INSERT（INSERT INTO dup_rows (v) VALUES (1), (2)）を足して書き出した
  // サイトで開く（PR #148 の見直し 1 回目の直し）。① は右の結果
  "sql-flow-insert": {
    page: "sql-flow.html#flow=8",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [page.locator(".sql-result")],
    corner: "bottom-left",
  },
  // 上の 8 つの動きの設定に、tree_nodes（自己参照の外部キーが ON DELETE CASCADE）を作る版 1.0.27 を足し、9 つ目に
  // UPDATE orders o SET status = 'billed' FROM invoices i RIGHT JOIN customers c ON … WHERE …（invoices は 0 行）、10 個目に
  // 子を持つ節を消す DELETE FROM tree_nodes n WHERE n.id = $1 の動きを足して書き出したサイトで開く（PR #148 の見直し 1 回目の直し）。
  // 1 つ目の ① は対象の読む行のカード、2 つ目の ① は結果のカード。1 段階に落ちたときは、どちらも ① は「この SQL の行は出せません。」
  "sql-flow-right-join-update": {
    page: "sql-flow.html#flow=9&stage=6",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [page.locator(".sql-card--read, .sql-main .sql-empty").first()],
    corner: "bottom-left",
  },
  "sql-flow-self-cascade-delete": {
    page: "sql-flow.html#flow=10&stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [page.locator(".sql-card--result, .sql-main .sql-empty").first()],
    corner: "bottom-left",
  },
  // 下の 3 つは、examples/postgres の設定に、2 つ目として UNION の SQL（取引先 11 の注文と、9000 以上の注文を UNION で合わせて
  // 金額の大きい順に並べる）、3 つ目として CTE の SQL（未請求の注文を CTE open_orders で絞り、取引先を結合して $1 のテナントに
  // 絞る）の動きを足して書き出したサイトで開く（#82）。
  // UNION の ① は段階の一覧の腕の見出し、② は今の段階（合わせる段階）、③ は 1 つ目の腕の結果のカード、④ は合わせた行のカード。
  // CTE の ① は段階の一覧の CTE の見出し、② は今の段階（本体の結合）、③ は本体が CTE を読んだ行のカード、④ は SQL の該当する行。
  "sql-flow-union": {
    page: "sql-flow.html#flow=2&stage=7",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator(".sql-stage-group").first(),
      page.locator('.sql-stage[aria-current="step"]'),
      page.getByRole("region", { name: "1 つ目の SELECT の結果" }),
      page.getByRole("region", { name: "合わせた行" }),
    ],
    corner: "bottom-left",
  },
  "sql-flow-cte": {
    page: "sql-flow.html#flow=3&stage=5",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator(".sql-stage-group").first(),
      page.locator('.sql-stage[aria-current="step"]'),
      page.getByRole("region", { name: "open_orders oo" }),
      page.locator(".sql-line--active"),
    ],
    corner: "bottom-left",
  },
  "sql-flow-union-step": {
    page: "sql-flow.html#flow=2",
    video: true,
    act: (page, pause) => stepToEnd(page, pause),
    corner: "bottom-left",
  },
  // 下の 4 つは、examples/mysql の設定に、2 つ目として ? の UPDATE（UPDATE orders o SET status = ? WHERE o.customer_id = ? …）、
  // 3 つ目として ? の DELETE（DELETE FROM orders WHERE orders.customer_id = ?）、4 つ目として FULL を別名にした SELECT（段階に
  // 分けない）の動きを足して書き出したサイトで開く（#39）。1 つ目の ① は「1 番目の ?」のパラメータ、② は段階の一覧、③ は SQL の
  // 行、④ は customers のカード。2 つ目と 3 つ目の ① は読む行のカード、② は結果のカード、③ は右の行数。4 つ目の ① は右の結果
  "sql-flow-mysql-stage-3": {
    page: "sql-flow.html#stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator(".sql-param"),
      page.locator('.sql-stage[aria-current="step"]'),
      page.locator(".sql-line--active"),
      page.getByRole("region", { name: "customers c" }),
    ],
    corner: "bottom-left",
  },
  "sql-flow-mysql-update": {
    page: "sql-flow.html#flow=2&stage=4",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator(".sql-card--read").first(),
      page.getByRole("region", { name: "書き換えた後の orders" }),
      page.getByText(/^\d+ 行を書き換えた$/u),
    ],
    corner: "bottom-left",
  },
  "sql-flow-mysql-delete": {
    page: "sql-flow.html#flow=3&stage=3",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [
      page.locator(".sql-card--read").first(),
      page.getByRole("region", { name: "消した後の orders" }),
      page.getByText(/^\d+ 行を消した$/u),
    ],
    corner: "bottom-left",
  },
  "sql-flow-mysql-unsplit": {
    page: "sql-flow.html#flow=4",
    viewport: { width: 1440, height: 1000 },
    marks: (page) => [page.locator(".sql-result")],
    corner: "bottom-left",
  },
  "sql-flow-update-step": {
    page: "sql-flow.html#flow=2&stage=1",
    video: true,
    act: (page, pause) => stepToEnd(page, pause),
    corner: "bottom-left",
  },
};
