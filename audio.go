package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"os"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// Default iOS and Android alarm tones embedded directly into the standalone binary.
// See sounds/ATTRIBUTION.md for source details.

//go:embed sounds/ios_default_radar.wav
var wavIOSRadar []byte

//go:embed sounds/ios_classic_alarm.wav
var wavIOSAlarm []byte

//go:embed sounds/android_default_cesium.wav
var wavAndroidCesium []byte

var (
	modWinmm                   = syscall.NewLazyDLL("winmm.dll")
	procPlaySound              = modWinmm.NewProc("PlaySoundW")
	procWaveOutGetNumDevs      = modWinmm.NewProc("waveOutGetNumDevs")
	procWaveOutGetDevCapsW     = modWinmm.NewProc("waveOutGetDevCapsW")
	procWaveOutOpen            = modWinmm.NewProc("waveOutOpen")
	procWaveOutPrepareHeader   = modWinmm.NewProc("waveOutPrepareHeader")
	procWaveOutWrite           = modWinmm.NewProc("waveOutWrite")
	procWaveOutReset           = modWinmm.NewProc("waveOutReset")
	procWaveOutUnprepareHeader = modWinmm.NewProc("waveOutUnprepareHeader")
	procWaveOutClose           = modWinmm.NewProc("waveOutClose")
)

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndMemory    = 0x0004
	sndLoop      = 0x0008

	waveMapper   = uintptr(0xFFFFFFFF)
	whdrBeginLp  = 0x00000004
	whdrEndLp    = 0x00000008
	mmSysErrNone = 0
)

type waveOutCapsW struct {
	WMid           uint16
	WPid           uint16
	VDriverVersion uint32
	SzPname        [32]uint16
	DwFormats      uint32
	WChannels      uint16
	WReserved1     uint16
	DwSupport      uint32
}

type waveFormatEx struct {
	WFormatTag      uint16
	NChannels       uint16
	NSamplesPerSec  uint32
	NAvgBytesPerSec uint32
	NBlockAlign     uint16
	WBitsPerSample  uint16
	CbSize          uint16
}

type waveHdr struct {
	LpData          *byte
	DwBufferLength  uint32
	DwBytesRecorded uint32
	DwUser          uintptr
	DwFlags         uint32
	DwLoops         uint32
	LpNext          uintptr
	Reserved        uintptr
}

type AudioOutputDevice struct {
	ID   uint32
	Name string
}

func ListAudioOutputDevices() []AudioOutputDevice {
	n, _, _ := procWaveOutGetNumDevs.Call()
	var devs []AudioOutputDevice
	var caps waveOutCapsW
	capsSize := unsafe.Sizeof(caps)
	for i := uint32(0); i < uint32(n); i++ {
		r, _, _ := procWaveOutGetDevCapsW.Call(uintptr(i), uintptr(unsafe.Pointer(&caps)), capsSize)
		if r == mmSysErrNone {
			name := strings.TrimSpace(syscall.UTF16ToString(caps.SzPname[:]))
			if name != "" {
				devs = append(devs, AudioOutputDevice{ID: i, Name: name})
			}
		}
	}
	return devs
}

// ScoreBuiltinSpeaker ranks a Windows output device name for likelihood of being the built-in laptop speakers.
// Headphones, Bluetooth headsets, and virtual/streaming devices receive heavy negative scores.
func ScoreBuiltinSpeaker(name string) int {
	low := strings.ToLower(name)
	score := 0

	// Strongly reject headphones, headsets, earbuds, and Bluetooth devices.
	for _, bad := range []string{
		"headphone", "headset", "earphone", "earbud", "airpod", "buds",
		"hands-free", "bluetooth", "bth", "wf-", "wh-", "jbl", "bose",
	} {
		if strings.Contains(low, bad) {
			score -= 200
		}
	}

	// Reject virtual, streaming, HDMI/DisplayPort, and software audio devices.
	for _, virt := range []string{
		"steam streaming", "virtual", "vb-audio", "voicemeeter", "cable",
		"nahimic", "mirroring", "nvidia", "amd high definition", "hdmi",
		"displayport", "oculus", "meta", "remote", "microphone", "digital output",
		"spdif", "optical",
	} {
		if strings.Contains(low, virt) {
			score -= 150
		}
	}

	// Reward real speaker devices & common built-in laptop audio codecs.
	if strings.Contains(low, "speaker") || strings.Contains(low, "internal") {
		score += 50
	}
	for _, codec := range []string{
		"realtek", "conexant", "idt", "smart sound", "intel",
		"high definition audio", "senary", "cirrus", "synaptics",
		"amd audio", "qualcomm", "ess", "dolby",
	} {
		if strings.Contains(low, codec) {
			score += 40
		}
	}
	return score
}

// ResolveAudioOutput picks the target waveOut device ID and endpoint name for the given config setting.
// If fallback to Windows default is needed, returns (waveMapper, "").
func ResolveAudioOutput(audioOutput string) (uintptr, string) {
	devs := ListAudioOutputDevices()
	if audioOutput == AudioOutputDefault || len(devs) == 0 {
		return waveMapper, ""
	}

	if audioOutput == "" || audioOutput == AudioOutputBuiltin {
		bestIdx := -1
		bestScore := -10000
		for i, d := range devs {
			sc := ScoreBuiltinSpeaker(d.Name)
			if sc > bestScore {
				bestScore = sc
				bestIdx = i
			}
		}
		// Only pin to a specific speaker if it actually looks like a speaker (positive score).
		if bestIdx >= 0 && bestScore > 0 {
			return uintptr(devs[bestIdx].ID), devs[bestIdx].Name
		}
		return waveMapper, ""
	}

	// Specific user-selected device name.
	for _, d := range devs {
		if matchesEndpointName(d.Name, audioOutput) {
			return uintptr(d.ID), d.Name
		}
	}
	return waveMapper, ""
}

type AudioPlayer struct {
	mu      sync.Mutex
	active  []byte // Kept referenced while waveOut / PlaySound reads asynchronously.
	hwo     uintptr
	hdr     *waveHdr
	playing bool
	looping bool
}

func NewAudioPlayer() *AudioPlayer {
	return &AudioPlayer{}
}

func isValidWAV(data []byte) bool {
	return len(data) >= 44 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
}

func parsePCMWAV(data []byte) (waveFormatEx, []byte, bool) {
	var wfx waveFormatEx
	if !isValidWAV(data) {
		return wfx, nil, false
	}
	var gotFmt bool
	var pcm []byte
	offset := 12
	for offset+8 <= len(data) {
		chunkID := string(data[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		bodyStart := offset + 8
		if bodyStart+chunkSize > len(data) {
			chunkSize = len(data) - bodyStart
		}
		if chunkID == "fmt " && chunkSize >= 16 {
			wfx.WFormatTag = binary.LittleEndian.Uint16(data[bodyStart+0 : bodyStart+2])
			wfx.NChannels = binary.LittleEndian.Uint16(data[bodyStart+2 : bodyStart+4])
			wfx.NSamplesPerSec = binary.LittleEndian.Uint32(data[bodyStart+4 : bodyStart+8])
			wfx.NAvgBytesPerSec = binary.LittleEndian.Uint32(data[bodyStart+8 : bodyStart+12])
			wfx.NBlockAlign = binary.LittleEndian.Uint16(data[bodyStart+12 : bodyStart+14])
			wfx.WBitsPerSample = binary.LittleEndian.Uint16(data[bodyStart+14 : bodyStart+16])
			wfx.CbSize = 0
			gotFmt = (wfx.WFormatTag == 1) // Standard PCM
		} else if chunkID == "data" && chunkSize > 0 {
			pcm = data[bodyStart : bodyStart+chunkSize]
		}
		advance := chunkSize
		if advance%2 == 1 {
			advance++
		}
		offset = bodyStart + advance
	}
	return wfx, pcm, gotFmt && len(pcm) > 0
}

// GetAlarmWAV returns the embedded default alarm WAV (or validated custom WAV file).
func GetAlarmWAV(cfg Config) []byte {
	cfg.Normalize()
	switch cfg.SoundProfile {
	case SoundIOSRadar:
		return wavIOSRadar
	case SoundAndroidCesium:
		return wavAndroidCesium
	case SoundCustomWAV:
		if p := strings.TrimSpace(cfg.CustomWAVPath); p != "" {
			if data, err := os.ReadFile(p); err == nil && isValidWAV(data) {
				return data
			}
		}
		return wavIOSAlarm
	default:
		return wavIOSAlarm
	}
}

// EstimateWAVDurationMs reads the RIFF/WAVE header chunks to estimate playback duration in milliseconds.
func EstimateWAVDurationMs(data []byte) int {
	wfx, pcm, ok := parsePCMWAV(data)
	if !ok || wfx.NAvgBytesPerSec == 0 {
		return 4000
	}
	ms := int(uint64(len(pcm)) * 1000 / uint64(wfx.NAvgBytesPerSec))
	if ms < 500 {
		ms = 500
	}
	if ms > 30000 {
		ms = 30000
	}
	return ms
}

func (a *AudioPlayer) stopLocked() {
	procPlaySound.Call(0, 0, 0)
	if a.hwo != 0 {
		procWaveOutReset.Call(a.hwo)
		if a.hdr != nil {
			procWaveOutUnprepareHeader.Call(a.hwo, uintptr(unsafe.Pointer(a.hdr)), unsafe.Sizeof(*a.hdr))
			a.hdr = nil
		}
		procWaveOutClose.Call(a.hwo)
		a.hwo = 0
	}
	a.playing = false
	a.looping = false
	a.active = nil
}

func (a *AudioPlayer) playOnDeviceLocked(wav []byte, devID uintptr, loop bool) {
	a.stopLocked()

	wfx, pcm, ok := parsePCMWAV(wav)
	if ok {
		var hwo uintptr
		r, _, _ := procWaveOutOpen.Call(
			uintptr(unsafe.Pointer(&hwo)),
			devID,
			uintptr(unsafe.Pointer(&wfx)),
			0, 0, 0,
		)
		if r == mmSysErrNone && hwo != 0 {
			// Copy PCM into a dedicated pinned slice so GC keeps it alive during playback.
			pcmBuf := make([]byte, len(pcm))
			copy(pcmBuf, pcm)
			hdr := &waveHdr{
				LpData:         &pcmBuf[0],
				DwBufferLength: uint32(len(pcmBuf)),
			}
			if loop {
				hdr.DwFlags = whdrBeginLp | whdrEndLp
				hdr.DwLoops = 0xFFFFFFFF
			}
			if r, _, _ := procWaveOutPrepareHeader.Call(hwo, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr)); r == mmSysErrNone {
				if r, _, _ := procWaveOutWrite.Call(hwo, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr)); r == mmSysErrNone {
					a.active = pcmBuf
					a.hwo = hwo
					a.hdr = hdr
					a.playing = true
					a.looping = loop
					return
				}
				procWaveOutUnprepareHeader.Call(hwo, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
			}
			procWaveOutClose.Call(hwo)
		}
	}

	// Fallback to PlaySoundW if waveOutOpen fails for a non-PCM custom WAV.
	a.active = wav
	a.playing = true
	a.looping = loop
	if len(a.active) > 0 {
		flags := uintptr(sndMemory | sndAsync | sndNoDefault)
		if loop {
			flags |= sndLoop
		}
		procPlaySound.Call(uintptr(unsafe.Pointer(&a.active[0])), 0, flags)
	}
}

func (a *AudioPlayer) StartLoop(cfg Config) {
	wav := GetAlarmWAV(cfg)
	devID, _ := ResolveAudioOutput(cfg.AudioOutput)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.playOnDeviceLocked(wav, devID, true)
}

func (a *AudioPlayer) PlayOnce(cfg Config) int {
	wav := GetAlarmWAV(cfg)
	durMs := EstimateWAVDurationMs(wav)
	devID, _ := ResolveAudioOutput(cfg.AudioOutput)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.playOnDeviceLocked(wav, devID, false)
	return durMs
}

func (a *AudioPlayer) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
}

func (a *AudioPlayer) IsLooping() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.playing && a.looping
}

func (a *AudioPlayer) IsPlaying() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.playing
}
