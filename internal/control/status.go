package control

import (
	"time"

	"crestload/internal/model"
)

// abortGrace bounds how long the run loop waits for the engine to wind down
// after an abort before it finishes the run anyway. It is a variable so tests
// can shorten it without slowing the suite.
var abortGrace = 5 * time.Second

// runResultStatus classifies how an engine.Run result ended. An engine error
// wins over an abort because metrics from that run are unreliable either way.
func runResultStatus(aborted bool, err error) model.RunStatus {
	if err != nil {
		return model.RunStatusFailed
	}
	if aborted {
		return model.RunStatusAborted
	}
	return model.RunStatusCompleted
}
