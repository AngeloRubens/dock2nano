Corpus results v2: the pre-build warnings measured again on the 68 rows of interest

Source: runs of .github/workflows/corpus.yml on the branch check/corpus-2 of the fork (tries=1, kvm=false, stop_after=convert, so only docker build and the convert warnings were measured, no row was started): 46324979715 (rows 0:23), 46324981847 (rows 23:46), 46324985049 (rows 46:68). All three finished green. The push run 46324967785 of the same branch only ran nginx-stable-alpine and is not used.
The 68 rows are the 63 rows whose docker build failed in the first run (docs/corpus-results.md), plus answer, nifi-dockerhub, wlp-ga-kernel-ubi21, quay-web and dubbo-admin (the five rows with suspect warnings). Before the run, rows.tsv got the right context for sclorg-httpd-c9s and sclorg-nginx-c9s (the repository root).
The warnings were read from warnings.txt and convert.stderr of the artifacts corpus-NAME, the build result from build.state and docker-build.log.
One run, a count and not a rate. The causes were read from the build error by reasoning (my reading of docker-build.log against the warning text), not proved by a second run: a different reading can move a row between the classes.

Counts (68 rows)

- docker build ok: 8 (devfile-springboot, quay-web, sclorg-httpd-c9s, sclorg-nginx-c9s, wlp-ga-kernel-ubi21, answer, nifi-dockerhub, dubbo-admin); docker build failed: 60.
- failed builds with a warning that names the real cause (true positive): 43 (first run: 41 of 63).
- failed builds with a warning that does not name the cause: 10 (first run: 6). List below.
- failed builds with no warning (misses): 7 (first run: 16). List below with the Dockerfile line.
- built rows with warnings: 1 row, 1 warning (dubbo-admin, ENTRYPOINT) (first run: 5 rows, 10 warnings). The ARG warnings of answer, nifi-dockerhub, wlp-ga-kernel-ubi21 and quay-web are gone.
- 43 + 10 + 7 = 60 failed builds. The classes are not directly comparable with the first run: the denominators differ (63 and 60) and some rows were read again (for example payara-micro and payara-server-full, here counted as warning not the cause, because docker stops on the stage name @docker.java.image@ before any COPY).
- Rows that changed state against the first run: devfile-springboot built this time (it failed on mvn dependency:go-offline in the first run; why it differs was not examined, the second run did not look at it); sclorg-httpd-c9s and sclorg-nginx-c9s built with the corrected context "." (their COPY paths start at the repository root); the sclorg rows have no warning because the sources exist. solr-9 failed the standalone docker build again but the convert build passed again (flaky download, as in the first run).
- The workflow counted "warnings=N" in the CORPUS line with only the four checks; the texts above were read from warnings.txt.
- The note on apisix-all-in-one: it failed on wget missing in the base image, not on a check miss (see below).

Failed builds with a warning that does not name the cause (10)

- liberty-sample-getting-started: docker build died pulling the base image from icr.io (i/o timeout); the SRC warning is true but is not the error
- dubbo-quickstart: base image openjdk:17-jdk-alpine not found; the ARG APP_FILE warning is not the error
- payara-k8s-backend: base image openjdk:8-jdk-alpine not found; the SRC warning is not the first error
- payara-micro: the Dockerfile is a Maven template: FROM @docker.java.image@ is an invalid stage name; the SRC warnings (maven/ files) are not the first error
- payara-server-full: same template error (@docker.java.image@); the SRC warnings are not the first error
- spring-guide-kubernetes: base image openjdk:8-jre-alpine not found; the SRC warning (COPY ${APPJAR}) is not the first error
- minio: pull denied for the base image; the ARG RELEASE warning is not the error
- spring-cloud-customers: base image java:7 not found; the SRC warning is not the first error
- spring-configserver: base image java:7 not found; the SRC warning is not the first error
- traefik: only the ENTRYPOINT warning; the failure is COPY ./dist/$TARGETPLATFORM/traefik (line 7), no SRC warning

Failed builds with no warning, the misses (7), with the Dockerfile line that explains each

- helidon-inject-quickstart: line 40 RUN mvn package -DskipTests fails inside the image (maven plugin error): the build step runs in the image, nothing to see statically
- helidon-petclinic: line 40 RUN mvn package -DskipTests fails inside the image (mvn error): nothing to see statically
- jboss-business-central: line 6 FROM kiegroup/business-central-workbench:7.74.1.Final: pull access denied (base image not available)
- kafka-official-jvm: line 41 RUN /etc/kafka/docker/jsa_launch exits 1 (the script of the repository fails inside the image)
- apisix-all-in-one: line 32 RUN wget https://github.com/etcd-io/etcd/releases/... : wget missing in the base image apache/apisix:latest (ETCD_VERSION has a default, v3.5.4)
- banyandb: line 94 COPY --from=reporoot go.mod go.sum (and 96): reporoot is a named build context, docker tried to pull it as an image: pull denied
- solr-9: line 30 RUN set -ex; ... download of the Solr tarball (apache.org mirror): failed in the standalone docker build, passed in the convert build of the same job (flaky download)

Of the 7 misses, none is a COPY or ARG pattern of the kind the checks look at, except banyandb (COPY --from=reporoot: a named build context, not a stage; the check does not know it) and, in the list above, traefik (COPY ./dist/$TARGETPLATFORM/traefik: TARGETPLATFORM is a predefined ARG, the path is not expanded, so no SRC warning was printed). The others fail inside a RUN or on a base image that is not available: a static check cannot see them. The first run also had COPY and ARG misses on activemq, karaf-docker, spring-guide-docker, spring-guide-docker-kotlin and prometheus: those now print a warning (activemq and karaf-docker SRC with the expanded NOT_SET, the other three SRC with the expanded ${DEPENDENCY} or ${OS}-${ARCH}).

Built rows with warnings (1), text for you to judge

- dubbo-admin (build ok, convert failed): the Dockerfile sets ENTRYPOINT ["./dubbo-admin"] (line 58) and no CMD, so the program runs with no arguments; if it needs a subcommand or flags, give them with --command SERVICE=ARGS. Category of the row: needs a subcommand (convert failed because observe did not open ./dubbo-admin). In the first run this warning was listed as suspect; the program does need a subcommand, so I read it as a true hint.

Built rows without a warning (7): devfile-springboot, quay-web, sclorg-httpd-c9s, sclorg-nginx-c9s, wlp-ga-kernel-ubi21, answer, nifi-dockerhub. The first run printed ARG warnings on quay-web (BUILD_TIMESTAMP), wlp-ga-kernel-ubi21 (LIBERTY_URL), answer (GOPROXY, CGO_EXTRA_CFLAGS, TIMEZONE) and nifi-dockerhub (MIRROR_BASE_URL, DISTRO_PATH, NIFI_BINARY_PATH, NIFI_TOOLKIT_BINARY_PATH): all ten are gone in this run. Why they are gone was not examined in the logs (the code of the check changed between the runs; I did not read the diff for this report).

Table: old warnings against new warnings

old build and old warnings are the first run (docs/corpus-results.md: the column "warnings printed", counts of ARG, SRC, ENTRYPOINT; the source text of the five suspect rows is in that file). The new warnings are the check name and the source named by the check (SRC: the COPY or ADD source and the line; ARG: the argument and the stage line).

name | old build | old warnings | new build | new warnings | class
--- | --- | --- | --- | --- | ---
activemq | failed | none | failed | SRC ADD NOT_SET (line 39), written $activemq_dist | failed, warning names the cause (TP)
daytrader7 | failed | SRC=3 | failed | SRC COPY daytrader-ee7/target/daytrader-ee7.ear (line 4); SRC COPY daytrader-ee7/target/liberty/wlp/usr/shared/resources/DerbyLibs/derby-10.14.2.0.jar (line 6); SRC COPY daytrader-ee7/target/liberty/wlp/usr/shared/resources/data (line 7) | failed, warning names the cause (TP)
devfile-springboot | failed | none | ok | none | built, no warning
ditto-ui | failed | SRC=1 | failed | SRC COPY ./dist (line 18) | failed, warning names the cause (TP)
helidon-inject-quickstart | failed | none | failed | none | failed, no warning (miss)
helidon-petclinic | failed | none | failed | none | failed, no warning (miss)
jboss-business-central | failed | none | failed | none | failed, no warning (miss)
kafka-official-jvm | failed | none | failed | none | failed, no warning (miss)
keycloak-quarkus | failed | ARG=1 | failed | ARG KEYCLOAK_VERSION (in the stage of line 22) | failed, warning names the cause (TP)
liberty-guide-containerize-inventory | failed | SRC=1 | failed | SRC COPY target/guide-containerize-inventory.war (line 41) | failed, warning names the cause (TP)
liberty-guide-containerize-system | failed | SRC=1 | failed | SRC COPY target/guide-containerize-system.war (line 32) | failed, warning names the cause (TP)
liberty-guide-getting-started | failed | SRC=1 | failed | SRC COPY target/*.war (line 21) | failed, warning names the cause (TP)
liberty-nosql-game | failed | SRC=1 | failed | SRC COPY target/*.war (line 7) | failed, warning names the cause (TP)
liberty-sample-getting-started | failed | SRC=1 | failed | SRC COPY target/*.war (line 27) | failed, warning not the cause
liberty-sample-keycloak | failed | SRC=1 | failed | SRC COPY keycloak/openliberty-realm.json (line 6) | failed, warning names the cause (TP)
quarkus-tutorial-app | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 86); SRC COPY target/quarkus-app/*.jar (line 87); SRC COPY target/quarkus-app/app/ (line 88); SRC COPY target/quarkus-app/quarkus/ (line 89) | failed, warning names the cause (TP)
quay-web | ok | ARG=1 | ok | none | built, no warning
rocketmq-alpine | failed | ARG=1 | failed | ARG version (in the stage of line 22) | failed, warning names the cause (TP)
rocketmq-ubuntu | failed | ARG=1 | failed | ARG version (in the stage of line 22) | failed, warning names the cause (TP)
sclorg-httpd-c9s | failed | none | ok | none | built, no warning
sclorg-nginx-c9s | failed | none | ok | none | built, no warning
wildfly-s2i-docker-build | failed | SRC=1 | failed | SRC COPY target/server (line 3) | failed, warning names the cause (TP)
wlp-ga-kernel-ubi21 | ok | ARG=1 | ok | none | built, no warning
answer | ok | ARG=3 | ok | none | built, no warning
apisix-all-in-one | failed | none | failed | none | failed, no warning (miss)
apisix-dashboard | failed | ARG=1 | failed | ARG APISIX_DASHBOARD_TAG (in the stage of line 63) | failed, warning names the cause (TP)
banyandb | failed | none | failed | none | failed, no warning (miss)
camel-resume-cassandra | failed | SRC=1 | failed | SRC COPY target/resume-api-*with-dependencies.jar (line 26) | failed, warning names the cause (TP)
druid | failed | SRC=3 | failed | SRC COPY distribution/docker/druid.sh (line 97); SRC COPY distribution/docker/peon.sh (line 98); SRC COPY distribution/docker/deduplicate_jars.sh (line 99) | failed, warning names the cause (TP)
dubbo-admin | ok | ENTRYPOINT=1 | ok | ENTRYPOINT ["./dubbo-admin"] (line 58) no CMD | built, warning
dubbo-quickstart | failed | ARG=1 | failed | ARG APP_FILE (in the stage of line 3) | failed, warning not the cause
karaf-docker | failed | none | failed | SRC ADD NOT_SET (line 32), written $karaf_dist | failed, warning names the cause (TP)
nifi-dockerhub | ok | ARG=4 | ok | none | built, no warning
payara-fishmaps | failed | SRC=2 | failed | SRC COPY postgres.jar (line 3); SRC COPY target/*.war (line 6) | failed, warning names the cause (TP)
payara-k8s-backend | failed | SRC=1 | failed | SRC ADD target/backend-1.0-SNAPSHOT-microbundle.jar (line 2) | failed, warning not the cause
payara-k8s-frontend | failed | SRC=1 | failed | SRC COPY target/dist (line 2) | failed, warning names the cause (TP)
payara-micro | failed | SRC=2 | failed | SRC COPY maven/bin/* (line 72); SRC COPY maven/artifacts/payara-micro.jar (line 73) | failed, warning not the cause
payara-server-full | failed | SRC=2 | failed | SRC COPY maven/bin/* (line 88); SRC COPY maven/artifacts/@docker.payara.rootDirectoryName@ (line 89) | failed, warning not the cause
pulsar-docker | failed | ARG=4 | failed | ARG PULSAR_TARBALL (in the stage of line 24); ARG SNAPPY_VERSION (in the stage of line 140); ARG PULSAR_OFFLOADER_TARBALL (in the stage of line 149); ARG PULSAR_CLIENT_PYTHON_VERSION (in the stage of line 173) | failed, warning names the cause (TP)
shardingsphere-proxy | failed | ARG=1 | failed | ARG APP_NAME (in the stage of line 18) | failed, warning names the cause (TP)
shenyu-bootstrap | failed | ARG=1,SRC=2 | failed | ARG APP_NAME (in the stage of line 19); SRC COPY docker/logback.xml (line 49); SRC COPY docker/entrypoint.sh (line 50) | failed, warning names the cause (TP)
skywalking-oap | failed | ARG=1 | failed | ARG DIST (in the stage of line 19) | failed, warning names the cause (TP)
solr-9 | failed | none | failed | none | failed, no warning (miss)
spring-guide-docker | failed | none | failed | SRC COPY target/dependency/BOOT-INF/lib (line 5), written ${DEPENDENCY}/BOOT-INF/lib; SRC COPY target/dependency/META-INF (line 6), written ${DEPENDENCY}/META-INF; SRC COPY target/dependency/BOOT-INF/classes (line 7), written ${DEPENDENCY}/BOOT-INF/classes | failed, warning names the cause (TP)
spring-guide-docker-kotlin | failed | none | failed | SRC COPY build/dependency/BOOT-INF/lib (line 5), written ${DEPENDENCY}/BOOT-INF/lib; SRC COPY build/dependency/META-INF (line 6), written ${DEPENDENCY}/META-INF; SRC COPY build/dependency/BOOT-INF/classes (line 7), written ${DEPENDENCY}/BOOT-INF/classes | failed, warning names the cause (TP)
spring-guide-kubernetes | failed | none | failed | SRC COPY target/*.jar (line 4), written ${APPJAR} | failed, warning not the cause
consul | failed | ARG=3 | failed | ARG PRODUCT_VERSION (in the stage of line 234); ARG PRODUCT_REVISION (in the stage of line 234); ARG BIN_NAME (in the stage of line 234) | failed, warning names the cause (TP)
etcd | failed | ARG=2 | failed | ARG VERSION (in the stage of line 1); ARG BUILDDIR (in the stage of line 1) | failed, warning names the cause (TP)
minio | failed | ARG=1 | failed | ARG RELEASE (in the stage of line 1) | failed, warning not the cause
prometheus | failed | none | failed | SRC COPY .build/linux-amd64/prometheus (line 17), written .build/${OS}-${ARCH}/prometheus; SRC COPY .build/linux-amd64/promtool (line 18), written .build/${OS}-${ARCH}/promtool | failed, warning names the cause (TP)
quarkus-getting-started | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 89); SRC COPY target/quarkus-app/*.jar (line 90); SRC COPY target/quarkus-app/app/ (line 91); SRC COPY target/quarkus-app/quarkus/ (line 92) | failed, warning names the cause (TP)
quarkus-grpc | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 89); SRC COPY target/quarkus-app/*.jar (line 90); SRC COPY target/quarkus-app/app/ (line 91); SRC COPY target/quarkus-app/quarkus/ (line 92) | failed, warning names the cause (TP)
quarkus-hibernate-orm | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 89); SRC COPY target/quarkus-app/*.jar (line 90); SRC COPY target/quarkus-app/app/ (line 91); SRC COPY target/quarkus-app/quarkus/ (line 92) | failed, warning names the cause (TP)
quarkus-insurance | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 86); SRC COPY target/quarkus-app/*.jar (line 87); SRC COPY target/quarkus-app/app/ (line 88); SRC COPY target/quarkus-app/quarkus/ (line 89) | failed, warning names the cause (TP)
quarkus-openapi | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 89); SRC COPY target/quarkus-app/*.jar (line 90); SRC COPY target/quarkus-app/app/ (line 91); SRC COPY target/quarkus-app/quarkus/ (line 92) | failed, warning names the cause (TP)
quarkus-reactive-routes | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 89); SRC COPY target/quarkus-app/*.jar (line 90); SRC COPY target/quarkus-app/app/ (line 91); SRC COPY target/quarkus-app/quarkus/ (line 92) | failed, warning names the cause (TP)
quarkus-rest-json | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 89); SRC COPY target/quarkus-app/*.jar (line 90); SRC COPY target/quarkus-app/app/ (line 91); SRC COPY target/quarkus-app/quarkus/ (line 92) | failed, warning names the cause (TP)
quarkus-sh-locations | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 95); SRC COPY target/quarkus-app/*.jar (line 96); SRC COPY target/quarkus-app/app/ (line 97); SRC COPY target/quarkus-app/quarkus/ (line 98) | failed, warning names the cause (TP)
quarkus-sh-narration | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 95); SRC COPY target/quarkus-app/*.jar (line 96); SRC COPY target/quarkus-app/app/ (line 97); SRC COPY target/quarkus-app/quarkus/ (line 98) | failed, warning names the cause (TP)
quarkus-sh-rest-fights | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 95); SRC COPY target/quarkus-app/*.jar (line 96); SRC COPY target/quarkus-app/app/ (line 97); SRC COPY target/quarkus-app/quarkus/ (line 98) | failed, warning names the cause (TP)
quarkus-sh-rest-heroes | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 95); SRC COPY target/quarkus-app/*.jar (line 96); SRC COPY target/quarkus-app/app/ (line 97); SRC COPY target/quarkus-app/quarkus/ (line 98) | failed, warning names the cause (TP)
quarkus-sh-rest-villains | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 95); SRC COPY target/quarkus-app/*.jar (line 96); SRC COPY target/quarkus-app/app/ (line 97); SRC COPY target/quarkus-app/quarkus/ (line 98) | failed, warning names the cause (TP)
quarkus-sh-ui | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 95); SRC COPY target/quarkus-app/*.jar (line 96); SRC COPY target/quarkus-app/app/ (line 97); SRC COPY target/quarkus-app/quarkus/ (line 98) | failed, warning names the cause (TP)
quarkus-todo-demo | failed | SRC=4 | failed | SRC COPY target/quarkus-app/lib/ (line 87); SRC COPY target/quarkus-app/*.jar (line 88); SRC COPY target/quarkus-app/app/ (line 89); SRC COPY target/quarkus-app/quarkus/ (line 90) | failed, warning names the cause (TP)
spring-cloud-customers | failed | SRC=1 | failed | SRC ADD rest-microservices-customers-1.0.1.BUILD-SNAPSHOT.jar (line 3) | failed, warning not the cause
spring-configserver | failed | SRC=1 | failed | SRC ADD configserver-0.0.1-SNAPSHOT.jar (line 2) | failed, warning not the cause
spring-petclinic-micro-config | failed | ARG=2 | failed | ARG ARTIFACT_NAME (in the stage of line 1); ARG EXPOSED_PORT (in the stage of line 8) | failed, warning names the cause (TP)
traefik | failed | ENTRYPOINT=1 | failed | ENTRYPOINT ["/traefik"] (line 12) no CMD | failed, warning not the cause

Notes on the true positives. consul: the warnings name ARG BIN_NAME and the other empty ARGs of the stage; the COPY path dist/$TARGETOS/$TARGETARCH/$BIN_NAME also needs the dist directory made by a release build, so even with the ARGs given the build would fail: the warning names a real part of the cause, not the whole. The same reading applies to pulsar-docker (empty tarball ARGs, mv of /apache-pulsar-offloaders-* fails) and to shenyu-bootstrap (ARG APP_NAME and COPY docker/entrypoint.sh, both warned).
