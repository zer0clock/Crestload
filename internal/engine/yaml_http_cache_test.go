package engine

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"crestload/internal/exec"
	"crestload/internal/scenario"
)

func TestRequestValuesAcrossIterations(t *testing.T) {
	for _, field := range []string{"url", "body", "scenario header", "step header", "static"} {
		t.Run(field, func(t *testing.T) {
			host := newStubHost()
			scn := &scenario.Scenario{}
			x := newCovExecutor(t, scn, host)
			step := &scenario.RequestStep{Name: "get", URL: mustTpl(t, "/x"), Method: "POST", Body: mustTpl(t, "text")}
			dynamic := mustTpl(t, "{{vars.token}}")
			switch field {
			case "url":
				step.URL = dynamic
			case "body":
				step.Body = dynamic
			case "scenario header":
				scn.Headers = map[string]*scenario.Template{"Token": dynamic}
			case "step header":
				step.Headers = map[string]*scenario.Template{"Token": dynamic}
			}
			for i := 1; i <= 2; i++ {
				token := fmt.Sprintf("token%d", i)
				host.vars["token"] = token
				if _, err := x.execRequest(context.Background(), step); err != nil {
					t.Fatal(err)
				}
				req := host.reqs[i-1]
				switch field {
				case "url":
					if req.URL != host.base+"/"+token {
						t.Fatal(req.URL)
					}
				case "body":
					if string(req.Body) != token {
						t.Fatal(string(req.Body))
					}
				case "scenario header", "step header":
					if req.Headers["Token"] != token {
						t.Fatal(req.Headers)
					}
				case "static":
					if req.URL != host.base+"/x" || string(req.Body) != "text" {
						t.Fatal(req)
					}
				}
			}
			if field == "static" && host.reqs[0] != host.reqs[1] {
				t.Fatal("literal request was rebuilt")
			}
		})
	}
}

func TestSharedTemplatesKeepVUTargetsAndExtractionsIndependent(t *testing.T) {
	firstHost := newStubHost()
	first := newCovExecutor(t, &scenario.Scenario{}, firstHost)
	step := &scenario.RequestStep{URL: mustTpl(t, "/login"), Method: "GET", Extractors: []scenario.Extractor{{Name: "token", Expr: "Authorization", Kind: scenario.ExtractHeader, Required: true}}}
	build := func(x *yamlExecutor, h *stubHost) *exec.HTTPRequest {
		if _, err := x.execRequest(t.Context(), step); err != nil {
			t.Fatal(err)
		}
		return h.reqs[len(h.reqs)-1]
	}
	a := build(first, firstHost)
	for i, base := range []string{firstHost.base, "http://another.test"} {
		host := newStubHost()
		host.base = base
		raw, err := first.factory.NewVU(i+2, host)
		if err != nil {
			t.Fatal(err)
		}
		b := build(raw.(*yamlExecutor), host)
		if b.Prepared == nil || (a.Prepared == b.Prepared) != (base == firstHost.base) || b.URL != base+"/login" {
			t.Fatalf("incorrect literal sharing for %s", base)
		}
		if err := b.Check(&exec.HTTPResponse{Status: 200, Header: http.Header{"Authorization": {"session"}}}); err != nil {
			t.Fatal(err)
		}
		if host.vars["token"] != "session" || firstHost.vars["token"] != "" {
			t.Fatal("extraction crossed VUs")
		}
	}
}
