package main

import (
	"fmt"
	"io"
)

func printUsage(w io.Writer) {
	fmt.Fprint(w, `Crestload - Go multi-protocol load testing tool

Usage:
  crestload serve     [flags]   start the web UI and API
  crestload run       [flags]   run a scenario headless
  crestload validate  [flags]   validate a scenario/script file
  crestload selftest  [flags]   measure this machine's generator capacity
  crestload compare   [flags]   diff two report JSON files and detect regressions
  crestload import    [flags]   convert HAR/OpenAPI/cURL into scenario YAML
  crestload version

Run flags:
  --threshold "qps>=1000"   gate assertion, repeatable (global metrics only;
                            request/transaction scopes live in the scenario)
  --report-junit PATH       write a JUnit XML gate report
  --report-html PATH        write a self-contained HTML report
  --json                    print the final report as JSON on stdout
  --env KEY=VALUE           set an environment variable for {{env.X}} templates
  --var KEY=VALUE           set a run variable (overrides scenario variables)
  --executor NAME           constant-vus|ramping-vus|constant-arrival-rate|ramping-arrival-rate
  --stage TARGET,DURATION   load stage, repeatable (e.g. --stage 200,30s)
  --graceful-stop DUR       graceful stop budget for profile runs (default 30s)
  --pre-allocated-vus N     arrival-rate worker pool size
  --warmup SECONDS          exclude leading seconds from the steady-state summary
  --no-http-trace           disable dns/connect/tls/ttfb phase timing
  --pprof ADDR              pprof listener for one run (loopback only)
  --pprof-contention        also sample mutex/block contention (costs CPU)
  --out jsonl:PATH          stream raw samples (jsonl or csv)
  --sample-rate RATE        raw sample rate 0..1 (default 1)
  --raw-max-mb N            max raw output size (default 512)
  --proxy URL               route requests through an HTTP(S) proxy
  --ca-file PATH            custom CA bundle (PEM)
  --cert-file/--key-file    client certificate for mTLS
  --dns-ttl DURATION        cache DNS answers (default off)
  --host-header NAME        override the Host header
  --base-url URL            HTTP target base URL override
  --ws-base-url ORIGIN      WebSocket target origin override (ws:// or wss://)
  --base-urls LIST          weighted targets: url=weight,url2,...
  --no-compression          disable transparent gzip
  --iterations N            stop after N completed iterations (debugging)
  --prometheus-url URL      target Prometheus base URL sampled during the run
  --prometheus-metrics LIST name=expr,... target metrics to sample
  --prometheus-interval D   target metrics scrape interval (default 5s)
  validate --print-plan     print the compiled execution plan as JSON

Exit codes: 0 ok, 1 error, 2 usage, 99 threshold failed, 108 threshold aborted.

Common:
  Data is stored under --data-dir (default ./data).
  The web UI listens on 127.0.0.1:8089 by default and has no authentication.
`)
}
