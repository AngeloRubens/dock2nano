import socket
import time
from http.server import BaseHTTPRequestHandler, HTTPServer


def memcached(commands):
    last = None
    for _ in range(60):
        try:
            with socket.create_connection(("cache", 11211), timeout=5) as conn:
                conn.sendall(commands)
                time.sleep(0.2)
                return conn.recv(4096)
        except OSError as error:
            last = error
            time.sleep(1)
    raise last


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        try:
            memcached(b"set greeting 0 0 5\r\nhello\r\n")
            answer = memcached(b"get greeting\r\n").decode()
            body = ("memcached says " + answer.split("\r\n")[1]).encode()
            status = 200
        except Exception as error:
            body = ("memcached unreachable: %s" % error).encode()
            status = 502
        self.send_response(status)
        self.send_header("Content-Type", "text/plain")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


HTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
