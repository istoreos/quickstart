#!/usr/bin/env bash
set -euo pipefail
repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
if [[ ${1:-} != --cached ]]; then
  exec /var/cache/build-cache/run.sh --project "$repo" -- bash "$0" --cached
fi
cd "$repo"
: "${GO:=go}"
: "${NODE:=node}"
out=${STORAGE_EVIDENCE_DIR:-$repo/docs/archive/evidence/storage-production/M00/$(date -u +%Y%m%dT%H%M%SZ)}
mkdir -p "$out"
"$GO" version > "$out/toolchain.txt"
"$NODE" --version >> "$out/toolchain.txt"
git rev-parse HEAD > "$out/source-commit.txt"
git status --short > "$out/source-status.txt"
printf 'Storage baseline evidence: %s\n' "$out"
(
  cd backend
  "$GO" test -json ./modules/storage/... ./modules/raid/... ./modules/nas/... ./modules/smart/... ./modules/homeconfig/... ./service ./server
) > "$out/backend.jsonl" 2> "$out/backend.stderr"
"$NODE" --test web/test/*.test.cjs web/test/*.test.mjs > "$out/web.tap" 2>&1
git diff --check
printf 'PASS backend and Web baseline; reports: %s\n' "$out"
