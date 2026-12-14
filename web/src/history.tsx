import { useId, useState } from "react";

import { SubHeader } from "./header";
import type { HistoryRow } from "./history-rows";
import { changeRow, dataRow } from "./history-rows";
import type { HistoryPageData, HistoryVersion } from "./page-data";
import { Segmented } from "./segmented";

export type HistoryOrder = "newest" | "oldest";

const orderOptions: ReadonlyArray<{ value: HistoryOrder; text: string }> = [
  { value: "newest", text: "新しい順" },
  { value: "oldest", text: "古い順" },
];

// Row は、変更 1 つの行。札の後ろに変わったもの、前後の値（前は取り消し線。空は「なし」）、添える字を並べる。
function Row({ row }: { row: HistoryRow }) {
  return (
    <li>
      <span className={`history-badge history-badge--${row.tone}`}>{row.badge}</span> {row.target}
      {row.values !== null && (
        <>
          {" "}
          <span className="history-muted">
            <s>{row.values.before === "" ? "なし" : row.values.before}</s> →{" "}
            {row.values.after === "" ? "なし" : row.values.after}
          </span>
        </>
      )}
      {row.note !== "" && <span className="history-muted"> {row.note}</span>}
    </li>
  );
}

// VersionEntry は、版 1 つ。左に版と「ER 図を開く」、右に目的（先頭のコメント）と、スキーマの変更・データの変更の行を出す。
function VersionEntry({ version }: { version: HistoryVersion }) {
  const headingId = useId();
  const rows = [...version.changes.map((c) => changeRow(c)), ...version.data.map((d) => dataRow(d))];
  return (
    <section className="history-version" aria-labelledby={headingId}>
      <div className="history-head">
        <h2 className="history-name" id={headingId}>
          {version.version}
        </h2>
        <a className="history-open" href={version.href} aria-label={`${version.version} の ER 図を開く`}>
          ER 図を開く
        </a>
      </div>
      <div className="history-body">
        {version.description === "" ? (
          <p className="history-empty">先頭のコメントがありません。</p>
        ) : (
          <p className="history-purpose">{version.description}</p>
        )}
        {rows.length === 0 ? (
          <p className="history-empty">この版でのスキーマとデータの変更はありません。</p>
        ) : (
          <ul className="history-rows" aria-label={`${version.version} の変更`}>
            {rows.map((row, i) => (
              // 変更は種類と名前で見分けられない（継承は名前が空など）。行は版ごとに決まり、並べ替えないので位置で見分ける。
              // oxlint-disable-next-line react/no-array-index-key -- 並べ替えない一覧で、位置のほかに見分ける値が無い
              <Row key={i} row={row} />
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}

// HistoryPage は、変更履歴の画面（#32）。版ごとに目的と変更の行を出し、新しい順と古い順を切り替える。
export function HistoryPage({ data }: { data: HistoryPageData }) {
  const [order, setOrder] = useState<HistoryOrder>("newest");
  const versions = order === "oldest" ? data.versions : data.versions.toReversed();
  return (
    <div className="page">
      <SubHeader links={data.links} />
      <main className="history">
        <div className="history-top">
          <h1 className="title">変更履歴</h1>
          <Segmented label="並び順" options={orderOptions} value={order} onChange={setOrder} className="seg--order" />
        </div>
        {versions.length === 0 ? (
          <p className="history-empty">版がありません。</p>
        ) : (
          versions.map((v) => <VersionEntry key={v.version} version={v} />)
        )}
      </main>
    </div>
  );
}
