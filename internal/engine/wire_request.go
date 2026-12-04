package engine

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"crestload/internal/exec"
	"crestload/internal/version"
)

func wireRequest(ctx context.Context, req *exec.HTTPRequest) (*http.Request, error) {
	if template := req.Prepared; template != nil {
		r := template.WithContext(ctx)
		if template.GetBody != nil {
			// NewRequestWithContext installed a bytes.Reader factory that always succeeds.
			r.Body, _ = template.GetBody()
		}
		return r, nil
	}
	var body io.Reader
	if len(req.Body) > 0 {
		body = bytes.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, req.URL, body)
	if err != nil {
		return nil, err
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", "crestload/"+version.Version)
	}
	return httpReq, nil
}
