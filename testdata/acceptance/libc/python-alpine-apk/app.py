import http.server


class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        data = b"hello python alpine\n"
        self.send_response(200)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
