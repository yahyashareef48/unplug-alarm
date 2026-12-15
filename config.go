package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const (
	SoundIOSRadar      = "ios_radar"
	SoundIOSAlarm      = "ios_alarm"
	SoundAndroidCesium = "android_cesium"
	SoundCustomWAV     = "custom_wav"

	AudioOutputBuiltin = "builtin_speakers"
	AudioOutputDefault = "windows_default"
)

type Config struct {
	Armed                 bool   `json:"armed"`
	CheckIntervalSec      int    `json:"check_interval_sec"`
	UnpluggedThresholdSec int    `json:"unplugged_threshold_sec"`
	HushDurationSec       int    `json:"hush_duration_sec"`
	LowBatteryEnabled     bool   `json:"low_battery_enabled"`
	LowBatteryPercent     int    `json:"low_battery_percent"`
	SoundProfile          string `json:"sound_profile"`
	CustomWAVPath         string `json:"custom_wav_path,omitempty"`
	AudioOutput           string `json:"audio_output"`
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
		LowBatteryEnabled:     true,
		LowBatteryPercent:     20,
		SoundProfile:          SoundIOSAlarm,
		AudioOutput:           AudioOutputBuiltin,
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

	if c.LowBatteryPercent < 1 {
		c.LowBatteryPercent = 1
	}
	if c.LowBatteryPercent > 99 {
		c.LowBatteryPercent = 99
	}

	switch c.SoundProfile {
	case SoundIOSAlarm, SoundIOSRadar, SoundAndroidCesium, SoundCustomWAV:
	default:
		c.SoundProfile = SoundIOSAlarm
	}
	if c.AudioOutput == "" {
		c.AudioOutput = AudioOutputBuiltin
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
