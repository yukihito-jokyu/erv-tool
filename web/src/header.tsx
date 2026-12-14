import type { ErPageData, Links } from "./page-data";
import { Segmented } from "./segmented";
import type { ViewMode, ViewState } from "./view-state";
import { withView } from "./view-state";

const viewOptions: ReadonlyArray<{ value: ViewMode; text: string }> = [
  { value: "diff", text: "差分のみ" },
  { value: "full", text: "全体" },
];

const chevronLeft = "M15 6l-6 6 6 6";
const chevronRight = "M9 6l6 6-6 6";

function Chevron({ path }: { path: string }) {
  return (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d={path} />
    </svg>
  );
}

function Brand() {
  return (
    <div className="brand">
      <span className="brand-mark" aria-hidden="true" />
      erv
    </div>
  );
}

function VersionStep({ href, label, path }: { href: string | null; label: string; path: string }) {
  if (href === null) {
    return (
      <button type="button" className="iconbtn" aria-label={label} disabled>
        <Chevron path={path} />
      </button>
    );
  }
  return (
    <a className="iconbtn" href={href} aria-label={label}>
      <Chevron path={path} />
    </a>
  );
}

// ErHeader は、ER 図の画面のヘッダ。前後の版へのリンクは、表示 view を持ち越す。版があれば表示範囲と「推定の関連」の
// 切り替えを出し、設定にテナントの列の型があれば「テナントの列」の切り替えも出す。
export function ErHeader({
  data,
  view,
  onView,
  onInferred,
  onTenants,
}: {
  data: ErPageData;
  view: ViewState;
  onView: (view: ViewMode) => void;
  onInferred: (shown: boolean) => void;
  onTenants: (shown: boolean) => void;
}) {
  const step = (href: string | null) => (href === null ? null : withView(href, view));
  return (
    <header className="header">
      <Brand />
      <div className="version-step">
        <VersionStep href={step(data.prev)} label="前の版" path={chevronLeft} />
        <span className="version-current">{data.version ?? "版なし"}</span>
        <VersionStep href={step(data.next)} label="次の版" path={chevronRight} />
      </div>
      {data.version !== null && (
        <Segmented label="表示範囲" options={viewOptions} value={view.view} onChange={onView} className="seg--view" />
      )}
      {data.version !== null && (
        <label className="check">
          <input
            type="checkbox"
            checked={view.inferred}
            onChange={(event) => {
              onInferred(event.target.checked);
            }}
          />
          推定の関連
        </label>
      )}
      {data.version !== null && data.tenantColumns && (
        <label className="check">
          <input
            type="checkbox"
            checked={view.tenants}
            onChange={(event) => {
              onTenants(event.target.checked);
            }}
          />
          テナントの列
        </label>
      )}
      <div className="spacer" />
      <nav className="screen-links" aria-label="ほかの画面">
        <a className="quietbtn" href={data.links.relations}>
          リレーション定義
        </a>
        <a className="quietbtn" href={data.links.history}>
          変更履歴
        </a>
        <a className="quietbtn" href={data.links.sqlFlow}>
          SQL の動き
        </a>
      </nav>
    </header>
  );
}

export function SubHeader({ links }: { links: Links }) {
  return (
    <header className="header">
      <a className="back-link" href={links.er}>
        <Chevron path={chevronLeft} />
        ER 図
      </a>
      <span className="sub-brand">erv</span>
    </header>
  );
}
