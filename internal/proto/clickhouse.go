package proto

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

const defaultMaxBodyBytes = 4 << 20

type clickHouseClient struct {
	client *http.Client
	base   *url.URL
	cfg    exec.ClickHouseConfig
}

func newClickHouseClient(cfg exec.ClickHouseConfig) (*clickHouseClient, error) {
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("clickhouse base_url must be a valid http(s) URL")
	}
	transport := &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConnsPerHost: 64,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
		DisableCompression:  true,
		ForceAttemptHTTP2:   true,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: cfg.TLSSkipVerify,
		},
	}
	return &clickHouseClient{client: &http.Client{Transport: transport}, base: base, cfg: cfg}, nil
}

func (c *clickHouseClient) closeIdle() {
	if tr, ok := c.client.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

func (v *VU) doClickHouse(ctx context.Context, req *exec.ProtocolRequest, conn exec.Connection) *exec.HTTPResponse {
	client, err := v.rt.clickHouseClient(conn)
	if err != nil {
		return generatorFailed("clickhouse_client", err)
	}
	sqlReq := req.SQL
	if sqlReq == nil {
		return generatorFailed("clickhouse_request", errors.New("missing clickhouse request"))
	}
	target := *client.base
	query := target.Query()
	if client.cfg.Database != "" {
		query.Set("database", client.cfg.Database)
	}
	if query.Get("default_format") == "" {
		query.Set("default_format", "JSON")
	}
	for k, value := range client.cfg.Params {
		query.Set(k, value)
	}
	target.RawQuery = query.Encode()

	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(sqlReq.Query))
	httpReq.Header.Set("Content-Type", "text/plain; charset=utf-8")
	for k, value := range client.cfg.Headers {
		httpReq.Header.Set(k, value)
	}
	if client.cfg.Username != "" {
		httpReq.Header.Set("X-ClickHouse-User", client.cfg.Username)
	}
	if client.cfg.Password != "" {
		httpReq.Header.Set("X-ClickHouse-Key", client.cfg.Password)
	}
	start := time.Now()
	resp, err := client.client.Do(httpReq)
	if err != nil {
		class, outcome := classifyExecError(ctx, err, "clickhouse")
		if outcome == model.OutcomeSuccess {
			return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
		}
		return &exec.HTTPResponse{Elapsed: time.Since(start), Err: err, ErrorClass: class, Outcome: outcome, BytesOut: int64(len(sqlReq.Query))}
	}
	defer resp.Body.Close()
	limit := req.MaxBodyBytes
	if limit <= 0 {
		limit = defaultMaxBodyBytes
	}
	body, readBytes, _, readErr := readLimited(resp.Body, req.Capture, limit)
	elapsed := time.Since(start)
	res := &exec.HTTPResponse{
		Status: resp.StatusCode, Header: resp.Header, Elapsed: elapsed,
		Body: body, BytesIn: readBytes, BytesOut: int64(len(sqlReq.Query)),
		Outcome: model.OutcomeSuccess,
	}
	if readErr != nil {
		class, outcome := classifyExecError(ctx, readErr, "clickhouse_read")
		if outcome == model.OutcomeSuccess {
			return &exec.HTTPResponse{Outcome: model.OutcomeSuccess}
		}
		res.Err = readErr
		res.ErrorClass = class
		res.Outcome = outcome
		return res
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Outcome = model.OutcomeTargetError
		res.ErrorClass = "clickhouse_status"
		res.Err = errors.New("clickhouse returned status " + http.StatusText(resp.StatusCode))
	}
	return res
}

// readLimited drains a reader and optionally captures up to limit bytes.
func readLimited(r io.Reader, capture bool, limit int64) (body []byte, n int64, truncated bool, err error) {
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
	rest, _ := io.Copy(io.Discard, r)
	n += rest
	return body, n, truncated, err
}
