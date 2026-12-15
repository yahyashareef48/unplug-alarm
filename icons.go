package main

import (
	"image"
	"image/color"
	"math"
	"syscall"
	"unsafe"
)

var (
	modGdi32             = syscall.NewLazyDLL("gdi32.dll")
	procCreateDIBSection = modGdi32.NewProc("CreateDIBSection")
	procCreateBitmap     = modGdi32.NewProc("CreateBitmap")
	procDeleteObject     = modGdi32.NewProc("DeleteObject")
	procCreateFontW      = modGdi32.NewProc("CreateFontW")
	procCreateSolidBrush = modGdi32.NewProc("CreateSolidBrush")
	procSetBkMode        = modGdi32.NewProc("SetBkMode")
	procSetTextColor     = modGdi32.NewProc("SetTextColor")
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

type IconPalette struct {
	TopR, TopG, TopB float64
	BotR, BotG, BotB float64
	RimR, RimG, RimB float64
	GlyphR, GlyphG, GlyphB float64
	WaveR, WaveG, WaveB    float64
	ShowWaves              bool
}

type IconSet struct {
	Green  uintptr
	Amber  uintptr
	RedA   uintptr
	RedB   uintptr
	Orange uintptr
	Blue   uintptr
	Gray   uintptr
}

var (
	palGreen = IconPalette{
		TopR: 52, TopG: 211, TopB: 153, // Emerald 400
		BotR: 5, BotG: 150, BotB: 105, // Emerald 600
		RimR: 110, RimG: 231, RimB: 183,
		GlyphR: 255, GlyphG: 255, GlyphB: 255,
		WaveR: 209, WaveG: 250, WaveB: 229,
		ShowWaves: false,
	}
	palAmber = IconPalette{
		TopR: 251, TopG: 191, TopB: 36, // Amber 400
		BotR: 217, BotG: 119, BotB: 6, // Amber 600
		RimR: 253, RimG: 230, RimB: 138,
		GlyphR: 255, GlyphG: 255, GlyphB: 255,
		WaveR: 254, WaveG: 243, WaveB: 199,
		ShowWaves: true,
	}
	palRedA = IconPalette{
		TopR: 255, TopG: 75, TopB: 75, // Bright Fire Red
		BotR: 185, BotG: 28, BotB: 28, // Deep Crimson
		RimR: 254, RimG: 202, RimB: 202,
		GlyphR: 255, GlyphG: 255, GlyphB: 255,
		WaveR: 254, WaveG: 240, WaveB: 138, // Bright yellow alarm arcs
		ShowWaves: true,
	}
	palRedB = IconPalette{
		TopR: 153, TopG: 27, TopB: 27, // Dark Red flash phase
		BotR: 69, BotG: 10, BotB: 10,
		RimR: 239, RimG: 68, RimB: 68,
		GlyphR: 254, GlyphG: 202, GlyphB: 202,
		WaveR: 251, WaveG: 191, WaveB: 36,
		ShowWaves: true,
	}
	palOrange = IconPalette{
		TopR: 251, TopG: 146, TopB: 60, // Orange 400
		BotR: 194, BotG: 65, BotB: 12, // Orange 700
		RimR: 253, RimG: 186, RimB: 116,
		GlyphR: 255, GlyphG: 255, GlyphB: 255,
		WaveR: 255, WaveG: 237, WaveB: 213,
		ShowWaves: false,
	}
	palBlue = IconPalette{
		TopR: 56, TopG: 189, TopB: 248, // Sky 400
		BotR: 37, BotG: 99, BotB: 235, // Blue 600
		RimR: 186, RimG: 230, RimB: 253,
		GlyphR: 255, GlyphG: 255, GlyphB: 255,
		WaveR: 224, WaveG: 242, WaveB: 254,
		ShowWaves: false,
	}
	palGray = IconPalette{
		TopR: 148, TopG: 163, TopB: 184, // Slate 400
		BotR: 71, BotG: 85, BotB: 105, // Slate 600
		RimR: 203, RimG: 213, RimB: 225,
		GlyphR: 241, GlyphG: 245, GlyphB: 249,
		WaveR: 203, WaveG: 213, WaveB: 225,
		ShowWaves: false,
	}
)

func CreateIconSet() *IconSet {
	return &IconSet{
		Green:  makeIconFromPalette(palGreen, 32),
		Amber:  makeIconFromPalette(palAmber, 32),
		RedA:   makeIconFromPalette(palRedA, 32),
		RedB:   makeIconFromPalette(palRedB, 32),
		Orange: makeIconFromPalette(palOrange, 32),
		Blue:   makeIconFromPalette(palBlue, 32),
		Gray:   makeIconFromPalette(palGray, 32),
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

func renderBadgeRGBA(pal IconPalette, size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4 // 4x4 supersampling for silky-smooth anti-aliasing

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var accR, accG, accB, accA float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					// Normalized coordinates in [-1, 1]
					u := ((float64(px)+(float64(sx)+0.5)/float64(ss))/float64(size))*2.0 - 1.0
					v := ((float64(py)+(float64(sy)+0.5)/float64(ss))/float64(size))*2.0 - 1.0
					r, g, b, a := sampleIconPixel(pal, u, v)
					accR += r * a
					accG += g * a
					accB += b * a
					accA += a
				}
			}
			n := float64(ss * ss)
			a := accA / n
			if a <= 0.001 {
				continue
			}
			r := clampByte(accR / accA)
			g := clampByte(accG / accA)
			b := clampByte(accB / accA)
			img.SetNRGBA(px, py, color.NRGBA{R: r, G: g, B: b, A: clampByte(a * 255.0)})
		}
	}
	return img
}

func makeIconFromPalette(pal IconPalette, size int) uintptr {
	img := renderBadgeRGBA(pal, size)

	bmi := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(size),
		BiHeight:      -int32(size), // Top-down DIB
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
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := img.NRGBAAt(x, y)
			idx := (y*size + x) * 4
			// Premultiplied BGRA for 32-bit Windows alpha icons.
			pixels[idx+0] = byte(uint16(c.B) * uint16(c.A) / 255)
			pixels[idx+1] = byte(uint16(c.G) * uint16(c.A) / 255)
			pixels[idx+2] = byte(uint16(c.R) * uint16(c.A) / 255)
			pixels[idx+3] = c.A
		}
	}

	hMask, _, _ := procCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, 0)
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

// sampleIconPixel evaluates an anti-aliased modern Windows 11 squircle badge
// with a bold fire-alarm bell + lightning-power silhouette and alarm sound waves.
func sampleIconPixel(pal IconPalette, u, v float64) (float64, float64, float64, float64) {
	// Rounded squircle SDF: half-size 0.88, corner radius 0.34
	dBox := sdRoundedBox(u, v, 0.88, 0.88, 0.34)
	if dBox > 0.04 {
		return 0, 0, 0, 0
	}
	if dBox > 0 {
		// Soft drop shadow just outside bottom-right edge.
		sh := math.Max(0, 1.0-dBox/0.04) * 0.25
		return 0, 0, 0, sh
	}

	// Base diagonal gradient (top-left bright to bottom-right deep).
	tGrad := clamp01((u*0.35 + v*0.65 + 1.0) * 0.5)
	r := lerp(pal.TopR, pal.BotR, tGrad)
	g := lerp(pal.TopG, pal.BotG, tGrad)
	b := lerp(pal.TopB, pal.BotB, tGrad)

	// Soft top-left specular glass sheen.
	sheenDist := math.Hypot(u+0.35, v+0.55)
	sheen := math.Max(0, 1.0-sheenDist/1.05)
	sheen = sheen * sheen * 0.26
	r = lerp(r, 255, sheen)
	g = lerp(g, 255, sheen)
	b = lerp(b, 255, sheen)

	// Crisp subtle inner rim highlight along top/edges for pop on dark taskbar.
	if dBox > -0.08 {
		rimT := (dBox + 0.08) / 0.08
		r = lerp(r, pal.RimR, rimT*0.55)
		g = lerp(g, pal.RimG, rimT*0.55)
		b = lerp(b, pal.RimB, rimT*0.55)
	}

	// Subtle drop shadow under the white glyph.
	if isAlarmBellOrBolt(u-0.04, v-0.06) {
		r *= 0.62
		g *= 0.62
		b *= 0.62
	}

	// Bold fire-alarm bell silhouette with integrated power lightning cutout/bolt.
	inBell := isBellSilhouette(u, v)
	inBolt := isPowerBolt(u, v)

	if inBell {
		if inBolt {
			// Carved lightning bolt inside the bell glows with rich dark-tinted contrast.
			r = pal.BotR * 0.68
			g = pal.BotG * 0.68
			b = pal.BotB * 0.68
		} else {
			r = pal.GlyphR
			g = pal.GlyphG
			b = pal.GlyphB
		}
	}

	// Alarm sound waves flanking the bell top-left and top-right.
	if pal.ShowWaves && isAlarmWave(u, v) {
		r = pal.WaveR
		g = pal.WaveG
		b = pal.WaveB
	}

	return r, g, b, 1.0
}

func isAlarmBellOrBolt(u, v float64) bool {
	return isBellSilhouette(u, v)
}

// isBellSilhouette draws a crisp, bold classic fire-alarm bell centered at (0, 0).
func isBellSilhouette(u, v float64) bool {
	// Top mounting knob / loop
	if math.Hypot(u, v+0.54) <= 0.11 {
		return true
	}
	// Dome top (circle centered at (0, -0.14), radius 0.36)
	if v <= -0.14 && math.Hypot(u, v+0.14) <= 0.36 {
		return true
	}
	// Flared bell body from v = -0.14 down to v = 0.34
	if v > -0.14 && v <= 0.34 {
		t := (v + 0.14) / 0.48
		halfW := 0.36 + 0.16*t*t
		if math.Abs(u) <= halfW {
			return true
		}
	}
	// Rounded flared lip at bottom of bell (v in [0.27..0.41])
	if sdRoundedBox(u, v-0.34, 0.56, 0.08, 0.08) <= 0 {
		return true
	}
	// Clapper striker below bell lip
	if v >= 0.43 && math.Hypot(u, v-0.46) <= 0.14 {
		return true
	}
	return false
}

// isPowerBolt carves a sharp lightning bolt inside the bell body (unplugged/power motif).
func isPowerBolt(u, v float64) bool {
	// Upper slant of bolt: v in [-0.34..0.06]
	if v >= -0.34 && v <= 0.06 {
		t := (v + 0.34) / 0.40
		left := 0.06 - t*0.24
		right := left + 0.17
		if v >= -0.02 {
			right = 0.19
		}
		if u >= left && u <= right {
			return true
		}
	}
	// Lower slant of bolt: v in [-0.02..0.28]
	if v >= -0.02 && v <= 0.28 {
		t := (v + 0.02) / 0.30
		right := 0.19 - t*0.27
		left := right - 0.16
		if v <= 0.05 {
			left = -0.16
		}
		if u >= left && u <= right {
			return true
		}
	}
	return false
}

// isAlarmWave draws crisp symmetric ringing arcs on upper-left and upper-right of the bell.
func isAlarmWave(u, v float64) bool {
	au := math.Abs(u)
	if au < 0.46 || v > 0.06 || v < -0.58 {
		return false
	}
	d := math.Hypot(au-0.12, v+0.20)
	// Inner wave arc
	if math.Abs(d-0.52) <= 0.042 && v >= -0.46 && v <= 0.02 {
		return true
	}
	// Outer wave arc
	if math.Abs(d-0.67) <= 0.042 && v >= -0.50 && v <= 0.04 {
		return true
	}
	return false
}

func sdRoundedBox(px, py, bx, by, r float64) float64 {
	qx := math.Abs(px) - bx + r
	qy := math.Abs(py) - by + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampByte(v float64) byte {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return byte(math.Round(v))
}
