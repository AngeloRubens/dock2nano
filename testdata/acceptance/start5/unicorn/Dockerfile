FROM ruby:3.3
RUN gem install --no-document unicorn rack
COPY config.ru unicorn.rb /app/
WORKDIR /app
EXPOSE 8080
CMD ["unicorn", "-c", "unicorn.rb", "config.ru"]
