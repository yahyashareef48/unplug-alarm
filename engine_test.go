package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
	"time"
)

func TestFireAlarmLifecycle(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CheckIntervalSec = 300
	cfg.UnpluggedThresholdSec = 900
	cfg.HushDurationSec = 600

	ac := PowerStatus{OnAC: true, BatteryPercent: 80, Valid: true}
	bat := PowerStatus{OnAC: false, BatteryPercent: 78, Valid: true}

	t0 := 10 * time.Minute
	e := NewMonitorEngine(cfg, ac, t0)
	if e.State() != StateArmedPlugged {
		t.Fatalf("expected StateArmedPlugged, got %v", e.State())
	}

	// Unplug at t0 + 1m -> enters countdown.
	eff := e.Evaluate(bat, t0+1*time.Minute)
	if e.State() != StateUnpluggedCountdown || eff.StartAlarm {
		t.Fatalf("expected countdown without alarm, got state=%v start=%v", e.State(), eff.StartAlarm)
	}

	// After 10m awake unplugged -> still counting down (threshold is 15m).
	eff = e.Evaluate(bat, t0+11*time.Minute)
	if e.State() != StateUnpluggedCountdown || eff.StartAlarm {
		t.Fatalf("expected still countdown at 10m, got state=%v", e.State())
	}
	if next := e.NextWakeupDuration(t0 + 11*time.Minute); next != 5*time.Minute {
		t.Fatalf("expected next wakeup 5m, got %v", next)
	}

	// After 14m awake unplugged -> next wakeup clamps to 1m remaining.
	eff = e.Evaluate(bat, t0+15*time.Minute)
	if next := e.NextWakeupDuration(t0 + 15*time.Minute); next != 1*time.Minute {
		t.Fatalf("expected next wakeup 1m, got %v", next)
	}

	// At 15m awake unplugged -> ALARM triggers!
	eff = e.Evaluate(bat, t0+16*time.Minute)
	if e.State() != StateAlarming || !eff.StartAlarm {
		t.Fatalf("expected alarm to start at 15m, got state=%v start=%v", e.State(), eff.StartAlarm)
	}

	// Hush for 10m -> stops alarm, enters StateHushed.
	eff = e.Hush(t0 + 17*time.Minute)
	if e.State() != StateHushed || !eff.StopAlarm {
		t.Fatalf("expected hushed & stop alarm, got state=%v stop=%v", e.State(), eff.StopAlarm)
	}

	// 5m into hush -> still silenced.
	eff = e.Evaluate(bat, t0+22*time.Minute)
	if e.State() != StateHushed || eff.StartAlarm {
		t.Fatalf("expected still hushed at 5m, got state=%v", e.State())
	}

	// 10m hush expired while still unplugged -> re-alarms!
	eff = e.Evaluate(bat, t0+27*time.Minute)
	if e.State() != StateAlarming || !eff.StartAlarm {
		t.Fatalf("expected re-alarm after hush expiry, got state=%v start=%v", e.State(), eff.StartAlarm)
	}

	// Plug back in -> instant auto-reset and stop alarm!
	eff = e.Evaluate(ac, t0+28*time.Minute)
	if e.State() != StateArmedPlugged || !eff.StopAlarm {
		t.Fatalf("expected auto-reset on AC, got state=%v stop=%v", e.State(), eff.StopAlarm)
	}
	if e.UnpluggedElapsed(t0+28*time.Minute) != 0 {
		t.Fatalf("expected unplugged elapsed reset to 0")
	}
}

func TestPauseUntilPluggedProactiveAndReactive(t *testing.T) {
	cfg := DefaultConfig()
	cfg.UnpluggedThresholdSec = 60

	ac := PowerStatus{OnAC: true, BatteryPercent: 90, Valid: true}
	bat := PowerStatus{OnAC: false, BatteryPercent: 88, Valid: true}

	t0 := 5 * time.Minute
	e := NewMonitorEngine(cfg, ac, t0)

	// Proactive pause while STILL plugged in.
	e.PauseUntilPlugged(t0)
	if e.State() != StatePausedUntilPlugged {
		t.Fatalf("expected StatePausedUntilPlugged, got %v", e.State())
	}

	// Poll while still plugged in before leaving -> stays paused.
	e.Evaluate(ac, t0+10*time.Second)
	if e.State() != StatePausedUntilPlugged {
		t.Fatalf("expected proactive pause to persist until unplugged, got %v", e.State())
	}

	// Unplug and stay unplugged past threshold -> never alarms!
	eff := e.Evaluate(bat, t0+20*time.Second)
	if e.State() != StatePausedUntilPlugged || eff.StartAlarm {
		t.Fatalf("expected paused while unplugged, got state=%v start=%v", e.State(), eff.StartAlarm)
	}
	eff = e.Evaluate(bat, t0+10*time.Minute)
	if e.State() != StatePausedUntilPlugged || eff.StartAlarm {
		t.Fatalf("expected still paused after 10m unplugged, got state=%v start=%v", e.State(), eff.StartAlarm)
	}

	// Plug back in after trip -> automatically re-arms!
	eff = e.Evaluate(ac, t0+11*time.Minute)
	if e.State() != StateArmedPlugged {
		t.Fatalf("expected auto-rearm when plugged back in, got %v", e.State())
	}
}

func TestLowBatteryTrigger(t *testing.T) {
	cfg := DefaultConfig()
	cfg.UnpluggedThresholdSec = 900
	cfg.LowBatteryEnabled = true
	cfg.LowBatteryPercent = 20

	acLow := PowerStatus{OnAC: true, BatteryPercent: 15, Valid: true}
	bat25 := PowerStatus{OnAC: false, BatteryPercent: 25, Valid: true}
	bat20 := PowerStatus{OnAC: false, BatteryPercent: 20, Valid: true}
	bat18 := PowerStatus{OnAC: false, BatteryPercent: 18, Valid: true}

	t0 := 2 * time.Minute
	e := NewMonitorEngine(cfg, acLow, t0)
	// Plugged in at 15% must NOT trigger alarm.
	eff := e.Evaluate(acLow, t0+10*time.Second)
	if e.State() != StateArmedPlugged || eff.StartAlarm {
		t.Fatalf("plugged in at 15%% should not alarm, got %v", e.State())
	}

	// Unplugged at 25% -> countdown only.
	eff = e.Evaluate(bat25, t0+20*time.Second)
	if e.State() != StateUnpluggedCountdown || eff.StartAlarm {
		t.Fatalf("unplugged at 25%% should only count down, got %v", e.State())
	}

	// Drops to 20% -> immediate alarm even before 15m elapsed!
	eff = e.Evaluate(bat20, t0+30*time.Second)
	if e.State() != StateAlarming || !eff.StartAlarm {
		t.Fatalf("expected immediate alarm at 20%%, got state=%v start=%v", e.State(), eff.StartAlarm)
	}

	// Travel mode still silences low battery until plugged back in.
	e.PauseUntilPlugged(t0 + 40*time.Second)
	eff = e.Evaluate(bat18, t0+50*time.Second)
	if e.State() != StatePausedUntilPlugged || eff.StartAlarm {
		t.Fatalf("expected paused in travel mode, got state=%v start=%v", e.State(), eff.StartAlarm)
	}
}

func TestEmbeddedAlarmWAVs(t *testing.T) {
	for _, profile := range []string{SoundIOSRadar, SoundIOSAlarm, SoundAndroidCesium} {
		cfg := DefaultConfig()
		cfg.SoundProfile = profile
		wav := GetAlarmWAV(cfg)
		if !isValidWAV(wav) {
			t.Fatalf("profile %s produced invalid wav (len=%d)", profile, len(wav))
		}
		dur := EstimateWAVDurationMs(wav)
		if dur < 1500 || dur > 9000 {
			t.Fatalf("profile %s unexpected duration %dms", profile, dur)
		}
	}
}

func TestPowerAndAudioHardwareAccess(t *testing.T) {
	pw := ReadPowerStatus()
	if !pw.Valid {
		t.Fatalf("ReadPowerStatus returned Valid=false")
	}
	if AwakeNow() <= 0 {
		t.Fatalf("AwakeNow returned non-positive duration")
	}
	snap, err := CaptureVolume()
	if err != nil {
		t.Fatalf("CaptureVolume failed: %v", err)
	}
	if !snap.Valid || snap.StepCount == 0 {
		t.Fatalf("CaptureVolume returned invalid snapshot: %+v", snap)
	}
	// Restore same snapshot to confirm SetStep + SetMute COM vtable calls succeed without changing user volume.
	if err := RestoreVolumeSnapshot(snap); err != nil {
		t.Fatalf("RestoreVolumeSnapshot failed: %v", err)
	}

	// Verify built-in speaker resolution + targeted endpoint volume capture/restore.
	devID, devName := ResolveAudioOutput(AudioOutputBuiltin)
	t.Logf("Resolved built-in speaker: id=%d name=%q", devID, devName)
	if devName != "" {
		spSnap, err := CaptureVolumeForDevice(devName)
		if err != nil {
			t.Fatalf("CaptureVolumeForDevice(%q) failed: %v", devName, err)
		}
		t.Logf("Built-in speaker volume snapshot: endpoint=%q pct=%d%% muted=%v", spSnap.TargetName, spSnap.Percent, spSnap.Muted)
		if err := RestoreVolumeSnapshot(spSnap); err != nil {
			t.Fatalf("RestoreVolumeSnapshot(builtin) failed: %v", err)
		}
	}
}

func TestBuiltinSpeakerScoring(t *testing.T) {
	realtek := ScoreBuiltinSpeaker("Speakers (Realtek(R) Audio)")
	headphones := ScoreBuiltinSpeaker("Headphones (BLAUPUNKT BH)")
	steamMic := ScoreBuiltinSpeaker("Speakers (Steam Streaming Micro")
	steamSpk := ScoreBuiltinSpeaker("Speakers (Steam Streaming Speak")

	if realtek <= 0 {
		t.Fatalf("expected positive score for Realtek speakers, got %d", realtek)
	}
	if headphones >= 0 {
		t.Fatalf("expected negative score for headphones, got %d", headphones)
	}
	if steamMic >= 0 || steamSpk >= 0 {
		t.Fatalf("expected negative scores for Steam virtual speakers, got mic=%d spk=%d", steamMic, steamSpk)
	}
	if realtek <= headphones || realtek <= steamSpk {
		t.Fatalf("Realtek speakers must outrank headphones and virtual speakers")
	}
}

func TestIconAndTrayCreation(t *testing.T) {
	icons := CreateIconSet()
	defer icons.Destroy()
	for name, h := range map[string]uintptr{
		"Green":  icons.Green,
		"Amber":  icons.Amber,
		"RedA":   icons.RedA,
		"RedB":   icons.RedB,
		"Orange": icons.Orange,
		"Blue":   icons.Blue,
		"Gray":   icons.Gray,
	} {
		if h == 0 {
			t.Fatalf("CreateIconSet returned 0 for %s", name)
		}
	}

	if outPath := os.Getenv("UNPLUG_ICON_PREVIEW"); outPath != "" {
		pals := []IconPalette{palGreen, palAmber, palRedA, palOrange, palBlue, palGray}
		sheet := image.NewRGBA(image.Rect(0, 0, len(pals)*148+20, 210))
		// Windows 11 dark system tray background (#242424)
		draw.Draw(sheet, sheet.Bounds(), &image.Uniform{color.RGBA{36, 36, 36, 255}}, image.Point{}, draw.Src)
		for i, p := range pals {
			big := renderBadgeRGBA(p, 128)
			draw.Draw(sheet, image.Rect(20+i*148, 16, 20+i*148+128, 144), big, image.Point{}, draw.Over)
			small := renderBadgeRGBA(p, 32)
			draw.Draw(sheet, image.Rect(68+i*148, 160, 68+i*148+32, 192), small, image.Point{}, draw.Over)
		}
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create preview failed: %v", err)
		}
		defer f.Close()
		if err := png.Encode(f, sheet); err != nil {
			t.Fatalf("encode preview failed: %v", err)
		}
	}
}
