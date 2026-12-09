FROM eclipse-temurin:21-jdk-alpine AS build
WORKDIR /src
COPY Hello.java .
RUN javac Hello.java

FROM eclipse-temurin:21-jre-alpine
COPY --from=build /src/Hello.class /app/Hello.class
EXPOSE 8080
CMD ["java", "-cp", "/app", "Hello"]
