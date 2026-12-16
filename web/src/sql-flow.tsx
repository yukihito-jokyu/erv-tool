import { useCallback, useEffect, useState } from "react";

import type { SqlFlowPageData } from "./page-data";
import { SqlCard } from "./sql-flow-card";
import type { SqlFlow } from "./sql-flow-data";
import type { FlowPosition } from "./sql-flow-hash";
import { flowHash, readFlowPosition } from "./sql-flow-hash";
import { flowSteps } from "./sql-flow-steps";
import type { Move } from "./sql-flow-panel";
import { Icon, SqlPanel } from "./sql-flow-panel";
import "./sql-flow.css";

const chevronLeft = "M15 6l-6 6 6 6";

// playStep は、再生で次の段階へ進むまでの時間（ミリ秒）。
const playStep = 1600;

const legends: ReadonlyArray<{ state: string; text: string }> = [
  { state: "matched", text: "条件に合う行" },
  { state: "made", text: "途中でできた行" },
  { state: "dropped", text: "外れた行" },
  { state: "excluded", text: "対象外" },
];

// changeLegends は、書き換える・消す段階のある SQL の動きにだけ足す凡例。SELECT では出ないので出さない。
const changeLegends: ReadonlyArray<{ state: string; text: string }> = [
  { state: "updated", text: "書き換えた行" },
  { state: "deleted", text: "消した行" },
];

// usePosition は、見ている SQL と段階。URL の # から読み、変えたら # を書き換える。
function usePosition(flows: SqlFlow[]): [FlowPosition, (next: FlowPosition) => void] {
  const counts = flows.map((f) => flowSteps(f).length);
  const [position, setPosition] = useState(() => readFlowPosition(globalThis.location.hash, counts));
  useEffect(() => {
    const onHash = () => {
      setPosition(readFlowPosition(globalThis.location.hash, counts));
    };
    globalThis.addEventListener("hashchange", onHash);
    return () => {
      globalThis.removeEventListener("hashchange", onHash);
    };
  });
  const change = useCallback((next: FlowPosition) => {
    setPosition(next);
    const { pathname, search } = globalThis.location;
    globalThis.history.replaceState(null, "", pathname + search + flowHash(next));
  }, []);
  return [position, change];
}

function FlowHeader({
  data,
  flow,
  position,
  onFlow,
}: {
  data: SqlFlowPageData;
  flow: SqlFlow | undefined;
  position: FlowPosition;
  onFlow: (flow: number) => void;
}) {
  return (
    <header className="header">
      <a className="back-link" href={data.links.er}>
        <Icon path={chevronLeft} />
        ER 図
      </a>
      <h1 className="sql-title">SQL の動き</h1>
      {data.flows.length > 1 && (
        <select
          className="sql-flow-select"
          aria-label="SQL の動き"
          value={position.flow}
          onChange={(event) => {
            onFlow(Number(event.target.value));
          }}
        >
          {data.flows.map((f, i) => (
            <option key={f.name} value={i}>
              {f.name}
            </option>
          ))}
        </select>
      )}
      {data.flows.length === 1 && flow !== undefined && <span className="sql-flow-name">{flow.name}</span>}
      <div className="spacer" />
      {flow !== undefined && <span className="sql-badge">テーブルの形は {flow.version}</span>}
    </header>
  );
}

function Legend({
  flow,
  allColumns,
  onAllColumns,
}: {
  flow: SqlFlow;
  allColumns: boolean;
  onAllColumns: (all: boolean) => void;
}) {
  const changes = flow.stages.some((s) => s.kind === "update" || s.kind === "delete");
  return (
    <div className="sql-legend">
      {(changes ? [...legends, ...changeLegends] : legends).map((l) => (
        <span key={l.state} className="sql-legend-item">
          <span className={`sql-swatch sql-swatch--${l.state}`} aria-hidden="true" />
          {l.text}
        </span>
      ))}
      <label className="check">
        <input
          type="checkbox"
          checked={allColumns}
          onChange={(event) => {
            onAllColumns(event.target.checked);
          }}
        />
        すべての列
      </label>
      <span className="sql-legend-note">行の値は仮の値です</span>
    </div>
  );
}

function Arrow() {
  return (
    <svg className="sql-arrow" width="40" height="16" viewBox="0 0 40 16" aria-hidden="true">
      <path d="M2 8H36M30 2L36 8L30 14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  );
}

// Canvas は、段階のカード。左に読む行（合わせる段階では腕の結果）、真ん中に途中の段階の行、右に結果を並べる。
function Canvas({ flow, stage, allColumns }: { flow: SqlFlow; stage: number; allColumns: boolean }) {
  const step = flowSteps(flow)[stage];
  if (step === undefined) {
    return <p className="sql-empty">段階がありません。{flow.unsplit ?? ""}</p>;
  }
  const current = step.stage;
  if (current.cards.length === 0) {
    return <p className="sql-empty">この SQL の行は出せません。</p>;
  }
  const card = (...kinds: string[]) =>
    current.cards
      .filter((c) => kinds.includes(c.kind))
      .map((c) => (
        <SqlCard
          key={`${c.kind}-${c.source}`}
          card={c}
          stage={current}
          sources={step.sources}
          parts={step.parts}
          path={step.path}
          allColumns={allColumns}
          title={c.kind === "middle" && step.ending !== "" ? `${step.ending} の結果` : undefined}
        />
      ));
  const reads = card("read", "part");
  const middle = card("middle");
  const result = card("result");
  return (
    <div className="sql-canvas">
      {reads.length > 0 && <div className="sql-column">{reads}</div>}
      {middle.length > 0 && <Arrow />}
      {middle.length > 0 && <div className="sql-column">{middle}</div>}
      {reads.length > 0 && <Arrow />}
      <div className="sql-column">
        {result.length > 0 ? (
          result
        ) : (
          <section className="sql-card sql-card--pending" aria-label="結果">
            <span className="sql-card-title">結果</span>
            <span className="sql-muted">最後の段階まで進むと出ます</span>
          </section>
        )}
      </div>
    </div>
  );
}

// SqlFlowPage は、SQL の動きの画面。段階の一覧で段階を切り替え、その段階のテーブルのカードと、SQL の該当する行を出す。
export function SqlFlowPage({ data }: { data: SqlFlowPageData }) {
  const [position, setPosition] = usePosition(data.flows);
  const [playing, setPlaying] = useState(false);
  const [allColumns, setAllColumns] = useState(false);
  const flow = data.flows[position.flow];
  const last = (flow === undefined ? 0 : flowSteps(flow).length) - 1;
  // 再生は最後の段階で止まる。再生で進んでも、一覧や # で選んでも、最後の段階に着いたら再生をやめる。
  // やめないと、前の段階へ戻ったときに再生が進み直す。
  const advancing = playing && position.stage < last;
  if (playing && !advancing) {
    setPlaying(false);
  }
  useEffect(() => {
    if (!advancing) {
      return;
    }
    const timer = setTimeout(() => {
      setPosition({ flow: position.flow, stage: position.stage + 1 });
    }, playStep);
    return () => {
      clearTimeout(timer);
    };
  }, [advancing, position, setPosition]);
  const move: Move = {
    stage: position.stage,
    onStage: (stage) => {
      setPosition({ ...position, stage });
    },
    playing: advancing,
    onPlay: (next) => {
      if (next && position.stage >= last) {
        setPosition({ ...position, stage: 0 });
      }
      setPlaying(next);
    },
  };
  return (
    <div className="page">
      <FlowHeader
        data={data}
        flow={flow}
        position={position}
        onFlow={(next) => {
          setPlaying(false);
          setPosition({ flow: next, stage: 0 });
        }}
      />
      {flow === undefined ? (
        <main className="main">
          <p className="sql-empty">SQL の動きがありません。erv.yaml の sqlFlows に SQL を書くと、ここに出ます。</p>
        </main>
      ) : (
        <div className="sql-body">
          <main className="sql-main">
            <Legend flow={flow} allColumns={allColumns} onAllColumns={setAllColumns} />
            <Canvas flow={flow} stage={position.stage} allColumns={allColumns} />
          </main>
          <SqlPanel flow={flow} move={move} />
        </div>
      )}
    </div>
  );
}
