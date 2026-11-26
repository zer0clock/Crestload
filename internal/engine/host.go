package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"gostress/internal/exec"
	"gostress/internal/model"
	"gostress/internal/scenario"
	"gostress/internal/version"
)

const defaultMaxBodyBytes = 4 << 20

type httpClient struct {
	*http.Client
}

func newHTTPClient(cfg model.RunConfig) *httpClient {
	dialer := &net.Dialer{
		Timeout:   cfg.ConnectTimeout(),
		KeepAlive: 30 * time.Second,
	}
	tr := &http.Transport{
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		MaxIdleConns:           cfg.HTTP.MaxConnsPerHost * 2,
		MaxIdleConnsPerHost:    cfg.HTTP.MaxConnsPerHost,
		MaxConnsPerHost:        cfg.HTTP.MaxConnsPerHost,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		ExpectContinueTimeout:  1 * time.Second,
		DisableCompression:     true,
		ForceAttemptHTTP2:      cfg.HTTP.HTTP2,
		MaxResponseHeaderBytes: 256 << 10,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: cfg.HTTP.TLSInsecureSkipVerify,
		},
	}
	client := &http.Client{Transport: tr}
	if !cfg.HTTP.FollowRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	} else {
		client.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return nil
		}
	}
	return &httpClient{Client: client}
}

func (c *httpClient) closeIdle() {
	if tr, ok := c.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

type activeTx struct {
	name  string
	start time.Time
}

type vuHost struct {
	eng     *Engine
	vuID    int
	iter    int64
	vars    map[string]string
	cookies map[string]map[string]string
	tx      *activeTx
	txCount int
}

func newVUHost(eng *Engine, vuID int) *vuHost {
	vars := make(map[string]string, len(eng.cfg.RunConfig.Variables))
	for k, v := range eng.cfg.RunConfig.Variables {
		vars[k] = v
	}
	return &vuHost{
		eng: eng, vuID: vuID, vars: vars,
		cookies: map[string]map[string]string{},
	}
}

func (h *vuHost) VUID() int               { return h.vuID }
func (h *vuHost) Iteration() int64        { return h.iter }
func (h *vuHost) Vars() map[string]string { return h.vars }
func (h *vuHost) BaseURL() string         { return h.eng.cfg.BaseURL }

func (h *vuHost) Do(ctx context.Context, req *exec.HTTPRequest) *exec.HTTPResponse {
	res := &exec.HTTPResponse{}
	name := req.Name
	if name == "" {
		name = deriveName(req.Method, req.URL)
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = h.eng.cfg.RunConfig.Timeout()
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var body io.Reader
	if len(req.Body) > 0 {
		body = bytes.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(reqCtx, req.Method, req.URL, body)
	if err != nil {
		h.recordError("scenario", model.OutcomeTargetError, err.Error(), "")
		res.Err = err
		res.ErrorClass = "scenario"
		res.Outcome = model.OutcomeTargetError
		return res
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", "gostress/"+version.Version)
	}
	h.applyCookies(httpReq)

	start := time.Now()
	resp, err := h.eng.client.Do(httpReq)
	if resp != nil {
		res.Status = resp.StatusCode
		res.Header = resp.Header
		h.saveCookies(resp)
	}
	if err != nil {
		res.Elapsed = time.Since(start)
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			res.Outcome = model.OutcomeSuccess
			return res
		}
		class, outcome := classifyNetworkError(err)
		res.Err = err
		res.ErrorClass = class
		res.Outcome = outcome
		res.BytesOut = int64(len(req.Body))
		h.recordRequest(name, outcome, res.Elapsed, 0, res.BytesOut, class)
		h.recordError(class, outcome, err.Error(), "")
		return res
	}
	defer resp.Body.Close()

	capture := req.CaptureBody || req.Check != nil
	maxBody := req.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = defaultMaxBodyBytes
	}
	bodyBytes, bytesIn, _, readErr := readResponseBody(resp.Body, capture, maxBody)
	res.Elapsed = time.Since(start)
	res.BytesIn = bytesIn
	res.BytesOut = int64(len(req.Body))
	res.Body = bodyBytes
	if readErr != nil {
		if ctx.Err() != nil && errors.Is(readErr, context.Canceled) {
			res.Outcome = model.OutcomeSuccess
			return res
		}
		class, outcome := classifyNetworkError(readErr)
		res.Err = readErr
		res.ErrorClass = class
		res.Outcome = outcome
		h.recordRequest(name, outcome, res.Elapsed, bytesIn, res.BytesOut, class)
		h.recordError(class, outcome, readErr.Error(), "")
		return res
	}

	outcome := model.OutcomeSuccess
	class := ""
	switch {
	case !statusAllowed(res.Status, req.ExpectedStatus):
		outcome = model.OutcomeTargetError
		class = "status"
	case req.Check != nil:
		if err := req.Check(res); err != nil {
			outcome = model.OutcomeTargetError
			class = checkErrorClass(err)
			res.Err = err
		}
	}
	res.Outcome = outcome
	res.ErrorClass = class
	h.recordRequest(name, outcome, res.Elapsed, bytesIn, res.BytesOut, class)
	if outcome != model.OutcomeSuccess {
		msg := fmt.Sprintf("%s: status %d", name, res.Status)
		sample := truncateString(string(bodyBytes), 512)
		if res.Err != nil {
			msg = name + ": " + res.Err.Error()
		}
		h.recordError(class, outcome, msg, sample)
	}
	return res
}

func (h *vuHost) BeginTransaction(_ context.Context, name string) error {
	if h.tx != nil {
		return fmt.Errorf("nested transactions are not supported (open %q)", h.tx.name)
	}
	h.tx = &activeTx{name: name, start: time.Now()}
	h.txCount++
	return nil
}

func (h *vuHost) EndTransaction(_ context.Context, outcome model.Outcome) {
	if h.tx == nil {
		return
	}
	elapsed := time.Since(h.tx.start)
	h.eng.cfg.Recorder.RecordTransaction(h.tx.name, outcome, elapsed)
	h.tx = nil
}

func (h *vuHost) RecordAutoTransaction(_ context.Context, name string, started time.Time, outcome model.Outcome) {
	if h.tx != nil {
		return
	}
	h.eng.cfg.Recorder.RecordTransaction(name, outcome, time.Since(started))
}

func (h *vuHost) TransactionsStarted() int { return h.txCount }

func (h *vuHost) RecordScriptError(_ context.Context, class string, err error) {
	if class == "" {
		class = "script"
	}
	h.eng.cfg.Recorder.RecordError(class, "scenario", err.Error(), "")
	h.eng.scriptLogf(h, fmt.Sprintf("%s: %v", class, err))
}

func (h *vuHost) Logf(_ context.Context, format string, args ...any) {
	h.eng.scriptLogf(h, fmt.Sprintf(format, args...))
}

func (h *vuHost) recordRequest(name string, outcome model.Outcome, elapsed time.Duration, bytesIn, bytesOut int64, class string) {
	h.eng.cfg.Recorder.RecordRequest(name, outcome, elapsed, bytesIn, bytesOut, class)
}

func (h *vuHost) recordError(class string, outcome model.Outcome, msg, sample string) {
	side := "target"
	if outcome == model.OutcomeGeneratorError {
		side = "generator"
	}
	h.eng.cfg.Recorder.RecordError(class, side, truncateString(msg, 1024), truncateString(sample, 1024))
}

func checkErrorClass(err error) string {
	var ce *scenario.CheckError
	if errors.As(err, &ce) && ce.Class != "" {
		return ce.Class
	}
	return "check"
}

func statusAllowed(status int, expected []int) bool {
	if len(expected) == 0 {
		return status >= 200 && status < 400
	}
	for _, code := range expected {
		if status == code {
			return true
		}
	}
	return false
}

func readResponseBody(r io.Reader, capture bool, limit int64) (body []byte, n int64, truncated bool, err error) {
	if !capture {
		n, err = io.Copy(io.Discard, r)
		return nil, n, false, err
	}
	lr := io.LimitReader(r, limit+1)
	body, err = io.ReadAll(lr)
	if err != nil {
		return nil, int64(len(body)), false, err
	}
	n = int64(len(body))
	if n > limit {
		body = body[:limit]
		truncated = true
	}
	rest, copyErr := io.Copy(io.Discard, r)
	n += rest
	if copyErr != nil && err == nil {
		err = copyErr
	}
	return body, n, truncated, err
}

func deriveName(method, rawURL string) string {
	path := rawURL
	if i := strings.Index(path, "://"); i >= 0 {
		rest := path[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			path = rest[j:]
		} else {
			path = "/"
		}
	}
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	if path == "" {
		path = "/"
	}
	return method + " " + path
}

func truncateString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func classifyNetworkError(err error) (string, model.Outcome) {
	if err == nil {
		return "", model.OutcomeSuccess
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", model.OutcomeTargetError
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return "timeout", model.OutcomeTargetError
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns", model.OutcomeTargetError
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "cannot assign requested address"),
		strings.Contains(s, "only one usage of each socket address"),
		strings.Contains(s, "address already in use"),
		strings.Contains(s, "too many open files"),
		strings.Contains(s, "no buffer space available"),
		strings.Contains(s, "insufficient buffer space"):
		return "local_socket", model.OutcomeGeneratorError
	case strings.Contains(s, "connection refused"):
		return "conn_refused", model.OutcomeTargetError
	case strings.Contains(s, "no such host"):
		return "dns", model.OutcomeTargetError
	case strings.Contains(s, "tls:"):
		return "tls", model.OutcomeTargetError
	case strings.Contains(s, "connection reset"),
		strings.Contains(s, "broken pipe"),
		strings.Contains(s, "unexpected eof"),
		strings.Contains(s, "server closed"),
		strings.Contains(s, "use of closed network connection"):
		return "reset", model.OutcomeTargetError
	default:
		return "network", model.OutcomeTargetError
	}
}

// applyCookies adds the per-VU cookie store for the request host. An explicit
// Cookie header is respected. Cookie domain/path/expiry are intentionally
// simplified: this is a load-testing session jar, not a browser.
func (h *vuHost) applyCookies(req *http.Request) {
	if req.URL == nil || req.Header.Get("Cookie") != "" {
		return
	}
	jar := h.cookies[req.URL.Hostname()]
	if len(jar) == 0 {
		return
	}
	names := make([]string, 0, len(jar))
	for name := range jar {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		if b.Len() > 0 {
			b.WriteString("; ")
		}
		b.WriteString(name)
		b.WriteByte('=')
		b.WriteString(jar[name])
	}
	req.Header.Set("Cookie", b.String())
}

func (h *vuHost) saveCookies(resp *http.Response) {
	if resp == nil || resp.Request == nil || resp.Request.URL == nil {
		return
	}
	host := resp.Request.URL.Hostname()
	// http.Response.Cookies only yields cookies with a valid (non-empty) name.
	for _, cookie := range resp.Cookies() {
		jar := h.cookies[host]
		if jar == nil {
			jar = map[string]string{}
			h.cookies[host] = jar
		}
		jar[cookie.Name] = cookie.Value
	}
}
