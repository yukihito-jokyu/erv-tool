import type { Line } from "./relation-lines";

// RelationLines は、関連の線を描く。箱より先に置き、箱の下に描く（#16）。線ごとに svg を分け、読み上げの名前を付ける。
// 推定の線は、線だけを破線にし、多重度の記号は実線のままにする（#28。デザインの差分のみ）。
export function RelationLines({ lines, width, height }: { lines: Line[]; width: number; height: number }) {
  return lines.map((line, i) => (
    <svg
      key={`${String(i)}:${line.relation.from.id}:${line.relation.foreignKey.columns.join(",")}`}
      role="img"
      aria-label={line.label}
      className={`diagram-line${line.dropped ? " diagram-line--dropped" : ""}${line.inferred ? " diagram-line--inferred" : ""}`}
      width={width}
      height={height}
    >
      <path className="diagram-line-path" d={line.path} />
      <path d={line.marks} />
      {line.circles.map((c) => (
        <circle key={`${String(c.x)},${String(c.y)}`} cx={c.x} cy={c.y} r="4" />
      ))}
    </svg>
  ));
}
