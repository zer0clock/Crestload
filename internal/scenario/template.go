package scenario

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// RenderContext carries per-render values.
type RenderContext struct {
	Vars      map[string]string
	VUID      int
	Iteration int64
	RunID     string
	Env       func(string) string
}

// Template is a compiled {{...}} template. It is immutable and safe for
// concurrent use.
type Template struct {
	raw    string
	parts  []templatePart
	static bool
}

type templatePart struct {
	literal string
	name    string
	def     string
	hasDef  bool
}

var uuidFallback atomic.Uint64

// uuidRandRead is crypto/rand.Read, injectable so tests can exercise the
// fallback path deterministically.
var uuidRandRead = rand.Read

// CompileTemplate parses a {{...}} template.
func CompileTemplate(raw string) (*Template, error) {
	t := &Template{raw: raw, static: true}
	for {
		start := strings.Index(raw, "{{")
		if start < 0 {
			if raw != "" {
				t.parts = append(t.parts, templatePart{literal: raw})
			}
			break
		}
		end := strings.Index(raw[start+2:], "}}")
		if end < 0 {
			return nil, fmt.Errorf("unclosed template expression")
		}
		end += start + 2
		if start > 0 {
			t.parts = append(t.parts, templatePart{literal: raw[:start]})
		}
		expr := strings.TrimSpace(raw[start+2 : end])
		if expr == "" {
			return nil, fmt.Errorf("empty template expression")
		}
		p := templatePart{}
		if i := strings.Index(expr, "|"); i >= 0 {
			p.name = strings.TrimSpace(expr[:i])
			p.def = expr[i+1:]
			p.hasDef = true
		} else {
			p.name = expr
		}
		if err := validatePlaceholder(p.name); err != nil {
			return nil, err
		}
		t.parts = append(t.parts, p)
		t.static = false
		raw = raw[end+2:]
	}
	return t, nil
}

func validatePlaceholder(name string) error {
	if name == "" {
		return fmt.Errorf("empty template variable")
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-' {
			continue
		}
		return fmt.Errorf("invalid template variable %q", name)
	}
	return nil
}

// Static returns the literal value and true when no placeholders remain.
func (t *Template) Static() (string, bool) {
	if !t.static {
		return "", false
	}
	return t.raw, true
}

// Raw returns the original template text.
func (t *Template) Raw() string { return t.raw }

// Placeholders returns the placeholder names referenced by the template, in
// source order. Defaults are not included. The returned slice is a copy.
func (t *Template) Placeholders() []string {
	if t.static {
		return nil
	}
	out := make([]string, 0, len(t.parts))
	for _, p := range t.parts {
		if p.name != "" {
			out = append(out, p.name)
		}
	}
	return out
}

// Render evaluates the template. Missing variables without a default are an
// error; callers should treat that as a scenario failure, not a target failure.
func (t *Template) Render(ctx *RenderContext) (string, error) {
	if t.static {
		return t.raw, nil
	}
	var b strings.Builder
	b.Grow(len(t.raw) + 16)
	for _, p := range t.parts {
		if p.name == "" {
			b.WriteString(p.literal)
			continue
		}
		v, found, err := resolvePart(p.name, ctx)
		if err != nil {
			return "", err
		}
		if (!found || v == "") && p.hasDef {
			v, found = p.def, true
		}
		if !found {
			return "", fmt.Errorf("undefined template variable %q", p.name)
		}
		b.WriteString(v)
	}
	return b.String(), nil
}

func resolvePart(name string, ctx *RenderContext) (string, bool, error) {
	switch name {
	case "uuid":
		return newUUID(), true, nil
	case "now_ms":
		return strconv.FormatInt(time.Now().UnixMilli(), 10), true, nil
	case "vu.id":
		if ctx == nil {
			return "", false, fmt.Errorf("vu.id is not available here")
		}
		return strconv.Itoa(ctx.VUID), true, nil
	case "vu.iteration":
		if ctx == nil {
			return "", false, fmt.Errorf("vu.iteration is not available here")
		}
		return strconv.FormatInt(ctx.Iteration, 10), true, nil
	case "run.id":
		if ctx == nil || ctx.RunID == "" {
			return "", false, nil
		}
		return ctx.RunID, true, nil
	}
	if strings.HasPrefix(name, "env.") {
		key := name[4:]
		if key == "" {
			return "", false, nil
		}
		if ctx != nil && ctx.Env != nil {
			if v, ok := os.LookupEnv(key); ok {
				return v, true, nil
			}
			v := ctx.Env(key)
			return v, v != "", nil
		}
		v, ok := os.LookupEnv(key)
		return v, ok, nil
	}
	if strings.HasPrefix(name, "vars.") {
		name = name[5:]
	}
	if ctx != nil && ctx.Vars != nil {
		v, ok := ctx.Vars[name]
		return v, ok, nil
	}
	return "", false, nil
}

func newUUID() string {
	var b [16]byte
	if _, err := uuidRandRead(b[:]); err == nil {
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		var out [36]byte
		hex.Encode(out[0:8], b[0:4])
		out[8] = '-'
		hex.Encode(out[9:13], b[4:6])
		out[13] = '-'
		hex.Encode(out[14:18], b[6:8])
		out[18] = '-'
		hex.Encode(out[19:23], b[8:10])
		out[23] = '-'
		hex.Encode(out[24:36], b[10:16])
		return string(out[:])
	}
	n := uuidFallback.Add(1)
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
}
