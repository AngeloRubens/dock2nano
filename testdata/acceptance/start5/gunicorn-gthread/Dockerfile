FROM python:3.12-slim
RUN pip install --no-cache-dir flask gunicorn 
COPY app.py /app/app.py
WORKDIR /app
EXPOSE 8000
CMD ["gunicorn", "-k", "gthread", "-w", "1", "-b", "0.0.0.0:8000", "app:app"]
