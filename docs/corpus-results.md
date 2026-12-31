Corpus results: Dockerfile rows of testdata/official/rows.tsv, one try per row

Source: runs of .github/workflows/corpus.yml on the branch check/corpus-1 of the fork (tries=1, kvm=true, 150 seconds of probe per row, convert with --seconds 90): 46303111647, 46303123092, 46303133470, 46303143935.
The CORPUS lines were read from the small artifacts corpus-line-NAME of each run, the warnings from corpus-NAME/convert.stderr, the causes from docker-build.log, console-final.txt and verify-out/up-attempt-1.log of each row.
These runs used ops release 0.1.47 for "ops compose", not the pinned 2177c549 (docs/results.md, "Runs that used ops release 0.1.47").
One try per row is an outcome, not a rate. A probe is a status or an open port: it does not say that the program works. No row was run again; the only row that shows an infrastructure flake is solr-9 (see the note). The 125 jobs of the four dispatches all finished green (the row jobs do not fail on a row result).
The "warnings" column counts the pre-build warnings (ARG, SRC, ENTRYPOINT, LOOPBACK) read again from convert.stderr. The N of the CORPUS line itself, in the runs above, counted every warning line of convert including the notes of the observation, so it is higher; the workflow was not rerun after the fix of that count.
"up" is ok when verify.sh ended ok or the console of the instance shows an address (assigned 192.168.33.N); it means the guest booted and got an address, not that the program works.

Counts (121 Dockerfile rows)

- docker build ok: 58; docker build failed: 63 (one of them, solr-9, converted fine afterwards)
- convert ok: 58 (57 rows with a built image, plus solr-9 whose standalone docker build failed but whose convert build passed); convert failed: 63 (the 62 other failed builds, plus dubbo-admin, which built but where observe did not open ./dubbo-admin)
- started (up ok): 43
- answers 2xx-3xx: 17; tcp port open: 7; answers 4xx-5xx: 9; no answer (up ok or failed): 25
- of the 25 with no answer: 10 started (address assigned), 15 did not get an address

Pre-build warnings against docker build failures

- docker build failed on 63 rows. A warning (ARG or SRC) named the cause of the failure on 41 (true positives by my reading of the error against the warning text).
- A warning was printed but the build failed for another reason (base image gone, pull denied) or only an ENTRYPOINT warning: 6 (dubbo-quickstart, payara-k8s-backend, spring-cloud-customers, spring-configserver, minio, traefik).
- No warning at all on 16 failed builds (devfile-springboot, jboss-business-central, sclorg-httpd-c9s, sclorg-nginx-c9s, activemq, helidon-inject-quickstart, helidon-petclinic, kafka-official-jvm, solr-9, apisix-all-in-one, banyandb, karaf-docker, spring-guide-docker, spring-guide-docker-kotlin, spring-guide-kubernetes, prometheus). Of these, 8 failed on a COPY of a file that is missing or an empty ARG (activemq, karaf-docker, sclorg-httpd-c9s, sclorg-nginx-c9s, spring-guide-docker, spring-guide-docker-kotlin, prometheus, and apisix-all-in-one for the ARG ETCD_VERSION used in a RUN): this is what the checks aim at, so these are misses; why the checks did not see them was not examined. The others (mvn failures, base image gone or denied, a download that failed) are not what the checks look for.

Rows that built and printed a pre-build warning (false-warning candidates, for you to judge; 5 rows, 10 warnings; the build was fine, what follows is the result of the row)

- quay-web [ARG] (up=failed, probe=none): the Dockerfile has ARG BUILD_TIMESTAMP without a default (in the stage of line 162) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg BUILD_TIMESTAMP=VALUE
- wlp-ga-kernel-ubi21 [ARG] (up=ok, probe=none): the Dockerfile has ARG LIBERTY_URL without a default (in the stage of line 15) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg LIBERTY_URL=VALUE
- dubbo-admin [ENTRYPOINT] (up=not-run, probe=none): the Dockerfile sets ENTRYPOINT ["./dubbo-admin"] (line 58) and no CMD, so the program runs with no arguments; if it needs a subcommand or flags, give them with --command SERVICE=ARGS
- answer [ARG] (up=ok, probe=302): the Dockerfile has ARG GOPROXY without a default (in the stage of line 18) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg GOPROXY=VALUE
- answer [ARG] (up=ok, probe=302): the Dockerfile has ARG CGO_EXTRA_CFLAGS without a default (in the stage of line 18) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg CGO_EXTRA_CFLAGS=VALUE
- answer [ARG] (up=ok, probe=302): the Dockerfile has ARG TIMEZONE without a default (in the stage of line 47) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg TIMEZONE=VALUE
- nifi-dockerhub [ARG] (up=ok, probe=none): the Dockerfile has ARG MIRROR_BASE_URL without a default (in the stage of line 22) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg MIRROR_BASE_URL=VALUE
- nifi-dockerhub [ARG] (up=ok, probe=none): the Dockerfile has ARG DISTRO_PATH without a default (in the stage of line 22) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg DISTRO_PATH=VALUE
- nifi-dockerhub [ARG] (up=ok, probe=none): the Dockerfile has ARG NIFI_BINARY_PATH without a default (in the stage of line 22) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg NIFI_BINARY_PATH=VALUE
- nifi-dockerhub [ARG] (up=ok, probe=none): the Dockerfile has ARG NIFI_TOOLKIT_BINARY_PATH without a default (in the stage of line 22) and it is not given: docker build gets an empty value. Give it in the compose file (build.args) or, with --dockerfile, with --build-arg NIFI_TOOLKIT_BINARY_PATH=VALUE

Table

name | build | convert | warnings printed | up | probe | run id | cause class | note
--- | --- | --- | --- | --- | --- | --- | --- | ---
daytrader7 | failed | failed | SRC=3 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY of target/ made by mvn
devfile-dotnet60 | ok | ok | none | failed | none | 46303111647 | nanos or program | console: Failed to create CoreCLR HRESULT 0x80004005; no address (ops: ip timeout)
devfile-go | ok | ok | none | ok | 200 | 46303111647 |  | answers
devfile-python | ok | ok | none | ok | 200 | 46303111647 |  | answers
devfile-sample | ok | ok | none | ok | 200 | 46303111647 |  | answers
devfile-springboot | failed | failed | none | not-run | none | 46303111647 | program | mvn dependency:go-offline fails (POM problems)
ditto-ui | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY ./dist (npm build)
glassfish-embedded | ok | ok | none | ok | 404 | 46303111647 | program | server up, 404 at / (No applications deployed)
jboss-business-central | failed | failed | none | not-run | none | 46303111647 | Dockerfile | base image kiegroup/business-central-workbench:7.74.1.Final: pull denied
jetty-temurin-12.1-jdk21 | ok | ok | none | ok | 404 | 46303111647 | program | server up, 404 at / (no webapp)
keycloak-quarkus | failed | failed | ARG=1 | not-run | none | 46303111647 | Dockerfile needs a build arg | empty KEYCLOAK_VERSION: download 404
liberty-guide-containerize-inventory | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY target/*.war
liberty-guide-containerize-system | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY target/*.war
liberty-guide-getting-started | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY target/*.war
liberty-nosql-game | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY target/*.war
liberty-sample-getting-started | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY target/*.war
liberty-sample-keycloak | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY keycloak/openliberty-realm.json, not in the context
mosquitto-alpine | ok | ok | none | ok | none | 46303111647 | not examined | started, port 1883 closed
mosquitto-ubuntu | ok | ok | none | ok | tcp open | 46303111647 |  | answers
openliberty-kernel-ubi17 | ok | ok | none | ok | none | 46303111647 | program | kernel image installs no features ([]): no port to open
openliberty-ubi21 | ok | ok | none | ok | 200 | 46303111647 |  | answers
openliberty-ubuntu17 | ok | ok | none | ok | 200 | 46303111647 |  | answers
quarkus-tutorial-app | failed | failed | SRC=4 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY target/quarkus-app (mvn package)
quay-web | ok | ok | ARG=1 | failed | none | 46303111647 | program | fatal: /quay-registry/conf/stack/config.yaml not found; no address
sclorg-httpd-c9s | failed | failed | none | not-run | none | 46303111647 | Dockerfile needs another context | COPY 2.4/s2i/bin: context is a subdirectory, path is from the repo root
sclorg-nginx-c9s | failed | failed | none | not-run | none | 46303111647 | Dockerfile needs another context | COPY 1.22/s2i/bin: context is a subdirectory, path is from the repo root
sclorg-redis-c9s | ok | ok | none | ok | tcp open | 46303111647 |  | answers
wildfly-jboss | ok | ok | none | ok | 200 | 46303111647 |  | answers
wildfly-s2i-docker-build | failed | failed | SRC=1 | not-run | none | 46303111647 | Dockerfile needs a build step | COPY target/server
wlp-ga-kernel-ubi21 | ok | ok | ARG=1 | ok | none | 46303111647 | program | kernel image installs no features ([]): no port to open
wlp-ga-ubuntu17 | ok | ok | none | ok | 200 | 46303111647 |  | answers
activemq | failed | failed | none | not-run | none | 46303123092 | Dockerfile needs a build arg | COPY /NOT_SET (the default of an ARG)
cassandra-5 | ok | ok | none | ok | none | 46303123092 | nanos | console: page fill failed (out of memory) repeated; port 9042 closed
couchdb-335 | ok | ok | none | failed | none | 46303123092 | tool (ops) | ops compose up panics: nil pointer in compose.go:197 addDNS; no console
dubbo-admin | ok | failed | ENTRYPOINT=1 | not-run | none | 46303123092 | tool | convert failed: observe did not open ./dubbo-admin, needs --file or --command
dubbo-quickstart | failed | failed | ARG=1 | not-run | none | 46303123092 | Dockerfile | base image openjdk:17-jdk-alpine no longer exists
flink-java17 | ok | ok | none | failed | none | 46303123092 | tool (ops) | ops compose up panics: nil pointer in compose.go:197 addDNS
helidon-inject-quickstart | failed | failed | none | not-run | none | 46303123092 | program | mvn package fails in codegen (helidon-service-maven-plugin)
helidon-mp-quickstart | ok | ok | none | ok | 404 | 46303123092 | program | server up, 404 at /
helidon-petclinic | failed | failed | none | not-run | none | 46303123092 | program | mvn package fails
helidon-se-quickstart | ok | ok | none | ok | 404 | 46303123092 | program | server up, 404 at / (the app answers /greet)
helidon-standalone-mp | ok | ok | none | ok | 404 | 46303123092 | program | server up, 404 at /
helidon-standalone-se | ok | ok | none | ok | 404 | 46303123092 | program | server up, 404 at /
helidon-translator-backend | ok | ok | none | ok | 400 | 46303123092 | program | server up, 400 at /; zipkin reporter errors in the console
httpd-24-alpine | ok | ok | none | failed | none | 46303123092 | nanos | console: cannot access /proc/self/fd/ for the main error log, config check failed; no address
httpd-24 | ok | ok | none | failed | none | 46303123092 | nanos | console: cannot access /proc/self/fd/ for the main error log, config check failed; no address
kafka-official-jvm | failed | failed | none | not-run | none | 46303123092 | Dockerfile | jsa_launch: kafka-storage: unrecognized arguments --standalone
nginx-basics-lab1 | ok | ok | none | ok | 200 | 46303123092 |  | answers
nginx-hello | ok | ok | none | ok | 200 | 46303123092 |  | answers
nginx-hello-nonroot | ok | ok | none | failed | none | 46303123092 | tool or nanos | console: getpwnam("nginx") failed in nginx.conf, no /var/log/nginx; no address
nginx-mainline-alpine-perl | ok | ok | none | ok | 200 | 46303123092 |  | answers
nginx-mainline-alpine-slim | ok | ok | none | ok | 200 | 46303123092 |  | answers
nginx-mainline-debian | ok | ok | none | ok | 200 | 46303123092 |  | answers
nginx-stable-alpine | ok | ok | none | ok | 200 | 46303123092 |  | answers
nginx-unprivileged-alpine | ok | ok | none | failed | none | 46303123092 | tool (ops) | ops compose up panics: nil pointer in compose.go:197 addDNS (console shows missing /var/log/nginx/error.log)
nginx-unprivileged-debian | ok | ok | none | failed | none | 46303123092 | tool or nanos | console: /var/log/nginx/error.log missing; no address
rocketmq-alpine | failed | failed | ARG=1 | not-run | none | 46303123092 | Dockerfile needs a build arg | ARG version empty: download URL has no version
rocketmq-ubuntu | failed | failed | ARG=1 | not-run | none | 46303123092 | Dockerfile needs a build arg | ARG version empty: download URL has no version
solr-10 | ok | ok | none | ok | 302 | 46303123092 |  | answers
solr-9 | failed | ok | none | ok | none | 46303123092 | infrastructure or program | docker build failed on the download step; convert rebuilt it fine on the same job (flaky download); the row did start, no answer
tomcat-10-jdk17 | ok | ok | none | ok | 404 | 46303123092 | program | server up, 404 at /
tomcat-9-jre8 | ok | ok | none | failed | none | 46303123092 | nanos | JVM 8: AssertionError Platform not recognized in DefaultFileSystemProvider; no address
answer | ok | ok | ARG=3 | ok | 302 | 46303133470 |  | answers
apisix-all-in-one | failed | failed | none | not-run | none | 46303133470 | Dockerfile | wget of etcd release failed
apisix-dashboard | failed | failed | ARG=1 | not-run | none | 46303133470 | Dockerfile needs a build arg | APISIX_DASHBOARD_TAG empty: wget 404
banyandb | failed | failed | none | not-run | none | 46303133470 | Dockerfile needs a build arg | base image 'reporoot' (an ARG used in FROM): pull denied
camel-resume-cassandra | failed | failed | SRC=1 | not-run | none | 46303133470 | Dockerfile needs a build step | COPY target/*.jar
druid | failed | failed | SRC=3 | not-run | none | 46303133470 | Dockerfile needs another context | COPY distribution/docker/*.sh: context is a subdirectory
glassfish-embedded-7 | ok | ok | none | ok | 404 | 46303133470 | program | server up, 404 at /
karaf-docker | failed | failed | none | not-run | none | 46303133470 | Dockerfile needs a build arg | COPY /NOT_SET (the default of an ARG)
nifi-dockerhub | ok | ok | ARG=4 | ok | none | 46303133470 | not examined | started, no answer on 8443 (probe is http, the port may be https)
ofbiz | ok | ok | none | failed | none | 46303133470 | program | NoClassDefFoundError org/apache/xerces/parsers/DOMParser; no address
payara-fishmaps | failed | failed | SRC=2 | not-run | none | 46303133470 | Dockerfile needs a build step | COPY postgres.jar and target/*.war
payara-k8s-backend | failed | failed | SRC=1 | not-run | none | 46303133470 | Dockerfile | base image openjdk:8-jdk-alpine no longer exists
payara-k8s-frontend | failed | failed | SRC=1 | not-run | none | 46303133470 | Dockerfile needs a build step | COPY target/dist
payara-micro | failed | failed | SRC=2 | not-run | none | 46303133470 | Dockerfile is a template | Maven-filtered Dockerfile with @docker.java.image@
payara-server-full | failed | failed | SRC=2 | not-run | none | 46303133470 | Dockerfile is a template | Maven-filtered Dockerfile with @docker.java.image@
pinot | ok | ok | none | ok | none | 46303133470 | tool | the observed program printed the pinot-admin usage: no server command was found
pulsar-docker | failed | failed | ARG=4 | not-run | none | 46303133470 | Dockerfile needs a build arg | tarball ARGs empty, mv of /apache-pulsar-offloaders-* fails
quarkus-getting-started | failed | failed | SRC=4 | not-run | none | 46303133470 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-openapi | failed | failed | SRC=4 | not-run | none | 46303133470 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-reactive-routes | failed | failed | SRC=4 | not-run | none | 46303133470 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-rest-json | failed | failed | SRC=4 | not-run | none | 46303133470 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
shardingsphere-proxy | failed | failed | ARG=1 | not-run | none | 46303133470 | Dockerfile needs a build arg | ARG APP_NAME empty: COPY /target/.tar.gz
shenyu-bootstrap | failed | failed | ARG=1,SRC=2 | not-run | none | 46303133470 | Dockerfile needs a build arg | ARG APP_NAME empty and COPY docker/entrypoint.sh
skywalking-oap | failed | failed | ARG=1 | not-run | none | 46303133470 | Dockerfile needs a build arg | ARG DIST empty: tar fails
spring-cloud-customers | failed | failed | SRC=1 | not-run | none | 46303133470 | Dockerfile | base image java:7 no longer exists
spring-configserver | failed | failed | SRC=1 | not-run | none | 46303133470 | Dockerfile | base image java:7 no longer exists
spring-guide-docker | failed | failed | none | not-run | none | 46303133470 | Dockerfile needs a build step | COPY target/dependency (mvn)
spring-guide-docker-kotlin | failed | failed | none | not-run | none | 46303133470 | Dockerfile needs a build step | COPY build/dependency (gradle)
spring-guide-kubernetes | failed | failed | none | not-run | none | 46303133470 | Dockerfile | base image openjdk:8-jdk-alpine no longer exists
spring-petclinic-angular | ok | ok | none | failed | none | 46303133470 | tool or nanos | console: getpwnam("nginx") failed in nginx.conf; no address
spring-petclinic-micro-config | failed | failed | ARG=2 | not-run | none | 46303133470 | Dockerfile needs a build arg | ARG ARTIFACT_NAME empty: COPY /.jar
consul | failed | failed | ARG=3 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY dist/linux/amd64 (made by a release build); ARGs empty
etcd | failed | failed | ARG=2 | not-run | none | 46303143935 | Dockerfile needs a build arg | ARG VERSION empty: COPY /etcd--linux-amd64/etcd
ghost | ok | ok | none | ok | none | 46303143935 | not examined | started, empty console, no answer on 2368
grafana | ok | ok | none | ok | 302 | 46303143935 |  | answers
haproxy-alpine | ok | ok | none | ok | none | 46303143935 | not examined | started, port 80 closed, empty console
influxdb3-core | ok | ok | none | failed | none | 46303143935 | nanos | kernel assertion in elf_check_extend (exec.c:484); no address
memcached-alpine | ok | ok | none | ok | tcp open | 46303143935 |  | answers
memcached-debian | ok | ok | none | ok | tcp open | 46303143935 |  | answers
minio | failed | failed | ARG=1 | not-run | none | 46303143935 | Dockerfile | base image minio/minio:latest: pull denied
mongo-8 | ok | ok | none | ok | tcp open | 46303143935 |  | answers
nats-alpine | ok | ok | none | ok | tcp open | 46303143935 |  | answers
prometheus | failed | failed | none | not-run | none | 46303143935 | Dockerfile needs a build step | COPY .build/linux-amd64/prometheus (make)
quarkus-grpc | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-hibernate-orm | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-insurance | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-sh-locations | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-sh-narration | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-sh-rest-fights | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-sh-rest-heroes | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-sh-rest-villains | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-sh-ui | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
quarkus-todo-demo | failed | failed | SRC=4 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY target/quarkus-app/* (mvn package)
rabbitmq-management | ok | ok | none | failed | none | 46303143935 | nanos | erlang: getsockopt unimplemented, Failed to write to erl_child_setup, crash dump; no address
redis-74-debian | ok | ok | none | ok | tcp open | 46303143935 |  | answers
redis-noble | ok | ok | none | failed | none | 46303143935 | tool (ops) | ops compose up panics: nil pointer in compose.go:197 addDNS
registry | ok | ok | none | ok | 200 | 46303143935 |  | answers
traefik | failed | failed | ENTRYPOINT=1 | not-run | none | 46303143935 | Dockerfile needs a build step | COPY dist/linux/amd64/traefik
wordpress-apache | ok | ok | none | ok | none | 46303143935 | not examined | started, apache printed the ServerName notice, no answer on 80

Corrections after the first run

- apisix-all-in-one failed because the base image has no wget (the RUN that downloads etcd with wget stops with "wget: not found"). It is not a miss of a check: the ARG ETCD_VERSION is not the cause.
- dubbo-admin: the category is "needs a subcommand" (the program printed its usage when started with no arguments); the ENTRYPOINT warning is a true hint, not a false one.
- sclorg-httpd-c9s and sclorg-nginx-c9s: the COPY paths of the Dockerfile start at the repository root (COPY ${HTTPD_VERSION}/s2i/bin/, COPY $NGINX_VERSION/s2i/bin/, with the version fixed by an ENV to 2.4 and 1.22), so the right context is the repository root; rows.tsv now has context "." for both. The two rows were not run again with the corrected context in the first run.
