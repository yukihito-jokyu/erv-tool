#!/usr/bin/env bash
# Release から erv のアーカイブと SHA256SUMS を落とし、チェックサムが合ったときだけ展開して、erv のパスを出力に書く
set -euo pipefail

: "${GITHUB_OUTPUT:?}" "${RELEASE_URL:?}" "${RUNNER_ARCH:?}" "${RUNNER_OS:?}" "${RUNNER_TEMP:?}" "${VERSION:?}"

fail() {
  echo "::error::$1"
  exit 1
}

# VERSION は URL とパスに入るので、task dist と同じ Go のモジュールの版の形だけを通す
id='(0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)'
semver="^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-$id(\.$id)*)?$"
[[ "$VERSION" =~ $semver ]] || fail "version must be a release tag such as v1.2.3 or v1.2.3-rc.1: $VERSION"

case "$RUNNER_OS" in
  Linux) os=linux ;;
  macOS) os=darwin ;;
  *) fail "erv-build runs on Linux and macOS runners only: $RUNNER_OS" ;;
esac
case "$RUNNER_ARCH" in
  X64) arch=amd64 ;;
  ARM64) arch=arm64 ;;
  *) fail "no erv archive for the runner architecture: $RUNNER_ARCH" ;;
esac

archive="erv_${VERSION}_${os}_${arch}.tar.gz"
dir="$RUNNER_TEMP/erv-build/$VERSION"
rm -rf "$dir"
mkdir -p "$dir"
curl -fsSL --retry 3 -o "$dir/$archive" "$RELEASE_URL/$VERSION/$archive"
curl -fsSL --retry 3 -o "$dir/SHA256SUMS" "$RELEASE_URL/$VERSION/SHA256SUMS"

# 落とすアーカイブは 1 つだけで、SHA256SUMS のほかの行のファイルは手元に無いので、sha256sum -c でなくその行だけと比べる。macOS には sha256sum が無いことがあるので shasum に替える
want=$(awk -v name="$archive" '$2 == name { print $1 }' "$dir/SHA256SUMS")
[[ -n "$want" ]] || fail "SHA256SUMS has no line for $archive"
if command -v sha256sum >/dev/null; then
  got=$(sha256sum "$dir/$archive" | awk '{ print $1 }')
else
  got=$(shasum -a 256 "$dir/$archive" | awk '{ print $1 }')
fi
[[ "$got" == "$want" ]] || fail "checksum mismatch for $archive: want $want, got $got"

tar -xzf "$dir/$archive" -C "$dir" erv
echo "erv-path=$dir/erv" >>"$GITHUB_OUTPUT"
