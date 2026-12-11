FROM python:3.12
RUN pip install --no-cache-dir uwsgi
COPY app.py /app/app.py
WORKDIR /app
EXPOSE 8080
CMD ["uwsgi", "--http", "0.0.0.0:8080", "--master", "--processes", "2", "--wsgi-file", "app.py"]
