Corpus results v3: the 121 Dockerfile rows run again with the current tool (feat/modules 6431f92)

Source: runs of .github/workflows/corpus.yml on the branch check/corpus3-1 of the fork (cut from origin/feat/modules 6431f92, which has the libc twin rule and the start modes), started by workflow_dispatch with tries=1, kvm=true, 150 seconds of probe per row, convert with --seconds 90, in four slices of the 121 rows: 48811542412 (rows 0:31), 48811556533 (31:62), 48811572399 (62:93), 48811587334 (93:). One try per row is an outcome, not a rate. The workflow file was not changed. The 12 compose-only rows of testdata/official/rows.tsv were not run: corpus.yml selects only the rows with a Dockerfile, and no workflow of the repository runs those compose files (compose-up.yml runs the awesome-compose samples, not these rows). I did not add a harness for them.
The first run is docs/corpus-results.md (runs 46303111647, 46303123092, 46303133470, 46303143935, 29 November 2026), the second is docs/corpus-results-v2.md (convert only, 68 rows). The comparison below is against the first run, which is the only one that has the "started" and "probe" columns for all rows. Neither of the two earlier files was linked from other docs; the three are now linked from docs/corpus-official.md.
What changed between the runs, besides the tool: the nanos nightly kernel and the images of Docker Hub are those of 11 December, ops is the same pinned commit 2177c549 (the workflow then ran "ops update", which replaces the ops binary with the latest release: docs/results.md, "Runs that used ops release 0.1.47"). sclorg-httpd-c9s and sclorg-nginx-c9s have the corrected context "." in rows.tsv (not a tool change).
Data read: the CORPUS lines of the artifacts corpus-line-NAME, and for every row convert.stderr, report.txt, docker-build.log, verify.log, console-final.txt and diagnose-final.txt of the artifact corpus-NAME. All 121 row jobs of the four runs finished with a CORPUS line. Every job was listed through the jobs API (per_page=30, pages followed); the job conclusions are in the infrastructure section.
"started" (up=ok) is what the workflow means: verify.sh ended ok or the console shows an address (assigned 192.168.33.N). It means that the guest booted and got an address. A started guest, an open port or a 2xx/3xx/4xx answer does not establish that the application works: nothing here checked a function of any application, only the front page or the port.
"report names the cause" is my reading of convert.stderr, report.txt and the hint lines against the real error in docker-build.log or the console. Values: yes (a warning or hint of the tool names the cause), partly (the tool says something true but not the cause, or only a generic hint), docker line only (the tool prints docker's error line, which names the cause, and adds no hint), no (nothing in the output points at it), n/a (the row answered). It is a reading, not a measurement; another reader could move rows between yes and partly.

Infrastructure: rows rerun once, not counted as results

- pinot and shardingsphere-proxy: their jobs in run 48811572399 failed in the step "qemu" (apt-get update: packages.microsoft.com InRelease 403 Forbidden, exit 100), before docker or the tool ran (job ids 150076128834 and 150076128668). Rerun in run 48825043234 with the regex of the three names. Rerun results are the ones in the table.
- helidon-translator-backend: the docker build in run 48811556533 failed with Maven Central status 429 ("Non-resolvable parent POM ... status: 429"). Rerun in run 48825043234: build ok, convert ok, started, 400 at /.
- solr-9: the docker build failed at the gpg step ("gpg: can't connect to the agent: IPC connect call failed"; the tarball itself had downloaded). Rerun in run 48830999200: the same step failed again after 11 minutes (700 seconds in gpg), then the convert step hung until the 40 minute job limit and the job was cancelled. The same row also failed its standalone build in the first run and converted on its own build. I count solr-9 as infrastructure with no result: it is left out of the counts below, and the table shows what the first try gave.
- Docker Hub 429 or 502: not seen in any log (searched toomanyrequests, "Too Many Requests", status 429 in docker-build.log, convert.stderr and the consoles; the only hit is the Maven one above).
- Other failed docker builds are not infrastructure: base images that no longer exist (openjdk:8-jdk-alpine, java:7 and others), pull denied, missing files, empty ARGs, mvn plugin errors, a script that fails inside the image. They are the same as in the first run.

Counts (120 rows with a result; solr-9 apart)

- docker build ok: 61; docker build failed: 59. First run on the same 120 rows: 58 ok, 62 failed.
- convert ok: 59; convert failed: 61 (59 failed builds, plus dubbo-admin and grafana, whose own build passed). First run: 57 ok, 63 failed.
- started (address assigned): 43 (first run: 42 of these 120).
- probe: answers 2xx/3xx 18 (first 17); tcp port open 7 (7); answers 4xx/5xx 9 (9); no answer 86, of which 25 had a converted package (9 started, 16 did not get an address) and 61 had no package (first run on the same 120 rows: 24 with a package, 9 started, 15 without address).
- 4xx/5xx rows are the servers that run with no application at /: glassfish-embedded, glassfish-embedded-7, helidon-mp-quickstart, helidon-se-quickstart, helidon-standalone-mp, helidon-standalone-se, jetty-temurin-12.1-jdk21, tomcat-10-jdk17 (404) and helidon-translator-backend (400).

Comparison with the first run, row by row (120 rows; solr-9 apart)

- same state: 113 rows (the same step of the pipeline reached; the text of the failure may differ, see the notes).
- improved: 5 rows. httpd-24 and httpd-24-alpine: not started before (no address, config check failed on /proc/self/fd), now started and 200 at /. The report says: "httpd was observed with -DFOREGROUND and started several processes; observing it again with -DONE_PROCESS added (the table of start modes of this tool...)", and the compose result answers. This is the start-mode table at work. devfile-springboot: build ok now (it failed in mvn dependency:go-offline in the first run), converted, started, no answer on 8080; the console shows Tomcat started and "Started DemoApplication". Why the build passes now was not examined (the Dockerfile and the tool did not change in a way I checked; the Maven side is a likely difference, not proved). sclorg-httpd-c9s and sclorg-nginx-c9s: build ok and converted now because the context in rows.tsv was corrected, not because of the tool; neither gets an address in the guest (see the table).
- regressed: 2 rows, explained below (grafana, pinot).
- infra: solr-9.

Regressions

grafana: first run: build ok, convert ok, started, 302 at /. Now: build ok, convert failed. Run 48811587334, row grafana, convert.stderr:
  service grafana: image golang:1.27.4-alpine (Alpine, musl) replaced by golang:1.27.4 (glibc), same tag without the Alpine part; check the result (FROM at line 18 of the Dockerfile, built from a copy; the file is not changed)
  service grafana: image node:26.13.0-alpine3.24 (Alpine, musl) replaced by node:26.13.0 (glibc), same tag without the Alpine part; check the result (FROM at line 19 ...)
  dock2nano: service grafana: docker build: docker build --file /tmp/dock2nano-twin-158241846/Dockerfile ... exit status 1: ERROR: failed to build: failed to solve: process "/bin/sh -c apk add --no-cache bash make build-base python3" did not complete successfully: exit code: 127
  hint: a RUN step of the Dockerfile fails ... a command used by the RUN step is not in the image (exit 127) ...
  hint: the build used a copy of the Dockerfile with the glibc twins named above; run again with --no-libc-swap to build the Dockerfile as it is
The Dockerfile at the pinned sha declares the images as aliases (line 18 FROM golang:1.27.4-alpine AS go-builder-base, line 19 FROM node:26.13.0-alpine3.24 AS js-builder-base) and uses them through ARGs: line 25 FROM ${JS_IMAGE} AS js-builder with "RUN apk add --no-cache bash make build-base python3" at line 34, and line 62 FROM ${GO_IMAGE} AS go-builder with apk add at line 71. The twin rule swaps the alias stage and does not look at the RUN lines of the stages that inherit from it through an ARG, so the "kept because RUN uses apk" check, which the same rule applied to other rows (answer, ghost, rabbitmq-management, nginx-basics-lab1, rocketmq-alpine, shenyu-bootstrap, kafka-official-jvm), did not fire. This looks like a bug of the twin rule, not an infrastructure effect: the build of the twin copy fails at the first apk call. The report names the failing step and the way out (--no-libc-swap), so it is not silent, but it does not say that the swap is the cause. Not fixed here (the tool code is not changed by this work). A test that fails on this branch and passes with the stage kept would be a Dockerfile with FROM node:X-alpine AS base, ARG IMG=base, FROM ${IMG} AS b, RUN apk add ... .

pinot: first run: converted, up=ok (address assigned), no answer. Now (rerun 48825043234, after a qemu setup failure in the first try): converted, up=failed (no address). The report warns in both runs that the observed container stopped with status 0 and prints the pinot-admin usage, so the chosen program is a usage printer and not a server (warning text: "the container stopped with status 0 before the end of the observation; the program chosen is the last one it started, not necessarily a server: ... OperateClusterConfig ..."). The guest prints the usage and exits; in the first run it lived long enough to get an address, now it did not. I read this as the same condition, a row that cannot start a server, and a difference of timing in the harness, not a regression of the tool. By my rank (not started below started) it is counted as regressed. One try each.

Other changes of text worth knowing (no change of state)

- couchdb-335, flink-java17, redis-noble: the first run showed "ops compose up panics: nil pointer in compose.go:197 addDNS". This time ops did not panic in these three rows (0 panic lines in up-attempt-1.log; ops compose up reported ok), but the guests got no address and the console is empty ("mac is an empty string, couldn't find mac", then "ip timeout"). sclorg-nginx-c9s is the one row with the panic in this run. Same state, different symptom; the cause is in ops or nanos, not examined.
- dubbo-quickstart, payara-k8s-backend, spring-guide-kubernetes: the base image openjdk:...-alpine does not exist any more. The twin rule now says "alpine stage kept: no glibc twin of openjdk:8-jdk-alpine was found (tried openjdk:8-jdk, openjdk:8-jdk-bookworm, openjdk:8-jdk-slim, openjdk:8-jdk-bookworm-slim)", which names the base image; the row still fails (docker: not found).
- libc twin applied (the swap happened and the row went on): nginx-hello (nginx:mainline-alpine to nginx:mainline: 200), nginx-hello-nonroot (same swap, no address, as in the first run), ditto-ui and payara-k8s-frontend (the swap happened, then the build failed on the missing COPY source, as before), dubbo-admin (node:18-alpine to node:18, convert failed as before), grafana (regression above). Twin kept with a reason: answer, ghost, rabbitmq-management, nginx-basics-lab1, nginx-mainline-alpine-perl, rocketmq-alpine, kafka-official-jvm, shenyu-bootstrap (RUN uses apk), apisix-dashboard (it copies from a stage that stays Alpine), registry and pulsar-docker (a variable in the tag), nginx-stable-alpine (no twin found), nginx-unprivileged-alpine and spring-petclinic-angular (base image is a variable).
- start modes: httpd-24 and httpd-24-alpine (-DONE_PROCESS, improved). haproxy-alpine and wordpress-apache: the table has a one-process command and it was not applied (the entrypoint script was not found in the observed container for haproxy; the observed command does not start with the entrypoint for apache2); the report says so, and the guests start but do not answer. nginx: the hub config note (master_process off) appears on 10 rows: nginx-basics-lab1, nginx-hello, nginx-mainline-alpine-perl, nginx-mainline-alpine-slim, nginx-mainline-debian, nginx-stable-alpine answer 200; nginx-hello-nonroot, nginx-unprivileged-alpine, nginx-unprivileged-debian and spring-petclinic-angular do not start, all four on /var/log/nginx/error.log (missing or not writable) or getpwnam("nginx"); the first run had the same four failing.

Did the report name the cause when a row failed

Failed docker builds (59 rows):
- yes: 47. A warning before the build and, for a missing COPY source, a hint after the failure naming the path; or an ARG warning for an empty ARG used by the failing step; or the hint that a command is not in the image (apisix-all-in-one: wget).
- partly: 3 (helidon-inject-quickstart, helidon-petclinic, kafka-official-jvm): only the generic hint about a RUN step ("a common cause is an ARG without a default"); the real cause is inside the step (a Helidon maven plugin error "Unable to determine package for binding class", an openapi-generator "failed to read resource listing", a kafka topic command in jsa_launch: "Timed out waiting for a node assignment").
- docker line only: 9 (dubbo-quickstart, jboss-business-central, minio, payara-k8s-backend, payara-micro, payara-server-full, spring-cloud-customers, spring-configserver, spring-guide-kubernetes): the base image is gone or denied, or the Dockerfile is a Maven template with @docker.java.image@ in FROM. The tool prints docker's error and no hint. On dubbo-quickstart, minio, payara-k8s-backend, payara-micro, payara-server-full, spring-cloud-customers, spring-configserver and spring-guide-kubernetes it also printed a warning about an ARG or a COPY/ADD source that is not the cause (8 of the 9); that is noise that points the reader away. jboss-business-central printed nothing but the docker line.
Build ok, convert failed (2 rows): dubbo-admin (yes: the report says the program printed its usage and needs a subcommand, and to give --file or --command), grafana (yes for the step, not for the twin rule, see the regression).
Converted but the guest did not answer (25 rows): yes 6 (flink-java17, haproxy-alpine, influxdb3-core, pinot, sclorg-nginx-c9s, spring-petclinic-angular: the warning "the observed container stopped with status N" prints the output of the container, which shows the reason), partly 8 (couchdb-335, ghost, nginx-hello-nonroot, nginx-unprivileged-alpine, nginx-unprivileged-debian, quay-web, redis-noble, wordpress-apache), no 11 (below).

Failures that are still silent (the guest does not work and the output of the tool does not say why)

Converted, exit 0, nothing in the report or in diagnose that points at the cause (11 rows). The workflow runs dock2nano diagnose on the final console of every row: for the 25 non-answering rows with a package it printed "no known failure found in the console" on 22 and had no console to read on 3, even where the console shows the error in plain text.
- cassandra-5: console "page fill failed (out of memory)" repeated; port 9042 closed.
- devfile-dotnet60: console "Failed to create CoreCLR, HRESULT 0x80004005".
- devfile-springboot: the application logs "Started DemoApplication" in the console but nothing answers from the host on 8080.
- mosquitto-alpine: started, port 1883 closed.
- nifi-dockerhub: started, no answer on 8443 (probe http; probably https).
- ofbiz: NoClassDefFoundError in the log4j provider; no address.
- openliberty-kernel-ubi17 and wlp-ga-kernel-ubi21: the kernel images install no features ([]), so no port opens; the console says so, the report does not.
- rabbitmq-management: erlang "Failed to write to erl_child_setup: 32", crash dump; no address.
- sclorg-httpd-c9s: "AH00543: httpd: bad user name default"; no address.
- tomcat-9-jre8: JVM 8, "AssertionError: Platform not recognized"; no address.
Silent in a weaker sense (the report shows the output of a container that stopped, but not as a diagnosis; 8 rows): couchdb-335, ghost, nginx-hello-nonroot, nginx-unprivileged-alpine, nginx-unprivileged-debian, quay-web, redis-noble, wordpress-apache. redis-noble and couchdb-335 have no console at all (empty, ops ok).
Failed builds that gave no pre-build warning: helidon-inject-quickstart, helidon-petclinic, kafka-official-jvm, apisix-all-in-one, banyandb, jboss-business-central (and solr-9). Of these only apisix-all-in-one and banyandb get a specific hint after the failure.
The 4xx/5xx rows (9) are not failures of the tool; the report does not say that a server without an application answers 404.

What I could not verify

- Whether any started guest works: only the front page or the port was asked, with one try.
- Why devfile-springboot builds now, why the three ops panics did not repeat, and whether the pinot difference is timing: not examined beyond the logs named above.
- The nanos nightly kernel and Docker Hub images moved between the runs; I cannot separate their effect from the tool's for rows whose state is the same, nor for the two improvements that are not from the tool.
- The "report names the cause" column is my reading.
- The compose-only rows: not run.
- The test for the grafana regression was not written or run (no test was changed; Go is not installed here). The claim rests on the log lines above and the Dockerfile text.

Table (121 rows). Columns: name | docker build | convert | started | probe | first run (build/convert/up/probe) | change | report names the cause

name | docker build | convert | started | probe | first run | change | report names the cause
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
devfile-springboot | ok | ok | ok | none | failed/failed/not-run/none | improved | no: console shows Tomcat started and 'Started DemoApplication', but nothing answered on 8080 from the host (probe 000); no warning. The row built this time (old run: mvn go-offline failed in the image)
ditto-ui | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /dist
druid | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /distribution/docker/deduplicate_jars.sh
dubbo-admin | ok | failed | not-run | none | ok/failed/not-run/none | same | yes: build ok; convert failed: observe did not open ./dubbo-admin; the report says the program printed its usage and needs a subcommand, and to use --file or --command
dubbo-quickstart | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; twin note: no glibc twin found, alpine stage kept; warning before the build (ARG) is not the cause
etcd | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /etcd--linux-amd64/etcdutl
flink-java17 | ok | ok | failed | none | ok/ok/failed/none | same | yes: report warned that the observed container stopped with status 0 and printed the docker-entrypoint usage (needs jobmanager or taskmanager); guest: no address, empty console, ops exited ok (old run: ops panic)
ghost | ok | ok | ok | none | ok/ok/ok/none | same | partly: report warned that the observed container stopped with status 2 ('Ghost has shut down'); the guest got an address, no answer on 2368
glassfish-embedded | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at / (no application deployed)
glassfish-embedded-7 | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at / (no application deployed)
grafana | ok | failed | not-run | none | ok/ok/ok/302 | regressed | yes: build ok; the twin build failed on 'apk add' (exit 127), the hint says a command is not in the image and to run again with --no-libc-swap; the error does not say that the cause is the twin rule swapping node:26.13.0-alpine3.24, a stage whose RUN uses apk
haproxy-alpine | ok | ok | ok | none | ok/ok/ok/none | same | yes: report warned that the observed container stopped with status 1: 'Cannot open configuration file /usr/local/etc/haproxy/haproxy.cfg'; the start-mode table note says its one-process command was not applied; guest got an address, port 80 closed
helidon-inject-quickstart | failed | failed | not-run | none | failed/failed/not-run/none | same | partly: only the generic RUN hint ('run docker build without --quiet', 'a common cause is an ARG'); docker's error line names the step, the cause inside it (mvn, script) is not named
helidon-mp-quickstart | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at /
helidon-petclinic | failed | failed | not-run | none | failed/failed/not-run/none | same | partly: only the generic RUN hint ('run docker build without --quiet', 'a common cause is an ARG'); docker's error line names the step, the cause inside it (mvn, script) is not named
helidon-se-quickstart | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at / (the app answers /greet)
helidon-standalone-mp | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at /
helidon-standalone-se | ok | ok | ok | 404 | ok/ok/ok/404 | same | server up, 404 at /
helidon-translator-backend | ok | ok | ok | 400 | ok/ok/ok/400 | same | server up, 400 at /. Rerun: the first try failed on Maven Central 429 in the docker build
httpd-24 | ok | ok | ok | 200 | ok/ok/failed/none | improved | 
httpd-24-alpine | ok | ok | ok | 200 | ok/ok/failed/none | improved | 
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
openliberty-ubi21 | ok | ok | ok | 200 | ok/ok/ok/200 | same | 
openliberty-ubuntu17 | ok | ok | ok | 200 | ok/ok/ok/200 | same | 
payara-fishmaps | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /postgres.jar
payara-k8s-backend | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; twin note: no glibc twin found, alpine stage kept; warning before the build (COPY/ADD) is not the cause
payara-k8s-frontend | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/dist
payara-micro | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; warning before the build (COPY/ADD) is not the cause
payara-server-full | failed | failed | not-run | none | failed/failed/not-run/none | same | docker line only: docker error names the base image or stage; no hint of the tool; warning before the build (COPY/ADD) is not the cause
pinot | ok | ok | failed | none | ok/ok/ok/none | regressed | yes: report warned that the observed container stopped with status 0 and printed the pinot-admin usage (not a server command); guest printed the usage and exited, no address. Rerun after a qemu setup failure in the first try; old run got an address, same usage text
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
sclorg-httpd-c9s | ok | ok | failed | none | failed/failed/not-run/none | improved | no: console: 'AH00543: httpd: bad user name default'; no address; no warning. New row context fixed (old: build failed)
sclorg-nginx-c9s | ok | ok | failed | none | failed/failed/not-run/none | improved | yes: report warned that the observed container stopped with status 0 and printed the S2I usage text; ops compose up panicked (nil pointer, compose.go:197)
sclorg-redis-c9s | ok | ok | ok | tcp open | ok/ok/ok/tcp open | same | 
shardingsphere-proxy | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /target/.tar.gz
shenyu-bootstrap | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build and again after; hint names the missing path /docker/entrypoint.sh
skywalking-oap | failed | failed | not-run | none | failed/failed/not-run/none | same | yes: warned before the build: ARG DIST empty; the generic RUN hint adds 'a common cause is an ARG without a default'
solr-10 | ok | ok | ok | 302 | ok/ok/ok/302 | same | 
solr-9 | failed | failed | not-run | none | failed/ok/ok/none | infra (old: flake too) | infra: docker build died at the gpg key step ('gpg: can't connect to the agent'); same on the rerun (run 48830999200: 11 minutes in the build, then the job hit the 40 minute limit in convert). Infrastructure (keyserver), not counted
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

Follow-up (branch feat/corpus-fixes)

- grafana: the twin rule now follows FROM ${ARG} and FROM alias to the stage that the alias names, so the check "RUN uses apk" sees the RUN lines of js-builder and go-builder. Row grafana run again by workflow_dispatch of corpus.yml on feat/corpus-fixes (head 82220fd), run 48852855190: both Alpine stages kept ("alpine stage kept: RUN uses apk"), build ok, convert ok, up ok, probe 302, one try. A FROM whose variable cannot be expanded keeps the alias stages that no COPY --from uses, with the reason. The hint after a failed build of a swapped Dockerfile now names the swap as a possible cause and lists the swaps.
- diagnose: eight new kinds and the msg="open ..." wording, each with a console copied from a run of this document; the last line says console empty, only network lines, or output with no known pattern (docs/diagnose.md). Rows with no pattern added: devfile-springboot (started on 8081, probed 8080), mosquitto-alpine, nifi-dockerhub, ghost, haproxy-alpine (network lines only), pinot, redis-noble, couchdb-335 (empty console).
- failed builds: new hints for a FROM image not found (dubbo-quickstart, payara-k8s-backend, spring-cloud-customers, spring-configserver, spring-guide-kubernetes), denied (jboss-business-central, minio) and a placeholder in FROM (payara-micro, payara-server-full). Not improved, limits: helidon-inject-quickstart, helidon-petclinic and kafka-official-jvm (the tool builds with --quiet, so the cause inside the RUN step is not in its output; changing that was not tried), and the misleading ARG/COPY warnings on 8 of the 9 docker-only rows.
