FROM python:3.12
RUN pip install --no-cache-dir fastapi uvicorn gunicorn
COPY app.py /app/app.py
WORKDIR /app
EXPOSE 8000
ENTRYPOINT ["gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8000", "--chdir", "/app", "app:app"]
