// ER 図「差分のみ」の凡例。箱の状態、関連の線（確認済みと推定。#28）、多重度の記号を並べる。

const multiplicityGlyphs = [
  { name: "0 以上(多)", d: "M0 7H28M18 7L28 1M18 7L28 13", circle: false },
  { name: "0 か 1(任意)", d: "M0 7H28M23 1V13", circle: true },
  { name: "必ず 1(必須)", d: "M0 7H28M18 1V13M23 1V13", circle: false },
];

const lineGlyphs = [
  { name: "確認済み", className: "legend-line" },
  { name: "推定", className: "legend-line legend-line--inferred" },
];

export function Legend() {
  return (
    <div className="legends">
      <ul className="legend" aria-label="凡例">
        <li>
          <span className="legend-swatch legend-swatch--added" />+ 追加
        </li>
        <li>
          <span className="legend-swatch legend-swatch--changed" />~ 変更
        </li>
        <li>
          <span className="legend-swatch legend-swatch--data" />
          データ投入
        </li>
        <li>
          <span className="legend-swatch legend-swatch--dropped" />− 削除
        </li>
      </ul>
      <ul className="legend" aria-label="関連の線">
        {lineGlyphs.map((g) => (
          <li key={g.name}>
            <svg className={g.className} width="28" height="8" aria-hidden="true">
              <path d="M0 4H28" />
            </svg>
            {g.name}
          </li>
        ))}
      </ul>
      <ul className="legend" aria-label="多重度">
        {multiplicityGlyphs.map((g) => (
          <li key={g.name}>
            <svg className="legend-line" width="28" height="14" aria-hidden="true">
              <path d={g.d} />
              {g.circle && <circle cx="14" cy="7" r="3.5" />}
            </svg>
            {g.name}
          </li>
        ))}
      </ul>
    </div>
  );
}
