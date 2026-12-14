# erv-tool

## 入れ方

Go 1.27 以上で、次のコマンドを流す。`erv` は `$(go env GOPATH)/bin`（`GOBIN` を決めていればそこ）に入る。

```sh
go install github.com/yukihito-jokyu/erv-tool/cmd/erv@latest
```

`@latest` は、版のタグか main の先を使う。どちらも無いうちは、`no matching versions for query "latest"` で止まる。`@<commit>` や `@develop` を指しても、同じ誤りで止まる。
