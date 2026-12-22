#!/usr/bin/env bash
# 把目录下的 appdpi NDJSON 逐文件 gzip 后 POST 到 applog。
# 用法: scripts/replay.sh <ingest-url> <token> [fixture-dir]
set -euo pipefail
url=${1:?用法: replay.sh <ingest-url> <token> [dir]}
token=${2:?缺少 token}
dir=${3:-tests/fixtures}
files=$(find "$dir" -name '*.jsonl' -type f | sort)
# meta 先发，模拟 appdpi 启动时先声明能力。
for f in $files; do
  case "$(basename "$f")" in meta-*) echo -n "$f -> "; gzip -c "$f" | curl -sS --fail-with-body -X POST "$url" \
      -H 'Content-Type: application/x-ndjson' -H 'Content-Encoding: gzip' \
      -H "Authorization: Bearer $token" --data-binary @-; echo ;; esac
done
for f in $files; do
  case "$(basename "$f")" in meta-*) continue ;; esac
  echo -n "$f -> "
  gzip -c "$f" | curl -sS --fail-with-body -X POST "$url" \
    -H 'Content-Type: application/x-ndjson' -H 'Content-Encoding: gzip' \
    -H "Authorization: Bearer $token" --data-binary @-
  echo
done
