package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

var (
	modKernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemPowerStatus       = modKernel32.NewProc("GetSystemPowerStatus")
	procQueryUnbiasedInterruptTime = modKernel32.NewProc("QueryUnbiasedInterruptTime")
	procCreateMutexW               = modKernel32.NewProc("CreateMutexW")
)

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     int32
	BatteryFullLifeTime int32
}

type PowerStatus struct {
	OnAC           bool
	BatteryPercent int
	Valid          bool
}

func ReadPowerStatus() PowerStatus {
	var s systemPowerStatus
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s)))
	if r == 0 {
		return PowerStatus{OnAC: true, BatteryPercent: -1, Valid: false}
	}
	pct := int(s.BatteryLifePercent)
	if pct > 100 {
		pct = -1
	}
	// ACLineStatus: 0 = Offline (unplugged), 1 = Online (plugged in), 255 = Unknown.
	onAC := s.ACLineStatus != 0
	return PowerStatus{
		OnAC:           onAC,
		BatteryPercent: pct,
		Valid:          true,
	}
}

func (p PowerStatus) Summary() string {
	state := "Unplugged"
	if p.OnAC {
		state = "Plugged In"
	}
	if p.BatteryPercent >= 0 {
		return fmt.Sprintf("%s (%d%%)", state, p.BatteryPercent)
	}
	return state
}

// AwakeNow returns a monotonic duration that excludes time spent in sleep or hibernation.
func AwakeNow() time.Duration {
	var t uint64 // 100-nanosecond intervals
	r, _, _ := procQueryUnbiasedInterruptTime.Call(uintptr(unsafe.Pointer(&t)))
	if r == 0 {
		return time.Duration(time.Now().UnixNano())
	}
	return time.Duration(t) * 100 * time.Nanosecond
}
