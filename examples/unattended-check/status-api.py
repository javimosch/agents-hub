#!/usr/bin/env python3
"""A stand-in service for the example, on 127.0.0.1. Its values are random each
time it starts, so an agent cannot know them without looking."""
import json
import secrets
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

PAGES = {
    "/version": {"version": secrets.token_hex(6)},
    "/queue": {"queue": secrets.randbelow(900) + 100},
}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        body = json.dumps(PAGES.get(self.path, {"error": "no such page"})).encode()
        self.send_response(200 if self.path in PAGES else 404)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


HTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
