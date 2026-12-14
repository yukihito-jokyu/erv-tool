import type { KeyboardEvent } from "react";

import type { ForeignKey } from "./page-data";
import type { Line } from "./relation-lines";

// RelationSelection は、図で選んだ関連の線（#29）。selected は選んだ線の外部キーで、選んでいなければ null。onSelect は線を
// 選ぶか、選んでいるものなら外す。
export type RelationSelection = { selected: ForeignKey | null; onSelect: (foreignKey: ForeignKey) => void };

function lineClass(line: Line, selected: ForeignKey | null): string {
  const names = ["diagram-line"];
  if (line.dropped) {
    names.push("diagram-line--dropped");
  }
  if (line.inferred) {
    names.push("diagram-line--inferred");
  }
  if (selected !== null) {
    names.push(line.relation.foreignKey === selected ? "diagram-line--selected" : "diagram-line--faded");
  }
  return names.join(" ");
}

function lineKey(line: Line, i: number): string {
  return `${String(i)}:${line.relation.from.id}:${line.relation.foreignKey.columns.join(",")}`;
}

// RelationLines は、関連の線を描く。箱より先に置き、箱の下に描く（#16）。線ごとに svg を分け、読み上げの名前を付ける。
// 推定の線は、線だけを破線にし、多重度の記号は実線のままにする（#28。デザインの差分のみ）。
// 選べる線には、線に沿った太い透明の当たりを、線の上・箱の下に重ね、押すか Enter・Space で選ぶ（#29）。当たりの太さは、
// 隣の線を覆わないよう routeLines が決める。選んだ線を太くし、
// ほかの線を薄くする（デザインの Full）。
export function RelationLines({
  lines,
  width,
  height,
  selection,
}: {
  lines: Line[];
  width: number;
  height: number;
  selection?: RelationSelection | undefined;
}) {
  const selected = selection?.selected ?? null;
  const select = (line: Line) => {
    selection?.onSelect(line.relation.foreignKey);
  };
  const onKey = (line: Line) => (event: KeyboardEvent) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      select(line);
    }
  };
  return (
    <>
      {lines.map((line, i) => (
        <svg
          key={lineKey(line, i)}
          role="img"
          aria-label={line.label}
          className={lineClass(line, selected)}
          width={width}
          height={height}
        >
          <path className="diagram-line-path" d={line.path} />
          <path d={line.marks} />
          {line.circles.map((c) => (
            <circle key={`${String(c.x)},${String(c.y)}`} cx={c.x} cy={c.y} r="4" />
          ))}
        </svg>
      ))}
      {selection !== undefined &&
        lines.map(
          (line, i) =>
            line.selectable && (
              <svg key={`hit:${lineKey(line, i)}`} className="diagram-line-hit" width={width} height={height}>
                <g
                  // oxlint-disable-next-line jsx-a11y/prefer-tag-over-role -- SVG の中に button は置けず、線の形に沿った当たりは g と path でしか作れない
                  role="button"
                  tabIndex={0}
                  aria-label={`${line.label} を選ぶ`}
                  aria-pressed={line.relation.foreignKey === selected}
                  onClick={() => {
                    select(line);
                  }}
                  onKeyDown={onKey(line)}
                >
                  <title>{line.label}</title>
                  <path d={line.path} strokeWidth={line.hitWidth} />
                </g>
              </svg>
            ),
        )}
    </>
  );
}
