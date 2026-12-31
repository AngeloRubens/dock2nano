Corpus results v4: the 121 Dockerfile rows and the 12 compose-only rows run with the current tool (feat/modules 9816a58)

Source and method

- Dockerfile rows: runs of .github/workflows/corpus.yml on the branch check/corpus4-1 of the fork (the workflow file is the one of feat/modules, unchanged; the branch only adds corpus-compose.yml), by workflow_dispatch with tries=1 and kvm=true, 150 seconds of probe per row, convert with --seconds 90, in four slices: 48882784184 (rows 0:31), 48882794119 (31:62), 48882804732 (62:93), 48882818067 (93:). One try per row is an outcome, not a rate. The jobs of the four runs were listed through the jobs API (per_page=30, three pages each); all 121 jobs gave a CORPUS line.
- Infrastructure rerun: run 48895614237 (the same workflow, regex on five row names), see below.
- Compose-only rows: .github/workflows/corpus-compose.yml (new in this branch), see the compose section.
- Same inputs as v3 (docs/corpus-results-v3.md): rows.tsv at the same shas, ops pinned at 2177c549 (but "ops update" replaced that build with the latest release: docs/results.md, "Runs that used ops release 0.1.47"; which binary the runs of this file used is not shown by what is left of their logs, except for the history runs 48882876131 and 48888077654, which used the release), the nanos nightly kernel taken at the start of each job. The images of Docker Hub and the nanos nightly are those of 11 December 2026 or later and may differ from v3.
- The tool changed since v3 (6431f92 to 9816a58): the twin rule follows FROM ${ARG} and aliases, new diagnose kinds, new hints for failed builds (see the follow-up in v3). I did not review the tool code.
- A started guest ("up=ok": the workflow saw "assigned 192.168.33.N" on the console or verify.sh ended ok), an open port or a 2xx/3xx/4xx answer does not show that the application works. Nothing here exercised a function of any application, only the front page or a port.
- Where the column "report names the cause" is read: for the rows whose state is the same as in v3 the text of that column is CARRIED from docs/corpus-results-v3.md and was NOT re-read against the logs of this run. I re-read the console, diagnose-final.txt and convert.stderr of the 9 started guests that do not answer, of the rows that changed, and of the infrastructure rows. A row with an empty text there answered.

Infrastructure: not counted as results

- redis-74-debian: in run 48882818067 the job failed in the step "qemu" (apt-get update: packages.microsoft.com InRelease 403 Forbidden, exit 100), before docker or the tool ran. Rerun in 48895614237: build ok, convert ok, started, tcp open on 6379. Same as v3. The rerun result is the one in the table.
- ofbiz: first try, the docker build of the workflow failed in gradle (Received status code 429 from server: Too Many Requests). Rerun: build ok, convert ok, up failed (no address, last=noaddress). Same as v3.
- flink-java17: first try, the build of the workflow failed with "ERROR 503: first byte timeout" while downloading the Flink tarball (the build of the tool itself passed and the row was converted). Rerun: build ok, convert ok, up failed (no address). Same as v3.
- helidon-se-quickstart: both tries failed in docker build with Maven Central status 429 ("Non-resolvable parent POM ... transfer failed", status 429 in docker-build.log of run 48882794119 and of the rerun). NOT ESTABLISHED. v3 had it built, started and 404.
- openliberty-ubi21: both tries failed in docker build at the step that downloads features-26.0.0.11.json from repo1.maven.org: the answer was 96 bytes and the sha1 check failed. The file is 8428330 bytes with the expected sha1 when I fetched it myself later from my computer. The body of the 96 byte answer was not logged, so that it is a rate limit of Maven Central is my inference, not a log line. NOT ESTABLISHED. v3 had it ok, started and 200.
- Docker Hub 429 or 502 or auth timeouts: none found (searched toomanyrequests, Too Many Requests, auth.docker.io, i/o timeout, TLS handshake timeout, 403 Forbidden in docker-build.log and convert.stderr of all rows).
- solr-9 did NOT hang this time (v3: it did, and was left out): build ok, convert ok, started, 302 at /. All jobs finished well inside the 40 minute job limit.
- The runner queue was slow (several hours for 121 jobs); no job was cancelled or timed out.

Totals

Basis: 119 rows with a result (121 rows minus the two not established, helidon-se-quickstart and openliberty-ubi21). solr-9 is included here (it was left out of the counts of v3). The v3 column gives the states that v3 had for the same 119 rows, read from the table of v3 (for solr-9 that is its failed build).

| | v4 | v3 same rows |
|---|---|---|
| docker build ok | 60 | 59 |
| convert ok | 59 | 57 |
| started (address assigned) | 43 | 41 |
| probe 2xx/3xx | 19 | 17 |
| probe 4xx/5xx | 8 | 8 |
| tcp port open | 7 | 7 |
| no answer | 85 | 87 |

Note: the counts of v3 as printed in its own file (120 rows without solr-9) are 61/59/43/18/9/7; the two tables differ because of the different row sets.
Of the 85 rows with no answer, 60 have no package (build or convert failed or not run), 16 have a package and no address (the 15 listed below and ofbiz) and 9 have an address and no answer. Rows with 4xx/5xx are servers with no application at /; the report does not say that.
Rows by change against v3 (119 rows): same 117, improved 2 (grafana, solr-9), regressed 0. The other two rows are not established.

Comparison with v3, row by row

- improved: grafana (v3: convert failed in the twin rule; now build ok, convert ok, started, 302; v3 describes a fix of the twin rule in its follow-up, and that it is the cause of the change here was not checked in the logs). solr-9 (v3: gpg failure in the build and a hang, infrastructure; now ok, 302; the cause of the difference was not examined).
- same: 117 rows (the same step of the pipeline reached and the same probe class; the text of a failure may differ).
- regressed: none among the rows with a result. The two rows that look worse in the first try are infrastructure (above).

Started guests that do not answer (9 rows), grouped by cause read from the consoles

- wrong port: devfile-springboot. Tomcat "started on port(s): 8081", the row probes 8080 (the Dockerfile says EXPOSE 8081). The report warns that port 8080 could not be asked and the diagnose says no known pattern.
- server up, no endpoint opened: openliberty-kernel-ubi17 and wlp-ga-kernel-ubi21. "installed the following features: []" (the Liberty kernel images have no features); in openliberty-kernel-ubi17 also "CWWKF0001E: A feature definition could not be found for jsp-2.3". Diagnose names it (nofeatures). The note of rows.tsv expected the port to answer; it does not.
- out of memory: cassandra-5. The console repeats "page fill failed with (result:out of memory)" and a dump; diagnose names it (pagefill). The guest got an address, the program does not run.
- the observed container had exited, the guest shows only network lines: ghost (the tool's report says the container stopped with status 2 and prints the shutdown output) and haproxy-alpine (status 1, "config : Cannot open ..."). The report names the stop; the diagnose of the guest console says only that the program printed nothing.
- exits with status 0: no started silent guest in this group this time (pinot and flink-java17 print a usage and stop, but they get no address, see below).
- other, cause not named: mosquitto-alpine and nifi-dockerhub (the console has only network lines, the report has no stop warning; the cause is unknown), wordpress-apache (apache started, "AH00558 ... fully qualified domain name", no answer on 80, diagnose says no known pattern; the report warns about 2971 files created by the entrypoint and that the start-mode table was not applied).
- Converted and no address at all (16 rows): ofbiz (build and convert ok in the rerun, no address), couchdb-335, devfile-dotnet60, flink-java17, influxdb3-core, nginx-hello-nonroot, nginx-unprivileged-alpine, nginx-unprivileged-debian, pinot, quay-web, rabbitmq-management, redis-noble, sclorg-httpd-c9s, sclorg-nginx-c9s, spring-petclinic-angular, tomcat-9-jre8. Same state as in v3. Their causes were not re-read in this run (for ofbiz the page of the console was not read either).

Silent failures found (the guest does not work and the output of the tool does not say why)

- mosquitto-alpine, nifi-dockerhub, wordpress-apache: above.
- ditto-compose (compose-only): see the next section.
- apisix-compose: see the next section.
- wildfly-quickstart-mail: see the next section.
- Failed builds with the generic hint only, from v3 and not re-read: helidon-inject-quickstart, helidon-petclinic, kafka-official-jvm.

Compose-only rows (12 rows of rows.tsv with dockerfile "-")

What the compose path measures. .github/workflows/corpus-compose.yml (no other file of the repository runs these compose files): for each row it checks out the repository at the pinned sha, runs dock2nano convert -f COMPOSE --pull --seconds 90 on the compose file as it is, then ONE "ops compose up" (no retry), then reads "ops instance list" and asks the port of the row (http: 2xx or 3xx counts, tcp: open) on every instance except dns for 150 seconds, taking the address from the list or from "assigned 192.168.33.N" in the console of the instance when the list has none. It does not run docker compose and does not exercise any function of an application. A row answers only if some instance answers that one port.
Harness history, not results: run 48882876131 (first version) is invalid, my parsing of the instance names was wrong and it reported no address everywhere. Run 48888077654 took the address only from the list and is not used (liberty-petclinic, payara-petclinic and wildfly-quickstart-micrometer had an address on the console but none in the list). The final run is 48895760806 (branch check/corpus4-compose-3). ops compose up is not stable: the same row differed between runs 48888077654 and 48895760806 (for example tomee-petclinic-compose: a Go panic of ops in the first, up ok in the second).

Results of run 48895760806 (one try each):

| row | convert | up | instances with address | probe of the row port | what the logs say |
|---|---|---|---|---|---|
| apisix-compose | failed | not run | 0 | not run | docker image inspect apache/apisix:${APISIX_DOCKER_TAG}: invalid reference format. The variable is not set and the repo has no .env, so docker compose would also fail; the message of the tool says "invalid reference format", not that the variable is unset. |
| ditto-compose | failed | not run | 0 | not run | docker image inspect docker.io/eclipse/ditto-policies:${DITTO_VERSION:-latest}: invalid reference format. Suspected bug of the tool: cmd/buildinterp.go (interpolateBuilds) expands variables only in context, dockerfile and target of build sections, not in image:, while docker compose expands ${V:-default} in image names. Evidence: convert.stderr of the row in run 48888077654 (last line) and the the same line in run 48895760806. The tool code is not changed here. |
| spring-petclinic-rest-compose | failed | not run | 0 | not run | "no service could be converted": both services (mysql, postgres) have profiles and are not converted. The report says so. |
| glassfish-petclinic-compose | ok | ok | 2 of 2 (db, adminer) | none on 8080 | The compose file has only db and adminer: the Java application of the petclinic is not in it, so the row port is only adminer. The console of adminer says "PHP Development Server (http://[::]:8080) started" and nothing answers on the IPv4 address; the cause was not examined. db: "database system is ready to accept connections" (a hub postgres 16.2 package; the report says the data volumes are not compatible and credentials differ). |
| liberty-petclinic-compose | ok | ok | 2 of 2 | none on 9080 | same as above; the only HTTP service is adminer on 8080, so port 9080 has no server |
| payara-petclinic-compose | ok | ok | 2 of 2 | none on 8080 | same as glassfish |
| tomee-petclinic-compose | ok | ok | 2 of 2 | none on 8080 | same as glassfish |
| wildfly-petclinic-compose | ok | ok | 2 of 2 | none on 8080 | same as glassfish |
| tomee-compose | ok | ok (exit 0) | 0 (ops: ip timeout) | none | Only volume_perms was converted (the other services have profiles). The report says the container stopped with status 1 (chown: /var/maven: No such file or directory), so what was observed is not a server. up.log ends with "ip timeout" and no instance is left. |
| wildfly-quickstart-mail | ok | ok | 1 of 1 | none on 8080 | The console shows java.lang.IllegalStateException "Could not start mail server smtps:0.0.0.0:3465" from GreenMail: the program died after the guest got an address. The report has only the port mapping warnings; nothing says that the program failed. Silent. |
| wildfly-quickstart-micrometer | ok | ok | 1 of 1 | none on 8080 | otel-collector: "Everything is ready. Begin running and processing data" and an address. Only the collector is converted; its port is not 8080. |
| spring-brewery-compose | ok | ok (exit 0) | 4 of 4 (zipkin, loki, prometheus, grafana; in the list prometheus and grafana had no address after an ops "ip timeout", the console address was used) | none on 8080 | The report says rabbitmq started 35 child processes and that extra_hosts is not converted. The consoles of loki and grafana repeat "UDP connection not yet initialized, an address has not been resolved" (the tracing exporter). rabbitmq itself is not among the instances. |

Compose totals: 12 rows, convert ok 9, convert failed 3 (apisix, ditto, spring-petclinic-rest), up ok 9 of the 9 converted (tomee-compose with no instance left), no row answered its row port. Where the row port names a service that is not in the compose file the probe cannot answer; the 6 petclinic rows are in that case for their application.

Table of the 121 rows

Columns: name | docker build | convert | started | probe (v4) | v3 (build/convert/up/probe) | change | report names the cause (carried from v3, see above)

name | docker build | convert | started | probe | v3 | change | report names the cause
--- | --- | --- | --- | --- | --- | --- | ---
activemq | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /NOT_SET
answer | ok | ok | ok | 302 | ok/ok/ok/302 | same |
apisix-all-in-one | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: hint: a command used by the RUN step is not in the image (wget)
apisix-dashboard | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build: ARG APISIX_DASHBOARD_TAG empty; the generic RUN hint adds 'a common cause is an ARG without a default'
banyandb | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: hint names the named build context reporoot
camel-resume-cassandra | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build (COPY/ADD source); docker's error is the cause the warning names
cassandra-5 | ok | ok | ok | none | ok/ok/ok/none | same | no: console: 'page fill failed (out of memory)' repeated, port 9042 closed; the report has no warning about it
consul | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /dist/linux/amd64
couchdb-335 | ok | ok | failed | none | ok/ok/failed/none | same | partly: report warned that the observed container stopped with status 1 (tini message, no real cause shown); guest: no address, empty console, ops compose up exited ok (old run: ops panic at compose.go:197, no panic this time)
daytrader7 | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /daytrader-ee7/target/liberty/wlp/usr/shared/resources/data
devfile-dotnet60 | ok | ok | failed | none | ok/ok/failed/none | same | no: console: 'Failed to create CoreCLR, HRESULT 0x80004005'; no address; the report and diagnose say nothing
devfile-go | ok | ok | ok | 200 | ok/ok/ok/200 | same |
devfile-python | ok | ok | ok | 200 | ok/ok/ok/200 | same |
devfile-sample | ok | ok | ok | 200 | ok/ok/ok/200 | same |
devfile-springboot | ok | ok | ok | none | ok/ok/ok/none | same | no: console shows Tomcat started and 'Started DemoApplication', but nothing answered on 8080 from the host (probe 000); no warning. The row built this time (old run: mvn go-offline failed in the image)
ditto-ui | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /dist
druid | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /distribution/docker/deduplicate_jars.sh
dubbo-admin | ok | failed | not-run | none | ok/failed/not-run/none | same | yes: build ok; convert failed: observe did not open ./dubbo-admin; the report says the program printed its usage and needs a subcommand, and to use --file or --command
dubbo-quickstart | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; twin note: no glibc twin found, alpine stage kept; warning before the build (ARG) is not the cause
etcd | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /etcd--linux-amd64/etcdutl
flink-java17 | ok | ok | failed | none | ok/ok/failed/none | same | yes: report warned that the observed container stopped with status 0 and printed the docker-entrypoint usage (needs jobmanager or taskmanager); guest: no address, empty console, ops exited ok (old run: ops panic)
ghost | ok | ok | ok | none | ok/ok/ok/none | same | partly: report warned that the observed container stopped with status 2 ('Ghost has shut down'); the guest got an address, no answer on 2368
glassfish-embedded | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at / (no application deployed)
glassfish-embedded-7 | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at / (no application deployed)
grafana | ok | ok | ok | 302 | ok/failed/not-run/none | improved | yes: build ok; the twin build failed on 'apk add' (exit 127), the hint says a command is not in the image and to run again with --no-libc-swap; the error does not say that the cause is the twin rule swapping node:26.13.0-alpine3.24, a stage whose RUN uses apk
haproxy-alpine | ok | ok | ok | none | ok/ok/ok/none | same | yes: report warned that the observed container stopped with status 1: 'Cannot open configuration file /usr/local/etc/haproxy/haproxy.cfg'; the start-mode table note says its one-process command was not applied; guest got an address, port 80 closed
helidon-inject-quickstart | failed | failed | not-run | none | failed/failed/not-run/none | same | partly: only the generic RUN hint ('run docker build without --quiet', 'a common cause is an ARG'); docker's error line names the step, the cause inside it (mvn, script) is not named
helidon-mp-quickstart | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at /
helidon-petclinic | failed | failed | not-run | none | failed/failed/not-run/none | same | partly: only the generic RUN hint ('run docker build without --quiet', 'a common cause is an ARG'); docker's error line names the step, the cause inside it (mvn, script) is not named
helidon-se-quickstart | failed | failed | not-run | none | ok/ok/ok/404 | not established (infra) | infrastructure, see the infrastructure section
helidon-standalone-mp | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at /
helidon-standalone-se | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at /
helidon-translator-backend | ok | ok | ok | 400 | ok/ok/ok/400 | same | server up, 400 at /. Rerun: the first try failed on Maven Central 429 in the docker build
httpd-24 | ok | ok | ok | 200 | ok/ok/ok/200 | same |
httpd-24-alpine | ok | ok | ok | 200 | ok/ok/ok/200 | same |
influxdb3-core | ok | ok | failed | none | ok/ok/failed/none | same | yes: report warned that the observed container stopped with status 2: required argument --node-id missing; guest: kernel assertion buffer_extend at exec.c:484, no address
jboss-business-central | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool
jetty-temurin-12.1-jdk21 | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at / (no webapp)
kafka-official-jvm | failed | failed | not-run | none | failed/failed/not-run/none | same | partly: only the generic RUN hint ('run docker build without --quiet', 'a common cause is an ARG'); docker's error line names the step, the cause inside it (mvn, script) is not named
karaf-docker | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /NOT_SET
keycloak-quarkus | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build (ARG KEYCLOAK_VERSION); docker's error is the cause the warning names
liberty-guide-containerize-inventory | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/guide-containerize-inventory.war
liberty-guide-containerize-system | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/guide-containerize-system.war
liberty-guide-getting-started | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build (COPY/ADD source); docker's error is the cause the warning names
liberty-nosql-game | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build (COPY/ADD source); docker's error is the cause the warning names
liberty-sample-getting-started | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build (COPY/ADD source); docker's error is the cause the warning names
liberty-sample-keycloak | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /keycloak/openliberty-realm.json
memcached-alpine | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same |
memcached-debian | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same |
minio | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; warning before the build (ARG) is not the cause
mongo-8 | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same |
mosquitto-alpine | ok | ok | ok | none | ok/ok/ok/none | same | no: guest got an address, port 1883 closed; no warning
mosquitto-ubuntu | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same |
nats-alpine | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same |
nginx-basics-lab1 | ok | ok | ok | 200 | ok/ok/ok/200 | same |
nginx-hello | ok | ok | ok | 200 | ok/ok/ok/200 | same |
nginx-hello-nonroot | ok | ok | failed | none | ok/ok/failed/none | same | partly: report warned that the observed container stopped with status 1; console: open() /var/log/nginx/error.log failed, [emerg]; no address
nginx-mainline-alpine-perl | ok | ok | ok | 200 | ok/ok/ok/200 | same |
nginx-mainline-alpine-slim | ok | ok | ok | 200 | ok/ok/ok/200 | same |
nginx-mainline-debian | ok | ok | ok | 200 | ok/ok/ok/200 | same |
nginx-stable-alpine | ok | ok | ok | 200 | ok/ok/ok/200 | same |
nginx-unprivileged-alpine | ok | ok | failed | none | ok/ok/failed/none | same | partly: same as nginx-hello-nonroot: warning about the stopped container; console: /var/log/nginx/error.log missing; no address
nginx-unprivileged-debian | ok | ok | failed | none | ok/ok/failed/none | same | partly: same as nginx-hello-nonroot: warning about the stopped container; console: /var/log/nginx/error.log missing; no address
nifi-dockerhub | ok | ok | ok | none | ok/ok/ok/none | same | no: guest got an address, no answer on 8443 (probe is http, the port is probably https); report only says the program started was the shell script start.sh
ofbiz | ok | ok | failed | none | ok/ok/failed/none | same | no: console: NoClassDefFoundError / log4j provider stack; no address; no warning that points at it
openliberty-kernel-ubi17 | ok | ok | ok | none | ok/ok/ok/none | same | no: console: 'features installed: []'; no port to open; the report has no warning (kernel image has no applications)
openliberty-ubi21 | failed | failed | not-run | none | ok/ok/ok/200 | not established (infra) | infrastructure, see the infrastructure section
openliberty-ubuntu17 | ok | ok | ok | 200 | ok/ok/ok/200 | same |
payara-fishmaps | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /postgres.jar
payara-k8s-backend | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; twin note: no glibc twin found, alpine stage kept; warning before the build (COPY/ADD) is not the cause
payara-k8s-frontend | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/dist
payara-micro | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; warning before the build (COPY/ADD) is not the cause
payara-server-full | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; warning before the build (COPY/ADD) is not the cause
pinot | ok | ok | failed | none | ok/ok/failed/none | same | yes: report warned that the observed container stopped with status 0 and printed the pinot-admin usage (not a server command); guest printed the usage and exited, no address. Rerun after a qemu setup failure in the first try; old run got an address, same usage text
prometheus | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /.build/linux-amd64/promtool
pulsar-docker | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build: ARG PULSAR_CLIENT_PYTHON_VERSION,PULSAR_OFFLOADER_TARBALL,PULSAR_TARBALL,SNAPPY_VERSION empty; the generic RUN hint adds 'a common cause is an ARG without a default'
quarkus-getting-started | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-grpc | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-hibernate-orm | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-insurance | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-openapi | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-reactive-routes | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-rest-json | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-sh-locations | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-sh-narration | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-sh-rest-fights | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-sh-rest-heroes | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-sh-rest-villains | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-sh-ui | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-todo-demo | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quarkus-tutorial-app | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/quarkus-app/quarkus
quay-web | ok | ok | failed | none | ok/ok/failed/none | same | partly: report warned that the observed container stopped with status 1 (banner, truncated); console: fatal open /quay-registry/conf/stack/config.yaml; no address
rabbitmq-management | ok | ok | failed | none | ok/ok/failed/none | same | no: console: erlang 'Failed to write to erl_child_setup: 32', crash dump; no address; no warning (the twin rule kept the alpine stage: RUN uses apk)
redis-74-debian | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same |
redis-noble | ok | ok | failed | none | ok/ok/failed/none | same | partly: report warned that the observed container stopped with status 0 (no output shown); guest: no address, empty console, ops exited ok (old run: ops panic)
registry | ok | ok | ok | 200 | ok/ok/ok/200 | same |
rocketmq-alpine | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build: ARG version empty; the generic RUN hint adds 'a common cause is an ARG without a default'
rocketmq-ubuntu | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build: ARG version empty; the generic RUN hint adds 'a common cause is an ARG without a default'
sclorg-httpd-c9s | ok | ok | failed | none | ok/ok/failed/none | same | no: console: 'AH00543: httpd: bad user name default'; no address; no warning. New row context fixed (old: build failed)
sclorg-nginx-c9s | ok | ok | failed | none | ok/ok/failed/none | same | yes: report warned that the observed container stopped with status 0 and printed the S2I usage text; ops compose up panicked (nil pointer, compose.go:197)
sclorg-redis-c9s | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same |
shardingsphere-proxy | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/.tar.gz
shenyu-bootstrap | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /docker/entrypoint.sh
skywalking-oap | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build: ARG DIST empty; the generic RUN hint adds 'a common cause is an ARG without a default'
solr-10 | ok | ok | ok | 302 | ok/ok/ok/302 | same |
solr-9 | ok | ok | ok | 302 | failed/failed/not-run/none | improved | infra: docker build died at the gpg key step ('gpg: can't connect to the agent'); same on the rerun (run 48830999200: 11 minutes in the build, then the job hit the 40 minute limit in convert). Infrastructure (keyserver), not counted
spring-cloud-customers | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; warning before the build (COPY/ADD) is not the cause
spring-configserver | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; warning before the build (COPY/ADD) is not the cause
spring-guide-docker | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/dependency/BOOT-INF/classes
spring-guide-docker-kotlin | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /build/dependency/BOOT-INF/classes
spring-guide-kubernetes | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; twin note: no glibc twin found, alpine stage kept; warning before the build (COPY/ADD) is not the cause
spring-petclinic-angular | ok | ok | failed | none | ok/ok/failed/none | same | yes: report warned that the observed container stopped with status 1: nginx could not open /var/log/nginx/error.log (permission denied); console: getpwnam("nginx") failed; no address
spring-petclinic-micro-config | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /.jar
tomcat-10-jdk17 | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at / (no webapp)
tomcat-9-jre8 | ok | ok | failed | none | ok/ok/failed/none | same | no: console: AssertionError Platform not recognized (JVM 8 on nanos); no address; no warning
traefik | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /dist/linux/amd64/traefik
wildfly-jboss | ok | ok | ok | 200 | ok/ok/ok/200 | same |
wildfly-s2i-docker-build | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/server
wlp-ga-kernel-ubi21 | ok | ok | ok | none | ok/ok/ok/none | same | no: console: 'server has not been configured to install any features' ([]); port 9080 closed; no warning
wlp-ga-ubuntu17 | ok | ok | ok | 200 | ok/ok/ok/200 | same |
wordpress-apache | ok | ok | ok | none | ok/ok/ok/none | same | partly: guest got an address, no answer on 80; the report has a note that the start-mode table (apache2 one process) was not applied
