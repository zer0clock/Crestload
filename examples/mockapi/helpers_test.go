package main

import "testing"

// hook temporarily overrides one injectable package hook and restores it when
// the test finishes.
func hook[T any](t *testing.T, target *T, value T) {
	t.Helper()
	old := *target
	*target = value
	t.Cleanup(func() { *target = old })
}
