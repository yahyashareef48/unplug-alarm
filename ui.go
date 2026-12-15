package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	trayClassName     = "UnplugAlarmTrayWindow"
	settingsClassName = "UnplugAlarmSettingsWindow"
	popupClassName    = "UnplugAlarmPopupWindow"

	trayIconID = 1

	timerPollID      = 1
	timerFlashID     = 2
	timerUIRefreshID = 3
	timerTestEndID   = 4

	// Tray context menu command IDs
	cmdOpenSettings = 1001
	cmdToggleArmed  = 1002
	cmdPausePlugged = 1003
	cmdHush         = 1004
	cmdTestSound    = 1005
	cmdToggleBoot   = 1006
	cmdQuit         = 1007

	// Settings window control IDs
	idLblStatus      = 2001
	idBtnArmToggle   = 2002
	idBtnPauseToggle = 2003
	idBtnHushNow     = 2004
	idBtnTestToggle  = 2005

	idEditCheckMin   = 2010
	idEditCheckSec   = 2011
	idEditThreshMin  = 2012
	idEditThreshSec  = 2013
	idEditHushMin    = 2014
	idEditHushSec    = 2015
	idChkLowBattery  = 2016
	idEditLowBatPct  = 2017

	idComboProfile  = 2020
	idComboAudioOut = 2021
	idEditCustomWAV = 2025
	idBtnBrowseWAV  = 2026

	idChkForceVol   = 2030
	idEditVolPct    = 2031
	idChkRestoreVol = 2032
	idChkStartBoot  = 2033
	idChkArmed      = 2034

	idBtnResetDef   = 2040
	idBtnApply      = 2041
	idBtnSaveClose  = 2042

	// Alarm popup control IDs
	idPopupTitle   = 3001
	idPopupDetails = 3002
	idPopupHush    = 3003
	idPopupPause   = 3004
	idPopupDisarm  = 3005
)

var soundProfiles = []struct {
	ID    string
	Label string
}{
	{SoundIOSAlarm, "iOS Classic Alarm (Default)"},
	{SoundIOSRadar, "iOS Default Alarm (Radar)"},
	{SoundAndroidCesium, "Android Default Alarm (Cesium)"},
	{SoundCustomWAV, "Custom .wav Audio File"},
}

type App struct {
	hInst  uintptr
	dpi    int
	icons  *IconSet
	audio  *AudioPlayer
	engine *MonitorEngine

	hwndTray     uintptr
	hwndSettings uintptr
	hwndPopup    uintptr

	msgTaskbarCreated uint32
	msgOpenSettings   uint32

	fontNormal uintptr
	fontBold   uintptr
	fontTitle  uintptr
	brushBg    uintptr
	brushPopup uintptr
	brushCard  uintptr

	flashToggle    bool
	testingSound   bool
	savedVol       VolumeSnapshot
	hasSavedVol    bool

	// Settings window control handles & live audio output options
	ctl          map[int]uintptr
	audioChoices []string
}

var globalApp *App

func NewApp(cfg Config) *App {
	dpi := enableDPIAwareness()
	power := ReadPowerStatus()
	now := AwakeNow()

	app := &App{
		hInst:  getModuleHandle(),
		dpi:    dpi,
		icons:  CreateIconSet(),
		audio:  NewAudioPlayer(),
		engine: NewMonitorEngine(cfg, power, now),
		ctl:    make(map[int]uintptr),
	}

	app.fontNormal = createUIFont(dpi, 9, fwNormal)
	app.fontBold = createUIFont(dpi, 9, fwSemiBold)
	app.fontTitle = createUIFont(dpi, 13, fwBold)
	app.brushBg, _, _ = procCreateSolidBrush.Call(rgb(246, 247, 249))
	app.brushCard, _, _ = procCreateSolidBrush.Call(rgb(255, 255, 255))
	app.brushPopup, _, _ = procCreateSolidBrush.Call(rgb(36, 12, 14))

	r1, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16Ptr("TaskbarCreated"))))
	app.msgTaskbarCreated = uint32(r1)
	r2, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16Ptr("UnplugAlarm_OpenSettings"))))
	app.msgOpenSettings = uint32(r2)

	return app
}

func (a *App) sc(px int) int {
	return px * a.dpi / 96
}

func (a *App) Destroy() {
	a.stopAlarmAudioAndRestoreVolume()
	a.removeTrayIcon()
	if a.hwndPopup != 0 {
		procDestroyWindow.Call(a.hwndPopup)
	}
	if a.hwndSettings != 0 {
		procDestroyWindow.Call(a.hwndSettings)
	}
	if a.hwndTray != 0 {
		procDestroyWindow.Call(a.hwndTray)
	}
	a.icons.Destroy()
	for _, obj := range []uintptr{a.fontNormal, a.fontBold, a.fontTitle, a.brushBg, a.brushCard, a.brushPopup} {
		if obj != 0 {
			procDeleteObject.Call(obj)
		}
	}
}

func (a *App) Run(openSettingsOnStart bool) error {
	globalApp = a

	if err := a.registerWindowClasses(); err != nil {
		return err
	}

	// Hidden controller window (never shown, zero taskbar icon).
	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr(trayClassName))),
		uintptr(unsafe.Pointer(utf16Ptr("UnplugAlarm"))),
		wsOverlapped,
		0, 0, 0, 0,
		0, 0, a.hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW(tray) failed: %v", err)
	}
	a.hwndTray = hwnd

	// Ensure startup registry matches saved config.
	_ = SyncStartupRegistry(a.engine.Config().StartOnBoot)
	// Persist config on first run so config.json always exists.
	_ = SaveConfig(a.engine.Config())

	a.addTrayIcon()
	a.applyEffects(a.engine.Evaluate(ReadPowerStatus(), AwakeNow()))

	if openSettingsOnStart {
		a.showSettingsWindow()
	} else {
		trimWorkingSet()
	}

	var msg msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	return nil
}

func (a *App) registerWindowClasses() error {
	cursor := loadArrowCursor()

	classes := []wndClassExW{
		{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(trayWndProc),
			HInstance:     a.hInst,
			HCursor:       cursor,
			HbrBackground: colorWindow + 1,
			LpszClassName: utf16Ptr(trayClassName),
		},
		{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(settingsWndProc),
			HInstance:     a.hInst,
			HIcon:         a.icons.Green,
			HIconSm:       a.icons.Green,
			HCursor:       cursor,
			HbrBackground: a.brushBg,
			LpszClassName: utf16Ptr(settingsClassName),
		},
		{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(popupWndProc),
			HInstance:     a.hInst,
			HIcon:         a.icons.RedA,
			HIconSm:       a.icons.RedA,
			HCursor:       cursor,
			HbrBackground: a.brushPopup,
			LpszClassName: utf16Ptr(popupClassName),
		},
	}

	for i := range classes {
		r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&classes[i])))
		if r == 0 {
			return fmt.Errorf("RegisterClassExW[%d] failed: %v", i, err)
		}
	}
	return nil
}

func (a *App) currentTrayIcon() uintptr {
	switch a.engine.State() {
	case StateDisarmed:
		return a.icons.Gray
	case StateArmedPlugged:
		return a.icons.Green
	case StateUnpluggedCountdown:
		return a.icons.Amber
	case StateAlarming:
		if a.flashToggle {
			return a.icons.RedB
		}
		return a.icons.RedA
	case StateHushed:
		return a.icons.Orange
	case StatePausedUntilPlugged:
		return a.icons.Blue
	default:
		return a.icons.Green
	}
}

func (a *App) currentTrayTooltip() string {
	now := AwakeNow()
	st := a.engine.State()
	pw := a.engine.Power()
	cfg := a.engine.Config()

	var tip string
	switch st {
	case StateDisarmed:
		tip = fmt.Sprintf("UnplugAlarm: Disarmed | %s", pw.Summary())
	case StateArmedPlugged:
		tip = fmt.Sprintf("UnplugAlarm: Armed | %s", pw.Summary())
	case StateUnpluggedCountdown:
		el := a.engine.UnpluggedElapsed(now)
		th := time.Duration(cfg.UnpluggedThresholdSec) * time.Second
		tip = fmt.Sprintf("UnplugAlarm: Unplugged %s / %s | %s", FormatDurationShort(el), FormatDurationShort(th), pw.Summary())
	case StateAlarming:
		el := a.engine.UnpluggedElapsed(now)
		tip = fmt.Sprintf("UnplugAlarm: ALARM! Unplugged %s | %s", FormatDurationShort(el), pw.Summary())
	case StateHushed:
		rem := a.engine.HushRemaining(now)
		tip = fmt.Sprintf("UnplugAlarm: Hushed (%s left) | %s", FormatDurationShort(rem), pw.Summary())
	case StatePausedUntilPlugged:
		tip = fmt.Sprintf("UnplugAlarm: Paused Until Plugged In | %s", pw.Summary())
	}
	if len(tip) > 120 {
		tip = tip[:120]
	}
	return tip
}

func (a *App) addTrayIcon() {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwndTray
	nid.UID = trayIconID
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayIcon
	nid.HIcon = a.currentTrayIcon()
	copyUTF16(nid.SzTip[:], a.currentTrayTooltip())
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (a *App) updateTrayIcon() {
	if a.hwndTray == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwndTray
	nid.UID = trayIconID
	nid.UFlags = nifIcon | nifTip
	nid.HIcon = a.currentTrayIcon()
	copyUTF16(nid.SzTip[:], a.currentTrayTooltip())
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (a *App) removeTrayIcon() {
	if a.hwndTray == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwndTray
	nid.UID = trayIconID
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (a *App) schedulePollTimer() {
	if a.hwndTray == 0 {
		return
	}
	procKillTimer.Call(a.hwndTray, timerPollID)
	d := a.engine.NextWakeupDuration(AwakeNow())
	if d <= 0 {
		return
	}
	ms := uint32(d.Milliseconds())
	if ms < 1000 {
		ms = 1000
	}
	procSetTimer.Call(a.hwndTray, timerPollID, uintptr(ms), 0)
}

func (a *App) applyEffects(eff StateEffects) {
	if eff.StartAlarm {
		a.startAlarm()
	}
	if eff.StopAlarm {
		a.stopAlarm()
	}
	a.schedulePollTimer()
	a.updateTrayIcon()
	a.refreshVisibleUI()
}

func (a *App) startAlarm() {
	a.stopTestSound()
	cfg := a.engine.Config()
	if cfg.ForceVolume {
		_, targetEndpoint := ResolveAudioOutput(cfg.AudioOutput)
		if !a.hasSavedVol {
			if snap, err := CaptureVolumeForDevice(targetEndpoint); err == nil && snap.Valid {
				a.savedVol = snap
				a.hasSavedVol = true
			}
		}
		_ = ForceAlarmVolumeForDevice(targetEndpoint, cfg.AlarmVolumePercent)
	}
	a.audio.StartLoop(cfg)
	a.flashToggle = false
	procSetTimer.Call(a.hwndTray, timerFlashID, 400, 0)
	a.showAlarmPopup()
}

func (a *App) stopAlarm() {
	procKillTimer.Call(a.hwndTray, timerFlashID)
	a.flashToggle = false
	a.stopAlarmAudioAndRestoreVolume()
	a.hideAlarmPopup()
}

func (a *App) stopAlarmAudioAndRestoreVolume() {
	a.audio.Stop()
	a.testingSound = false
	if a.hwndTray != 0 {
		procKillTimer.Call(a.hwndTray, timerTestEndID)
	}
	if a.hasSavedVol && a.engine.Config().RestoreVolume {
		_ = RestoreVolumeSnapshot(a.savedVol)
	}
	a.hasSavedVol = false
}

func (a *App) startTestSound(cfg Config) {
	if a.engine.State() == StateAlarming {
		return
	}
	cfg.Normalize()
	if a.testingSound {
		a.stopTestSound()
		return
	}
	if cfg.ForceVolume {
		_, targetEndpoint := ResolveAudioOutput(cfg.AudioOutput)
		if !a.hasSavedVol {
			if snap, err := CaptureVolumeForDevice(targetEndpoint); err == nil && snap.Valid {
				a.savedVol = snap
				a.hasSavedVol = true
			}
		}
		_ = ForceAlarmVolumeForDevice(targetEndpoint, cfg.AlarmVolumePercent)
	}
	a.testingSound = true
	durMs := a.audio.PlayOnce(cfg)
	if durMs < 500 {
		durMs = 500
	}
	procSetTimer.Call(a.hwndTray, timerTestEndID, uintptr(durMs+150), 0)
	a.refreshVisibleUI()
}

func (a *App) stopTestSound() {
	if !a.testingSound {
		return
	}
	procKillTimer.Call(a.hwndTray, timerTestEndID)
	a.audio.Stop()
	a.testingSound = false
	if a.hasSavedVol && a.engine.Config().RestoreVolume {
		_ = RestoreVolumeSnapshot(a.savedVol)
	}
	a.hasSavedVol = false
	a.refreshVisibleUI()
}

func (a *App) updateUIRefreshTimer() {
	if a.hwndTray == 0 {
		return
	}
	settingsVis := a.hwndSettings != 0 && isWindowVisible(a.hwndSettings)
	popupVis := a.hwndPopup != 0 && isWindowVisible(a.hwndPopup)
	if settingsVis || popupVis {
		procSetTimer.Call(a.hwndTray, timerUIRefreshID, 1000, 0)
	} else {
		procKillTimer.Call(a.hwndTray, timerUIRefreshID)
	}
}

func isWindowVisible(hwnd uintptr) bool {
	r, _, _ := procIsWindowVisible.Call(hwnd)
	return r != 0
}

func (a *App) showTrayMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	now := AwakeNow()
	st := a.engine.State()
	cfg := a.engine.Config()
	pw := a.engine.Power()

	statusLine := fmt.Sprintf("%s  |  %s", st.String(), pw.Summary())
	if st == StateUnpluggedCountdown {
		statusLine = fmt.Sprintf("Unplugged %s / %s  |  %s",
			FormatDurationShort(a.engine.UnpluggedElapsed(now)),
			FormatDurationShort(time.Duration(cfg.UnpluggedThresholdSec)*time.Second),
			pw.Summary(),
		)
	} else if st == StateHushed {
		statusLine = fmt.Sprintf("Hushed (%s left)  |  %s",
			FormatDurationShort(a.engine.HushRemaining(now)),
			pw.Summary(),
		)
	}

	appendMenu(hMenu, mfString|mfGrayed|mfDisabled, 0, statusLine)
	appendMenu(hMenu, mfSeparator, 0, "")
	appendMenu(hMenu, mfString, cmdOpenSettings, "Open Settings...")
	appendMenu(hMenu, mfSeparator, 0, "")

	armFlags := uintptr(mfString)
	if cfg.Armed {
		armFlags |= mfChecked
	}
	appendMenu(hMenu, armFlags, cmdToggleArmed, "Armed (Monitoring On)")

	if st == StatePausedUntilPlugged {
		appendMenu(hMenu, mfString|mfChecked, cmdPausePlugged, "Paused Until Plugged In (Click to Resume)")
	} else if st != StateDisarmed {
		appendMenu(hMenu, mfString, cmdPausePlugged, "Pause Until Plugged In (Travel Mode)")
	}

	if st == StateAlarming {
		appendMenu(hMenu, mfString, cmdHush, fmt.Sprintf("Hush / Silence (%s)", FormatDurationShort(time.Duration(cfg.HushDurationSec)*time.Second)))
	}

	testLabel := "Test Alarm Sound"
	if a.testingSound {
		testLabel = "Stop Test Sound"
	}
	appendMenu(hMenu, mfString, cmdTestSound, testLabel)

	appendMenu(hMenu, mfSeparator, 0, "")
	bootFlags := uintptr(mfString)
	if cfg.StartOnBoot {
		bootFlags |= mfChecked
	}
	appendMenu(hMenu, bootFlags, cmdToggleBoot, "Start on Windows Boot")
	appendMenu(hMenu, mfSeparator, 0, "")
	appendMenu(hMenu, mfString, cmdQuit, "Quit UnplugAlarm")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(a.hwndTray)
	cmd, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		tpmRightAlign|tpmBottomAlign|tpmRightButton|tpmReturnCmd,
		uintptr(pt.X),
		uintptr(pt.Y),
		a.hwndTray,
		0,
	)
	procPostMessageW.Call(a.hwndTray, wmNull, 0, 0)

	if cmd != 0 {
		a.handleMenuCommand(int(cmd))
	}
}

func appendMenu(hMenu, flags, id uintptr, text string) {
	if text == "" {
		procAppendMenuW.Call(hMenu, flags, id, 0)
		return
	}
	procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(utf16Ptr(text))))
}

func (a *App) handleMenuCommand(cmd int) {
	now := AwakeNow()
	power := ReadPowerStatus()
	cfg := a.engine.Config()

	switch cmd {
	case cmdOpenSettings:
		a.showSettingsWindow()

	case cmdToggleArmed:
		cfg.Armed = !cfg.Armed
		_ = SaveConfig(cfg)
		eff := a.engine.SetArmed(cfg.Armed, power, now)
		a.applyEffects(eff)

	case cmdPausePlugged:
		if a.engine.State() == StatePausedUntilPlugged {
			eff := a.engine.ResumeFromPause(power, now)
			a.applyEffects(eff)
		} else {
			eff := a.engine.PauseUntilPlugged(now)
			a.applyEffects(eff)
		}

	case cmdHush:
		eff := a.engine.Hush(now)
		a.applyEffects(eff)

	case cmdTestSound:
		a.startTestSound(cfg)

	case cmdToggleBoot:
		cfg.StartOnBoot = !cfg.StartOnBoot
		_ = SaveConfig(cfg)
		_ = SyncStartupRegistry(cfg.StartOnBoot)
		eff := a.engine.UpdateConfig(cfg, power, now)
		a.applyEffects(eff)

	case cmdQuit:
		a.stopAlarm()
		procPostQuitMessage.Call(0)
	}
}

// ---------- Alarm Popup Window (Shown ONLY while Alarm is Active) ----------

func (a *App) showAlarmPopup() {
	if a.hwndPopup == 0 {
		a.createAlarmPopup()
	}
	a.refreshAlarmPopupText()
	if a.hwndPopup != 0 {
		procShowWindow.Call(a.hwndPopup, swShow)
		procSetWindowPos.Call(a.hwndPopup, hwndTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize)
		procSetForegroundWindow.Call(a.hwndPopup)
		procUpdateWindow.Call(a.hwndPopup)
		a.updateUIRefreshTimer()
	}
}

func (a *App) hideAlarmPopup() {
	if a.hwndPopup != 0 {
		procShowWindow.Call(a.hwndPopup, swHide)
		a.updateUIRefreshTimer()
	}
}

func (a *App) createAlarmPopup() {
	w := a.sc(460)
	h := a.sc(245)
	sw, _, _ := procGetSystemMetrics.Call(smCxScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := (int(sw) - w) / 2
	y := (int(sh) - h) / 2

	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopMost,
		uintptr(unsafe.Pointer(utf16Ptr(popupClassName))),
		uintptr(unsafe.Pointer(utf16Ptr("UNPLUGGED FIRE ALARM - UnplugAlarm"))),
		wsOverlapped|wsCaption|wsSysMenu,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		0, 0, a.hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	a.hwndPopup = hwnd
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, a.icons.RedA)
	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, a.icons.RedA)

	a.ctl[idPopupTitle] = a.createChild("STATIC", "UNPLUGGED FIRE ALARM!", wsVisible|ssCenter, 0, 16, 14, 412, 30, hwnd, idPopupTitle, a.fontTitle)
	a.ctl[idPopupDetails] = a.createChild("STATIC", "", wsVisible|ssCenter, 0, 16, 50, 412, 46, hwnd, idPopupDetails, a.fontNormal)

	a.ctl[idPopupHush] = a.createChild("BUTTON", "Hush / Snooze", wsVisible|wsTabStop|bsDefPushButton, 0, 20, 108, 195, 38, hwnd, idPopupHush, a.fontBold)
	a.ctl[idPopupPause] = a.createChild("BUTTON", "Pause Until Plugged In", wsVisible|wsTabStop|bsPushButton, 0, 228, 108, 195, 38, hwnd, idPopupPause, a.fontBold)
	a.ctl[idPopupDisarm] = a.createChild("BUTTON", "Disarm (Turn Monitoring Off)", wsVisible|wsTabStop|bsPushButton, 0, 20, 156, 403, 34, hwnd, idPopupDisarm, a.fontNormal)
}

func (a *App) refreshAlarmPopupText() {
	if a.hwndPopup == 0 {
		return
	}
	now := AwakeNow()
	cfg := a.engine.Config()
	pw := a.engine.Power()
	el := a.engine.UnpluggedElapsed(now)

	var detail string
	if cfg.LowBatteryEnabled && pw.BatteryPercent >= 0 && pw.BatteryPercent <= cfg.LowBatteryPercent {
		detail = fmt.Sprintf("Battery dropped to %d%% (<= %d%%) while unplugged (%s)!\r\nPlug in your charger immediately to stop & reset the alarm.",
			pw.BatteryPercent, cfg.LowBatteryPercent, FormatDurationShort(el))
	} else {
		detail = fmt.Sprintf("Laptop has been unplugged for %s (%s).\r\nPlug in your charger immediately to stop & reset the alarm.",
			FormatDurationShort(el), pw.Summary())
	}
	setText(a.ctl[idPopupDetails], detail)
	setText(a.ctl[idPopupHush], fmt.Sprintf("Hush / Snooze (%s)", FormatDurationShort(time.Duration(cfg.HushDurationSec)*time.Second)))
}

// ---------- On-Demand Settings GUI Window ----------

func (a *App) showSettingsWindow() {
	if a.hwndSettings == 0 {
		a.createSettingsWindow()
	}
	a.loadConfigIntoSettingsUI(a.engine.Config())
	a.refreshSettingsLiveStatus()
	if a.hwndSettings != 0 {
		procShowWindow.Call(a.hwndSettings, swRestore)
		procShowWindow.Call(a.hwndSettings, swShow)
		procSetForegroundWindow.Call(a.hwndSettings)
		procUpdateWindow.Call(a.hwndSettings)
		a.updateUIRefreshTimer()
	}
}

func (a *App) hideSettingsWindow() {
	if a.hwndSettings != 0 {
		procShowWindow.Call(a.hwndSettings, swHide)
		a.updateUIRefreshTimer()
		trimWorkingSet()
	}
}

func trimWorkingSet() {
	runtime.GC()
	debug.FreeOSMemory()
	hProc, _, _ := procGetCurrentProcess.Call()
	if hProc != 0 {
		neg1 := ^uintptr(0)
		procSetProcessWorkingSetSize.Call(hProc, neg1, neg1)
	}
}

func (a *App) createChild(className, text string, style, exStyle uintptr, x, y, w, h int, parent uintptr, id int, font uintptr) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(utf16Ptr(className))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		wsChild|style,
		uintptr(a.sc(x)), uintptr(a.sc(y)), uintptr(a.sc(w)), uintptr(a.sc(h)),
		parent, uintptr(id), a.hInst, 0,
	)
	setFont(hwnd, font)
	return hwnd
}

func (a *App) createSettingsWindow() {
	w := a.sc(520)
	h := a.sc(638)
	sw, _, _ := procGetSystemMetrics.Call(smCxScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := (int(sw) - w) / 2
	y := (int(sh) - h) / 2

	hwnd, _, _ := procCreateWindowExW.Call(
		wsExControlPrnt,
		uintptr(unsafe.Pointer(utf16Ptr(settingsClassName))),
		uintptr(unsafe.Pointer(utf16Ptr("UnplugAlarm Settings"))),
		wsOverlapped|wsCaption|wsSysMenu|wsMinimizeBox,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		0, 0, a.hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	a.hwndSettings = hwnd
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, a.icons.Green)
	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, a.icons.Green)

	// Section 1: Live Status & Quick Controls
	a.createChild("BUTTON", "Live Status && Quick Controls", wsVisible|bsGroupBox, 0, 14, 10, 476, 114, hwnd, 0, a.fontBold)
	a.ctl[idLblStatus] = a.createChild("STATIC", "", wsVisible|ssLeft, 0, 26, 32, 452, 42, hwnd, idLblStatus, a.fontNormal)

	a.ctl[idBtnArmToggle] = a.createChild("BUTTON", "Disarm", wsVisible|wsTabStop|bsPushButton, 0, 26, 82, 100, 30, hwnd, idBtnArmToggle, a.fontNormal)
	a.ctl[idBtnPauseToggle] = a.createChild("BUTTON", "Pause Until Plugged", wsVisible|wsTabStop|bsPushButton, 0, 134, 82, 142, 30, hwnd, idBtnPauseToggle, a.fontNormal)
	a.ctl[idBtnHushNow] = a.createChild("BUTTON", "Hush Now", wsVisible|wsTabStop|bsPushButton, 0, 284, 82, 86, 30, hwnd, idBtnHushNow, a.fontNormal)
	a.ctl[idBtnTestToggle] = a.createChild("BUTTON", "Test Alarm", wsVisible|wsTabStop|bsPushButton, 0, 378, 82, 100, 30, hwnd, idBtnTestToggle, a.fontNormal)

	// Section 2: Timing, Countdowns & Low Battery Trigger
	a.createChild("BUTTON", "Timing && Triggers (Counts Awake Time Only)", wsVisible|bsGroupBox, 0, 14, 132, 476, 154, hwnd, 0, a.fontBold)

	a.createChild("STATIC", "Check power status every:", wsVisible|ssLeft, 0, 28, 158, 220, 20, hwnd, 0, a.fontNormal)
	a.ctl[idEditCheckMin] = a.createChild("EDIT", "5", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 260, 155, 58, 24, hwnd, idEditCheckMin, a.fontNormal)
	a.createChild("STATIC", "min", wsVisible|ssLeft, 0, 324, 158, 30, 20, hwnd, 0, a.fontNormal)
	a.ctl[idEditCheckSec] = a.createChild("EDIT", "0", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 360, 155, 58, 24, hwnd, idEditCheckSec, a.fontNormal)
	a.createChild("STATIC", "sec", wsVisible|ssLeft, 0, 424, 158, 30, 20, hwnd, 0, a.fontNormal)

	a.createChild("STATIC", "Trigger alarm after unplugged:", wsVisible|ssLeft, 0, 28, 188, 220, 20, hwnd, 0, a.fontNormal)
	a.ctl[idEditThreshMin] = a.createChild("EDIT", "15", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 260, 185, 58, 24, hwnd, idEditThreshMin, a.fontNormal)
	a.createChild("STATIC", "min", wsVisible|ssLeft, 0, 324, 188, 30, 20, hwnd, 0, a.fontNormal)
	a.ctl[idEditThreshSec] = a.createChild("EDIT", "0", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 360, 185, 58, 24, hwnd, idEditThreshSec, a.fontNormal)
	a.createChild("STATIC", "sec", wsVisible|ssLeft, 0, 424, 188, 30, 20, hwnd, 0, a.fontNormal)

	a.createChild("STATIC", "Hush / Snooze duration:", wsVisible|ssLeft, 0, 28, 218, 220, 20, hwnd, 0, a.fontNormal)
	a.ctl[idEditHushMin] = a.createChild("EDIT", "10", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 260, 215, 58, 24, hwnd, idEditHushMin, a.fontNormal)
	a.createChild("STATIC", "min", wsVisible|ssLeft, 0, 324, 218, 30, 20, hwnd, 0, a.fontNormal)
	a.ctl[idEditHushSec] = a.createChild("EDIT", "0", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 360, 215, 58, 24, hwnd, idEditHushSec, a.fontNormal)
	a.createChild("STATIC", "sec", wsVisible|ssLeft, 0, 424, 218, 30, 20, hwnd, 0, a.fontNormal)

	a.ctl[idChkLowBattery] = a.createChild("BUTTON", "Also trigger if unplugged && battery <=", wsVisible|wsTabStop|bsAutoCheckBox, 0, 28, 250, 252, 22, hwnd, idChkLowBattery, a.fontNormal)
	a.ctl[idEditLowBatPct] = a.createChild("EDIT", "20", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 288, 248, 52, 24, hwnd, idEditLowBatPct, a.fontNormal)
	a.createChild("STATIC", "%", wsVisible|ssLeft, 0, 346, 251, 20, 20, hwnd, 0, a.fontNormal)

	// Section 3: Alarm Sound & Audio Output
	a.createChild("BUTTON", "Alarm Sound && Speaker Output", wsVisible|bsGroupBox, 0, 14, 294, 476, 132, hwnd, 0, a.fontBold)

	a.createChild("STATIC", "Alarm sound:", wsVisible|ssLeft, 0, 28, 321, 100, 20, hwnd, 0, a.fontNormal)
	combo := a.createChild("COMBOBOX", "", wsVisible|wsTabStop|cbsDropDownList, 0, 136, 317, 336, 160, hwnd, idComboProfile, a.fontNormal)
	for _, p := range soundProfiles {
		procSendMessageW.Call(combo, cbAddString, 0, uintptr(unsafe.Pointer(utf16Ptr(p.Label))))
	}
	a.ctl[idComboProfile] = combo

	a.createChild("STATIC", "Audio output:", wsVisible|ssLeft, 0, 28, 355, 100, 20, hwnd, 0, a.fontNormal)
	a.ctl[idComboAudioOut] = a.createChild("COMBOBOX", "", wsVisible|wsTabStop|cbsDropDownList, 0, 136, 351, 336, 200, hwnd, idComboAudioOut, a.fontNormal)

	a.createChild("STATIC", "Custom .wav:", wsVisible|ssLeft, 0, 28, 389, 100, 20, hwnd, 0, a.fontNormal)
	a.ctl[idEditCustomWAV] = a.createChild("EDIT", "", wsVisible|wsTabStop|wsBorder, wsExClientEdge, 136, 386, 250, 24, hwnd, idEditCustomWAV, a.fontNormal)
	a.ctl[idBtnBrowseWAV] = a.createChild("BUTTON", "Browse...", wsVisible|wsTabStop|bsPushButton, 0, 394, 385, 78, 26, hwnd, idBtnBrowseWAV, a.fontNormal)

	// Section 4: Volume & Startup
	a.createChild("BUTTON", "Volume Override && Startup", wsVisible|bsGroupBox, 0, 14, 434, 476, 112, hwnd, 0, a.fontBold)

	a.ctl[idChkForceVol] = a.createChild("BUTTON", "Auto-unmute and force volume to:", wsVisible|wsTabStop|bsAutoCheckBox, 0, 28, 458, 238, 22, hwnd, idChkForceVol, a.fontNormal)
	a.ctl[idEditVolPct] = a.createChild("EDIT", "100", wsVisible|wsTabStop|wsBorder|esNumber|esRight, wsExClientEdge, 272, 456, 56, 24, hwnd, idEditVolPct, a.fontNormal)
	a.createChild("STATIC", "%", wsVisible|ssLeft, 0, 334, 459, 20, 20, hwnd, 0, a.fontNormal)

	a.ctl[idChkRestoreVol] = a.createChild("BUTTON", "Restore previous volume && mute state after alarm stops", wsVisible|wsTabStop|bsAutoCheckBox, 0, 28, 486, 430, 22, hwnd, idChkRestoreVol, a.fontNormal)
	a.ctl[idChkStartBoot] = a.createChild("BUTTON", "Start automatically on Windows boot", wsVisible|wsTabStop|bsAutoCheckBox, 0, 28, 512, 236, 22, hwnd, idChkStartBoot, a.fontNormal)
	a.ctl[idChkArmed] = a.createChild("BUTTON", "Armed (enable monitoring)", wsVisible|wsTabStop|bsAutoCheckBox, 0, 272, 512, 200, 22, hwnd, idChkArmed, a.fontNormal)

	// Footer Buttons
	a.ctl[idBtnResetDef] = a.createChild("BUTTON", "Reset Defaults", wsVisible|wsTabStop|bsPushButton, 0, 14, 556, 118, 32, hwnd, idBtnResetDef, a.fontNormal)
	a.ctl[idBtnApply] = a.createChild("BUTTON", "Apply", wsVisible|wsTabStop|bsPushButton, 0, 274, 556, 98, 32, hwnd, idBtnApply, a.fontNormal)
	a.ctl[idBtnSaveClose] = a.createChild("BUTTON", "Save && Close", wsVisible|wsTabStop|bsDefPushButton, 0, 380, 556, 110, 32, hwnd, idBtnSaveClose, a.fontBold)
}

func (a *App) loadConfigIntoSettingsUI(cfg Config) {
	if a.hwndSettings == 0 {
		return
	}
	setText(a.ctl[idEditCheckMin], strconv.Itoa(cfg.CheckIntervalSec/60))
	setText(a.ctl[idEditCheckSec], strconv.Itoa(cfg.CheckIntervalSec%60))
	setText(a.ctl[idEditThreshMin], strconv.Itoa(cfg.UnpluggedThresholdSec/60))
	setText(a.ctl[idEditThreshSec], strconv.Itoa(cfg.UnpluggedThresholdSec%60))
	setText(a.ctl[idEditHushMin], strconv.Itoa(cfg.HushDurationSec/60))
	setText(a.ctl[idEditHushSec], strconv.Itoa(cfg.HushDurationSec%60))
	setCheck(a.ctl[idChkLowBattery], cfg.LowBatteryEnabled)
	setText(a.ctl[idEditLowBatPct], strconv.Itoa(cfg.LowBatteryPercent))

	selIdx := 0
	for i, p := range soundProfiles {
		if p.ID == cfg.SoundProfile {
			selIdx = i
			break
		}
	}
	procSendMessageW.Call(a.ctl[idComboProfile], cbSetCurSel, uintptr(selIdx), 0)

	// Populate live audio output devices every time Settings loads.
	comboOut := a.ctl[idComboAudioOut]
	procSendMessageW.Call(comboOut, cbResetContent, 0, 0)
	a.audioChoices = nil

	_, detectedBuiltin := ResolveAudioOutput(AudioOutputBuiltin)
	builtinLabel := "Built-in Windows Speakers (Auto)"
	if detectedBuiltin != "" {
		builtinLabel = fmt.Sprintf("Built-in Speakers (Auto: %s)", detectedBuiltin)
	}
	a.audioChoices = append(a.audioChoices, AudioOutputBuiltin)
	procSendMessageW.Call(comboOut, cbAddString, 0, uintptr(unsafe.Pointer(utf16Ptr(builtinLabel))))

	a.audioChoices = append(a.audioChoices, AudioOutputDefault)
	procSendMessageW.Call(comboOut, cbAddString, 0, uintptr(unsafe.Pointer(utf16Ptr("Windows Default Output (Follows Headphones)"))))

	for _, dev := range ListAudioOutputDevices() {
		a.audioChoices = append(a.audioChoices, dev.Name)
		procSendMessageW.Call(comboOut, cbAddString, 0, uintptr(unsafe.Pointer(utf16Ptr(dev.Name))))
	}

	outIdx := 0
	for i, val := range a.audioChoices {
		if val == cfg.AudioOutput || (i >= 2 && matchesEndpointName(val, cfg.AudioOutput)) {
			outIdx = i
			break
		}
	}
	procSendMessageW.Call(comboOut, cbSetCurSel, uintptr(outIdx), 0)

	setText(a.ctl[idEditCustomWAV], cfg.CustomWAVPath)

	setCheck(a.ctl[idChkForceVol], cfg.ForceVolume)
	setText(a.ctl[idEditVolPct], strconv.Itoa(cfg.AlarmVolumePercent))
	setCheck(a.ctl[idChkRestoreVol], cfg.RestoreVolume)
	setCheck(a.ctl[idChkStartBoot], cfg.StartOnBoot)
	setCheck(a.ctl[idChkArmed], cfg.Armed)
}

func parseNonNegInt(hwnd uintptr, fallback int) int {
	s := strings.TrimSpace(getText(hwnd))
	if s == "" {
		return 0
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return fallback
	}
	return v
}

func (a *App) readConfigFromSettingsUI() Config {
	cfg := a.engine.Config()
	cfg.CheckIntervalSec = parseNonNegInt(a.ctl[idEditCheckMin], 5)*60 + parseNonNegInt(a.ctl[idEditCheckSec], 0)
	cfg.UnpluggedThresholdSec = parseNonNegInt(a.ctl[idEditThreshMin], 15)*60 + parseNonNegInt(a.ctl[idEditThreshSec], 0)
	cfg.HushDurationSec = parseNonNegInt(a.ctl[idEditHushMin], 10)*60 + parseNonNegInt(a.ctl[idEditHushSec], 0)
	cfg.LowBatteryEnabled = isChecked(a.ctl[idChkLowBattery])
	cfg.LowBatteryPercent = parseNonNegInt(a.ctl[idEditLowBatPct], 20)

	sel, _, _ := procSendMessageW.Call(a.ctl[idComboProfile], cbGetCurSel, 0, 0)
	idx := int(int32(sel))
	if idx >= 0 && idx < len(soundProfiles) {
		cfg.SoundProfile = soundProfiles[idx].ID
	}
	selOut, _, _ := procSendMessageW.Call(a.ctl[idComboAudioOut], cbGetCurSel, 0, 0)
	outIdx := int(int32(selOut))
	if outIdx >= 0 && outIdx < len(a.audioChoices) {
		cfg.AudioOutput = a.audioChoices[outIdx]
	}
	cfg.CustomWAVPath = strings.TrimSpace(getText(a.ctl[idEditCustomWAV]))

	cfg.ForceVolume = isChecked(a.ctl[idChkForceVol])
	cfg.AlarmVolumePercent = parseNonNegInt(a.ctl[idEditVolPct], 100)
	cfg.RestoreVolume = isChecked(a.ctl[idChkRestoreVol])
	cfg.StartOnBoot = isChecked(a.ctl[idChkStartBoot])
	cfg.Armed = isChecked(a.ctl[idChkArmed])
	cfg.Normalize()
	return cfg
}

func (a *App) refreshSettingsLiveStatus() {
	if a.hwndSettings == 0 {
		return
	}
	now := AwakeNow()
	st := a.engine.State()
	cfg := a.engine.Config()
	pw := ReadPowerStatus()

	line1 := fmt.Sprintf("State: %s   |   Power: %s", st.String(), pw.Summary())
	var line2 string
	switch st {
	case StateDisarmed:
		line2 = "Monitoring is turned off. Click Arm to resume."
	case StateArmedPlugged:
		line2 = fmt.Sprintf("Next check in %s   |   Threshold: %s",
			FormatDurationShort(a.engine.NextCheckRemaining(now)),
			FormatDurationShort(time.Duration(cfg.UnpluggedThresholdSec)*time.Second))
	case StateUnpluggedCountdown:
		el := a.engine.UnpluggedElapsed(now)
		th := time.Duration(cfg.UnpluggedThresholdSec) * time.Second
		line2 = fmt.Sprintf("Unplugged (awake): %s / %s   |   Next check in %s",
			FormatDurationShort(el), FormatDurationShort(th), FormatDurationShort(a.engine.NextCheckRemaining(now)))
	case StateAlarming:
		el := a.engine.UnpluggedElapsed(now)
		line2 = fmt.Sprintf("ALARMING! Unplugged for %s — plug in, Hush, or Pause.", FormatDurationShort(el))
	case StateHushed:
		line2 = fmt.Sprintf("Silenced for %s — will re-alarm if still unplugged.",
			FormatDurationShort(a.engine.HushRemaining(now)))
	case StatePausedUntilPlugged:
		if !a.engine.pausedSeenUnplugged {
			line2 = "Travel Mode ready — unplug to leave; auto-rearms when plugged back in."
		} else {
			line2 = "Travel Mode active — will auto-rearm when charger is plugged back in."
		}
	}

	setText(a.ctl[idLblStatus], line1+"\r\n"+line2)

	if cfg.Armed {
		setText(a.ctl[idBtnArmToggle], "Disarm")
	} else {
		setText(a.ctl[idBtnArmToggle], "Arm")
	}
	setCheck(a.ctl[idChkArmed], cfg.Armed)

	if st == StatePausedUntilPlugged {
		setText(a.ctl[idBtnPauseToggle], "Resume Monitoring")
	} else {
		setText(a.ctl[idBtnPauseToggle], "Pause Until Plugged")
	}
	procEnableWindow.Call(a.ctl[idBtnPauseToggle], boolToUintptr(st != StateDisarmed))
	procEnableWindow.Call(a.ctl[idBtnHushNow], boolToUintptr(st == StateAlarming))

	if a.testingSound {
		setText(a.ctl[idBtnTestToggle], "Stop Test")
	} else {
		setText(a.ctl[idBtnTestToggle], "Test Alarm")
	}
	procEnableWindow.Call(a.ctl[idBtnTestToggle], boolToUintptr(st != StateAlarming))
}

func (a *App) refreshVisibleUI() {
	if a.hwndSettings != 0 && isWindowVisible(a.hwndSettings) {
		a.refreshSettingsLiveStatus()
	}
	if a.hwndPopup != 0 && isWindowVisible(a.hwndPopup) {
		a.refreshAlarmPopupText()
	}
}

func boolToUintptr(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

// ---------- Window Procedures ----------

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	app := globalApp
	if app == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	if msg != 0 && msg == app.msgTaskbarCreated {
		app.addTrayIcon()
		return 0
	}
	if msg != 0 && msg == app.msgOpenSettings {
		app.showSettingsWindow()
		return 0
	}

	switch msg {
	case wmTrayIcon:
		switch uint32(lParam) {
		case wmRButtonUp:
			app.showTrayMenu()
		case wmLButtonDblClk:
			app.showSettingsWindow()
		}
		return 0

	case wmPowerBroadcast:
		switch wParam {
		case pbtApmSuspend:
			app.engine.OnSuspend()
		case pbtApmResumeSuspend, pbtApmResumeAutomatic:
			eff := app.engine.OnResume(ReadPowerStatus(), AwakeNow())
			app.applyEffects(eff)
		case pbtApmPowerStatusChange:
			eff := app.engine.Evaluate(ReadPowerStatus(), AwakeNow())
			app.applyEffects(eff)
		}
		return 1

	case wmTimer:
		switch wParam {
		case timerPollID:
			eff := app.engine.Evaluate(ReadPowerStatus(), AwakeNow())
			app.applyEffects(eff)
		case timerFlashID:
			app.flashToggle = !app.flashToggle
			app.updateTrayIcon()
		case timerUIRefreshID:
			app.refreshVisibleUI()
		case timerTestEndID:
			app.stopTestSound()
		}
		return 0

	case wmDestroy:
		app.removeTrayIcon()
		procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func settingsWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	app := globalApp
	if app == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmCtlColorStatic, wmCtlColorBtn:
		procSetBkMode.Call(wParam, transparentBk)
		return app.brushBg

	case wmCommand:
		id := int(wParam & 0xFFFF)
		now := AwakeNow()
		power := ReadPowerStatus()

		switch id {
		case idBtnArmToggle:
			cfg := app.engine.Config()
			cfg.Armed = !cfg.Armed
			_ = SaveConfig(cfg)
			eff := app.engine.SetArmed(cfg.Armed, power, now)
			app.applyEffects(eff)
			return 0

		case idBtnPauseToggle:
			if app.engine.State() == StatePausedUntilPlugged {
				eff := app.engine.ResumeFromPause(power, now)
				app.applyEffects(eff)
			} else {
				eff := app.engine.PauseUntilPlugged(now)
				app.applyEffects(eff)
			}
			return 0

		case idBtnHushNow:
			eff := app.engine.Hush(now)
			app.applyEffects(eff)
			return 0

		case idBtnBrowseWAV:
			if path, ok := browseWAVFile(hwnd); ok {
				setText(app.ctl[idEditCustomWAV], path)
				// Automatically switch profile dropdown to Custom .wav Audio File.
				for i, p := range soundProfiles {
					if p.ID == SoundCustomWAV {
						procSendMessageW.Call(app.ctl[idComboProfile], cbSetCurSel, uintptr(i), 0)
						break
					}
				}
			}
			return 0

		case idBtnTestToggle:
			previewCfg := app.readConfigFromSettingsUI()
			app.startTestSound(previewCfg)
			return 0

		case idBtnResetDef:
			def := DefaultConfig()
			app.loadConfigIntoSettingsUI(def)
			return 0

		case idBtnApply, idBtnSaveClose:
			cfg := app.readConfigFromSettingsUI()
			_ = SaveConfig(cfg)
			_ = SyncStartupRegistry(cfg.StartOnBoot)
			eff := app.engine.UpdateConfig(cfg, power, now)
			app.loadConfigIntoSettingsUI(cfg)
			app.applyEffects(eff)
			if id == idBtnSaveClose {
				app.hideSettingsWindow()
			}
			return 0
		}

	case wmClose:
		// Hide back to system tray instead of quitting the app!
		app.hideSettingsWindow()
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func popupWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	app := globalApp
	if app == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmCtlColorStatic:
		procSetBkMode.Call(wParam, transparentBk)
		if lParam == app.ctl[idPopupTitle] {
			procSetTextColor.Call(wParam, rgb(255, 92, 92))
		} else {
			procSetTextColor.Call(wParam, rgb(245, 245, 245))
		}
		return app.brushPopup

	case wmCommand:
		id := int(wParam & 0xFFFF)
		now := AwakeNow()
		power := ReadPowerStatus()

		switch id {
		case idPopupHush:
			eff := app.engine.Hush(now)
			app.applyEffects(eff)
			return 0

		case idPopupPause:
			eff := app.engine.PauseUntilPlugged(now)
			app.applyEffects(eff)
			return 0

		case idPopupDisarm:
			cfg := app.engine.Config()
			cfg.Armed = false
			_ = SaveConfig(cfg)
			eff := app.engine.SetArmed(false, power, now)
			app.applyEffects(eff)
			return 0
		}

	case wmClose:
		// Closing the alert popup acts as Hush so the user isn't permanently unprotected by mistake.
		eff := app.engine.Hush(AwakeNow())
		app.applyEffects(eff)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}
