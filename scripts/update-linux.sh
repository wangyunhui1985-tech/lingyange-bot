#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"

echo "凌烟阁 Bot 一键更新"
echo "这个脚本会下载最新版程序，并自动备份旧程序。"
echo "keys.json 不会被改动、覆盖或删除。"
echo

if pgrep -x lingyange-bot >/dev/null 2>&1; then
  echo "检测到凌烟阁 Bot 可能仍在运行。请先停止程序，再继续更新。"
  read -r -p "如果已经关闭，请按回车继续。" _
fi

ARCH="$(uname -m)"
if [ "$ARCH" != "x86_64" ]; then
  echo "当前 Linux 更新包只提供 64 位 x86_64 版本，这台机器是：$ARCH"
  exit 1
fi

API="https://api.github.com/repos/wangyunhui1985-tech/lingyange-bot/releases/latest"
JSON="$(curl -fsSL -H "User-Agent: lingyange-bot-updater" -H "Accept: application/vnd.github+json" "$API")"
TAG="$(printf '%s' "$JSON" | tr ',' '\n' | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
ASSET="lingyange-bot-${TAG}-linux-amd64.zip"
URL="https://github.com/wangyunhui1985-tech/lingyange-bot/releases/download/${TAG}/${ASSET}"

if [ -z "$TAG" ] || [ -z "$URL" ]; then
  echo "没有找到适用于 Linux 的最新压缩包。"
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

if [ -f ./keys.json ]; then
  echo "已确认 keys.json 仍在原处，没有被改动。"
fi

echo
echo "更新完成。请重新运行 ./lingyange-bot"
echo "如果需要回退，把备份文件改回 lingyange-bot 即可。"
