import { ErHeader, SubHeader } from "./header";
import type { OtherPageData, PageData } from "./page-data";

const titles: Record<OtherPageData["screen"], string> = {
  relations: "リレーション定義",
  history: "変更履歴",
  sqlFlow: "SQL の動き",
};

// App は 1 つの画面を描く。中身（ER 図・一覧など）は後の issue で足す。今はヘッダと題だけ。
export function App({ data }: { data: PageData }) {
  if (data.screen === "er") {
    return (
      <div className="page">
        <ErHeader data={data} />
        <main className="main">
          <h1 className="title">{data.version ?? "版がありません"}</h1>
        </main>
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
