import { defineConfig } from "vitest/config";

// 書き出したフォルダを file:// で開けるよう、ES モジュールではなく IIFE の 1 ファイルにし、名前を固定する（#15）。
// HTML は Go（internal/adapter/sitefs）が書くので、Vite は JS と CSS だけを作る。出力は Go が embed するのでコミットする。
export default defineConfig({
  build: {
    outDir: "../internal/adapter/sitefs/site/assets",
    emptyOutDir: true,
    cssCodeSplit: false,
    modulePreload: false,
    rolldownOptions: {
      input: "src/main.tsx",
      output: { format: "iife", entryFileNames: "erv.js", assetFileNames: "erv[extname]" },
    },
  },
  test: {
    environment: "jsdom",
    // 関連の線の端の列の地が CSS の詳細度で消えないかを、テストで app.css を当てて確かめる（#22）
    css: { include: [/app\.css/u] },
  },
});
