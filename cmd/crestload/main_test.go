package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"crestload/internal/version"
)

func TestMainVersionExit(t *testing.T) {
	out, _ := capture(t)
	var code int
	hook(t, &osExit, func(got int) { code = got })
	oldArgs := os.Args
	os.Args = []string{"crestload", "version"}
	t.Cleanup(func() { os.Args = oldArgs })

	main()

	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got, want := out.String(), version.String()+"\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}

func TestRealMainDispatch(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{name: "no args", args: nil, wantCode: 2, wantErr: "Usage:"},
		{name: "help", args: []string{"help"}, wantCode: 0, wantOut: "Usage:"},
		{name: "help flag", args: []string{"--help"}, wantCode: 0, wantOut: "Usage:"},
		{name: "help short", args: []string{"-h"}, wantCode: 0, wantOut: "Usage:"},
		{name: "version", args: []string{"version"}, wantCode: 0, wantOut: version.String()},
		{name: "version flag", args: []string{"--version"}, wantCode: 0, wantOut: version.String()},
		{name: "version short", args: []string{"-v"}, wantCode: 0, wantOut: version.String()},
		{name: "unknown", args: []string{"bogus"}, wantCode: 2, wantErr: `unknown command "bogus"`},
		{name: "validate missing flag", args: []string{"validate"}, wantCode: 2, wantErr: "-f is required"},
		{name: "run missing file", args: []string{"run"}, wantCode: 1, wantErr: "-f is required"},
		{name: "selftest bad duration", args: []string{"selftest", "-duration", "nope"}, wantCode: 1, wantErr: "duration:"},
		{name: "serve bad listen", args: []string{"serve", "-listen", "bad"}, wantCode: 1, wantErr: "listen address:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut := capture(t)
			if got := realMain(context.Background(), tc.args); got != tc.wantCode {
				t.Fatalf("realMain(%v) = %d, want %d (stdout=%q stderr=%q)", tc.args, got, tc.wantCode, out.String(), errOut.String())
			}
			if tc.wantOut != "" && !strings.Contains(out.String(), tc.wantOut) {
				t.Fatalf("stdout = %q, want substring %q", out.String(), tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(errOut.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", errOut.String(), tc.wantErr)
			}
		})
	}
}

func TestPrintUsage(t *testing.T) {
	var buf strings.Builder
	printUsage(&buf)
	for _, want := range []string{"Crestload - Go multi-protocol load testing tool", "crestload serve", "crestload selftest"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("usage missing %q:\n%s", want, buf.String())
		}
	}
}

func TestLoggerLevels(t *testing.T) {
	cases := []struct {
		level   string
		enabled map[slog.Level]bool
		want    []string
	}{
		{level: "debug", enabled: map[slog.Level]bool{slog.LevelDebug: true, slog.LevelInfo: true, slog.LevelWarn: true, slog.LevelError: true}, want: []string{"dbg", "inf", "wrn", "err"}},
		{level: "DEBUG", enabled: map[slog.Level]bool{slog.LevelDebug: true, slog.LevelInfo: true, slog.LevelWarn: true, slog.LevelError: true}, want: []string{"dbg", "inf", "wrn", "err"}},
		{level: "info", enabled: map[slog.Level]bool{slog.LevelDebug: false, slog.LevelInfo: true, slog.LevelWarn: true, slog.LevelError: true}, want: []string{"inf", "wrn", "err"}},
		{level: "", enabled: map[slog.Level]bool{slog.LevelDebug: false, slog.LevelInfo: true, slog.LevelWarn: true, slog.LevelError: true}, want: []string{"inf", "wrn", "err"}},
		{level: "warn", enabled: map[slog.Level]bool{slog.LevelDebug: false, slog.LevelInfo: false, slog.LevelWarn: true, slog.LevelError: true}, want: []string{"wrn", "err"}},
		{level: "error", enabled: map[slog.Level]bool{slog.LevelDebug: false, slog.LevelInfo: false, slog.LevelWarn: false, slog.LevelError: true}, want: []string{"err"}},
	}
	for _, tc := range cases {
		t.Run(tc.level, func(t *testing.T) {
			_, errOut := capture(t)
			log := logger(tc.level)
			for level, want := range tc.enabled {
				if got := log.Enabled(context.Background(), level); got != want {
					t.Fatalf("logger(%q).Enabled(%v) = %v, want %v", tc.level, level, got, want)
				}
			}
			log.Debug("dbg")
			log.Info("inf")
			log.Warn("wrn")
			log.Error("err")
			for _, want := range tc.want {
				if !strings.Contains(errOut.String(), "msg="+want) {
					t.Fatalf("logger(%q) missing %q in %q", tc.level, want, errOut.String())
				}
			}
			if len(strings.Split(strings.TrimSpace(errOut.String()), "\n")) != len(tc.want) {
				t.Fatalf("logger(%q) lines = %q, want %d records", tc.level, errOut.String(), len(tc.want))
			}
		})
	}
}

func TestExitOnErr(t *testing.T) {
	out, errOut := capture(t)
	if got := exitOnErr(nil); got != 0 || out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("exitOnErr(nil) = %d, stdout=%q stderr=%q", got, out.String(), errOut.String())
	}
	if got := exitOnErr(errors.New("boom")); got != 1 {
		t.Fatalf("exitOnErr(err) = %d, want 1", got)
	}
	if !strings.Contains(errOut.String(), "error: boom") {
		t.Fatalf("stderr = %q, want error line", errOut.String())
	}
}
