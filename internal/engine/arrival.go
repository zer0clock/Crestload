package engine

import (
	"context"
	"time"
)

// arrivalPermit carries the scheduled start time of one iteration so the worker
// can record schedule lag (the coordinated-omission signal).
type arrivalPermit struct {
	at time.Time
}

const arrivalTick = 10 * time.Millisecond

// startArrivalWorkers creates the pre-allocated worker pool. The pool size caps
// in-flight iterations; when it is exhausted the scheduler records drops.
func (e *Engine) startArrivalWorkers(ctx context.Context) {
	pool := e.profile.PreAllocatedVUs
	if pool < 1 {
		pool = 1
	}
	e.permits = make(chan arrivalPermit, pool)
	e.targetVUs.Store(int64(pool))
	for i := 0; i < pool; i++ {
		e.startVU(ctx)
	}
}

// arrivalLoop schedules iterations at the rate from the load profile.
func (e *Engine) arrivalLoop(ctx context.Context) {
	start := time.Now()
	ticker := time.NewTicker(arrivalTick)
	defer ticker.Stop()
	acc := 0.0
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.drainCh:
			return
		case <-ticker.C:
			now := time.Now()
			acc += e.profile.TargetAt(now.Sub(start)) * arrivalTick.Seconds()
			count := int(acc)
			acc -= float64(count)
			e.scheduleIterations(count, now)
		}
	}
}

func (e *Engine) scheduleIterations(count int, at time.Time) {
	for i := 0; i < count; i++ {
		e.recordScheduled(1)
		select {
		case e.permits <- arrivalPermit{at: at}:
		default:
			e.recordDropped(1)
		}
	}
}

// arrivalWorker consumes permits and runs one iteration per permit.
func (e *Engine) arrivalWorker(ctx context.Context, h *vuHandle, ex Executor, host *vuHost) {
	for {
		if e.drainingNow() {
			return
		}
		select {
		case <-e.drainCh:
			return
		case permit := <-e.permits:
			e.recordLag(time.Since(permit.at))
			if e.shed.wait(ctx) {
				e.recordShed(1)
			}
			host.iter++
			if err := ex.Iterate(ctx); err != nil {
				if ctx.Err() != nil || e.drainingNow() {
					return
				}
				e.recordVUError(ctx, host, "iteration", err)
			}
			if e.countIteration() {
				e.Stop()
				return
			}
		}
	}
}

func (e *Engine) recordScheduled(n int64) {
	if recorder, ok := e.cfg.Recorder.(ScheduleRecorder); ok {
		recorder.RecordScheduled(n)
	}
}

func (e *Engine) recordDropped(n int64) {
	if recorder, ok := e.cfg.Recorder.(DropRecorder); ok {
		recorder.RecordDropped(n)
	}
}

func (e *Engine) recordLag(d time.Duration) {
	if recorder, ok := e.cfg.Recorder.(LagRecorder); ok {
		recorder.RecordIterationLag(d)
	}
}
