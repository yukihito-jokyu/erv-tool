---
name: principle-encode-lessons-in-structure
description: 同じ注意を2回書いたと気づいたとき、同じ直しが繰り返されるときに使う。文章を足さず、決まりを lint・メタデータの印・実行時の検査・スクリプトにする。
disable-model-invocation: true
---

# 教訓を仕組みにする

同じ注意を2回書いたら、それは文章では効いていないしるし。注意をもう1回足さず、守らないと落ちる仕組みにする。

- lint の規則（`.golangci.yml` の depguard や gomodguard）
- 実行時の検査（domain の `New` の検証、境界での読み解き）
- スクリプトと検査（`task check` に入る検査、lefthook のコミット前の検査、CI）
- メタデータの印（frontmatter、設定のフラグ）

例：「domain から adapter を import しない」を AGENTS.md に何度書いても守られないなら、depguard の規則にする。このプロジェクトの依存の向きは、実際にそうやって守っている。

判断が要って仕組みにできない教訓は、注意を目立つ場所に置き、失敗した例を添える。

**系：** 直しが仕組みでできるなら、仕組みの直しだけを使う。注意の文章は症状にすぎない。
