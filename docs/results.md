# Measured results

Only what was measured is listed. Anything not measured is "not run". Run ids are GitHub Actions runs on the fork of the project. "id not recorded" means the project notes states the result but not the run id. Dates are those of the project notes entry that reports the result.

| Case | Outcome | Run id | Date | Remark |
| --- | --- | --- | --- | --- |
| compose parser, awesome-compose files | 39 of 39 parse | id not recorded | 2026-11-07 | parser only, no conversion |
| petclinic (GlassFish, MySQL) with three hand changes | answers 200 (home, owner, petType, veterinarian) | id not recorded | 2026-11-08 | workflow petclinic-up, about 7 minutes startup; ran ops release 0.1.47 (below) |
| petclinic without -Xint | red (crashes or fails to deploy the application) | id not recorded | 2026-11-08 | 5 of 5 runs failed; petclinic-up, ops release 0.1.47 (below) |
| petclinic with --skip-name-resolve, db.service and -Xint | answers 200 (home, owner, petType, veterinarian) | 53120401793 (5 of 5), 53182669005, 53188610505 (second attempt) | 2027-01-01 | petclinic-up, ops 2177c549, nanos nightly, no --user=root; 7 of 8 trials; all 7 packages made from the restarted server answered 200. The other (first attempt of 53188610505, 404) is a conversion failure, not -Xint: the package was made from the first GlassFish start of start.sh, before deploy and restart. Why the first start was chosen is not established (probably the restart did not happen within --seconds 120) |
| petclinic without -Xint | red (crashes or fails to deploy the application) | 53120401793 (0 of 4 valid trials), 53182669373 | 2027-01-01 | petclinic-up, ops 2177c549, nanos nightly; in 53120401793 three trials crashed, one failed to deploy and a fifth stopped in docker build; 53182669373 failed to deploy |
| flask-redis | answers 200 | id not recorded | 2026-11-10 | needs dev/shm, debug=False, redis.service |
| nginx-flask-mongo | backend and mongo work, nginx red | id not recorded | 2026-11-10 | nginx fails to resolve backend.service |
| npm start images | red | id not recorded | 2026-11-10 | npm forks, lazy modules not carried |
| sparkjava backend | resolved db, then failed | id not recorded | 2026-11-10 | missing tzdb.dat |
| compose-up on ops master 1183538 | 7 jobs green | id not recorded | 2026-11-13 | red: sparkjava-mysql without flags, react-express-mongodb (nodemon), nginx jobs |
| compose-up, PR text | 3 of 10 green | id not recorded | 2026-11-13 | nginx jobs red by nanovms/ops#1813 |
| nginx-golang, local run with KVM forced | red, 3 of 3 | 43510838986 | 2026-11-14 | "host not found in upstream backend.service"; artifact of this run used; KVM does not fix it |
| nginx-golang with exec_wait_for_ip4_secs 30 | compose up ok at attempt 1, proxy and backend answer 200 | 44583469624 | 2026-11-19 | one run |
| nginx-golang without the option | compose up failed, 3 of 3 | 44583469624 | 2026-11-19 | same job without the option |
| nginx-golang with and without exec_wait_for_ip4_secs | 3 of 3 with, 3 of 3 without (outcomes as stated in the project notes) | 44583469624, 44612626939, 44612633466 | 2026-11-19 | the project notes gives the counts for the three runs together; the first run is described in the two rows above |
| compose-up matrix, ops master 2177c54, address wait | 8 of 10 green | id not recorded | 2026-11-20 | red: nginx-nodejs-redis, react-express-mongodb |
| ops#1816 cwd leak | old ops fails with "unable to change cwd", master 2177c54 starts | id not recorded | 2026-11-20 | |
| nginx-nodejs-redis web1 with FUTEX_REQUEUE kernel | 4 of 4 start | id not recorded | 2026-11-20 | on the fork branch of nanos |
| nginx-nodejs-redis web1 with nightly kernel | 0 of 4 start | id not recorded | 2026-11-20 | earlier revision |
| nanos mmap test, origin/master | hangs: 0 of 30 (1 vcpu), 7 of 30 (2), 6 of 30 (4) | id not recorded | 2026-11-20 | hang counts as stated in the project notes; 18 of 60 on master against 16 of 60 on the branch with 2 vcpus |
| spring-postgres with hub postgres | 200 after CREATE DATABASE | id not recorded | 2026-11-21 | second boot after kill fails on stale postmaster.pid |
| feat/modules at 542bb5d, ci | green | 44920078254 | 2026-11-21 | |
| feat/modules at 542bb5d, integration | green | 44920078564 | 2026-11-21 | |
| fastapi, original command (3 identical jobs) | red, answers 000 | 44808943029 | 2026-11-22 | shebang fix works; gunicorn then dies with os.fork() OSError 38 |
| fastapi, Args changed after conversion | red | 45003079974 | 2026-11-22 | "No module named runpy" |
| fastapi, uvicorn command added before conversion | answers 200, 3 of 3 | 45003684361 | 2026-11-22 | ci/patches/fastapi.pre.sh |
| fastapi, convert --command (3 identical jobs) | answers 200, 3 of 3 | 45066198780 | 2026-11-22 | code before the review fixes |
| fastapi, convert --command, after the review fixes | answers 200, 3 of 3 | 45067756031 | 2026-11-22 | ci 45067574940 and integration 45067668399 green on the same code |
| 12 Java servers on the fork CI | started, not stable | id not recorded | not recorded | ActiveMQ, Helidon, WildFly sometimes crash under emulation |
| petclinic after the ops dns fix 1803 | not shown | not run | not recorded | do not claim it |
| data retention of postgres | not run | not run | not recorded | |
| django (awesome-compose), original command | red | 45071130523 | 2026-11-22 | the autoreloader of runserver starts another process and fails on nanos |
| django, convert --command 'web=manage.py runserver 0.0.0.0:8000 --noreload' | server runs, answers 400 | 45071130523 | 2026-11-22 | DisallowedHost: the probe sends the address of the guest as Host, which the example does not allow. The probe counts any 2xx, 3xx or 4xx as an answer, so the job is green. A 200 with an allowed Host was not run |
| django, --command plus --exercise web=/ and --exercise web=/admin/login/ | red: 500 ModuleNotFoundError django.contrib.messages.storage.fallback, 2 of 2 | 45075783189 | 2026-11-22 | the module is imported at the first valid request and was not carried |
| django, --command plus --exercise-cmd with curl and a Host header localhost | answers 200 (the Django welcome page) | 45076955146 | 2026-11-22 | one run. The warning "port 46359 could not be asked" and the creation of /app/db.sqlite3 during the observation are in the log |
| django, --command plus --exercise web=/ and --exercise web=/admin/login/ plus --exercise-host web=localhost:8000 | answers 200, 3 of 3 jobs; again 3 of 3 after the review fixes | 45078461680, 45079420874 | 2026-11-22 | the unit tests of the option are green in run 45078373869 |
| fastapi, the command exactly as the report prints it (uvicorn ... --workers 1) | answers 200 | 45234242043 | 2026-11-23 | green again with a probe that sends Host localhost, run 45363945649 |
| django, the printed command (--noreload) plus --exercise-cmd curl on /admin/login/, probe on / | answers 400 (probe Host is the guest address); with Host localhost on / the answer is 500 | 45234242043, 45363945649 | 2026-11-23 | FileNotFoundError django/views/templates/default_urlconf.html: the page of / was not observed, because the exercise requested /admin/login/. The observation must request the path that is later asked. With --exercise-host and the default request on / the answer is 200 (see above) |
| flask (awesome-compose), original command | answers 200 | 45071130523 | 2026-11-22 | one run, no changes |
| hub apache and php rows | not run | not run | not recorded | not in the table yet |

## Runs that used ops release 0.1.47

Seven files on feat/modules built ops from a pinned commit and then ran "ops update" without installing the build again: the workflows corpus.yml, corpus-compose.yml, survey-run.yml, e2e.yml, petclinic-up.yml and verify-example.yml, and the template examples/ci/github-actions.yml. "ops update" replaces the build with the latest release, 0.1.47 at the time of all these runs. So where these files say or said that ops was 2177c549 or a52795e, the release ran "ops compose". Neither 0.1.47 nor a52795e has the arp fix (docs/limits.md, "ip timeout from ops"). The files now install the build again. On feat/modules, compose-up.yml (since 2026-11-09), top30.yml and acceptance.yml already kept their build.

That "ops update" replaces the build is printed by run 43440436471 (a variant of survey-run that installs it again): built sha256 8fd1e87d64dd318e, after "ops update" c17196d9656b72b8, which is the sha256 of release 0.1.47 printed by runs 53009045332 and 53026176490.

A "no address" or "up failed" result of the runs below can come from the bug of the release. Most of their rows were not run again with a fixed build. These were (with ops 2177c549 unless the row says otherwise), one try each where no number is given. The tool code and the images also changed between the old runs and these, so a difference is not put down to ops.

| Run again | Row | Outcome |
| --- | --- | --- |
| 53022007307 (corpus-compose) | tomee-compose | up failed, still "ip timeout" |
| 53022004049 (corpus) | redis-74-debian | ok, TCP port open |
| 53021943525 (survey-run, the 20 images of 43418241488) | httpd -DONE_PROCESS, the row of 43418241488 that the documents cite | HTTP 200 |
| 53021943476 (petclinic-up, two attempts) | petclinic | compose up ok, red at the probe: no answer on 8080; run without -Xint (a push gave the workflow no JVM option). With -Xint the pages answer 200: 53120401793, 53182669005. The package of the second attempt was made from the first GlassFish start, before deploy (same signature as the first attempt of 53188610505) |
| 43440436471 (survey-run of 2026-11-13, ops 1183538) | httpd -DONE_PROCESS | no answer after 15 minutes |
| 53009045332 (ipwait, 8 trials per project) | spring-brewery-compose, glassfish-petclinic-compose, c-spring-petclinic-micro-config, wildfly-quickstart-micrometer, rows of 52573635333 | 30 of 32 trials ok |

Shown by the logs:

- A Go panic of ops with the source path /home/eyberg/go/src/github.com/nanovms/ops (a build of the workflow has /tmp/ops-src): 52573635333 (corpus, Java rows), 52614574427 (rerun of rows of it, in the row artifacts), 48882876131 and 48888077654 (corpus-compose of v4, harness history), 50255296561 (corpus-compose, camelbee). The same panic in "ops compose down" is in 46324979715, 46324981847, 48954394367 and 48957600683 (docker build and convert only, no guest started: their results do not depend on ops).
- A panic at compose.go:197 in addDNS, recorded in the corpus documents. In 0.1.47 that line reads the answer of a request that failed; in 2177c549 waitForIP and addDNS return the error, and that panic cannot happen. Corpus v1: couchdb-335, flink-java17, nginx-unprivileged-alpine (run 46303123092) and redis-noble (46303143935). Corpus v3: sclorg-nginx-c9s (48811542412). Corpus v4: nginx-unprivileged-alpine (48882794119), quay-web (48882784184), influxdb3-core (48882818067) and flink-java17 (rerun 48895614237).

Every job of a run takes the same steps, so this holds for all rows of these runs: corpus v1 (46303111647, 46303123092, 46303133470, 46303143935), corpus v3 (48811542412, 48811556533, 48811572399, 48811587334, reruns 48825043234 and 48830999200) and the Dockerfile rows of corpus v4 (48882784184, 48882794119, 48882804732, 48882818067, rerun 48895614237).

By the steps of the workflow file at the head of the run (the logs print no line that names the binary):

- corpus-compose: 48895760806 (the compose rows of v4).
- survey-run: 43418241488, 50152145240, 50189101889, 50247873221, 50251194739, 50262599369, 50267086856, 50276257452, 50296365761 (camelbee runs of docs/jvm-glibc.md and docs/coverage.md, and the httpd run of docs/manual-changes.md). Run 43440436471, named beside 43418241488, installed its build again (ops 1183538, which has the fix).
- petclinic-up: the rows of 2026-11-08 about petclinic in the table above (run id not recorded).
- corpus, check/corpus5-1: at head 9c7d6f1 the four slices 50371195259, 50371200962, 50371205637, 50371210195 and the run of 21 rows 50465316347, and with the compose rows (corpus-compose 50371264115, branch check/corpus4-compose-6) they are behind the numbers of "Measured results" in README.md; at head 993dbc7, 48954394367 and 48957600683 (docker build and convert only, listed above).
- corpus, others: 48852855190 (grafana alone, branch feat/corpus-fixes, a guest started), 46324967785 (nginx-stable-alpine, push run of corpus v2, a guest started) and 46324985049 (third slice of corpus v2, docker build and convert only).
