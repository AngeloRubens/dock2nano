FROM python:3.12-slim
RUN pip install --no-cache-dir fastapi uvicorn gunicorn
COPY app.py /app/app.py
WORKDIR /app
EXPOSE 8000
CMD ["gunicorn", "app:app", "--workers", "2", "--worker-class", "uvicorn.workers.UvicornWorker", "--bind", "0.0.0.0:8000"]
