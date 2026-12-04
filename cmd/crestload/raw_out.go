package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"crestload/internal/engine"
)

// rawWriter streams raw samples to a file. It is only called from the engine
// background drain goroutine, never from the request path.
type rawWriter struct {
	file     *os.File
	buf      *bufio.Writer
	format   string
	maxBytes int64
	written  int64
	csv      *csv.Writer
}

// newRawWriter parses "jsonl:PATH" or "csv:PATH".
func newRawWriter(spec string, maxBytes int64) (*rawWriter, error) {
	format, path, ok := strings.Cut(strings.TrimSpace(spec), ":")
	if !ok || path == "" {
		return nil, errors.New("--out must look like jsonl:PATH or csv:PATH")
	}
	format = strings.ToLower(format)
	if format != "jsonl" && format != "csv" {
		return nil, fmt.Errorf("unsupported --out format %q (want jsonl or csv)", format)
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create raw output dir: %w", err)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("create raw output: %w", err)
	}
	writer := newRawWriterTo(file, format, maxBytes)
	writer.file = file
	return writer, nil
}

// newRawWriterTo builds a writer over an arbitrary sink (used by tests to
// exercise write failures).
func newRawWriterTo(sink io.Writer, format string, maxBytes int64) *rawWriter {
	buf := bufio.NewWriterSize(sink, 64<<10)
	writer := &rawWriter{buf: buf, format: format, maxBytes: maxBytes}
	if format == "csv" {
		writer.csv = csv.NewWriter(buf)
		// The header is buffered; a write error surfaces on Sink/Close.
		_ = writer.csv.Write([]string{"t", "kind", "name", "outcome", "elapsed_us", "bytes_in", "bytes_out", "status"})
	}
	return writer
}

// Sink implements the engine raw sample sink.
func (w *rawWriter) Sink(samples []engine.RawSample) error {
	for _, sample := range samples {
		if err := w.write(sample); err != nil {
			return err
		}
		if w.maxBytes > 0 && w.written >= w.maxBytes {
			return fmt.Errorf("raw output exceeded %d bytes", w.maxBytes)
		}
	}
	return nil
}

func (w *rawWriter) write(sample engine.RawSample) error {
	if w.format == "csv" {
		record := []string{
			time.Unix(0, sample.At).UTC().Format(time.RFC3339Nano),
			rawKindName(sample.Kind),
			sample.Name,
			string(sample.Outcome),
			strconv.FormatInt(sample.Elapsed, 10),
			strconv.FormatInt(sample.BytesIn, 10),
			strconv.FormatInt(sample.BytesOut, 10),
			strconv.Itoa(sample.Status),
		}
		if err := w.csv.Write(record); err != nil {
			return err
		}
		w.written += int64(len(strings.Join(record, ",")))
		return nil
	}
	data, _ := json.Marshal(sample)
	data = append(data, '\n')
	n, err := w.buf.Write(data)
	w.written += int64(n)
	return err
}

func rawKindName(kind engine.RawKind) string {
	if kind == engine.RawTransaction {
		return "transaction"
	}
	return "request"
}

// Close flushes and closes the output file.
func (w *rawWriter) Close() error {
	var firstErr error
	if w.csv != nil {
		w.csv.Flush()
		if err := w.csv.Error(); err != nil {
			firstErr = err
		}
	}
	if err := w.buf.Flush(); err != nil && firstErr == nil {
		firstErr = err
	}
	if w.file != nil {
		if err := w.file.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// closeRawOutput flushes a raw output file and reports failures on stderr.
func closeRawOutput(closer io.Closer) {
	if err := closer.Close(); err != nil {
		fmt.Fprintln(stderr, "raw output close:", err)
	}
}

var _ io.Closer = (*rawWriter)(nil)
