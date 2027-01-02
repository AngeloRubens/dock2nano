FROM python:3.12
RUN pip install --no-cache-dir uwsgi
COPY app.py uwsgi.ini /app/
WORKDIR /app
EXPOSE 8080
CMD ["uwsgi", "--ini", "uwsgi.ini"]
