param(
    [switch]$Rebuild
)

$ErrorActionPreference = "Stop"

$InstallDir = Join-Path $env:LOCALAPPDATA "UnplugAlarm"
$TargetExe  = Join-Path $InstallDir "UnplugAlarm.exe"
$LocalExe   = Join-Path $PSScriptRoot "UnplugAlarm.exe"
$BuiltHere  = $false

if ($Rebuild -or -not (Test-Path $LocalExe)) {
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        Write-Error "Pre-built UnplugAlarm.exe not found next to install.ps1 and Go is not installed. Download the latest release zip from GitHub Releases."
    }
    Write-Host "Building UnplugAlarm.exe from source..." -ForegroundColor Cyan
    go build -ldflags="-H=windowsgui -s -w" -o $LocalExe $PSScriptRoot
    $BuiltHere = $true
} else {
    Write-Host "Using pre-built UnplugAlarm.exe..." -ForegroundColor Cyan
}

# Stop any running instance cleanly before replacing binary
Get-Process -Name "UnplugAlarm" -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 300

New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
Copy-Item -Path $LocalExe -Destination $TargetExe -Force
if ($BuiltHere) {
    Remove-Item -Path $LocalExe -Force
}

Write-Host "Installed to $TargetExe" -ForegroundColor Green
Write-Host "Starting UnplugAlarm in background (system tray)..." -ForegroundColor Cyan
# Launch through Explorer so the tray app runs detached in the desktop session (survives terminal/job exit).
Start-Process -FilePath "explorer.exe" -ArgumentList "`"$TargetExe`""

$proc = $null
for ($i = 0; $i -lt 15; $i++) {
    Start-Sleep -Milliseconds 300
    $proc = Get-Process -Name "UnplugAlarm" -ErrorAction SilentlyContinue
    if ($proc) { break }
}
if ($proc) {
    $memMB = [math]::Round($proc.WorkingSet64 / 1MB, 2)
    Write-Host "UnplugAlarm is running (PID: $($proc.Id), RAM: $memMB MB)." -ForegroundColor Green
    Write-Host "Look for the green fire-alarm bell + lightning icon in your Windows system tray (hidden icons arrow)." -ForegroundColor Yellow
} else {
    Write-Error "UnplugAlarm did not stay running."
}
