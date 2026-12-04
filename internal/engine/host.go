package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

const defaultMaxBodyBytes = 4 << 20

type httpClient struct {
	*http.Client
}

func newHTTPClient(cfg model.RunConfig) (*httpClient, error) {
	transport, _, err := newTransport(cfg)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: transport}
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
	return &httpClient{Client: client}, nil
}

func (c *httpClient) closeIdle() {
	if tr, ok := c.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

type activeTx struct {
	name  string
	group string
	start time.Time
}

type vuHost struct {
	eng      *Engine
	vuID     int
	baseURL  string
	iter     int64
	vars     map[string]string
	cookies  map[string]map[string]string
	tx       *activeTx
	txCount  int
	protocol protocolVU
}

func newVUHost(eng *Engine, vuID int) *vuHost {
	vars := make(map[string]string, len(eng.cfg.RunConfig.Variables))
	for k, v := range eng.cfg.RunConfig.Variables {
		vars[k] = v
	}
	h := &vuHost{
		eng: eng, vuID: vuID, vars: vars,
		baseURL: baseURLForVU(eng.cfg.RunConfig, vuID),
		cookies: map[string]map[string]string{},
	}
	if eng.protocols != nil {
		h.protocol = eng.protocols.NewVU(vuID)
	}
	return h
}

// closeProtocols releases per-VU protocol resources (WebSocket connections,
// Kafka consumers). It is safe to call on a host without protocols.
func (h *vuHost) closeProtocols() {
	if h.protocol != nil {
		h.protocol.Close()
	}
}

func (h *vuHost) VUID() int               { return h.vuID }
func (h *vuHost) Iteration() int64        { return h.iter }
func (h *vuHost) Vars() map[string]string { return h.vars }
func (h *vuHost) BaseURL() string         { return h.baseURL }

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

	httpReq, err := wireRequest(reqCtx, req)
	if err != nil {
		h.recordError("scenario", model.OutcomeTargetError, err.Error(), "")
		res.Err = err
		res.ErrorClass = "scenario"
		res.Outcome = model.OutcomeTargetError
		return res
	}
	if req.Prepared != nil && len(h.cookies) > 0 {
		httpReq.Header = httpReq.Header.Clone()
	}
	h.applyCookies(httpReq)
	if override := h.eng.cfg.RunConfig.HTTP.HostHeader; override != "" {
		httpReq.Host = override
	}

	start := time.Now()
	var trace *requestTiming
	if !h.eng.cfg.RunConfig.HTTP.DisableTiming {
		trace = &requestTiming{start: start}
		httpReq = httpReq.WithContext(trace.attach(httpReq.Context()))
		defer func() { h.recordTiming(trace, time.Since(start)) }()
	}
	resp, err := h.eng.client.Do(httpReq)
	if resp != nil {
		res.Status = resp.StatusCode
		res.Header = resp.Header
		h.saveCookies(resp)
		h.recordStatus(resp.StatusCode)
	}
	if err != nil {
		res.Elapsed = time.Since(start)
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			res.Outcome = model.OutcomeSuccess
			return res
		}
		class, outcome := exec.ClassifyNetworkError(err)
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
		class, outcome := exec.ClassifyNetworkError(readErr)
		res.Err = readErr
		res.ErrorClass = class
		res.Outcome = outcome
		h.recordRequest(name, outcome, res.Elapsed, bytesIn, res.BytesOut, class)
		h.recordGroupRequest(ctx, name, outcome, res.Elapsed)
		h.pushRawRequest(name, outcome, res.Elapsed, bytesIn, res.BytesOut, res.Status)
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
	h.recordGroupRequest(ctx, name, outcome, res.Elapsed)
	h.pushRawRequest(name, outcome, res.Elapsed, bytesIn, res.BytesOut, res.Status)
	if outcome != model.OutcomeSuccess {
		msg := fmt.Sprintf("%s: status %d", name, res.Status)
		sample := exec.TruncateString(string(bodyBytes), 512)
		if res.Err != nil {
			msg = name + ": " + res.Err.Error()
		}
		h.recordError(class, outcome, msg, sample)
	}
	return res
}

func (h *vuHost) BeginTransaction(ctx context.Context, name string) error {
	if h.tx != nil {
		return fmt.Errorf("nested transactions are not supported (open %q)", h.tx.name)
	}
	h.tx = &activeTx{name: name, group: exec.Group(ctx), start: time.Now()}
	h.txCount++
	return nil
}

func (h *vuHost) EndTransaction(ctx context.Context, outcome model.Outcome) {
	if h.tx == nil {
		return
	}
	elapsed := time.Since(h.tx.start)
	// A cancelled parent context means the iteration was aborted before the
	// transaction finished; the protocol layer already skipped the request
	// count. Recording a completed transaction here would inflate TPS with
	// work that never completed, so the sample is dropped. The open
	// transaction is still cleared so a later iteration can start cleanly.
	if ctx.Err() == nil {
		h.eng.cfg.Recorder.RecordTransaction(h.tx.name, outcome, elapsed)
		h.pushRawTransaction(h.tx.name, outcome, elapsed)
		h.recordGroupTransaction(h.tx.group, h.tx.name, outcome, elapsed)
	}
	h.tx = nil
}

func (h *vuHost) RecordAutoTransaction(ctx context.Context, name string, started time.Time, outcome model.Outcome) {
	if h.tx != nil {
		return
	}
	elapsed := time.Since(started)
	h.eng.cfg.Recorder.RecordTransaction(name, outcome, elapsed)
	h.pushRawTransaction(name, outcome, elapsed)
	h.recordGroupTransaction(exec.Group(ctx), name, outcome, elapsed)
}

func (h *vuHost) TransactionsStarted() int { return h.txCount }

func (h *vuHost) RecordScriptError(_ context.Context, class string, err error) {
	if class == "" {
		class = "script"
	}
	h.eng.cfg.Recorder.RecordError(class, "scenario", err.Error(), "")
	h.eng.scriptLogf(h, fmt.Sprintf("%s: %v", class, err))
}

// RecordCustom forwards one user-defined metric sample to the collector.
func (h *vuHost) RecordCustom(name, kind string, value float64) {
	if recorder, ok := h.eng.cfg.Recorder.(CustomRecorder); ok {
		recorder.RecordCustom(name, kind, value)
	}
}

func (h *vuHost) Logf(_ context.Context, format string, args ...any) {
	h.eng.scriptLogf(h, fmt.Sprintf(format, args...))
}

func (h *vuHost) recordStatus(code int) {
	if recorder, ok := h.eng.cfg.Recorder.(StatusRecorder); ok {
		recorder.RecordStatus(code)
	}
}

func (h *vuHost) recordTiming(trace *requestTiming, total time.Duration) {
	recorder, ok := h.eng.cfg.Recorder.(TimingRecorder)
	if !ok {
		return
	}
	dns, connect, tlsPhase, ttfb, transfer := trace.phases(total)
	recorder.RecordTiming(dns, connect, tlsPhase, ttfb, transfer)
}

func (h *vuHost) recordRequest(name string, outcome model.Outcome, elapsed time.Duration, bytesIn, bytesOut int64, class string) {
	// Every completed request (HTTP or protocol) funnels through here, so this
	// is the one place that keeps the generator backoff gate up to date.
	h.eng.shed.record(outcome, class)
	h.eng.cfg.Recorder.RecordRequest(name, outcome, elapsed, bytesIn, bytesOut, class)
}

func (h *vuHost) recordError(class string, outcome model.Outcome, msg, sample string) {
	side := "target"
	if outcome == model.OutcomeGeneratorError {
		side = "generator"
	}
	h.eng.cfg.Recorder.RecordError(class, side, exec.TruncateString(msg, 1024), exec.TruncateString(sample, 1024))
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

// recordGroupRequest attributes one request to the context's metric group.
func (h *vuHost) recordGroupRequest(ctx context.Context, name string, outcome model.Outcome, elapsed time.Duration) {
	group := exec.Group(ctx)
	if group == "" {
		return
	}
	if recorder, ok := h.eng.cfg.Recorder.(GroupRecorder); ok {
		recorder.RecordRequestGroup(group, name, outcome, elapsed)
	}
}

// recordGroupTransaction attributes one transaction to its metric group.
func (h *vuHost) recordGroupTransaction(group, name string, outcome model.Outcome, elapsed time.Duration) {
	if group == "" {
		return
	}
	if recorder, ok := h.eng.cfg.Recorder.(GroupRecorder); ok {
		recorder.RecordTransactionGroup(group, name, outcome, elapsed)
	}
}

// pushRawRequest records one request sample when raw output is enabled.
func (h *vuHost) pushRawRequest(name string, outcome model.Outcome, elapsed time.Duration, bytesIn, bytesOut int64, status int) {
	e := h.eng
	if e.raw == nil || e.rawDisabled.Load() {
		return
	}
	if !shouldSample(e.rawRate, h.vuID, h.iter) {
		return
	}
	e.pushRaw(RawSample{
		At: time.Now().UnixNano(), Kind: RawRequest, Name: name, Outcome: outcome,
		Elapsed: elapsed.Microseconds(), BytesIn: bytesIn, BytesOut: bytesOut, Status: status,
	})
}

// pushRawTransaction records one transaction sample when raw output is enabled.
func (h *vuHost) pushRawTransaction(name string, outcome model.Outcome, elapsed time.Duration) {
	e := h.eng
	if e.raw == nil || e.rawDisabled.Load() {
		return
	}
	e.pushRaw(RawSample{
		At: time.Now().UnixNano(), Kind: RawTransaction, Name: name, Outcome: outcome,
		Elapsed: elapsed.Microseconds(),
	})
}

// baseURLForVU picks the per-VU target when multiple base_urls are configured.
func baseURLForVU(cfg model.RunConfig, vuID int) string {
	if len(cfg.BaseURLs) == 0 {
		return cfg.BaseURL
	}
	total := 0
	for _, target := range cfg.BaseURLs {
		total += target.Weight
	}
	if total <= 0 {
		return cfg.BaseURLs[0].URL
	}
	offset := vuID % total
	index := 0
	for i, target := range cfg.BaseURLs {
		if offset < target.Weight {
			index = i
			break
		}
		offset -= target.Weight
	}
	return cfg.BaseURLs[index].URL
}
