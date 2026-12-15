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

// Studio-mastered smartphone alarm tones embedded directly into the standalone binary.
// See sounds/ATTRIBUTION.md for AOSP Apache 2.0 attribution.

//go:embed sounds/phone_radar.wav
var wavPhoneRadar []byte

//go:embed sounds/phone_digital.wav
var wavPhoneDigital []byte

//go:embed sounds/phone_pulse.wav
var wavPhonePulse []byte

//go:embed sounds/phone_chime.wav
var wavPhoneChime []byte

//go:embed sounds/phone_melody.wav
var wavPhoneMelody []byte

var (
	modWinmm      = syscall.NewLazyDLL("winmm.dll")
	procPlaySound = modWinmm.NewProc("PlaySoundW")
)

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndMemory    = 0x0004
	sndLoop      = 0x0008
)

type AudioPlayer struct {
	mu      sync.Mutex
	active  []byte // Kept referenced so GC cannot collect while PlaySoundW reads asynchronously.
	playing bool
	looping bool
}

func NewAudioPlayer() *AudioPlayer {
	return &AudioPlayer{}
}

func isValidWAV(data []byte) bool {
	return len(data) >= 44 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
}

// GetAlarmWAV returns the embedded smartphone alarm WAV (or validated custom WAV file).
func GetAlarmWAV(cfg Config) []byte {
	cfg.Normalize()
	switch cfg.SoundProfile {
	case SoundPhoneDigital:
		return wavPhoneDigital
	case SoundPhonePulse:
		return wavPhonePulse
	case SoundPhoneChime:
		return wavPhoneChime
	case SoundPhoneMelody:
		return wavPhoneMelody
	case SoundCustomWAV:
		if p := strings.TrimSpace(cfg.CustomWAVPath); p != "" {
			if data, err := os.ReadFile(p); err == nil && isValidWAV(data) {
				return data
			}
		}
		return wavPhoneRadar
	default:
		return wavPhoneRadar
	}
}

// EstimateWAVDurationMs reads the RIFF/WAVE header chunks to estimate playback duration in milliseconds.
func EstimateWAVDurationMs(data []byte) int {
	if !isValidWAV(data) {
		return 4000
	}
	var byteRate uint32
	var dataSize uint32
	offset := 12
	for offset+8 <= len(data) {
		chunkID := string(data[offset : offset+4])
		chunkSize := binary.LittleEndian.Uint32(data[offset+4 : offset+8])
		bodyStart := offset + 8
		if chunkID == "fmt " && bodyStart+16 <= len(data) {
			byteRate = binary.LittleEndian.Uint32(data[bodyStart+8 : bodyStart+12])
		} else if chunkID == "data" {
			dataSize = chunkSize
		}
		advance := int(chunkSize)
		if advance%2 == 1 {
			advance++ // RIFF chunks are word-aligned.
		}
		offset = bodyStart + advance
	}
	if byteRate == 0 || dataSize == 0 {
		return 4000
	}
	ms := int(uint64(dataSize) * 1000 / uint64(byteRate))
	if ms < 500 {
		ms = 500
	}
	if ms > 30000 {
		ms = 30000
	}
	return ms
}

func (a *AudioPlayer) StartLoop(cfg Config) {
	wav := GetAlarmWAV(cfg)
	a.mu.Lock()
	defer a.mu.Unlock()
	procPlaySound.Call(0, 0, 0)
	a.active = wav
	a.playing = true
	a.looping = true
	if len(a.active) > 0 {
		procPlaySound.Call(
			uintptr(unsafe.Pointer(&a.active[0])),
			0,
			sndMemory|sndAsync|sndLoop|sndNoDefault,
		)
	}
}

func (a *AudioPlayer) PlayOnce(cfg Config) int {
	wav := GetAlarmWAV(cfg)
	durMs := EstimateWAVDurationMs(wav)
	a.mu.Lock()
	defer a.mu.Unlock()
	procPlaySound.Call(0, 0, 0)
	a.active = wav
	a.playing = true
	a.looping = false
	if len(a.active) > 0 {
		procPlaySound.Call(
			uintptr(unsafe.Pointer(&a.active[0])),
			0,
			sndMemory|sndAsync|sndNoDefault,
		)
	}
	return durMs
}

func (a *AudioPlayer) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	procPlaySound.Call(0, 0, 0)
	a.playing = false
	a.looping = false
	a.active = nil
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
