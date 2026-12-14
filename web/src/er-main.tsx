import type { Selection } from "./er-diff";
import { ErDiff, Legend } from "./er-diff";
import { ErFull } from "./er-full";
import { fullTables } from "./drawing";
import type { ErPageData } from "./page-data";
import type { RelationSelection } from "./relation-svg";
import { Segmented } from "./segmented";
import type { ColumnMode, ViewState } from "./view-state";

const columnOptions: ReadonlyArray<{ value: ColumnMode; text: string }> = [
  { value: "keys", text: "主キーと変更" },
  { value: "all", text: "すべての列" },
];

// ErMain は、版の ER 図。表示範囲が全体なら版にある全部のテーブルを帯ごとに、差分のみなら変わったテーブルを出す。
// 全体には版で消したテーブルを出さず、その枠を空けておく（#16）。
export function ErMain({
  data,
  version,
  view,
  setView,
  hashReads,
  selection,
  relationSelection,
}: {
  data: ErPageData;
  version: string;
  view: ViewState;
  setView: (update: (current: ViewState) => ViewState) => void;
  hashReads: number;
  selection: Selection;
  relationSelection: RelationSelection;
}) {
  if (view.view === "diff") {
    return (
      <main className="main">
        <div className="main-head">
          <h1 className="title">{version}</h1>
          <Legend />
        </div>
        <ErDiff
          tables={data.diagram}
          tenants={view.tenants}
          inferred={view.inferred}
          selection={selection}
          relationSelection={relationSelection}
        />
      </main>
    );
  }
  const tables = fullTables(data);
  return (
    <main className="main">
      <div className="main-head">
        <h1 className="title">
          {version}
          <span className="title-note">全体・{tables.length} テーブル</span>
        </h1>
        <div className="column-mode">
          列
          <Segmented
            label="箱に出す列"
            options={columnOptions}
            value={view.columns}
            onChange={(next) => {
              setView((current) => ({ ...current, columns: next }));
            }}
            className="seg--columns"
          />
        </div>
      </div>
      {/* # を読み直したら図を開き直し、倍率と位置を # から当てる。スクロールが止まるのを待っている古い位置は捨てる */}
      <ErFull
        key={hashReads}
        groups={data.groups}
        tables={tables}
        columns={view.columns}
        tenants={view.tenants}
        inferred={view.inferred}
        selection={selection}
        relationSelection={relationSelection}
        zoom={view.zoom}
        onZoom={(zoom) => {
          setView((current) => ({ ...current, zoom }));
        }}
      />
    </main>
  );
}
