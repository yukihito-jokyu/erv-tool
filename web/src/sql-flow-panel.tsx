import type { SqlFlow } from "./sql-flow-data";
import type { Step } from "./sql-flow-steps";
import { flowSteps } from "./sql-flow-steps";
import { stageName } from "./sql-flow-text";

const chevronLeft = "M15 6l-6 6 6 6";
const chevronRight = "M9 6l6 6-6 6";
const playPath = "M8 5l11 7-11 7z";
const pausePath = "M8 5v14M16 5v14";

export function Icon({ path }: { path: string }) {
  return (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d={path} />
    </svg>
  );
}

// SqlCode は、SQL を行番号付きで出し、今の段階の句のある行を目立たせる。
function SqlCode({ flow, stage }: { flow: SqlFlow; stage: number }) {
  const current = flowSteps(flow)[stage]?.stage;
  const lines = flow.sql.replace(/\s+$/u, "").split("\n");
  return (
    <ol className="sql-code" aria-label="SQL">
      {lines.map((line, i) => {
        const number = i + 1;
        const active = current !== undefined && number >= current.firstLine && number <= current.lastLine;
        return (
          <li key={number} className={active ? "sql-line sql-line--active" : "sql-line"}>
            <span className="sql-line-number">{number}</span>
            <span className="sql-line-text">{line === "" ? " " : line}</span>
          </li>
        );
      })}
    </ol>
  );
}

export type Move = {
  stage: number;
  onStage: (stage: number) => void;
  playing: boolean;
  onPlay: (playing: boolean) => void;
};

function Controls({ flow, move }: { flow: SqlFlow; move: Move }) {
  const last = flowSteps(flow).length - 1;
  return (
    <div className="sql-controls">
      <dl className="sql-params">
        {flow.params.map((p, i) => (
          // パラメータは $1（MySQL は 1 番目の ?）から順に並び、並びは変わらない。
          // oxlint-disable-next-line react/no-array-index-key
          <div key={i} className="sql-param">
            <dt>{flow.paramMarker === "?" ? `${i + 1} 番目の ?` : `$${i + 1}`}</dt>
            <dd className={p === null ? "sql-cell--null" : undefined}>{p ?? "NULL"}</dd>
          </div>
        ))}
      </dl>
      <div className="spacer" />
      <div className="sql-steps">
        <button
          type="button"
          className="iconbtn"
          aria-label="前の段階"
          disabled={move.stage <= 0}
          onClick={() => {
            move.onStage(move.stage - 1);
          }}
        >
          <Icon path={chevronLeft} />
        </button>
        <button
          type="button"
          className="iconbtn"
          aria-label={move.playing ? "止める" : "再生"}
          aria-pressed={move.playing}
          disabled={last <= 0}
          onClick={() => {
            move.onPlay(!move.playing);
          }}
        >
          <Icon path={move.playing ? pausePath : playPath} />
        </button>
        <button
          type="button"
          className="iconbtn"
          aria-label="次の段階"
          disabled={move.stage >= last}
          onClick={() => {
            move.onStage(move.stage + 1);
          }}
        >
          <Icon path={chevronRight} />
        </button>
      </div>
    </div>
  );
}

// groupStart は、steps の i 番目が、呼び名のある SELECT（部分か、部分のある SQL の本体）の最初の段階か。
function groupStart(steps: Step[], i: number): boolean {
  const group = steps[i]?.group ?? "";
  return group !== "" && (i === 0 || steps[i - 1]?.group !== group);
}

function StageList({ flow, move }: { flow: SqlFlow; move: Move }) {
  const steps = flowSteps(flow);
  return (
    <section className="sql-section">
      <h2 className="sql-heading">
        処理の段階{" "}
        <span className="sql-heading-note">
          {move.stage + 1} / {steps.length}
        </span>
      </h2>
      <ol className="sql-stages">
        {steps.map((s, i) => (
          // 段階は SQL が処理する順に並び、並びは変わらない。
          // oxlint-disable-next-line react/no-array-index-key
          <li key={i}>
            {groupStart(steps, i) && <span className="sql-stage-group">{s.group}</span>}
            <button
              type="button"
              className={i < move.stage ? "sql-stage sql-stage--done" : "sql-stage"}
              aria-current={i === move.stage ? "step" : undefined}
              onClick={() => {
                move.onStage(i);
              }}
            >
              <span className="sql-stage-number">{i + 1}</span>
              {stageName(s.stage, s.sources)}
            </button>
          </li>
        ))}
      </ol>
    </section>
  );
}

function resultCount(flow: SqlFlow): string | null {
  if (flow.resultRowCount === null) {
    return null;
  }
  const kind = flow.stages.at(-1)?.kind;
  if (kind === "update") {
    return `${flow.resultRowCount} 行を書き換えた`;
  }
  if (kind === "delete") {
    return `${flow.resultRowCount} 行を消した`;
  }
  return `${flow.resultRowCount} 行`;
}

function ResultSummary({ flow, stage }: { flow: SqlFlow; stage: number }) {
  const count = flowSteps(flow).length;
  if (count === 0) {
    // 段階が無いのは、SQL の動きを流す実装の無い DB の種類（MySQL。#39）で、SQL を流していない。
    return (
      <section className="sql-section sql-result">
        <h2 className="sql-heading">結果</h2>
        <p className="sql-muted">SQL を流していません{flow.unsplit !== null && `（${flow.unsplit}）`}</p>
      </section>
    );
  }
  const last = stage === count - 1;
  const rows = resultCount(flow);
  return (
    <section className="sql-section sql-result">
      <h2 className="sql-heading">結果</h2>
      {last && rows !== null && <p className="sql-result-count">{rows}</p>}
      {!last && <p className="sql-muted">最後の段階まで進むと、結果の行数が出ます。</p>}
      {flow.unsplit !== null && <p className="sql-muted">段階に分けずに流しました（{flow.unsplit}）</p>}
    </section>
  );
}

// SqlPanel は、右のパネル。SQL・ER 図へのリンク・パラメータ・段階の操作・段階の一覧・結果の行数を出す。
export function SqlPanel({ flow, move }: { flow: SqlFlow; move: Move }) {
  return (
    <aside className="sql-panel">
      <section className="sql-section">
        <h2 className="sql-heading">SQL</h2>
        <SqlCode flow={flow} stage={move.stage} />
        {flow.erHref !== null && (
          <a className="sql-er-link" href={`${flow.erHref}#view=full`}>
            {flow.version} の ER 図を開く
          </a>
        )}
      </section>
      {flow.stages.length > 0 && <Controls flow={flow} move={move} />}
      {flow.stages.length > 0 && <StageList flow={flow} move={move} />}
      <ResultSummary flow={flow} stage={move.stage} />
    </aside>
  );
}
