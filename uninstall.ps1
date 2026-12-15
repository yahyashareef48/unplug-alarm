param(
    [switch]$RemoveConfig
)

$ErrorActionPreference = "Stop"

Get-Process -Name "UnplugAlarm" -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 300

$runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
if (Get-ItemProperty -Path $runKey -Name "UnplugAlarm" -ErrorAction SilentlyContinue) {
    Remove-ItemProperty -Path $runKey -Name "UnplugAlarm" -Force
    Write-Host "Removed Windows boot startup entry." -ForegroundColor Green
}

$InstallDir = Join-Path $env:LOCALAPPDATA "UnplugAlarm"
if (Test-Path $InstallDir) {
    Remove-Item -Path $InstallDir -Recurse -Force
    Write-Host "Removed $InstallDir" -ForegroundColor Green
}

if ($RemoveConfig) {
    $ConfigDir = Join-Path $env:APPDATA "UnplugAlarm"
    if (Test-Path $ConfigDir) {
        Remove-Item -Path $ConfigDir -Recurse -Force
        Write-Host "Removed saved settings at $ConfigDir" -ForegroundColor Green
    }
}

Write-Host "UnplugAlarm uninstalled." -ForegroundColor Cyan
