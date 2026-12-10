# erv を入れたイメージ。task dist で作ったアーカイブのフォルダ（dist/）を文脈にして作る
#   task dist VERSION=v1.2.3
#   docker buildx build --platform linux/amd64,linux/arm64 --build-arg VERSION=v1.2.3 --file Dockerfile dist
# 土台は公式の docker の cli のイメージ。使い捨ての DB を立てる docker の CLI と、宣言型の形で読む git が入っている
# RUN を書かない。書くと、arm64 を作るのに QEMU が要る
FROM docker:29.10.1-cli-alpine3.25@sha256:960ff7847fdf81be967b26b92fb38d89a2c887452d9c4e235e82b39737183967

ARG VERSION
ARG TARGETARCH

# 手元の tar.gz は ADD で展開される。Release に置くアーカイブと同じバイナリが入る
ADD erv_${VERSION}_linux_${TARGETARCH}.tar.gz /usr/local/bin/

LABEL org.opencontainers.image.source="https://github.com/yukihito-jokyu/erv-tool" \
      org.opencontainers.image.version="${VERSION}"

WORKDIR /work
ENTRYPOINT ["erv"]
