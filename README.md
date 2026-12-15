# UnplugAlarm

An ultra-lightweight Windows background tray utility that acts like a real **NFPA 72 fire alarm** when your laptop stays unplugged for too long.

Built in **pure Go + native Win32 API** (zero CGO, zero external dependencies, single standalone `.exe`, ~2–4 MB RAM, ~0% idle CPU).

---

## Features

* **System Tray Only (No Taskbar Clutter):** Runs silently in the Windows notification area / hidden icons tray. Opens a clean native Settings GUI only when you double-click the tray icon or pick **Open Settings...**.
* **Fire-Alarm State Machine:**
  * **Standby (Green):** Checks power status on your configured interval (default every `5 min`) via Win32 `GetSystemPowerStatus` (zero PowerShell/WMI overhead) and listens to `WM_POWERBROADCAST` for instant plug-in detection.
  * **Unplugged Countdown (Amber):** Tracks **awake unplugged time only** (using `QueryUnbiasedInterruptTime`, so sleep/hibernation time is excluded).
  * **ALARM ACTIVE (Flashing Red):** Once unplugged past your threshold (default `15 min`), auto-unmutes and cranks master volume up (default `100%`), loops an unmistakable synthesized **NFPA 72 Temporal-Three (T3)** fire alarm / failing-system sound, and pops up an always-on-top alert window.
  * **Hush / Snooze (Orange):** Temporarily silences the alarm (default `10 min`) and restores your volume. If still unplugged when Hush expires, it re-alarms.
  * **Pause Until Plugged In / Travel Mode (Blue):** Taking your laptop somewhere on battery? Pause the alarm for the whole unplugged trip—it **automatically re-arms itself** the moment you plug your charger back in.
  * **Auto-Reset:** Plugging in your charger immediately stops the alarm, closes the alert popup, restores your previous volume & mute state, and resets the timer.
* **Fully Customizable On-Demand GUI:**
  * Check interval (`min` + `sec`)
  * Unplugged trigger countdown (`min` + `sec`)
  * Hush / Snooze duration (`min` + `sec`)
  * 3 **real recorded fire alarm sounds** embedded directly in the `.exe` (`Real Building Fire Alarm`, `Real Smoke Detector Fire Alarm`, `Real Building Fire Alarm Siren`) + **Custom `.wav` file picker** (see [sounds/ATTRIBUTION.md](sounds/ATTRIBUTION.md))
  * Custom fire-alarm pulse cadence (`Pulse ON ms`, `Pulse Gap ms`, `Cycle Pause ms`, `Pulses per cycle`)
  * Auto-unmute, target alarm volume `%`, and automatic volume restore
  * Built-in **Test Alarm** button
* **Persistent Settings & Auto-Start:**
  * Starts automatically on Windows boot (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, no admin needed).
  * Remembers all settings (including whether Armed or Disarmed) in `%APPDATA%\UnplugAlarm\config.json`.

---

## Download & Install (Windows — No Go Required)

Every push to `main` automatically builds and publishes the installer on GitHub Releases:

1. Go to [**Releases → Latest**](https://github.com/yahyashareef48/unplug-alarm/releases/latest).
2. Download **`UnplugAlarm-windows-amd64.zip`**, extract it, and double-click **`Install-UnplugAlarm.bat`** (or download standalone **`UnplugAlarm.exe`** directly).

## Build from Source (Windows)

Requires Go 1.23+ on Windows.

```powershell
# Build, install to %LOCALAPPDATA%\UnplugAlarm\UnplugAlarm.exe, and start in system tray
.\install.ps1 -Rebuild
```

To build manually:

```powershell
go build -ldflags="-H=windowsgui -s -w" -o UnplugAlarm.exe .
```

To open Settings directly from the command line (or focus the running instance's Settings window):

```powershell
.\UnplugAlarm.exe --settings
```

To uninstall:

```powershell
.\uninstall.ps1
# Or also delete saved config:
.\uninstall.ps1 -RemoveConfig
```
