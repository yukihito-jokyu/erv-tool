// 関連の詳細の「確認済みにする」「除外する」（#30）の場面。examples/postgres で書き出したサイトの 1.0.22 で開く。

import { clickLine } from "./relation-select-scenes.mjs";

const page1022 = "er-1.0.22.html";

const inferredLine = /^order_items\.order_id から orders\.id へ/u;
const foreignKeyLine = /^orders\.customer_id から customers\.id へ/u;
const recordedLine = /^orders\.billing_ref から invoices\.invoice_no へ/u;

// クリップボードへの書き込みを許したブラウザ。許さなければ、headless の Chromium は file:// で書き込みを拒む
const clipboard = ["clipboard-read", "clipboard-write"];

const panel = (page) => page.getByRole("complementary", { name: "関連の詳細" });
const record = (page) => panel(page).locator(".relation-record");
const button = (page, name) => panel(page).getByRole("button", { name, exact: true });

// press は、線 line を選び、関連の詳細のボタン name を押す
async function press(page, line, name) {
  await clickLine(page, line);
  await button(page, name).click();
  await panel(page).locator("output").filter({ hasText: /./u }).waitFor();
}

// recordStep は、推定の線で「確認済みにする」「除外する」を順に押し、記録だけの確認済みの線を選んで「除外する」を押す
async function recordStep(page, pause) {
  await pause();
  await clickLine(page, inferredLine);
  await pause();
  await button(page, "確認済みにする").click();
  await pause();
  await button(page, "除外する").click();
  await pause();
  await press(page, recordedLine, "除外する");
  await pause();
  await clickLine(page, foreignKeyLine);
  await pause();
}

// 同じ列の組に外部キーの制約が 2 つある版（fk_edges_a・fk_edges_b）。examples ではなく、その 2 つを持つマイグレーションで
// 書き出したサイトの 1 で開く（#150 の見直し）
const pageDuplicate = "er-1.html";
const duplicateLine = /^edges\.node_id から nodes\.id へ/u;

// duplicateStep は、1 本目の線で「確認済みにする」を押し、クリップボードを拒まれて依頼文の欄が出た後、2 本目の線を選ぶ
async function duplicateStep(page, pause) {
  await pause();
  await clickLine(page, duplicateLine, 0);
  await pause();
  await button(page, "確認済みにする").click();
  await panel(page).locator("output").filter({ hasText: /./u }).waitFor();
  await pause();
  await clickLine(page, duplicateLine, 1);
  await pause();
}

export const relationRecordScenes = {
  "relation-record-duplicate-fk": {
    page: pageDuplicate,
    viewport: { width: 1920, height: 1000 },
    act: (page) => duplicateStep(page, () => Promise.resolve()),
    marks: (page) => [record(page)],
    corner: "bottom-left",
  },
  "relation-record-duplicate-fk-step": {
    page: pageDuplicate,
    video: true,
    act: (page, pause) => duplicateStep(page, pause),
    corner: "bottom-left",
  },
  "relation-record-copied": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    permissions: clipboard,
    act: (page) => press(page, inferredLine, "確認済みにする"),
    marks: (page) => [panel(page).locator(".relation-record-buttons"), panel(page).locator("output")],
    corner: "bottom-left",
  },
  "relation-record-notes": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    act: (page) => clickLine(page, foreignKeyLine),
    marks: (page) => [record(page)],
    corner: "bottom-left",
  },
  "relation-record-recorded": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    permissions: clipboard,
    act: (page) => press(page, recordedLine, "除外する"),
    marks: (page) => [record(page)],
    corner: "bottom-left",
  },
  "relation-record-denied": {
    page: page1022,
    viewport: { width: 1920, height: 1000 },
    act: (page) => press(page, inferredLine, "確認済みにする"),
    marks: (page) => [panel(page).locator("output"), panel(page).locator("textarea")],
    corner: "bottom-left",
  },
  "relation-record-step": {
    page: page1022,
    video: true,
    permissions: clipboard,
    act: (page, pause) => recordStep(page, pause),
    corner: "bottom-left",
  },
};
