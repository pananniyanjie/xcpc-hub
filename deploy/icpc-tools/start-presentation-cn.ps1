param(
    [string]$ServerUrl = "http://127.0.0.1:8080",
    [string]$ContestId = "yuying2026",
    [string]$ClientName = "VenueMainScreen",
    [string]$PresentationUser = "presentation",
    [string]$PresentationPass = "pres123"
)

$env:ICPC_FONT = "Microsoft Yahei"
$CdsRoot = "$ServerUrl"

Write-Host "[XCPC-Hub] Official ICPC Presentation Client Ready (ICPC_FONT=$env:ICPC_FONT)" -ForegroundColor Cyan
Write-Host "[XCPC-Hub] Direct CDS-Replacement Endpoint: $CdsRoot/api/contests/$ContestId" -ForegroundColor Green
Write-Host "[XCPC-Hub] Remote Control WebSocket: ws://127.0.0.1:8080/presentation/ws (Name=$ClientName)" -ForegroundColor Green
Write-Host "Command: .\client.bat $CdsRoot $PresentationUser $PresentationPass --name $ClientName"
