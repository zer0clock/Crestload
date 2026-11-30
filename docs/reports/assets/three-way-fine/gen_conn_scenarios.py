#!/usr/bin/env python3
"""Generate the connection-count control scenarios.

connN.yaml gives every VU exactly N TCP connections:
  1 HTTP keep-alive  +  (N-1) persistent WebSocket connections.

The WebSocket work is constant (total weight 4) across N=2..5 and is spread
over N-1 distinct URLs (/ws?ch=0..N-2), so only the connection count changes.
conn1 is HTTP-only (no WebSocket), kept as the "cheapest possible" baseline.
"""
import os

OUT_DIR = os.environ.get("CONN_OUT", "/opt/bench/scenarios")


def ws_endpoint(idx, weight):
    return """  - name: ws-echo-%d
    weight: %d
    wait_ms: {min_ms: 5, max_ms: 20}
    steps:
      - endpoint: ws-%d
""" % (idx, weight, idx)


def build(n):
    parts = []
    parts.append("""version: 2
name: conn-%d
description: 每个 VU 固定 %d 条 TCP 连接（1 HTTP keep-alive + %d WebSocket）

defaults:
  base_url: "{{env.BASE_URL|http://127.0.0.1:8080}}"
  timeout_ms: 5000
  headers:
    Content-Type: application/json

endpoints:
  - name: http-ping
    protocol: http
    group: http
    http:
      method: GET
      path: /ping
      expect: {status: [200], body_contains: pong}

  - name: http-json
    protocol: http
    group: http
    http:
      method: GET
      path: /json
      expect: {status: [200], body_contains: load-target}

  - name: http-echo
    protocol: http
    group: http
    http:
      method: POST
      path: /api/echo
      body: '{"hello":"world"}'
      expect: {status: [200], body_contains: ok}
""" % (n, n, n - 1))

    for i in range(n - 1):
        parts.append("""  - name: ws-%d
    protocol: websocket
    websocket:
      url: "{{env.WS_URL|ws://127.0.0.1:8080/ws}}?ch=%d"
      send_type: text
      send: "hello-loadtarget"
      expect:
        body_contains: hello-loadtarget
      reuse: true
      timeout_ms: 5000
""" % (i, i))

    parts.append("""
transactions:
  - name: http-read
    group: http
    weight: 3
    wait_ms: {min_ms: 10, max_ms: 30}
    steps:
      - endpoint: http-ping
      - endpoint: http-json

  - name: http-write
    group: http
    weight: 1
    wait_ms: {min_ms: 10, max_ms: 30}
    steps:
      - endpoint: http-echo
""")

    ws_weights = {2: [4], 3: [3, 1], 4: [2, 1, 1], 5: [1, 1, 1, 1]}.get(n, [])
    for i, w in enumerate(ws_weights):
        parts.append(ws_endpoint(i, w))
    return "".join(parts)


def main():
    for n in range(1, 6):
        path = os.path.join(OUT_DIR, "conn%d.yaml" % n)
        with open(path, "w") as f:
            f.write(build(n))
        print("wrote", path)


if __name__ == "__main__":
    main()
