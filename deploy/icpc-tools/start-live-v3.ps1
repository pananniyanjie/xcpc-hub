param(
    [string]$ServerUrl = "http://127.0.0.1:8080",
    [string]$ContestId = "2001181846209679360",
    [string]$LiveJar = "..\..\..\CSS翻译工具\live-v3-main\live-v3-3.4.4.jar"
)

$ConfigDir = Join-Path $PSScriptRoot "live-v3-config"
New-Item -ItemType Directory -Force -Path $ConfigDir | Out-Null

$SettingsJson = @{
    type = "clics"
    url = "$ServerUrl/api/contests/$ContestId"
    login = "admin"
    password = "admin123"
    feedVersion = "2023_06"
} | ConvertTo-Json -Depth 4

Set-Content -Path (Join-Path $ConfigDir "settings.json") -Value $SettingsJson -Encoding UTF8
Write-Host "[XCPC-Hub] Generated ICPC Live v3 settings.json -> $ServerUrl/api/contests/$ContestId" -ForegroundColor Green

if (Test-Path $LiveJar) {
    java -jar $LiveJar --config-directory=$ConfigDir --port=8090
} else {
    Write-Host "Place live-v3.jar at $LiveJar or pass -LiveJar path to launch OBS overlay on http://localhost:8090/overlay" -ForegroundColor Yellow
}
