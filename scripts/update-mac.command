#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"

echo "凌烟阁 Bot 一键更新"
echo "这个脚本会下载最新版程序，并自动备份旧程序。"
echo "keys.json 不会被改动、覆盖或删除。"
echo

if pgrep -f "[/]lingyange-bot" >/dev/null 2>&1 || pgrep -x lingyange-bot >/dev/null 2>&1; then
  echo "检测到凌烟阁 Bot 可能仍在运行。"
  echo "请先关闭启动时弹出的终端窗口，或在网页里停止任务后关掉程序。"
  read -r -p "如果已经关闭，请按回车继续；若还没关，请先关掉再按回车。" _
fi

ARCH="$(uname -m)"
case "$ARCH" in
  arm64) GOARCH="arm64" ;;
  x86_64) GOARCH="amd64" ;;
  *)
    echo "无法识别这台 Mac 的芯片类型：$ARCH"
    read -r -p "按回车退出。" _
    exit 1
    ;;
esac

API="https://api.github.com/repos/wangyunhui1985-tech/lingyange-bot/releases/latest"
JSON="$(curl -fsSL -H "User-Agent: lingyange-bot-updater" -H "Accept: application/vnd.github+json" "$API")"
TAG="$(printf '%s' "$JSON" | tr ',' '\n' | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
ASSET="lingyange-bot-${TAG}-darwin-${GOARCH}.zip"
URL="https://github.com/wangyunhui1985-tech/lingyange-bot/releases/download/${TAG}/${ASSET}"

if [ -z "$TAG" ] || [ -z "$URL" ]; then
  echo "没有找到适用于这台 Mac 的最新压缩包。"
  read -r -p "按回车退出。" _
  exit 1
fi

echo "最新版本：$TAG"
echo "将下载：$ASSET"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
curl -fL --retry 3 -H "User-Agent: lingyange-bot-updater" -o "$TMP/$ASSET" "$URL"
unzip -q "$TMP/$ASSET" -d "$TMP/unpack"
if [ ! -s "$TMP/unpack/lingyange-bot" ]; then
  echo "压缩包里没有可用的新版程序。"
  read -r -p "按回车退出。" _
  exit 1
fi

STAMP="$(date +%Y%m%d-%H%M%S)"
if [ -f ./lingyange-bot ]; then
  BACKUP="./lingyange-bot.bak-${STAMP}"
  cp -p ./lingyange-bot "$BACKUP"
  echo "已备份旧程序：$BACKUP"
fi

cp "$TMP/unpack/lingyange-bot" ./lingyange-bot
chmod 755 ./lingyange-bot
xattr -d com.apple.quarantine ./lingyange-bot >/dev/null 2>&1 || true
if command -v codesign >/dev/null 2>&1; then
  codesign --force --sign - ./lingyange-bot >/dev/null 2>&1 || true
fi

if [ -f ./keys.json ]; then
  echo "已确认 keys.json 仍在原处，没有被改动。"
fi

echo
echo "更新完成。请重新双击「启动凌烟阁Bot.command」打开程序。"
echo "如果需要回退，把备份文件改回 lingyange-bot 即可。"
read -r -p "按回车退出。" _
