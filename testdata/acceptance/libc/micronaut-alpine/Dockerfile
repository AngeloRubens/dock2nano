FROM maven:3.9-eclipse-temurin-25-alpine AS build
WORKDIR /src
COPY . .
RUN mvn -B -ntp -DskipTests package && cp target/demo-0.1.jar /app.jar

FROM eclipse-temurin:25-jre-alpine
COPY --from=build /app.jar /app.jar
EXPOSE 8080
CMD ["java", "-jar", "/app.jar"]
