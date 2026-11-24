# 打包便携版：bin/NowQsVRMCompanion.exe → dist/NowQsVRMCompanion-portable.zip
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'bin\NowQsVRMCompanion.exe'
if (-not (Test-Path $exe)) {
    throw "未找到 $exe，请先运行 wails3 build"
}

$dist = Join-Path $root 'dist'
New-Item -ItemType Directory -Force -Path $dist | Out-Null

$stage = Join-Path ([System.IO.Path]::GetTempPath()) ("vrc-portable-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $stage | Out-Null

Copy-Item $exe (Join-Path $stage 'NowQsVRMCompanion.exe')

$ico = Join-Path $root 'q-ico.ico'
if (Test-Path $ico) {
    Copy-Item $ico (Join-Path $stage 'q-ico.ico')
}

$readme = @"
NowQsVRMCompanion 便携版
===================

运行：双击 NowQsVRMCompanion.exe（首次会自动创建配置目录）

模型：把 .vrm 文件放入 %APPDATA%\NowQsVRMCompanion\models
      程序内 设置 → 模型 → 目录 可一键打开

对话：设置 → 对话通道 配置 Ollama（本地）或云端 OpenAI 兼容服务与 API Key
语音：设置 → 语音（TTS）/ 语音输入（ASR）
快捷键：默认 Ctrl+Shift+Space 打开命令面板；设置 → 快捷键 可改

卸载：删除本目录，并删除 %APPDATA%\NowQsVRMCompanion
"@
Set-Content -Path (Join-Path $stage 'README.txt') -Value $readme -Encoding UTF8

$zip = Join-Path $dist 'NowQsVRMCompanion-portable.zip'
if (Test-Path $zip) { Remove-Item $zip -Force }
Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip
Remove-Item -Recurse -Force $stage

$size = [math]::Round((Get-Item $zip).Length / 1MB, 2)
Write-Output ("已生成: " + $zip + " (" + $size + " MB)")