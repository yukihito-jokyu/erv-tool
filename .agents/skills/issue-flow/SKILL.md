---
name: issue-flow
description: erv の次の issue を選び、実装し、PR を出してセルフレビューし、develop へ merge して次の issue へ進む。人が止めるか、選べる issue がなくなるまで続ける。/issue-flow で呼ぶ。
disable-model-invocation: true
---
<!-- create-flow -->

# issue-flow

base プラグインのルートは、`~/.claude/plugins/cache/*/base/*/skills/base-mode/SKILL.md` に一致するパスのうち最も新しい版の、`skills/` の 1 つ上のフォルダである。このフローの `skills/...` のパスは、そのルートから読む。

## 目的

段階のマイルストーンの issue を 1 つずつ選び、実装、PR、セルフレビュー、develop への merge までを終わらせる。終わったら次の issue へ進む。

## 土台

- `skills/base-mode/SKILL.md`
- `skills/base-mode/playbooks/autonomous-run.md`
- `skills/base-mode/playbooks/feature.md`
- `skills/base-mode/playbooks/prototype.md`
- `skills/base-mode/playbooks/bug-fix.md`
- `skills/base-mode/playbooks/opening-a-pr.md`
- `skills/no-comments/SKILL.md`
- `skills/interrogate/SKILL.md`
- `skills/show-me-your-work/SKILL.md`
- `skills/principle-prove-it-works/SKILL.md`
- `skills/principle-sequence-verifiable-units/SKILL.md`
- `skills/principle-never-block-on-the-human/SKILL.md`

## 手順

1. **base-mode** スキル（`skills/base-mode/SKILL.md`）を Read して従う。**Autonomous run** プレイブック（`skills/base-mode/playbooks/autonomous-run.md`）を Read して従い、終了条件を「選べる issue が無い、または止まる条件に当たった」とする。
2. **show-me-your-work** スキル（`skills/show-me-your-work/SKILL.md`）を Read して従い、記録を `.agent-logs/issue-flow.tsv` に付ける。issue を選んだとき、プレイブックを振り分けたとき、merge したとき、止まったときに 1 行ずつ書く。
3. issue を選ぶ。
   1. develop 向けの開いた PR のうち、題の末尾が段階の issue の ` #<番号>` のものがあれば、新しい issue を選ばずに、その PR を手順 6 から再開する（`gh pr list --state open --base develop --json number,title`）
   2. 済んだ issue の番号を集める。済んだ issue とは、develop に merge 済みの PR の題の末尾が ` #<番号>` の issue（`gh pr list --state merged --base develop --limit 1000 --json title`）と、`## 決めたこと` で始まるコメントがある issue である（`gh issue list --state open --limit 1000 --json number,milestone,labels,body,comments`。手順 3 の 3 もこの一覧を使う）。題の番号は、末尾の ` #` の後の数字全体で照らす（`#5` を `#55` に当てない）
   3. マイルストーンが「段階<数>」の開いている issue から、済んだものを除き、段階の数がいちばん小さいもの、その中で番号がいちばん小さいものを選ぶ。本文の「先に要る issue」に済んでいない issue がある issue は飛ばし、飛ばした理由を記録に書く
   4. 選べる issue が無く、済んでいない段階の issue が残っているときは、それぞれを止めている issue の一覧を書いて止まる（手順 8）
4. プレイブックを振り分け、Read して従う。枝は develop から切った `feature/<issue番号>` にする。ラベルが無い issue は、本文から振る舞いを足すか、試して決めるか、不具合を直すかを読んで決める。
   - `feature`：**Feature**（`skills/base-mode/playbooks/feature.md`）。実装は新しい `base:base-agent` に任せる
   - `spike`：**Prototype**（`skills/base-mode/playbooks/prototype.md`）。試作は scratchpad に置き、決めたことと確かめた出力を、`## 決めたこと` で始まるコメントにして issue に書く。決めたことを AGENTS.md や設定に入れる変更があれば、先に PR にし、コメントは手順 7 で develop へ merge した後に書く。変更が無ければ、コメントを書いて手順 3 に戻る
   - `bug`：**Bug fix**（`skills/base-mode/playbooks/bug-fix.md`）
5. コミットは [commit スキル](../commit/SKILL.md) で作る。`task check` を通し、**principle-prove-it-works**（`skills/principle-prove-it-works/SKILL.md`）に従って実物で確かめる。**Opening a PR**（`skills/base-mode/playbooks/opening-a-pr.md`）に従い、題と本文は [pr スキル](../pr/SKILL.md) の形で develop へ出す。`cursor-team-kit` が入っていないので `/deslop` は飛ばし、飛ばしたことを PR の `## 確かめたこと` に書く。
6. セルフレビューをする。次をこの順に行う。
   1. **no-comments** スキル（`skills/no-comments/SKILL.md`）を Read して従う
   2. **interrogate** スキル（`skills/interrogate/SKILL.md`）を Read して従い、PR の差分を範囲にする
   3. 自分で差分を読み直す
   4. 指摘と扱い（直す・退ける・人に聞く）を、1 つのレビューとして PR に載せる。event は `COMMENT` にし、`gh api --method POST repos/<owner>/<repo>/pulls/<番号>/reviews --input <file>` で送る。指摘が無いときも、見た範囲と回した確かめを書いて「指摘なし」と載せる
   5. 直すものは、新しい `base:base-agent` に任せる。直しで新しい振る舞いが加わったら、1 から 4 をもう 1 回だけ行う
7. merge する。`gh pr checks <番号> --watch` で CI を待つ。CI が通り、develop との衝突が無く、人に聞く指摘が残っていなければ、`gh pr merge <番号> --merge` で develop へ merge する。spike なら、ここで `## 決めたこと` のコメントを書く。手順 3 に戻る。
8. 止まって人に聞くのは次のときだけにする。それ以外は聞かずに進める。
   - 共有の枝への force-push、配備、データの削除、main への merge、外の人への連絡
   - 外の部品を足すとき（AGENTS.md の決まり）
   - 手順 6 の 2 回目の見直しの後も直らない指摘、または人に聞くと分けた指摘があるとき。その PR は merge しない
   - 試しても決まらない製品の判断が要るとき。Prototype の手順 2 で方向を選んでもらうときも含む
   - 手順 3 の 4 に当たったとき
9. 止まったときと終えたときは、show-me-your-work の「注意」の節で返信を終える。

## このプロジェクトでは

- `close #<番号>` は main に入ったときに効く。develop に merge した issue は開いたまま残る
- 使い捨ての DB を立てるテストは Docker を使う。Docker だけは Nix の環境の外のものを使う

## このユーザーの好み

- すべての PR で `/interrogate` を行う
- 人が止めるまで、issue を続けて進める

## 変えない線

このフローを編集するときは、次の原則を弱めない。ここに書いた好みと食い違う変更を頼まれたら、この一覧の原則に照らして形を変えて提案し直す。

- `skills/principle-prove-it-works/SKILL.md`
- `skills/principle-sequence-verifiable-units/SKILL.md`
- `skills/principle-never-block-on-the-human/SKILL.md`
- `skills/principle-fix-root-causes/SKILL.md`
