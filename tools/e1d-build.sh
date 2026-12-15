#!/usr/bin/env bash
# 交叉編譯 e1d：linux/arm64 靜態執行檔，輸出到 backend/out/e1d（設計文件 §10.3）。
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
ver="$(git -C "$here" describe --always --dirty 2>/dev/null || echo dev)"
cd "$here/backend"
mkdir -p out
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$ver" -o out/e1d ./cmd/e1d
ls -l out/e1d
