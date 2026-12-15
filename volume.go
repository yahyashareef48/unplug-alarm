package main

import (
	"fmt"
	"math"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modOle32             = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx   = modOle32.NewProc("CoInitializeEx")
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
	procPropVariantClear = modOle32.NewProc("PropVariantClear")
)

const (
	coinitApartmentThreaded = 0x2
	clsctxAll               = 0x17
	eRender                 = 0
	eConsole                = 0
	deviceStateActive       = 0x00000001
	stgmRead                = 0x00000000
	vtLPWSTR                = 31
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type propertyKey struct {
	FmtID guid
	PID   uint32
}

type propVariant struct {
	VT         uint16
	WReserved1 uint16
	WReserved2 uint16
	WReserved3 uint16
	Val        unsafe.Pointer
	Val2       uintptr
}

var (
	clsidMMDeviceEnumerator = guid{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = guid{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioEndpointVolume = guid{0x5CDF2C82, 0x841E, 0x4546, [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}
	pkeyDeviceFriendlyName  = propertyKey{
		FmtID: guid{0xA45C254E, 0xDF1C, 0x4EFD, [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}},
		PID:   14,
	}
)

type VolumeSnapshot struct {
	Valid      bool
	TargetName string // Matched endpoint friendly name (empty = Windows default endpoint)
	Muted      bool
	Step       uint32
	StepCount  uint32
	Percent    int
}

type comObj struct {
	vtbl *[24]uintptr
}

func comRelease(obj *comObj) {
	if obj != nil && obj.vtbl != nil {
		syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	}
}

func readDeviceFriendlyName(dev *comObj) string {
	if dev == nil {
		return ""
	}
	var store *comObj
	// IMMDevice::OpenPropertyStore (vtable index 4)
	hr, _, _ := syscall.SyscallN(
		dev.vtbl[4],
		uintptr(unsafe.Pointer(dev)),
		stgmRead,
		uintptr(unsafe.Pointer(&store)),
	)
	if int32(hr) < 0 || store == nil {
		return ""
	}
	defer comRelease(store)

	var pv propVariant
	// IPropertyStore::GetValue (vtable index 5)
	hr, _, _ = syscall.SyscallN(
		store.vtbl[5],
		uintptr(unsafe.Pointer(store)),
		uintptr(unsafe.Pointer(&pkeyDeviceFriendlyName)),
		uintptr(unsafe.Pointer(&pv)),
	)
	if int32(hr) < 0 {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&pv)))

	if pv.VT == vtLPWSTR && pv.Val != nil {
		return utf16PtrToString(pv.Val)
	}
	return ""
}

func utf16PtrToString(ptr unsafe.Pointer) string {
	if ptr == nil {
		return ""
	}
	var buf []uint16
	for i := uintptr(0); i < 512; i++ {
		ch := *(*uint16)(unsafe.Add(ptr, i*2))
		if ch == 0 {
			break
		}
		buf = append(buf, ch)
	}
	return syscall.UTF16ToString(buf)
}

func matchesEndpointName(friendlyName, target string) bool {
	fn := strings.ToLower(strings.TrimSpace(friendlyName))
	tg := strings.ToLower(strings.TrimSpace(target))
	if fn == "" || tg == "" {
		return false
	}
	if fn == tg || strings.HasPrefix(fn, tg) || strings.HasPrefix(tg, fn) {
		return true
	}
	return strings.Contains(fn, tg)
}

func withAudioEndpoint(targetName string, fn func(ep *comObj, resolvedName string) error) error {
	// Safe to call even if COM is already initialized on this thread.
	procCoInitializeEx.Call(0, coinitApartmentThreaded)

	var enumObj *comObj
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
		0,
		clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&enumObj)),
	)
	if int32(hr) < 0 || enumObj == nil {
		return fmt.Errorf("CoCreateInstance(MMDeviceEnumerator) hr=0x%x", uint32(hr))
	}
	defer comRelease(enumObj)

	var devObj *comObj
	var resolvedName string

	if strings.TrimSpace(targetName) != "" {
		// Search active render endpoints for matching friendly name.
		var coll *comObj
		// IMMDeviceEnumerator::EnumAudioEndpoints (vtable index 3)
		hr, _, _ = syscall.SyscallN(
			enumObj.vtbl[3],
			uintptr(unsafe.Pointer(enumObj)),
			eRender,
			deviceStateActive,
			uintptr(unsafe.Pointer(&coll)),
		)
		if int32(hr) >= 0 && coll != nil {
			defer comRelease(coll)
			var count uint32
			// IMMDeviceCollection::GetCount (vtable index 3)
			hr, _, _ = syscall.SyscallN(coll.vtbl[3], uintptr(unsafe.Pointer(coll)), uintptr(unsafe.Pointer(&count)))
			if int32(hr) >= 0 {
				for i := uint32(0); i < count; i++ {
					var cand *comObj
					// IMMDeviceCollection::Item (vtable index 4)
					hr, _, _ = syscall.SyscallN(coll.vtbl[4], uintptr(unsafe.Pointer(coll)), uintptr(i), uintptr(unsafe.Pointer(&cand)))
					if int32(hr) < 0 || cand == nil {
						continue
					}
					name := readDeviceFriendlyName(cand)
					if matchesEndpointName(name, targetName) {
						devObj = cand
						resolvedName = name
						break
					}
					comRelease(cand)
				}
			}
		}
	}

	// Fallback to Windows default render endpoint if no specific target was requested or found.
	if devObj == nil {
		// IMMDeviceEnumerator::GetDefaultAudioEndpoint (vtable index 4)
		hr, _, _ = syscall.SyscallN(
			enumObj.vtbl[4],
			uintptr(unsafe.Pointer(enumObj)),
			eRender,
			eConsole,
			uintptr(unsafe.Pointer(&devObj)),
		)
		if int32(hr) < 0 || devObj == nil {
			return fmt.Errorf("GetDefaultAudioEndpoint hr=0x%x", uint32(hr))
		}
		resolvedName = readDeviceFriendlyName(devObj)
	}
	defer comRelease(devObj)

	// IMMDevice::Activate (vtable index 3)
	var epObj *comObj
	hr, _, _ = syscall.SyscallN(
		devObj.vtbl[3],
		uintptr(unsafe.Pointer(devObj)),
		uintptr(unsafe.Pointer(&iidIAudioEndpointVolume)),
		clsctxAll,
		0,
		uintptr(unsafe.Pointer(&epObj)),
	)
	if int32(hr) < 0 || epObj == nil {
		return fmt.Errorf("IMMDevice::Activate hr=0x%x", uint32(hr))
	}
	defer comRelease(epObj)

	return fn(epObj, resolvedName)
}

func epGetMute(ep *comObj) (bool, error) {
	var muted int32
	// IAudioEndpointVolume::GetMute (vtable index 15)
	hr, _, _ := syscall.SyscallN(ep.vtbl[15], uintptr(unsafe.Pointer(ep)), uintptr(unsafe.Pointer(&muted)))
	if int32(hr) < 0 {
		return false, fmt.Errorf("GetMute hr=0x%x", uint32(hr))
	}
	return muted != 0, nil
}

func epSetMute(ep *comObj, mute bool) error {
	var m uintptr
	if mute {
		m = 1
	}
	// IAudioEndpointVolume::SetMute (vtable index 14)
	hr, _, _ := syscall.SyscallN(ep.vtbl[14], uintptr(unsafe.Pointer(ep)), m, 0)
	if int32(hr) < 0 {
		return fmt.Errorf("SetMute hr=0x%x", uint32(hr))
	}
	return nil
}

func epGetStepInfo(ep *comObj) (uint32, uint32, error) {
	var step, count uint32
	// IAudioEndpointVolume::GetVolumeStepInfo (vtable index 16)
	hr, _, _ := syscall.SyscallN(
		ep.vtbl[16],
		uintptr(unsafe.Pointer(ep)),
		uintptr(unsafe.Pointer(&step)),
		uintptr(unsafe.Pointer(&count)),
	)
	if int32(hr) < 0 {
		return 0, 0, fmt.Errorf("GetVolumeStepInfo hr=0x%x", uint32(hr))
	}
	return step, count, nil
}

func epSetStep(ep *comObj, targetStep uint32) error {
	cur, count, err := epGetStepInfo(ep)
	if err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	maxStep := count - 1
	if targetStep > maxStep {
		targetStep = maxStep
	}
	// Use VolumeStepUp (17) and VolumeStepDown (18) — pointer-only args, 100% x64 ABI safe.
	for i := uint32(0); i < count && cur < targetStep; i++ {
		hr, _, _ := syscall.SyscallN(ep.vtbl[17], uintptr(unsafe.Pointer(ep)), 0)
		if int32(hr) < 0 {
			return fmt.Errorf("VolumeStepUp hr=0x%x", uint32(hr))
		}
		cur, _, err = epGetStepInfo(ep)
		if err != nil {
			return err
		}
	}
	for i := uint32(0); i < count && cur > targetStep; i++ {
		hr, _, _ := syscall.SyscallN(ep.vtbl[18], uintptr(unsafe.Pointer(ep)), 0)
		if int32(hr) < 0 {
			return fmt.Errorf("VolumeStepDown hr=0x%x", uint32(hr))
		}
		cur, _, err = epGetStepInfo(ep)
		if err != nil {
			return err
		}
	}
	return nil
}

func CaptureVolumeForDevice(targetName string) (VolumeSnapshot, error) {
	var snap VolumeSnapshot
	err := withAudioEndpoint(targetName, func(ep *comObj, resolvedName string) error {
		muted, err := epGetMute(ep)
		if err != nil {
			return err
		}
		step, count, err := epGetStepInfo(ep)
		if err != nil {
			return err
		}
		pct := 0
		if count > 1 {
			pct = int(math.Round(float64(step) * 100.0 / float64(count-1)))
		}
		snap = VolumeSnapshot{
			Valid:      true,
			TargetName: resolvedName,
			Muted:      muted,
			Step:       step,
			StepCount:  count,
			Percent:    pct,
		}
		return nil
	})
	return snap, err
}

func ForceAlarmVolumeForDevice(targetName string, targetPercent int) error {
	if targetPercent < 1 {
		targetPercent = 1
	}
	if targetPercent > 100 {
		targetPercent = 100
	}
	return withAudioEndpoint(targetName, func(ep *comObj, _ string) error {
		if err := epSetMute(ep, false); err != nil {
			return err
		}
		_, count, err := epGetStepInfo(ep)
		if err != nil {
			return err
		}
		if count <= 1 {
			return nil
		}
		targetStep := uint32(math.Round(float64(targetPercent) * float64(count-1) / 100.0))
		return epSetStep(ep, targetStep)
	})
}

func RestoreVolumeSnapshot(snap VolumeSnapshot) error {
	if !snap.Valid {
		return nil
	}
	return withAudioEndpoint(snap.TargetName, func(ep *comObj, _ string) error {
		if err := epSetStep(ep, snap.Step); err != nil {
			return err
		}
		return epSetMute(ep, snap.Muted)
	})
}

func CaptureVolume() (VolumeSnapshot, error) {
	return CaptureVolumeForDevice("")
}
