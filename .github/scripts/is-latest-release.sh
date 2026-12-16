#!/usr/bin/env bash
# タグ $1 が、標準入力のタグの一覧（1 行に 1 つ）と $1 の中で、いちばん新しい正式版なら true を、そうでなければ false を出す
# 正式版は、プレリリースの無い vX.Y.Z。sort -V はプレリリースを正しく並べないので、正式版だけを比べる
set -euo pipefail

ref=$1
stable='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'

if [[ ! $ref =~ $stable ]]; then
  echo false
  exit 0
fi

versions=("$ref")
while IFS= read -r tag; do
  if [[ $tag =~ $stable ]]; then
    versions+=("$tag")
  fi
done

newest=$(printf '%s\n' "${versions[@]}" | sort -V | tail -n 1)
if [[ $newest == "$ref" ]]; then
  echo true
else
  echo false
fi
