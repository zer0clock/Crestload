package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseBaseURLs(t *testing.T) {
	if got, err := parseBaseURLs(""); err != nil || got != nil {
		t.Fatalf("empty = %v %v", got, err)
	}
	targets, err := parseBaseURLs("http://a=2, http://b")
	if err != nil || len(targets) != 2 {
		t.Fatalf("targets = %v %v", targets, err)
	}
	if targets[0].URL != "http://a" || targets[0].Weight != 2 || targets[1].Weight != 1 {
		t.Fatalf("targets = %+v", targets)
	}
	invalid := []string{"http://a=0", "http://a=x", "=2", "http://a,,http://b"}
	for _, spec := range invalid {
		if _, err := parseBaseURLs(spec); err == nil {
			t.Fatalf("invalid spec %q accepted", spec)
		}
	}
	tooMany := make([]string, 51)
	for i := range tooMany {
		tooMany[i] = "http://a"
	}
	if _, err := parseBaseURLs(strings.Join(tooMany, ",")); err == nil {
		t.Fatal("too many base urls accepted")
	}
}

func TestCmdRunNetworkFlagErrors(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	dataDir := filepath.Join(dir, "data")
	capture(t)
	cases := []struct{ flag, value, want string }{
		{"-proxy", "socks5://x", "proxy_url"},
		{"-cert-file", "client.pem", "key_file"},
		{"-dns-ttl", "nope", "dns-ttl"},
		{"-base-urls", "http://a=0", "base-urls"},
	}
	for _, tc := range cases {
		err := cmdRun(context.Background(), []string{"-f", scenario, "-data-dir", dataDir, tc.flag, tc.value})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s %s err = %v, want %q", tc.flag, tc.value, err, tc.want)
		}
	}
}

func TestCmdRunNetworkOptions(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	out, _ := capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-no-compression", "-dns-ttl", "1s", "-host-header", "example.test",
		"-base-urls", target.URL + "=2," + target.URL + "=1", "-json", "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun: %v", err)
	}
	if len(out.Bytes()) == 0 {
		t.Fatal("no json report")
	}
}
