#!/usr/bin/env sh
# macOS / Linux 개발용: 저장소 루트에서 ./dev.sh [명령]. 명령 목록은 ./dev.sh help
# 실제 일은 backend/tools/dev (Go) 가 하고, Windows 의 dev.cmd 와 똑같이 동작한다.
set -e
cd "$(dirname "$0")"
if ! command -v go >/dev/null 2>&1; then
  echo "Go 가 필요합니다: https://go.dev/dl/ (macOS: brew install go)" >&2
  exit 1
fi
exec go -C backend run ./tools/dev "$@"
