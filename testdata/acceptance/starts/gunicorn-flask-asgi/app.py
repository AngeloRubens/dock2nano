from asgiref.wsgi import WsgiToAsgi
from flask import Flask

app = Flask(__name__)


@app.route("/")
def root():
    return "hello flask under uvicorn worker"


asgi_app = WsgiToAsgi(app)
