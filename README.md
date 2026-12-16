# erv

erv は、マイグレーションの SQL を版の順に流し、版ごとの ER 図・差分・関連・変更履歴・SQL の動きを、静的な HTML に書き出す命令です。

初めて使うときは「入れ方」と「例を書き出す」を順に読みます。ほかの節は、要るときに引きます。

## 入れ方

`go install` で入れます。

要るもの

- Go 1.27.0 以上（`go.mod` の `go` の行）
- git
- Docker（`erv.yaml` に `database.url` を書かないとき。使い捨ての DB を立てる）

手順

1. 入れる

   ```sh
   go install github.com/yukihito-jokyu/erv-tool/cmd/erv@latest
   ```

   `erv` は `go env GOBIN` のフォルダに入ります。`go env GOBIN` が空なら、`go env GOPATH` の先頭のパスの `bin` です（既定は `~/go/bin`）。このフォルダを `PATH` に入れておきます。

2. 版を出して、動くことを確かめる

   ```sh
   erv --version
   ```

   版のタグがまだ無いので、`erv v0.0.0-20261216111132-21d135661e1c` のように、`v0.0.0` の後ろに main の先のコミットの時刻とハッシュが出ます。版のタグを付けた後は、`@latest` で入れるとその版（`erv v1.2.3` など）が出ます。

Go を入れずに Docker のイメージで動かすときは、下の「Docker のイメージで動かす」を読みます。

## 例を書き出す

`examples/postgres` と `examples/mysql` に、マイグレーション 11 版と `erv.yaml` の例があります。どちらも `database.url` を書いていないので、Docker で使い捨ての DB を立てます。

1. リポジトリを取ってきて、例のフォルダに入る

   ```sh
   git clone https://github.com/yukihito-jokyu/erv-tool.git
   cd erv-tool/examples/postgres
   ```

2. 書き出す

   ```sh
   erv build
   ```

   版ごとに、流した結果と変わったものを出し、最後に `erv build: wrote erv-site` と出ます。

   ```text
   erv build: read 11 versions from db/migration
   erv build: applied 1.0.15 (V1_0_15__create_base_tables.sql) in 25.246ms: tables 9, columns 43, constraints 12, indexes 0, triggers 3, functions 1, extensions 0
   ...
   erv build: wrote erv-site
   ```

3. `erv-site/index.html` をブラウザで開く

MySQL の例は、postgres の例を流した `examples/postgres` から移って書き出します。clone はやり直しません。

```sh
cd ../mysql
erv build
```

## 設定ファイル（erv.yaml）

`erv build` は、今いるフォルダの `erv.yaml` を読みます。別のファイルを読むときは `erv build --config <パス>` にします。フォルダの項目は、設定ファイルのあるフォルダからの相対パスで書きます。

```yaml
migrations:
  dir: db/migration
  format: flyway
database:
  dialect: postgres
output:
  dir: erv-site
```

| 項目 | 要るか | 意味 |
| --- | --- | --- |
| `migrations.dir` | 要る | マイグレーションのフォルダ |
| `migrations.format` | 要る | `flyway`・`golang-migrate`・`goose`・`liquibase`・`prisma`・`declarative` のどれか |
| `migrations.paths` | `declarative` のときだけ要る | 宣言型のスキーマ（完成形の SQL）のファイルかフォルダの列。`migrations.dir` からの相対パスで書く（版の取り方は表の下） |
| `database.dialect` | 要る | `postgres` か `mysql` |
| `database.url` | 省ける | 使い捨ての DB を作るサーバーの接続先。省くと Docker で DB を立てる（下の「使い捨ての DB」） |
| `database.version` | 省ける | Docker で立てる DB の版。公式イメージ（`postgres`・`mysql`）の tag で書く。省くと PostgreSQL は `18.7-alpine3.24`、MySQL は `9.7.4.1-oraclelinux9`。`database.url` と一緒には書けない |
| `output.dir` | 要る | 書き出す先のフォルダ |
| `groups` | 省ける | ER 図「全体」で 1 つの帯にまとめるテーブル。`name`（帯の見出し）と `tables`（テーブルの名前の列）を並べる。名前の `*` は 0 文字以上の何にでも合う |
| `tenantColumns` | 省ける | ER 図で出す・隠すを切り替える「テナントの列」の名前の列。`*` が使える |
| `sqlFlows` | 省ける | 段階ごとの行を見たい SQL（下の「SQL の動き」） |

`declarative` では、erv は `HEAD` から第 1 親をたどった git の履歴（`git rev-list --first-parent HEAD`）のうち、`migrations.paths` を変えたコミットを古い順に版にし、そのコミットのパスの下の `.sql` のファイルを読みます。枝を merge のコミットで取り込んだときは、merge のコミットが 1 つの版になり、枝の中のコミットは版になりません。取り込む前の、枝の上の途中の状態を版にしないためです。早送りで取り込んだ枝のコミットは、それぞれ版になります。

版の数字（`database.version`・`sqlFlows[].version`）は、`"18.7-alpine3.24"` のように引用符で囲みます。囲まないと、YAML が数として読み、誤りになることがあります。

設定に誤りがあると、`erv build` は誤りを全部、行と列を付けて出し、終了コード 1 で止まります。

```text
erv.yaml:5:12: database.dialect: must be postgres or mysql
erv.yaml:6:12: database.version: must be a string; quote it like "18.7"
```

ただし、`sqlFlows[].version` が `migrations.dir` にある版かは、マイグレーションを読んでから確かめます。そのため、この誤りは、ほかの設定の誤りが無くなってから出ます。

```text
erv.yaml:11:14: sqlFlows[0].version: must be the version of a migration in migrations.dir
```

## 使い捨ての DB

erv は、版ごとにマイグレーションを流して、そのスキーマを読みます。流す先は使い捨ての DB で、`database.url` を書くかどうかで作り方が変わります。

| `database.url` | 使い捨ての DB | 要るもの |
| --- | --- | --- |
| 書かない | Docker で DB のコンテナを立て、終わったら消す | Docker |
| 書く | そのサーバーに `erv_` で始まる作業用の DB を作り、終わったら消す | DB を作る権限 |

`database.url` の形は次のとおりです。DB 名は、問い合わせ（`?dbname=`）でなくパスに書きます。

- PostgreSQL：`postgres://<ユーザー>:<パスワード>@<ホスト>:<ポート>/<DB 名>?sslmode=disable`（`postgresql://` も使える）
- MySQL：`mysql://<ユーザー>:<パスワード>@<ホスト>:<ポート>/`

erv が強制終了で止まると、使い捨ての DB が残ることがあります。残ったものは次のように探します。

- Docker：`docker ps -a --filter label=erv`
- `database.url` のサーバー（PostgreSQL）：`SELECT datname FROM pg_database WHERE datname ~ '^erv_[a-z2-7]{26}$';`

消す前に、そのサーバーや Docker を使う erv が動いていないことを確かめます。

## Docker のイメージで動かす

erv のイメージには、erv と、使い捨ての DB を立てる docker の CLI、宣言型（`declarative`）で履歴を読む git が入っています。

### イメージを用意する

`v` で始まる版のタグ（`v1.2.3` など）を GitHub に push し、リリースの処理が通ると、`ghcr.io/yukihito-jokyu/erv:<版>`（`<版>` は push したタグ）にイメージが置かれます。まだ版を出していないので、今はこのイメージがありません。それまでは、手元でイメージを作ります。次の命令は、リポジトリを取得し、そのルートで作ります。取得済みなら、そのルートで流し、`git clone` と `cd erv-tool` を飛ばします。

要るものは、Nix（リポジトリの開発の環境で `task dist` を流す）と、Docker の BuildKit（`docker buildx`）です。

```sh
git clone https://github.com/yukihito-jokyu/erv-tool.git
cd erv-tool
nix develop -c task dist VERSION=v0.0.0-local
docker buildx build --load --build-arg VERSION=v0.0.0-local -t erv-local .
docker run --rm erv-local --version
```

`erv v0.0.0-local` と出れば、イメージができています。`--load` は、できたイメージを手元の Docker に置き、`docker run` で使えるようにします。BuildKit のコンテナで作る builder（`docker-container` のドライバー）では、これが無いとイメージが置かれません。Dockerfile は BuildKit が入れる `TARGETARCH` を使うので、buildx が要ります。

下の例は `erv-local` で書きます。版が出た後は、`ghcr.io/yukihito-jokyu/erv:<版>` に置き換えます。

### 書き出したファイルを自分の持ち物にする

イメージの既定の利用者は root です。Linux で root のまま動かすと、書き出し先のフォルダが root の持ち物（`drwxr-x---`）になり、自分では中を読めません。下の例のように `--user "$(id -u):$(id -g)"` を付けて、自分の uid と gid で動かします。

一度 root で作った書き出し先は、`--user` を付けて流し直しても root の持ち物のままで、erv は `permission denied` で止まります。自分では消せないので、Linux では `sudo rm -rf erv-site` のように消してから流し直します。

### 使い捨ての DB を Docker で立てる

`database.url` を書かないときは、コンテナの中の erv が Docker のソケットを使い、DB のコンテナを立てます。この形は、Docker のデーモンの側に `/var/run/docker.sock` があり、`--network host` が使える環境で動きます。`docker run` には次の 3 つを付けます。

- `-v /var/run/docker.sock:/var/run/docker.sock`：Docker のソケットを渡す
- `--network host`：erv は DB のコンテナのポートを Docker のホストの `127.0.0.1` に出してつなぐ。erv のコンテナを Docker のホストのネットワークに入れないと、そこへ届かない
- `--group-add`：`--user` で動かす erv が、ソケットに書けるようにする。ソケットの gid を渡す

ソケットの gid は、コンテナから見た値を使います。macOS（colima など）では、macOS で `stat` した値と違います。`examples/postgres` で書き出す例です。

```sh
cd examples/postgres
gid=$(docker run --rm -v /var/run/docker.sock:/s --entrypoint stat erv-local -c %g /s)
docker run --rm --network host --user "$(id -u):$(id -g)" --group-add "$gid" \
  -v /var/run/docker.sock:/var/run/docker.sock -v "$PWD:/work" erv-local build
```

最後に `erv build: wrote erv-site` と出て、`erv-site/index.html` が自分の持ち物で書かれます。この形は、colima（macOS）と Linux の Docker で動かしました。Docker Desktop では試していません。

ソケットを渡すと、デーモンが動くマシンや VM の root に当たる権限を、コンテナに渡すことになります。そのため、この形では `--user` は安全の境目になりません。信頼できないリポジトリを、この形で読まないでください。

erv を強制終了で止めると、DB のコンテナが残ることがあります。`docker run` のたびに erv は別のコンテナで動くので、残ったコンテナは次の erv では消えません。「使い捨ての DB」の `docker ps -a --filter label=erv` で探して消します。

### 既にある DB を渡す

`database.url` に、erv のコンテナから届く DB を書きます。ソケットも `--network host` も要りません。次は、同じ Docker のネットワークに PostgreSQL のコンテナを置く例です。`examples/postgres` で流すので、リポジトリのルートにいるときは、先に `cd examples/postgres` します。

1. ネットワークと DB のコンテナを作り、DB が接続を受け付けるまで待つ

   ```sh
   docker network create erv-net
   docker run -d --name erv-db --network erv-net -e POSTGRES_PASSWORD=pw postgres:18.7-alpine3.24
   until docker exec erv-db pg_isready -h localhost -U postgres; do sleep 1; done
   ```

   待たずに次へ進むと、erv が接続の誤りで止まることがあります。

2. `erv.yaml` の `database` に `url` を足す。自分の設定に `database.version` があれば消す（`url` と一緒には書けない）

   ```yaml
   database:
     dialect: postgres
     url: postgres://postgres:pw@erv-db:5432/postgres?sslmode=disable
   ```

3. 同じネットワークで書き出す

   ```sh
   docker run --rm --network erv-net --user "$(id -u):$(id -g)" -v "$PWD:/work" erv-local build
   ```

4. 終わったら、DB のコンテナとネットワークを消し、`erv.yaml` を元に戻す

   ```sh
   docker rm -f -v erv-db
   docker network rm erv-net
   git restore erv.yaml
   ```

## 関連の記録ファイル（erv-relations.yaml）

erv は、外部キーと、列の名前からの推定で、テーブルの関連を描きます。コードを調べて確かめた関連は、記録ファイルに書きます。記録ファイルは、設定ファイルと同じフォルダの `erv-relations.yaml` です。無ければ、記録は無いものとして書き出します。

```yaml
relations:
  - table: orders
    column: billing_ref
    referencedTable: invoices
    referencedColumn: invoice_no
    state: confirmed
    reason: 列名からは推定できず、コードで発見
```

| 項目 | 要るか | 意味 |
| --- | --- | --- |
| `schema` | 省ける | 指している列のテーブルのスキーマ |
| `table` | 要る | 指している列のテーブル |
| `column` | 要る | 指している列 |
| `referencedSchema` | 省ける | 指されている先のテーブルのスキーマ |
| `referencedTable` | 要る | 指されている先のテーブル |
| `referencedColumn` | 要る | 指されている先の列 |
| `state` | 要る | `confirmed`（確認済み）か `excluded`（除外） |
| `reason` | 要る | 根拠。そう言えるコードの場所と、そこから分かること |

- 名前は、大文字と小文字を区別して、最後の版のスキーマと照らす
- スキーマを省いた名前が 2 つ以上のスキーマにあるときは、`schema`・`referencedSchema` を書く
- 次の記録があると、`erv build` は誤りを出して止まる
  - 最後の版に無いテーブルか列を書いた
  - 同じ列から同じ先への記録が 2 つある
  - 外部キーのある関連を `excluded` にした

`erv build` は、版ごとに関連の数を `relations: all 9, confirmed 4, inferred 5, excluded 0` の形で出します。すべて・確認済み・推定・除外の数です。

## AI で関連を確かめる

推定した関連は、AI にコードを調べてもらって、記録ファイルに書きます。

1. `erv-site/index.html` か `erv-site/er-<版>.html`（ER 図の画面）を開き、関連の線をクリックする。推定の線は、上の「推定の関連」にチェックがあるときに描く
2. 右に出る関連の詳細で、「確認済みにする」か「除外する」を押す。AI への依頼文と、記録ファイルに貼る下書きがコピーされる
3. コードのあるところで動く AI に、コピーした依頼文を貼る
4. AI の答えを見る。依頼文は、確かめられたら `erv-relations.yaml` に下書きを書いて `reason` に根拠を書き、確かめられなければ記録を書かずに分かったことを返すよう頼んでいる。下書きの書き方は、記録の有る無しで変わる。記録の無い関連では、`relations:` の下に下書きを足すよう頼む。記録済みの関連を逆の状態にするとき（確認済みを除外にするなど）は、同じ関連の記録が 2 つになると `erv build` が止まるので、今の記録を下書きに置き換えるよう頼む
5. もう一度 `erv build` を流す

下書きは次の形で、`reason` は空です。空のまま貼ると、`erv build` は `relations[0].reason: is required` のように誤りを出して止まります。

```yaml
  - schema: "public"
    table: "audit_logs"
    column: "tenant_id"
    referencedSchema: "public"
    referencedTable: "tenants"
    referencedColumn: "id"
    state: "confirmed"
    reason: ""
```

ブラウザがクリップボードへの書き込みを許さないときは、依頼文を選んだ欄が出ます。その欄の文をコピーします。

関連によっては、ボタンが出ず、わけが出ます。外部キーのある関連は除外にできず、2 列以上の関連は記録ファイルに書けません。記録済みの関連では、今と同じ状態にするボタンは出ません。

## SQL の動き

`sqlFlows` に SQL を書くと、SQL を段階（読む・結合・条件・まとめる・並べて絞るなど）に分けて流し、段階ごとの行と、外れた行とわけを `erv-site/sql-flow.html` に書き出します。PostgreSQL と MySQL の SELECT・UPDATE・DELETE を段階に分けます。

PostgreSQL では、文の先頭が WITH の SELECT（`WITH RECURSIVE` は除く）と、括弧の外で UNION・INTERSECT・EXCEPT（ALL も）でつないだ SELECT も、部分ごとに段階に分けます。副問い合わせの中だけにある WITH や UNION などは、部分に分けません。部分は、WITH で定めた CTE と、UNION などでつないだ SELECT（腕）です。画面の段階の一覧では、CTE、腕、本体の順に、それぞれ SQL に書いた順で並べ、「WITH <CTE の名前>」「1 つ目の SELECT」「本体」の見出しを挟みます。部分の中の部分（CTE の中の腕など）は親の段階より先に並べ、見出しを「WITH <CTE の名前> › 1 つ目の SELECT」のようにつなぎます。部分の最後の段階を選ぶと、その行を「<部分の見出し> の結果」という見出しのカードに出します。この行は部分の結果で、SQL の結果ではありません。UNION などの本体には、腕の結果を合わせる段階（「UNION ALL で合わせる」など）が入ります。

```yaml
sqlFlows:
  - name: 未請求の注文を取引先ごとに集計する
    version: "1.0.25"
    sql: |
      SELECT c.name, SUM(o.amount) AS total
      FROM orders o
      JOIN customers c ON c.id = o.customer_id
      WHERE c.tenant_id = $1
        AND o.invoiced_at IS NULL
      GROUP BY c.name
      ORDER BY total DESC LIMIT 10;
    params: [7]
    rows:
      orders:
        - {id: 101, customer_id: 11, status: placed, amount: 12000, ordered_at: "2026-11-01"}
      customers:
        - {id: 11, tenant_id: 7, code: C11, name: 青葉商事}
```

MySQL では、パラメータを `$1` でなく `?` で書きます（`examples/mysql/erv.yaml`）。画面では、パラメータを「1 番目の ?」のように出てくる順で呼びます。

| 項目 | 要るか | 意味 |
| --- | --- | --- |
| `name` | 要る | SQL の動きの名前。`sqlFlows` の中で重ならないようにする |
| `version` | 要る | テーブルの形を取る版。`"1.0.25"` か `"1_0_25"` の形で、`migrations.dir` にある版を書く |
| `sql` | 要る | 見たい SQL |
| `params` | パラメータがあれば要る | `$1`、`$2`……（MySQL では `?` が出てくる順）に渡す値を順に並べる。`null` は SQL の NULL |
| `rows` | 省ける | SQL を流す前に入れる仮の行。`テーブル: [{列: 値, ...}]` の形で、書いた順に入れる。テーブルは `スキーマ.名前` とも書ける |

- erv は、`version` までマイグレーションを流した DB に `rows` を入れてから、SQL を流す
- PostgreSQL で、文の先頭が WITH のものや、括弧の外で UNION などでつないだ SQL でも、主に次の形は段階に分けず、SQL の結果を 1 段階で出す。ほかにも 1 段階に落ちる形があり、段階に分けなかったわけは画面に出る
  - `WITH RECURSIVE` と書いたもの（CTE が自分を読むかによらない）や、データを変える CTE（WITH の中の INSERT・UPDATE・DELETE など）を含むもの
  - FROM の無い腕（`SELECT 1 UNION SELECT ...`）や、腕を囲む括弧に LIMIT・OFFSET・FETCH が付く腕（`(SELECT ... LIMIT 1) UNION ...`）を含むもの。腕の中の副問い合わせに付く LIMIT などは、これに当たらない
  - UNION などでつないだ全体の末尾に FETCH が付くもの。末尾の LIMIT・OFFSET は、これに当たらない
  - 腕を単独で流した列の型が、合わせた結果の列の型と違うもの（`float4` の腕と `float8` の腕など）。ただし、型の組が値の文字の変わらないもの（int2→int4、int2→int8、int4→int8、text→varchar、varchar→text）のときと、腕のその列に NULL のほかの値が無いときは、型の違いだけでは 1 段階にしない
  - 副問い合わせや派生表の中で CTE を読むもの
- 文が 2 つ以上の SQL は書けない。DB が断り、`erv build` は誤りで止まる
- 対象の表で、SQL が直に変えた行のほかの行も変わるときは、1 段階で出す。たとえば、自己参照の外部キーの CASCADE で同じ表の子の行も消える DELETE。ほかの表の行が CASCADE で消える DELETE は段階に分け、ほかの表で消えた行は段階に出さない
- PostgreSQL で UPDATE を段階に分けるのは 18 から。17 以前の UPDATE は 1 段階で出し、段階に分けなかったわけを画面に出す。DELETE は 17 でも段階に分ける
- PostgreSQL で DB がパラメータの型を決められないときは、`$1::int` のように型を書く
- MySQL では、次の SQL も 1 段階で出す
  - 文の先頭が WITH のものと、括弧の外で UNION・INTERSECT・EXCEPT でつないだもの
  - MySQL だけの書き方を含むもの。索引のヒント（`USE`・`FORCE`・`IGNORE INDEX`）、`STRAIGHT_JOIN`、`PARTITION`、`SQL_NO_CACHE` などの SELECT の修飾、実行コメント（`/*! */`）、SELECT・UPDATE・DELETE の直後の最適化のヒント（`/*+ */`）
  - `FULL JOIN`。MySQL に FULL JOIN は無く、`FULL` は前の表の別名になる
  - 大文字小文字だけが違う別名を使うもの
  - ORDER BY・LIMIT の付いた UPDATE・DELETE、2 つ以上の表を変える UPDATE・DELETE、主キーの無い表の UPDATE
- MySQL の接続の sql_mode に ANSI_QUOTES（ANSI でも同じ）があれば `"` を、NO_BACKSLASH_ESCAPES があれば `\` を含む SQL を、1 段階で出す。erv は既定の sql_mode の読み方で SQL を区切るため
- MySQL で、変更を取り消せない表（MyISAM など）を変える SQL は、誤りで止まる
