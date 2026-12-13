import { ErDiff, Legend } from "./er-diff";
import { ErHeader, SubHeader } from "./header";
import type { OtherPageData, PageData } from "./page-data";
import { VersionList } from "./version-list";

const titles: Record<OtherPageData["screen"], string> = {
  relations: "リレーション定義",
  history: "変更履歴",
  sqlFlow: "SQL の動き",
};

export function App({ data }: { data: PageData }) {
  if (data.screen === "er") {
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
            {data.version !== null && <ErDiff tables={data.diagram} />}
          </main>
        </div>
      </div>
    );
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
