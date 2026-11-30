# The tool on real Quarkus projects

What this is: a measurement of the tool on the Quarkus quickstarts (quarkusio/quarkus-quickstarts at commit 28076cfc10b3c179a92157dc98580550b1dfbed7, main on 2026-11-30), five independent tries per row, kvm on, ops master 2177c549, nanos nightly, ops-dns 0.0.1. One job of the workflow is one try: its own runner, its own build, its own "ops compose up". The tool itself was not changed. Nothing here is a rate for other programs: it is what these rows did in these runs.

The workflow is .github/workflows/corpus-quarkus.yml (a copy of the pattern of corpus.yml, with a pre-build step and compose rows), the rows are in testdata/official/quarkus-rows.json. Branch of the runs: check/corpus-quarkus-1 (fork AngeloRubens/dock2nano). Dockerfile.native* was not used.

## 1. How a try is measured

1. The source at the pinned commit; for most rows `./mvnw -B -ntp -DskipTests package` in the quickstart directory (up to three attempts, because the maven wrapper downloads maven with wget and that failed now and then; "mvn ok" counts a try whose mvn step ended ok; a try whose mvn failed three times has no image).
2. `docker build` of the Dockerfile.jvm (one-Dockerfile rows) or `docker compose build` (compose rows). "docker build ok" is this step.
3. The tool as docs/usage.md says: `convert --dockerfile F --context C --name N -o out --ops-home H --pull --seconds 90` for a Dockerfile, `convert -f COMPOSE -o out --ops-home H --pull --seconds 90` for a compose file. "convert ok" is exit 0 and a compose.yaml.
4. `ops compose up -f out/compose.yaml` through scripts/verify.sh with ONE attempt and 150 seconds, probing `http://IP:8080/APPPATH` (IP read from the console of the instance, "assigned 192.168.33.N"). "up (address)" means the instance got an address.
5. After that, three more probes on the same address, each up to three asks 3 seconds apart: `/q/health/live`, `/`, and the app path, plus a tcp connect to 8080. Codes of these are kept apart in the per-try lines (a = app path, h = /q/health/live, r = /).

Columns of the tables:

- 2xx/3xx: at least one of the three paths answered 2xx or 3xx.
- 4xx/5xx: no 2xx/3xx, at least one answered 4xx or 5xx.
- tcp only: no HTTP answer, port 8080 open.
- no answer: converted, nothing answered and the port was not open (or the instance got no address and its console shows the guest stopped).
- ops flake: converted, the instance got no address, the ops output has "ip timeout" or the addDNS panic ("panic: runtime error: invalid memory address", cmd/compose.go:197) and the console of the instance shows no guest-side cause. This column is my reading of the logs, not a certainty: ops itself says "ip timeout" also when the guest died before the network came up.
- flake line seen: tries whose ops output had "ip timeout" or the panic, whatever else happened (the instance may still have had an address and answered: getting-started answered 200 in tries that printed "ip timeout").
- The rows that failed before the probes (build or convert failed) have zeros in the later columns.

Run ids and artifacts (recount with `gh run download RUN -R AngeloRubens/dock2nano -p 'quarkus-line-*'`, one file per try with one QUARKUS line; the whole try is in the artifact `quarkus-SLUG`, with the consoles, the report, convert.stderr, verify.log and the ops log; SLUG is row-rep, plus `-nomvn`, `-res` (compose file resolved) or `-j21` (java21 variant)):

| what | run |
|---|---|
| Part A, mvn first, 6 rows x 5 (getting-started, funqy-http as in the repo) | 46475185308 |
| Part A, rerun of config, rest-json, validation, panache x 5 (after a fix of the probe step, see section 2) | 46490373490 |
| Part A without mvn, 6 rows x 1 | 46475191109 |
| Part A, funqy-http with the legacy-jar layout x 5 | 46482102450 |
| Part B, compose file as in the repo, 6 rows x 5 | 46479274545 |
| Part B, compose file with ${QUARKUS_MODE:-jvm} resolved, 6 rows x 5 | 46490378622 |
| Part B, resolved and Java 21 in the Dockerfiles, 5 rows + funqy x 3 | 46490384114 |
| Other rows: micronaut-getting-started x 5 | 46495245339 |
| earlier runs of the same workflow, superseded (probe-step bug, section 2): resolved compose rows x 5; the four rows of the rerun | 46479280208; 46475185308 |
| smoke runs, not counted | 46466487857 (cancelled), 46470609677, 46473586251, 46489292239 (cancelled) |

## 2. Things that went wrong in my own measurement

- The first version of the extra-probe step stopped at the first probe when that probe had no body (set -e and a failing head). In runs 46475185308 (rows config, rest-json, validation, panache) and 46479280208 and the first java21 run (cancelled) the probes of / and the app path and the tcp connect were therefore missing for tries that did not answer. Validation was "no answer" there and is "tcp only" in the rerun. The rerun runs are 46490373490, 46490378622, 46490384114; use those. The other rows of 46475185308 (getting-started, funqy) did not depend on it.
- mvn failed in some tries: wget of the maven distribution from repo.maven.apache.org ("wget: Failed to fetch https://repo.maven.apache.org/maven2/org/apache/maven/apache-maven/3.9.11/apache-maven-3.9.11-bin.zip", seen in the smoke runs). The step now tries three times. A try with mvn failed has no image, so build and convert fail after it: those tries are infrastructure noise and are shown in the "mvn ok" column, they are not a finding about the tool. The count of mvn-failed tries is tries minus "mvn ok".
- Dockerfile.jvm of several quickstarts is out of date at this commit (section 6). That is a fact about the repository, found because the console says so.

## 3. Part A: one Dockerfile.jvm, mvn package first

Rows: getting-started (/hello), rest-json-quickstart (/fruits), config-quickstart (/greeting), validation-quickstart (/books), funqy-quickstarts/funqy-http-quickstart (/greet), hibernate-orm-panache-quickstart (/fruits; see below). The directory of the quickstart is the context. The tool printed, for all of them, only "approximated" notes (user 185, working_dir /deployments) and warnings of ports it could not ask during the observation (8443 and one random port); nothing "unsupported" except in the panache row.

Run 46475185308 (getting-started and funqy-http rows; the other rows of this run are in the superseded list):

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qk-config | - | 5 | 5 | 5 | 5 | 5 | 0 | 5 | 0 | 0 | 0 | 1 |
| qk-funqy-http | - | 5 | 4 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-getting-started | - | 5 | 5 | 5 | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 2 |
| qk-panache | - | 5 | 5 | 5 | 5 | 5 | 0 | 0 | 0 | 5 | 0 | 2 |
| qk-rest-json | - | 5 | 5 | 5 | 5 | 5 | 0 | 5 | 0 | 0 | 0 | 1 |
| qk-validation | - | 5 | 5 | 5 | 5 | 5 | 0 | 0 | 0 | 5 | 0 | 3 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- qk-config -: 1 4xx5xx a=none h=404 r=404; 2 4xx5xx a=none h=404 r=404; 3 4xx5xx a=none h=404 r=404 panic; 4 4xx5xx a=none h=404 r=404; 5 4xx5xx a=none h=404 r=404
- qk-funqy-http -: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none
- qk-getting-started -: 1 2xx3xx a=200 h=404 r=404 iptimeout; 2 2xx3xx a=200 h=404 r=404 iptimeout; 3 2xx3xx a=200 h=404 r=404; 4 2xx3xx a=200 h=404 r=404; 5 2xx3xx a=200 h=404 r=404
- qk-panache -: 1 noanswer a=none h=none r=none; 2 noanswer a=none h=none r=none; 3 noanswer a=none h=none r=none panic; 4 noanswer a=none h=none r=none; 5 noanswer a=none h=none r=none panic
- qk-rest-json -: 1 4xx5xx a=none h=404 r=404; 2 4xx5xx a=none h=404 r=404; 3 4xx5xx a=none h=404 r=404; 4 4xx5xx a=none h=404 r=404; 5 4xx5xx a=none h=404 r=404 iptimeout
- qk-validation -: 1 noanswer a=none h=none r=none panic; 2 noanswer a=none h=none r=none panic; 3 noanswer a=none h=none r=none panic; 4 noanswer a=none h=none r=none; 5 noanswer a=none h=none r=none


Rerun, run 46490373490 (config, rest-json, validation, panache):

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qk-config | - | 5 | 4 | 4 | 4 | 4 | 0 | 4 | 0 | 0 | 0 | 3 |
| qk-panache | - | 5 | 5 | 5 | 5 | 5 | 0 | 0 | 0 | 5 | 0 | 3 |
| qk-rest-json | - | 5 | 5 | 5 | 5 | 5 | 0 | 5 | 0 | 0 | 0 | 2 |
| qk-validation | - | 5 | 5 | 5 | 5 | 5 | 0 | 0 | 5 | 0 | 0 | 4 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- qk-config -: 1 4xx5xx a=none h=404 r=404; 2 4xx5xx a=none h=404 r=404 iptimeout; 3 convert failed a=none h=none r=none; 4 4xx5xx a=none h=404 r=404 panic; 5 4xx5xx a=none h=404 r=404 iptimeout
- qk-panache -: 1 noanswer a=none h=none r=none; 2 noanswer a=none h=none r=none panic; 3 noanswer a=none h=none r=none panic; 4 noanswer a=none h=none r=none iptimeout; 5 noanswer a=none h=none r=none
- qk-rest-json -: 1 4xx5xx a=none h=404 r=404 panic; 2 4xx5xx a=none h=404 r=404 iptimeout; 3 4xx5xx a=none h=404 r=404; 4 4xx5xx a=none h=404 r=404; 5 4xx5xx a=none h=404 r=404
- qk-validation -: 1 tcp a=none h=none r=none iptimeout; 2 tcp a=none h=none r=none panic; 3 tcp a=none h=none r=none iptimeout; 4 tcp a=none h=none r=none panic; 5 tcp a=none h=none r=none


What the rows that did not answer show (quoted from the consoles of the instance, observed):

- getting-started: answered 200 at /hello in 5 of 5 tries. / and /q/health/live answered 404: the app has no health extension ("Installed features: [cdi, rest, smallrye-context-propagation, vertx]" in its console), so the 404 is the app, not the tool.
- config (4xx/5xx): / and /q/health/live answered 404 (the Quarkus server is up: "started in ... Listening on: http://0.0.0.0:8080"), /greeting never answered. Console: `java.nio.file.NoSuchFileException: /deployments/lib/main/jakarta.interceptor.jakarta.interceptor-api-2.2.0.jar`. The package holds only the files the program opened while the tool observed it; a jar that Quarkus opens on the first request was not opened then. the diagnose of the CI named this kind "missingfile" and said: "finding 1: missingfile ... advice: Give --package and --image with --repair to copy the file from the image". The rerun loop of verify.sh with VERIFY_PACKAGE and VERIFY_IMAGE was not used here (one attempt, no repair), so whether the repair fixes it was not measured. The one try with a convert failure is the maven wget failure above.
- rest-json (4xx/5xx 5 of 5): same shape: `HTTP Request to /fruits failed, error id: ...: java.lang.RuntimeException: java.nio.file.NoSuchFileException: /deployments/lib/main/io.netty.netty-codec-classes-quic-4.2.20.Final.jar`.
- validation (tcp only 5 of 5): the port is open, nothing answers HTTP. Console: `Thread vert.x-eventloop-thread-0 has been blocked for 2146 ms, time limit is 2000 ms` repeated every second, then `HTTP Request to /books failed ... java.nio.file.NoSuchFileException: /deployments/lib/main/io.quarkus.vertx.utils.quarkus-vertx-utils-4.0.1.jar`.
- panache (no answer 5 of 5): no database. The quickstart's README documents `docker run ... -e POSTGRES_USER=quarkus_test -e POSTGRES_PASSWORD=quarkus_test -e POSTGRES_DB=quarkus_test -p 5432:5432 postgres:13.3` and the application.properties points to jdbc:postgresql://localhost/quarkus_test; the README documents no environment variables for the application, so no postgres service was added (the rule of this task). The tool printed "unsupported observation: the container stopped with status 1 before the end of the observation" and the console of every try: `Caused by: org.postgresql.util.PSQLException: The connection attempt failed.` and `Caused by: java.net.SocketException: Connection reset by peer (connect failed)`.
- funqy-http as it is in the repo: docker build failed in 5 of 5 tries (mvn failed in one more): its Dockerfile.jvm copies `target/lib/*` and `target/*-runner.jar` (the old legacy-jar layout) and `mvn package` makes `target/quarkus-app`. Quoted: `ERROR: failed to build: failed to solve: lstat /target/lib: no such file or directory`. This is the repository, not the tool. The tool printed the pre-build warning for it as well (section 4).
- funqy-http with `-Dquarkus.package.jar.type=legacy-jar` (my addition, so that the Dockerfile has its files):

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qk-funqy-http-legacy | - | 5 | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 5 | 0 | 5 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- qk-funqy-http-legacy -: 1 noanswer a=none h=none r=none panic; 2 noanswer a=none h=none r=none iptimeout; 3 noanswer a=none h=none r=none iptimeout; 4 noanswer a=none h=none r=none iptimeout; 5 noanswer a=none h=none r=none iptimeout


  Console of the instance: `Exception in thread "main" java.lang.UnsupportedClassVersionError: io/quarkus/runtime/Quarkus has been compiled by a more recent version of the Java Runtime (class file version 65.0), this version of the Java Runtime only recognizes class file versions up to ...`. Its Dockerfile.jvm installs `java-17-openjdk-headless` (ARG JAVA_PACKAGE) and the pom builds for Java 21: the image does not run in docker either (see section 6). The guest printed this and stopped, so there is no address; the "ip timeout" in the ops output is the effect, not the cause.

Panache needs a database, which the run did not give it; that row is recorded as "needs postgres, not run with one".

## 4. Part A without mvn: the pre-build warning (1 try per row, run 46475191109)

Same six rows, no mvn step, one try. This checks the warning of the tool before docker build. The answer, from convert.stderr of each try:

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qk-config | - | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-funqy-http | - | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-getting-started | - | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-panache | - | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-rest-json | - | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-validation | - | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- qk-config -: 1 convert failed a=none h=none r=none
- qk-funqy-http -: 1 convert failed a=none h=none r=none
- qk-getting-started -: 1 convert failed a=none h=none r=none
- qk-panache -: 1 convert failed a=none h=none r=none
- qk-rest-json -: 1 convert failed a=none h=none r=none
- qk-validation -: 1 convert failed a=none h=none r=none


"convert ok" is 0 in all six: docker build failed, as it must without target/. The tool printed, in all six, a warning before it built:

    warning: COPY source "target/quarkus-app/lib/" (line 89) is not in the build context /tmp/w/qk-getting-started-1-nomvn/getting-started; .dockerignore is not checked here. docker build will fail unless a step before it makes the file
    ... (the same for target/quarkus-app/*.jar, target/quarkus-app/app/, target/quarkus-app/quarkus/)
    warning: candidates for the step that makes the missing files, found in the context (not run by this tool, a hint only):
      found in pom.xml: build file of the project (mvn package)

Counts of the "is not in the build context" warnings: 4 for getting-started, rest-json, config, validation, panache; 2 for funqy-http (target/lib/* and target/*-runner.jar). Does it name the cause? Yes: the missing source is target/quarkus-app, and the candidate line names pom.xml and "(mvn package)" as the step that makes it. It does not say that the command is `mvn package` for sure (it says candidate, a hint), and it did not stop the run. After docker build failed the tool added the hint: `hint: the Dockerfile copies "/target/quarkus-app/quarkus" and it is not in the build context (it does not exist, or .dockerignore excludes it). It is probably made by a step that runs before docker build (make, goreleaser, npm build): run that step first, then convert again.` That hint does not name maven; the warning above it does.

Notes: the warning does not appear when target/ exists (src=0 in the QUARKUS lines of the mvn-first tries), and the funqy warning is right too: it warns about `target/lib/*` although `mvn package` does not make that directory with the default layout, so following the hint (mvn package) does not fix that row.

## 5. Part B: compose files of the repo (mvn package first)

Rows: amqp-quickstart, kafka-quickstart, rabbitmq-quickstart, pulsar-quickstart, quartz-quickstart, kafka-streams-quickstart. The compose file of the repository, `convert -f FILE -o out --pull --seconds 90`, the file untouched.

### 5.1 The compose file as it is (run 46479274545)

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qk-amqp | asis | 5 | 4 | 4 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-kafka | asis | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-kafka-streams | asis | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-pulsar | asis | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-quartz | asis | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| qk-rabbitmq | asis | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- qk-amqp asis: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none
- qk-kafka asis: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none
- qk-kafka-streams asis: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none
- qk-pulsar asis: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none
- qk-quartz asis: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none
- qk-rabbitmq asis: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none


0 of 30 tries converted. In every try that had its image, the tool failed on the first Quarkus service after it had already observed the broker for 90 seconds. The line, from convert.stderr of every row (quoted for amqp):

    dock2nano: service producer: docker build: docker build --file /tmp/w/qk-amqp-2/amqp-quickstart/amqp-quickstart-producer/src/main/docker/Dockerfile.${QUARKUS_MODE:-jvm} --tag dock2nano/amqp-quickstart/producer:latest --quiet -- ...: exit status 1: ERROR: failed to build: failed to solve: failed to read dockerfile: open Dockerfile.${QUARKUS_MODE:-jvm}: no such file or directory

The tool does not interpolate `${QUARKUS_MODE:-jvm}` in build.dockerfile (internal/compose says values are taken as written; docs/usage.md names variables only for FROM, ENV, ARG and LABEL). `docker compose build` of the same file works (the "docker build ok" column above). The tool exits 1 with this error and no hint.

### 5.2 The compose file with the variable resolved (my copy: `sed 's/${QUARKUS_MODE:-jvm}/jvm/'`, run 46490378622)

This is a change of the user's file, so it is a separate result.

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qk-amqp | resolved | 5 | 4 | 4 | 4 | 0 | 0 | 0 | 0 | 2 | 2 | 4 |
| qk-kafka | resolved | 5 | 4 | 4 | 4 | 2 | 0 | 0 | 0 | 2 | 2 | 4 |
| qk-kafka-streams | resolved | 5 | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 2 | 3 | 5 |
| qk-pulsar | resolved | 5 | 5 | 5 | 5 | 4 | 0 | 0 | 0 | 4 | 1 | 5 |
| qk-quartz | resolved | 5 | 5 | 5 | 5 | 4 | 0 | 0 | 0 | 4 | 1 | 5 |
| qk-rabbitmq | resolved | 5 | 5 | 5 | 5 | 0 | 0 | 0 | 0 | 4 | 1 | 5 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- qk-amqp resolved: 1 flake a=none h=none r=none panic; 2 noanswer a=none h=none r=none iptimeout; 3 noanswer a=none h=none r=none iptimeout; 4 flake a=none h=none r=none panic; 5 convert failed a=none h=none r=none
- qk-kafka resolved: 1 flake a=none h=none r=none panic; 2 convert failed a=none h=none r=none; 3 noanswer a=none h=none r=none iptimeout; 4 flake a=none h=none r=none panic; 5 noanswer a=none h=none r=none iptimeout
- qk-kafka-streams resolved: 1 noanswer a=none h=none r=none iptimeout; 2 flake a=none h=none r=none panic; 3 noanswer a=none h=none r=none iptimeout; 4 flake a=none h=none r=none panic; 5 flake a=none h=none r=none panic
- qk-pulsar resolved: 1 noanswer a=none h=none r=none iptimeout; 2 noanswer a=none h=none r=none iptimeout; 3 noanswer a=none h=none r=none iptimeout; 4 flake a=none h=none r=none panic; 5 noanswer a=none h=none r=none iptimeout
- qk-quartz resolved: 1 noanswer a=none h=none r=none iptimeout; 2 noanswer a=none h=none r=none iptimeout; 3 flake a=none h=none r=none panic; 4 noanswer a=none h=none r=none iptimeout; 5 noanswer a=none h=none r=none iptimeout
- qk-rabbitmq resolved: 1 noanswer a=none h=none r=none iptimeout; 2 flake a=none h=none r=none panic; 3 noanswer a=none h=none r=none iptimeout; 4 noanswer a=none h=none r=none iptimeout; 5 noanswer a=none h=none r=none iptimeout


What the tool printed as not converted (report.txt of the first try of each row, observed):

- all six: `unsupported networks: the networks ... are not converted; every package is on the bridge ops0` and `unsupported networks.NAME.name` (or `.driver`).
- every Quarkus service of amqp, kafka, rabbitmq, pulsar, kafka-streams: `unsupported observation: the container stopped with status 1 before the end of the observation, so what was observed is not a running server; the program chosen is the last one it started. Log: exec java -Dquarkus.http.host=0.0.0.0 ... Error: LinkageError occurred while loading main class io.quarkus.bootstrap.runner.QuarkusEntryPoint | java.lang.UnsupportedClassVersionError: ... class file version 65.0 ... up to 61.0`, and `unsupported hub result: no directive for one process could be set ...` and `approximated hub: the hub of ops packages was consulted ... Package eyberg/java 27.0.0`.
- pulsar: `unsupported deploy.restart_policy`, `unsupported tmpfs`, `unsupported healthcheck: ops compose runs no healthchecks`, `unsupported ports[0]: the port mapping 8082:8080 is not applied`, `unsupported processes: the program started 9 child processes`.
- rabbitmq: `unsupported processes: the program started 43 child processes while it was observed (fork/clone); nanos runs a single process`.
- quartz: `unsupported container_name`, `unsupported hub data: DATA VOLUMES ARE NOT COMPATIBLE ... (your image has 13.3 and the hub package 11.3.0 ...)`, `unsupported hub credentials: in the hub package eyberg/postgresql 11.3.0 the superuser is eyberg; role postgres does not exist`, `unsupported hub entrypoint`, `unsupported hub files`; the nginx service was observed stopped (`[emerg] ... host not found in upstream`), and its bind-mounted nginx.conf is not carried (volume).

What ops compose up did (verify-out/up-attempt-1.log and the consoles, observed):

- amqp, rabbitmq, kafka-streams: the Quarkus instance printed `java.lang.UnsupportedClassVersionError: ... class file version 65.0, ... up to 61.0` and stopped before the network came up, so ops printed "ip timeout" for each instance and no address existed; the broker instances printed `: error while loading shared libraries: libjli.so: cannot open shared object file: No such file or directory`. In part of the tries ops then panicked (`panic: runtime error: invalid memory address or nil pointer dereference ... cmd/compose.go:197 ... Compose.addDNS`, preceded by `Get "http://:8080/add?svc=kafka.service&ip=": dial tcp :8080: connect: connection refused`): that is the "ops flake" column: the DNS instance had no address, which ops did not handle. For these rows the table cannot say how often the panic or the class error comes first: both are in the logs of the tries.
- kafka, pulsar: the producer and processor got addresses and printed the same UnsupportedClassVersionError; the broker printed `libjli.so` (kafka) or `Error: Could not create the Java Virtual Machine` (pulsar).
- quartz: tasks (Quarkus) and postgres got addresses; tasks: `The connection attempt failed.` (PSQLException) and Hibernate "Database JDBC URL [undefined/unknown]"; nginx: `nginx: [emerg] host not found in upstream "tasks" in /etc/nginx/nginx.conf:11`. Postgres printed `could not resolve "localhost": Temporary failure in name resolution` and listened on 5432. The Quarkus http port never answered: the app is up, its database is not reachable (observed: connection failed).

The probe of the Quarkus http port in Part B: no try answered 2xx/3xx at /, /q/health/live or the app path with the file as it is or resolved (tables above, a/h/r codes in the per-try lines are "none" or not probed because no address existed).

### 5.3 Resolved and Java 21 in the Dockerfiles (run 46490384114, 3 tries per row)

A variant that goes beyond the task, to see what happens once the repository's own Dockerfiles are consistent with its poms: `${QUARKUS_MODE:-jvm}` resolved as above and `ARG JAVA_PACKAGE=java-17-openjdk-headless` replaced by `java-21-openjdk-headless` in every Dockerfile.jvm of the quickstart (the poms say maven.compiler.release 21). funqy-http-legacy uses the same change.

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qk-amqp | java21 | 3 | 3 | 3 | 3 | 2 | 2 | 0 | 0 | 0 | 1 | 3 |
| qk-funqy-http-legacy | java21 | 3 | 3 | 3 | 3 | 3 | 3 | 0 | 0 | 0 | 0 | 2 |
| qk-kafka | java21 | 3 | 3 | 3 | 3 | 2 | 0 | 0 | 0 | 2 | 1 | 3 |
| qk-kafka-streams | java21 | 3 | 3 | 3 | 3 | 0 | 0 | 0 | 0 | 0 | 3 | 3 |
| qk-pulsar | java21 | 3 | 3 | 3 | 3 | 2 | 0 | 0 | 0 | 2 | 1 | 3 |
| qk-rabbitmq | java21 | 3 | 3 | 3 | 3 | 2 | 2 | 0 | 0 | 0 | 1 | 3 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- qk-amqp java21: 1 2xx3xx a=200 h=404 r=404 iptimeout; 2 flake a=none h=none r=none panic; 3 2xx3xx a=200 h=404 r=404 iptimeout
- qk-funqy-http-legacy java21: 1 2xx3xx a=200 h=404 r=404 iptimeout; 2 2xx3xx a=200 h=404 r=404 iptimeout; 3 2xx3xx a=200 h=404 r=404
- qk-kafka java21: 1 noanswer a=none h=none r=none iptimeout; 2 noanswer a=none h=none r=none iptimeout; 3 flake a=none h=none r=none panic
- qk-kafka-streams java21: 1 flake a=none h=none r=none iptimeout; 2 flake a=none h=none r=none panic; 3 flake a=none h=none r=none iptimeout
- qk-pulsar java21: 1 noanswer a=none h=none r=none iptimeout; 2 flake a=none h=none r=none panic; 3 noanswer a=none h=none r=none iptimeout
- qk-rabbitmq java21: 1 2xx3xx a=200 h=404 r=404 iptimeout; 2 2xx3xx a=200 h=404 r=404 iptimeout; 3 flake a=none h=none r=none panic


Observed from the consoles:

- amqp, rabbitmq: the producer answered 200 at /quotes (2 of 3 tries each; the third try was an ops flake). The console of the producer says the broker is not reachable: `SRMSG16215: Unable to connect to the broker, retry will be attempted: java.net.UnknownHostException: artemis: Name or service not known` (amqp) and `SRMSG18008: Unable to connect to the broker` (rabbitmq). The broker instance printed `libjli.so: cannot open shared object file`. So the HTTP answer is the Quarkus app alone; the messaging does not work.
- funqy-http-legacy: 200 in 3 of 3 (a = 200 at /greet, / and /q/health/live 404).
- kafka: no answer in 2 tries, ops flake in 1. Console: `SRMSG00230: Unable to create the publisher or subscriber during initialization: org.apache.kafka.common.KafkaException: Failed to construct kafka consumer` / `Caused by: org.apache.kafka.common.config.ConfigException: No resolvable bootstrap urls given in bootstrap.servers` and `Failed to start application`.
- pulsar: the app started and printed `Failed to open connection to pulsar/<unresolved>:6650 : java.net.UnknownHostException: Failed to resolve 'pulsar'`; no HTTP answer in the tries that had an address; the pulsar instance printed `Error: Could not create the Java Virtual Machine`.
- kafka-streams: aggregator: `Caused by: java.lang.UnsupportedOperationException: Cannot determine JNI library name for ARCH='amd64' OS='nanos' name='rocksdb'` then `Failed to start application`; no address in the other tries (ops flake).

Part B totals are in the tables; in short: with the files as they are, nothing converts; with the variable resolved, everything converts and nothing answers; with Java 21 as well, three rows answered 200 (amqp, rabbitmq, funqy) while their broker or database did not work.

## 6. The Dockerfiles of the quickstarts at this commit

Observed in the repository (not by the tool): the Dockerfile.jvm of amqp, kafka, rabbitmq, pulsar, kafka-streams (producer and aggregator) and funqy-http start from `registry.access.redhat.com/ubi8/ubi-minimal` with `ARG JAVA_PACKAGE=java-17-openjdk-headless`, while their poms build for Java 21 (Quarkus 4.0.1, class file version 65). The tool saw it during the observation (the container stopped with status 1) and said so in the report; docker itself would stop in the same way. Getting-started, rest-json, config, validation, panache and quartz use `ubi10/openjdk-21-runtime` and run.

## 7. Other rows

### micronaut-getting-started (schnatterer/micronaut-getting-started, master 5c664c37ada079a1d4b12bb085836b90de687675, run 46495245339, 5 tries)

The Dockerfile is multi-stage with the build inside (maven image, then `oracle/graalvm-ce:1.0.0-rc15` runs `./mvnw package` and `native-image`, then `FROM scratch` with the static binary, EXPOSE 8080, ENTRYPOINT ["./micronaut-getting-started"]). It copies no build output from the context, so no pre-build step was added and no mvn step ran. The README documents only `docker build -t micronaut/getting-started .` and `docker run -i --rm -p 8080:8080 ...`; the only controller is `@Controller("/")` returning "Hello World" at GET /, there is no health path (the probes would have been / and /q/health/live, which is a Quarkus path and not Micronaut's; the app path column is /health, a guess, and was never reached).

| row | variant | tries | mvn ok | docker build ok | convert ok | up (address) | 2xx/3xx | 4xx/5xx | tcp only | no answer | ops flake | flake line seen |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| micronaut-getting-started | - | 5 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |

Per try (rep: outcome; codes app/health/root; flake marker; artifact):

- micronaut-getting-started -: 1 convert failed a=none h=none r=none; 2 convert failed a=none h=none r=none; 3 convert failed a=none h=none r=none; 4 convert failed a=none h=none r=none; 5 convert failed a=none h=none r=none


Result: docker build failed in 5 of 5 tries, so the tool failed at its own docker build too. Quoted (convert.stderr and docker-build.log): `ERROR: failed to build: failed to solve: oracle/graalvm-ce:1.0.0-rc15: failed to resolve source metadata for docker.io/oracle/graalvm-ce:1.0.0-rc15: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed`. The base image of the Dockerfile no longer exists on Docker Hub (2019 Dockerfile). The pre-build check printed one warning, about the ENTRYPOINT (`the Dockerfile sets ENTRYPOINT ["./micronaut-getting-started"] (line 20) and no CMD ... if it needs a subcommand or flags, give them with --command SERVICE=ARGS`), and none about a build output, which is right: nothing is copied from the context. Not measured: whether the tool can observe a static binary on a scratch image (the build never completed).

## 8. Totals, unstable rows, rows not run

- Rows that answered 2xx/3xx at least once: getting-started 5 of 5 (run 46475185308); funqy-http-legacy 3 of 3 only with the Java 21 change; amqp and rabbitmq 2 of 3 each only with resolved compose file and Java 21 (app only, the broker not reachable).
- Rows that always reached the http server but not the app path: config and rest-json (404 at / and /q/health/live, app path no answer; missing jar), validation (tcp open only).
- Rows that never answered in any variant: panache (no database), kafka (also with Java 21), pulsar, kafka-streams, quartz (database).
- Rows that never converted: all six compose rows as they are (the variable), micronaut (base image gone), funqy-http as it is (docker build).
- Unstable rows (differences between tries of the same row in the same run): the ops flake ("ip timeout" or addDNS panic) appears in 1 to 5 of every 5 tries of the compose rows and in 0 to 4 of 5 tries of the single rows (columns "flake line seen"), with or without a visible effect on the answer; getting-started answered 200 in all five tries although two printed "ip timeout". The mvn wget failures made one try of config, funqy-http and some compose rows fail before the tool ran.
- Not run: Dockerfile.native*; a postgres service for panache and quartz was not added beyond the compose file (quartz has its own); verify.sh repair (diagnose --repair) was not used in any row; the same rows with a released ops were not run.
- What a person could read from this table that it does not say: "up" and "answered" say that a port answered, not that the program works (the amqp and rabbitmq producers answered 200 without a broker).
