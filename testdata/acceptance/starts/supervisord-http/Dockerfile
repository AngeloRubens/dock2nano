FROM python:3.12-slim
RUN pip install --no-cache-dir supervisor
COPY supervisord.conf /etc/supervisord.conf
RUN echo hello supervisord > /srv/index.html 2>/dev/null || (mkdir -p /srv && echo hello supervisord > /srv/index.html)
EXPOSE 8080
CMD ["supervisord", "-n", "-c", "/etc/supervisord.conf"]
