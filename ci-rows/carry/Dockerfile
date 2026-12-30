FROM eclipse-temurin:21-jdk AS build
WORKDIR /src
COPY App.java Later.java ./
RUN javac -d /out App.java Later.java

FROM eclipse-temurin:21-jre
WORKDIR /app
COPY --from=build /out/ classes/
COPY later.txt data/
EXPOSE 8080
CMD ["java", "-cp", "/app/classes", "App"]
