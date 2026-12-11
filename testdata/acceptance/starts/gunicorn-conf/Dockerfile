FROM python:3.12-slim
RUN pip install --no-cache-dir fastapi uvicorn gunicorn
COPY app.py gunicorn.conf.py /app/
WORKDIR /app
EXPOSE 8000
CMD ["gunicorn", "-c", "gunicorn.conf.py", "app:app"]
