
// k6 translation of loadtest/crestload.yaml (HTTP + persistent WebSocket).
// k6 cannot reuse a WebSocket across iterations, so each VU runs one
// long-lived iteration for its protocol group.  The four VU groups are sized
// from the YAML transaction weights 3:1:3:1, preserving the transaction mix.
import http from 'k6/http';
import ws from 'k6/ws';
import { sleep } from 'k6';
import { Counter, Trend } from 'k6/metrics';

const USERS = parseInt(__ENV.USERS || '100', 10);
const RUN_SECONDS = parseInt(__ENV.RUN_SECONDS || '60', 10);
const RUN_MS = RUN_SECONDS * 1000;
const BASE = __ENV.BASE_URL || 'http://192.0.2.107:8080';
const WS_URL = __ENV.WS_URL || 'ws://192.0.2.107:8080/ws';
const WS_FIXED_URL = __ENV.WS_FIXED_URL || 'ws://192.0.2.107:8080/ws?mode=fixed';

const txHttpRead = new Counter('tx_http_read');
const txHttpWrite = new Counter('tx_http_write');
const txWsEcho = new Counter('tx_ws_echo');
const txWsFixed = new Counter('tx_ws_fixed');
const wsLatency = new Trend('ws_latency', true);
const wsErrors = new Counter('ws_errors');
const bodyErrors = new Counter('body_errors');

const nRead = Math.round(USERS * 3 / 8);
const nWrite = Math.round(USERS * 1 / 8);
const nWsEcho = Math.round(USERS * 3 / 8);
const nWsFixed = Math.max(0, USERS - nRead - nWrite - nWsEcho);

function randMs(min, max) {
  return min + Math.random() * (max - min);
}

function sleepMs(min, max) {
  sleep(randMs(min, max) / 1000);
}

function wsBodyError(expected, actual) {
  if (typeof actual !== 'string' || actual.indexOf(expected) < 0) {
    bodyErrors.add(1);
  }
}

function runWS(url, expected, send, txCounter, fixed) {
  const start = Date.now();
  let sentAt = 0;
  let finished = 0;
  const res = ws.connect(url, {}, function (socket) {
    function sendNext() {
      if (Date.now() - start >= RUN_MS) {
        socket.close();
        return;
      }
      sentAt = Date.now();
      socket.send(send);
    }
    socket.on('open', function () { sendNext(); });
    socket.on('message', function (msg) {
      wsLatency.add(Date.now() - sentAt);
      wsBodyError(expected, msg);
      finished++;
      txCounter.add(1);
      if (Date.now() - start >= RUN_MS) {
        socket.close();
        return;
      }
      socket.setTimeout(sendNext, randMs(5, 20));
    });
    socket.on('error', function () { wsErrors.add(1); socket.close(); });
    socket.setTimeout(function () {
      if (Date.now() - start < RUN_MS) {
        wsErrors.add(1);
        socket.close();
      }
    }, RUN_MS + 2000);
  });
  if (res && res.status !== 101) {
    wsErrors.add(1);
  }
  // If the socket died early do not spin up replacement connections.
  const left = RUN_MS - (Date.now() - start);
  if (left > 0) {
    sleep(left / 1000);
  }
}

export function httpRead() {
  const start = Date.now();
  while (Date.now() - start < RUN_MS) {
    const a = http.get(BASE + '/ping', { tags: { tx: 'http-read' } });
    const b = http.get(BASE + '/json', { tags: { tx: 'http-read' } });
    if (a.status !== 200 || String(a.body).indexOf('pong') < 0) bodyErrors.add(1);
    if (b.status !== 200 || String(b.body).indexOf('load-target') < 0) bodyErrors.add(1);
    txHttpRead.add(1);
    sleepMs(10, 30);
  }
}

export function httpWrite() {
  const start = Date.now();
  const params = { headers: { 'Content-Type': 'application/json' }, tags: { tx: 'http-write' } };
  while (Date.now() - start < RUN_MS) {
    const r = http.post(BASE + '/api/echo', '{"hello":"world"}', params);
    if (r.status !== 200 || String(r.body).indexOf('ok') < 0) bodyErrors.add(1);
    txHttpWrite.add(1);
    sleepMs(10, 30);
  }
}

export function wsEcho() {
  runWS(WS_URL, 'hello-loadtarget', 'hello-loadtarget', txWsEcho, false);
}

export function wsFixed() {
  runWS(WS_FIXED_URL, 'ok', 'ignored', txWsFixed, true);
}

export const options = {
  scenarios: {
    http_read: { executor: 'per-vu-iterations', iterations: 1, maxDuration: (RUN_SECONDS + 20) + 's', exec: 'httpRead', vus: nRead },
    http_write: { executor: 'per-vu-iterations', iterations: 1, maxDuration: (RUN_SECONDS + 20) + 's', exec: 'httpWrite', vus: nWrite },
    ws_echo: { executor: 'per-vu-iterations', iterations: 1, maxDuration: (RUN_SECONDS + 20) + 's', exec: 'wsEcho', vus: nWsEcho },
    ws_fixed: { executor: 'per-vu-iterations', iterations: 1, maxDuration: (RUN_SECONDS + 20) + 's', exec: 'wsFixed', vus: nWsFixed },
  },
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
};

export function handleSummary(data) {
  const path = __ENV.SUMMARY_PATH || 'k6-summary.json';
  return {
    [path]: JSON.stringify(data),
    stdout: 'k6 summary written to ' + path + '\n',
  };
}

