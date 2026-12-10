# erv を入れたイメージ。task dist の後に、リポジトリのルートを文脈にして docker buildx build（BuildKit）で作る。TARGETARCH は BuildKit だけが入れる
# 土台は公式の docker の cli のイメージ。使い捨ての DB を立てる docker の CLI と、宣言型の形で読む git が入っている
# RUN を書かない。書くと、arm64 を作るのに QEMU が要る
FROM docker:29.10.1-cli-alpine3.25@sha256:960ff7847fdf81be967b26b92fb38d89a2c887452d9c4e235e82b39737183967

ARG VERSION
ARG TARGETARCH

# 手元の tar.gz は ADD で展開される。Release に置くアーカイブと同じバイナリが入る
ADD dist/erv_${VERSION}_linux_${TARGETARCH}.tar.gz /usr/local/bin/

# 既定の root で宣言型を動かすと、利用者の持つリポジトリを git が dubious ownership で断るので、safe.directory を緩める。安全への影響は #51
COPY image/gitconfig /etc/gitconfig

LABEL org.opencontainers.image.source="https://github.com/yukihito-jokyu/erv-tool" \
      org.opencontainers.image.version="${VERSION}"

WORKDIR /work
ENTRYPOINT ["erv"]
