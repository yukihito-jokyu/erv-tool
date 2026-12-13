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
   1. develop 向けの開いた PR のうち、題の末尾が段階の issue か #25 の ` #<番号>` のものがあれば、新しい issue を選ばずに、その PR を手順 6 から再開する（`gh pr list --state open --base develop --json number,title`）
   2. 済んだ issue の番号を集める。済んだ issue とは、develop に merge 済みの PR の題の末尾が ` #<番号>` の issue（`gh pr list --state merged --base develop --limit 1000 --json title`）と、`## 決めたこと` で始まるコメントがある issue である（`gh issue list --state open --limit 1000 --json number,milestone,labels,body,comments`。手順 3 の 3 もこの一覧を使う）。題の番号は、末尾の ` #` の後の数字全体で照らす（`#5` を `#55` に当てない）
   3. マイルストーンが「段階<数>」の開いている issue と #25 から、済んだものを除き、段階の数がいちばん小さいもの、その中で番号がいちばん小さいものを選ぶ。本文の「先に要る issue」に済んでいない issue がある issue は飛ばし、飛ばした理由を記録に書く
      - #25（画面の画像と動画を撮る仕組み）は、マイルストーンが「開発の仕組み」でも段階2 の issue として扱い、段階2 の中では番号に依らず最初に選ぶ
   4. 選べる issue が無く、済んでいない段階の issue が残っているときは、それぞれを止めている issue の一覧を書いて止まる（手順 8）
4. プレイブックを振り分け、Read して従う。枝は develop から切った `feature/<issue番号>` にする。ラベルが無い issue は、本文から振る舞いを足すか、試して決めるか、不具合を直すかを読んで決める。
   - `feature`：**Feature**（`skills/base-mode/playbooks/feature.md`）。実装は新しい `base:base-agent` に任せる
   - `spike`：**Prototype**（`skills/base-mode/playbooks/prototype.md`）。試作は scratchpad に置き、決めたことと確かめた出力を、`## 決めたこと` で始まるコメントにして issue に書く。決めたことを AGENTS.md や設定に入れる変更があれば、先に PR にし、コメントは手順 7 で develop へ merge した後に書く。変更が無ければ、コメントを書いて手順 3 に戻る
   - `bug`：**Bug fix**（`skills/base-mode/playbooks/bug-fix.md`）
5. コミットは [commit スキル](../commit/SKILL.md) で作る。`task check` を通し、**principle-prove-it-works**（`skills/principle-prove-it-works/SKILL.md`）に従って実物で確かめる。**Opening a PR**（`skills/base-mode/playbooks/opening-a-pr.md`）に従い、題と本文は [pr スキル](../pr/SKILL.md) の形で develop へ出す。`cursor-team-kit` が入っていないので `/deslop` は飛ばし、飛ばしたことを PR の `## 確かめたこと` に書く。画面に出るものを変えた PR では、「実装後」の画像と動画を `## 確かめたこと` に置く（「画面の画像と動画」）。
6. セルフレビューをする。次をこの順に行う。
   1. **no-comments** スキル（`skills/no-comments/SKILL.md`）を Read して従う
   2. **interrogate** スキル（`skills/interrogate/SKILL.md`）を Read して従い、PR の差分を範囲にする
   3. 自分で差分を読み直す
   4. 指摘と扱い（直す・退ける・人に聞く）を、1 つのレビューとして PR に載せる。画面で見て分かる指摘のうち、直すものと人に聞くものには、「修正前」の画像と動画を付ける（「画面の画像と動画」）。event は `COMMENT` にし、`gh api --method POST repos/<owner>/<repo>/pulls/<番号>/reviews --input <file>` で送る。指摘が無いときも、見た範囲と回した確かめを書いて「指摘なし」と載せる
   5. 直すものは、新しい `base:base-agent` に任せる。画面で見て分かる直しでは、修正前の画像と動画のパス・場面・操作と、このファイルの「画面の画像と動画」の節のパスをブリーフに渡し、その base-agent が節を Read して、同じ場面と操作で「修正後」の画像と動画を撮り、scratchpad に置く。証跡の枝への push は、このフローを進めるチャットが行う。直したら、直したコミットと、撮った修正後の画像と動画を、PR へのコメントで返す。直しで新しい振る舞いが加わったら、1 から 4 をもう 1 回だけ行う
7. merge する。`gh pr checks <番号> --watch` で CI を待つ。CI が通り、develop との衝突が無く、人に聞く指摘が残っていなければ、`gh pr merge <番号> --merge` で develop へ merge する。spike なら、ここで `## 決めたこと` のコメントを書く。手順 3 に戻る。
8. 止まって人に聞くのは次のときだけにする。それ以外は聞かずに進める。
   - 共有の枝への force-push、配備、データの削除、main への merge、外の人への連絡
   - 外の部品を足すとき（AGENTS.md の決まり）
   - 手順 6 の 2 回目の見直しの後も直らない指摘、または人に聞くと分けた指摘があるとき。その PR は merge しない
   - 試しても決まらない製品の判断が要るとき。Prototype の手順 2 で方向を選んでもらうときも含む
   - 手順 3 の 4 に当たったとき
9. 止まったときと終えたときは、show-me-your-work の「注意」の節で返信を終える。

## 画面の画像と動画

画面が無いうちは撮らない。撮るのは、`erv build` で書き出した HTML の見た目や動きが変わる PR と、撮る仕組みを作る #25 の PR だけにする。

- 撮り方は #25 で作った `web/evidence/` に従う。`erv build` で書き出したフォルダを、`nix develop` の中で `task web:evidence SITE=<書き出したフォルダ> OUT=<scratchpad のフォルダ> STAGE=<時点> ROUND=<見直しの回> SCENES=<場面,…>` で撮る。`SCENES` を省くと、主な画面（`er`・`relations`・`history`・`sql-flow`）の画像と、版を前後に移る動画（`version-step`）を撮る。ブラウザと ffmpeg は `nix develop` が Nix から用意する
- 書き出すフォルダは、例の `erv.yaml` に `database.url` を足した写しを同じフォルダに置き（`output.dir` は設定ファイルからの相対パスにしか書けない）、`erv build --config <写し>` で作る。写しはコミットしない
- 場面は `web/evidence/scenes.mjs` に、開くページ・撮る前の操作・枠を描く所・札の隅として書く。動画の場面には札だけを焼き、枠は描かない。表に無い場面や操作を撮るときは、そこに足して PR に含める
- ラベルは時点ごとに 3 つ。PR の説明に置く今の作りの姿は「実装後」、見直しの指摘に付けるものは「修正前」、直した後の返信に付けるものは「修正後」にする。PR の説明の「実装後」は、直した後も、PR を出した時点の姿として残す
- 画像と動画の中に、ラベルの札を写す。札は画面の右上（ページのヘッダの下）に置き、見せたい所と重なるなら、場面の `corner` で空いている隅に移す。地の色は実装後が青、修正前が赤、修正後が緑で、白い太字でラベルを書く。動画では、最初のページで撮った札を ffmpeg で全部のコマに焼き、初めから終わりまで写す
- 貼る所では、画像と動画の真上に `**修正前**` のようにラベルを太字で 1 行書く。前と後を並べるときは、修正前を先に置く
- 見てほしい所には、赤い枠と連番（①②…）を描き、文では「画像の②」のように連番で場所を指す。枠は場面の `marks` に書いた順に①②と振られる
- 修正後は、修正前と同じ場面を同じ連番・同じ操作で撮り、パスの見直しの回と通し番号も修正前と同じにする。`STAGE` だけを `before` から `after` に変え、`ROUND` と `SCENES` は修正前と同じにして撮る
- 画像と動画は、develop と履歴をつながない枝 `evidence/<issue番号>` に置いて push し、そのコミットの SHA を使った `https://github.com/<owner>/<repo>/blob/<SHA>/<パス>?raw=true` で貼る。パスは `<見直しの回>/<時点>-<通し番号>-<場面>.<拡張子>` にする（例：`0/impl-1-er.png`、`1/before-2-version-step.gif`）。時点は実装後が `impl`、修正前が `before`、修正後が `after` で、修正前と修正後は同じ回のフォルダに並ぶ。拡張子は png・gif・mp4。通し番号は、その時点・その回で撮った順の番号（`SCENES` に並べた順）で、画像の中の①②とは別に振る。場面は英小文字・数字・`-` だけで書く（例：`er-diff-only`）。実装後の見直しの回は 0 にする。`task web:evidence` は `OUT` の下にこのパスで書き出すので、`OUT` の中身をそのまま証跡の枝に置く
- 枝 `evidence/<issue番号>` は issue ごとに 1 本にする。既にあれば、その上にコミットを積んで push する。枝の作り直し、force-push、削除はしない
- 証跡の枝のコミットも、[commit スキル](../commit/SKILL.md) のとおり hook を飛ばさずに作る（`--no-verify` や `core.hooksPath` の付け替えをしない）
- 動画は `?raw=true` で開くとダウンロードになり、PR の上で再生されない。動画の場面は、同じ通し番号と場面で mp4（H.264）と GIF（毎秒 10 コマ）の 2 つに書き出される。GIF を画像として貼り、mp4 はその下にリンクで置く
- 貼った後、貼った URL を `curl -sIL` で取り、200 と `image/png`・`image/gif` などの画像の型が返ることを確かめる。結果は貼った所の `## 確かめたこと` かコメントに書く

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
