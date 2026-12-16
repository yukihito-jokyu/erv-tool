import type { Card, CardRow, SqlPart, SqlSource, Stage } from "./sql-flow-data";
import { cardBadges, cardTitle, columnLabel, dropLabel, visibleColumns } from "./sql-flow-text";

function cellText(value: string | null): string {
  return value ?? "NULL";
}

// Cell は、カードのセル 1 つ。書き換えた行で値が変わったセルは、書き換える前の値を打ち消し線で小さく添える。
function Cell({ row, i }: { row: CardRow; i: number }) {
  const value = row.values[i] ?? null;
  const changed = row.changed.includes(i);
  const classes = ["sql-cell", value === null ? "sql-cell--null" : "", changed ? "sql-cell--changed" : ""];
  return (
    <td className={classes.filter((c) => c !== "").join(" ")}>
      {changed && <s className="sql-cell-before">{cellText(row.before[i] ?? null)}</s>}
      {changed && " "}
      {cellText(value)}
    </td>
  );
}

// Row は、カードの行 1 つ。reasons なら、外れた理由の列を置く（外れていない行は空にし、行の色を端までそろえる）。
function Row({ row, shown, reasons }: { row: CardRow; shown: number[]; reasons: boolean }) {
  const reason = dropLabel(row.drop, row.clause);
  return (
    <tr className={`sql-row sql-row--${row.state}`}>
      {shown.map((i) => (
        <Cell key={i} row={row} i={i} />
      ))}
      {reasons && (
        <td className={`sql-reason sql-reason--${row.drop}`} title={reason}>
          {row.state === "dropped" ? `× ${reason}` : ""}
        </td>
      )}
    </tr>
  );
}

// SqlCard は、テーブルのカード 1 つ。行の状態は Go が決めたものを色と打ち消し線で出す。
// 列は、allColumns でなければ、FROM の項目の最初の列と SQL が使う列だけにし、隠した列と行の数を下に書く。
// title を渡せば、見出しをそれにする（部分の最後の段階の「<部分の呼び名> の結果」など）。
export function SqlCard({
  card,
  stage,
  sources,
  parts,
  path,
  allColumns,
  title = cardTitle(card, stage, sources, { parts, path }),
}: {
  card: Card;
  stage: Stage;
  sources: SqlSource[];
  parts: SqlPart[];
  path: string;
  allColumns: boolean;
  title?: string;
}) {
  const shown = visibleColumns(card, stage, sources, allColumns);
  const hiddenColumns = card.columns.length - shown.length;
  const hiddenRows = card.total - card.rows.length;
  const reasons = card.rows.some((r) => r.state === "dropped");
  const notes = [hiddenColumns > 0 ? `ほか ${hiddenColumns} 列` : "", hiddenRows > 0 ? `ほか ${hiddenRows} 行` : ""];
  return (
    <section className={`sql-card sql-card--${card.kind}`} aria-label={title}>
      <div className="sql-card-head">
        <span className="sql-card-title">{title}</span>
        <span className="sql-card-badge">{cardBadges[card.kind]}</span>
      </div>
      <div className="sql-card-body">
        <table className="sql-table">
          <thead>
            <tr>
              {shown.map((i) => (
                <th key={i} scope="col">
                  {card.columns[i] === undefined ? "" : columnLabel(card, card.columns[i], sources)}
                </th>
              ))}
              {reasons && <th scope="col" aria-label="外れた理由" />}
            </tr>
          </thead>
          <tbody>
            {card.rows.map((row, i) => (
              // 行は値が同じこともあり、並びは段階の中で変わらないので、番号で区別する。
              // oxlint-disable-next-line react/no-array-index-key
              <Row key={i} row={row} shown={shown} reasons={reasons} />
            ))}
          </tbody>
        </table>
        {card.rows.length === 0 && <p className="sql-card-empty">行がありません</p>}
      </div>
      {notes.some((n) => n !== "") && <p className="sql-card-note">{notes.filter((n) => n !== "").join("・")}</p>}
    </section>
  );
}
