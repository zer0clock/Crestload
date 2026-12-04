package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// cancelRecorder counts plain and grouped transaction samples so a cancelled
// transaction can be shown to produce neither.
type cancelRecorder struct {
	*deepRecorder
	mu      sync.Mutex
	groupTx int
}

func (r *cancelRecorder) RecordRequestGroup(string, string, model.Outcome, time.Duration) {}

func (r *cancelRecorder) RecordTransactionGroup(string, string, model.Outcome, time.Duration) {
	r.mu.Lock()
	r.groupTx++
	r.mu.Unlock()
}

func (r *cancelRecorder) groupTransactions() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.groupTx
}

// TestEndTransactionDropsCancelledTransaction pins the fix for a cancelled WS
// step being reported as a successful transaction: the protocol layer skips the
// request count, so the transaction must not be recorded either. The open
// transaction is still cleared so the VU can start the next iteration.
func TestEndTransactionDropsCancelledTransaction(t *testing.T) {
	rec := &cancelRecorder{deepRecorder: newDeepRecorder()}
	eng := newCovEngine(t, loadCfg(t), rec)
	h := newVUHost(eng, 1)
	group := exec.WithGroup(context.Background(), "grp")

	if err := h.BeginTransaction(group, "cancelled"); err != nil {
		t.Fatalf("BeginTransaction: %v", err)
	}
	cancelled, cancel := context.WithCancel(group)
	cancel()
	h.EndTransaction(cancelled, model.OutcomeSuccess)

	if _, txs, _ := rec.snapshot(); len(txs) != 0 {
		t.Fatalf("cancelled transaction recorded: %+v", txs)
	}
	if got := rec.groupTransactions(); got != 0 {
		t.Fatalf("cancelled transaction recorded in group: %d", got)
	}

	// The open transaction must be cleared even when the sample is dropped.
	if err := h.BeginTransaction(group, "next"); err != nil {
		t.Fatalf("BeginTransaction after cancel: %v", err)
	}
	h.EndTransaction(group, model.OutcomeSuccess)
	_, txs, _ := rec.snapshot()
	if len(txs) != 1 || txs[0].name != "next" || txs[0].outcome != model.OutcomeSuccess {
		t.Fatalf("completed transaction = %+v", txs)
	}
	if got := rec.groupTransactions(); got != 1 {
		t.Fatalf("completed transaction group count = %d", got)
	}

	// With no open transaction EndTransaction is a no-op.
	h.EndTransaction(group, model.OutcomeSuccess)
	if _, txs, _ := rec.snapshot(); len(txs) != 1 {
		t.Fatalf("end without open transaction recorded: %+v", txs)
	}
}
