FROM ruby:3.3
RUN gem install --no-document puma rack
COPY config.ru puma.rb /app/
WORKDIR /app
EXPOSE 9292
CMD ["puma", "-C", "puma.rb", "config.ru"]
