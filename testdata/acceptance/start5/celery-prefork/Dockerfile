FROM python:3.12-slim
RUN pip install --no-cache-dir celery
COPY tasks.py /app/tasks.py
WORKDIR /app
EXPOSE 8080
CMD ["celery", "-A", "tasks", "worker", "--loglevel=info", "--concurrency=2"]
