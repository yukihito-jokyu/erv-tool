import type { ErPageData, Links } from "./page-data";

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

// ErHeader は ER 図の画面のヘッダ。erv の印、版の前後、ほかの画面へのリンクを並べる。
export function ErHeader({ data }: { data: ErPageData }) {
  return (
    <header className="header">
      <Brand />
      <div className="version-step">
        <VersionStep href={data.prev} label="前の版" path={chevronLeft} />
        <span className="version-current">{data.version ?? "版なし"}</span>
        <VersionStep href={data.next} label="次の版" path={chevronRight} />
      </div>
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

// SubHeader は ER 図のほかの画面のヘッダ。ER 図へ戻るリンクと erv の名前を並べる。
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
