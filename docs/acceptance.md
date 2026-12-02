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
