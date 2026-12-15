package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const (
	SoundSoftFireT3     = "soft_fire_t3"
	SoundWarmChime      = "warm_chime"
	SoundDeepSysWarning = "deep_sys_warning"
	SoundCustomWAV      = "custom_wav"
)

type Config struct {
	Armed                 bool   `json:"armed"`
	CheckIntervalSec      int    `json:"check_interval_sec"`
	UnpluggedThresholdSec int    `json:"unplugged_threshold_sec"`
	HushDurationSec       int    `json:"hush_duration_sec"`
	SoundProfile          string `json:"sound_profile"`
	CustomWAVPath         string `json:"custom_wav_path,omitempty"`
	PulseOnMs             int    `json:"pulse_on_ms"`
	PulseOffMs            int    `json:"pulse_off_ms"`
	CyclePauseMs          int    `json:"cycle_pause_ms"`
	PulsesPerCycle        int    `json:"pulses_per_cycle"`
	ForceVolume           bool   `json:"force_volume"`
	AlarmVolumePercent    int    `json:"alarm_volume_percent"`
	RestoreVolume         bool   `json:"restore_volume"`
	StartOnBoot           bool   `json:"start_on_boot"`
}

func DefaultConfig() Config {
	return Config{
		Armed:                 true,
		CheckIntervalSec:      5 * 60,  // 5 minutes
		UnpluggedThresholdSec: 15 * 60, // 15 minutes
		HushDurationSec:       10 * 60, // 10 minutes
		SoundProfile:          SoundSoftFireT3,
		PulseOnMs:             500,  // NFPA 72 T3: 0.5s ON
		PulseOffMs:            500,  // NFPA 72 T3: 0.5s OFF
		CyclePauseMs:          1500, // NFPA 72 T3: 1.5s cycle pause
		PulsesPerCycle:        3,    // NFPA 72 T3: 3 pulses
		ForceVolume:           true,
		AlarmVolumePercent:    100,
		RestoreVolume:         true,
		StartOnBoot:           true,
	}
}

func (c *Config) Normalize() {
	if c.CheckIntervalSec < 5 {
		c.CheckIntervalSec = 5
	}
	if c.CheckIntervalSec > 24*3600 {
		c.CheckIntervalSec = 24 * 3600
	}
	if c.UnpluggedThresholdSec < 5 {
		c.UnpluggedThresholdSec = 5
	}
	if c.UnpluggedThresholdSec > 24*3600 {
		c.UnpluggedThresholdSec = 24 * 3600
	}
	if c.HushDurationSec < 5 {
		c.HushDurationSec = 5
	}
	if c.HushDurationSec > 24*3600 {
		c.HushDurationSec = 24 * 3600
	}

	switch c.SoundProfile {
	case SoundSoftFireT3, SoundWarmChime, SoundDeepSysWarning, SoundCustomWAV:
	default:
		c.SoundProfile = SoundSoftFireT3
	}

	if c.PulseOnMs < 50 {
		c.PulseOnMs = 50
	}
	if c.PulseOnMs > 5000 {
		c.PulseOnMs = 5000
	}
	if c.PulseOffMs < 50 {
		c.PulseOffMs = 50
	}
	if c.PulseOffMs > 5000 {
		c.PulseOffMs = 5000
	}
	if c.CyclePauseMs < 100 {
		c.CyclePauseMs = 100
	}
	if c.CyclePauseMs > 10000 {
		c.CyclePauseMs = 10000
	}
	if c.PulsesPerCycle < 1 {
		c.PulsesPerCycle = 1
	}
	if c.PulsesPerCycle > 10 {
		c.PulsesPerCycle = 10
	}
	if c.AlarmVolumePercent < 1 {
		c.AlarmVolumePercent = 1
	}
	if c.AlarmVolumePercent > 100 {
		c.AlarmVolumePercent = 100
	}
}

func ConfigPath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		home, _ := os.UserHomeDir()
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return filepath.Join(appData, "UnplugAlarm", "config.json")
}

func LoadConfig() Config {
	cfg := DefaultConfig()
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	cfg.Normalize()
	return cfg
}

func SaveConfig(cfg Config) error {
	cfg.Normalize()
	p := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
