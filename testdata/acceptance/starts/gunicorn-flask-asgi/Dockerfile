FROM python:3.12-slim
RUN pip install --no-cache-dir flask asgiref uvicorn gunicorn
COPY app.py /app/app.py
WORKDIR /app
EXPOSE 8000
CMD ["gunicorn", "app:asgi_app", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8000"]
