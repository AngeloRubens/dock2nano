FROM openjdk:10-jdk
WORKDIR /app
COPY Hello.java .
RUN javac Hello.java
EXPOSE 8080
CMD ["java", "-cp", "/app", "Hello"]
