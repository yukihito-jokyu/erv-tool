# AGENTS.md

AI コーディングエージェント（Claude Code・Codex）向けの作業ルール。`CLAUDE.md` はこのファイルを読み込むだけにする。

## プロジェクト概要

- erv：マイグレーションの SQL を版の順に読み、版ごとの ER 図・差分・関連・変更履歴・SQL の動きを、静的な HTML に書き出す Go の道具
- 設計の正本：[親の issue #2「erv で作るものと決めたこと」](https://github.com/yukihito-jokyu/erv-tool/issues/2)と、そこからつながるデザイン（Claude Design「erv 画面デザイン」）
- 道具の版は Nix（`flake.nix`・`flake.lock`）で固定する。direnv（`.envrc`）でこのフォルダに入ると開発の環境に入る。CI は検査の道具だけの `nix develop .#ci` を使う

## コマンド

| 目的                                      | コマンド           |
| ----------------------------------------- | ------------------ |
| 検証一式（完了前に必須）                  | `task check`       |
| 整形                                      | `task fmt`         |
| lint                                      | `task lint`        |
| テスト                                    | `task test`        |
| コミット前の検査を有効にする（最初に1回） | `lefthook install` |

## ディレクトリと置き場所

- Go のモジュールは直下の `go.mod`（module github.com/yukihito-jokyu/erv-tool）
- コードは次のフォルダに置く（#3 で決めた）

| フォルダ | 置くもの | 包み |
| --- | --- | --- |
| `cmd/erv/` | 入口の `main.go`。DI を手書きし、起動と終了のログを出す | `main`（`go install .../cmd/erv@latest` で `erv` が入る） |
| `internal/domain/` | 集約・値・`errors.go` | `domain` の1つ。集約ごとに分けない |
| `internal/usecase/` | `<集約>Usecase` と、interface を置く `port.go` | `usecase` の1つ。集約ごとに分けない |
| `internal/adapter/<相手>/` | port を満たす実装。相手ごとに1つ（命令の入口の `cli` など） | 相手ごとに1つ |
| `internal/infra/<道具>/` | 層の意味を持たない技術の土台（環境変数を読む `config` など） | 道具ごとに1つ |
- フォルダは、その中身を入れるときに初めて作る。空のフォルダを先に作らない

## 絶対に守るルール（Go の依存の向き）

- 依存は `main.go → adapter → usecase → domain` の一方向。逆向きの import をしない
- domain は標準ライブラリと domain 以外を import しない
- usecase は `database/sql`・`net/http` を import しない。外とのやりとりは `port.go` の interface を通す
- adapter 同士は import しない。adapter は infra を import しない
- infra は domain・usecase・adapter を import しない
- これらは `.golangci.yml` の depguard で検出される。**lint の指摘を設定の変更で黙らせない**

## 実装ルール（Go）

- interface は **使う側** で定義する。コンストラクタは struct を返す
- domain のフィールドは非公開にし、`New` で不変条件を検証する。保存したものからの復元は `Reconstruct` で行う
- domain に setter を作らない。状態を変えるメソッドには操作の名前を付け、`New` と同じ規則で検証する
- domain は他の集約を ID だけで持つ。数値は下限だけでなく上限も検証する。エラーは `errors.go` に `var ( ErrXxx = errors.New("<集約>: ...") )` のブロックで書く
- usecase は `<動詞><集約>Input`・`<集約>Usecase`・`<集約>Output` の形にする。interface は `port.go` にだけ置き、domain の型を外へ出さない
- adapter は `var _ usecase.X = (*X)(nil)` で port を満たすことを確かめる。`http.Client` や DB の接続は自分で作らず、コンストラクタで受け取る
- domain に `json` タグを付けない。JSON の名前は camelCase にする
- usecase は他の usecase を呼ばない
- エラーは `%w` で包み、`errors.Is` で判定する。ログは命令の入口の adapter と、`main.go` の起動と終了でだけ `log/slog` で出す
- 現在時刻は usecase の `now` から受け取る。環境変数は `infra/config` でだけ読む
- `util`・`common`・`pkg`・`helper`・`shared` を作らない。DI は `main.go` に手書きし、DI の部品を入れない
- 使ってよい外の部品は `.golangci.yml` の gomodguard の許可にあるものだけ（今は go.yaml.in/yaml/v3 だけ）。足すときは先に承認を得る

## テスト

- 既存のテストに倣い、テーブル駆動で書く。usecase は手書きのフェイクを使う（モックを作る道具は使わない）
- domain と usecase は必ずテストを書く
- 使い捨ての DB を立てるテストは、単体テストと分けて流せるようにする（#14）

## 作業の進め方

- 作業は base プラグインの `/base-mode` で進める
- 戻せる作業（issue・枝・コミット・push・PR の作成など）は聞かずに進め、確かめた結果を見せる。止まって聞くのは、共有の枝への force-push・配備・データの削除・main への merge・外の人への連絡と、この文書が承認を求めるもの（外の部品の追加）だけ
- 作業ごとに issue → 枝 `feature/<issue番号>` → develop への PR → AI の見直しと直し → develop への merge → 次の issue。見直しで人に聞く指摘が残ったら merge しない。main へ入れるのは人が確かめてから
- issue は段階のマイルストーン（「段階1 …」〜「段階7 …」）の小さい順、その中で番号の小さい順に進める。一覧は #2 にある
- コミットは [commit スキル](.agents/skills/commit/SKILL.md)、PR は [pr スキル](.agents/skills/pr/SKILL.md) に従う
- 道具や部品の版を決めるときは、公式の資料（手当ての期間など）の根拠を示してから決める
- スキルの正本は `.agents/skills/`。`.claude/skills` はそこへのリンク

## スキル

- 次の issue を選び、実装・セルフレビュー・develop への merge まで続けるときは [issue-flow](.agents/skills/issue-flow/SKILL.md)（`/issue-flow`）を使う
- CI のワークフローを作る・直すときは gha-workflow、見直すときは gha-review を使う。直した後は `uv run --locked --script .gha/gha.py check` を通す
- 日本語の文章を書く・直すときは japanese-writing を使う

## やってはいけないこと

- 依頼なしに `go.mod` の `go` ディレクティブや `flake.lock` を変える
- Nix の環境の外の道具（Homebrew の golangci-lint など）を使う。Docker だけは環境の外のものを使う
- 理由を書かずに `nolint` で指摘を消す
- 依頼されていない範囲の作り直し（必要なら提案する）
- `task check` が通らない状態での完了報告

## 完了前チェックリスト

1. `task check` が通る
2. 成功・失敗・未実施・人の確認待ちを分けて報告する
