// ER 図の画面の表示の切り替え。版の画面は別々の HTML なので、URL の # に載せて、版のリンクで持ち越す。
// 既定（差分のみ・主キーと変更・推定の関連を出す・テナントの列を隠す・100%・左上）では # を付けない。
import type { Zoom } from "./zoom";
import { homeZoom, maxZoom, minZoom } from "./zoom";

// ViewMode は、表示範囲。diff は ER 図「差分のみ」、full は「全体」。
export type ViewMode = "diff" | "full";

// ColumnMode は、ER 図「全体」の箱に出す列。keys は「主キーと変更」、all は「すべての列」。
export type ColumnMode = "keys" | "all";

// zoom は、全体の図の倍率とスクロールの位置（#23）。全体の図は箱の場所が版を通して変わらないので、版を移っても同じ所を見せる。
// 差分のみの図は版ごとに大きさも並びも違うので、持ち越さない（読まず、書かない）。
// tenants は、ヘッダの「テナントの列」で、テナントの列を箱に出すか。既定は隠す。
// inferred は、ヘッダの「推定の関連」で、推定の関連の線を描くか（#28）。既定は描く。
export type ViewState = { view: ViewMode; columns: ColumnMode; inferred: boolean; tenants: boolean; zoom: Zoom };

export const defaultView: ViewState = { view: "diff", columns: "keys", inferred: true, tenants: false, zoom: homeZoom };

const percent = 100;

function readCount(text: string | null): number | null {
  if (text === null || !/^\d{1,7}$/u.test(text)) {
    return null;
  }
  return Number(text);
}

function readZoom(params: URLSearchParams): Zoom {
  const scale = readCount(params.get("zoom") ?? String(percent));
  const left = readCount(params.get("x") ?? "0");
  const top = readCount(params.get("y") ?? "0");
  if (scale === null || left === null || top === null || scale < minZoom * percent || scale > maxZoom * percent) {
    return homeZoom;
  }
  return { scale: scale / percent, left, top };
}

// readViewState は、URL の # の中身（先頭の # はあってもなくてもよい）から表示を読む。知らない値は既定にする。
export function readViewState(hash: string): ViewState {
  const params = new URLSearchParams(hash.replace(/^#/u, ""));
  const view = params.get("view") === "full" ? "full" : "diff";
  return {
    view,
    columns: params.get("columns") === "all" ? "all" : "keys",
    inferred: params.get("inferred") !== "hidden",
    tenants: params.get("tenants") === "shown",
    zoom: view === "full" ? readZoom(params) : homeZoom,
  };
}

function writeZoom(params: URLSearchParams, zoom: Zoom) {
  if (zoom.scale !== homeZoom.scale) {
    params.set("zoom", String(Math.round(zoom.scale * percent)));
  }
  if (zoom.left !== homeZoom.left) {
    params.set("x", String(Math.round(zoom.left)));
  }
  if (zoom.top !== homeZoom.top) {
    params.set("y", String(Math.round(zoom.top)));
  }
}

// viewHash は、state を URL の # にする。既定の値は書かない。全部が既定なら空。
export function viewHash(state: ViewState): string {
  const params = new URLSearchParams();
  if (state.view !== defaultView.view) {
    params.set("view", state.view);
  }
  if (state.columns !== defaultView.columns) {
    params.set("columns", state.columns);
  }
  if (state.inferred !== defaultView.inferred) {
    params.set("inferred", "hidden");
  }
  if (state.tenants !== defaultView.tenants) {
    params.set("tenants", "shown");
  }
  if (state.view === "full") {
    writeZoom(params, state.zoom);
  }
  const text = params.toString();
  return text === "" ? "" : `#${text}`;
}

// withView は、書き出したファイルへのリンク href に、state の # を付ける。
export function withView(href: string, state: ViewState): string {
  return href.replace(/#.*$/u, "") + viewHash(state);
}

// relationLink は、ER 図のファイル href を、鍵が key の関連の線を選んで開くリンクにする（#31）。線は「差分のみ」に無いことが
// あるので「全体」で開く。選んだものは # に残さない（#29）ので、relation は開いたときに一度だけ読み、消す（usePicked）。
export function relationLink(href: string, key: string): string {
  const params = new URLSearchParams({ view: "full", relation: key });
  return `${href.replace(/#.*$/u, "")}#${params.toString()}`;
}

// readRelationKey は、URL の # から、開いたときに選ぶ関連の鍵（relationLink）を読む。無ければ null。
export function readRelationKey(hash: string): string | null {
  return new URLSearchParams(hash.replace(/^#/u, "")).get("relation");
}
