# Top 30 Dockerfiles, converted unmodified

## Selection

Source: GitHub stars, read with `gh search repos` (topics self-hosted, docker, web-server, database, and the top of the list by stars) and then with GraphQL, one query per batch of candidates, for a Dockerfile at the root of the default branch. The 30 below are the candidates that have a root Dockerfile, an EXPOSE line or a port the program is known to listen on, and a build that is not GPU, privileged, Docker-in-Docker, or known to be long (judged from the Dockerfile, not measured). Every Dockerfile is used as it is at the commit below: nothing is edited, no build argument is set, no environment variable is given.

Not in the list, and why: most of the most-starred repositories (documentation, agent projects, language trees) have no Dockerfile at the root. Several popular servers (caddy, redis, valkey, dragonfly, strapi, ghost, pocketbase, mkdocs, adminer, phpmyadmin, searxng, coder/code-server, gotify) have none at the root either. Excluded for build size or privileges without a measurement: meilisearch, ferron, vaultwarden, navidrome, chroma, influxdb, siyuan, khoj, netdata, n8n, open-webui, ollama, mastodon, stirling-pdf, consul (its Dockerfile has several targets and copies prebuilt binaries).

The list has one database (tile38) and one key-value store (etcd) among 30; no other database has a root Dockerfile among the candidates looked at (kvrocks, dgraph and cockroach were looked at and not chosen: no EXPOSE line, a long C++ or Go build, or no root Dockerfile).

## The rows

Columns: service name (the --name of the conversion), repository, commit (the default branch HEAD read on the day), Dockerfile path (always the root), probed port, probe kind, and what the program is. The Dockerfile notes are read from the file; they are hypotheses, not measurements.

| service | repository | commit | Dockerfile | port | probe | program | notes read from the Dockerfile (not measured) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| whoami | traefik/whoami | 1ce75d01b697 | Dockerfile | 80 | http | web server (Go, tiny) | multi-stage Go build, FROM scratch, binary copied: expected to build and to answer on 80 |
| httpbin | postmanlabs/httpbin | 2c4572bb8272 | Dockerfile | 8080 | http | HTTP API test server (Python) | gunicorn on 0.0.0.0:8080 in CMD: expected to answer |
| echo-server | jmalloc/echo-server | 332dd6e8153b | Dockerfile | 8080 | http | HTTP echo API (Go) | COPY of a prebuilt binary artifacts/build/... that is not in the repository: expected missing file |
| datasette | simonw/datasette | 775e8ba28525 | Dockerfile | 8001 | http | web app, SQLite browser (Python) | CMD datasette with no host: default bind may be 127.0.0.1 inside the container: expected to be unreachable from outside |
| kanboard | kanboard/kanboard | 58a260505821 | Dockerfile | 80 | http | web app, project board (PHP) | alpine base, entrypoint script; EXPOSE 80 443 |
| ttyd | tsl0922/ttyd | 2922cb89f518 | Dockerfile | 7681 | http | CLI that listens: web terminal (C) | COPY of ./dist/${TARGETARCH}/ttyd, a prebuilt binary not in the repository: expected missing file |
| gitea | go-gitea/gitea | b1a6cdadc83e | Dockerfile | 3000 | http | web app, git server (Go) | 3-stage build including frontend (pnpm, make): long; the port is 3000, SSH 22 also exposed |
| gogs | gogs/gogs | c2380640f6f0 | Dockerfile | 3000 | http | web app, git server (Go) | node and go build stages; ENTRYPOINT is docker/start.sh |
| filebrowser | filebrowser/filebrowser | 833d908884d5 | Dockerfile | 80 | http | web app, file manager (Go) | COPY filebrowser /bin/filebrowser, a prebuilt binary: expected missing file |
| changedetection | dgtlmoon/changedetection.io | d29009b3478b | Dockerfile | 5000 | http | web app, page change monitor (Python) | pip install into a builder stage; ENTRYPOINT docker-entrypoint.sh |
| dashy | lissy93/dashy | ea81d6cbdcb5 | Dockerfile | 8080 | http | dashboard (Node) | yarn build in a builder stage; node server.js |
| homepage | gethomepage/homepage | a1e3a5fd26d6 | Dockerfile | 3000 | http | dashboard (Node) | EXPOSE $PORT with ENV PORT=3000: the port is taken from the ENV, not a literal |
| verdaccio | verdaccio/verdaccio | 13e5bc79fefc | Dockerfile | 4873 | http | package registry (Node) | EXPOSE $VERDACCIO_PORT, VERDACCIO_PORT=4873 in ENV; CMD reads it through a shell |
| http-echo | mendhak/docker-http-https-echo | 184fd2ab87a9 | Dockerfile | 8080 | http | HTTP echo API (Node) | EXPOSE $HTTP_PORT $HTTPS_PORT with ENV HTTP_PORT=8080: probe is the first port |
| shlink | shlinkio/shlink | 80599b89ff9b | Dockerfile | 8080 | http | URL shortener API (PHP) | ENTRYPOINT docker-entrypoint.sh; may need a database or an init step |
| directus | directus/directus | 4856582eec1e | Dockerfile | 8055 | http | CMS and API (Node) | no environment given: Directus needs KEY, SECRET and admin settings, so the expected result is a start failure |
| ntfy | binwiederhier/ntfy | 889b6f071acd | Dockerfile | 80 | http | push notification server (Go) | COPY ntfy /usr/bin, a prebuilt binary: expected missing file |
| mailpit | axllent/mailpit | d54514ceb52c | Dockerfile | 8025 | http | mail server, web UI on 8025 (Go) | EXPOSE 1025 1110 8025: the probe is the web UI on 8025 |
| coredns | coredns/coredns | a0606842e8fa | Dockerfile | 53 | tcp | DNS server (Go) | COPY coredns /coredns, a prebuilt binary: expected missing file; the probe is TCP 53 |
| prometheus | prometheus/prometheus | ad8f26eed18a | Dockerfile | 9090 | http | monitoring server (Go) | COPY .build/${OS}-${ARCH}/prometheus: a build output, not in the repository: expected missing file |
| etcd | etcd-io/etcd | 1f940dc7ecd1 | Dockerfile | 2379 | tcp | key-value database (Go) | no COPY of a binary in the Dockerfile read: CMD /usr/local/bin/etcd may not exist: expected start failure; probe is TCP 2379 |
| syncthing | syncthing/syncthing | 992ae894a44d | Dockerfile | 8384 | http | file sync app (Go) | builder stage with a Go build; the program listens on 8384 |
| wallos | ellite/Wallos | 6e43a0d81997 | Dockerfile | 80 | http | web app, subscriptions (PHP) | php-fpm with nginx.conf, cron and startup.sh |
| excalidraw | excalidraw/excalidraw | 542ad76fa696 | Dockerfile | 80 | http | static web app behind nginx (Node build) | yarn build:app:docker in the build stage; the output is served by nginx |
| tile38 | tidwall/tile38 | 34f86375d07f | Dockerfile | 9851 | tcp | geo database (Go) | FROM alpine and CMD tile38-server: no COPY or install of the binary is in the Dockerfile read: expected start failure; probe is TCP 9851 |
| redlib | redlib-org/redlib | ba116c1186f6 | Dockerfile | 8080 | http | web frontend (Rust) | FROM alpine and CMD redlib: no COPY of the binary in the Dockerfile read: expected start failure |
| homarr | ajnart/homarr | c5873c6e4811 | Dockerfile | 7575 | http | dashboard (Node) | COPY of .next/standalone, a build output of the repository that must exist before the build: expected missing file |
| glance | glanceapp/glance | 53aec7f392ca | Dockerfile | 8080 | http | dashboard (Go) | go build in the builder stage: expected to build; config file given in ENTRYPOINT |
| linkwarden | linkwarden/linkwarden | 24adcc146ba3 | Dockerfile | 3000 | http | web app that needs a database (Node) | needs a PostgreSQL database and a secret: expected start or first-request failure without them |
| reactive-resume | reactive-resume/reactive-resume | 897bcf8e740a | Dockerfile | 3000 | tcp | web app that needs a database (Node) | needs a PostgreSQL database and secrets: expected failure without them; probe is TCP 3000 |

Base of the branch: check/top30 is feat/barenames at 5677ee9 (which contains feat/modules at 35e8082, the --dockerfile mode) plus the workflow and this file. The tool is built in each job from that checkout.

## Method

The workflow is .github/workflows/top30.yml on branch check/top30 (fork AngeloRubens/dock2nano). It has one job per row, fail-fast off, and runs on a push to a check/** branch whose head commit message contains [top30], and by hand. Each job prints its commits: "ROW dock2nano commit" (the checkout) and "ROW ops commit" (the ops build).

Ops: built from nanovms/ops 2177c549df3fab2662d6386042c74bec859275bd, the pin of compose-up.yml, with the nightly nanos kernel copied in as compose-up.yml does. The fork branches feat/from-docker-trace and feat/from-dockerfile (AngeloRubens/ops) are not on top of that pin (diverged: 10 behind and 10 ahead, and 10 behind and 94 ahead), and the tool does not call from-docker: it observes with its own code (internal/observe, through docker), so no fork build is used.

Each row, following the instructions of the tool and of docs/ only:

1. Clones the repository at the pinned commit into a directory named after the row, so that the default name of the conversion (the name of the context directory) is the row name. Nothing is edited.
2. Builds the image with docker build (timed in the job; the conversion builds it again).
3. Runs convert --dockerfile PATH -o DIR --ops-home OPS_HOME --pull, the flags of the usage text. The default observation time (30 seconds) is used; no --command, --with, --exercise or --name flag.
4. Runs the printed next-step lines exactly as printed: the ops pkg get line (once), then the ops compose up line. docs/limits.md says ops compose up needs retries, so up to three tries are made, with ops compose down between them.
5. Runs each printed post-up command ("then, once X is up: ...") as printed, if the report prints one.
6. Waits 60 seconds, reads the address from ops instance logs, and probes with the strict probe of compose-up.yml: 24 tries, 10 seconds apart; 2xx or 3xx, or an open TCP port, is green; 4xx and 5xx are "reached, not a success"; no answer is red.

Every job prints lines that start with ROW: the record of the table. A failed row prints its first error line as "ROW first error".

Rules: no Dockerfile edited, no environment given, no retry of the tuning. Extra row runs: one, for filebrowser (a CI infrastructure failure, see Results). The follow-up run 45439008280 (see Follow-up) is the one further run: 23 rows, once.

## Results

Run 45432518617 (workflow top30, branch check/top30, commit a3d780f). Each job used: dock2nano a3d780f (feat/barenames 5677ee9 merged, which contains feat/modules 35e8082), ops 2177c549df3fab2662d6386042c74bec859275bd (the pin of compose-up.yml). Run 45431721230 (commit 8de0e48, base feat/modules without barenames) was cancelled as superseded and is not a result.

Counts of 30: converted 18 (convert exit 0, compose.yaml written); started 11 (ops compose up ok); answered 6 (the probe got an HTTP status or an open TCP port); green 5 (2xx/3xx or open port).

Extra row run: filebrowser, job 138581409098 failed in the step that builds dock2nano, with "##[error] ... github.com/go-ini/ini@v1.52.0: read https://proxy.golang.org/... stream error: stream ID 525; INTERNAL_ERROR". Rerun of that job alone (job 138596712813, same run): the row ran and the docker build failed. The rerun is the only extra run.

Convert was not run for the 12 rows whose docker build failed (my choice, not in the instructions): what dock2nano reports for those Dockerfiles is not measured in this run. The follow-up below measures it.

| row | repository | converted | started | probe | run id (job) | first error / reason |
| --- | --- | --- | --- | --- | --- | --- |
| whoami | traefik/whoami | yes | yes | success, 200 on 80 | 45432518617 (138581408988) | none |
| httpbin | postmanlabs/httpbin | yes | yes | no answer (000 x24) | 45432518617 (138581408983) | console: "OSError: [Errno 38] Function not implemented" at os.fork in gunicorn spawn_worker |
| echo-server | jmalloc/echo-server | no | no | not run | 45432518617 (138581408924) | docker build: "/artifacts/build/release/linux/amd64/echo-server": not found |
| datasette | simonw/datasette | no | no | not run | 45432518617 (138581408894) | docker build: "HTTP error 404 while getting https://github.com/simonw/datasette/archive/refs/tags/.zip" (VERSION empty) |
| kanboard | kanboard/kanboard | yes | no | not run | 45432518617 (138581408379) | ops compose up 3 of 3: "ip timeout" |
| ttyd | tsl0922/ttyd | no | no | not run | 45432518617 (138581408878) | docker build: "/dist/amd64/ttyd": not found |
| gitea | go-gitea/gitea | yes | no | not run | 45432518617 (138581409132) | ops compose up 3 of 3: "ip timeout" |
| gogs | gogs/gogs | yes | no | not run | 45432518617 (138581408958) | ops compose up 3 of 3: "ip timeout" |
| filebrowser | filebrowser/filebrowser | no | no | not run | 45432518617 (rerun 138596712813; first try 138581409098 infra) | docker build: "/filebrowser": not found |
| changedetection | dgtlmoon/changedetection.io | yes | yes | success, 200 on 5000 | 45432518617 (138581408801) | none |
| dashy | lissy93/dashy | yes | yes | no answer (000 x24) | 45432518617 (138581408865) | after the wait ops instance list shows only dns; console has no program line |
| homepage | gethomepage/homepage | yes | yes | reached, 400 x24 | 45432518617 (138581408805) | body: {"error":"Host validation failed. See logs for more details."} (the probe sends Host ip:port) |
| verdaccio | verdaccio/verdaccio | yes | yes | no answer (000 x24) | 45432518617 (138581408914) | after the wait ops instance list shows only dns; console has no program line |
| http-echo | mendhak/docker-http-https-echo | yes | yes | success, 200 on 8080 | 45432518617 (138581409210) | none |
| shlink | shlinkio/shlink | no | no | not run | 45432518617 (138581409134) | docker build: "Failed to download rr", "1 of 1 download(s) failed" |
| directus | directus/directus | yes | yes | no answer (000 x24) | 45432518617 (138581409306) | after the wait ops instance list shows only dns; console has no program line |
| ntfy | binwiederhier/ntfy | no | no | not run | 45432518617 (138581408916) | docker build: "/ntfy": not found |
| mailpit | axllent/mailpit | yes | yes | success, 200 on 8025 | 45432518617 (138581408755) | none (EXPOSE lists 1025 first; probe is 8025) |
| coredns | coredns/coredns | no | no | not run | 45432518617 (138581408912) | docker build: "/coredns": not found |
| prometheus | prometheus/prometheus | no | no | not run | 45432518617 (138581409499) | docker build: "/.build/linux-amd64/prometheus": not found |
| etcd | etcd-io/etcd | no | no | not run | 45432518617 (138581409055) | docker build: "/etcd--linux-amd64/etcd": not found |
| syncthing | syncthing/syncthing | yes | no | not run | 45432518617 (138581408927) | ops compose up 3 of 3: "ip timeout" |
| wallos | ellite/Wallos | yes | yes | no answer (000 x24) | 45432518617 (138581408904) | after the wait ops instance list shows only dns; console has no program line |
| excalidraw | excalidraw/excalidraw | yes | yes | success, 200 on 80 | 45432518617 (138581408774) | none |
| tile38 | tidwall/tile38 | no | no | not run | 45432518617 (138581408715) | docker build: "/packages/tile38--linux-amd64/tile38-benchmark": not found |
| redlib | redlib-org/redlib | no | no | not run | 45432518617 (138581409145) | docker build: RUN curl of the release tarball "did not complete successfully: exit code: 1" |
| homarr | ajnart/homarr | no | no | not run | 45432518617 (138581408680) | docker build: "/.next/static": not found |
| glance | glanceapp/glance | yes | no | not run | 45432518617 (138581409083) | ops compose up 3 of 3: "ip timeout" |
| linkwarden | linkwarden/linkwarden | yes | no | not run | 45432518617 (138581408940) | ops compose up 3 of 3: "ip timeout" (the report also prints a Prisma error: container stopped with status 1) |
| reactive-resume | reactive-resume/reactive-resume | yes | no | not run | 45432518617 (138581408967) | ops compose up 3 of 3: "ip timeout" |

Not converted, quoted from the report (converted rows only): homepage: "unsupported dockerfile: not converted: line 45: COPY --link". Healthcheck notes (not run by ops compose): dashy, excalidraw, homepage, kanboard, wallos. Process notes ("unsupported processes ... started N child processes ... nanos has no fork"): httpbin, verdaccio, dashy, gitea. Other notes printed: "warning: port N could not be asked for /: dial tcp ...: connect: connection refused" (most converted rows), "could not read /proc/net/tcp ... exit status 126/128" (whoami, syncthing, glance), "approximated user" (http-echo), "note expose: expose and the EXPOSE of the image ... do not publish a port" (changedetection, http-echo).

Post-up: no report printed a "then, once X is up" line in any of the 18 converted rows, so no post-up command ran.

Address of each started row: from the console "assigned 192.168.33.N" line (ops instance logs).

## Follow-up: run 45439008280

Run 45439008280 (workflow top30, branch check/top30, matrix commit 82c0ea4). The matrix is 23 rows: the 12 rows of the first run whose docker build failed, the 7 with "ip timeout", and the 4 with no answer (dashy, verdaccio, directus, wallos). The 7 that answered in the first run were not rerun. Ops is the same pin, 2177c549. The tool code is the same as a3d780f: `git diff a3d780f HEAD -- '*.go'` is empty since then; the ROW lines print dock2nano=82c0ea4 because that commit is the checkout of the job (it holds the workflow change only). Commit dff626d (skip ci, not run) fixes one line of the workflow, see below.

Conclusion of the run: failure, as in the first run (a red row is a row that did not answer). Jobs: 22 ran their row to the end. Linkwarden failed in the step "ops from source", before its row ran: `go build -o /tmp/ops .` printed "provider/aws/aws.go:12:2: github.com/aws/aws-sdk-go-v2/service/ebs@v1.27.10: read ... stream error: stream ID 117; INTERNAL_ERROR". This is the same kind of infrastructure failure as the filebrowser first try. Not rerun: the follow-up was meant to run once.

Two changes of the workflow in this follow-up, both in .github/workflows/top30.yml: (1) when the docker build fails, the row runs convert on the Dockerfile as it is (same flags as the converted rows) and stops; (2) on every failed try of ops compose up, and at the end of each row, the workflow saves "ops instance list" and "ops instance logs NAME" (files instances-attempt-N.txt, console-attempt-N.txt, instances-final.txt, console-final.txt in the artifact). Defect found in the run: under the default shell of GitHub Actions (bash -e), a failing convert ended the step before its ROW lines, so the lines "ROW convert after the failed docker build" did not print for any row. The tool output is in the artifact (report-after-build-fail.txt) and the exit code is the step exit (1), read from the step log. Commit dff626d makes the line `|| xexit=$?`; it was not run.

### A. Docker build failed (11 rows; shlink built this time)

Shlink: its docker build succeeded in this run (117 seconds). In the first run it failed with "Failed to download rr". It converted (convert_exit=0) and is in table C.

For the other 11, the tool printed (report-after-build-fail.txt, 9 to 10 lines each): the first line "NAME: building dock2nano/NAME/NAME:latest", then "dock2nano: service NAME: docker build: docker build --file /tmp/w/NAME/Dockerfile --tag ... --quiet -- /tmp/w/NAME: exit status 1: Dockerfile:N", then the Dockerfile excerpt with the failing line marked ">>>", then the docker ERROR line. No dock2nano line names the missing file or says what to do; the report says nothing else. No compose directory was written. The step exit code is 1 for all 11.

| row | line 2 of the tool output (quoted, cut) | docker ERROR line (the cause, as docker printed it) | first run said |
| --- | --- | --- | --- |
| echo-server | "dock2nano: service echo-server: docker build: ... exit status 1: Dockerfile:3" | "/artifacts/build/release/linux/amd64/echo-server": not found | same |
| datasette | "... service datasette: ... exit status 1: Dockerfile:13" | process "/bin/sh -c pip install https://github.com/simonw/datasette/archive/refs/tags/${VERSION}.zip ..." did not complete successfully | HTTP 404 on the same URL |
| ttyd | "... service ttyd: ... exit status 1: Dockerfile:9" | "/dist/amd64/ttyd": not found | same |
| filebrowser | "... service filebrowser: ... exit status 1: Dockerfile:21" | "/filebrowser": not found | same |
| ntfy | "... service ntfy: ... exit status 1: Dockerfile:16" | "/ntfy": not found | same |
| coredns | "... service coredns: ... exit status 1: Dockerfile:8" | "/coredns": not found | same |
| prometheus | "... service prometheus: ... exit status 1: Dockerfile:18" | "/.build/linux-amd64/promtool": not found | "/.build/linux-amd64/prometheus" (docker names the first missing COPY; it varies) |
| etcd | "... service etcd: ... exit status 1: Dockerfile:9" | "/etcd--linux-amd64/etcdutl": not found | "/etcd--linux-amd64/etcd" (same reason) |
| tile38 | "... service tile38: ... exit status 1: Dockerfile:11" | "/packages/tile38--linux-amd64/tile38-benchmark": not found | same |
| redlib | "... service redlib: ... exit status 1: Dockerfile:7" | process "/bin/sh -c curl -L ...redlib-${TARGET}.tar.gz ... | tar xz" did not complete successfully: exit code: 1 | same |
| homarr | "... service homarr: ... exit status 1: Dockerfile:18" | "/.next/static": not found | same |

### B. ip timeout (6 rows run, linkwarden not run in this follow-up)

Compared with whoami (first run, job 138581408988, artifact top30-whoami): its up.log has "spawning instance.." and no "couldn't find mac" line; its console has "[3.348349] en1: assigned 192.168.33.85" and "Starting up on port 80"; ops instance list shows whoami Running at 192.168.33.85. The six B rows below had, in all three tries, "couldn't find mac" and "mac is an empty string" (pairs), and no "en1: assigned" line in any console.

| row | docker build, convert | ops compose up tries | "couldn't find mac" lines per try (up.log) | console of the instance (instance logs, after try 3) | program output in the console | the report (observation, same as first run) |
| --- | --- | --- | --- | --- | --- | --- |
| kanboard | ok, 0 | 3 of 3 "ip timeout" | 19 | 0 lines | none | "the program started 9 child processes ... nanos has no fork" |
| gitea | ok, 0 | 3 of 3 "ip timeout" | 19 | 0 lines | none | "the program started 36 child processes" |
| gogs | ok, 0 | 3 of 3 "ip timeout" | 19 | 0 lines | none | "the program started 200 child processes" |
| syncthing | ok, 0 | 3 of 3 "ip timeout" | 18 | 2 lines | yes: "2026-11-24 16:41:28 INF Invalid version string "992ae894";" then "does not match regexp ^v\d+\.\d+\.\d+..." | "the container stopped with status 1 before the end of the observation" |
| glance | ok, 0 | 3 of 3 "ip timeout" | 18 | 1 line | yes: "parsing config: reading /app/config/glance.yml: open /app/config/glance.yml: no such file or directory" | "the container stopped with status 1" |
| reactive-resume | ok, 0 | 3 of 3 "ip timeout" | 17 | 20 lines | yes: "Error [ERR_MODULE_NOT_FOUND]: Cannot find module '/app/apps/server/node_modules/@t3-oss/env-core/dist/standard.js' imported from /app/apps/server/node_modules/@t3-oss/env-core/dist/index.js" | "the container stopped with status 1" |
| linkwarden | not run in this follow-up (ops build failed, see above) | first run: 3 of 3 "ip timeout", 19 lines per try | first run: 19 | first run: not captured | first run report: "Prisma schema loaded from packages/prisma/schema.prisma | Error: ..." | first run: "the container stopped with status 1" |

Every try of the six also printed "no sysroot in package", "spawning instance..", and in try 1 "ip link show dev ops0 exit status 1" (as whoami did). In each of the six, the instance list at the end of try 3 showed only the dns instance (the program instance is absent or stopped). Guest booted: the console of kanboard, gitea and gogs is empty, so nothing can be said about the boot; syncthing, glance and reactive-resume printed the program's own error and no "en1" line (no kernel or network line at all), so the console shows no address for the guest. What the output shows is that the program exited with status 1 (glance, reactive-resume, syncthing) or that nothing was printed (kanboard, gitea, gogs). Not established: why ops got no mac for the instance.

### C. No answer (000 x24): dashy, verdaccio, directus, wallos, shlink

| row | ops compose up | address (console "assigned") | probe codes | console at the end (instance logs) | instance list at the end | program output |
| --- | --- | --- | --- | --- | --- | --- |
| dashy | ok, try 1 | 192.168.33.90 | 000 x24 | 2 lines: "[3.346108] en1: assigned 192.168.33.90" | dns and dashy, both Running | none |
| verdaccio | ok, try 1 | 192.168.33.162 | 000 x24 | 2 lines: "[3.476718] en1: assigned 192.168.33.162" | verdaccio Running | none |
| directus | ok, try 1 | 192.168.33.178 | 000 x24 | 2 lines: "[3.722702] en1: assigned 192.168.33.178" | directus Running | none |
| wallos | ok, try 1 | 192.168.33.238 | 000 x24 | 2 lines: "[3.443617] en1: assigned 192.168.33.238" | wallos Running | none |
| shlink | ok, try 1 | 192.168.33.48 | 000 x24 | 2 lines: "[3.396552] en1: assigned 192.168.33.48" | shlink Running | none |

The program instance is Running in ops and has an address, the guest got its address, and the program printed nothing in the console. Correction of the first run: its text said "after the wait ops instance list shows only dns". That is wrong: the first run's instances.txt of dashy, verdaccio, directus and wallos lists the program instance as Running (for example dashy 192.168.33.150). Not diagnosed: whether the program listens on the port of the probe; no HTTP answer on any try.

## Observed failure causes, grouped

Fork or CI: filebrowser first try, job 138581409098: "stream error: stream ID 525; INTERNAL_ERROR" from proxy.golang.org while building dock2nano (infrastructure, rerun allowed).

Missing file in the build context (prebuilt binary or build output not in the repository): ntfy "/ntfy": not found; coredns "/coredns": not found; prometheus "/.build/linux-amd64/prometheus": not found; etcd "/etcd--linux-amd64/etcd": not found; ttyd "/dist/amd64/ttyd": not found; echo-server "/artifacts/build/release/linux/amd64/echo-server": not found; tile38 "/packages/tile38--linux-amd64/tile38-benchmark": not found; homarr "/.next/static": not found; filebrowser "/filebrowser": not found.

Network or build argument: datasette "HTTP error 404 while getting https://github.com/simonw/datasette/archive/refs/tags/.zip" (VERSION is empty, no value given); shlink "Failed to download rr"; redlib curl of the release tarball, exit code 1.

Program: httpbin "OSError: [Errno 38] Function not implemented" (os.fork, gunicorn workers; nanos has no fork, as docs/limits.md "No fork" says).

Ip timeout, ops compose up failed 3 of 3: kanboard, gitea, gogs, syncthing, glance, linkwarden, reactive-resume ("ip timeout" in up.log, every try; the follow-up, table B, has the console and the program output).

No answer, the instance is Running and silent: verdaccio, wallos, directus, dashy, shlink (see the follow-up, table C), and httpbin (see above, the fork error). Not diagnosed. (The first run's text said the instance list showed only dns: that was wrong, see the follow-up.)

Port or Host: homepage 400 "Host validation failed" (the probe sends the address as Host; the same effect is described in docs/coverage.md for django).

## Documentation check

Every item: file and line, what was unclear, missing, wrong, or contradicted by the tool output.

1. README.md, named in the brief as the first document to read: there is no README.md at the root of the repository (checked at check/top30). Nothing else in the docs describes the usage of convert as a whole. Guess: the usage text of the tool (cmd/app.go, lines 36 to 122) was used as the instruction.
2. --dockerfile mode: not in docs/ at all (grep of docs/*.md finds no --dockerfile, no --name, no --context). The only description is the usage text, cmd/app.go lines 49 to 53. What I had to guess: that the context default is the Dockerfile directory and that the service name is the directory name (cmd/app.go line 53 says so; I relied on it).
3. An early working rule of the project, which said that the tool calls ops: "Si chiama ops (ops pkg from-docker --observe, ops compose) per cio che ops gia fa". Contradicted: the tool never runs the ops binary (it prints the commands; there is no exec of ops in internal/ or cmd/). The observation runs through docker with the code in internal/observe.
4. docs/limits.md line 122: the observation is described as "from-docker --observe, a port of nanovms/ops#1802". Contradicted by the code (see 3). Also, the ops fork branches named for it (feat/from-docker-trace, feat/from-dockerfile in AngeloRubens/ops) are not on top of the 2177c549 pin (diverged), so a reader cannot reproduce the observation with the pin.
5. docs/limits.md line 142: "ops compose up panics inside ops when the dns instance is late; the tool needs retries". The tool prints one ops compose up command and no retry; a user who runs the printed command gets no retry. What I had to guess: the number of tries (I used three, as compose-up.yml does).
6. Printed next steps (cmd/app.go nextSteps, about line 466 onward): "sudo env OPS_HOME=... PATH="$PATH" ops compose up -f ..." is printed with no note on the ip timeout that all 7 failed rows showed. Missing.
7. Report notes that no doc explains (grep of docs/ finds only docs/results.md line 39 for "could not be asked"): "warning: port N could not be asked for /: dial tcp ...: connection refused"; "note expose: expose and the EXPOSE of the image ... do not publish a port"; "approximated user"; "unsupported processes: ... nanos has no fork" (docs/limits.md has a No fork section, but the printed text does not point to it); "could not read /proc/net/tcp ... exit status 126". Missing.
8. Dockerfile instructions the tool does not convert: "unsupported dockerfile: not converted: line 45: COPY --link" (homepage) is printed, but no doc lists the Dockerfile instructions that are not converted (docs/limits.md has no Dockerfile section). Missing.
9. --seconds: default 30 (cmd/app.go line 58); no doc says how long a Dockerfile service needs to be observed. compose-up.yml uses 90 in CI, which is not written in the docs. I used the default.
10. The docker build of a Dockerfile that copies a file not in the repository (12 rows): the tool's own error is not known to me because I did not run convert for them (see Results). The docs say nothing about a missing build input for a Dockerfile.
11. EXPOSE with a variable (homepage "EXPOSE $PORT", verdaccio "EXPOSE $VERDACCIO_PORT", http-echo "EXPOSE $HTTP_PORT $HTTPS_PORT"): no doc says which port the probe should use; I used the value of the ENV or ARG of the Dockerfile.
12. Post-up: no row printed a post-up line, so the step in the printed next steps was not exercised; the docs and the printed text could not be checked on a real run here.

## What is not measured

Conversion of the rows with a docker build failure: measured in the follow-up (11 rows; the output of convert for the Dockerfile as it is). Linkwarden in the follow-up (its job failed in the ops build). Post-up scripts. Any program that answered 200 beyond the first try. The cause of the no-answer rows (verdaccio, wallos, directus, dashy, httpbin except the fork error). The ip timeout causes (only the first line of up.log is quoted).

## Rerun on feat/modules d784c7f: runs 45462110286 and 45467614282

Two runs of the workflow top30 on the branch check/top30-d784 (feat/modules d784c7f, which contains the build-failure hint and the bare-name notes), ops 2177c549, the 23 rows of the follow-up. Run 45462110286: 17 rows ran to their ROW result; 6 (dashy, datasette, echo-server, glance, reactive-resume, syncthing) failed before it, in the step that builds ops from source (go build, module download from proxy.golang.org); echo-server also printed a source=fail line from the checkout of its sha in the same step. Run 45467614282: those 6 rows only, with the go build of ops and of the tool tried up to 3 times (dock2nano 782a5e0, the same tool code plus the workflow change); all 6 ran to their ROW result. Both runs concluded with failure, as before (a red row is a row that did not answer).

Nothing answered in the rerun. Per row:

| row | result in the rerun | same as the follow-up |
| --- | --- | --- |
| coredns, etcd, filebrowser, homarr, ntfy, prometheus, redlib, tile38, ttyd | docker build failed, convert run on the Dockerfile as it is, exit 1, no compose.yaml | yes (same docker errors) |
| echo-server | docker build failed ("/artifacts/build/release/linux/amd64/echo-server": not found), convert exit 1 | yes |
| datasette | docker build failed (pip install of the zip of ${VERSION} did not complete successfully), convert exit 1 | yes |
| gitea, gogs, kanboard, linkwarden | converted, ops compose up "ip timeout" in 3 of 3 tries; console of the instance: 0 lines (gitea, gogs, kanboard), 1 line (linkwarden) | yes; linkwarden now measured (not run in the follow-up) |
| syncthing, glance, reactive-resume | converted, "ip timeout"; console 2, 1 and 20 lines | yes |
| dashy | converted, started, address 192.168.33.16:8080, 24 tries all 000 | yes |
| directus, shlink, verdaccio, wallos | converted, started, 24 tries all 000 | yes |

The hint of the tool on a failed docker build was printed after the docker text in every row whose build failed: 11 of 11 rows (the 9 of the first run plus echo-server and datasette in the second): "the Dockerfile copies \"<path>\" and it is not in the build context ..." for the missing files (the path as docker named it, for example /.build/linux-amd64/promtool, /etcd--linux-amd64/etcdutl), and "a RUN step of the Dockerfile fails, so the build itself fails: run docker build without --quiet ..." for redlib and datasette. The hint is a guess about the cause, not a measurement of it.

Not measured: the cause of the rows with 000 (dashy, directus, shlink, verdaccio, wallos) and of the ip timeout of gitea, gogs, kanboard and linkwarden (their consoles have 0 or 1 lines).

## Diagnosis and fixes of the rows that did not start or did not answer

Branches: fix/top30-diag (the changes of the tool, tests, docs), check/top30-diag (the workflow with the evidence steps), check/top30-fix1 and check/top30-fix2 (the rows rerun with the fixes), check/top30-fix3 (shlink on the cwd fix), check/top30-revert, check/top30-revert2, check/top30-revert3 (all changes removed at once, tests kept) and check/top30-revert4 (a matrix: one change removed per job). Evidence added to the workflow: the config of the image, the files of the image, "docker run" of the image alone for 25 seconds, the raw strace of each observation (DOCK2NANO_KEEP_TRACE), the files and the manifest of the package, a port scan (nmap 1 to 10000) of the guest. Runs: 45485671510 (diagnosis, 12 rows), 45489113069 (10 rows with the fixes, some with a compose file from ci/top30-compose), 45492200295 (shlink and dashy after the thread fix), 45496410983 (shlink after the cwd fix). Cause and fix per row are in docs/limits.md, sections after "Hub packages".

| row | cause | measured or hypothesis | fix | before | after |
| --- | --- | --- | --- | --- | --- |
| dashy | tini taken for the program (tini cannot fork) | measured: package.manifest Program /sbin/tini, nmap all ports closed, run 45485671510 | init passed over | 000 x24, run 45467614282 | 200, runs 45489113069 and 45492200295 |
| verdaccio | dumb-init taken for the program | measured, same evidence | init passed over | 000 x24, run 45462110286 | 200, run 45489113069 |
| directus | the observation failed: HOME=/root and pm2 cannot write /root/.pm2 (EACCES in the strace); the program chosen was node cli.js bootstrap | measured | HOME of the user of the image | 000 x24 | still 000 x24 (run 45489113069): program is now node docker-entrypoint.cjs; console "futex op 3 not implemented" twice then nothing; FUTEX_REQUEUE or the fork of pm2-runtime, not told apart (hypothesis) |
| wallos | dumb-init taken for the program, then startup.sh (a shell) starts nginx, php-fpm and crond | measured (observation, docker run) | init passed over; the program is now busybox sh startup.sh, and the report has the processes item. The process supervisor note could not fire here (not measured). | 000 x24 | still 000 x24 (run 45489113069); with php -S as the only process also 000 x24, silent, cause unknown (hypothesis: php -S does not listen on nanos) |
| shlink | the program chosen was a php worker (children of rr started from threads); then the manifest cwd was where rr ended (/etc/shlink/config/roadrunner), not where it started; then rr needs fork for its php workers | measured | starter of a process is the nearest process that executed a program (45492200295); cwd read from the trace at the execve (45496410983) | 000 x24 (build failed in run 45485671510: rr get) | red. 45492200295: rr is the program, compose up failed 3 of 3 with ip timeout, no probe ran (console: chdir error). 45496410983: cwd is /etc/shlink, rr starts its plugins, then "fork/exec /usr/local/bin/php: function not implemented", compose up failed 3 of 3 with ip timeout, no probe ran. Hard limit (no fork). |
| syncthing | git describe in the build gives the commit id with a shallow clone: "Invalid version string" (docker run fails the same) | measured | workflow: full clone for the row | ip timeout, runs 45462110286, 45467614282 | 200, run 45485671510 |
| glance | the image needs /app/config/glance.yml (docker run fails the same) | measured | none in the tool; use the compose file with the bind mount | ip timeout | 200 with docs/glance.yml bound, run 45489113069 |
| reactive-resume | on nanos: files opened through a pnpm link carried as a real directory (ERR_MODULE_NOT_FOUND); in docker: APP_URL, AUTH_SECRET, DATABASE_URL missing | measured | link kept | ip timeout | program runs to "Running database migrations" and ECONNRESET 127.0.0.1:5432, run 45489113069; needs a postgres (not tried), port 3000 closed |
| linkwarden | DATABASE_URL missing (Prisma P1012, docker run fails the same) | measured | none (needs the compose file and a postgres) | ip timeout | not rerun |
| gitea | s6-svscan taken for the program, no fork | measured (program, empty console); the recipe is measured | process supervisor note; recipe command gitea web | ip timeout | 200 with command ["/usr/local/bin/gitea","web"], run 45489113069 |
| gogs | s6-svscan; also app.ini missing (docker run fails the same) | measured | process supervisor note | ip timeout | not rerun |
| kanboard | s6-svscan (nginx and php-fpm); the entrypoint ignores its arguments | measured | process supervisor note | ip timeout | with entrypoint php -S: 000 x24, silent (run 45489113069), cause unknown |

Revert checks. Run 45507209019 (check/top30-revert4, workflow revert4, tests of fix/top30-diag) is a matrix of 69 jobs. Each job removes ONE change from the code, keeps all the tests, and runs the tests of internal and cmd. All 69 are red, and the log of each job lists the tests that failed ("REVERT <name>: failed tests:"). The jobs: init-passover, init-names-catatonit-dockerinit, init-arch-and-version-names, starter-roots, starter-notrun, starter-childlaunchers, cwd-at-execve, cwd-shared-by-threads, pid-changed-regexp, pid-changed-scan, superseded-swap, home-of-user, named-user-lookup, home-unknown-warning, passwd-home, link-dir-outside-sysroot, link-target-outside-sysroot, link-to-itself, link-into-own-subdir, link-to-ancestor, link-clash, link-dir-modes, link-readonly-source, newlink-parent-outside, copy-parent-outside, skipped-is-a-warning, launcher-note-leaves-init-out, npm-sentence-only-for-launchers, init-passed-over-note, init-kept-item, supervisor-message, supervisor-by-name, supervisor-python-option, link-text-leads-out, console-link-guard, copy-source-guard, fetch-guard-dir, fetch-guard-file, outside-link-end-to-end, merge-rollback-files, merge-rollback-dirs, merge-rollback-modes, pending-share, scan-superseded-waiting, scan-superseded-cwd, cwd-out-of-running, link-target-not-in-package, link-target-not-a-directory, cloning-parent, child-chdir-adopted, share-on-clone-fs-only, home-warning-when-home-set, scrub-host-paths, supervisor-option-values, launcher-name-corepack, init-arch-ppc64el, init-arch-mips, init-arch-mipsel, init-arch-mips64el, init-arch-riscv64, link-text-dotdot-after-name, link-text-absolute, merge-blocked-links, copy-again-from-real-parent, clone-open-dropped-on-failure, exit-resets-pid, supervisor-python-dash-m, scrub-name-separator, scrub-error-without-path. The job outside-link-end-to-end removes the guard on the text of a link and the two guards of fetch at once; the link guard alone (link-text-leads-out) already turns TestObserveDoesNotWriteThroughALinkThatLeadsOutOfTheSysroot red on the warning it expects, and only its assertion that the host file is untouched needs the fetch guards removed too.

Not shown red: the report line "these files could not be put back, the directories made were left at mode 0700" of a failed roll-back (a rename back cannot be made to fail in a test; it is written, not run), the two LinkSkipped results for a sysroot or a directory that cannot be resolved (unreachable after the Lstat that comes before), TestLinkHostFileDoesNotFollowAnExistingLinkOutOfTheSysroot (both the guard on the directory and the guard on the target stop it; each has its own test, TestLinkHostFileSkipsADirectoryThatIsOutsideTheSysroot and TestLinkHostFileDoesNotLeadOutOfTheSysroot), the python -c rows of TestSupervisor (the code of -c is not an absolute path, so the search ends without a name; the rows guard against taking the script after it), the keep-the-link merge itself (TestObserveFileOpenedThroughALinkedDirectoryKeepsTheLink and TestLinkHostFileReplacesADirectoryOfFilesOpenedThroughTheLink were red in run 45489183933 with LinkHostFile as it was before), and the guards in the tests (the row "tini with two running children stays", the rows of TestObserveGivesTheProgramTheHomeOfItsUser where HOME is set by the image or the options or the user is root, TestLinkHostFileLeavesAFileAlone), which pass with or without the changes. The earlier runs 45496547670, 45496823457, 45497769380, 45501415047, 45503870282 and 45504426241 are superseded.

## Java and .NET extension: run 45486204970

Twelve more rows, Java and .NET, run once on the branch check/top30-jvm-dotnet (dock2nano a9fb2cd, which is feat/modules 6164e76 plus the workflow change; ops 2177c549 as in the rest of this file). The workflow is .github/workflows/top30.yml on that branch: the same steps as above, with two matrix columns more, dockerfile (path of the Dockerfile inside the repository) and context (build context, relative to the repository root). The job runs docker build -f DOCKERFILE CONTEXT and convert --dockerfile DOCKERFILE --context CONTEXT --name ROWNAME (the name is given because the context directory is no longer named after the row); the other flags, the 3 tries of ops compose up, the 60 second wait and the strict probe are unchanged. The go build of the tool and of ops is tried up to 3 times (as in check/top30-d784). No Dockerfile edited, no build argument, no environment, no tuning.

### Selection notes

Stars read with gh api repos/OWNER/NAME on 2026-11-24. The Dockerfile and its port are read from the file. Where the upstream project has no Dockerfile that is usable, the official image repository or the official sample is used, and that is said here:

- Open Liberty: OpenLiberty/open-liberty (1272 stars) has no Dockerfile. The row uses OpenLiberty/ci.docker (the repository of the official image, 48 stars), releases/latest/full/Dockerfile.ubuntu.openjdk17 (it downloads the runtime from Maven Central).
- Tomcat: apache/tomcat (8281 stars) has only modules/stuffed. The row uses docker-library/tomcat (635 stars, the official image), 11.0/jdk21/temurin-noble.
- Spring Boot: spring-projects/spring-petclinic (9677 stars) has only a devcontainer Dockerfile. The rows are the official guide spring-guides/gs-spring-boot-docker (651 stars), complete/Dockerfile, and halo-dev/halo (40391 stars, a Spring Boot application with a root Dockerfile).
- Quarkus: quarkusio/quarkus (15997 stars) has no Dockerfile at its root; the row is the official sample quarkusio/quarkus-quickstarts (2194 stars), getting-started/src/main/docker/Dockerfile.jvm, context getting-started (the project directory, as the Quarkus documentation builds it).
- WildFly: wildfly/wildfly (3201 stars) has no Dockerfile; the row uses jboss-dockerfiles/wildfly (283 stars), the Dockerfile of the image.
- Keycloak (38035 stars): quarkus/container/Dockerfile. Jenkins: jenkinsci/docker (7694 stars; jenkinsci/jenkins, 26809 stars, has none), debian/Dockerfile. SonarQube: SonarSource/docker-sonarqube (1573 stars; SonarSource/sonarqube, 11210 stars, has none), community-build/Dockerfile.
- .NET: dotnet/dotnet-docker (4879 stars), samples/AspNetCoreRazorApp/Dockerfile, the official ASP.NET Core sample (the Dockerfile copies AspNetCoreRazorApp/, so its context is the directory samples/AspNetCoreRazorApp); OrchardCMS/OrchardCore (8229 stars), root Dockerfile; btcpayserver/btcpayserver (7934 stars), root Dockerfile.
- Looked at and not chosen: jellyfin/jellyfin (59719 stars; no Dockerfile in the repository, only a .dockerignore; the Dockerfile is in jellyfin-packaging, 91 stars, a packaging repository), Kavita (its Dockerfile copies _output/*.tar.gz, made by an earlier build), eShop (no Dockerfile found), wildfly/keycloak images beyond those above. nopCommerce could not be read (the repository name I tried returned 404).

The contexts of keycloak and jenkins were my choice from the directory of the Dockerfile, and one of them was wrong, see jenkins below. These choices are hypotheses, not documentation of how the projects build their images.

### The rows and the first measured result

Columns: row, repository at the commit, Dockerfile (context), port to probe (read from the Dockerfile unless said), job id, result. docker_build is the docker build of the job; converted is convert_exit 0 with a compose.yaml; started is ops compose up succeeding; probe is the strict probe. All 12 rows ran to their "ROW result" line (no row was lost to the go build or to the network), so no rerun was made.

| row | repository, commit | Dockerfile (context) | port | job | docker_build | converted | started | probe |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| openliberty | OpenLiberty/ci.docker 359269412a55 | releases/latest/full/Dockerfile.ubuntu.openjdk17 (releases/latest/full) | 9080 (EXPOSE 9080 9443) | 138772144052 | ok (52 s) | yes | yes (try 1) | no-answer (24 x 000) |
| tomcat | docker-library/tomcat 66f36aac8447 | 11.0/jdk21/temurin-noble/Dockerfile (same directory) | 8080 | 138772144379 | ok (33 s) | yes | yes (try 2) | reached-status-404 (24 x 404) |
| spring-guide | spring-guides/gs-spring-boot-docker f6e96e447d8e | complete/Dockerfile (complete) | 8080 (not in the Dockerfile: no EXPOSE; Spring Boot default) | 138772144117 | fail | no (exit 1) | no | not run |
| halo | halo-dev/halo d29609ae2846 | Dockerfile (root) | 8090 | 138772144299 | fail | no (exit 1) | no | not run |
| quarkus-gs | quarkusio/quarkus-quickstarts b3e90af5f60b | getting-started/src/main/docker/Dockerfile.jvm (getting-started) | 8080 | 138772143653 | fail | no (exit 1) | no | not run |
| wildfly | jboss-dockerfiles/wildfly 2c70dcb01c8d | Dockerfile (root) | 8080 | 138772144130 | ok (18 s) | yes | no (ip timeout, 3 of 3) | not run |
| keycloak | keycloak/keycloak 317dc60618ab | quarkus/container/Dockerfile (quarkus/container) | 8080 | 138772144385 | fail | no (exit 1) | no | not run |
| jenkins | jenkinsci/docker 155bf2878d98 | debian/Dockerfile (debian) | 8080 (ARG http_port in the Dockerfile) | 138772144204 | fail | no (exit 1) | no | not run |
| sonarqube | SonarSource/docker-sonarqube d6830792f2f6 | community-build/Dockerfile (community-build) | 9000 | 138772144175 | ok (25 s) | yes | yes (try 1) | no-answer (24 x 000) |
| aspnetapp | dotnet/dotnet-docker 4749d72bef7d | samples/AspNetCoreRazorApp/Dockerfile (same directory) | 8080 | 138772144279 | ok (24 s) | yes | no (ip timeout, 3 of 3) | not run |
| orchardcore | OrchardCMS/OrchardCore d4071e015b9d | Dockerfile (root) | 80 | 138772144341 | fail (33 s) | no (exit 1) | no | not run |
| btcpay | btcpayserver/btcpayserver 06ca9c21682f | Dockerfile (root) | 49392 (no EXPOSE in the Dockerfile; the ASP.NET listening port of the project, not read from a file here) | 138772144414 | ok (75 s) | yes | no (ip timeout, 3 of 3) | not run |

Nothing was green: 0 of 12 answered 2xx or 3xx. Tomcat was reached (404), 2 rows ran and gave no answer, 3 rows converted and did not start, 5 rows failed in docker build, and for those the tool was run on the Dockerfile as it is and exited 1 without a compose.yaml, as in the rest of this file.

### First error per row, quoted from the log

- quarkus-gs: docker build, `ERROR: failed to build: failed to solve: failed to compute cache key: failed to calculate checksum of ref ...: "/target/quarkus-app/quarkus": not found`. The Dockerfile copies the output of mvn package; the same for spring-guide (`"/target/dependency/BOOT-INF/classes": not found`, it expects an unpacked jar). Expected from the Dockerfile and now measured.
- halo: `ERROR: lstat /application/build/libs: no such file or directory` (the Dockerfile copies a jar that gradle makes before).
- keycloak: `#7 ERROR: invalid response status 404` then `failed to load cache key: invalid response status 404`: the ADD of the release tarball of version 999.0.0-SNAPSHOT, the default of KEYCLOAK_VERSION, does not exist.
- jenkins: `failed to calculate checksum of ref ...: "/jenkins-plugin-cli.sh": not found` (also "/jenkins.sh" and "/jenkins.io-2026.key"). That is my context (the directory debian): the files are at the root of the repository, so the context of this project is probably the repository root. The Dockerfile also has `ARG JAVA_RELEASE` with no default, and no build argument is given by the rules. This row therefore does not measure the Jenkins image; it measures the wrong context. Not rerun (the one rerun is for infrastructure only).
- orchardcore: `#13 ERROR: process "/bin/sh -c dotnet publish src/OrchardCore.Cms.Web/OrchardCore.Cms.Web.csproj -c Release -o /app --framework net11.0 /p:RunAnalyzers=false" did not complete successfully: exit code: 1`, with `Failed to restore /source/src/OrchardCore.Cms.Web/OrchardCore.Cms.Web.csproj`. The restore messages were read to this level only; the cause of the restore failure was not read.
- wildfly: converted (the report says the program started 55 child processes, "nanos runs a single process and has no fork"); compose up `ip timeout` in 3 of 3 tries; the console of the instance has 78 lines and starts with `no fault handler`, `lastvector: 000000000000000d (General protection fault)`: the instance crashed in the kernel.
- aspnetapp: converted (report: `unsupported dockerfile: not converted: line 20: COPY --link`); `ip timeout` in 3 of 3; console, 95 lines: `*** signal 11 received by tid 2, errno 0, code 1`, `fault address 0x106150020`, `lastvector: 000000000000000e (Page fault)`.
- btcpay: converted; `ip timeout` in 3 of 3; console, 96 lines: `*** signal 11 received by tid 2, errno 0, code 1`, `fault address 0x107be0020`, `lastvector: 000000000000000e (Page fault)`.
- openliberty: started, address 192.168.33.213, console 11 lines: `Launching defaultServer (Open Liberty 26.0.0.11/...) on Eclipse OpenJ9 VM, version 17.0.21.0.3+1`, `[AUDIT ] CWWKZ0058I: Monitoring dropins for applications.`, then `[ERROR ] CWWKX7500E: The product cannot determine the fully qualified domain name of the host. ... Temporary failure in name resolution` (the host name 192-168-33-213 does not resolve); the probe of 9080: 24 x 000. The console does not show the line that says the server is ready ("ready to run a smarter planet") in those 11 lines; no crash line was printed. The cause of the silence was not measured.
- sonarqube: started, address 192.168.33.34, 24 x 000 on 9000; console, 12 lines, ends with `Exception in thread "main" java.lang.IllegalStateException: Could not read properties from file: /opt/sonarqube/temp/sq-process...properties` and `Caused by: java.io.FileNotFoundException: ... (No such file or directory)`: the web process of SonarQube did not find the properties file its launcher writes in a temp directory (a JVM that launches a second JVM; the report noted child processes for other rows; for this row I did not read the process count).
- tomcat: first try `ip timeout` (the console of that instance has 326 lines and starts with `Handler error` / `java.lang.reflect.InvocationTargetException`), second try started; the console shows `Starting ProtocolHandler ["http-nio-8080"]` and `Server startup in [1188] milliseconds`; GET / answers 404 on all 24 tries. A Tomcat with an empty webapps directory answers 404 at /; the docker-library image is built that way (hypothesis from how Tomcat works, not measured here), so the 404 says the server is running, but it is not a green by the strict probe.

### Conclusions that the run supports

- The Java servers that run from an archive downloaded in the Dockerfile (Tomcat, Open Liberty, SonarQube, WildFly) built and converted; the ones whose Dockerfile expects a build output of the repository (spring-guide, quarkus-gs, halo) or a release that is not published (keycloak) did not build, as the Dockerfile reading predicted.
- On the JVM rows, the JVM under qemu on the CI runner did not give a stable result: Tomcat needed a second try to start (first try: `ip timeout`, `Handler error`), WildFly crashed in the kernel, aspnetapp and btcpay crashed with signal 11 and a page fault. These crashes are quoted, not hidden; their cause (the program, the kernel, the emulation) was not measured.

### Not measured

The cause of the 000 of openliberty and sonarqube, of the crashes of wildfly, aspnetapp and btcpay, and of the restore failure of orchardcore. A jenkins row with the right context (the repository root) and the build argument that the project gives. A run of a second JVM Dockerfile per project, other Open Liberty or Tomcat versions, other .NET images. No second run was made: no row was lost to infrastructure. The "ROW report lines" of the converted rows were read for the lines quoted above only. The artifacts of the run (top30-NAME) hold the full consoles.

## Java and .NET again, with kvm and the fixes

Rows run after the first Java and .NET extension, on a runner with kvm. A probe on the branch mut/kvmprobe (run 46149800711) showed /dev/kvm present, kvm_amd loaded, AMD EPYC 9V74, and qemu with accel=kvm answered "kvm support: enabled". The rows run qemu through a wrapper that adds accel=kvm and -cpu host; ops compose does not set the accelerator itself. Dockerfile unmodified unless said; each result is read from the job logs of the run. The probe is the strict one.

| row | run id | commit | result |
| --- | --- | --- | --- |
| wildfly-hn-a, -b | 46148940246 (check/hn-real) | dock2nano 509144f | 200 (with --command naming java); the tool makes the machine name <package>-host itself |
| aspnet-hn-a, -c | 46148940246 | 509144f | signal 11 in all 3 tries |
| aspnet-hn-b | 46148940246 | 509144f | 200 |
| aspnetapp, DOTNET_GCHeapHardLimit=0x20000000 | 46149673710 (check/hn-net) | 411067b | gc-a 200 after one signal 11, gc-c 200 at the first try, gc-b signal 11 in 3 of 3 tries |
| aspnetapp, dotnet-docker 36d3f44e7719 (.NET 9) | 46149673710 | 411067b | no answer in 3 of 3 rows: "Failed to load System.Private.CoreLib.dll (error code 0x8007000E) ... Out Of Memory" |
| aspnetapp with debugsyscalls="t" (sys-a, sys-b) | 46149673710 | 411067b | signal 11; no syscall trace on the console (the nightly kernel prints none) |
| openliberty | 46150843303 (check/java-all) | feat/modules 76a543e | 200 (1 of 1) |
| tomcat | 46150843303 | 76a543e | started, GET / 404 in 60 of 60 |
| wildfly (no --command) | 46150843303 | 76a543e | ip timeout 3 of 3; console of 78 lines starting with a general protection fault in the kernel |
| sonarqube | 46150843303 | 76a543e | ip timeout 3 of 3 |
| spring-guide, quarkus-gs, halo, keycloak, jenkins | 46150843303 | 76a543e | docker build failed (Dockerfiles copy a build output not in the repository; keycloak 404 on release 999.0.0-SNAPSHOT; jenkins context debian) |
| wildfly (no --command) | 46153712267 (check/java-fix) | feat/script-shell dd7498a (head a8b2f38) | 200; the program started was the shell script standalone.sh, java taken instead |
| spring-guide | 46153712267 | dd7498a (head a8b2f38) | 200 after ./mvnw package and jar extraction before docker build |
| quarkus-gs | 46153712267 | dd7498a (head a8b2f38) | started, GET / 404 in 60 of 60, after mvn package |
| tomcat | 46153712267 | dd7498a (head a8b2f38) | 404 in 60 of 60 |
| sonarqube | 46153712267 | dd7498a (head a8b2f38) | ip timeout 3 of 3 |
| openliberty, halo, keycloak, jenkins | 46153712267 | dd7498a (head a8b2f38) | docker build failed (openliberty: the wget of the Dockerfile, not the tool; jenkins: ARG JAVA_RELEASE without default) |
| helidon-a, -b | 46154261699 (check/java-kvm2) | feat/script-shell dd7498a (head e851cc1) | 200 (helidon-io/helidon-examples 1ea90c46, examples/quickstarts/helidon-quickstart-se) |
| petclinic-kt-a, -b | 46154261699 | dd7498a (head e851cc1) | 200 (spring-petclinic/spring-petclinic-kotlin 9823b3aa) |
| btcpay-a, -b, -c | 46154261699 | dd7498a (head e851cc1) | signal 11 in 3 of 3 tries each |
| keycloak 26.8.2, keycloak-b | 46154898219 (check/java-compose) | feat/script-shell dd7498a (head 7d5b861) | 200 (KEYCLOAK_VERSION=26.8.2, command start-dev, build arguments in a compose file written by the workflow) |
| keycloak 26.8.2, keycloak (a) | 46154898219 | dd7498a (head 7d5b861) | started, no answer: NoSuchFileException /opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar, which the trace only had in statx calls while the other row opened it |
| activemq (apache/activemq 2dae41f0, assembly/src/docker/Dockerfile, activemq_dist an https URL) | 46154898219 | dd7498a (head 7d5b861) | the tool kept /usr/local/bin/entrypoint.sh as the program, the instance crashed in the kernel; docker run of the image printed "activemq: command not found", so the row did not measure the tool |
| openliberty-a, -b | 46155342940 (check/java-final) | a03b15b (head of check/java-final) | 200 |
| jenkins (jenkinsci/docker 155bf287, debian/Dockerfile, context repository root, JAVA_RELEASE=21 in a compose file) | 46155342940 | a03b15b (head of check/java-final) | started, GET / 403 in 60 of 60 (login page of a server that runs; not a green by the strict probe) |
| halo (halo-dev/halo d29609ae, after gradlew bootJar) | 46155342940 | a03b15b (head of check/java-final) | started, stopped with java.lang.UnsatisfiedLinkError: no extnet in system library path: /opt/java/openjdk/lib; libextnet.so is not in the package |
| tomee-a, -b | 46155589628 (check/java-ee) | bbedc5e (head of check/java-ee) | 200 (tomitribe/docker-tomee c24ab039, TomEE-11.0/jre21/Temurin/ubuntu/webprofile) |
| payara-a, -b (Dockerfile written for the row: FROM payara/server-full:7.2026.11, EXPOSE 8080, ci-rows/payara) | 46155589628 | bbedc5e (head of check/java-ee) | ip timeout; console ": error while loading shared libraries: libjli.so: cannot open shared object file" (package had /usr/lib/jvm/zulu21 as a real directory with only bin/java; the libraries are under zulu21-ca-amd64) |
| glassfish-a, -b (Dockerfile written for the row: eclipse-temurin:21-jre, glassfish-7.0.25.zip, CMD asadmin start-domain --verbose; ci-rows/glassfish) | 46155589628 | bbedc5e (head of check/java-ee) | ip timeout; console "JVM failed to start: java.io.IOException: Cannot run program ... posix_spawn failed, error: 38 (Function not implemented)" (asadmin starts a first JVM that starts the server as a second JVM) |
| glassfish-a, -b | 46158057808 (check/java-r3) | feat/java-fixes c2b34a8 (script-shell, jvm-launcher, dirlink-sysroot) | 200 |
| payara-a, -b | 46158057808 | c2b34a8 | 200; the program started was the shell script /opt/payara/scripts/entrypoint.sh, java taken instead |
| wildfly-a | 46158057808 | c2b34a8 | 200 |
| keycloak-a, -b (--seconds 90) | 46158057808 | c2b34a8 | 200 (the row that failed in run 46154898219 now answers; one run each, so this does not prove that the cause was the observation time) |
| activemq-a, -b (archive downloaded into the context before the build, activemq_dist the local file name) | 46158057808 | c2b34a8 | started, GET / 403 in 60 of 60; the program is java (replaced from entrypoint.sh) |
| halo-a (--seconds 90) | 46158057808 | c2b34a8 | started and stopped with the same UnsatisfiedLinkError (extnet) at 90 s of observation; libextnet.so is not in the trace of that observation nor in the package; the cause is read later in run 46173647170 (docs/limits.md, Native libraries of the JDK that the observation did not open): under docker Netty uses epoll, so the JVM never loads libextnet.so there |
| halo-b | 46158057808 | c2b34a8 | the gradle build before docker build failed; row not measured |
| glassfish-a, -b (the same Dockerfile written for the row, ci-rows/glassfish) | 46166550047 (check/java-r5) | feat/java-fixes 49a2ae4 (head 56014ba) | 200; the report has the note "jvm passed over" (a JVM of a known launcher) |
| payara-a, -b (the same Dockerfile written for the row, ci-rows/payara) | 46166550047 | 49a2ae4 (head 56014ba) | 200; the program started was the shell script /opt/payara/scripts/entrypoint.sh (interpreter /bin/bash), the process it ran, java, is taken instead |
| wildfly-a | 46166550047 | 49a2ae4 (head 56014ba) | 200; the program started was the shell script /opt/jboss/wildfly/bin/standalone.sh (interpreter /bin/sh), java taken instead |
| keycloak-a (--seconds 90, KEYCLOAK_VERSION=26.8.2, command start-dev) | 46166550047 | 49a2ae4 (head 56014ba) | 200 |
| activemq-a (archive apache-activemq-6.4.0-bin.tar.gz downloaded into the context before the build) | 46166550047 | 49a2ae4 (head 56014ba) | started, GET / 403 in 60 of 60; the program started was the shell script /usr/local/bin/entrypoint.sh (interpreter /bin/bash), java taken instead |
| halo-a (--seconds 90, after gradlew bootJar before the build) | 46166550047 | 49a2ae4 (head 56014ba) | started its machine, no answer (000 in 60 of 60) |
| sonarqube | 46166550047 | 49a2ae4 (head 56014ba) | ip timeout 3 of 3 tries; 0 crash lines counted by the workflow in each try; the console of each try has 94 lines (see below) |
| the same nine rows (glassfish-a, -b, payara-a, -b, wildfly-a, keycloak-a, activemq-a, halo-a, sonarqube) | 46168547965 (check/java-r6) | feat/java-fixes 0d10704 (head 0f0b5ff), the final commit of the review rounds | the same results: glassfish-a, -b, payara-a, -b, wildfly-a and keycloak-a 200; activemq-a 403 in 60 of 60; halo-a no answer, 000 in 60 of 60; sonarqube ip timeout 3 of 3 |

Runs 46166550047 and 46168547965 (rows above): both runs print the kvm wrapper rows as before. Each row was run once or twice (glassfish, payara: -a and -b; the others one row), so the results are not rates. The Dockerfiles of payara and glassfish are the two written for the rows (ci-rows/payara and ci-rows/glassfish on the check branches). In both runs the workflow as a whole ended in failure because the rows activemq-a (403, not a green by the strict probe), halo-a and sonarqube are red; the six other rows are green. The two runs differ in the note "launcher passed over" of wildfly-a: run 46166550047 lists standalone.sh only; run 46168547965 lists __cacert_entrypoint.sh, then sh (script file), then standalone.sh.

halo-a in run 46168547965 (artifact top30-halo-a): the console (1077 lines) ends with "Application run failed", "Failed to start bean 'webServerStartStop'" and "Caused by: java.lang.UnsatisfiedLinkError: no extnet in system library path: /opt/java/openjdk/lib" (the same error appears 6 times in the console); zcat package-files.txt.gz | grep extnet prints nothing (267 files in the list), so libextnet.so is not in the package. The cause is read later in run 46173647170: see docs/limits.md, "Native libraries of the JDK that the observation did not open"; why nanos uses NIO where docker uses epoll is not known.

sonarqube in run 46168547965 (artifact top30-sonarqube): the console is not empty (94 lines in each of the 3 tries); its first error line is "ERROR app[][o.s.a.p.ManagedProcessHandler] Failed to launch process [ElasticSearch]", and it has "Caused by: java.io.IOException: Cannot run program "/opt/java/openjdk/bin/java" (in directory "/opt/sonarqube/elasticsearch"): posix_spawn failed, error: 38 (Function not implemented)". It is still the posix_spawn failure, as in run 46166550047 (its console has the same line).

With kvm the helidon and petclinic-kt rows answered 200 in run 46154261699 (its log prints "-machine q35,accel=kvm" for helidon-a, -b, petclinic-kt-a, -b). An earlier run on emulation (commit 4aa086c) is in the docs of the repository, which say these rows sometimes crashed; that earlier run has no run id here, and it is quoted only as what those docs say.

Sonarqube cannot start (posix_spawn error 38: the application JVM starts Elasticsearch as a child process; observed in the console of run 46150843303). The runs that measured it (46150843303 on 76a543e, 46153712267 on dd7498a, head a8b2f38) were made on commits that do not have the JVM rule, and no run with the rule is available for sonarqube, so what the rule does to it is not measured. btcpay and aspnetapp .NET 11: signal 11 in the runs above, through the wrapper that adds accel=kvm (their logs print no qemu line).

Rules changed after the runs above, in the review of feat/java-fixes (unit tests only, no row measured): the JVM launcher table matches the operand of -jar (its file name) or the main class, not any argument; a script is not replaced by a command that only waits or copies, or by a shell (it is kept, with the note of the shebang); when a script is replaced the report says that what the script ran besides the program is not run, and lists the commands it ran that ended, once; env -S options with a value and "#!/bin/busybox sh" are read; a directory probe that failed for a reason other than a missing path is asked again only if a later call carries a path below it. The details are in docs/limits.md. None of these changes was run on the rows of this file.

### Not shown

- The cause of the signal 11 of the .NET rows (signal 11 with a page fault; fault addresses 0x101200020 to 0x12c6e0020 in run 46149673710 and 0x101040020 to 0x143ec0020 in run 46148940246, changing at each try; rip is printed as a number only, with no symbol, so libcoreclr is not read from a log).
- That the observation time is the cause of the keycloak failure (one run each).
- Why nanos uses the NIO transport of Netty where docker uses epoll (the cause of the missing libextnet.so in the observation of halo is read in run 46173647170: docs/limits.md, "Native libraries of the JDK that the observation did not open"); whether the new rule makes halo start from an image of the tool is read in run 46177990226 (check/java-r7, head ecf8b37): halo-a answers 404 in 60 of 60, with no UnsatisfiedLinkError in its job log (docs/usage.md, section 10).
- A 403 or a 404 as a green: tomcat, quarkus-gs, jenkins and activemq answer a status that the strict probe does not count.
- Runs 46155342940 (check/java-final) and 46155589628 (check/java-ee) are on the heads a03b15b and bbedc5e of those check branches (gh run view --json headSha); the feature commit they were made from is not read here.


## The 33 rows with kvm on the code of a437109

Run 46183985211 (workflow top30, branch check/top30-kvm, conclusion failure because rows are red; 33 jobs, one per row). The log of each job prints "ROW kvm requested=yes", /dev/kvm with mode crw-rw-rw- and "ROW kvm access for root: rw", "ROW ops commit" 2177c549 (the same ops as the first run) and "ROW dock2nano commit" 7d25a0b39b6d, the head of check/top30-kvm. The code under test is feat/final a437109: git diff a437109 7d25a0b shows only files of .github/workflows (nine files; top30.yml changed, eight workflows deleted), so no Go file differs. The diagnose rules of the commit b2c51c4 (gofork, configmissing, envinvalid and the mac lines of noboot) are not in a437109 and were never run on a CI row of this table, only by unit tests; the prebuild runs dfd3dcd, 4c5cb70, cde9eef, 5a6a3a2 and f224a37 differ from aa0ac68 in the Go files only in internal/diagnose (its code, tests and test data; checked with git diff --name-only COMMIT aa0ac68 -- . ':!docs'); README.md and nine files of .github/workflows differ too. The table is read from the lines "ROW result name=..." of the 33 job logs (gh run view 46183985211 --job ID --log), and the probe cell from "ROW address=... answer=", "ROW codes of the tries" and "ROW probe=" of the same logs. The last column is the row of the first run (45432518617, the table in section "Results" above): converted / started / probe. Dockerfiles are the same as in the first run (the commit printed in "ROW name=... sha=" of each of the 30 first-run rows equals the one in the table of section "The rows"); nothing is edited and no build argument is given. The three rows aspnetapp, btcpay and orchardcore are new in this run.

| row | docker build | converted | started | probe | first run |
| --- | --- | --- | --- | --- | --- |
| whoami | ok | yes | yes | 200 | converted yes, started yes, probe 200 on 80 |
| httpbin | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started yes, probe no answer (000 x24) |
| echo-server | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| datasette | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| kanboard | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started no, probe not run |
| ttyd | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| gitea | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started no, probe not run |
| gogs | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started no, probe not run |
| filebrowser | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| changedetection | ok | yes | yes | 200 | converted yes, started yes, probe 200 on 5000 |
| dashy | ok | yes | yes | 200 | converted yes, started yes, probe no answer (000 x24) |
| homepage | ok | yes | yes | no answer (000 x24) | converted yes, started yes, probe reached, 400 x24 |
| verdaccio | ok | yes | yes | 200 | converted yes, started yes, probe no answer (000 x24) |
| http-echo | ok | yes | yes | 200 | converted yes, started yes, probe 200 on 8080 |
| shlink | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted no, started no, probe not run |
| directus | ok | yes | yes | no answer (000 x24) | converted yes, started yes, probe no answer (000 x24) |
| ntfy | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| mailpit | ok | yes | yes | 200 | converted yes, started yes, probe 200 on 8025 |
| coredns | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| prometheus | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| etcd | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| syncthing | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started no, probe not run |
| wallos | ok | yes | yes | reached, 502 x24 | converted yes, started yes, probe no answer (000 x24) |
| excalidraw | ok | yes | yes | 200 | converted yes, started yes, probe 200 on 80 |
| tile38 | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| redlib | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| homarr | fail | no | no | not run (docker build failed) | converted no, started no, probe not run |
| glance | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started no, probe not run |
| linkwarden | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started no, probe not run |
| reactive-resume | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | converted yes, started no, probe not run |
| aspnetapp | ok | yes | yes | 200 (compose up failed at try 1, ok at try 2) | not in the first run |
| btcpay | ok | yes | no | not run (ops compose up: ip timeout, 3 of 3 tries) | not in the first run |
| orchardcore | fail | no | no | not run (docker build failed) | not in the first run |

Counts of 33 (from the table): docker build ok 21 and failed 12; converted 21 (a row is converted when its docker build is ok: convert_exit=0 in every one of the 21 jobs); started 11 (ops compose up ok, aspnetapp at the second try); answered 9 (8 with 200 on the probe, wallos with 502 x24); green 8 (the strict probe: 2xx, 3xx or an open port). For the 30 rows of the first run (without aspnetapp, btcpay, orchardcore): converted 19 (first run 18), started 10 (first run 11), answered 8 (first run 6), green 7 (first run 5).

What changed against the first run, row by row (both runs are one run per row):

- Answered in both runs with the same result: whoami, changedetection, mailpit, http-echo, excalidraw (200 in both).
- New answers: dashy, verdaccio (no answer, 000 x24, in the first run; 200 now), wallos (000 x24; now reached with 502 x24), and aspnetapp (a row not in the first run; 200, after one failed ops compose up try).
- Answered in the first run and not now: homepage (400 x24 in the first run, no answer 000 x24 now).
- Started in the first run and not now: httpbin (started, no answer in the first run; now ip timeout in 3 of 3 tries).
- Docker build failed in the first run and ok now: shlink (converted now; ip timeout in 3 of 3 tries).
- No change: directus (started, no answer in both); kanboard, gitea, gogs, syncthing, glance, linkwarden, reactive-resume (converted, ip timeout in both); the 11 rows whose docker build failed in both runs (echo-server, datasette, ttyd, filebrowser, ntfy, coredns, prometheus, etcd, tile38, redlib, homarr).
- New rows: btcpay (converted, ip timeout in 3 of 3 tries) and orchardcore (docker build failed, see the next section).

Not shown:

- One run per row in this run and one in the first: a change in the table is not shown to be more than a difference between two runs. The rows that answered in the first run and not now (homepage), and httpbin, are not a measure of how often they answer.
- The diagnose step of the workflow ran for one row only: in this run the job logs have the lines "ROW diagnose (without repair)" for wallos and for no other row (the step is set by the row; the other rows that did not answer have no such lines). For wallos both diagnose runs print "no known failure found in the console" and the probe after "ops compose up" again gave 502 x24 again. The rows with ip timeout were not given to diagnose here, so what diagnose says about their consoles or their ops output is not in this run.
- kvm against emulation is not the only thing that changed between the two runs. The code differs (first run dock2nano a3d780f, this run the code of feat/final a437109), and so does the workflow (top30.yml changed, with the extra steps of this run). The effect of kvm was not separated from the effect of the code: no run of the new code without kvm, and no run of the old code with kvm, was made for these rows. This page does not say that kvm caused any of the changes above. The first run is not read again here for its kvm state: the table of that run does not record it.
- The probe of the rows that answered is one HTTP status (the log prints the codes of the tries, 200 at the first try for the rows that answered 200).
- The reasons of the ip timeout of the 10 rows that had it, and of the signal 11 of btcpay, are not read here.

## The 12 rows that did not build, with a build before docker build

In run 46183985211 the 12 rows of the table above with docker build "fail" are echo-server, datasette, ttyd, filebrowser, ntfy, coredns, prometheus, etcd, tile38, redlib, homarr and orchardcore. The job log of each shows a hint of the tool below docker's error: the missing-source text in nine (echo-server, ntfy, coredns, prometheus, etcd, tile38, ttyd, filebrowser, homarr) and the RUN text in three (datasette, redlib, orchardcore). The index of these rows, what each Dockerfile expects and what the tool does about it is docs/prebuild/README.md; each row has its own file in docs/prebuild/.

The rows were then run with the step that the project's own files give before docker build (or with a build argument), in three groups of check branches of the fork. The result of each row is read from the lines "ROW result name=...", "ROW address=... answer=" and "ROW probe=" of the job logs of these runs (gh run view --job ID --log); the pre-build commands are in the files of docs/prebuild/.

| row | group, run id | docker build | converted | started | probe | file |
| --- | --- | --- | --- | --- | --- | --- |
| echo-server | A, 46190736178 | ok | yes | yes | 200 on 8080 | docs/prebuild/echo-server.md |
| filebrowser | A, 46190736178 | ok | yes | yes | 200 on 80 | docs/prebuild/filebrowser.md |
| ntfy | A, 46190736178 | ok | yes | yes | 200 on 80 (with --command ntfy=serve) | docs/prebuild/ntfy.md |
| ttyd | A, 46190736178 | ok | yes | yes | 200 on 7681 | docs/prebuild/ttyd.md |
| coredns | B, 46189360492 | ok | yes | yes | open port 53 (success) | docs/prebuild/coredns.md |
| prometheus | B, 46189360492 | ok | yes | yes | 302 on 9090 (success) | docs/prebuild/prometheus.md |
| tile38 | B, 46189360492 | ok | yes | yes | open port 9851 (success) | docs/prebuild/tile38.md |
| etcd | B, 46189360492 and 46190885385 | ok | yes | yes | first run: port 2379 closed, no answer; second run: open port 2379 (success), after the workflow put ETCD_LISTEN_CLIENT_URLS and ETCD_ADVERTISE_CLIENT_URLS into the manifest (a measurement, not done by the tool) | docs/prebuild/etcd.md |
| datasette | C, 46189234803 and 46190709706 | ok | yes | yes | first run: no answer (000 in all tries; the server listened on 127.0.0.1); second run, with a compose file with build.args VERSION and a command with -h 0.0.0.0: 200 on 8001 | docs/prebuild/datasette.md |
| redlib | C, 46189234803 | ok | yes | yes | no answer (000 in all tries); the console shows OAuth errors, one every 5 s, with "error sending request for uri (https://www.reddit.com/auth/v2/oauth/access-token/loid): client error (Connect)" | docs/prebuild/redlib.md |
| homarr | C, 46189234803 | not run | no | no | not run: the pre-build step failed (the yarn error is in the artifact prebuild.log, which was not read again; the result line of the job log is docker_build=not-run converted=no started=no probe=not-run); the file says that a package of the npm registry is gone | docs/prebuild/homarr.md |
| orchardcore | C, 46189234803 and 46190709706 | ok | yes | no | not run in both runs: ops compose up failed in 3 of 3 tries with ip timeout; the console of every try has "*** signal 11 received by tid 2" | docs/prebuild/orchardcore.md |

Group A is the run 46190736178 (branch check/pb-a, head dfd3dcd, conclusion success); group B the runs 46189360492 (branch check/pb-b, head 4c5cb70, conclusion failure because of etcd) and 46190885385 (check/pb-b, head cde9eef, matrix limited to etcd, conclusion success); group C the runs 46189234803 (check/pb-c, head 5a6a3a2) and 46190709706 (check/pb-c, head f224a37), both with conclusion failure. For ntfy, ttyd, echo-server and filebrowser, runs of group A are the third try (earlier runs 46189259615 and 46189943690 are described in their files; they were not read again here). A start and an open port, or a 200 on /, do not show that the program works: coredns was not asked a DNS query, etcd was not asked for a key, and the 200 of datasette is the page of an in-memory database.
