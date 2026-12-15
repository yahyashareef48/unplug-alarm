package main

import (
	"flag"
	"runtime"
	"syscall"
	"unsafe"
)

const singleInstanceMutexName = "Local\\UnplugAlarm_SingleInstance_Mutex"

func main() {
	// Win32 message loops and COM STA require thread affinity.
	runtime.LockOSThread()

	openSettings := flag.Bool("settings", false, "Open the Settings window immediately on startup")
	flag.Parse()

	// Ensure single instance: if already running, ask existing instance to open Settings.
	mutexName := utf16Ptr(singleInstanceMutexName)
	hMutex, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(mutexName)))
	if hMutex != 0 && err == syscall.Errno(errorAlreadyExists) {
		if existing, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(utf16Ptr(trayClassName))), 0); existing != 0 {
			r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16Ptr("UnplugAlarm_OpenSettings"))))
			if r != 0 {
				procPostMessageW.Call(existing, r, 0, 0)
			}
		}
		return
	}

	cfg := LoadConfig()
	app := NewApp(cfg)
	defer app.Destroy()

	_ = app.Run(*openSettings)
}
