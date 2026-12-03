# Docker to nanos acceptance

Run the `acceptance` workflow on the fork. The defaults schedule five independent Ubuntu runners for each of the eight rows. Set `rows` to comma-separated names and `repeats` to `1` for a smoke run. Set `tool` to `both` to compare the workflow revision with the full commit SHA supplied in `baseline_ref`. The control and converter run on the same runner within a trial. Different trials each build and start their own applications.

| Row | Source | Assertion |
| --- | --- | --- |
| quarkus-getting-started | Quarkus quickstarts | GET /hello returns 200 with the exact body `hello`. |
| quarkus-config | Quarkus quickstarts | GET /greeting returns 200 with the configured greeting `hello quarkus!`. |
| quarkus-rest-json | Quarkus quickstarts | GET /fruits returns 200 with exactly the fruit names Apple and Pineapple. |
| django | Docker Awesome Compose | GET /admin/login/ with Host localhost:8000 returns 200 with the Django administration page. |
| fastapi | Docker Awesome Compose | GET / returns 200 with JSON equal to `{"message":"OK"}`. |
| nginx-go | Docker Awesome Compose | GET / through nginx returns 200 with the Go backend greeting. |
| flask-redis | Docker Awesome Compose | Two consecutive GET / responses return 200 and show the Redis-backed counter increasing by exactly one. |
| node-http | Repository fixture | GET /message returns 200 with the expected Node HTTP response. |

The row catalog pins both upstream source commits. The Node fixture comes from the workflow checkout. Quarkus runs its documented Maven package step before Docker builds the original JVM Dockerfile. The Docker control starts the upstream Docker or Compose configuration and checks the application before conversion. Quarkus uses the converter's default observation requests so the acceptance endpoint can exercise first-request code after boot. All other rows exercise their acceptance path during observation. Django, FastAPI, and Flask use the conversion-only command overrides listed in the catalog. Baseline and current trials build their images independently from the same pinned source.

One prepare job builds the converter binaries and pinned ops, downloads the nanos nightly archive once, and puts the selected kernel, boot image, and DNS package in an immutable artifact. Each runner checks the bundle SHA-256 before use. Runtime provenance includes the resolved archive hash and response metadata, installed image hashes, ops commit and version, and runner emulator. Base image tags and dependency downloads follow the upstream build files. Trial artifacts record locally observed image IDs and registry digests when available.

The Docker control must stop successfully and its containers must be removed before conversion. The generated nanos Compose project starts once with a status and body assertion in `scripts/verify.sh`. The trial then runs the full application checks used for the Docker control. The startup wrapper bounds ops execution and records its exit independently of the HTTP result. An ops failure, IP timeout, or panic fails the trial even when the application responds correctly. The trial stops the project after the startup command ends and checks that the original listener has gone away before creating the project again and repeating the checks. The recreation measures functional recovery from a fresh start. Persistence was unmeasured.

Conversion uses `--strict` to count unsupported report items. Exit status 2 with the strict diagnostic and a generated Compose file still proceeds to the runtime checks. The outcome records that status and item count separately. The evidence includes the conversion report, package and sysroot regular-file byte totals, reported Quarkus JAR count, HTTP response evidence, startup logs, instance lists, and guest consoles. A Docker control failure leaves later stages marked as unrun. A trial fails on any required phase failure and the summary flags missing trial outcomes. Start a new workflow run to gather a fresh five-trial sample.

## Measured results

Converter commit 932060f (the Maven retry of the later commits changes the harness only). ops is built from commit 2177c549df3fab2662d6386042c74bec859275bd, and the binary that ran is the compiled one: its build metadata has vcs.revision equal to that commit and vcs.modified=false, and its SHA-256 is 8607b642d1e16c0e7128a1e128257f9009b87750d20d4fe4f79be685a71900d1 in the prepare artifact and in every outcome.json. nanos is the nightly archive resolved by each run, with the hashes in the outcome files. A success is the full chain described above: Docker control, conversion, nanos start with the functional assertion, stop, and new creation with the assertion.

| Row | Runs | Passed | Source of the figure |
| --- | --- | --- | --- |
| quarkus-config | 5 | 5 | run 46934188931 |
| django | 5 | 5 | run 46934188931 |
| fastapi | 5 | 5 | run 46934188931 |
| nginx-go | 5 | 5 | run 46934188931 |
| node-http | 5 | 5 | run 46934188931 |
| quarkus-getting-started | 5 | 5 | run 47172570857 (run 46934188931: 4 of 5) |
| quarkus-rest-json | 5 | 5 | run 47172570857 (run 46934188931: 4 of 5) |
| flask-redis | 5 | 0 | runs 46934188931 and 47175215459, 0 of 5 each |

Counting the best run of each row this is 35 of 40. The per-row rates above are the only rates measured. They are not a rate of Docker applications in general, because the eight rows were chosen and three of them need a command override.

Maven. In run 46934188931 the two failed Quarkus trials died in `mvn package` before Docker started. The logs show Maven Central answering HTTP 429 on the first request of the runner, and the retries of Maven itself (three, with 5 to 15 seconds between them) also got 429. This is a throttle of the runner address, not a problem of the converter or of nanos. The harness now runs a failed Maven build again only when its log shows a 429, at most three attempts, and the retries use a mirror of Maven Central (maven-central.storage-download.googleapis.com) through `scripts/maven-mirror-settings.xml`. A first rerun with plain retries of the same address (run 47163351022) still lost two trials to the same 429, which is why the retries use the mirror. Every retry is written to the outcome (`maven_throttled_retries`, `maven_mirror_used`), kept as its own log (`maven-retry-N.log`) and listed in the summary apart from the pass rate. In run 47172570857 one of ten trials (quarkus-rest-json-current-1) needed one retry through the mirror and passed. A trial that still gets 429 on every attempt fails.

flask-redis. All five trials fail the same way, in both runs. The Docker control passes. On nanos the web service answers 500, with the line `redis.exceptions.ConnectionError: Error 104 connecting to redis:6379. Connection reset by peer.` The name redis resolves (the DNS console shows the queries and the connection reaches the instance), so this is not the DNS problem seen with a released ops. The redis instance is listed as Running with its address and port 6379, its console holds only the two network address lines, and nothing listens: a raw connection to port 6379 is refused. The Redis of the compose file is the image `redis:alpine`, which is Alpine and musl. A separate diagnostic on the fork (run 47158438529 and later runs 47161042060, 47163321192, 47165478259, 47167029800, 47172562380, which use the converter on a compose file with only a redis service) gave the same result for redis:alpine, redis:7-alpine, redis:7.0-alpine, redis:7.2-alpine, redis:6-alpine, redis:6.2-alpine and redis:5-alpine: Running, silent console, connection refused. It did not change when the uid, gid and working directory were removed from the package manifest (run 47163321192), nor with the kernel and boot image of the nanos 0.1.56 release instead of the nightly (run 47167029800). The same compose file with `redis:8-bookworm` (Debian, glibc) started, logged its startup, loaded its modules and answered `+PONG`. The package of the Alpine image carries the musl loader and the libraries it needs (listing in run 47165478259). The cause is therefore in how nanos runs this Alpine redis-server, before it writes its first log line. The mechanism is not known and was not traced (a guess: a start-up call of musl or jemalloc that nanos does not complete, with the process left waiting). It is classified as a nanos or program limit, not a defect of the converter, and the tool does not detect it. The earlier green flask-redis result in docs/results.md (2026-11-10 and run 45372721961) used `redislabs/redismod`, a Debian image, which the compose file of docker/awesome-compose had at that time; the pinned commit now uses redis:alpine, so the two are not comparable. The row stays in the catalog and stays red. The compose file is not edited to make it pass.

## What was not measured

Data persistence: the stop and new creation step checks that the application answers again, not that data written before the stop is still there. Load: every check is a few requests. Duration: every trial lasts minutes and nothing runs for hours or days. Failure behavior (killed process, full disk, network loss) was not tried. Memory and CPU use were not measured. Only x86_64 under qemu with KVM on GitHub runners was run. These results are not a production qualification of the converter, of ops or of nanos.
