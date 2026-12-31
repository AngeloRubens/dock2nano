# Measured results

Only what was measured is listed. Anything not measured is "not run". Run ids are GitHub Actions runs on the fork of the project. "id not recorded" means the project notes states the result but not the run id. Dates are those of the project notes entry that reports the result.

| Case | Outcome | Run id | Date | Remark |
| --- | --- | --- | --- | --- |
| compose parser, awesome-compose files | 39 of 39 parse | id not recorded | 2026-11-07 | parser only, no conversion |
| petclinic (GlassFish, MySQL) with three hand changes | answers 200 (home, owner, petType, veterinarian) | id not recorded | 2026-11-08 | workflow petclinic-up, about 7 minutes startup |
| petclinic without -Xint | red (JVM crash) | id not recorded | 2026-11-08 | 5 of 5 runs failed |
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

The workflows corpus.yml and corpus-compose.yml installed an ops built from 2177c549 and then ran "ops update", which replaced it with the latest release (docs/limits.md, "ip timeout from ops", bug of release 0.1.47 and earlier). So a run of those files does not by itself say that the pinned commit ran. The runs below show the release in their logs: a Go panic of ops with the source path /home/eyberg/go/src/github.com/nanovms/ops, where a build of the workflow has /tmp/ops-src, at a time when the latest release was 0.1.47. In them a "no address" or "up failed" result can come from the bug of the release, and was not run again here with the pinned build.

| Run id | What the run is | Where the panic is |
| --- | --- | --- |
| 52573635333 | corpus, Java rows, Dockerfile and compose | job logs and row artifacts |
| 52614574427 | corpus, rerun of rows of 52573635333 | row artifacts (up-attempt-1.log) |
| 48882876131, 48888077654 | corpus-compose of corpus v4, harness history, not used as results | job logs |
| 50255296561 | corpus-compose, camelbee (docs/jvm-glibc.md) | job log |
| 46324979715, 46324981847, 48954394367, 48957600683 | corpus, docker build and convert only, no guest started | job logs ("ops compose down"); their results do not depend on which ops ran |

For the other runs of these two workflows, among them those of corpus v1 and v3, the Dockerfile rows of v4 (48882784184, 48882794119, 48882804732, 48882818067) and the compose run of v4 (48895760806), the job logs have no line that says which binary ran and the row artifacts are no longer there. They are not marked either way: do not read them as measured with 2177c549.
