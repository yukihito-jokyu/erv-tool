---
name: pr
description: 枝の作業から PR を作って出す。
disable-model-invocation: true
---

# pr

枝のコミットから PR を作り、develop へ出す。PR の作成は人に聞かずに進める。

## 決まり

- 日本語で書く。文章は [japanese-writing](../japanese-writing/SKILL.md) に従う
- 題は `<日本語の題> #<issue番号>`
- 本文は `.github/pull_request_template.md` に沿う。先頭に `close #<issue番号>`、見出しはこの順に6つ
  1. `## なぜ`：ゴールから書く
  2. `## 何を変えたか`
  3. `## 範囲`：入れたものと入れなかったもの
  4. `## トレードオフ`：採らなかった案と、設計書から決まらず自分で選んだこと
  5. `## 影響範囲`
  6. `## 確かめたこと`：コマンドと結果、実物で確かめたこと
- 中身の無い見出しは消す。本文は40行以内にする（画面の証跡の行は数えない）
- 長い証拠（ログ・長い表）は PR のコメントに置き、本文からそのコメントを参照する
- 下書き（draft）にしない。出す先は develop

## 手順

1. `git log develop..HEAD` と `git diff develop...HEAD` で枝の作業を読む
2. テンプレートに沿って本文を書く
3. `git push -u origin HEAD` で枝を push する
4. `gh pr create --base develop --title "<題> #<issue番号>" --body-file <本文のファイル>` で PR を出す
5. 長い証拠があれば `gh pr comment` で足し、本文から参照する
