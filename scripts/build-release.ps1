# XCPC Hub 测试版一键构建（Windows PowerShell 5.1+）
# 产物输出到 release\<版本>\：
#   server\xcpc-hub.exe、server\xcpc-hub-linux-amd64   服务端（内嵌控制台、移动端、大屏）
#   server\bin\xcpc-launcher.exe                        启动器：在“客户端下载”页下载的启动包里自动附带
#   server\packages\                                    随包客户端：服务端启动时自动发布，启动器据此拉取
#   exam-client\XCPC-Exam\ + XCPC-Exam-<版本>.zip       考试端便携版（zip 可在“客户端分发”页上传新版本）
#   printer\XCPC-Printer.exe                            气球 / 代码打印站（单个 exe，运行库已打包在内）
#   launcher\xcpc-launcher.exe                          启动器
# 部署时把整个 server 目录拷到服务器即可；客户端机器从 http://服务器/downloads 下载启动包。
# 用法：powershell -ExecutionPolicy Bypass -File scripts\build-release.ps1 [-Version 2.1.0-test] [-SkipTests]
param(
  [string]$Version = ("2.1.0-test." + (Get-Date -Format 'yyyyMMddHHmm')),
  [switch]$SkipTests
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$out = Join-Path $root "release\$Version"
New-Item -ItemType Directory -Force $out | Out-Null
function Step($msg) { Write-Host "`n==> $msg" -ForegroundColor Cyan }
function Check($what) { if ($LASTEXITCODE -ne 0) { throw "$what 失败（退出码 $LASTEXITCODE）" } }

# ---------- 1. 控制台前端（嵌入服务端） ----------
Step '构建控制台前端'
Push-Location (Join-Path $root 'web')
pnpm build; Check 'pnpm build'
Pop-Location

# ---------- 2. 服务端 ----------
Push-Location (Join-Path $root 'server')
$env:CGO_ENABLED = '0'; $env:GOTOOLCHAIN = 'local'
if (-not $SkipTests) { Step '服务端测试'; go test ./...; Check 'go test' }
Step '编译服务端'
New-Item -ItemType Directory -Force "$out\server" | Out-Null
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'
go build -trimpath -ldflags "-s -w" -o "$out\server\xcpc-hub.exe" ./cmd/xcpc-hub; Check 'go build windows'
$env:GOOS = 'linux'
go build -trimpath -ldflags "-s -w" -o "$out\server\xcpc-hub-linux-amd64" ./cmd/xcpc-hub; Check 'go build linux'
Remove-Item Env:GOOS, Env:GOARCH
Pop-Location

# ---------- 3. 考试端（Electron 便携版） ----------
Step '构建考试端'
$exam = Join-Path $root 'clients\exam-client\app'
Push-Location $exam
npm run build; Check '考试端 build'
if (-not $SkipTests) { node --test; Check '考试端测试' }
$electronDist = Get-ChildItem "node_modules\.pnpm\electron@*\node_modules\electron\dist" -Directory | Select-Object -First 1
if (-not $electronDist) { $electronDist = Get-Item 'node_modules\electron\dist' -ErrorAction SilentlyContinue }
if (-not $electronDist) { throw '找不到 Electron 运行时（node_modules\electron\dist），请先 pnpm install' }
$examOut = Join-Path $out 'exam-client\XCPC-Exam'
if (Test-Path $examOut) { Remove-Item -Recurse -Force $examOut }
New-Item -ItemType Directory -Force $examOut | Out-Null
Copy-Item -Recurse "$($electronDist.FullName)\*" $examOut
Rename-Item (Join-Path $examOut 'electron.exe') 'XCPC-Exam.exe'
Remove-Item -Force (Join-Path $examOut 'resources\default_app.asar') -ErrorAction SilentlyContinue
$appDir = Join-Path $examOut 'resources\app'
New-Item -ItemType Directory -Force $appDir | Out-Null
Copy-Item -Recurse 'dist-electron', 'dist-renderer' $appDir
$pkg = Get-Content 'package.json' -Raw -Encoding UTF8 | ConvertFrom-Json
$runtimePkg = [ordered]@{ name = 'xcpc-exam'; productName = 'XCPC 考试端'; version = $Version; main = $pkg.main }
($runtimePkg | ConvertTo-Json) | Out-File -Encoding utf8 (Join-Path $appDir 'package.json')
Pop-Location
# 录屏组件：考试端用 ffmpeg 录屏并推送实时画面，考试机一般没有自装。
# 把 ffmpeg.exe 放到 tools\ffmpeg\ffmpeg.exe（或用环境变量 XCPC_FFMPEG_SRC 指定）即会打进 resources\ffmpeg。
$ffmpegSrc = if ($env:XCPC_FFMPEG_SRC) { $env:XCPC_FFMPEG_SRC } else { Join-Path $root 'tools\ffmpeg\ffmpeg.exe' }
if (Test-Path $ffmpegSrc) {
  $ffmpegDst = Join-Path $examOut 'resources\ffmpeg'
  New-Item -ItemType Directory -Force $ffmpegDst | Out-Null
  Copy-Item -Force $ffmpegSrc (Join-Path $ffmpegDst 'ffmpeg.exe')
  # GPL 授权文本、编译说明与来源说明随 ffmpeg 一起分发
  foreach ($doc in @('LICENSE.txt', 'README.txt', '来源说明.txt')) {
    $p = Join-Path (Split-Path $ffmpegSrc) $doc
    if (Test-Path $p) { Copy-Item -Force $p (Join-Path $ffmpegDst $doc) }
  }
  if (-not (Test-Path (Join-Path $ffmpegDst 'LICENSE.txt'))) { Write-Warning 'ffmpeg 旁边没有 LICENSE.txt：GPL 版 ffmpeg 分发时必须附带授权文本' }
  Write-Host "  已打包录屏组件：$ffmpegSrc" -ForegroundColor Green
} else {
  Write-Warning "未找到录屏组件 $ffmpegSrc：考试端将无法录屏，实时调阅和事件录像都看不到画面"
}

# 机房管理员以提升权限启动 resources\guard\xcpc-guard-svc.exe --apply-os。
Step '构建考试端网络守护程序'
$guardSrc = Join-Path $root 'clients\exam-client\guard-service'
Push-Location $guardSrc
try {
  cargo build --release --locked; Check '网络守护程序 cargo build'
  if (-not $SkipTests) { cargo test --locked; Check '网络守护程序测试' }
} finally {
  Pop-Location
}
$guardDst = Join-Path $examOut 'resources\guard'
New-Item -ItemType Directory -Force $guardDst | Out-Null
Copy-Item -Force (Join-Path $guardSrc 'target\release\xcpc-guard-svc.exe') $guardDst

# 控制台上传按第一个 EXE 识别入口。统一 ZIP 路径分隔符供 Windows 和 Linux 服务端解压。
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$examZip = Join-Path $out "exam-client\XCPC-Exam-$Version.zip"
$examEntry = Join-Path $examOut 'XCPC-Exam.exe'
$zipStream = [System.IO.File]::Create($examZip)
try {
  $zip = [System.IO.Compression.ZipArchive]::new($zipStream, [System.IO.Compression.ZipArchiveMode]::Create, $true)
  try {
    [void][System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $examEntry, 'XCPC-Exam.exe')
    foreach ($file in Get-ChildItem -LiteralPath $examOut -Recurse -File) {
      if ($file.FullName -eq $examEntry) { continue }
      $entry = $file.FullName.Substring($examOut.Length + 1).Replace('\', '/')
      [void][System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $file.FullName, $entry)
    }
  } finally {
    $zip.Dispose()
  }
} finally {
  $zipStream.Dispose()
}

# ---------- 4. 打印站（PyInstaller 单文件，运行库打包进 exe） ----------
Step '构建打印站'
$printer = Join-Path $root 'clients\balloon-printer'
Push-Location $printer
if (-not $SkipTests) { python -m unittest discover -s tests; Check '打印站测试' }
$work = Join-Path $env:TEMP "xcpc-pyi-$Version"
$printerOut = Join-Path $out 'printer'
if (Test-Path $printerOut) { Remove-Item -Recurse -Force $printerOut }
python -m PyInstaller --noconfirm --clean --onefile --windowed --name XCPC-Printer `
  --add-data "$printer\assets;assets" --distpath $printerOut --workpath $work --specpath $work main.py
Check 'PyInstaller'
Pop-Location
if (-not (Test-Path (Join-Path $printerOut 'XCPC-Printer.exe'))) { throw '打印站未生成单文件 XCPC-Printer.exe' }

# ---------- 5. 启动器（必需：客户端启动包依赖它） ----------
Step '准备启动器'
$launcher = @(
  (Join-Path $root 'clients\launcher\target\x86_64-pc-windows-gnu\release\xcpc-launcher.exe'),
  (Join-Path $root 'clients\launcher\target\release\xcpc-launcher.exe')
) | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $launcher) {
  Push-Location (Join-Path $root 'clients\launcher')
  cargo build --release; Check '启动器 cargo build'
  Pop-Location
  $launcher = Join-Path $root 'clients\launcher\target\release\xcpc-launcher.exe'
}
if (-not (Test-Path $launcher)) { throw "找不到启动器 $launcher" }
New-Item -ItemType Directory -Force "$out\launcher" | Out-Null
Copy-Item -Force $launcher "$out\launcher\"

# ---------- 6. 随服务端分发的文件 ----------
# 服务端从自身目录查找：bin\xcpc-launcher.exe（打包进下载的启动包）、packages\（启动时自动发布到 P2P，启动器据此拉取客户端）
Step '组装服务端分发目录'
New-Item -ItemType Directory -Force "$out\server\bin" | Out-Null
Copy-Item -Force $launcher "$out\server\bin\xcpc-launcher.exe"
$pkgDir = Join-Path $out 'server\packages'
if (Test-Path $pkgDir) { Remove-Item -Recurse -Force $pkgDir }
New-Item -ItemType Directory -Force "$pkgDir\printer" | Out-Null
Copy-Item -Recurse $examOut (Join-Path $pkgDir 'exam-client')
Copy-Item (Join-Path $printerOut 'XCPC-Printer.exe') "$pkgDir\printer\"
[IO.File]::WriteAllText((Join-Path $pkgDir 'VERSION'), $Version)

Step "完成：$out"
Get-ChildItem -Recurse $out -Include *.exe, *.zip, xcpc-hub-linux-amd64 | Where-Object { $_.FullName -notmatch '\\_internal\\|\\packages\\exam-client\\' -and $_.Name -notmatch '^(chrome_crashpad_handler|notification_helper)' } |
  Select-Object @{ n = '文件'; e = { $_.FullName.Substring($out.Length + 1) } }, @{ n = 'MB'; e = { [math]::Round($_.Length / 1MB, 1) } } | Format-Table -AutoSize
