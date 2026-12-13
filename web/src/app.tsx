import { useEffect, useState } from "react";

import { ErDiff, Legend } from "./er-diff";
import { ErHeader, SubHeader } from "./header";
import type { ErPageData, OtherPageData, PageData } from "./page-data";
import { VersionList } from "./version-list";
import { VersionPanel } from "./version-panel";

const titles: Record<OtherPageData["screen"], string> = {
  relations: "リレーション定義",
  history: "変更履歴",
  sqlFlow: "SQL の動き",
};

// ErPage は、ER 図の画面。図とパネルで選んだテーブルを持つ。Esc で選んだものを外す。
function ErPage({ data }: { data: ErPageData }) {
  const [selected, setSelected] = useState<string | null>(null);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setSelected(null);
      }
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
    };
  }, []);
  const onSelect = (id: string) => {
    setSelected((current) => (current === id ? null : id));
  };
  return (
    <div className="page">
      <ErHeader data={data} />
      <div className="er-body">
        <VersionList versions={data.versions} current={data.version} />
        <main className="main">
          <div className="main-head">
            <h1 className="title">{data.version ?? "版がありません"}</h1>
            {data.version !== null && <Legend />}
          </div>
          {data.version !== null && <ErDiff tables={data.diagram} selection={{ selected, onSelect }} />}
        </main>
        {data.panel !== null && (
          <VersionPanel panel={data.panel} tables={data.diagram} selected={selected} onSelect={onSelect} />
        )}
      </div>
    </div>
  );
}

export function App({ data }: { data: PageData }) {
  if (data.screen === "er") {
    return <ErPage data={data} />;
  }
  return (
    <div className="page">
      <SubHeader links={data.links} />
      <main className="main">
        <h1 className="title">{titles[data.screen]}</h1>
      </main>
    </div>
  );
}
