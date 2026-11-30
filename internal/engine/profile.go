package engine

import (
	"context"
	"sort"
	"time"
)

// closedLoop reconciles the VU population with the load profile every 100ms.
// Ramp-down requests specific VUs to stop after their current iteration.
func (e *Engine) closedLoop(ctx context.Context) {
	start := time.Now()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	e.reconcile(ctx, e.profile.TargetAt(0))
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.drainCh:
			return
		case <-ticker.C:
			e.reconcile(ctx, e.profile.TargetAt(time.Since(start)))
		}
	}
}

func (e *Engine) reconcile(ctx context.Context, target float64) {
	if e.drainingNow() {
		return
	}
	desired := int(target + 0.5)
	e.targetVUs.Store(int64(desired))
	vus := e.activeVUs()
	current := len(vus)
	switch {
	case desired > current:
		for i := 0; i < desired-current; i++ {
			e.startVU(ctx)
		}
	case desired < current:
		sort.Slice(vus, func(i, j int) bool { return vus[i].id > vus[j].id })
		for i := 0; i < current-desired; i++ {
			vus[i].requestStop()
		}
	}
	e.updateUsers()
}
