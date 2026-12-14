import { ErPage } from "./er-page";
import { SubHeader } from "./header";
import { HistoryPage } from "./history";
import type { OtherPageData, PageData } from "./page-data";
import { SqlFlowPage } from "./sql-flow";

const titles: Record<OtherPageData["screen"], string> = {
  relations: "リレーション定義",
};

export function App({ data }: { data: PageData }) {
  if (data.screen === "er") {
    return <ErPage data={data} />;
  }
  if (data.screen === "history") {
    return <HistoryPage data={data} />;
  }
  if (data.screen === "sqlFlow") {
    return <SqlFlowPage data={data} />;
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
