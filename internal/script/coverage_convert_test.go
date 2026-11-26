package script

import (
	"math"
	"strings"
	"testing"

	"go.starlark.net/starlark"
)

func expectConvertError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err, want)
	}
}

func TestIntValueErrors(t *testing.T) {
	if _, err := intValue(starlark.String("x")); err == nil || !strings.Contains(err.Error(), "want int") {
		t.Fatalf("type error = %v", err)
	}
	big := starlark.MakeUint64(math.MaxUint64)
	if _, err := intValue(big); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("range error = %v", err)
	}
	if n, err := intValue(starlark.MakeInt(7)); err != nil || n != 7 {
		t.Fatalf("intValue(7) = %d/%v", n, err)
	}
	if _, err := int64Value(starlark.String("x")); err == nil || !strings.Contains(err.Error(), "want int") {
		t.Fatalf("int64 type error = %v", err)
	}
	if _, err := int64Value(big); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("int64 range error = %v", err)
	}
}

func TestFloatValueBranches(t *testing.T) {
	if got, err := floatValue(starlark.MakeInt(4)); err != nil || got != 4 {
		t.Fatalf("int floatValue = %v/%v", got, err)
	}
	if got, err := floatValue(starlark.Float(1.5)); err != nil || got != 1.5 {
		t.Fatalf("float floatValue = %v/%v", got, err)
	}
	if _, err := floatValue(starlark.MakeUint64(math.MaxUint64)); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("big int floatValue error = %v", err)
	}
	if _, err := floatValue(starlark.String("x")); err == nil || !strings.Contains(err.Error(), "want int or float") {
		t.Fatalf("type floatValue error = %v", err)
	}
}

func TestBoolValueBranches(t *testing.T) {
	for _, tc := range []struct {
		in   starlark.Value
		want bool
	}{
		{starlark.True, true},
		{starlark.False, false},
		{starlark.None, false},
	} {
		got, err := boolValue(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("boolValue(%v) = %v/%v", tc.in, got, err)
		}
	}
	if _, err := boolValue(starlark.MakeInt(1)); err == nil || !strings.Contains(err.Error(), "want bool") {
		t.Fatalf("type boolValue error = %v", err)
	}
}

func TestSecondsToMillisBranches(t *testing.T) {
	if ms, err := secondsToMillis("f", "p", starlark.MakeInt(2)); err != nil || ms != 2000 {
		t.Fatalf("secondsToMillis(2) = %d/%v", ms, err)
	}
	if ms, err := secondsToMillis("f", "p", starlark.Float(0.5)); err != nil || ms != 500 {
		t.Fatalf("secondsToMillis(0.5) = %d/%v", ms, err)
	}
	expectConvertError(t, mustErr(secondsToMillis("f", "p", starlark.String("x"))), "want int or float")
	expectConvertError(t, mustErr(secondsToMillis("f", "p", starlark.Float(math.NaN()))), "finite")
	expectConvertError(t, mustErr(secondsToMillis("f", "p", starlark.Float(math.Inf(1)))), "finite")
	expectConvertError(t, mustErr(secondsToMillis("f", "p", starlark.Float(-1))), ">= 0")
	expectConvertError(t, mustErr(secondsToMillis("f", "p", starlark.Float(maxWaitMS/1000+1))), "must be <=")
}

func TestSecondsToDurationBranches(t *testing.T) {
	if sec, err := secondsToDuration("f", starlark.Float(1.5), 3600); err != nil || sec != 1.5 {
		t.Fatalf("secondsToDuration(1.5) = %v/%v", sec, err)
	}
	expectConvertError(t, mustErr(secondsToDuration("f", starlark.String("x"), 10)), "want int or float")
	expectConvertError(t, mustErr(secondsToDuration("f", starlark.Float(math.NaN()), 10)), "finite")
	expectConvertError(t, mustErr(secondsToDuration("f", starlark.Float(math.Inf(-1)), 10)), "finite")
	expectConvertError(t, mustErr(secondsToDuration("f", starlark.Float(-1), 10)), ">= 0")
	expectConvertError(t, mustErr(secondsToDuration("f", starlark.Float(11), 10)), "must be <=")
}

func mustErr(_ any, err error) error { return err }

func TestStringsDictBranches(t *testing.T) {
	if got, err := stringsDict("f", nil); err != nil || got != nil {
		t.Fatalf("nil dict = %v/%v", got, err)
	}
	if got, err := stringsDict("f", starlark.None); err != nil || got != nil {
		t.Fatalf("None dict = %v/%v", got, err)
	}
	if _, err := stringsDict("f", starlark.MakeInt(1)); err == nil || !strings.Contains(err.Error(), "headers must be a dict") {
		t.Fatalf("non-dict error = %v", err)
	}
	if got, err := stringsDict("f", starlark.NewDict(0)); err != nil || got != nil {
		t.Fatalf("empty dict = %v/%v", got, err)
	}
	badKey := starlark.NewDict(1)
	badKey.SetKey(starlark.MakeInt(1), starlark.String("v"))
	if _, err := stringsDict("f", badKey); err == nil || !strings.Contains(err.Error(), "header name") {
		t.Fatalf("bad key error = %v", err)
	}
	badVal := starlark.NewDict(1)
	badVal.SetKey(starlark.String("X"), starlark.MakeInt(1))
	if _, err := stringsDict("f", badVal); err == nil || !strings.Contains(err.Error(), "value") {
		t.Fatalf("bad value error = %v", err)
	}
	okDict := starlark.NewDict(2)
	okDict.SetKey(starlark.String("A"), starlark.String("1"))
	okDict.SetKey(starlark.String("B"), starlark.String("2"))
	got, err := stringsDict("f", okDict)
	if err != nil || got["A"] != "1" || got["B"] != "2" {
		t.Fatalf("ok dict = %v/%v", got, err)
	}
}

func TestBytesValueBranches(t *testing.T) {
	for _, v := range []starlark.Value{nil, starlark.None, starlark.String("")} {
		if got, err := bytesValue("f", v); err != nil || got != nil {
			t.Fatalf("bytesValue(%v) = %q/%v", v, got, err)
		}
	}
	if got, err := bytesValue("f", starlark.String("abc")); err != nil || string(got) != "abc" {
		t.Fatalf("string body = %q/%v", got, err)
	}
	if got, err := bytesValue("f", starlark.Bytes("raw")); err != nil || string(got) != "raw" {
		t.Fatalf("bytes body = %q/%v", got, err)
	}
	if _, err := bytesValue("f", starlark.MakeInt(1)); err == nil || !strings.Contains(err.Error(), "body must be a string") {
		t.Fatalf("body type error = %v", err)
	}
}

func TestIntListValueBranches(t *testing.T) {
	if got, err := intListValue("f", nil); err != nil || got != nil {
		t.Fatalf("nil list = %v/%v", got, err)
	}
	if got, err := intListValue("f", starlark.MakeInt(204)); err != nil || len(got) != 1 || got[0] != 204 {
		t.Fatalf("single int = %v/%v", got, err)
	}
	if _, err := intListValue("f", starlark.MakeUint64(math.MaxUint64)); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("single big int error = %v", err)
	}
	if got, err := intListValue("f", starlark.NewList(nil)); err != nil || got != nil {
		t.Fatalf("empty list = %v/%v", got, err)
	}
	ok := starlark.NewList([]starlark.Value{starlark.MakeInt(200), starlark.MakeInt(201)})
	if got, err := intListValue("f", ok); err != nil || len(got) != 2 || got[1] != 201 {
		t.Fatalf("int list = %v/%v", got, err)
	}
	if _, err := intListValue("f", starlark.Bool(true)); err == nil || !strings.Contains(err.Error(), "must be an int or a list") {
		t.Fatalf("non-indexable error = %v", err)
	}
	bad := starlark.NewList([]starlark.Value{starlark.String("x")})
	if _, err := intListValue("f", bad); err == nil || !strings.Contains(err.Error(), "expect_status[0]") {
		t.Fatalf("element error = %v", err)
	}
}
