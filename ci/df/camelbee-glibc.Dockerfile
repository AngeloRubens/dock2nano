FROM eclipse-temurin:21-jre
RUN groupadd -g 65533 camelbee && useradd -u 10001 -g 65533 -m camelbee
COPY --from=camelbee/camelbee-generator:4.2.1 --chown=10001:65533 /opt/camelbee /opt/camelbee
ENV JAVA_OPTS="-Xms128m -Xmx512m" \
    CAMELBEE_GENERATOR_CORS_ORIGINS=http://localhost:8090 \
    CAMELBEE_GENERATOR_DEFAULT_VERSION=4.2.1 \
    CAMELBEE_GENERATOR_SUPPORTED_VERSIONS=4.2.1 \
    CAMELBEE_GENERATOR_WORKSPACE_DIR=/tmp/camelbee-generator \
    CAMELBEE_M2=/opt/camelbee/m2
WORKDIR /opt/camelbee
USER camelbee
EXPOSE 8090
ENTRYPOINT ["sh","-c","exec java $JAVA_OPTS -Dquarkus.http.host=0.0.0.0 -jar /opt/camelbee/app/quarkus-run.jar"]
