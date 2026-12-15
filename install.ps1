$ErrorActionPreference = "Stop"

$InstallDir = Join-Path $env:LOCALAPPDATA "UnplugAlarm"
$TargetExe  = Join-Path $InstallDir "UnplugAlarm.exe"

Write-Host "Building UnplugAlarm.exe..." -ForegroundColor Cyan
go build -ldflags="-H=windowsgui -s -w" -o (Join-Path $PSScriptRoot "UnplugAlarm.exe") $PSScriptRoot

# Stop any running instance cleanly before replacing binary
Get-Process -Name "UnplugAlarm" -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 300

New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
Copy-Item -Path (Join-Path $PSScriptRoot "UnplugAlarm.exe") -Destination $TargetExe -Force
Remove-Item -Path (Join-Path $PSScriptRoot "UnplugAlarm.exe") -Force

Write-Host "Installed to $TargetExe" -ForegroundColor Green
Write-Host "Starting UnplugAlarm in background (system tray)..." -ForegroundColor Cyan
Start-Process -FilePath $TargetExe

Start-Sleep -Milliseconds 600
$proc = Get-Process -Name "UnplugAlarm" -ErrorAction SilentlyContinue
if ($proc) {
    $memMB = [math]::Round($proc.WorkingSet64 / 1MB, 2)
    Write-Host "UnplugAlarm is running (PID: $($proc.Id), RAM: $memMB MB)." -ForegroundColor Green
    Write-Host "Look for the green lightning-bolt icon in your Windows system tray (hidden icons arrow)." -ForegroundColor Yellow
} else {
    Write-Error "UnplugAlarm did not stay running."
}
