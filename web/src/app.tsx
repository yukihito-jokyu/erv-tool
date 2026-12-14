import { useEffect, useRef, useState } from "react";

import type { Selection } from "./er-diff";
import { ErDiff } from "./er-diff";
import { Legend } from "./legend";
import { ErFull } from "./er-full";
import { ErHeader, SubHeader } from "./header";
import { HistoryPage } from "./history";
import type { ErPageData, OtherPageData, PageData } from "./page-data";
import { Segmented } from "./segmented";
import { VersionList } from "./version-list";
import { VersionPanel } from "./version-panel";
import type { ColumnMode, ViewState } from "./view-state";
import { readViewState, viewHash } from "./view-state";

const columnOptions: ReadonlyArray<{ value: ColumnMode; text: string }> = [
  { value: "keys", text: "主キーと変更" },
  { value: "all", text: "すべての列" },
];

// useViewState は、URL の # に載せた表示の切り替え。変えたら # を書き換え、版のリンクで持ち越せるようにする。
// 利用者が # を書き換えたとき（アドレス欄や戻る）も読み直し、読み直した回数 reads を数える。
// 変えるときは、今の表示から次の表示を作る関数を渡す。スクロールが止まってから位置を知らせるときのように、
// 前に描いたときの表示を持つ関数から呼ばれても、その後の切り替えを消さない。
function useViewState(): [ViewState, (update: (current: ViewState) => ViewState) => void, number] {
  const [view, setView] = useState(() => readViewState(globalThis.location.hash));
  const [reads, setReads] = useState(0);
  const latest = useRef(view);
  useEffect(() => {
    const onHash = () => {
      latest.current = readViewState(globalThis.location.hash);
      setView(latest.current);
      setReads((count) => count + 1);
    };
    globalThis.addEventListener("hashchange", onHash);
    return () => {
      globalThis.removeEventListener("hashchange", onHash);
    };
  }, []);
  const change = (update: (current: ViewState) => ViewState) => {
    const next = update(latest.current);
    latest.current = next;
    setView(next);
    const { pathname, search } = globalThis.location;
    globalThis.history.replaceState(null, "", pathname + search + viewHash(next));
  };
  return [view, change, reads];
}

const titles: Record<OtherPageData["screen"], string> = {
  relations: "リレーション定義",
  sqlFlow: "SQL の動き",
};

// ErMain は、版の ER 図。表示範囲が全体なら版にある全部のテーブルを帯ごとに、差分のみなら変わったテーブルを出す。
// 全体には版で消したテーブルを出さず、その枠を空けておく（#16）。
function ErMain({
  data,
  version,
  view,
  setView,
  hashReads,
  selection,
}: {
  data: ErPageData;
  version: string;
  view: ViewState;
  setView: (update: (current: ViewState) => ViewState) => void;
  hashReads: number;
  selection: Selection;
}) {
  if (view.view === "diff") {
    return (
      <main className="main">
        <div className="main-head">
          <h1 className="title">{version}</h1>
          <Legend />
        </div>
        <ErDiff tables={data.diagram} tenants={view.tenants} inferred={view.inferred} selection={selection} />
      </main>
    );
  }
  const tables = [...data.diagram.filter((t) => t.status !== "dropped"), ...data.unchanged];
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
        zoom={view.zoom}
        onZoom={(zoom) => {
          setView((current) => ({ ...current, zoom }));
        }}
      />
    </main>
  );
}

// ErPage は、ER 図の画面。図とパネルで選んだテーブルと、表示の切り替えを持つ。Esc で選んだものを外す。
function ErPage({ data }: { data: ErPageData }) {
  const [selected, setSelected] = useState<string | null>(null);
  const [view, setView, hashReads] = useViewState();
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
      <ErHeader
        data={data}
        view={view}
        onView={(next) => {
          setView((current) => ({ ...current, view: next }));
        }}
        onInferred={(shown) => {
          setView((current) => ({ ...current, inferred: shown }));
        }}
        onTenants={(shown) => {
          setView((current) => ({ ...current, tenants: shown }));
        }}
      />
      <div className="er-body">
        <VersionList versions={data.versions} current={data.version} view={view} />
        {data.version === null ? (
          <main className="main">
            <div className="main-head">
              <h1 className="title">版がありません</h1>
            </div>
          </main>
        ) : (
          <ErMain
            data={data}
            version={data.version}
            view={view}
            setView={setView}
            hashReads={hashReads}
            selection={{ selected, onSelect }}
          />
        )}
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
  if (data.screen === "history") {
    return <HistoryPage data={data} />;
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
