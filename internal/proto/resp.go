package proto

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// RESP (REdis Serialization Protocol v2) limits.
const (
	maxRESPLineBytes  = 64 << 10
	maxRESPBulkBytes  = 16 << 20
	maxRESPArrayItems = 1 << 20
	maxRESPDepth      = 8
)

// redisError is a server-side error reply.
type redisError struct{ message string }

func (e *redisError) Error() string { return e.message }

// writeRESPCommand encodes one command as a RESP array of bulk strings. The
// command is assembled in memory and written once so a slow socket costs one
// syscall per command.
func writeRESPCommand(w *bufio.Writer, command string, args []string) error {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "*%d\r\n", len(args)+1)
	writeRESPBulk(&buf, command)
	for _, arg := range args {
		writeRESPBulk(&buf, arg)
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		return err
	}
	return w.Flush()
}

// writeRESPBulk appends one bulk string to buf; bytes.Buffer writes never fail.
func writeRESPBulk(buf *bytes.Buffer, value string) {
	fmt.Fprintf(buf, "$%d\r\n", len(value))
	buf.WriteString(value)
	buf.WriteString("\r\n")
}

// readRESPReply parses one reply into string/int64/[]any/nil or *redisError.
func readRESPReply(r *bufio.Reader) (any, error) {
	return readRESPValue(r, 0)
}

func readRESPValue(r *bufio.Reader, depth int) (any, error) {
	if depth > maxRESPDepth {
		return nil, errors.New("resp: nesting too deep")
	}
	prefix, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	switch prefix {
	case '+':
		return readRESPLine(r)
	case '-':
		line, err := readRESPLine(r)
		if err != nil {
			return nil, err
		}
		return nil, &redisError{message: line}
	case ':':
		line, err := readRESPLine(r)
		if err != nil {
			return nil, err
		}
		value, err := strconv.ParseInt(line, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("resp: invalid integer %q", line)
		}
		return value, nil
	case '$':
		line, err := readRESPLine(r)
		if err != nil {
			return nil, err
		}
		length, err := strconv.Atoi(line)
		if err != nil {
			return nil, fmt.Errorf("resp: invalid bulk length %q", line)
		}
		if length < 0 {
			return nil, nil
		}
		if length > maxRESPBulkBytes {
			return nil, fmt.Errorf("resp: bulk length %d exceeds limit", length)
		}
		buf := make([]byte, length+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		if buf[length] != '\r' || buf[length+1] != '\n' {
			return nil, errors.New("resp: bulk value missing CRLF")
		}
		return string(buf[:length]), nil
	case '*':
		line, err := readRESPLine(r)
		if err != nil {
			return nil, err
		}
		count, err := strconv.Atoi(line)
		if err != nil {
			return nil, fmt.Errorf("resp: invalid array length %q", line)
		}
		if count < 0 {
			return nil, nil
		}
		if count > maxRESPArrayItems {
			return nil, fmt.Errorf("resp: array length %d exceeds limit", count)
		}
		out := make([]any, 0, count)
		for i := 0; i < count; i++ {
			value, err := readRESPValue(r, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("resp: unsupported reply prefix %q", prefix)
	}
}

func readRESPLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	if len(line) > maxRESPLineBytes {
		return "", errors.New("resp: line too long")
	}
	if len(line) < 2 || line[len(line)-2] != '\r' {
		return "", errors.New("resp: line missing CRLF")
	}
	return line[:len(line)-2], nil
}
