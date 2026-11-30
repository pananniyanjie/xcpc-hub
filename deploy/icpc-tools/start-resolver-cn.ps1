param(
    [string]$ServerUrl = "http://127.0.0.1:8080",
    [string]$ContestId = "yuying2026",
    [string]$Username = "admin",
    [string]$Password = "admin123",
    [string]$ResolverDir = "..\..\..\CSS翻译工具\icpctools-main\Resolver"
)

$env:ICPC_FONT = "Microsoft Yahei"
$ApiUrl = "$ServerUrl/api/contests/$ContestId"

Write-Host "[XCPC-Hub] Launching Official ICPC Resolver (Chinese Font: $env:ICPC_FONT)" -ForegroundColor Cyan
Write-Host "[XCPC-Hub] Contest Endpoint: $ApiUrl (Zero Java CDS Required)" -ForegroundColor Green

if (Test-Path "$ResolverDir\resolver.bat") {
    & "$ResolverDir\resolver.bat" $ApiUrl $Username $Password
} else {
    Write-Host "Usage with official Resolver release bundle:" -ForegroundColor Yellow
    Write-Host "  `$env:ICPC_FONT='Microsoft Yahei'; .\resolver.bat '$ApiUrl' '$Username' '$Password'"
}
