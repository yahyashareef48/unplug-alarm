package main

import (
	"math"
	"syscall"
	"unsafe"
)

var (
	modGdi32              = syscall.NewLazyDLL("gdi32.dll")
	procCreateDIBSection  = modGdi32.NewProc("CreateDIBSection")
	procCreateBitmap      = modGdi32.NewProc("CreateBitmap")
	procDeleteObject      = modGdi32.NewProc("DeleteObject")
	procCreateFontW       = modGdi32.NewProc("CreateFontW")
	procCreateSolidBrush  = modGdi32.NewProc("CreateSolidBrush")
	procSetBkMode         = modGdi32.NewProc("SetBkMode")
	procSetTextColor      = modGdi32.NewProc("SetTextColor")
)

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type IconSet struct {
	Green    uintptr
	Amber    uintptr
	RedA     uintptr
	RedB     uintptr
	Orange   uintptr
	Blue     uintptr
	Gray     uintptr
}

func CreateIconSet() *IconSet {
	return &IconSet{
		Green:  makeBadgeIcon(0x22, 0xC5, 0x5E, 0xFF, 0xFF, 0xFF), // Armed & Plugged
		Amber:  makeBadgeIcon(0xF5, 0x9E, 0x0B, 0x1F, 0x29, 0x37), // Unplugged Countdown
		RedA:   makeBadgeIcon(0xEF, 0x44, 0x44, 0xFF, 0xFF, 0xFF), // Alarm Flash Bright
		RedB:   makeBadgeIcon(0x7F, 0x1D, 0x1D, 0xFE, 0xCA, 0xCA), // Alarm Flash Dark
		Orange: makeBadgeIcon(0xEA, 0x58, 0x0C, 0xFF, 0xFF, 0xFF), // Hushed
		Blue:   makeBadgeIcon(0x3B, 0x82, 0xF6, 0xFF, 0xFF, 0xFF), // Paused Until Plugged In
		Gray:   makeBadgeIcon(0x6B, 0x72, 0x80, 0xE5, 0xE7, 0xEB), // Disarmed
	}
}

func (s *IconSet) Destroy() {
	if s == nil {
		return
	}
	for _, h := range []uintptr{s.Green, s.Amber, s.RedA, s.RedB, s.Orange, s.Blue, s.Gray} {
		if h != 0 {
			procDestroyIcon.Call(h)
		}
	}
}

// makeBadgeIcon renders a crisp 32x32 RGBA circular badge with a bold lightning bolt glyph.
func makeBadgeIcon(r, g, b, gr, gg, gb byte) uintptr {
	const size = 32
	bmi := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       size,
		BiHeight:      -size, // Top-down DIB
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: 0, // BI_RGB
	}

	var bitsPtr unsafe.Pointer
	hColor, _, _ := procCreateDIBSection.Call(
		0,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if hColor == 0 || bitsPtr == nil {
		return 0
	}
	defer procDeleteObject.Call(hColor)

	pixels := unsafe.Slice((*byte)(bitsPtr), size*size*4)

	cx, cy := 15.5, 15.5
	outerR := 14.5
	innerR := 12.2

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)

			idx := (y*size + x) * 4
			if dist > outerR {
				continue
			}

			// Anti-aliased outer edge.
			alpha := 1.0
			if dist > outerR-1.2 {
				alpha = (outerR - dist) / 1.2
			}
			if alpha < 0 {
				alpha = 0
			}

			pr, pg, pb := r, g, b
			// Subtle darker rim for definition on both light & dark taskbars.
			if dist > innerR {
				pr = byte(float64(r) * 0.72)
				pg = byte(float64(g) * 0.72)
				pb = byte(float64(b) * 0.72)
			}

			// Crisp lightning bolt glyph in the center.
			if isBoltPixel(float64(x), float64(y)) {
				pr, pg, pb = gr, gg, gb
			}

			a := byte(math.Round(alpha * 255.0))
			// Premultiplied BGRA for Windows alpha icons.
			pixels[idx+0] = byte(uint16(pb) * uint16(a) / 255)
			pixels[idx+1] = byte(uint16(pg) * uint16(a) / 255)
			pixels[idx+2] = byte(uint16(pr) * uint16(a) / 255)
			pixels[idx+3] = a
		}
	}

	hMask, _, _ := procCreateBitmap.Call(size, size, 1, 1, 0)
	if hMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hMask)

	ii := iconInfo{
		FIcon:    1,
		HbmMask:  hMask,
		HbmColor: hColor,
	}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return hIcon
}

func isBoltPixel(x, y float64) bool {
	// Upper triangle/parallelogram of bolt: y in [6..17]
	if y >= 6 && y <= 17 {
		// Slants left from top-right (18,6) down to (10,17)
		left := 18.0 - (y-6.0)*0.72
		right := left + 5.2
		if y >= 14.5 {
			right = 21.5
		}
		if x >= left && x <= right {
			return true
		}
	}
	// Lower half of bolt: y in [15..26]
	if y >= 15 && y <= 26 {
		// Slants left from (21,15) down to (13,26)
		right := 21.5 - (y-15.0)*0.75
		left := right - 5.2
		if y <= 17.5 {
			left = 10.5
		}
		if x >= left && x <= right {
			return true
		}
	}
	return false
}
