import { canZoomIn, canZoomOut, percentText, zoomIn, zoomOut } from "./zoom";

function ZoomOutIcon() {
  return (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d="M5 12h14" />
    </svg>
  );
}

function ZoomInIcon() {
  return (
    <svg
      width="20"
      height="20"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d="M5 12h14M12 5v14" />
    </svg>
  );
}

// ZoomControls は、右下の操作。形と名前はデザインの Main・Full の右下から取った。倍率のボタンは、見えている倍率も名前に含める。
// 下限と上限の縮小・拡大は、disabled にするとフォーカスが外れて続くキーが図に届かないので、aria-disabled にして押しても変えない
export function ZoomControls({
  scale,
  onZoom,
  onFit,
}: {
  scale: number;
  onZoom: (next: number) => void;
  onFit: () => void;
}) {
  return (
    <fieldset className="zoom-controls" aria-label="表示の大きさ">
      <button
        type="button"
        className="iconbtn"
        aria-label="縮小"
        aria-keyshortcuts="-"
        aria-disabled={!canZoomOut(scale)}
        onClick={() => {
          if (canZoomOut(scale)) {
            onZoom(zoomOut(scale));
          }
        }}
      >
        <ZoomOutIcon />
      </button>
      <button
        type="button"
        className="zoom-reset"
        aria-label={`${percentText(scale)} 等倍に戻す`}
        aria-keyshortcuts="0"
        onClick={() => {
          onZoom(1);
        }}
      >
        {percentText(scale)}
      </button>
      <button
        type="button"
        className="iconbtn"
        aria-label="拡大"
        aria-keyshortcuts="+"
        aria-disabled={!canZoomIn(scale)}
        onClick={() => {
          if (canZoomIn(scale)) {
            onZoom(zoomIn(scale));
          }
        }}
      >
        <ZoomInIcon />
      </button>
      <button type="button" className="zoom-fit" onClick={onFit}>
        全体を表示
      </button>
    </fieldset>
  );
}
