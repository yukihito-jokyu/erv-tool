import { useState } from "react";

import { SubHeader } from "./header";
import type { RelationComparison, RelationRow, RelationRowState, RelationsPageData } from "./page-data";
import type { StateFilter } from "./relations-data";
import { shownRows } from "./relations-data";
import { Segmented } from "./segmented";
import { relationLink } from "./view-state";

import "./relations.css";

const stateNames: Record<RelationRowState, string> = { confirmed: "確認済み", inferred: "推定", excluded: "除外" };

const comparisonNames: Record<Exclude<RelationComparison, "">, string> = {
  agreed: "一致",
  missed: "漏れ",
  wrong: "誤り",
};

function columnsText(table: string, columns: string[]): string {
  const list = columns.length === 1 ? (columns[0] ?? "") : `(${columns.join(", ")})`;
  return `${table}.${list}`;
}

// Row は、関連 1 つの行。ER 図に線を描く関連は、指している列を ER 図でその線を選んで開くリンクにする（行のどこを押しても移る）。
function Row({ row, erHref }: { row: RelationRow; erHref: string }) {
  const from = columnsText(row.tableLabel, row.columnLabels);
  return (
    <tr className={row.drawn ? "relations-row--linked" : undefined}>
      <td className="relations-from">
        {row.drawn ? (
          <a className="relations-link" href={relationLink(erHref, row.key)}>
            {from}
          </a>
        ) : (
          from
        )}
      </td>
      <td>
        {row.state === "excluded" ? (
          <s className="relations-muted">{columnsText(row.referencedTableLabel, row.referencedColumnLabels)}</s>
        ) : (
          columnsText(row.referencedTableLabel, row.referencedColumnLabels)
        )}
      </td>
      <td>
        <span className={`relations-badge relations-badge--${row.state}`}>{stateNames[row.state]}</span>
      </td>
      <td>
        {row.comparison === "" ? (
          <span className="relations-muted">―</span>
        ) : (
          <span className={`relations-comparison--${row.comparison}`}>{comparisonNames[row.comparison]}</span>
        )}
      </td>
      <td className="relations-grounds">
        {row.grounds.length === 0 ? "まだ確かめていません" : row.grounds.map((text) => <div key={text}>{text}</div>)}
      </td>
      <td>{row.since === "" ? <span className="relations-muted">分からない</span> : row.since}</td>
    </tr>
  );
}

// RelationsPage は、リレーション定義の画面（#31。デザインの Relations）。最後の版の関連を、Go が並べた新しく追加された順に出し、
// 状態とテーブルの名前で絞る。状態のボタンの数は版の関連の数で、テーブルの名前で絞っても変えない。
export function RelationsPage({ data }: { data: RelationsPageData }) {
  const [filter, setFilter] = useState<StateFilter>("all");
  const [query, setQuery] = useState("");
  const { counts } = data;
  const options: ReadonlyArray<{ value: StateFilter; text: string }> = [
    { value: "all", text: `すべて ${counts.all}` },
    { value: "confirmed", text: `確認済み ${counts.confirmed}` },
    { value: "inferred", text: `推定 ${counts.inferred}` },
    { value: "excluded", text: `除外 ${counts.excluded}` },
  ];
  const rows = shownRows(data.relations, filter, query);
  return (
    <div className="page">
      <SubHeader links={data.links} />
      <main className="relations">
        <h1 className="title">リレーション定義</h1>
        <div className="relations-tools">
          <Segmented label="状態で絞る" options={options} value={filter} onChange={setFilter} className="seg--state" />
          <label className="relations-search">
            <svg
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.8"
              strokeLinecap="round"
              aria-hidden="true"
            >
              <circle cx="11" cy="11" r="7" />
              <path d="M20 20l-3.5-3.5" />
            </svg>
            <span className="relations-sr">テーブル名で絞る</span>
            <input
              type="search"
              placeholder="テーブル名で絞る"
              value={query}
              onChange={(event) => {
                setQuery(event.target.value);
              }}
            />
          </label>
        </div>
        <div className="relations-card">
          <table className="relations-table">
            <thead>
              <tr>
                <th>指している列</th>
                <th>指されている先</th>
                <th>状態</th>
                <th>推定との比較</th>
                <th>根拠・理由</th>
                <th>追加した版</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <Row key={row.key} row={row} erHref={data.links.er} />
              ))}
            </tbody>
          </table>
          {rows.length === 0 && (
            <p className="relations-empty">
              {data.relations.length === 0 ? "関連がありません。" : "条件に合う関連がありません。"}
            </p>
          )}
        </div>
        <p className="relations-note">
          新しく追加された順に並んでいます。行を押すと、ER 図でその関連を選んだ画面に移ります。
          {data.relations.some((r) => !r.drawn) && "除外した関連など、ER 図に線を描かない関連は、押しても移りません。"}
        </p>
      </main>
    </div>
  );
}
