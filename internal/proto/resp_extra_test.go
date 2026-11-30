package proto

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

type failingWriter struct{ err error }

func (f failingWriter) Write([]byte) (int, error) { return 0, f.err }

type flushFailWriter struct {
	accept bool
	err    error
}

func (w *flushFailWriter) Write(p []byte) (int, error) {
	if w.accept {
		return len(p), nil
	}
	return 0, w.err
}

func TestRESPWriteErrors(t *testing.T) {
	boom := errors.New("write boom")
	w := bufio.NewWriterSize(failingWriter{err: boom}, 1024)
	if err := writeRESPCommand(w, "SET", []string{"k", "v"}); err == nil {
		t.Fatal("write error ignored")
	}
	// Write succeeds, flush reports the error.
	buffered := bufio.NewWriterSize(&flushFailWriter{accept: false, err: boom}, 64*1024)
	if err := writeRESPCommand(buffered, "SET", []string{"k"}); err == nil {
		t.Fatal("flush error ignored")
	}
}

func TestRESPReadLineErrors(t *testing.T) {
	cases := []string{
		"+abc",     // EOF before newline
		"-",        // error prefix without a line
		":",        // integer prefix without a line
		"$",        // bulk prefix without a line
		"*",        // array prefix without a line
		"$5\r\nab", // truncated bulk
		"*1\r\n+",  // nested line error
	}
	for _, input := range cases {
		if _, err := readRESPReply(bufio.NewReader(strings.NewReader(input))); err == nil {
			t.Fatalf("input %q accepted", input)
		}
	}
}
