import type { MouseEvent, PointerEvent, ReactNode, RefObject } from "react";
import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";

import type { Zoom } from "./zoom";
import { canZoomIn, canZoomOut, fitZoom, homeZoom, keepAnchor, percentText, zoomIn, zoomOut } from "./zoom";

// ドラッグとみなす動きの大きさ（px）。これより小さい動きは、箱を押すクリックのまま扱う
const dragThreshold = 4;
const half = 2;
// スクロールが止まったとみなし、位置を知らせるまでの時間（ms）
const scrollSettle = 200;

type Drag = { pointerId: number; x: number; y: number; left: number; top: number; moved: boolean };

// usePan は、図をマウスでドラッグしてスクロールする。タッチとペンは、ブラウザのスクロールに任せる。
// ドラッグで終わったクリックは、押し始めた箱を選ばないよう捨てる。
function usePan(viewRef: RefObject<HTMLElement | null>) {
  const drag = useRef<Drag | null>(null);
  const swallowClick = useRef(false);
  const [panning, setPanning] = useState(false);

  const onPointerDown = (event: PointerEvent) => {
    swallowClick.current = false;
    const view = viewRef.current;
    if (view === null || event.pointerType !== "mouse" || event.button !== 0) {
      return;
    }
    drag.current = {
      pointerId: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      left: view.scrollLeft,
      top: view.scrollTop,
      moved: false,
    };
  };

  // クリックは pointerup の後にだけ届く。図の外で離して戻ったときと取り消しでは届かないので、捨てる印を立てない
  const endDrag = (clickFollows: boolean) => {
    swallowClick.current = clickFollows && (drag.current?.moved ?? false);
    drag.current = null;
    setPanning(false);
  };
  const onPointerUp = () => {
    endDrag(true);
  };
  const onPointerCancel = () => {
    endDrag(false);
  };

  const onPointerMove = (event: PointerEvent) => {
    const current = drag.current;
    const view = viewRef.current;
    if (current === null || view === null || current.pointerId !== event.pointerId) {
      return;
    }
    // 図の外でボタンを離すと、pointerup が届かない。ボタンを押していない動きでは、ドラッグを終える
    if (event.buttons === 0) {
      endDrag(false);
      return;
    }
    const dx = event.clientX - current.x;
    const dy = event.clientY - current.y;
    if (!current.moved) {
      if (Math.hypot(dx, dy) < dragThreshold) {
        return;
      }
      // 押した所のクリックを奪わないよう、ドラッグと決まってからポインターを捕まえる。jsdom には setPointerCapture が無い
      current.moved = true;
      if ("setPointerCapture" in view) {
        view.setPointerCapture(event.pointerId);
      }
      globalThis.getSelection()?.removeAllRanges();
      setPanning(true);
    }
    view.scrollLeft = current.left - dx;
    view.scrollTop = current.top - dy;
  };

  const onClickCapture = (event: MouseEvent) => {
    if (swallowClick.current) {
      swallowClick.current = false;
      event.preventDefault();
      event.stopPropagation();
    }
  };

  return { panning, onPointerDown, onPointerMove, onPointerUp, onPointerCancel, onClickCapture };
}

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
function ZoomControls({ scale, onZoom, onFit }: { scale: number; onZoom: (next: number) => void; onFit: () => void }) {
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

// keyZoom は、キーに当てた倍率。当てていないキーと、Ctrl・⌘・Alt との組（ブラウザの拡大）は null
function keyZoom(event: KeyboardEvent, scale: number): number | null {
  if (event.ctrlKey || event.metaKey || event.altKey) {
    return null;
  }
  switch (event.key) {
    case "+":
    case "=": {
      return zoomIn(scale);
    }
    case "-": {
      return zoomOut(scale);
    }
    case "0": {
      return 1;
    }
    default: {
      return null;
    }
  }
}

function useZoomReport(
  viewRef: RefObject<HTMLElement | null>,
  start: Zoom,
  scale: number,
  onChange: ((zoom: Zoom) => void) | undefined,
) {
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const { left, top } = start;
  // スクロールが止まるまでの間に倍率を変えることがあるので、知らせるときの倍率を読む
  const scaleRef = useRef(scale);

  useLayoutEffect(() => {
    scaleRef.current = scale;
  }, [scale]);

  useLayoutEffect(() => {
    const view = viewRef.current;
    if (view !== null) {
      view.scrollLeft = left;
      view.scrollTop = top;
    }
  }, [viewRef, left, top]);

  const report = (next: number) => {
    const view = viewRef.current;
    if (view !== null && onChange !== undefined) {
      onChange({ scale: next, left: view.scrollLeft, top: view.scrollTop });
    }
  };

  // リンクを押したら、止まるのを待っている位置を待たずに知らせ、リンクが href を読む前に、その href に載るよう描き直す。
  // リンクのほかは待つ。描き直すと、押したチェックボックスの checked が、onChange が読む前に元へ戻る
  const flush = useEffectEvent((event: Event) => {
    if (timer.current === undefined || !(event.target instanceof Element) || event.target.closest("a[href]") === null) {
      return;
    }
    clearTimeout(timer.current);
    timer.current = undefined;
    flushSync(() => {
      report(scaleRef.current);
    });
  });

  // リンクを辿るのは、click（マウスと Enter）か、ボタンを押し下げた後（中ボタンと右クリックのメニュー）。どちらもリンクより先に
  // document で受ける。外したとき（# を読み直して開き直すとき）は、待っている古い位置を捨てる
  useEffect(() => {
    document.addEventListener("pointerdown", flush, true);
    document.addEventListener("click", flush, true);
    return () => {
      document.removeEventListener("pointerdown", flush, true);
      document.removeEventListener("click", flush, true);
      clearTimeout(timer.current);
    };
  }, []);

  const onScroll = () => {
    if (onChange === undefined) {
      return;
    }
    clearTimeout(timer.current);
    timer.current = setTimeout(() => {
      timer.current = undefined;
      report(scaleRef.current);
    }, scrollSettle);
  };

  return { report, onScroll };
}

// ZoomView は、width x height の図 children を、拡大・縮小とドラッグで動かして見せる（#23）。
// 図はスクロールする場所に入れ、倍率を掛けた大きさの入れ物の中で transform で縮める。動かすのはスクロールなので、
// ホイール・スクロールバー・矢印のキー（図にフォーカスがあるとき）でも動く。
// 右下の操作とキー（+ と = で拡大、- で縮小、0 で 100%）は、図か操作にフォーカスがあるときに効く。
// start は開いたときの倍率とスクロールの位置で、省くと 100%・左上。開いた後に倍率が変わっても読まないので、当て直すなら呼ぶ側が開き直す。onChange には、倍率を変えたときと、スクロールが止まったとき（止まる前にページのどこかを押したら、そのとき）に知らせる。
// 版はそれぞれ別の HTML なので、持ち越すなら呼ぶ側が start に渡す。diagramClassName は、図の入れ物に足す class。
export function ZoomView({
  width,
  height,
  label,
  start = homeZoom,
  onChange,
  diagramClassName = "",
  children,
}: {
  width: number;
  height: number;
  label: string;
  start?: Zoom;
  onChange?: (zoom: Zoom) => void;
  diagramClassName?: string;
  children: ReactNode;
}) {
  const [scale, setScale] = useState(start.scale);
  const frameRef = useRef<HTMLDivElement>(null);
  const viewRef = useRef<HTMLElement>(null);
  const { panning, ...panHandlers } = usePan(viewRef);
  const { report, onScroll } = useZoomReport(viewRef, start, scale, onChange);

  const moveTo = (next: number, scroll: (view: HTMLElement) => { left: number; top: number }) => {
    const view = viewRef.current;
    if (view === null) {
      return;
    }
    const target = scroll(view);
    flushSync(() => {
      setScale(next);
    });
    view.scrollLeft = target.left;
    view.scrollTop = target.top;
    report(next);
  };

  const zoomTo = (next: number) => {
    moveTo(next, (view) => ({
      left: keepAnchor(view.scrollLeft, view.clientWidth / half, scale, next),
      top: keepAnchor(view.scrollTop, view.clientHeight / half, scale, next),
    }));
  };

  const fitAll = () => {
    moveTo(
      fitZoom(
        { width: viewRef.current?.clientWidth ?? 0, height: viewRef.current?.clientHeight ?? 0 },
        { width, height },
      ),
      () => ({ left: 0, top: 0 }),
    );
  };

  const onKeyDown = useEffectEvent((event: KeyboardEvent) => {
    const next = keyZoom(event, scale);
    if (next !== null) {
      event.preventDefault();
      zoomTo(next);
    }
  });

  useEffect(() => {
    const frame = frameRef.current;
    frame?.addEventListener("keydown", onKeyDown);
    return () => {
      frame?.removeEventListener("keydown", onKeyDown);
    };
  }, []);

  return (
    <div ref={frameRef} className="zoom-frame">
      <section
        ref={viewRef}
        className={panning ? "diagram-scroll diagram-scroll--panning" : "diagram-scroll"}
        aria-label={label}
        // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- スクロールする図は、矢印のキーで動かせるよう、フォーカスできる必要がある
        tabIndex={0}
        onScroll={onScroll}
        {...panHandlers}
      >
        <div className="diagram-sizer" style={{ width: width * scale, height: height * scale }}>
          <div
            className={diagramClassName === "" ? "diagram" : `diagram ${diagramClassName}`}
            style={{ width, height, transform: `scale(${scale})` }}
          >
            {children}
          </div>
        </div>
      </section>
      <ZoomControls scale={scale} onZoom={zoomTo} onFit={fitAll} />
    </div>
  );
}
