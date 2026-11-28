#!/usr/bin/env python3
"""Stands in, on 127.0.0.1, for the two services the real job talks to: the
forecast (/forecast, or /forecast?days=2 for a broken one) and a page host
that takes data with one key and serves it with another, as hart does.

  stand-in.py <port> <write-key> <read-key>
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import parse_qs, urlsplit

from fake_forecast import forecast

PORT, WRITE_KEY, READ_KEY = int(sys.argv[1]), sys.argv[2], sys.argv[3]
page = {"data": b"{}"}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, code, body):
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        url = urlsplit(self.path)
        if url.path == "/forecast":
            days = int(parse_qs(url.query).get("days", ["5"])[0])
            return self.reply(200, json.dumps(forecast(days=days), ensure_ascii=False).encode())
        if url.path == "/page/data.json":
            if self.headers.get("x-hart-read-key") != READ_KEY:
                return self.reply(401, b'{"error":"read key required"}')
            return self.reply(200, page["data"])
        self.reply(404, b'{"error":"no such page"}')

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        if self.path != "/page/data":
            return self.reply(404, b'{"error":"no such page"}')
        if self.headers.get("x-hart-owner-key") != WRITE_KEY:
            return self.reply(403, b'{"error":"write key required"}')
        page["data"] = body
        self.reply(200, b'{"ok":true}')


HTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
