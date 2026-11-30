# Fase 1: Build dell'applicazione (esempio con Gradle)
FROM gradle:8.5-jdk21-alpine AS builder
WORKDIR /app
COPY --chown=gradle:gradle . .
RUN ./gradlew shadowJar --no-daemon

# Fase 2: Immagine di runtime
FROM eclipse-temurin:21-jre-alpine
WORKDIR /app

# Creazione di un utente non-root per sicurezza
RUN addgroup -S micronaut && adduser -S micronaut -G micronaut
USER micronaut:micronaut

# Copia del fat JAR generato (per Maven il percorso e' target/*-shaded.jar o target/*.jar)
COPY --from=builder /app/build/libs/*-all.jar application.jar

EXPOSE 8080
ENTRYPOINT ["java", "-XX:+UseContainerSupport", "-XX:MaxRAMPercentage=75.0", "-jar", "application.jar"]
