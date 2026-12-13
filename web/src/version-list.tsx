import type { VersionItem } from "./page-data";
import { summaryText } from "./version-summary";

// VersionList は、左の版の一覧。版ごとの ER 図のファイルへのリンクを古い順に並べ、開いている版に aria-current を付ける。
export function VersionList({ versions, current }: { versions: VersionItem[]; current: string | null }) {
  return (
    <nav className="version-list" aria-labelledby="version-list-title">
      <div className="version-list-title" id="version-list-title">
        版(古い順)
      </div>
      <ol className="version-list-items">
        {versions.map((v) => (
          <li key={v.version}>
            <a className="version-item" href={v.href} aria-current={v.version === current ? "page" : undefined}>
              <span className="version-item-name">{v.version}</span>
              <span className="version-item-summary">{summaryText(v.summary)}</span>
            </a>
          </li>
        ))}
      </ol>
    </nav>
  );
}
