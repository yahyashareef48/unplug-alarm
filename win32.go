package main

import (
	"syscall"
	"unsafe"
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modComdlg32 = syscall.NewLazyDLL("comdlg32.dll")

	procGetOpenFileNameW          = modComdlg32.NewProc("GetOpenFileNameW")

	procRegisterClassExW          = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW           = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow             = modUser32.NewProc("DestroyWindow")
	procShowWindow                = modUser32.NewProc("ShowWindow")
	procUpdateWindow              = modUser32.NewProc("UpdateWindow")
	procSetForegroundWindow       = modUser32.NewProc("SetForegroundWindow")
	procGetMessageW               = modUser32.NewProc("GetMessageW")
	procTranslateMessage          = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW          = modUser32.NewProc("DispatchMessageW")
	procDefWindowProcW            = modUser32.NewProc("DefWindowProcW")
	procPostQuitMessage           = modUser32.NewProc("PostQuitMessage")
	procPostMessageW              = modUser32.NewProc("PostMessageW")
	procSendMessageW              = modUser32.NewProc("SendMessageW")
	procSetTimer                  = modUser32.NewProc("SetTimer")
	procKillTimer                 = modUser32.NewProc("KillTimer")
	procCreatePopupMenu           = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW               = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenuEx          = modUser32.NewProc("TrackPopupMenuEx")
	procDestroyMenu               = modUser32.NewProc("DestroyMenu")
	procGetCursorPos              = modUser32.NewProc("GetCursorPos")
	procLoadCursorW               = modUser32.NewProc("LoadCursorW")
	procCreateIconIndirect        = modUser32.NewProc("CreateIconIndirect")
	procDestroyIcon               = modUser32.NewProc("DestroyIcon")
	procGetSystemMetrics          = modUser32.NewProc("GetSystemMetrics")
	procSetWindowTextW            = modUser32.NewProc("SetWindowTextW")
	procGetWindowTextW            = modUser32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW      = modUser32.NewProc("GetWindowTextLengthW")
	procEnableWindow              = modUser32.NewProc("EnableWindow")
	procIsWindowVisible           = modUser32.NewProc("IsWindowVisible")
	procSetWindowPos              = modUser32.NewProc("SetWindowPos")
	procRegisterWindowMessageW    = modUser32.NewProc("RegisterWindowMessageW")
	procFindWindowW               = modUser32.NewProc("FindWindowW")
	procMessageBoxW               = modUser32.NewProc("MessageBoxW")
	procSetProcessDpiAwarenessCtx = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware        = modUser32.NewProc("SetProcessDPIAware")
	procGetDpiForSystem           = modUser32.NewProc("GetDpiForSystem")
	procGetModuleHandleW          = modKernel32.NewProc("GetModuleHandleW")
	procGetCurrentProcess         = modKernel32.NewProc("GetCurrentProcess")
	procSetProcessWorkingSetSize  = modKernel32.NewProc("SetProcessWorkingSetSize")
	procShellNotifyIconW          = modShell32.NewProc("Shell_NotifyIconW")
)

const (
	wmNull           = 0x0000
	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmSetFont        = 0x0030
	wmSetIcon        = 0x0080
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmCtlColorEdit   = 0x0133
	wmCtlColorBtn    = 0x0135
	wmCtlColorStatic = 0x0138
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmPowerBroadcast = 0x0218
	wmApp            = 0x8000
	wmTrayIcon       = wmApp + 1

	pbtApmSuspend           = 0x0004
	pbtApmResumeSuspend     = 0x0007
	pbtApmPowerStatusChange = 0x000A
	pbtApmResumeAutomatic   = 0x0012

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo    = 0x00000001
	niifWarning = 0x00000002
	niifError   = 0x00000003

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightAlign   = 0x0008
	tpmBottomAlign  = 0x0020
	tpmRightButton  = 0x0002
	tpmReturnCmd    = 0x0100

	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsChild       = 0x40000000
	wsVisible     = 0x10000000
	wsTabStop     = 0x00010000
	wsBorder      = 0x00800000
	wsGroup       = 0x00020000

	wsExTopMost     = 0x00000008
	wsExClientEdge  = 0x00000200
	wsExControlPrnt = 0x00010000

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	bsAutoCheckBox  = 0x00000003
	bsGroupBox      = 0x00000007

	bmGetCheck  = 0x00F0
	bmSetCheck  = 0x00F1
	bstUnchecked = 0
	bstChecked   = 1

	esNumber = 0x2000
	esRight  = 0x0002

	cbsDropDownList = 0x0003
	cbAddString     = 0x0143
	cbGetCurSel     = 0x0147
	cbResetContent  = 0x014B
	cbSetCurSel     = 0x014E

	ssLeft   = 0x0000
	ssCenter = 0x0001

	swHide    = 0
	swShow    = 5
	swRestore = 9

	smCxScreen = 0
	smCyScreen = 1

	idcArrow    = 32512
	colorWindow = 5
	colorBtnFace = 15

	swpNoSize   = 0x0001
	swpNoMove   = 0x0002
	hwndTopMost = ^uintptr(0) // (HWND)-1

	transparentBk = 1
	fwNormal      = 400
	fwSemiBold    = 600
	fwBold        = 700
	cleartypeQual = 5
	iconSmall     = 0
	iconBig       = 1

	errorAlreadyExists = 183
)

type point struct {
	X int32
	Y int32
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type msgStruct struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         guid
	HBalloonIcon     uintptr
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := len(u)
	if n > len(dst) {
		n = len(dst)
	}
	copy(dst[:n], u[:n])
	if len(dst) > 0 {
		dst[len(dst)-1] = 0
	}
}

func rgb(r, g, b byte) uintptr {
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

func enableDPIAwareness() int {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		neg4 := ^uintptr(3)
		procSetProcessDpiAwarenessCtx.Call(neg4)
	} else if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
	if procGetDpiForSystem.Find() == nil {
		dpi, _, _ := procGetDpiForSystem.Call()
		if dpi >= 96 {
			return int(dpi)
		}
	}
	return 96
}

func createUIFont(dpi, ptSize, weight int) uintptr {
	height := -int32(ptSize * dpi / 72)
	h, _, _ := procCreateFontW.Call(
		uintptr(height),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		cleartypeQual,
		0,
		uintptr(unsafe.Pointer(utf16Ptr("Segoe UI"))),
	)
	return h
}

func setText(hwnd uintptr, s string) {
	if hwnd != 0 {
		procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(s))))
	}
}

func getText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	n, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func setCheck(hwnd uintptr, checked bool) {
	if hwnd == 0 {
		return
	}
	v := uintptr(bstUnchecked)
	if checked {
		v = uintptr(bstChecked)
	}
	procSendMessageW.Call(hwnd, bmSetCheck, v, 0)
}

func isChecked(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return r == bstChecked
}

func setFont(hwnd, font uintptr) {
	if hwnd != 0 && font != 0 {
		procSendMessageW.Call(hwnd, wmSetFont, font, 1)
	}
}

func getModuleHandle() uintptr {
	h, _, _ := procGetModuleHandleW.Call(0)
	return h
}

func loadArrowCursor() uintptr {
	c, _, _ := procLoadCursorW.Call(0, idcArrow)
	return c
}

type openFileNameW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        unsafe.Pointer
	DwReserved        uint32
	FlagsEx           uint32
}

func browseWAVFile(owner uintptr) (string, bool) {
	fileBuf := make([]uint16, 1024)
	filter := append(syscall.StringToUTF16("WAV Audio Files (*.wav)"), 0)
	filter = append(filter[:len(filter)-1], syscall.StringToUTF16("*.wav")...)
	filter = append(filter, syscall.StringToUTF16("All Files (*.*)")...)
	filter = append(filter, syscall.StringToUTF16("*.*")...)
	filter = append(filter, 0)

	ofn := openFileNameW{
		LStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		HwndOwner:   owner,
		LpstrFilter: &filter[0],
		LpstrFile:   &fileBuf[0],
		NMaxFile:    uint32(len(fileBuf)),
		LpstrTitle:  utf16Ptr("Select Custom Alarm Sound (.wav)"),
		Flags:       0x00001000 | 0x00000800 | 0x00000008, // OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR
	}
	r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return "", false
	}
	return syscall.UTF16ToString(fileBuf), true
}
