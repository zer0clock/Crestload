package targetmetrics

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"crestload/internal/model"
)

func promServer(t *testing.T, handler func(query string, w http.ResponseWriter)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			http.NotFound(w, r)
			return
		}
		handler(r.URL.Query().Get("query"), w)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestScrapeVectorSum(t *testing.T) {
	var gotHeader string
	server := promServer(t, func(query string, w http.ResponseWriter) {
		gotHeader = query
		switch query {
		case "up":
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"value":[1,"0.5"]},{"value":[1,"0.25"]}]}}`)
		default:
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"value":[1,"3"]}]}}`)
		}
	})
	client := New(model.TargetMetricsConfig{
		URL: server.URL,
		Queries: []model.TargetMetricQuery{
			{Name: "up", Query: "up"},
			{Name: "queue", Query: "queue_depth"},
		},
		Headers: map[string]string{"Authorization": "Bearer t"},
	})
	if client.Interval() != DefaultInterval {
		t.Fatalf("default interval = %v", client.Interval())
	}
	values, err := client.Scrape(context.Background())
	if err != nil {
		t.Fatalf("scrape: %v", err)
	}
	if values["up"] != 0.75 || values["queue"] != 3 {
		t.Fatalf("values = %+v", values)
	}
	if gotHeader != "queue_depth" {
		t.Fatalf("query = %q", gotHeader)
	}
}

func TestClientTimeoutAndBadURL(t *testing.T) {
	client := New(model.TargetMetricsConfig{TimeoutMS: 250, URL: "http://prom"})
	if client.http.Timeout != 250*time.Millisecond {
		t.Fatalf("timeout = %v", client.http.Timeout)
	}
	bad := New(model.TargetMetricsConfig{URL: "http://bad host", Queries: []model.TargetMetricQuery{{Name: "m", Query: "up"}}})
	if _, err := bad.Scrape(context.Background()); err == nil {
		t.Fatal("invalid URL accepted")
	}
}

func TestClientInterval(t *testing.T) {
	client := New(model.TargetMetricsConfig{IntervalSeconds: 2})
	if client.Interval() != 2*time.Second {
		t.Fatalf("interval = %v", client.Interval())
	}
}

func TestScrapeErrors(t *testing.T) {
	cases := []struct {
		name    string
		handler func(w http.ResponseWriter)
	}{
		{"status", func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) }},
		{"invalid json", func(w http.ResponseWriter) { fmt.Fprint(w, "not json") }},
		{"error status", func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"status":"error","error":"bad query"}`)
		}},
		{"error without message", func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"status":"error"}`)
		}},
		{"non vector", func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix"}}`)
		}},
		{"short sample", func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"value":[1]}]}}`)
		}},
		{"non string sample", func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"value":[1,2]}]}}`)
		}},
		{"bad float", func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"value":[1,"abc"]}]}}`)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := promServer(t, func(_ string, w http.ResponseWriter) { tc.handler(w) })
			client := New(model.TargetMetricsConfig{URL: server.URL, Queries: []model.TargetMetricQuery{{Name: "m", Query: "up"}}})
			if _, err := client.Scrape(context.Background()); err == nil {
				t.Fatalf("%s error accepted", tc.name)
			}
		})
	}
	// Network error.
	server := promServer(t, func(string, http.ResponseWriter) {})
	server.Close()
	client := New(model.TargetMetricsConfig{URL: server.URL, Queries: []model.TargetMetricQuery{{Name: "m", Query: "up"}}})
	if _, err := client.Scrape(context.Background()); err == nil {
		t.Fatal("network error accepted")
	}
}

func TestSummarizeAndCap(t *testing.T) {
	queries := []model.TargetMetricQuery{{Name: "a", Query: "a"}, {Name: "b", Query: "b"}}
	samples := []model.TargetSample{
		{Values: map[string]float64{"a": 1}},
		{Values: map[string]float64{"a": 3, "b": 5}},
	}
	stats := Summarize(queries, samples)
	if len(stats) != 2 || stats[0].Min != 1 || stats[0].Max != 3 || stats[0].Mean != 2 || stats[0].Last != 3 || stats[0].Samples != 2 {
		t.Fatalf("stat a = %+v", stats[0])
	}
	if stats[1].Samples != 1 || stats[1].Mean != 5 {
		t.Fatalf("stat b = %+v", stats[1])
	}
	empty := Summarize(queries, nil)
	if empty[0].Min != 0 || empty[0].Samples != 0 {
		t.Fatalf("empty = %+v", empty)
	}
	long := make([]model.TargetSample, maxSamples+10)
	if got := CapSamples(long); len(got) != maxSamples {
		t.Fatalf("capped len = %d", len(got))
	}
	short := make([]model.TargetSample, 3)
	if got := CapSamples(short); len(got) != 3 {
		t.Fatalf("short len = %d", len(got))
	}
}
