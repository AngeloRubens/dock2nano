FROM ruby:3.3-slim
RUN gem install --no-document puma rack
COPY config.ru /app/config.ru
WORKDIR /app
EXPOSE 9292
CMD ["puma", "-w", "2", "-t", "2:4", "-b", "tcp://0.0.0.0:9292", "config.ru"]
