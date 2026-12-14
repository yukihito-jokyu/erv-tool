// ER 図の画面の表示の切り替え。版の画面は別々の HTML なので、URL の # に載せて、版のリンクで持ち越す。
// 既定（差分のみ・主キーと変更・テナントの列を隠す）では # を付けない。

// ViewMode は、表示範囲。diff は ER 図「差分のみ」、full は「全体」。
export type ViewMode = "diff" | "full";

// ColumnMode は、ER 図「全体」の箱に出す列。keys は「主キーと変更」、all は「すべての列」。
export type ColumnMode = "keys" | "all";

// tenants は、ヘッダの「テナントの列」で、テナントの列を箱に出すか。既定は隠す。
export type ViewState = { view: ViewMode; columns: ColumnMode; tenants: boolean };

export const defaultView: ViewState = { view: "diff", columns: "keys", tenants: false };

// readViewState は、URL の # の中身（先頭の # はあってもなくてもよい）から表示を読む。知らない値は既定にする。
export function readViewState(hash: string): ViewState {
  const params = new URLSearchParams(hash.replace(/^#/u, ""));
  return {
    view: params.get("view") === "full" ? "full" : "diff",
    columns: params.get("columns") === "all" ? "all" : "keys",
    tenants: params.get("tenants") === "shown",
  };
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
  if (state.tenants !== defaultView.tenants) {
    params.set("tenants", "shown");
  }
  const text = params.toString();
  return text === "" ? "" : `#${text}`;
}

// withView は、書き出したファイルへのリンク href に、state の # を付ける。
export function withView(href: string, state: ViewState): string {
  return href.replace(/#.*$/u, "") + viewHash(state);
}
