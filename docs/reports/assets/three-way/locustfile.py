"""Locust translation of loadtest/crestload.yaml.

Each Locust user mirrors a crestload VU: it picks one of four transactions by
weight 3:1:3:1, keeps one HTTP keep-alive session and two persistent WebSocket
connections, and sleeps 10-30 ms (HTTP) or 5-20 ms (WS) after each transaction.
Locust has no built-in WebSocket client, so WSConn below is a minimal RFC 6455
client over gevent sockets (no thread per connection).
"""
import base64
import os
import random
import socket
import struct
import time
from urllib.parse import urlsplit

import gevent
from locust import FastHttpUser, constant, events, task


class WSConn:
    def __init__(self, url: str):
        u = urlsplit(url)
        self.host = u.hostname
        self.port = u.port or 80
        self.path = u.path or "/"
        if u.query:
            self.path += "?" + u.query
        self.sock = None
        self.buf = b""

    def connect(self):
        s = socket.create_connection((self.host, self.port), timeout=5)
        try:
            s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        except OSError:
            pass
        key = base64.b64encode(os.urandom(16)).decode()
        req = (
            "GET %s HTTP/1.1\r\n"
            "Host: %s:%d\r\n"
            "Upgrade: websocket\r\n"
            "Connection: Upgrade\r\n"
            "Sec-WebSocket-Key: %s\r\n"
            "Sec-WebSocket-Version: 13\r\n\r\n"
        ) % (self.path, self.host, self.port, key)
        s.sendall(req.encode())
        resp = b""
        while b"\r\n\r\n" not in resp:
            chunk = s.recv(4096)
            if not chunk:
                s.close()
                raise ConnectionError("ws handshake closed")
            resp += chunk
            if len(resp) > 65536:
                s.close()
                raise ConnectionError("ws handshake too large")
        head, rest = resp.split(b"\r\n\r\n", 1)
        if b" 101 " not in head.split(b"\r\n", 1)[0]:
            s.close()
            raise ConnectionError("ws handshake status: %r" % head[:80])
        self.sock = s
        self.buf = rest

    def close(self):
        if self.sock is not None:
            try:
                self.sock.close()
            except OSError:
                pass
            self.sock = None
        self.buf = b""

    def _send_frame(self, opcode: int, payload: bytes):
        header = bytearray([0x80 | opcode])
        mask = os.urandom(4)
        n = len(payload)
        if n < 126:
            header.append(0x80 | n)
        elif n < 65536:
            header.append(0x80 | 126)
            header += struct.pack("!H", n)
        else:
            header.append(0x80 | 127)
            header += struct.pack("!Q", n)
        header += mask
        masked = bytearray(n)
        for i, b in enumerate(payload):
            masked[i] = b ^ mask[i & 3]
        self.sock.sendall(bytes(header) + bytes(masked))

    def send_text(self, text: str):
        self._send_frame(0x1, text.encode())

    def _recv_exact(self, n: int) -> bytes:
        while len(self.buf) < n:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise ConnectionError("ws closed")
            self.buf += chunk
        out, self.buf = self.buf[:n], self.buf[n:]
        return out

    def _send_pong(self, payload: bytes):
        self._send_frame(0xA, payload)

    def recv_text(self, timeout=5.0) -> str:
        self.sock.settimeout(timeout)
        msg = bytearray()
        while True:
            b1, b2 = self._recv_exact(2)
            fin = b1 & 0x80
            opcode = b1 & 0x0F
            masked = b2 & 0x80
            n = b2 & 0x7F
            if n == 126:
                n = struct.unpack("!H", self._recv_exact(2))[0]
            elif n == 127:
                n = struct.unpack("!Q", self._recv_exact(8))[0]
            if n > (1 << 20):
                raise ConnectionError("ws frame too large")
            mask = self._recv_exact(4) if masked else None
            payload = self._recv_exact(n)
            if mask:
                payload = bytes(b ^ mask[i & 3] for i, b in enumerate(payload))
            if opcode == 0x8:
                raise ConnectionError("ws close frame")
            if opcode == 0x9:
                self._send_pong(payload)
                continue
            if opcode == 0xA:
                continue
            if opcode in (0x1, 0x2, 0x0):
                msg += payload
                if fin:
                    return msg.decode("utf-8", "replace")
                continue
            raise ConnectionError("ws unexpected opcode %d" % opcode)


class LoadTargetUser(FastHttpUser):
    host = os.environ.get("LOCUST_TARGET", "http://192.0.2.107:8080")
    wait_time = constant(0)
    network_timeout = 5.0
    connection_timeout = 5.0

    def on_start(self):
        base = self.host.rstrip("/")
        if base.startswith("https://"):
            ws_base = "wss://" + base[len("https://"):]
        elif base.startswith("http://"):
            ws_base = "ws://" + base[len("http://"):]
        else:
            ws_base = base
        self.ws_urls = {
            "echo": os.environ.get("WS_URL", ws_base + "/ws"),
            "fixed": os.environ.get("WS_FIXED_URL", ws_base + "/ws?mode=fixed"),
        }
        self.ws = {"echo": None, "fixed": None}

    def on_stop(self):
        for c in self.ws.values():
            if c is not None:
                c.close()

    def _conn(self, key):
        c = self.ws.get(key)
        if c is None:
            c = WSConn(self.ws_urls[key])
            c.connect()
            self.ws[key] = c
        return c

    def _drop(self, key):
        c = self.ws.get(key)
        self.ws[key] = None
        if c is not None:
            c.close()

    def _tx(self, name, t0, exc=None):
        events.request.fire(
            request_type="TX",
            name=name,
            response_time=(time.perf_counter() - t0) * 1000.0,
            response_length=0,
            exception=exc,
            context={},
        )

    @task(3)
    def http_read(self):
        t0 = time.perf_counter()
        exc = None
        try:
            a = self.client.get("/ping", name="GET /ping")
            b = self.client.get("/json", name="GET /json")
            if a.status_code != 200 or b"pong" not in a.content:
                exc = Exception("GET /ping validation failed: %s" % a.status_code)
            elif b.status_code != 200 or b"load-target" not in b.content:
                exc = Exception("GET /json validation failed: %s" % b.status_code)
        except Exception as e:  # noqa: BLE001 - recorded as a transaction failure
            exc = e
        self._tx("http-read", t0, exc)
        gevent.sleep(random.uniform(0.010, 0.030))

    @task(1)
    def http_write(self):
        t0 = time.perf_counter()
        exc = None
        try:
            r = self.client.post(
                "/api/echo",
                data='{"hello":"world"}',
                headers={"Content-Type": "application/json"},
                name="POST /api/echo",
            )
            if r.status_code != 200 or b"ok" not in r.content:
                exc = Exception("POST /api/echo validation failed: %s" % r.status_code)
        except Exception as e:  # noqa: BLE001 - recorded as a transaction failure
            exc = e
        self._tx("http-write", t0, exc)
        gevent.sleep(random.uniform(0.010, 0.030))

    def _ws_tx(self, key, name, payload, expected):
        t0 = time.perf_counter()
        exc = None
        try:
            c = self._conn(key)
            c.send_text(payload)
            msg = c.recv_text(5.0)
            if expected not in msg:
                raise ValueError("%s body mismatch: %r" % (name, msg[:64]))
        except Exception as e:  # noqa: BLE001 - recorded as a request failure
            exc = e
            self._drop(key)
        elapsed = (time.perf_counter() - t0) * 1000.0
        events.request.fire(
            request_type="WS",
            name=name,
            response_time=elapsed,
            response_length=len(expected),
            exception=exc,
            context={},
        )

    @task(3)
    def ws_echo(self):
        self._ws_tx("echo", "ws-echo", "hello-loadtarget", "hello-loadtarget")
        gevent.sleep(random.uniform(0.005, 0.020))

    @task(1)
    def ws_fixed(self):
        self._ws_tx("fixed", "ws-fixed", "ignored", "ok")
        gevent.sleep(random.uniform(0.005, 0.020))
