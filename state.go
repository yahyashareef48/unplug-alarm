package main

import (
	"fmt"
	"time"
)

type AlarmState int

const (
	StateDisarmed AlarmState = iota
	StateArmedPlugged
	StateUnpluggedCountdown
	StateAlarming
	StateHushed
	StatePausedUntilPlugged
)

func (s AlarmState) String() string {
	switch s {
	case StateDisarmed:
		return "Disarmed"
	case StateArmedPlugged:
		return "Armed (Standby)"
	case StateUnpluggedCountdown:
		return "Unplugged Countdown"
	case StateAlarming:
		return "ALARM ACTIVE!"
	case StateHushed:
		return "Hushed (Silenced)"
	case StatePausedUntilPlugged:
		return "Paused Until Plugged In"
	default:
		return "Unknown"
	}
}

type StateEffects struct {
	StartAlarm bool
	StopAlarm  bool
	StateChanged bool
}

type MonitorEngine struct {
	cfg                 Config
	state               AlarmState
	power               PowerStatus
	unpluggedSince      time.Duration // AwakeNow timestamp when current unplugged stretch started
	hasUnpluggedAt      bool
	pausedSeenUnplugged bool
	hushUntil           time.Duration // AwakeNow timestamp when hush expires
	lastCheckAwake      time.Duration
	nextCheckAwake      time.Duration
	suspended           bool
}

func NewMonitorEngine(cfg Config, initialPower PowerStatus, nowAwake time.Duration) *MonitorEngine {
	cfg.Normalize()
	e := &MonitorEngine{
		cfg:            cfg,
		power:          initialPower,
		lastCheckAwake: nowAwake,
	}
	if !cfg.Armed {
		e.state = StateDisarmed
		return e
	}
	if initialPower.OnAC {
		e.state = StateArmedPlugged
	} else {
		e.state = StateUnpluggedCountdown
		e.unpluggedSince = nowAwake
		e.hasUnpluggedAt = true
	}
	e.scheduleNextCheck(nowAwake)
	return e
}

func (e *MonitorEngine) State() AlarmState {
	return e.state
}

func (e *MonitorEngine) Config() Config {
	return e.cfg
}

func (e *MonitorEngine) Power() PowerStatus {
	return e.power
}

func (e *MonitorEngine) UnpluggedElapsed(nowAwake time.Duration) time.Duration {
	if !e.hasUnpluggedAt || e.power.OnAC {
		return 0
	}
	d := nowAwake - e.unpluggedSince
	if d < 0 {
		return 0
	}
	return d
}

func (e *MonitorEngine) HushRemaining(nowAwake time.Duration) time.Duration {
	if e.state != StateHushed {
		return 0
	}
	d := e.hushUntil - nowAwake
	if d < 0 {
		return 0
	}
	return d
}

func (e *MonitorEngine) NextCheckRemaining(nowAwake time.Duration) time.Duration {
	if e.state == StateDisarmed {
		return 0
	}
	d := e.nextCheckAwake - nowAwake
	if d < 0 {
		return 0
	}
	return d
}

// NextWakeupDuration returns how long the OS timer should sleep before the next evaluation.
// Returns 0 when disarmed (no periodic wakeups needed).
func (e *MonitorEngine) NextWakeupDuration(nowAwake time.Duration) time.Duration {
	if e.state == StateDisarmed {
		return 0
	}
	interval := time.Duration(e.cfg.CheckIntervalSec) * time.Second
	next := interval

	switch e.state {
	case StateUnpluggedCountdown:
		threshold := time.Duration(e.cfg.UnpluggedThresholdSec) * time.Second
		rem := threshold - e.UnpluggedElapsed(nowAwake)
		if rem <= 0 {
			return time.Second
		}
		if rem < next {
			next = rem
		}
	case StateHushed:
		rem := e.HushRemaining(nowAwake)
		if rem <= 0 {
			return time.Second
		}
		if rem < next {
			next = rem
		}
	}

	if next < time.Second {
		next = time.Second
	}
	return next
}

func (e *MonitorEngine) scheduleNextCheck(nowAwake time.Duration) {
	e.lastCheckAwake = nowAwake
	e.nextCheckAwake = nowAwake + e.NextWakeupDuration(nowAwake)
}

func (e *MonitorEngine) OnSuspend() {
	e.suspended = true
}

func (e *MonitorEngine) OnResume(power PowerStatus, nowAwake time.Duration) StateEffects {
	e.suspended = false
	return e.Evaluate(power, nowAwake)
}

func (e *MonitorEngine) Evaluate(power PowerStatus, nowAwake time.Duration) StateEffects {
	prev := e.state
	e.power = power
	var eff StateEffects

	if e.state == StateDisarmed {
		e.hasUnpluggedAt = false
		return eff
	}

	// Plugged back in -> instant auto-reset from any state, except when proactively paused before unplugging.
	if power.OnAC {
		if prev == StatePausedUntilPlugged && !e.pausedSeenUnplugged {
			e.hasUnpluggedAt = false
			e.scheduleNextCheck(nowAwake)
			return eff
		}
		wasAlarming := prev == StateAlarming
		e.hasUnpluggedAt = false
		e.pausedSeenUnplugged = false
		e.hushUntil = 0
		e.state = StateArmedPlugged
		if wasAlarming {
			eff.StopAlarm = true
		}
		eff.StateChanged = prev != e.state
		e.scheduleNextCheck(nowAwake)
		return eff
	}

	// On battery (unplugged):
	if !e.hasUnpluggedAt {
		e.unpluggedSince = nowAwake
		e.hasUnpluggedAt = true
	}

	switch e.state {
	case StatePausedUntilPlugged:
		// Mark that the laptop has now been unplugged; next plug-in will auto-rearm.
		e.pausedSeenUnplugged = true

	case StateHushed:
		if nowAwake >= e.hushUntil {
			e.state = StateAlarming
			eff.StartAlarm = true
		}

	case StateAlarming:
		// Already alarming; stay alarming until hushed, paused, disarmed, or plugged in.

	default: // StateArmedPlugged or StateUnpluggedCountdown
		elapsed := e.UnpluggedElapsed(nowAwake)
		threshold := time.Duration(e.cfg.UnpluggedThresholdSec) * time.Second
		lowBatteryHit := e.cfg.LowBatteryEnabled && power.BatteryPercent >= 0 && power.BatteryPercent <= e.cfg.LowBatteryPercent
		if elapsed >= threshold || lowBatteryHit {
			e.state = StateAlarming
			eff.StartAlarm = true
		} else {
			e.state = StateUnpluggedCountdown
		}
	}

	eff.StateChanged = prev != e.state
	e.scheduleNextCheck(nowAwake)
	return eff
}

func (e *MonitorEngine) Hush(nowAwake time.Duration) StateEffects {
	prev := e.state
	var eff StateEffects
	if e.state != StateAlarming {
		return eff
	}
	e.state = StateHushed
	e.hushUntil = nowAwake + time.Duration(e.cfg.HushDurationSec)*time.Second
	eff.StopAlarm = true
	eff.StateChanged = prev != e.state
	e.scheduleNextCheck(nowAwake)
	return eff
}

func (e *MonitorEngine) PauseUntilPlugged(nowAwake time.Duration) StateEffects {
	prev := e.state
	var eff StateEffects
	if e.state == StateDisarmed {
		return eff
	}
	if prev == StateAlarming {
		eff.StopAlarm = true
	}
	e.state = StatePausedUntilPlugged
	e.pausedSeenUnplugged = !e.power.OnAC
	e.hushUntil = 0
	eff.StateChanged = prev != e.state
	e.scheduleNextCheck(nowAwake)
	return eff
}

func (e *MonitorEngine) ResumeFromPause(power PowerStatus, nowAwake time.Duration) StateEffects {
	if e.state != StatePausedUntilPlugged {
		return StateEffects{}
	}
	e.pausedSeenUnplugged = false
	return e.SetArmed(true, power, nowAwake)
}

func (e *MonitorEngine) SetArmed(armed bool, power PowerStatus, nowAwake time.Duration) StateEffects {
	prev := e.state
	e.cfg.Armed = armed
	e.power = power
	var eff StateEffects

	if !armed {
		if prev == StateAlarming {
			eff.StopAlarm = true
		}
		e.state = StateDisarmed
		e.hasUnpluggedAt = false
		e.hushUntil = 0
		eff.StateChanged = prev != e.state
		return eff
	}

	// Re-arming: reset fresh countdown from now if unplugged, or trigger immediately if battery is already low.
	e.hushUntil = 0
	if power.OnAC {
		e.state = StateArmedPlugged
		e.hasUnpluggedAt = false
	} else {
		e.unpluggedSince = nowAwake
		e.hasUnpluggedAt = true
		if e.cfg.LowBatteryEnabled && power.BatteryPercent >= 0 && power.BatteryPercent <= e.cfg.LowBatteryPercent {
			e.state = StateAlarming
			eff.StartAlarm = true
		} else {
			e.state = StateUnpluggedCountdown
		}
	}
	eff.StateChanged = prev != e.state
	e.scheduleNextCheck(nowAwake)
	return eff
}

func (e *MonitorEngine) UpdateConfig(cfg Config, power PowerStatus, nowAwake time.Duration) StateEffects {
	cfg.Normalize()
	wasArmed := e.cfg.Armed
	e.cfg = cfg

	if cfg.Armed != wasArmed {
		return e.SetArmed(cfg.Armed, power, nowAwake)
	}
	return e.Evaluate(power, nowAwake)
}

func FormatDurationShort(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Round(time.Second).Seconds())
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm %02ds", h, m, s)
	}
	return fmt.Sprintf("%dm %02ds", m, s)
}
