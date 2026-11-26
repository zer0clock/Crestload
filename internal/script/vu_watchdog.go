package script

import (
	"fmt"
	"time"
)

var watchdogTimeout = 60 * time.Second

// runtimeMaxSteps bounds interpreter steps in one task/hook invocation. It is
// a safety net on top of the wall-clock watchdog; registration uses
// Options.MaxValidationSteps instead.
var runtimeMaxSteps uint64 = 100_000_000

const (
	minWatchdogInterval = 2 * time.Millisecond
	maxWatchdogInterval = 500 * time.Millisecond
)

func (v *VU) startWatchdog() {
	v.watchMu.Lock()
	if v.watchOn {
		v.watchMu.Unlock()
		return
	}
	v.watchOn = true
	v.watchStop = make(chan struct{})
	v.watchDone = make(chan struct{})
	stop, done := v.watchStop, v.watchDone
	v.watchMu.Unlock()
	go v.watchLoop(stop, done)
}

func (v *VU) watchLoop(stop, done chan struct{}) {
	timeout := watchdogTimeout
	interval := timeout / 8
	if interval < minWatchdogInterval {
		interval = minWatchdogInterval
	}
	if interval > maxWatchdogInterval {
		interval = maxWatchdogInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			v.watchMu.Lock()
			if v.busy && !v.fired && time.Since(v.opStart) > timeout {
				v.fired = true
				v.thread.Cancel(fmt.Sprintf("watchdog: script operation exceeded %s", timeout))
				if v.opCancel != nil {
					close(v.opCancel)
				}
			}
			v.watchMu.Unlock()
		}
	}
}

func (v *VU) stopWatchdog() {
	v.watchMu.Lock()
	if !v.watchOn {
		v.watchMu.Unlock()
		return
	}
	v.watchOn = false
	stop, done := v.watchStop, v.watchDone
	v.watchMu.Unlock()
	close(stop)
	<-done
}
