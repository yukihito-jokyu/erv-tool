// 関連の線の詳細（#29）と、記録の依頼（#30）。Go の sitefs の relationDetail と同じ形。

import { isRecord, oneOf, PageDataError, records, stringField, texts } from "./read-json";

// RecordAction は、関連の詳細のボタンで頼む記録の操作（#30）。confirm は「確認済みにする」、exclude は「除外する」。
export type RecordAction = "confirm" | "exclude";

// RecordRequest は、ボタンでコピーする、AI への依頼文と記録ファイルに貼る下書き（Go の domain.RecordRequest.Text）。
export type RecordRequest = { action: RecordAction; text: string };

// RelationDetail は、ER 図で線を選んだとき右に出す詳細（#29）。文は Go の domain.RelationDetail が決める。inference は
// 「erv の推定」、grounds は「確かめた根拠」（外部キーの制約、記録の根拠の順。無ければ空）、since は列を足した版（分からなければ空）。
// requests は頼める操作の依頼文（確認済みにする、除外するの順。頼めない操作は含まない）、recordNotes は頼めない操作のわけ（#30）。
export type RelationDetail = {
  inference: string;
  grounds: string[];
  since: string;
  requests: RecordRequest[];
  recordNotes: string[];
};

const recordActions: readonly RecordAction[] = ["confirm", "exclude"];

// parseDetail は、線の詳細を読む。項目が無ければ（Go が詳細を省いた線）null。
export function parseDetail(value: unknown): RelationDetail | null {
  if (value === undefined || value === null) {
    return null;
  }
  if (!isRecord(value)) {
    throw new PageDataError("detail must be an object");
  }
  return {
    inference: stringField(value, "inference"),
    grounds: texts(value.grounds, "grounds"),
    since: stringField(value, "since"),
    requests: records(value.requests, "requests").map((q) => ({
      action: oneOf(recordActions, q.action, "record action"),
      text: stringField(q, "text"),
    })),
    recordNotes: texts(value.recordNotes, "recordNotes"),
  };
}
