---
name: japanese-writing
description: 日本語の文章を、自然で読みやすく、わかりやすく書く・直す・推敲するためのスキル。返答、PR の説明文、コミットメッセージ、設計書やガイドなどの文書のほか、議事録（文字起こしからの作成を含む）、調査レポート、リサーチメモ、企画書、メール、スライド構成、技術記事、note やブログ、エッセイの作成と推敲に使う。自然な日本語にしたい、読みやすくしたい、簡潔にしたい、結論から書きたいといった依頼や、読みづらい、わかりにくい、AI っぽい、英語の直訳っぽい、日本語として不自然といった指摘にも使う。AI が書いた日本語を、意味と条件を保ったまま推敲し、不自然な比喩、あいまいな主述関係、不要な装飾やコピー調を整える。書き換えずに AI らしさを判定・採点する依頼と、自分の文体を学ばせたいという依頼にも対応する。
license: MIT
argument-hint: "[write|score|polish] [quick|full] [対象ファイルや依頼内容]"
allowed-tools: Bash(python3 ${CLAUDE_SKILL_DIR}/scripts/yomiyasu_lint.py *) Bash(python3 ${CLAUDE_SKILL_DIR}/scripts/yomiyasu_check.py *) Bash(python ${CLAUDE_SKILL_DIR}/scripts/yomiyasu_lint.py *) Bash(python ${CLAUDE_SKILL_DIR}/scripts/yomiyasu_check.py *) Bash(py -3 ${CLAUDE_SKILL_DIR}/scripts/yomiyasu_lint.py *) Bash(py -3 ${CLAUDE_SKILL_DIR}/scripts/yomiyasu_check.py *)
---

# japanese-writing

日本語の文章を書く・直すときの決まりと手順。erv-mode は「日本語の文章（返答・PR・コミット・文書）は japanese-writing に従う」と引いている。場面ごとに、どこまで当てるかを次の表で決める。

| 場面 | 当てるもの |
| --- | --- |
| 返答（作業の報告、説明、質問） | 下の「共通の決まり」。スクリプトはかけない。送る前に、名詞にまとめた言い方や作った呼び名が残っていないかを読み返す |
| コミットメッセージ | commit スキルの形に、共通の決まりを当てる |
| PR の説明文 | 共通の決まりと [doc-types/pr.md](references/doc-types/pr.md)。長い説明文は「書く・直す」のクイックで lint をかける |
| 文書（設計書、スキル、ガイド、議事録など） | 「書く・直す」の手順。文書の種類の資料があれば読む |

パスは、このファイルのあるフォルダ（`${CLAUDE_SKILL_DIR}`）から数える。

## 共通の決まり

どの場面でも当てる。細部と例は [writing-guide.md](references/writing-guide.md) と [polish.md](references/polish.md) にある。

1. 元にない内容を足さない。事実・数値・人名・日付・条件・評価・方針のほか、確信の度合いを変えること、元にない「理由は3つある」のような数の枠組み、一般論の注意も「足す」に入る。素材が足りなければ推測で埋めず、何が足りないかを伝える
2. 意味を保つ。直す前と後で、主張、比重（何を否定し何を並べるか）、言い切りの強さ（断定・推量・許可・義務）、文の働き（事実・意見・依頼・予定）と時制を同じにする
3. 結論を先に書く。「以下で説明します」のような予告だけの文、本文を繰り返すだけの結び、褒め言葉や相づちの書き出しは書かない
4. 読み手がその分野で自分で書くときの呼び名を使う。1つのものは最後まで同じ名前で呼ぶ。書き手が作った短い呼び名、作業用の名前（ブランチ名、条件名）、識別子の言い換えは出さない
5. 比喩、擬人化、英語の逐語訳、話し言葉の動詞（「ログを吐く」「効く」「拾う」）は、何が何をどうするかの文に戻す。戻す先が元の文や資料から一つに決まらなければ直さず、読み方の候補を挙げて聞く
6. 誰が何をするかを書く。動作を名詞にまとめた言い方（「〜の対応」「〜の確かめ」）は動詞の文に戻す。元にない動作主は補わない
7. 一文に主張は1つ。主語と述語を近づける。長いことだけを理由に文を削らない
8. 打ち消しは、誤解を正す・意味を絞る・注意として要るものだけ残す。誰も言っていない思い込みを先回りして打ち消す文は削る
9. 誇張、演出、決まり文句、中身のない硬い漢語（「多角的」「包括的」）は、削るだけで外す。別の言葉で補わない
10. 飾らない。太字は本当に目立たせる1か所だけ、絵文字とダッシュは使わない。行を言い直すだけの「**ラベル**: 説明」は文にする。括弧に入れるのは読点も句点もない短いものだけ
11. 箇条書きは、本当に独立して並ぶ項目（宿題の一覧、手順）に使う。因果や経緯は地の文で書く。項目を3つにそろえない。同じ文型を3回続けない
12. 既存の文書を直すときは、書き手の癖（敬語の度合い、表記、話し言葉の引用、節ごとの不揃い）を均さない。意味の分かる言葉を好みで言い換えない

## 手順の選び方

| 依頼 | 手順 |
| --- | --- |
| 新しく書く、既存の文書を直す（既定） | [writing-guide.md](references/writing-guide.md)。日常はクイック、対外の文書や1万字を超える文書はフル |
| 意味を保った厳密な推敲と、検査の記録を残す（`polish`） | [polish.md](references/polish.md)。lint・diff・照合をスクリプトで回し、決まった形で報告する |
| 書き換えずに AI らしさを判定・採点する（`score`） | [diagnose.md](references/diagnose.md) |
| 自分の文体を学ばせる | writing-guide.md §1「文体プロファイル」と [style-profile-template.md](assets/style-profile-template.md) |
| `uv` も Python も使えない | [manual-checklist.md](references/manual-checklist.md) で目で確かめる |

2つの手順の決まりが食い違うとき（見出しを結論にするか項目名にするか、など）は、そのとき使っている手順の決まりに従う。

## 参照資料

- 文書の種類：[references/doc-types/](references/doc-types/)。議事録（minutes）、スライド（slides）、マニュアル・社内ガイド（manual）は、前半が書く・直すときの目安、後半の「推敲での扱い」が推敲で直すものと直さないもの。ほかに report、memo、pr、article、incident、proposal、essay、formal、promo、mail、paper、script がある
- 分野：[references/domains/](references/domains/)（tech、business、essay）
- 推敲の細部：[review-points.md](references/review-points.md)（lint の指摘ごとの見方）、[slop-catalog.md](references/slop-catalog.md)（AI らしい型の一覧）、[calques.md](references/calques.md)（直訳語）、[rephrase-test.md](references/rephrase-test.md)（言い直しテスト）、[fact-recovery.md](references/fact-recovery.md) と [fact-recovery-details.md](references/fact-recovery-details.md)（抜けた事実の補い方）、[audience.md](references/audience.md)（読み手の段階）、[persona.md](references/persona.md)（書き手と読み手の関係と敬語）、[gemini-syntax.md](references/gemini-syntax.md)（決まりの根拠にした研究と書式の話）
- 語の一覧：[references/lists/](references/lists/)。`yomiyasu_lint.py` と `yomiyasu_diff.py` が読む

## スクリプト

| スクリプト | 使い方 | 手順 |
| --- | --- | --- |
| `scripts/lint.py` | `uv run ${CLAUDE_SKILL_DIR}/scripts/lint.py --json <file>`。`--reading-load` で読みにくい箇所、`--baseline` で前回との差 | writing-guide.md §4・§5 |
| `scripts/paragraphs.py`・`outline.py`・`terms.py` | `uv run ${CLAUDE_SKILL_DIR}/scripts/<名前>.py <file>`。段落ごとの一覧、見出しと先頭文、用語の初出 | §3・§5 |
| `scripts/calques.py`・`newfacts.py` | 分野から外れた呼び名の候補、元にない数値・固有名詞の一覧（`newfacts.py <元> <直した文書>` か `--git <file>`） | §6 |
| `scripts/semantic.py` | 話題の平板さを測る実験的な検出器。初回に約1GBのモデルを落とすので、フルで環境が許すときだけ | §4 |
| `scripts/calibrate.py` | lint の閾値を調べるための開発用。元のリポジトリの corpus/ が要る | なし |
| `scripts/yomiyasu_lint.py` | `python3 ${CLAUDE_SKILL_DIR}/scripts/yomiyasu_lint.py <file>`。推敲の候補を出す | polish.md Step 2 |
| `scripts/yomiyasu_check.py` | `run --source <元> --final <最終稿>` で lint と diff をまとめて回し、`verify --final <file>` で照合する。記録は git の最上位の `.yomiyasu/` に書く | polish.md Step 3〜5 |
| `scripts/yomiyasu_hook.py` | 任意のフック。`--print-config claude-code` で設定の例を出すだけで、設定は書き換えない。このリポジトリでは登録していない | なし |

`textcore.py`（lint.py などが使う共通の処理）、`yomiyasu_diff.py`、`markdown_visibility.py` は、ほかのスクリプトから読み込まれる。`scripts/fixtures/` は lint.py の動作を見るための見本の文書。作業中の中間ファイル（lint の JSON、元の文書の写し）はスクラッチパッドに置き、対象の文書の隣に置かない。

## 出どころとライセンス

このスキルは、[coji/natural-japanese](https://github.com/coji/natural-japanese)（MIT）と [nanaism/yomiyasu](https://github.com/nanaism/yomiyasu)（MIT）を1つにまとめ、pstack の unslop と technical-writing の考え方を共通の決まりに足したもの。

- [LICENSE](LICENSE)（MIT、nanaism）は yomiyasu から来たファイルに効く。`references/polish.md`、`audience.md`、`calques.md`、`fact-recovery.md`、`fact-recovery-details.md`、`gemini-syntax.md`、`persona.md`、`rephrase-test.md`、`review-points.md`、`slop-catalog.md`、`references/domains/`、`references/lists/`、`references/doc-types/` のうち report.md と memo.md を除くファイル（minutes.md・slides.md・manual.md では「推敲での扱い」の節）、`scripts/yomiyasu_*.py`、`scripts/markdown_visibility.py`、`assets/algo-artis.png`
- [UNICODE-LICENSE.txt](UNICODE-LICENSE.txt)（Unicode License V3）は、`scripts/yomiyasu_lint.py` に含まれる Unicode, Inc. のデータから作った表に効く
- natural-japanese から来たファイル（`references/writing-guide.md`、`diagnose.md`、`manual-checklist.md`、doc-types の report.md・memo.md と minutes.md・slides.md・manual.md の前半、ほかの `scripts/*.py`、`scripts/fixtures/`、`assets/style-profile-template.md`）は、元の SKILL.md の frontmatter に書かれた MIT。このリポジトリには元の LICENSE のファイルが入っていなかった
