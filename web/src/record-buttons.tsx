import { useState } from "react";

import type { RecordAction, RecordRequest, RelationDetail } from "./relation-detail";

const actionNames: Record<RecordAction, string> = { confirm: "確認済みにする", exclude: "除外する" };

// Copied は、ボタンを押してコピーした結果。failed なら、クリップボードに書けなかった（file:// で拒まれたなど）。
type Copied = { request: RecordRequest; failed: boolean };

// copyText は、text をクリップボードに書く。書けなければ偽を返す（navigator.clipboard が無い、書き込みを拒まれた）。
async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

// statusText は、コピーした結果の知らせ。
function statusText({ request, failed }: Copied): string {
  const name = actionNames[request.action];
  return failed
    ? `「${name}」の依頼文をコピーできませんでした。ブラウザがクリップボードへの書き込みを許していません。下の文をすべて選んでコピーしてください。`
    : `「${name}」の依頼文と下書きをコピーしました。AI に貼って頼んでください。`;
}

// CopyFallback は、コピーできなかった依頼文を、選んでコピーできる形で見せる。出したときに全体を選んでおく。
function CopyFallback({ request }: { request: RecordRequest }) {
  return (
    <textarea
      className="relation-record-text"
      aria-label={`「${actionNames[request.action]}」の依頼文と下書き`}
      readOnly
      value={request.text}
      ref={(el) => {
        el?.select();
      }}
    />
  );
}

// RecordButtons は、関連の詳細の「確認済みにする」「除外する」（#30。デザインの Full）。押すと、Go が作った AI への依頼文と
// 記録の下書きをコピーし、コピーしたことを知らせる。画面の中身は変えない。コピーできなければ、文を選んでコピーできる形で見せる。
// 頼めない操作のボタンは出さず、そのわけ（Go の recordNotes）を出す。
export function RecordButtons({ detail }: { detail: RelationDetail }) {
  const [copied, setCopied] = useState<Copied | null>(null);
  const { requests, recordNotes } = detail;
  if (requests.length === 0 && recordNotes.length === 0) {
    return null;
  }
  const copy = async (request: RecordRequest) => {
    setCopied({ request, failed: !(await copyText(request.text)) });
  };
  return (
    <div className="relation-record">
      {requests.length > 0 && (
        <>
          <div className="relation-record-buttons">
            {requests.map((request) => (
              <button
                key={request.action}
                type="button"
                className={`record-button record-button--${request.action}`}
                onClick={() => void copy(request)}
              >
                {actionNames[request.action]}
              </button>
            ))}
          </div>
          <p className="relation-record-note">
            押すと、AI への確認の依頼文と、記録に貼る下書きをコピーします。画面の中身は変わりません。
          </p>
        </>
      )}
      {recordNotes.map((note) => (
        <p key={note} className="relation-record-note">
          {note}
        </p>
      ))}
      <output className="relation-record-status">{copied === null ? "" : statusText(copied)}</output>
      {copied?.failed === true && <CopyFallback request={copied.request} />}
    </div>
  );
}
