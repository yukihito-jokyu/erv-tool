import type { Line } from "./relation-lines";

// RelationLines は、関連の線を描く。箱より先に置き、箱の下に描く（#16）。線ごとに svg を分け、読み上げの名前を付ける。
export function RelationLines({ lines, width, height }: { lines: Line[]; width: number; height: number }) {
  return lines.map((line, i) => (
    <svg
      key={`${String(i)}:${line.relation.from.id}:${line.relation.foreignKey.columns.join(",")}`}
      role="img"
      aria-label={line.label}
      className={line.dropped ? "diagram-line diagram-line--dropped" : "diagram-line"}
      width={width}
      height={height}
    >
      <path d={line.path} />
      <path d={line.marks} />
      {line.circles.map((c) => (
        <circle key={`${String(c.x)},${String(c.y)}`} cx={c.x} cy={c.y} r="4" />
      ))}
    </svg>
  ));
}
