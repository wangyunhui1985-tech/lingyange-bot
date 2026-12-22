$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Set-Location -LiteralPath $PSScriptRoot

Write-Host "凌烟阁 Bot 一键更新"
Write-Host "这个脚本会下载最新版程序，并自动备份旧程序。"
Write-Host "keys.json 不会被改动、覆盖或删除。"
Write-Host ""

$running = Get-Process -Name "lingyange-bot" -ErrorAction SilentlyContinue
if ($running) {
  Write-Host "检测到凌烟阁 Bot 仍在运行。请先关闭启动窗口，再继续。"
  Read-Host "如果已经关闭，请按回车继续"
}

$headers = @{
  "User-Agent" = "lingyange-bot-updater"
  "Accept" = "application/vnd.github+json"
}
$release = Invoke-RestMethod -Uri "https://api.github.com/repos/wangyunhui1985-tech/lingyange-bot/releases/latest" -Headers $headers
$tag = $release.tag_name
$assetName = "lingyange-bot-$tag-windows-amd64.zip"
$asset = $release.assets | Where-Object { $_.name -eq $assetName } | Select-Object -First 1
if (-not $tag -or -not $asset) {
  throw "没有找到适用于 Windows 的最新压缩包。"
}

Write-Host "最新版本：$tag"
Write-Host "将下载：$assetName"

$tmp = Join-Path $env:TEMP ("lingyange-update-" + [guid]::NewGuid().ToString())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  $zip = Join-Path $tmp $assetName
  Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $zip -Headers @{ "User-Agent" = "lingyange-bot-updater" }
  Expand-Archive -LiteralPath $zip -DestinationPath (Join-Path $tmp "unpack") -Force
  $newExe = Join-Path $tmp "unpack\lingyange-bot.exe"
  if (-not (Test-Path -LiteralPath $newExe) -or ((Get-Item -LiteralPath $newExe).Length -le 0)) {
    throw "压缩包里没有可用的新版程序。"
  }

  $stamp = Get-Date -Format "yyyyMMdd-HHmmss"
  $exe = Join-Path $PSScriptRoot "lingyange-bot.exe"
  if (Test-Path -LiteralPath $exe) {
    $backup = Join-Path $PSScriptRoot ("lingyange-bot.exe.bak-" + $stamp)
    try {
      Move-Item -LiteralPath $exe -Destination $backup -Force
    } catch {
      throw "无法备份当前程序。请先关闭凌烟阁 Bot，再重新双击一键更新。"
    }
    Write-Host "已备份旧程序：$backup"
  }

  Copy-Item -LiteralPath $newExe -Destination $exe -Force
  if (Test-Path -LiteralPath (Join-Path $PSScriptRoot "keys.json")) {
    Write-Host "已确认 keys.json 仍在原处，没有被改动。"
  }
  Write-Host ""
  Write-Host "更新完成。请重新双击「启动凌烟阁Bot.bat」打开程序。"
  Write-Host "如果需要回退，把备份文件改回 lingyange-bot.exe 即可。"
} finally {
  Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
