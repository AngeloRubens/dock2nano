import http.server
import socket


def incr():
    with socket.create_connection(("redis", 6379), timeout=3) as s:
        s.sendall(b"*2\r\n$4\r\nINCR\r\n$4\r\nhits\r\n")
        reply = s.recv(64)
    return reply.decode().strip().lstrip(":")


class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        try:
            data, code = ("hits: " + incr() + "\n").encode(), 200
        except Exception as error:
            data, code = ("redis error: %s\n" % error).encode(), 500
        self.send_response(code)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
