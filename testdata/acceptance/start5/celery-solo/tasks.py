import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

from celery import Celery, signals

app = Celery("tasks", broker="memory://", backend="cache+memory://")
app.conf.broker_connection_retry_on_startup = True
done = {}


@app.task
def add(x, y):
    done["sum"] = x + y
    return x + y


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = ("celery add %s" % done.get("sum", "pending")).encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


@signals.worker_init.connect
def start_http(**kwargs):
    server = HTTPServer(("0.0.0.0", 8080), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()


@signals.worker_ready.connect
def send_task(**kwargs):
    add.delay(2, 3)
