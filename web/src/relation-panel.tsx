import type { Selection } from "./er-diff";
import type { ErPageData, ForeignKey } from "./page-data";
import { RecordButtons } from "./record-buttons";
import type { Line } from "./relation-lines";
import { columnsText, multiplicityText, stateNames } from "./relation-lines";
import { VersionPanel } from "./version-panel";

// RelationPanel は、図で選んだ関連の詳細のパネル（#29。デザインの Full）。版の説明のパネルの代わりに右に出す。
// 状態・関連の数・erv の推定・確かめた根拠・列の追加の版を出す。文は Go が決めたもの（ForeignKey.detail）をそのまま出し、
// 列を足した版が分からなければ、その行を出さない（#12）。onBack で版の説明に戻る（Esc と同じ）。
export function RelationPanel({ line, version, onBack }: { line: Line; version: string; onBack: () => void }) {
  const { from, foreignKey, to } = line.relation;
  const { detail } = foreignKey;
  if (detail === null) {
    return null;
  }
  return (
    <aside className="version-panel relation-panel" aria-label="関連の詳細">
      <button type="button" className="panel-back" onClick={onBack}>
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
          <path d="M15 6l-6 6 6 6" />
        </svg>
        {version} の説明に戻る（Esc）
      </button>
      <div>
        <div className="panel-label">関連</div>
        <h2 className="relation-title">
          {columnsText(from, foreignKey.columnLabels)}
          <br />→ {columnsText(to, foreignKey.referencedColumnLabels)}
        </h2>
      </div>
      <dl className="relation-facts">
        <dt>状態</dt>
        <dd>
          <span className={`panel-badge panel-badge--${foreignKey.state}`}>{stateNames[foreignKey.state]}</span>
        </dd>
        <dt>関連の数</dt>
        <dd>{multiplicityText(foreignKey)}</dd>
        <dt>erv の推定</dt>
        <dd>{detail.inference}</dd>
        <dt>確かめた根拠</dt>
        <dd>
          {detail.grounds.length === 0 ? (
            <span className="panel-muted">まだありません</span>
          ) : (
            detail.grounds.map((text) => <div key={text}>{text}</div>)
          )}
        </dd>
        {detail.since !== "" && (
          <>
            <dt>列の追加</dt>
            <dd>{detail.since}</dd>
          </>
        )}
      </dl>
      <RecordButtons detail={detail} />
    </aside>
  );
}

// panelKeys は、線の外部キーごとに振った、関連の詳細を作り直す鍵。線を選ぶときと同じく、外部キーそのもので線を見分ける。
// 両端の列の組では見分けない（同じ列の組に外部キーの制約が 2 つあると、別の制約の線を同じ線とみなしてしまう）。
const panelKeys = new WeakMap<ForeignKey, string>();
let keyCount = 0;

function panelKey(foreignKey: ForeignKey): string {
  let key = panelKeys.get(foreignKey);
  if (key === undefined) {
    keyCount += 1;
    key = String(keyCount);
    panelKeys.set(foreignKey, key);
  }
  return key;
}

// SidePanel は、ER 図の画面の右のパネル。選んだ関連の線 line を描いていれば関連の詳細を、そうでなければ版の説明（#20）を出す。
export function SidePanel({
  data,
  line,
  selection,
  onBack,
}: {
  data: ErPageData;
  line: Line | undefined;
  selection: Selection;
  onBack: () => void;
}) {
  if (line !== undefined && data.version !== null) {
    // 別の線を選んだら、前の線でコピーした知らせを消すよう、線ごとに作り直す
    return (
      <RelationPanel key={panelKey(line.relation.foreignKey)} line={line} version={data.version} onBack={onBack} />
    );
  }
  if (data.panel === null) {
    return null;
  }
  return (
    <VersionPanel
      panel={data.panel}
      tables={data.diagram}
      selected={selection.selected}
      onSelect={selection.onSelect}
    />
  );
}
