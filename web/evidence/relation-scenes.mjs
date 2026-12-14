// 関連の線と多重度（#22）を撮る場面。scenes.mjs が、差分のみの図を開く版 diffVersionPage を渡して取り込む。

export function relationScenes(diffVersionPage) {
  return {
    // 関連の線と多重度（#22）。① は多重度の凡例、② ③ は線の両端の列、④ は削除したテーブルの線の端
    "er-relation-lines": {
      page: diffVersionPage,
      viewport: { width: 1280, height: 900 },
      marks: (page) => [
        page.getByRole("list", { name: "多重度" }),
        page.getByRole("article", { name: /^invoices/u }).locator(".diagram-row--link-right"),
        page.getByRole("article", { name: "customers 取引先" }).locator(".diagram-row--link-left"),
        page.getByRole("article", { name: /^legacy_bills/u }).locator(".diagram-row--link-right"),
      ],
      corner: "bottom-left",
    },
    // 一覧・図・パネルが 1 行に収まらない幅。① は図
    "er-relation-lines-narrow": {
      page: diffVersionPage,
      viewport: { width: 1000, height: 900 },
      marks: (page) => [page.locator(".diagram")],
      corner: "bottom-left",
    },
    // er-relation-shapes は、examples/postgres の写しに、1:1・自分を指す・指し合う・主キーでない列を指す外部キーを足す版（1.0.26）を
    // 足して書き出したサイトで開く。① は 1:1 の invoice_settings、② は自分を指す categories、③ は主キーでない列を指す先の coupons
    "er-relation-shapes": {
      page: "er-1.0.26.html",
      viewport: { width: 1900, height: 900 },
      marks: (page) => [
        page.getByRole("article", { name: /^invoice_settings/u }),
        page.getByRole("article", { name: /^categories/u }),
        page.getByRole("article", { name: /^coupons/u }),
      ],
      corner: "bottom-left",
    },
    // er-relation-self-loop・er-relation-drop-target・er-relation-drop-target-column は、PR #136 の見直し 1 回目で撮った。
    // examples/postgres の写しに、同じ列を指す自分への外部キー（1.0.26）と、指される側のテーブルや列を消す版（1.0.27）を足して書き出したサイトで開く。
    // ① は self_loop.id から self_loop.id への線
    "er-relation-self-loop": {
      page: "er-1.0.26.html",
      viewport: { width: 1600, height: 900 },
      marks: (page) => [
        page
          .getByRole("img", { name: /self_loop\.id から self_loop\.id へ/u })
          .locator("path")
          .first(),
      ],
      corner: "bottom-left",
    },
    // ① は残った old_ref、② は消した old_parent。外部キーは DROP TABLE old_parent CASCADE で消えた
    "er-relation-drop-target": {
      page: "er-1.0.27.html",
      viewport: { width: 1600, height: 900 },
      marks: (page) => [
        page.getByRole("article", { name: /^old_ref/u }),
        page.getByRole("article", { name: /^old_parent/u }),
      ],
      corner: "bottom-left",
    },
    // ① は消した old_child、② は同じ版で code の列を消した live_parent
    "er-relation-drop-target-column": {
      page: "er-1.0.27.html",
      viewport: { width: 1600, height: 900 },
      marks: (page) => [
        page.getByRole("article", { name: /^old_child/u }),
        page.getByRole("article", { name: /^live_parent/u }),
      ],
      corner: "bottom-left",
    },
    // er-relation-added-row・er-relation-rename-drop は、PR #136 の見直し 2 回目で撮った。
    // ① は足した invoices の、線の端の customer_id の行
    "er-relation-added-row": {
      page: diffVersionPage,
      viewport: { width: 1280, height: 900 },
      marks: (page) => [page.getByRole("article", { name: /^invoices/u }).locator(".diagram-row--link-right")],
      corner: "bottom-left",
    },
    // er-relation-rename-drop は、examples/postgres の写しに、文字列の列を指す外部キー（1.0.26）と、その外部キーを消し、
    // 同じ版で両側の列の名前を変える版（1.0.27）を足して書き出したサイトで開く。① は消えた外部キーの線、② は名前を変えた
    // children.legacy_parent_code、③ は名前を変えた parents.slug
    "er-relation-rename-drop": {
      page: "er-1.0.27.html",
      viewport: { width: 1280, height: 900 },
      marks: (page) => [
        page
          .getByRole("img", { name: /^削除した children\./u })
          .locator("path")
          .first(),
        page.getByRole("article", { name: /^children/u }).locator(".diagram-row", { hasText: "legacy_parent_code" }),
        page.getByRole("article", { name: /^parents/u }).locator(".diagram-row", { hasText: "slug" }),
      ],
      corner: "bottom-left",
    },
    // er-full-relation-lines は、er-relation-self-loop と同じ写しに、主キーでない列を指す外部キーのある 2 つのテーブルを足す版（1.0.28）と、
    // それらを変えない版（1.0.29）を足して書き出したサイトで開く。全体の図の線（#22）。① は 3 本の線が入る customers、
    // ② は変わっていないテーブルの主キーでない列を指す線の先の codes、③ は自分の同じ列を指す self_loop
    "er-full-relation-lines": {
      page: "er-1.0.29.html#view=full",
      viewport: { width: 1440, height: 2000 },
      marks: (page) => [
        page.getByRole("article", { name: /^customers/u }),
        page.getByRole("article", { name: /^codes/u }),
        page.getByRole("article", { name: /^self_loop/u }),
      ],
      corner: "bottom-left",
    },
  };
}
