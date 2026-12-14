import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { App } from "./app";
import { v1022 } from "./diagram-fixture";
import type { Links } from "./page-data";
import { ZoomView } from "./zoom-view";

afterEach(cleanup);

const content = { width: 1000, height: 600 };
const stepsToMin = 7;
const stepsToMax = 12;

function selectedBoxes(): string[] {
  return Array.from(document.querySelectorAll(".diagram-table--selected"), (el) => el.getAttribute("aria-label") ?? "");
}

function scrollOf(view: HTMLElement): { left: number; top: number } {
  return { left: view.scrollLeft, top: view.scrollTop };
}

function renderView() {
  render(
    <ZoomView width={content.width} height={content.height} label="ER 図">
      <p>図</p>
    </ZoomView>,
  );
  return screen.getByRole("region", { name: "ER 図" });
}

function percent(): string {
  return screen.getByRole("button", { name: /等倍に戻す/u }).textContent ?? "";
}

function scaledSize(view: HTMLElement): string {
  const sizer = view.firstElementChild as HTMLElement;
  return `${sizer.style.width} x ${sizer.style.height}`;
}

function setViewSize(view: HTMLElement, size: { width: number; height: number }) {
  Object.defineProperty(view, "clientWidth", { configurable: true, value: size.width });
  Object.defineProperty(view, "clientHeight", { configurable: true, value: size.height });
}

function setScroll(scroll: { left: number; top: number }) {
  const view = screen.getByRole("region", { name: "ER 図" });
  view.scrollLeft = scroll.left;
  view.scrollTop = scroll.top;
}

describe("ZoomView の右下の操作", () => {
  it("100% で開き、拡大・縮小で段ごとに倍率と中身の大きさを変える", () => {
    const view = renderView();
    expect(percent()).toBe("100%");
    expect(scaledSize(view)).toBe("1000px x 600px");

    fireEvent.click(screen.getByRole("button", { name: "拡大" }));
    expect(percent()).toBe("110%");
    expect(scaledSize(view)).toBe("1100px x 660px");

    fireEvent.click(screen.getByRole("button", { name: "縮小" }));
    fireEvent.click(screen.getByRole("button", { name: "縮小" }));
    expect(percent()).toBe("90%");
  });

  it("下限と上限では、縮小・拡大のボタンを押せないと示し、押しても倍率を変えない。フォーカスは外さない", () => {
    renderView();
    const zoomOut = screen.getByRole("button", { name: "縮小" });
    for (let i = 0; i < stepsToMin + 1; i++) {
      fireEvent.click(zoomOut);
    }
    expect(percent()).toBe("25%");
    expect(zoomOut.getAttribute("aria-disabled")).toBe("true");
    expect(zoomOut).toHaveProperty("disabled", false);

    const zoomIn = screen.getByRole("button", { name: "拡大" });
    for (let i = 0; i < stepsToMax + 1; i++) {
      fireEvent.click(zoomIn);
    }
    expect(percent()).toBe("200%");
    expect(zoomIn.getAttribute("aria-disabled")).toBe("true");
    expect(zoomIn).toHaveProperty("disabled", false);
    expect(zoomOut.getAttribute("aria-disabled")).toBe("false");
  });

  it("倍率のボタンで 100% に戻す", () => {
    renderView();
    fireEvent.click(screen.getByRole("button", { name: "縮小" }));
    fireEvent.click(screen.getByRole("button", { name: /等倍に戻す/u }));
    expect(percent()).toBe("100%");
  });

  it("全体を表示で、図の全体が表示の場所に収まる倍率にし、左上へ戻す", () => {
    const view = renderView();
    setViewSize(view, { width: 500, height: 600 });
    setScroll({ left: 200, top: 100 });

    fireEvent.click(screen.getByRole("button", { name: "全体を表示" }));
    expect(percent()).toBe("50%");
    expect(scaledSize(view)).toBe("500px x 300px");
    expect(scrollOf(view)).toStrictEqual({ left: 0, top: 0 });
  });

  it("拡大しても、表示の場所の真ん中に同じ所が残るようスクロールする", () => {
    const view = renderView();
    setViewSize(view, { width: 400, height: 200 });
    setScroll({ left: 100, top: 50 });

    fireEvent.click(screen.getByRole("button", { name: "拡大" }));
    expect(scrollOf(view)).toStrictEqual({ left: 130, top: 65 });
  });
});

describe("ZoomView のキーボード", () => {
  it.each([
    { key: "+", want: "110%" },
    { key: "=", want: "110%" },
    { key: "-", want: "90%" },
  ])("図にフォーカスがあるとき、$key で $want にする", ({ key, want }) => {
    const view = renderView();
    fireEvent.keyDown(view, { key });
    expect(percent()).toBe(want);
  });

  it("「拡大」にフォーカスしたまま + で 200% にしても、フォーカスが残り、続く - で縮小する", () => {
    renderView();
    const zoomIn = screen.getByRole("button", { name: "拡大" });
    for (let i = 0; i < stepsToMax - 1; i++) {
      fireEvent.click(zoomIn);
    }
    zoomIn.focus();
    fireEvent.keyDown(zoomIn, { key: "=" });
    expect(percent()).toBe("200%");
    expect(zoomIn).toHaveProperty("disabled", false);
    expect(document.activeElement).toBe(zoomIn);
    fireEvent.keyDown(zoomIn, { key: "-" });
    expect(percent()).toBe("175%");
  });

  it("0 で 100% に戻す。操作のボタンにフォーカスがあっても効く", () => {
    const view = renderView();
    fireEvent.keyDown(view, { key: "-" });
    fireEvent.keyDown(screen.getByRole("button", { name: "拡大" }), { key: "0" });
    expect(percent()).toBe("100%");
  });

  it("Ctrl や ⌘ を押しながらのキーは、ブラウザの拡大に任せて変えない", () => {
    const view = renderView();
    fireEvent.keyDown(view, { key: "+", ctrlKey: true });
    fireEvent.keyDown(view, { key: "-", metaKey: true });
    expect(percent()).toBe("100%");
  });

  it("図の外のキーでは変えない", () => {
    renderView();
    fireEvent.keyDown(document.body, { key: "+" });
    expect(percent()).toBe("100%");
  });

  it("図はフォーカスでき、矢印のキーでスクロールできる", () => {
    const view = renderView();
    expect(view.tabIndex).toBe(0);
  });
});

describe("ZoomView のドラッグ", () => {
  const links: Links = { er: "index.html", relations: "r.html", history: "h.html", sqlFlow: "s.html" };
  const panel = { file: "V1_0_22__add_invoices.sql", description: "", objectChanges: [] };

  function renderV1022() {
    render(
      <App
        data={{
          screen: "er",
          version: "1_0_22",
          prev: null,
          next: null,
          links,
          versions: [],
          diagram: v1022,
          panel,
          unchanged: [],
          tenantColumns: false,
          groups: [],
        }}
      />,
    );
    return screen.getByRole("region", { name: "ER 図" });
  }

  it("ドラッグした分だけ逆へスクロールし、ドラッグの終わりのクリックでは箱を選ばない", () => {
    const view = renderV1022();
    setScroll({ left: 300, top: 200 });
    const button = screen.getByRole("button", { name: "orders を選ぶ" });

    fireEvent.pointerDown(button, { pointerType: "mouse", button: 0, clientX: 100, clientY: 100 });
    fireEvent.pointerMove(button, { pointerType: "mouse", buttons: 1, clientX: 60, clientY: 70 });
    expect(scrollOf(view)).toStrictEqual({ left: 340, top: 230 });
    fireEvent.pointerUp(button, { pointerType: "mouse", clientX: 60, clientY: 70 });
    fireEvent.click(button);
    expect(selectedBoxes()).toStrictEqual([]);

    fireEvent.pointerDown(button, { pointerType: "mouse", button: 0, clientX: 100, clientY: 100 });
    fireEvent.pointerUp(button, { pointerType: "mouse", clientX: 100, clientY: 100 });
    fireEvent.click(button);
    expect(selectedBoxes()).toStrictEqual(["orders 注文（変更）"]);
  });

  it("図の外でボタンを離した後は、ボタンを押さずに動かしてもスクロールしない", () => {
    const view = renderV1022();
    setScroll({ left: 300, top: 200 });
    const button = screen.getByRole("button", { name: "orders を選ぶ" });

    fireEvent.pointerDown(button, { pointerType: "mouse", button: 0, clientX: 100, clientY: 100 });
    fireEvent.pointerMove(button, { pointerType: "mouse", buttons: 0, clientX: 60, clientY: 70 });
    expect(scrollOf(view)).toStrictEqual({ left: 300, top: 200 });
    fireEvent.click(button);
    expect(selectedBoxes()).toStrictEqual(["orders 注文（変更）"]);
  });

  it.each([
    {
      end: "図の外でボタンを離して戻る",
      finish: (button: HTMLElement) => {
        fireEvent.pointerMove(button, { pointerType: "mouse", buttons: 0, clientX: 150, clientY: 100 });
      },
    },
    {
      end: "ブラウザが取り消す",
      finish: (button: HTMLElement) => {
        fireEvent.pointerCancel(button, { pointerType: "mouse" });
      },
    },
  ])("ドラッグが「$end」で終わった後も、キーボードで押した箱を選ぶ", ({ finish }) => {
    renderV1022();
    const button = screen.getByRole("button", { name: "orders を選ぶ" });

    fireEvent.pointerDown(button, { pointerType: "mouse", button: 0, clientX: 100, clientY: 100 });
    fireEvent.pointerMove(button, { pointerType: "mouse", buttons: 1, clientX: 140, clientY: 100 });
    finish(button);
    fireEvent.click(button);
    expect(selectedBoxes()).toStrictEqual(["orders 注文（変更）"]);
  });

  it("少しだけ動いたクリックは、ドラッグにせず箱を選ぶ", () => {
    const view = renderV1022();
    setScroll({ left: 300, top: 200 });
    const button = screen.getByRole("button", { name: "orders を選ぶ" });

    fireEvent.pointerDown(button, { pointerType: "mouse", button: 0, clientX: 100, clientY: 100 });
    fireEvent.pointerMove(button, { pointerType: "mouse", buttons: 1, clientX: 102, clientY: 101 });
    fireEvent.pointerUp(button, { pointerType: "mouse", clientX: 102, clientY: 101 });
    fireEvent.click(button);
    expect(scrollOf(view)).toStrictEqual({ left: 300, top: 200 });
    expect(selectedBoxes()).toStrictEqual(["orders 注文（変更）"]);
  });
});
