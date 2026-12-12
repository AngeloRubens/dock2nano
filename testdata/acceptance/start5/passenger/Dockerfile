FROM ruby:3.3
RUN gem install --no-document passenger rack \
 && passenger-config install-standalone-runtime --auto \
 && passenger-config build-native-support
COPY config.ru /app/config.ru
WORKDIR /app
EXPOSE 8080
CMD ["passenger", "start", "--address", "0.0.0.0", "--port", "8080", "--environment", "production", "--no-install-runtime", "--no-compile-runtime"]
