FROM python:3.12
RUN pip install --no-cache-dir fastapi uvicorn gunicorn
COPY app.py /app/app.py
WORKDIR /app
ENV PORT=5000
EXPOSE 5000
ENTRYPOINT ["gunicorn", "-k", "uvicorn.workers.UvicornWorker", "app:app"]
