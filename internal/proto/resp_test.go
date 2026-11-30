package proto

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRESPEncoding(t *testing.T) {
	var out bytes.Buffer
	w := bufio.NewWriter(&out)
	if err := writeRESPCommand(w, "SET", []string{"key", "value"}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	want := "*3\r\n$3\r\nSET\r\n$3\r\nkey\r\n$5\r\nvalue\r\n"
	if out.String() != want {
		t.Fatalf("encoded = %q", out.String())
	}
}

func TestRESPDecoding(t *testing.T) {
	cases := []struct {
		input string
		want  any
	}{
		{"+OK\r\n", "OK"},
		{":42\r\n", int64(42)},
		{"$5\r\nhello\r\n", "hello"},
		{"$-1\r\n", nil},
		{"*2\r\n$1\r\na\r\n:1\r\n", []any{"a", int64(1)}},
		{"*1\r\n*-1\r\n", []any{nil}},
		{"*-1\r\n", nil},
		{"+\r\n", ""},
		{"$0\r\n\r\n", ""},
	}
	for _, tc := range cases {
		got, err := readRESPReply(bufio.NewReader(strings.NewReader(tc.input)))
		if err != nil {
			t.Fatalf("decode %q: %v", tc.input, err)
		}
		if !respEqual(got, tc.want) {
			t.Fatalf("decode %q = %#v, want %#v", tc.input, got, tc.want)
		}
	}
}

func respEqual(a, b any) bool {
	switch av := a.(type) {
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !respEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	default:
		return a == b
	}
}

func TestRESPErrorReply(t *testing.T) {
	_, err := readRESPReply(bufio.NewReader(strings.NewReader("-WRONGTYPE bad\r\n")))
	var serverErr *redisError
	if !errors.As(err, &serverErr) || serverErr.message != "WRONGTYPE bad" {
		t.Fatalf("server error = %v", err)
	}
	if serverErr.Error() != "WRONGTYPE bad" {
		t.Fatalf("error text = %q", serverErr.Error())
	}
}

func TestRESPInvalidReplies(t *testing.T) {
	cases := []string{
		"!bad\r\n",
		"$x\r\n",
		":x\r\n",
		"*x\r\n",
		"$3 abc\r\n",
		"$3\r\nabcXX",
		"+no-crlf\n",
		"\r\n",
	}
	for _, input := range cases {
		if _, err := readRESPReply(bufio.NewReader(strings.NewReader(input))); err == nil {
			t.Fatalf("invalid reply %q accepted", input)
		}
	}
	if _, err := readRESPReply(bufio.NewReader(strings.NewReader(""))); err == nil {
		t.Fatal("EOF accepted")
	}
	long := "+" + strings.Repeat("x", maxRESPLineBytes) + "\r\n"
	if _, err := readRESPReply(bufio.NewReader(strings.NewReader(long))); err == nil {
		t.Fatal("long line accepted")
	}
	bigBulk := "$" + strings.Repeat("9", 9) + "\r\n"
	if _, err := readRESPReply(bufio.NewReader(strings.NewReader(bigBulk))); err == nil {
		t.Fatal("oversized bulk accepted")
	}
	bigArray := "*99999999\r\n"
	if _, err := readRESPReply(bufio.NewReader(strings.NewReader(bigArray))); err == nil {
		t.Fatal("oversized array accepted")
	}
	nested := strings.Repeat("*1\r\n", maxRESPDepth+2) + "+x\r\n"
	if _, err := readRESPReply(bufio.NewReader(strings.NewReader(nested))); err == nil {
		t.Fatal("deep nesting accepted")
	}
}

func TestRedisErrorClass(t *testing.T) {
	cases := map[string]string{
		"ERR unknown command":   "err",
		"WRONGTYPE Operation":   "wrongtype",
		"NOAUTH Authentication": "noauth",
		"!!!":                   "error",
	}
	for message, want := range cases {
		if got := redisErrorClass(message); got != want {
			t.Fatalf("class(%q) = %q, want %q", message, got, want)
		}
	}
}
