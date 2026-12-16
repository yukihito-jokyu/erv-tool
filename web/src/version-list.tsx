import { useLayoutEffect, useRef } from "react";

import type { VersionItem } from "./page-data";
import type { ViewState } from "./view-state";
import { defaultView, withView } from "./view-state";
import { summaryText } from "./version-summary";

const half = 2;

// VersionList は、左の版の一覧。版ごとの ER 図のファイルへのリンクを古い順に並べ、開いている版に aria-current を付ける。
// リンクは、表示 view を持ち越す。版を横 1 列に並べる狭い幅（#23）では、開いたとき（字の形を読み込んだ後も）と、幅を狭めて横 1 列に変わったときに、
// 開いている版が真ん中に来るよう一覧を横にスクロールする。横 1 列のまま大きさが変わっても、利用者が動かした位置は変えない。
// 縦に並べる幅では、一覧は横にスクロールしないので変わらない。
export function VersionList({
  versions,
  current,
  view = defaultView,
}: {
  versions: VersionItem[];
  current: string | null;
  view?: ViewState;
}) {
  const listRef = useRef<HTMLOListElement>(null);
  useLayoutEffect(() => {
    const list = listRef.current;
    if (list === null) {
      return;
    }
    const center = () => {
      const item = list.querySelector('[aria-current="page"]');
      if (item === null) {
        return;
      }
      const listBox = list.getBoundingClientRect();
      const itemBox = item.getBoundingClientRect();
      list.scrollLeft += itemBox.left - listBox.left - (listBox.width - itemBox.width) / half;
    };
    center();
    // 字の形（fonts.css の font-display: swap）が後から読み込まれると、版の幅が変わり、真ん中からずれる。一覧の大きさは
    // 変わらず ResizeObserver では知れないので、読み込みを待って寄せ直す。それまでに利用者が動かした位置は変えない
    let open = true;
    const centered = list.scrollLeft;
    // jsdom には document.fonts が無い
    const centerAfterFonts = async () => {
      await document.fonts.ready;
      if (open && list.scrollLeft === centered) {
        center();
      }
    };
    if ("fonts" in document) {
      void centerAfterFonts();
    }
    // jsdom には ResizeObserver が無い
    if (typeof ResizeObserver === "undefined") {
      return () => {
        open = false;
      };
    }
    let wide = list.scrollWidth > list.clientWidth;
    const observer = new ResizeObserver(() => {
      const nowWide = list.scrollWidth > list.clientWidth;
      if (nowWide && !wide) {
        center();
      }
      wide = nowWide;
    });
    observer.observe(list);
    return () => {
      open = false;
      observer.disconnect();
    };
  }, []);
  return (
    <nav className="version-list" aria-labelledby="version-list-title">
      <div className="version-list-title" id="version-list-title">
        版(古い順)
      </div>
      <ol ref={listRef} className="version-list-items">
        {versions.map((v) => (
          <li key={v.version}>
            <a
              className="version-item"
              href={withView(v.href, view)}
              aria-current={v.version === current ? "page" : undefined}
            >
              <span className="version-item-name">{v.version}</span>
              <span className="version-item-summary">{summaryText(v.summary)}</span>
            </a>
          </li>
        ))}
      </ol>
    </nav>
  );
}
