package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var (
	modAdvapi32          = syscall.NewLazyDLL("advapi32.dll")
	procRegCreateKeyExW  = modAdvapi32.NewProc("RegCreateKeyExW")
	procRegSetValueExW   = modAdvapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW  = modAdvapi32.NewProc("RegDeleteValueW")
	procRegCloseKey      = modAdvapi32.NewProc("RegCloseKey")
	procRegOpenKeyExW    = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = modAdvapi32.NewProc("RegQueryValueExW")
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyRead         = 0x20019
	keySetValue     = 0x0002
	regSZ           = 1
	startupRunKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	startupValName  = "UnplugAlarm"
)

func SyncStartupRegistry(enable bool) error {
	keyPath, err := syscall.UTF16PtrFromString(startupRunKey)
	if err != nil {
		return err
	}
	valName, err := syscall.UTF16PtrFromString(startupValName)
	if err != nil {
		return err
	}

	var hKey uintptr
	r, _, _ := procRegCreateKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(keyPath)),
		0,
		0,
		0,
		keySetValue,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		0,
	)
	if r != 0 {
		return fmt.Errorf("RegCreateKeyExW failed: %d", r)
	}
	defer procRegCloseKey.Call(hKey)

	if !enable {
		r, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
		// ERROR_FILE_NOT_FOUND (2) is fine when removing.
		if r != 0 && r != 2 {
			return fmt.Errorf("RegDeleteValueW failed: %d", r)
		}
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := `"` + exePath + `"`
	data, err := syscall.UTF16FromString(quoted)
	if err != nil {
		return err
	}
	r, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)*2),
	)
	if r != 0 {
		return fmt.Errorf("RegSetValueExW failed: %d", r)
	}
	return nil
}

func IsStartupRegistered() bool {
	keyPath, err := syscall.UTF16PtrFromString(startupRunKey)
	if err != nil {
		return false
	}
	valName, err := syscall.UTF16PtrFromString(startupValName)
	if err != nil {
		return false
	}

	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(keyPath)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	var typ, size uint32
	r, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	return r == 0 && size > 0
}
