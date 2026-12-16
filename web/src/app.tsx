import { ErPage } from "./er-page";
import { HistoryPage } from "./history";
import type { PageData } from "./page-data";
import { RelationsPage } from "./relations-page";
import { SqlFlowPage } from "./sql-flow";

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
  return <RelationsPage data={data} />;
}
