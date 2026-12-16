import { useEffect, useRef, useState } from "react";

import { ErMain } from "./er-main";
import { ErHeader } from "./header";
import type { ErPageData } from "./page-data";
import { linkedView, usePicked } from "./picked";
import { SidePanel } from "./relation-panel";
import { VersionList } from "./version-list";
import type { ViewState } from "./view-state";
import { readViewState, viewHash } from "./view-state";

// useViewState は、URL の # に載せた表示の切り替え。変えたら # を書き換え、版のリンクで持ち越せるようにする。
// リレーション定義の画面の行から開いたときは、選ぶ関連を描く表示で始める（linkedView）。
// 利用者が # を書き換えたとき（アドレス欄や戻る）も読み直し、読み直した回数 reads を数える。
// 変えるときは、今の表示から次の表示を作る関数を渡す。スクロールが止まってから位置を知らせるときのように、
// 前に描いたときの表示を持つ関数から呼ばれても、その後の切り替えを消さない。
function useViewState(data: ErPageData): [ViewState, (update: (current: ViewState) => ViewState) => void, number] {
  const [view, setView] = useState(() => linkedView(data, globalThis.location.hash));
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

// ErPage は、ER 図の画面。図とパネルで選んだテーブルか関連（usePicked）と、表示の切り替えを持つ。
export function ErPage({ data }: { data: ErPageData }) {
  const [view, setView, hashReads] = useViewState(data);
  const { selection, relationSelection, line, clear } = usePicked(data, view);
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
            selection={selection}
            relationSelection={relationSelection}
          />
        )}
        <SidePanel data={data} line={line} selection={selection} onBack={clear} />
      </div>
    </div>
  );
}
