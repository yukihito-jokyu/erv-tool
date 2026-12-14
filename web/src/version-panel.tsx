import { useId } from "react";

import type { Mark, Place } from "./change-places";
import { cardSections, changedGroups, hasCard, places, sectionNames, triggerChanges } from "./change-places";
import type { Change, DiagramTable, Panel } from "./page-data";
import { label } from "./table-label";
import { dataNames } from "./version-summary";

const markClasses: Record<Mark, string> = { "+": "added", "−": "dropped", "~": "changed" };

function MarkView({ mark }: { mark: Mark }) {
  return <span className={`panel-mark panel-mark--${markClasses[mark]}`}>{mark}</span>;
}

// Values は、変わる前と後の値。前は取り消し線で出す。空の値は「なし」にする。
function Values({ change }: { change: Change }) {
  return (
    <span className="panel-muted">
      <s>{change.before === "" ? "なし" : change.before}</s> → {change.after === "" ? "なし" : change.after}
    </span>
  );
}

// detail は、カードの変更 1 つの名前の後ろに出す、型や索引のキー。
function detail(table: DiagramTable, change: Change): string {
  switch (change.kind) {
    case "column_added":
    case "column_dropped": {
      const want = change.kind === "column_added" ? "added" : "dropped";
      return table.columns.find((c) => c.name === change.name && c.change === want)?.type ?? "";
    }
    case "index_added": {
      const index = table.addedIndexes.find((ix) => ix.name === change.name);
      return index === undefined ? "" : `(${index.keys.join(", ")})`;
    }
    default: {
      return "";
    }
  }
}

function PlaceText({ place, change }: { place: Extract<Place, { note: string }>; change: Change }) {
  return (
    <>
      {place.note !== "" && <span className="panel-muted"> {place.note}</span>}
      {place.values && (
        <>
          {" "}
          <Values change={change} />
        </>
      )}
    </>
  );
}

function CardChange({ table, change }: { table: DiagramTable; change: Change }) {
  const place = places[change.kind];
  if (place.where !== "card") {
    return null;
  }
  const extra = detail(table, change);
  return (
    <li>
      <MarkView mark={place.mark} />
      {change.name !== "" && ` ${change.name}`}
      {extra !== "" && <span className="panel-muted"> {extra}</span>}
      <PlaceText place={place} change={change} />
    </li>
  );
}

type Badge = { text: string; tone: string };

const droppedBadge: Badge = { text: "− テーブル削除", tone: "dropped" };

// badges は、カードの見出しの札。同じ名前で種類を変えて（テーブルからビューなど）消して足したテーブルは、足したテーブルの
// カードに、消したことと足したことの札を並べる。
function badges(table: DiagramTable): Badge[] {
  switch (table.status) {
    case "added": {
      const added = { text: "+ テーブル追加", tone: "added" };
      return table.changes.some((c) => c.kind === "table_dropped") ? [droppedBadge, added] : [added];
    }
    case "dropped": {
      return [droppedBadge];
    }
    case "data": {
      return [{ text: dataNames[table.data], tone: "data" }];
    }
    case "changed":
    case "neighbor":
    case "unchanged": {
      return [{ text: `~ ${changedGroups(table).join("・")}の変更`, tone: "changed" }];
    }
  }
}

// CardBody は、カードの見出しの後ろの明細。見出しのボタン selectFor を指す label にし、明細を押しても選べるようにする。
function CardBody({ table, selectFor }: { table: DiagramTable; selectFor: string }) {
  if (table.status === "added") {
    return (
      <label className="change-card-body change-card-counts panel-muted" htmlFor={selectFor}>
        列 {table.columns.length}・制約 {table.constraints}・索引 {table.addedIndexes.length}
      </label>
    );
  }
  if (table.status !== "changed") {
    return null;
  }
  const found = cardSections(table);
  if (found.length === 0) {
    return null;
  }
  return (
    <label className="change-card-body" htmlFor={selectFor}>
      {found.map(({ section, changes }) => (
        <div key={section}>
          <div className="change-card-section">{sectionNames[section]}</div>
          <ul className="panel-items">
            {changes.map((c, i) => (
              // 変更は種類と名前で見分けられない（継承は名前が空、関数の名前は引用符を外してつなぐ）。一覧は版ごとに決まり、並べ替えないので位置で見分ける。
              // oxlint-disable-next-line react/no-array-index-key -- 並べ替えない一覧で、位置のほかに見分ける値が無い
              <CardChange key={i} table={table} change={c} />
            ))}
          </ul>
        </div>
      ))}
    </label>
  );
}

function ChangeCard({
  table,
  selected,
  onSelect,
}: {
  table: DiagramTable;
  selected: boolean;
  onSelect: (id: string) => void;
}) {
  const tags = badges(table);
  const selectId = useId();
  return (
    <li className={`change-card change-card--${table.status}${selected ? " change-card--selected" : ""}`}>
      <button
        id={selectId}
        type="button"
        className="change-card-head"
        aria-label={[label(table), ...tags.map((t) => t.text)].join(" ")}
        aria-pressed={selected}
        onClick={() => {
          onSelect(table.id);
        }}
      >
        <span className="change-card-name">{label(table)}</span>
        <span className="panel-badges">
          {tags.map(({ text, tone }) => (
            <span key={text} className={`panel-badge panel-badge--${tone}`}>
              {text}
            </span>
          ))}
        </span>
      </button>
      <CardBody table={table} selectFor={selectId} />
    </li>
  );
}

// ObjectChange は、「関数・トリガー・拡張」に出す変更 1 つ。トリガーにはテーブルの名前を付ける。
function ObjectChange({ table, change }: { table: DiagramTable | null; change: Change }) {
  const place = places[change.kind];
  if (place.where === "trigger" && table !== null) {
    return (
      <li>
        <MarkView mark={place.mark} /> トリガー {label(table)}.{change.name}
        <PlaceText place={place} change={change} />
      </li>
    );
  }
  if (place.where === "object") {
    return (
      <li>
        <MarkView mark={place.mark} /> {place.noun} {change.name}
        <PlaceText place={place} change={change} />
      </li>
    );
  }
  return null;
}

// VersionPanel は、右の版の説明のパネル（#20）。マイグレーションのファイル、目的（先頭のコメント）、テーブルごとの変更の
// カード、関数・トリガー・拡張の変更を出す。selected のテーブルのカードを強調し、カードを押すと onSelect を呼ぶ。
export function VersionPanel({
  panel,
  tables,
  selected,
  onSelect,
}: {
  panel: Panel;
  tables: DiagramTable[];
  selected: string | null;
  onSelect: (id: string) => void;
}) {
  const cards = tables.filter((t) => hasCard(t));
  const triggers = cards.flatMap((table) => triggerChanges(table).map((change) => ({ table, change })));
  const objects = [...triggers, ...panel.objectChanges.map((change) => ({ table: null, change }))];
  return (
    <aside className="version-panel" aria-label="版の説明">
      <div>
        <div className="panel-label">マイグレーション</div>
        <div className="panel-file">{panel.file}</div>
      </div>
      <section className="panel-section">
        <h2 className="panel-heading">目的</h2>
        {panel.description === "" ? (
          <p className="panel-empty">先頭のコメントがありません。</p>
        ) : (
          <p className="panel-purpose">{panel.description}</p>
        )}
      </section>
      <section className="panel-section">
        <h2 className="panel-heading">変更</h2>
        {cards.length === 0 ? (
          <p className="panel-empty">この版でのテーブルの変更はありません。</p>
        ) : (
          <ul className="change-cards" aria-label="テーブルの変更">
            {cards.map((table) => (
              <ChangeCard key={table.id} table={table} selected={table.id === selected} onSelect={onSelect} />
            ))}
          </ul>
        )}
      </section>
      <section className="panel-section">
        <h2 className="panel-heading">関数・トリガー・拡張</h2>
        {objects.length === 0 ? (
          <p className="panel-empty">この版での変更はありません。</p>
        ) : (
          <ul className="panel-items" aria-label="関数・トリガー・拡張の変更">
            {objects.map(({ table, change }, i) => (
              // CardBody と同じく、種類と名前で見分けられないので位置で見分ける。
              // oxlint-disable-next-line react/no-array-index-key -- 並べ替えない一覧で、位置のほかに見分ける値が無い
              <ObjectChange key={i} table={table} change={change} />
            ))}
          </ul>
        )}
      </section>
    </aside>
  );
}
