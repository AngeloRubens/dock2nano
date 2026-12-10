FROM python:3.11-slim
ENV PYTHONUNBUFFERED=1
RUN pip install --no-cache-dir "Django>=4.2,<5.3"
WORKDIR /srv
RUN django-admin startproject mysite .
EXPOSE 8000
CMD ["python", "manage.py", "runserver", "0.0.0.0:8000"]
