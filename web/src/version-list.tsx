import type { VersionItem } from "./page-data";
import type { ViewState } from "./view-state";
import { defaultView, withView } from "./view-state";
import { summaryText } from "./version-summary";

// VersionList は、左の版の一覧。版ごとの ER 図のファイルへのリンクを古い順に並べ、開いている版に aria-current を付ける。
// リンクは、表示 view を持ち越す。
export function VersionList({
  versions,
  current,
  view = defaultView,
}: {
  versions: VersionItem[];
  current: string | null;
  view?: ViewState;
}) {
  return (
    <nav className="version-list" aria-labelledby="version-list-title">
      <div className="version-list-title" id="version-list-title">
        版(古い順)
      </div>
      <ol className="version-list-items">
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
