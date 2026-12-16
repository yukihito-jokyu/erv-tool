// SQL の動きの画面に出す言葉。段階の名前とカードの見出しは、Go が出した段階の種類・句・FROM の項目・並べ方から作る。
// SQL を読み直す決まりはここに持たない（どの列を使うか・並べ方は Go の domain が読む）。
import type { Card, DropReason, Order, SqlColumn, SqlSource, Stage } from "./sql-flow-data";
import { partLabel } from "./sql-flow-steps";
import type { Step } from "./sql-flow-steps";

// sourceLabel は、FROM の項目の呼び名。表などはその名前、副問い合わせ（括弧で始まるもの）は別名にする。
export function sourceLabel(source: SqlSource): string {
  return source.relation.startsWith("(") && source.alias !== "" ? source.alias : source.relation;
}

// sourceRef は、SQL の中でその項目を指す名前。別名が無ければ表の名前。
function sourceRef(source: SqlSource): string {
  return source.alias === "" ? source.relation : source.alias;
}

function orderName(order: Order, clause: string): string {
  const keys = order.keys.map((k) => `${k.expr} の${k.desc ? "大きい" : "小さい"}順`).join("、");
  const sorted = keys === "" ? "" : `${keys}に `;
  if (order.limit !== "" && order.offset !== "") {
    return `${sorted}${order.offset} 件を飛ばして ${order.limit} 件に絞る`;
  }
  if (order.limit !== "") {
    return `${sorted}${order.limit} 件に絞る`;
  }
  if (order.offset !== "") {
    return `${sorted}${order.offset} 件を飛ばす`;
  }
  return keys === "" ? `絞らない ${clause}` : `${keys}に並べる`;
}

function readName(stage: Stage, sources: SqlSource[]): string {
  const read = stage.cards.filter((c) => c.kind === "read").map((c) => sources[c.source]);
  return `${read.map((s) => (s === undefined ? "?" : sourceLabel(s))).join(" と ")} を読む`;
}

// targetLabel は、UPDATE・DELETE の対象（FROM の項目 0）の呼び名。
function targetLabel(sources: SqlSource[]): string {
  const target = sources[0];
  return target === undefined ? "?" : sourceLabel(target);
}

function joinName(stage: Stage, sources: SqlSource[]): string {
  const joined = sources[stage.joined];
  return `${joined === undefined ? stage.clause : sourceLabel(joined)} を結合する`;
}

// stageNames は、段階の種類ごとの、段階の一覧に出す名前の作り方。
const stageNames: Record<Stage["kind"], (stage: Stage, sources: SqlSource[]) => string> = {
  read: readName,
  join: joinName,
  filter: (stage) => `条件 ${stage.clause}`,
  group: (stage) => `${stage.clause} でまとめる`,
  having: (stage) => `まとめた後の条件 ${stage.clause}`,
  select: () => "列を選ぶ",
  order: (stage) => (stage.order === null ? `並べて絞る ${stage.clause}` : orderName(stage.order, stage.clause)),
  combine: (stage) => `${stage.clause} で合わせる`,
  update: (_stage, sources) => `${targetLabel(sources)} を書き換える`,
  delete: (_stage, sources) => `${targetLabel(sources)} から消す`,
  whole: () => "SQL を流す",
};

// stageName は、段階の一覧に出す段階の名前。
export function stageName(stage: Stage, sources: SqlSource[]): string {
  return stageNames[stage.kind](stage, sources);
}

// cardSources は、カードの列が持つ FROM の項目の番号を、出てくる順に返す。
function cardSources(card: Card): number[] {
  return [...new Set(card.columns.map((c) => c.source).filter((s) => s >= 0))];
}

// resultTitle は、結果のカードの見出し。UPDATE・DELETE では、対象の書き換えた後のテーブル。
function resultTitle(stage: Stage, sources: SqlSource[]): string {
  if (stage.kind === "update") {
    return `書き換えた後の ${targetLabel(sources)}`;
  }
  return stage.kind === "delete" ? `消した後の ${targetLabel(sources)}` : "結果";
}

// readTitle は、読む行のカードの見出し。表などの名前に、違えば別名を添える。
function readTitle(card: Card, sources: SqlSource[]): string {
  const source = sources[card.source];
  if (source === undefined) {
    return "?";
  }
  const label = sourceLabel(source);
  return source.alias === "" || label === source.alias ? label : `${label} ${source.alias}`;
}

// middleTitle は、途中の段階の行のカードの見出し。
function middleTitle(card: Card, stage: Stage, sources: SqlSource[]): string {
  if (stage.kind === "combine") {
    return "合わせた行";
  }
  if (stage.kind === "group" || stage.kind === "having") {
    return "まとめた行";
  }
  const refs = cardSources(card).map((s) => (sources[s] === undefined ? "?" : sourceRef(sources[s])));
  if (refs.length === 0) {
    return "列を選んだ行";
  }
  return refs.length === 1 ? `${refs[0]} の行` : `${refs.join(" と ")} を結合した行`;
}

// noOwner は、部分を持たない SELECT。
const noOwner: Pick<Step, "parts" | "path"> = { parts: [], path: "" };

// cardTitle は、カードの見出し。owner は、段階を持つ SELECT の部分と道筋で、腕の結果のカードの見出しに使う。
export function cardTitle(card: Card, stage: Stage, sources: SqlSource[], owner = noOwner): string {
  switch (card.kind) {
    case "result": {
      return resultTitle(stage, sources);
    }
    case "part": {
      return `${partLabel(owner.parts, card.source, owner.path)} の結果`;
    }
    case "read": {
      return readTitle(card, sources);
    }
    case "middle": {
      return middleTitle(card, stage, sources);
    }
  }
}

export const cardBadges: Record<Card["kind"], string> = { read: "読む", part: "腕", middle: "途中", result: "結果" };

// dropTexts は、外れた理由の種類ごとの言葉。null は、理由の句（条件・HAVING）をそのまま出すもの。
const dropTexts: Record<DropReason, string | null> = {
  "": "",
  "no-partner": "結合の相手が無い",
  "outside-limit": "件数の外",
  condition: null,
  having: null,
};

// dropLabel は、外れた行に添える理由。
export function dropLabel(drop: DropReason, clause: string): string {
  return dropTexts[drop] ?? clause;
}

// usedBy は、カードの列 column を、見せたい列として使うか。途中の段階の行のカードは、結合と条件の段階なら、
// その段階の句が使う列にする（分からなければ SQL 全体で使う列）。読む行のカードは、SQL 全体で別名を付けて使う列にする。
function usedBy(card: Card, stage: Stage, sources: SqlSource[]): (column: SqlColumn) => boolean {
  if (card.kind === "middle" && stage.columns.length > 0) {
    return (column) => stage.columns.some((c) => c.source === column.source && c.name === column.name);
  }
  return (column) => sources[column.source]?.columns.includes(column.name) ?? false;
}

// visibleColumns は、カードに出す列の番号。all でなければ、FROM の項目の列のうち、項目の最初の列（主キーであることが多い）と
// 使う列（usedBy）と、書き換えた行で値が変わった列（トリガーが書き換えた列を含む）だけにする。SELECT の列は全部出す。
export function visibleColumns(card: Card, stage: Stage, sources: SqlSource[], all: boolean): number[] {
  const firsts = new Set(cardSources(card).map((s) => card.columns.findIndex((c) => c.source === s)));
  const changed = new Set(card.rows.flatMap((r) => r.changed));
  const used = usedBy(card, stage, sources);
  return card.columns.flatMap((c, i) => (all || c.source < 0 || firsts.has(i) || changed.has(i) || used(c) ? [i] : []));
}

// columnLabel は、列の見出し。FROM の項目を 2 つ以上持つカードでは、「別名.列」にする。
export function columnLabel(card: Card, column: SqlColumn, sources: SqlSource[]): string {
  const source = sources[column.source];
  if (source === undefined || cardSources(card).length <= 1) {
    return column.name;
  }
  return `${sourceRef(source)}.${column.name}`;
}
