// リレーション定義の画面（#31）の場面。scenes.mjs の行の数の上限を超えないよう分けた。examples/postgres で書き出したサイトで開く。

const relationsPage = "relations.html";

const states = (page) => page.getByRole("group", { name: "状態で絞る" });
const search = (page) => page.getByRole("searchbox", { name: "テーブル名で絞る" });
const row = (page, from) => page.getByRole("row").filter({ has: page.getByRole("link", { name: from, exact: true }) });
const panel = (page) => page.getByRole("complementary", { name: "関連の詳細" });

// droppedKey は、最後の版で消したテーブル draft_notes の、テナントの列 tenant_id から tenants を指す外部キーの鍵
const droppedKey = '"public"."draft_notes" "fk_draft_notes_tenant"';

const halves = 2;
const stateCell = 2;

async function filter(page, pause) {
  await states(page).getByRole("button", { name: /^推定/u }).click();
  await search(page).fill("order");
  await pause();
}

// openRow は、行 from の「状態」の欄（リンクの文字でない所）の真ん中をマウスで押して ER 図に移り、関連の詳細が出るのを待つ。
// 行の全体をリンクが覆うので、欄の要素を押すと Playwright は押せないとみなす。マウスで場所を押す
async function openRow(page, pause, from) {
  const box = await row(page, from).getByRole("cell").nth(stateCell).boundingBox();
  await page.mouse.click(box.x + box.width / halves, box.y + box.height / halves);
  await panel(page).waitFor();
  await pause();
  await pause();
}

// openComposite は、テナントの列 tenant_id を端に持つ複合の外部キー child.(parent_ref, tenant_id) の行を押して ER 図に移る
async function openComposite(page, pause) {
  await pause();
  await openRow(page, pause, "child.(parent_ref, tenant_id)");
}

async function openTwoRows(page, pause) {
  await pause();
  await openRow(page, pause, "orders.billing_ref");
  await page.goBack();
  await states(page).waitFor();
  await pause();
  await openRow(page, pause, "order_items.order_id");
}

export const relationsListScenes = {
  // デザインの Relations と同じ 1440px の幅。① は状態ごとの数、② はテーブル名で絞る欄、③ は関連の一覧
  relations: {
    page: relationsPage,
    viewport: { width: 1440, height: 900 },
    marks: (page) => [states(page), page.locator(".relations-search"), page.getByRole("table")],
    corner: "bottom-right",
  },
  // 「推定」と「order」で絞った一覧。① は押した「推定」、② は入れた「order」、③ は残った行
  "relations-filtered": {
    page: relationsPage,
    viewport: { width: 1440, height: 900 },
    act: (page, pause) => filter(page, pause),
    marks: (page) => [
      states(page).getByRole("button", { name: /^推定/u }),
      page.locator(".relations-search"),
      page.getByRole("rowgroup").nth(1),
    ],
    corner: "bottom-right",
  },
  // 列の名前に「, 」がある複合の外部キー 2 つ（source の「a, b」と c、a と「b, c」）。① と ② はその 2 行の指している列。
  // examples/postgres には無いので、PR #151 の見直しで使ったスキーマで書き出したサイトで開く
  "relations-composite-comma": {
    page: relationsPage,
    viewport: { width: 1440, height: 900 },
    marks: (page) => {
      const from = page.locator(".relations-from").filter({ hasText: /^source\./u });
      return [from.nth(0), from.nth(1)];
    },
    corner: "bottom-right",
  },
  // 最後の版で消したテーブルの外部キーの鍵で ER 図を開いた後の画面。① は「テナントの列」。一覧にはその行が無いので、行のリンク
  // （relationLink）と同じ形の # で開く。examples/postgres には無いので、PR #151 の見直しで draft_notes を足して消す版を足した
  // 写しで書き出したサイトで開く
  "relations-open-dropped": {
    page: `index.html#${new URLSearchParams({ view: "full", relation: droppedKey }).toString()}`,
    viewport: { width: 1440, height: 900 },
    act: (page, pause) => pause(),
    marks: (page) => [page.getByRole("checkbox", { name: "テナントの列" }).locator("..")],
    corner: "bottom-right",
  },
  // 端の列にテナントの列がある複合の外部キーの行を押して開いた ER 図。① は「テナントの列」、② は選んだ線。examples/postgres には
  // 無いので、PR #151 の見直しで使ったスキーマ（child.(parent_ref, tenant_id) が parent.(id, tenant_id) を指す）で書き出したサイトで開く
  "relations-open-composite-tenant": {
    page: relationsPage,
    viewport: { width: 1440, height: 900 },
    act: (page, pause) => openComposite(page, pause),
    marks: (page) => [
      page.getByRole("checkbox", { name: "テナントの列" }).locator(".."),
      page.locator(".diagram-line--selected path").first(),
    ],
    corner: "bottom-right",
  },
  // 行を押して ER 図でその関連を選んだ画面に移る。記録だけの確認済み（orders.billing_ref）を押し、戻って推定（order_items.order_id）を押す
  "relations-open-er": {
    page: relationsPage,
    viewport: { width: 1440, height: 900 },
    video: true,
    act: (page, pause) => openTwoRows(page, pause),
    corner: "bottom-left",
  },
};
