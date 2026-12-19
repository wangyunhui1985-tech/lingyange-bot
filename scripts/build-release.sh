#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
VERSION="${VERSION:-v1.0.0}"
OUT="${OUT:-dist}"
rm -rf "$OUT"
mkdir -p "$OUT"

build() {
  local goos="$1" goarch="$2" out="$3"
  echo "building $out"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags="-s -w" -o "$out" .
}

stage_unix_mac() {
  local arch="$1"
  local dir="$OUT/darwin-$arch"
  mkdir -p "$dir"
  build darwin "$arch" "$dir/lingyange-bot"
  cat > "$dir/启动凌烟阁Bot.command" <<'EOF'
#!/bin/bash
cd "$(dirname "$0")"
chmod +x ./lingyange-bot
./lingyange-bot
EOF
  chmod +x "$dir/lingyange-bot" "$dir/启动凌烟阁Bot.command"
  cp README.md LICENSE "$dir/"
  (cd "$dir" && zip -q "../lingyange-bot-${VERSION}-darwin-${arch}.zip" lingyange-bot "启动凌烟阁Bot.command" README.md LICENSE)
}

stage_windows() {
  local dir="$OUT/windows-amd64"
  mkdir -p "$dir"
  build windows amd64 "$dir/lingyange-bot.exe"
  printf '@echo off\r\ncd /d "%%~dp0"\r\nlingyange-bot.exe\r\npause\r\n' > "$dir/启动凌烟阁Bot.bat"
  cp README.md LICENSE "$dir/"
  (cd "$dir" && zip -q "../lingyange-bot-${VERSION}-windows-amd64.zip" lingyange-bot.exe "启动凌烟阁Bot.bat" README.md LICENSE)
}

stage_linux() {
  local dir="$OUT/linux-amd64"
  mkdir -p "$dir"
  build linux amd64 "$dir/lingyange-bot"
  chmod +x "$dir/lingyange-bot"
  cp README.md LICENSE "$dir/"
  (cd "$dir" && zip -q "../lingyange-bot-${VERSION}-linux-amd64.zip" lingyange-bot README.md LICENSE)
}

stage_unix_mac arm64
stage_unix_mac amd64
stage_windows
stage_linux

(cd "$OUT" && sha256sum lingyange-bot-${VERSION}-*.zip > SHA256SUMS.txt)
echo "done: $OUT"
ls -l "$OUT"/*.zip "$OUT/SHA256SUMS.txt"
