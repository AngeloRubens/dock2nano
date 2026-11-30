# Apache messaging rows and a few others: 5 runs each

What was measured: the Dockerfile rows below, converted unmodified (docker build, `dock2nano convert --dockerfile`, `ops compose up`, probe), 5 independent runs of the up and probe step per row, with kvm. Workflow: .github/workflows/corpus.yml with the input `repeats=5` (one verify.sh try per run, the compose is taken down between runs; the `repeats` input comes from commit 58f5732 of feat/corpus-rates, taken over here unchanged). Five runs per row are an outcome, not a rate.

Only the workflow, scripts/corpus-rows.py and the data files were changed. No Go change.

## How to recount

Run ids (repository AngeloRubens/dock2nano):

- 46471834387: branch check/corpus-apache-3, 12 rows, repeats=5, kvm=true. This is the run of every row below except the three of run 46481736391.
- 46481736391: branch check/corpus-apache-4, rows dubbo-admin-run, dubbo-metrics-nobuild, dubbo-metrics-mvn, repeats=5, kvm=true.

```
gh run download RUNID -R AngeloRubens/dock2nano -p 'corpus-line-*'     # one CORPUS line and 5 REPEAT lines per row
gh run download RUNID -R AngeloRubens/dock2nano -n corpus-ROWSLUG      # logs of one row (console, convert.stderr, docker-build.log, verify-out-N)
```

Artifact names: `corpus-line-<row>` and `corpus-<row>`. A REPEAT line is `REPEAT name=.. i=N result=ok|fail last=CODE flake=yes|no address=yes|no`. `last` is the last answer of the probe: an HTTP status, `closed` (port closed), `000` (no HTTP answer), `noaddress` (the console never printed an address). `address=yes` is "assigned 192.168.33.N" on the console of the guest: the instance is up.

Runs that were started and not used (kept for the record, do not count them):

- 46465293160 (check/corpus-apache-1): cancelled. It used the input `tries=5`, which is not 5 independent runs: verify.sh retries and repairs inside one run, and stops at the first success. The two rows that finished in the twin run 46465991393 (check/corpus-apache-2, same input) gave one line each: sample-spring-boot-do ok at try 1, couchbase-springboot fail at try 1 (last=000). Nothing of them is counted below.
- check/corpus-apache-1 and -2 also ran the push trigger of corpus.yml (one nginx row, as for the other check/corpus-* branches). top30.yml did not start on the four branches; the other workflows that start on every check/** branch did, as on check/corpus-1.

## Table

Columns: build (docker build of the workflow), convert, up (instance printed an address, runs out of 5), then the probe results of the 5 runs: 2xx/3xx, 4xx/5xx, TCP open only, no answer. The flake column counts the runs whose `ops compose up` log has "ip timeout" or a panic (nil pointer); it is separate and is not subtracted from the other columns (a run with a flake can still be up and answer).

| row | build | convert | up | 2xx/3xx | 4xx/5xx | tcp open only | no answer | flake (ops) |
|---|---|---|---|---|---|---|---|---|
| rocketmq-ubuntu | ok | ok | 0 of 5 | 0 | 0 | 0 | 5 (noaddress) | 5 of 5 |
| rocketmq-alpine | ok | ok | 5 of 5 | 0 | 0 | 0 | 5 (closed) | 0 of 5 |
| dubbo-quickstart | failed | failed | not run | - | - | - | - | - |
| dubbo-samples-api (replacement) | failed | failed | not run | - | - | - | - | - |
| dubbo-metrics-nobuild (replacement, no build step) | failed | failed | not run | - | - | - | - | - |
| dubbo-metrics-mvn (replacement, mvn package first) | ok | ok | 0 of 5 | 0 | 0 | 0 | 5 (noaddress) | 5 of 5 |
| dubbo-admin (as it is) | ok | failed | not run | - | - | - | - | - |
| dubbo-admin-run (--command run) | ok | failed | not run | - | - | - | - | - |
| activemq | ok | ok | 5 of 5 | 0 | 5 (401) | 0 | 0 | 1 of 5 |
| artemis-ubuntu-jre | ok | ok | 5 of 5 | 5 (302) | 0 | 0 | 0 | 3 of 5 |
| artemis-alpine-jre | ok | ok | 5 of 5 | 0 | 0 | 0 | 5 (000) | 1 of 5 |
| sample-quarkus-app | failed (see below) | ok | 5 of 5 | 5 (200) | 0 | 0 | 0 | 1 of 5 |
| sample-spring-boot-do | ok | ok | 5 of 5 | 5 (200) | 0 | 0 | 0 | 3 of 5 |
| couchbase-springboot | ok | ok | 5 of 5 | 0 | 0 | 0 | 5 (000) | 2 of 5 |

Totals over the 8 rows that were brought up: 40 runs; up 30; answered 2xx/3xx 15; 4xx/5xx 5; tcp open only 0; no answer 20; flake 16 of 40 runs. Of the 14 rows: 6 did not reach up (4 failed to build, 2 built and failed to convert), 8 were run 5 times.

Unstable rows (different results between the 5 runs of the same row): none. Every row gave 5 equal probe results. What varied is the flake column (ip timeout) in rows that otherwise gave the same answer every time.

Rows not run and why: none of the 14 was skipped. dubbo-quickstart, dubbo-samples-api, dubbo-metrics-nobuild, dubbo-admin and dubbo-admin-run stopped before the up step (the workflow runs the up step only after a successful convert).

## What was set for each row

Rows are in testdata/official/rows.tsv at a pinned commit. What the workflow gives to the tool beyond the row is in the new file testdata/official/extra.tsv (columns name, prepare, build_args, command), read by scripts/corpus-rows.py (`read_extra`) and by corpus.yml: `prepare` is a shell command run in the checkout before docker build, `build_args` go to docker build and to the tool as --build-arg, `command` goes to the tool as `--command ROW=COMMAND`.

| row | pinned repo and commit | Dockerfile | set in extra.tsv |
|---|---|---|---|
| rocketmq-ubuntu, rocketmq-alpine | apache/rocketmq-docker 56bebfc | image-build/Dockerfile-ubuntu, -alpine | build arg version=4.5.0; command `sh mqnamesrv` |
| dubbo-quickstart | apache/dubbo-samples 6687cb8 | 11-quickstart/Dockerfile | build arg APP_FILE=quickstart-service-0.0.1-SNAPSHOT.jar |
| dubbo-samples-api | apache/dubbo-samples 6687cb8 | 1-basic/dubbo-samples-api/Dockerfile | none |
| dubbo-metrics-nobuild, dubbo-metrics-mvn | apache/dubbo-samples 6687cb8 | 4-governance/dubbo-samples-metrics-spring-boot/Dockerfile | mvn row: prepare `mvn -q -B package -DskipTests` in that directory |
| dubbo-admin | apache/dubbo-admin 9c8b932 | Dockerfile | none |
| dubbo-admin-run | apache/dubbo-admin 9c8b932 | Dockerfile | command `run` |
| activemq | apache/activemq 2dae41f | assembly/src/docker/Dockerfile | prepare: download apache-activemq-6.2.0-bin.tar.gz from archive.apache.org into the context; build arg activemq_dist=apache-activemq-6.2.0-bin.tar.gz |
| artemis-ubuntu-jre, artemis-alpine-jre | apache/activemq-artemis 14260a9 | artemis-docker/Dockerfile-ubuntu-25-jre, -alpine-25-jre, as copied by prepare-docker.sh into target/artemis/2.57.0/docker | prepare: `cd artemis-docker && ./prepare-docker.sh --from-release --artemis-version 2.57.0`; context is target/artemis/2.57.0 |
| sample-quarkus-app | saharsh-samples/sample-quarkus-app f955a87 | Dockerfile | none |
| sample-spring-boot-do | digitalocean/sample-spring-boot 340738b | Dockerfile | none |
| couchbase-springboot | couchbase-examples/java-springboot-quickstart 1f1fa71 | Dockerfile | none |

## Rows, with the line that shows why

### rocketmq-ubuntu and rocketmq-alpine

- The version: the README of rocketmq-docker gives `sh build-image.sh RMQ-VERSION BASE-IMAGE` and shows 4.5.0 in its examples; build-image.sh runs `docker build --build-arg version=${ROCKETMQ_VERSION}`. 4.5.0 was used (the archive has it). The first run failed because ARG version was empty; with the build arg both build and convert are ok.
- What the program needs (read from the repo): a name server (port 9876) and a broker (10909, 10911, 10912) as two containers; templates/play-docker.sh runs `sh mqnamesrv` and then `sh mqbroker -c .../broker.conf` with `-e NAMESRV_ADDR=namesrv:9876`. The Dockerfile has ENTRYPOINT ./docker-entrypoint.sh and CMD ["dummy"]; the entrypoint does `exec "$@"`, so without a command it runs `dummy` and stops. Only the name server was run (`--command sh mqnamesrv`, the entrypoint stays and receives it; the tool says "command of service ... replaced by --command ... to "sh" with 1 argument"). The broker was not run: it needs the name server as a second service.
- rocketmq-ubuntu, 5 of 5 no address (observed). Console of the guest (console-final.txt, observed): `Error: A JNI error has occurred, please check your installation and try again` / `Exception in thread "main" java.lang.AssertionError: Platform not recognized` / `at sun.nio.fs.DefaultFileSystemProvider.create`. This is the Java 8 of eclipse-temurin:8-jdk in the guest. All 5 runs also have "ip timeout" in the up log, so the run flag is yes for all, but the console shows the JVM error in the runs that were read; which of the two stopped the address in each run is not separable from these logs.
- rocketmq-alpine, 5 of 5 up, probe 9876 `closed` (observed). Console (observed): the address is assigned, and the only output of the program is the text `/opt/java/openjdk/bin/java` three times, no log line of the name server. Why the port stays closed is not in the console: a guess is that the alpine java (musl) does not start in the guest, as the same text appears for artemis-alpine-jre below.

### dubbo-quickstart and the replacement rows

- dubbo-quickstart, build failed 5 of 5 (one build, nothing to run). docker-build.log (observed): `ERROR: docker.io/library/openjdk:17-jdk-alpine: not found`. The Dockerfile comment gives the build arg (`--build-arg APP_FILE=quickstart-service-0.0.1-SNAPSHOT.jar`), which was passed; the base image is gone, not the arg.
- Replacement search: all Dockerfiles of dubbo-samples at 6687cb8 were listed. Base images on Docker Hub (checked with the hub API on 2026-11-30): openjdk:17-jdk-alpine, 21-jdk, 8-jre, 8-jdk-alpine, 8-jdk, 11-jre, 17-jdk are not found; only openjdk:8u342-jdk exists among the tags used. The others use graalvm native-image images and a tengine image (not tried: not a Dubbo server in a JVM, and not near the quickstart).
- dubbo-samples-api (1-basic, the nearest self-contained multi-stage Dockerfile): build failed. docker-build.log (observed): `ERROR: docker.io/library/openjdk:21-jdk: not found`.
- dubbo-metrics-nobuild (4-governance/dubbo-samples-metrics-spring-boot, FROM openjdk:8u342-jdk, ADD ./target/*.jar): the pre-build check warned, as expected (observed, convert.stderr): `ADD source "./target/*.jar" (line 20) is not in the build context ...; docker build will fail unless a step before it makes the file`. docker build failed: `ERROR: lstat /target: no such file or directory`.
- dubbo-metrics-mvn: the same Dockerfile after `mvn -q -B package -DskipTests` in the job. The README of the sample does not give a build command, so the step is a guess (standard Maven). Build ok, convert ok, 0 of 5 up with no address. Console (observed): the same `AssertionError: Platform not recognized` as rocketmq-ubuntu, from the Java 8 of the base image. All 5 runs have "ip timeout" in the up log.
- Result: no Dockerfile of dubbo-samples at this commit runs on nanos in this measurement: the quickstart and the API sample do not build (base image gone); the one that builds needs a build step that the README does not give and then stops on the Java 8 error.

### dubbo-admin and dubbo-admin-run

- dubbo-admin builds (workflow build ok). convert failed. convert.stderr (observed): `warning: the Dockerfile sets ENTRYPOINT ["./dubbo-admin"] (line 58) and no CMD ...`; `the container stopped with status 0 before the end of the observation ... Universal Admin for Dubbo Application | Usage: | dubbo-admin [command]`; `observe: ... did not open ./dubbo-admin: say it with --file`. So the program prints its usage and exits: it needs a subcommand.
- The Dockerfile and the README do not say which. The subcommand is in release/kubernetes/dubbo-system/dubbo-admin.yaml (command `/app/dubbo-admin`, args `run -c /etc/dubbo-admin/dubbo-admin.yaml`) and docs/server-develop.md (it says the config app/dubbo-admin/dubbo-admin.yaml must be filled in, and a session secret of at least 32 bytes is required). That is outside the Dockerfile and README, so the row dubbo-admin-run was added beside the first one, with `--command run`. The first command tried, `./dubbo-admin run` (in run 46471834387, row dubbo-admin-run, not counted), was wrong: the entrypoint stays and receives the command as arguments, and the observation printed `unknown command "./dubbo-admin"`. With `--command run` (convert.stderr, observed): the container stopped with status 1 and the last program output is `Usage: | dubbo-admin run [flags] | Flags:`. The program needs a config file (`-c`) that the image does not contain. Both rows stay failed at convert, with the need recorded: a config file given with --file or a volume. Not a tool failure, an observed program need.

### activemq

- The first run failed on `COPY /NOT_SET`, the default of `ARG activemq_dist=NOT_SET` (`ADD $activemq_dist ...`). The README of assembly/src/docker describes `build.sh --from-local-dist --archive apache-activemq-6.0.0.tar.gz` or `--from-release`, but build.sh does not exist at this commit, and docker-compose.yml has no build or arg. What the Dockerfile comment says is that activemq_dist "can point to a directory or a tarball on the local system". So the job downloads the release archive apache-activemq-6.2.0-bin.tar.gz (the version is a choice) into the context and passes it as activemq_dist: the documented "from release archive" path, done by the job. Build and convert ok.
- 5 of 5 up, 5 of 5 probe 401 (observed, `VERIFY probe did not answer on attempt 1 (last answer: 401)`). The console (observed) has ActiveMQ lines (`Persistence Adapter successfully started`). A 401 at the web console means it asks for a login (inference from the status code). Counted as 4xx.

### artemis-ubuntu-jre and artemis-alpine-jre (new rows)

- Build steps (artemis-docker/readme.adoc points to docs/user-manual/docker.adoc; the steps are in artemis-docker/prepare-docker.sh, which prints them): `./prepare-docker.sh --from-release --artemis-version 2.57.0` downloads the release into target/artemis/2.57.0 and copies the Dockerfiles and docker-run.sh into its docker/ directory; then `docker build -f ./docker/Dockerfile-ubuntu-25-jre .` from target/artemis/2.57.0. The job does the prepare step and uses that directory as context. The version 2.57.0 is a choice (latest of the archive on 2026-11-30).
- What the image needs: ADD . /opt/artemis (the distribution), COPY ./docker/docker-run.sh; the entrypoint creates a broker instance at start with `artemis create` (user and password artemis/artemis, `--require-login` unless ANONYMOUS_LOGIN=true), then `artemis run`. Ports 8161 (console), 61616, 5672, 1883, 61613, 5445. It is a shell script that starts a JVM.
- artemis-ubuntu-jre: 5 of 5 answered 302 (observed, REPEAT lines). Console (observed): `AMQ221000: Primary message broker is starting`, `AMQ221012: Using AIO Journal`. Flake yes in runs 1, 2 and 4, which still answered.
- artemis-alpine-jre: 5 of 5 up, no HTTP answer (last=000). Console (observed): the address is assigned and the only program output is `/opt/java/openjdk/bin/java` three times, no AMQ line. Cause: a guess, as for rocketmq-alpine (the alpine java does not start in the guest).

### sample-quarkus-app, sample-spring-boot-do, couchbase-springboot (Other rows)

The three Dockerfiles are multi-stage and run `mvn package` inside the Dockerfile; none copies a build output of the host. The pre-build check gave no warning (warnings=0) for all three, so there is no second measurement with a build step.

- sample-quarkus-app (saharsh-samples): the README gives `docker build -t sample-quarkus-app .` and `docker run -p 8080:8080`. The workflow docker build failed on a network error (docker-build.log, observed: `error: cannot update repo 'ubi-8-appstream' ... Curl error (35): SSL connect error`), while the build that `convert` runs itself in the same job went through. So the column "build failed" is a flake of the runner network for this job, not of the Dockerfile; convert is ok. 5 of 5 answered 200 on `/` (observed). Console (observed): `sample-quarkus-app 1.0-SNAPSHOT (powered by Quarkus 1.3.2.Final) started in 14.647s. Listening on: http://0.0.0.0:8080`. The README also needs MySQL for the persistent mode; not run (in memory mode is the default).
- sample-spring-boot-do (digitalocean): the README has no docker command (it is about App Platform). 5 of 5 answered 200 (observed). Console: `Started SampleSpringBootApplication in 13.619 seconds`.
- couchbase-springboot (couchbase-examples): the repo has no compose file (tree of the commit: .env.example, deployment/operator-values.yaml for Kubernetes, Dockerfile), so the app was run alone. README: `docker run ... -e DB_CONN_STR=<connection_string> -e DB_USERNAME=<username> -e DB_PASSWORD=<password>`; a Couchbase server is required. The app cannot reach its database; this is an observed program need, not a tool failure. 5 of 5 up (address printed), 5 of 5 no HTTP answer (last=000). Console (observed): `PlaceholderResolutionException: Could not resolve placeholder 'DB_CONN_STR' in value "${DB_CONN_STR}"`; the convert report says `unsupported observation: the container stopped with status 1 before the end of the observation`. The program exits at start without the variables, in the container and in the guest. To run it, a Couchbase service and the three variables in a compose file, which was not done.

## Flake and what it was not

"ip timeout" is a line of `ops compose up` (up-attempt-1.log of each run). In this measurement it appeared in 16 of 40 runs, in rows with every kind of result. It did not change the probe answer of the rows that answered (artemis-ubuntu-jre 3 flakes, 5 answers; sample-spring-boot-do 3 flakes, 5 answers). In the two rows with no address at all (rocketmq-ubuntu, dubbo-metrics-mvn) it is present in all 5 runs together with the JVM error on the console, so the cause of "noaddress" is not separated. In 5 of the 16 flake runs the up log also holds `panic: runtime error: invalid memory address or nil pointer dereference` (ops, goroutine 1; seen in couchbase-springboot run 2, rocketmq-ubuntu runs 1 and 3, artemis-ubuntu-jre run 1, sample-quarkus-app run 5; found by grep, the line was read for two of them). No "addDNS" text was looked for by name.

## Changes in the branch

- testdata/official/rows.tsv: new rows dubbo-samples-api, dubbo-admin-run, dubbo-metrics-nobuild, dubbo-metrics-mvn, artemis-ubuntu-jre, artemis-alpine-jre, sample-quarkus-app, sample-spring-boot-do, couchbase-springboot (pinned commits in the table above).
- testdata/official/extra.tsv (new), scripts/corpus-rows.py (`read_extra`), .github/workflows/corpus.yml (the matrix carries prepare, bargs and cmd; the source step runs prepare; docker build and convert get the build args and the command).
- .github/workflows/corpus.yml also holds the `repeats` input of feat/corpus-rates (commit 58f5732, taken as it is); merging this branch with that one needs that hunk only once.
