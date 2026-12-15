package main

import (
	"encoding/binary"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

var (
	modWinmm      = syscall.NewLazyDLL("winmm.dll")
	procPlaySound = modWinmm.NewProc("PlaySoundW")
)

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndMemory    = 0x0004
	sndLoop      = 0x0008
	sampleRate   = 44100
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

func (a *AudioPlayer) StartLoop(cfg Config) {
	wav := SynthesizeAlarmWAV(cfg)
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

func (a *AudioPlayer) PlayOnce(cfg Config) {
	wav := SynthesizeAlarmWAV(cfg)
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

func SynthesizeAlarmWAV(cfg Config) []byte {
	cfg.Normalize()

	onSamples := cfg.PulseOnMs * sampleRate / 1000
	offSamples := cfg.PulseOffMs * sampleRate / 1000
	pauseSamples := cfg.CyclePauseMs * sampleRate / 1000
	pulses := cfg.PulsesPerCycle

	totalSamples := pulses*onSamples + (pulses-1)*offSamples + pauseSamples
	if totalSamples <= 0 {
		totalSamples = sampleRate
	}

	pcm := make([]int16, totalSamples)
	pos := 0
	// Deterministic fast PRNG for subtle hardware-failure crackle.
	var rng uint32 = 0x9E3779B9

	for p := 0; p < pulses; p++ {
		for i := 0; i < onSamples && pos < totalSamples; i++ {
			t := float64(i) / float64(sampleRate)
			frac := float64(i) / float64(onSamples)

			// Smooth 4ms attack/release envelope to prevent harsh DC pops.
			env := 1.0
			ramp := sampleRate * 4 / 1000
			if ramp > 0 {
				if i < ramp {
					env = float64(i) / float64(ramp)
				} else if i > onSamples-ramp {
					env = float64(onSamples-i) / float64(ramp)
				}
			}

			var sample float64
			switch cfg.SoundProfile {
			case SoundClassicT3:
				// Classic piercing 3100 Hz piezo smoke/fire alarm + crisp harmonic.
				s1 := math.Sin(2 * math.Pi * 3100 * t)
				s2 := math.Sin(2 * math.Pi * 6200 * t)
				sample = 0.72*s1 + 0.22*s2

			case SoundFailingGlitch:
				// Failing hardware descending sawtooth siren + digital stutter + buzz.
				freq := 1550.0 - 1100.0*frac
				phase := 2 * math.Pi * freq * t
				saw := 2.0*(t*freq-math.Floor(0.5+t*freq))
				sq := 1.0
				if math.Sin(phase*2.0) < 0 {
					sq = -1.0
				}
				// Rapid 22 Hz glitch chop.
				chop := 1.0
				if math.Sin(2*math.Pi*22.0*t) < -0.55 {
					chop = 0.15
				}
				rng = rng*1664525 + 1013904223
				noise := (float64(int32(rng)) / float64(math.MaxInt32)) * 0.22
				sample = (0.48*saw + 0.30*sq + noise) * chop

			default: // SoundFireT3Failing
				// Authentic NFPA 72 T3 fire alarm piezo + dissonant failing-system screech & buzz.
				wobble := 1.0 - 0.03*math.Sin(2*math.Pi*14.0*t)
				piezoA := math.Sin(2 * math.Pi * 3100.0 * wobble * t)
				piezoB := math.Sin(2 * math.Pi * 2935.0 * wobble * t) // Dissonant beating
				subSq := 1.0
				if math.Sin(2*math.Pi*780.0*wobble*t) < 0 {
					subSq = -1.0
				}
				// Low-mid failing transformer/fan grind.
				buzzFreq := 115.0 * (1.0 - 0.08*frac)
				buzz := 2.0 * (t*buzzFreq - math.Floor(0.5+t*buzzFreq))
				rng = rng*1664525 + 1013904223
				grit := (float64(int32(rng)) / float64(math.MaxInt32)) * 0.14
				// Soft-clip to sound intensely loud and urgent without integer wraparound.
				raw := 0.50*piezoA + 0.26*piezoB + 0.22*subSq + 0.24*buzz + grit
				sample = math.Tanh(raw * 1.45)
			}

			val := sample * env * 0.94
			if val > 1.0 {
				val = 1.0
			} else if val < -1.0 {
				val = -1.0
			}
			pcm[pos] = int16(val * 32767.0)
			pos++
		}
		if p < pulses-1 {
			pos += offSamples
		}
	}

	return encodePCM16WAV(pcm, sampleRate)
}

func encodePCM16WAV(samples []int16, rate int) []byte {
	dataSize := len(samples) * 2
	buf := make([]byte, 44+dataSize)

	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(buf[22:24], 1)  // Mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(rate*2)) // Byte rate
	binary.LittleEndian.PutUint16(buf[32:34], 2)              // Block align
	binary.LittleEndian.PutUint16(buf[34:36], 16)             // Bits per sample
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))

	offset := 44
	for _, s := range samples {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], uint16(s))
		offset += 2
	}
	return buf
}
