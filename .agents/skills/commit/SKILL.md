---
name: commit
description: 作業の差分を、確かめられる小さな単位に分けてコミットする。erv-mode の手順書の中で呼ぶ。
disable-model-invocation: true
---

# commit

差分を読み、確かめられる小さな単位に分けてコミットする。

## 決まり

- メッセージは日本語で書く。文章は [japanese-writing](../japanese-writing/SKILL.md) に従う
- 形は `.commit-template` の `<絵文字> <題> #<issue番号>`。絵文字はテンプレートの表から選ぶ
- 題の末尾に `#<issue番号>` を書く。番号は枝 `feature/<issue番号>` から取る。わからないときは書かない
- 1つのコミットは、それだけで確かめられる単位にする（[確かめられる単位に分ける](../principle-sequence-verifiable-units/SKILL.md)）。目的の違う変更を1つにまとめない
- `Co-Authored-By` の行は、モデルの名前に依らず足さない
- pre-commit の検査で落ちたら、指摘を直して同じファイルをステージングし直し、コミットし直す。`--no-verify` で飛ばさない

## 手順

1. `git status` と `git diff` で差分を読む
2. 同じ目的の変更をステージングする
3. コミットする
4. 2 と 3 を、コミットしていない変更が無くなるまで繰り返す
