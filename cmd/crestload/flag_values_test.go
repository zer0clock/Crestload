package main

import (
	"os"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestStringList(t *testing.T) {
	var list stringList
	if list.String() != "" {
		t.Fatalf("empty = %q", list.String())
	}
	if err := list.Set("a"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := list.Set("b"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if list.String() != "a,b" {
		t.Fatalf("String = %q", list.String())
	}
}

func TestParseKeyValues(t *testing.T) {
	if got, err := parseKeyValues(nil); got != nil || err != nil {
		t.Fatalf("nil = %v,%v", got, err)
	}
	got, err := parseKeyValues([]string{"A=1", "B=", "C=x=y"})
	if err != nil {
		t.Fatalf("valid: %v", err)
	}
	if got["A"] != "1" || got["B"] != "" || got["C"] != "x=y" {
		t.Fatalf("parsed = %+v", got)
	}
	invalid := []string{"novalue", "=x", strings.Repeat("k", 129) + "=v", "k=" + strings.Repeat("v", 4097)}
	for _, pair := range invalid {
		if _, err := parseKeyValues([]string{pair}); err == nil {
			t.Fatalf("pair %q accepted", pair[:12])
		}
	}
}

func TestApplyEnvValues(t *testing.T) {
	if err := applyEnvValues(nil); err != nil {
		t.Fatalf("nil: %v", err)
	}
	if err := applyEnvValues([]string{"CRESTLOAD_FLAG_TEST=on"}); err != nil {
		t.Fatalf("valid: %v", err)
	}
	t.Cleanup(func() { _ = os.Unsetenv("CRESTLOAD_FLAG_TEST") })
	if os.Getenv("CRESTLOAD_FLAG_TEST") != "on" {
		t.Fatal("env not applied")
	}
	if err := applyEnvValues([]string{"novalue"}); err == nil {
		t.Fatal("invalid pair accepted")
	}
	if err := applyEnvValues([]string{"\x00=1"}); err == nil {
		t.Fatal("NUL key accepted")
	}
}

func TestParseThresholdSpecs(t *testing.T) {
	if got, err := parseThresholdSpecs(nil); got != nil || err != nil {
		t.Fatalf("nil = %v,%v", got, err)
	}
	got, err := parseThresholdSpecs([]string{"qps>=1000"})
	if err != nil || len(got) != 1 || got[0].Stat != "qps" {
		t.Fatalf("valid = %v,%v", got, err)
	}
	if _, err := parseThresholdSpecs([]string{"nonsense"}); err == nil {
		t.Fatal("invalid spec accepted")
	}
	specs := make([]string, model.MaxThresholds+1)
	for i := range specs {
		specs[i] = "qps>=1"
	}
	if _, err := parseThresholdSpecs(specs); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("too many err = %v", err)
	}
}
