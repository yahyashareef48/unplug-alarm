package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"strings"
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

func loadAlarmWAV(cfg Config) []byte {
	cfg.Normalize()
	if cfg.SoundProfile == SoundCustomWAV && strings.TrimSpace(cfg.CustomWAVPath) != "" {
		if data, err := os.ReadFile(strings.TrimSpace(cfg.CustomWAVPath)); err == nil && isValidWAV(data) {
			return data
		}
	}
	return SynthesizeAlarmWAV(cfg)
}

func isValidWAV(data []byte) bool {
	return len(data) >= 44 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
}

func (a *AudioPlayer) StartLoop(cfg Config) {
	wav := loadAlarmWAV(cfg)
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
	wav := loadAlarmWAV(cfg)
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

// SynthesizeAlarmWAV generates clean, warm, studio-filtered alarm audio
// with soft room ambience (no harsh 8-bit buzz or piercing shrill screech).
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

	dry := make([]float64, totalSamples)
	pos := 0

	for p := 0; p < pulses; p++ {
		for i := 0; i < onSamples && pos < totalSamples; i++ {
			t := float64(i) / float64(sampleRate)
			env := smoothPulseEnvelope(i, onSamples, sampleRate*22/1000, sampleRate*45/1000)

			var sample float64
			switch cfg.SoundProfile {
			case SoundWarmChime:
				// Warm modern two-tone chime (like an upscale cabin / hospital alert):
				// alternates clean bell notes with smooth exponential decay.
				baseFreq := 659.25 // E5
				if p%2 == 0 {
					baseFreq = 783.99 // G5
				}
				if p == pulses-1 && pulses > 1 {
					baseFreq = 587.33 // D5 soft resolution
				}
				decay := math.Exp(-4.2 * t)
				attack := smoothAttack(i, sampleRate*12/1000)
				// Warm marimba/Rhodes bell harmonic spectrum (fundamental + gentle octave + soft 3rd).
				s1 := math.Sin(2 * math.Pi * baseFreq * t)
				s2 := math.Sin(2 * math.Pi * baseFreq * 2.0 * t) * math.Exp(-7.5*t)
				s3 := math.Sin(2 * math.Pi * baseFreq * 3.0 * t) * math.Exp(-12.0*t)
				sample = (0.76*s1 + 0.22*s2 + 0.06*s3) * attack * (0.25 + 0.75*decay)
				env = smoothRelease(i, onSamples, sampleRate*30/1000)

			case SoundDeepSysWarning:
				// Deep, serious UPS / cockpit power-warning pulse:
				// warm harmonic fifth (392 Hz G4 + 587.33 Hz D5) with gentle slow swell.
				f1 := 392.00
				f2 := 587.33
				swell := smoothPulseEnvelope(i, onSamples, sampleRate*55/1000, sampleRate*75/1000)
				s1 := math.Sin(2 * math.Pi * f1 * t)
				s2 := math.Sin(2 * math.Pi * f2 * t)
				sub := math.Sin(2 * math.Pi * (f1 * 0.5) * t)
				harm := math.Sin(2 * math.Pi * (f1 * 2.0) * t)
				sample = 0.46*s1 + 0.28*s2 + 0.20*sub + 0.08*harm
				env = swell

			default: // SoundSoftFireT3
				// Modern NFPA 72 520 Hz Low-Frequency Sleeping-Area Fire Alarm (T3):
				// warm, serious, unmistakable building/hotel alarm tone — soft on ears, never shrill.
				f0 := 520.0
				// Subtle chorus pair (±1.2 Hz) gives rich acoustic presence instead of sterile beep.
				a := math.Sin(2 * math.Pi * (f0 - 1.2) * t)
				b := math.Sin(2 * math.Pi * (f0 + 1.2) * t)
				h2 := math.Sin(2 * math.Pi * (f0 * 2.0) * t)
				h3 := math.Sin(2 * math.Pi * (f0 * 3.0) * t)
				h4 := math.Sin(2 * math.Pi * (f0 * 4.0) * t)
				sample = 0.44*a + 0.44*b + 0.16*h2 + 0.09*h3 + 0.03*h4
			}

			dry[pos] = sample * env
			pos++
		}
		if p < pulses-1 {
			pos += offSamples
		}
	}

	// Apply gentle low-pass warmth filter (~2600 Hz cutoff) + subtle acoustic room tail.
	warm := applyLowPass(dry, 2600.0)
	wet := applySoftRoomReverb(warm)

	pcm := make([]int16, totalSamples)
	peak := 0.0
	for _, v := range wet {
		if av := math.Abs(v); av > peak {
			peak = av
		}
	}
	gain := 0.82
	if peak > 0.001 {
		gain = 0.82 / peak
	}
	for i, v := range wet {
		s := v * gain
		if s > 1.0 {
			s = 1.0
		} else if s < -1.0 {
			s = -1.0
		}
		pcm[i] = int16(s * 32767.0)
	}

	return encodePCM16WAV(pcm, sampleRate)
}

func smoothAttack(i, attackSamples int) float64 {
	if attackSamples <= 0 || i >= attackSamples {
		return 1.0
	}
	return 0.5 * (1.0 - math.Cos(math.Pi*float64(i)/float64(attackSamples)))
}

func smoothRelease(i, totalSamples, releaseSamples int) float64 {
	if releaseSamples <= 0 || i <= totalSamples-releaseSamples {
		return 1.0
	}
	rem := totalSamples - i
	if rem <= 0 {
		return 0.0
	}
	return 0.5 * (1.0 - math.Cos(math.Pi*float64(rem)/float64(releaseSamples)))
}

func smoothPulseEnvelope(i, totalSamples, attackSamples, releaseSamples int) float64 {
	return smoothAttack(i, attackSamples) * smoothRelease(i, totalSamples, releaseSamples)
}

func applyLowPass(in []float64, cutoffHz float64) []float64 {
	out := make([]float64, len(in))
	rc := 1.0 / (2.0 * math.Pi * cutoffHz)
	dt := 1.0 / float64(sampleRate)
	alpha := dt / (rc + dt)
	var prev float64
	for i, x := range in {
		prev += alpha * (x - prev)
		out[i] = prev
	}
	return out
}

func applySoftRoomReverb(in []float64) []float64 {
	out := make([]float64, len(in))
	taps := []struct {
		delayMs int
		gain    float64
	}{
		{29, 0.22},
		{53, 0.14},
		{89, 0.08},
		{137, 0.04},
	}
	for i, x := range in {
		v := x
		for _, tap := range taps {
			d := tap.delayMs * sampleRate / 1000
			if i >= d {
				v += in[i-d] * tap.gain
			}
		}
		out[i] = v
	}
	return out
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
