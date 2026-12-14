import { useEffect, useState } from "react";

import { drawnLines } from "./drawing";
import type { Selection } from "./er-diff";
import type { ErPageData, ForeignKey } from "./page-data";
import { chosenLine } from "./relation-focus";
import type { Line } from "./relation-lines";
import type { RelationSelection } from "./relation-svg";
import type { ViewState } from "./view-state";
import { readRelationKey, readViewState, viewHash } from "./view-state";

// Picked は、図とパネルで選んだもの。テーブル（#20）か関連の線（#29）のどちらか 1 つで、選んでいなければ null。
// 関連は線の外部キーで見分ける。# には載せない（テーブルの選択と同じ）。
type Picked = { kind: "table"; id: string } | { kind: "relation"; foreignKey: ForeignKey } | null;

// linkedRelation は、リレーション定義の画面の行から開いたとき（URL の # の relation）に選ぶ関連の線。鍵が同じで、版で
// 消えていない線。tenant は、線の端の列にテナントの列があるか。無ければ null。
function linkedRelation(data: ErPageData, hash: string): { foreignKey: ForeignKey; tenant: boolean } | null {
  const key = readRelationKey(hash);
  if (key === null) {
    return null;
  }
  const tables = [...data.diagram, ...data.unchanged];
  const isTenant = (id: string, names: string[]) =>
    tables.some((t) => t.id === id && t.columns.some((c) => c.tenant && names.includes(c.name)));
  for (const t of tables) {
    const foreignKey = t.foreignKeys.find((fk) => fk.key === key && !fk.dropped);
    if (foreignKey !== undefined) {
      return {
        foreignKey,
        tenant: isTenant(t.id, foreignKey.columns) || isTenant(foreignKey.table, foreignKey.referencedColumns),
      };
    }
  }
  return null;
}

// linkedView は、URL の # の表示。行から開いた関連の端にテナントの列があれば、隠したテナントの列では線を描かないので、
// テナントの列を出す。
export function linkedView(data: ErPageData, hash: string): ViewState {
  const view = readViewState(hash);
  return linkedRelation(data, hash)?.tenant === true ? { ...view, tenants: true } : view;
}

// usePicked は、ER 図の画面で選んだテーブルか関連を持つ。リレーション定義の画面の行から開いたときは、その関連を選んで始め、
// # から relation を消す（選んだものは # に残さない。#29）。同じものをもう一度選ぶか、Esc で外す。line は選んだ関連の線で、
// view の表示でその線を描かなくなれば外して undefined にする（版の説明に戻す）。clear は選んだものを外す。
export function usePicked(
  data: ErPageData,
  view: ViewState,
): { selection: Selection; relationSelection: RelationSelection; line: Line | undefined; clear: () => void } {
  const [picked, setPicked] = useState<Picked>(() => {
    const linked = linkedRelation(data, globalThis.location.hash);
    return linked === null ? null : { kind: "relation", foreignKey: linked.foreignKey };
  });
  useEffect(() => {
    const { hash, pathname, search } = globalThis.location;
    if (readRelationKey(hash) !== null) {
      globalThis.history.replaceState(null, "", pathname + search + viewHash(linkedView(data, hash)));
    }
  }, [data]);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setPicked(null);
      }
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
    };
  }, []);
  const onSelect = (id: string) => {
    setPicked((current) => (current?.kind === "table" && current.id === id ? null : { kind: "table", id }));
  };
  const onSelectRelation = (foreignKey: ForeignKey) => {
    setPicked((current) =>
      current?.kind === "relation" && current.foreignKey === foreignKey ? null : { kind: "relation", foreignKey },
    );
  };
  const line = picked?.kind === "relation" ? chosenLine(drawnLines(data, view), picked.foreignKey) : undefined;
  // 表示を変えて選んだ線を描かなくなったら、描いている間に外す（React の、描くときに前の値から state を直す書き方）。
  // 描き直しても、黙って選び直さない
  if (picked?.kind === "relation" && line === undefined) {
    setPicked(null);
  }
  return {
    selection: { selected: picked?.kind === "table" ? picked.id : null, onSelect },
    relationSelection: { selected: line?.relation.foreignKey ?? null, onSelect: onSelectRelation },
    line,
    clear: () => {
      setPicked(null);
    },
  };
}
