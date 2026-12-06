# 本地界面预览：使用临时数据目录启动 XCPC Hub，不影响 bin/data 中的现有数据。
# 用法（在仓库根目录）：powershell -ExecutionPolicy Bypass -File scripts/preview-ui.ps1
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$data = Join-Path $env:TEMP 'xcpc-ui-preview'
New-Item -ItemType Directory -Force $data | Out-Null

$env:XCPC_HTTP_ADDR = '127.0.0.1:8080'
$env:XCPC_NTP_ADDR = '127.0.0.1:1123'
$env:XCPC_DATA_DIR = $data
$env:XCPC_DB_DSN = Join-Path $data 'xcpc_hub.db'
$env:XCPC_ADMIN_PASS = 'preview123'   # 仅首次初始化时生效
$env:XCPC_ENABLE_DEMO_ACCOUNTS = '1'

Write-Host "数据目录：$data"
Write-Host '打开 http://127.0.0.1:8080/login ，用 admin / preview123 登录，然后进入 /console/overview'
Write-Host '按 Ctrl+C 停止'
& (Join-Path $root 'bin\xcpc-hub.exe') --demo
