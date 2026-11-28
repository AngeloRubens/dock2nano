# Limits

The goal of dock2nano is to reuse every existing Dockerfile and docker-compose.yml unchanged, for all scenarios. It aims at that and does not guarantee it. What the tool cannot convert is printed in its report, never dropped silently. This file lists what does not convert or does not run on nanos, why, and the evidence.

Each entry says whether it is a hard limit (it comes from nanos, ops or the nature of a unikernel and the tool cannot remove it) or a gap (the tool could close it, or it is open work). Run ids are GitHub Actions runs on the fork of the project, unless another repository is named. A result is stated only if it was run.

## Summary

| Entry | Kind | Evidence |
| --- | --- | --- |
| No fork in nanos | hard limit | run 44808943029 |
| Programs run as root | hard limit | observed, no run id recorded |
| FUTEX_REQUEUE missing in nanos | open nanos work | nanovms/nanos work on a fork, no run id recorded |
| nginx resolves its upstream at start | gap, worked around | nanovms/ops#1813, runs 44583469624, 44612626939, 44612633466 |
| ops-dns answers only .service names | hard limit of ops-dns, worked around | nanovms/ops#1812, nanovms/ops#1815 |
| Volumes | hard limit | printed by the tool |
| Networks and network_mode | hard limit | printed by the tool |
| Replicas | gap | printed by the tool |
| Healthcheck | hard limit of ops compose | printed by the tool |
| gunicorn, npm, nodemon fork or spawn processes | hard limit, partly a gap | run 44808943029, no run id recorded for npm and nodemon |
| Code paths never run during the observation | hard limit of the method | tzdb.dat case |
| JVM crashes with compiled code | open | petclinic, no run id recorded |
| ops compose reports ip timeout although the guest has an address | gap in ops | runs recorded in the project notes only as a matrix |
| Hub postgres package has no entrypoint | gap | see manual-changes.md |
| Init wrappers (tini, dumb-init) chosen as the program | gap, fixed | before: dashy run 45467614282 and verdaccio run 45462110286 (000 x24); after: run 45489113069 (200 on both) |
| Process supervisors (s6-svscan, runsvdir, supervisord) | hard limit, one recipe measured | run 45489113069: gitea answers 200 with command gitea web; kanboard and wallos with php -S did not answer |
| Programs that need a config file, variables or another service | not a limit of nanos, printed by the tool | run 45485671510 (docker run of the image alone fails the same way), run 45489113069 (glance 200 with its config) |
| Files opened through a linked directory (pnpm node_modules) | gap, fixed | reactive-resume, console of run 45467614282 before, run 45489113069 after |
| The home of the user of the image in the observation | gap, fixed | directus, run 45485671510 (EACCES under /root/.pm2) |
| The version of the build comes from git tags | workflow only | syncthing, run 45485671510 (200 with a full clone) |
| A program started by the process of the image through a thread | gap, fixed | shlink: the php worker taken as the program is in the reports of runs 45462110286 and 45489113069; after the fix, run 45492200295 |

## No fork

Cause: nanos is a unikernel with one process and no fork. A program that calls fork fails.

Kind: hard limit.

Evidence: run 44808943029 (2026-11-22), jobs fastapi, fastapi2, fastapi3. The shebang fix worked and the guest started the right program (gunicorn 23.0.0 under uvicorn workers, "Listening at 0.0.0.0:8000"), then died with os.fork() OSError 38. The api answered 000 (no answer).

What the tool does: nothing yet. A way to override the service command so that a single-process variant is used is the next feature (see manual-changes.md).

## Programs run as root

Cause: nanos runs the program as root. A program that refuses root does not start. mysqld is the case seen.

Kind: hard limit of nanos. The program can be told to accept root with its own option (mysqld --user=root).

Evidence: found while converting petclinic (project notes, 2026-11-08). No run id recorded.

What the tool does: nothing automatic. The option is a manual change (see manual-changes.md).

## FUTEX_REQUEUE missing in nanos

Cause: nanos does not implement FUTEX_REQUEUE (op 3). musl pthread_cond_broadcast uses it (the Alpine node:14 image), so the node web1 service of nginx-nodejs-redis does not start.

Kind: gap in nanos, not in the tool. Work is on a fork of nanos (branch futex-requeue-final, four commits on top of master e4b9c9e6). It is not opened on nanovms/nanos.

Evidence (2026-11-20): with a kernel that implements it, 4 of 4 jobs start; with the nightly kernel, 0 of 4 web1 start (earlier revision, kernel built from master of 2026-11-08). In the full compose-up matrix on ops master 2177c54 nginx-nodejs-redis is red (8 of 10 green). No run id recorded.

Side finding: the mmap runtime test of nanos hangs after "thp test: OK" on plain origin/master too (0 of 30 with 1 vcpu, 7 of 30 with 2, 6 of 30 with 4). It is not caused by the futex work.

## nginx resolves its upstream at start

Cause: nginx resolves the upstream name at start, before the guest has an address. It exits with "host not found in upstream backend.service". The hub nginx dies too; a literal IP works.

Kind: gap of ops compose, reported as nanovms/ops#1813. KVM does not fix it: local run of nginx-golang with KVM forced, check/nginx-pack run 43510838986 (2026-11-14), 3 of 3 runs failed with the same message, with dns and backend addressed at about 3.2 s.

Workaround: the ops maintainer suggested the manifest option exec_wait_for_ip4_secs (nanos waits for an ipv4 address via DHCP; the key has ip4 in it). Measured on nginx-golang: with the option "30" compose up was ok at attempt 1 and proxy and backend both answered 200; without it compose up failed 3 of 3 (run 44583469624). Runs 44612626939 and 44612633466 repeat it: 3 of 3 with and 3 of 3 without. The tool writes the option ("30") for every service with depends_on on a converted service, with a note "address wait". It was measured on nginx only.

Matrix of 2026-11-20 (ops master 2177c54, with the address wait): 8 of 10 green, red were nginx-nodejs-redis (FUTEX_REQUEUE, see above) and react-express-mongodb. Before the address wait, nginx jobs that were green had passed only without a real front end.

## ops-dns answers only .service names

Cause: ops-dns (version 0.0.1, source not public) answers only names under .service. A bare record is accepted by /add (200) but queried with SERVFAIL. A service named db is db.service on ops. So dns_names plain or both cannot work.

Kind: hard limit of ops-dns, worked around. Reported as nanovms/ops#1812 (short names, dns_search). The fix is nanovms/ops#1815 (dns_search, merged 2026-11-18; ops master since 2177c54, not in any release up to 0.1.47), which writes "search service" in the resolv.conf of each guest.

Bare package names (db, backend) resolve inside the guests without any flag with an ops that includes nanovms/ops#1815 (ops master since 2177c54; not in any release up to 0.1.47). Measured: sparkjava-mysql and nginx-golang-mysql were green with no flags, run 45393646760. With a released ops (every release up to 0.1.47) a bare name does not resolve, with or without --short-names: that ops reads compose.yaml with a plain yaml.Unmarshal and ignores dns_search, so write it as <pkg>.service. Both statements about a released ops are read from the source of 0.1.47, not run; the <pkg>.service form was measured only on ops master and fork builds. --short-names writes dns_search: [service] in compose.yaml; only an ops that includes nanovms/ops#1815 reads it, and that ops already uses the search line by default, so the flag is redundant there. The line did work with an ops built from the #1815 branch (the earlier implementation), run 43266079611: the sparkjava backend resolved db, the mariadb log shows its connection. The compose service name resolves only when it equals the package name; this follows from the search domain and was not measured with a differing name.

## Volumes

Cause: nanos has no volumes in the Docker sense. The tool prints, per volume, one of: named volume (data not shared or kept), anonymous volume (data not kept), a source with a variable (not known whether bind or named, not converted), an unsupported volume type. The VOLUME paths of an image are noted as not kept.

Kind: hard limit for named volumes and sharing. Bind mounts are converted by copying files (see the bind code in cmd). File secrets are placed at /run/secrets.

Evidence: printed by the tool (internal/gen/gen.go). Data retention of postgres across boots is not measured.

Also: each package gets a base_volume_sz of the files plus 25 percent plus 256 MB (mysqld ran out of space before this). What dependents write into a dependency is not in the package of the dependency; the report warns about it.

## Networks and network_mode

Cause: every package is on the bridge ops0. Extra networks and network_mode are printed as not converted. Docker FORWARD DROP also blocks guest-to-guest traffic on ops0 on a machine with Docker (seen on a local run).

Kind: hard limit of ops compose.

## Replicas

Cause: one instance is generated. replicas above 1 is printed ("one instance is generated"); replicas 0 means the service is not converted.

Kind: gap. The tool could emit several packages, it does not.

## Healthcheck

Cause: ops compose runs no healthchecks. A healthcheck in the compose file or a HEALTHCHECK in the Dockerfile is printed with its first word and the number of words (the rest may hold a password). The options interval, timeout, retries, start_period and start_interval are named as not converted. The tool itself waits for every exposed port with a 10 s grace in its own checks.

Kind: hard limit of ops compose.

## gunicorn, npm, nodemon

Cause: these start child processes. gunicorn forks workers (no fork, see above). npm start forks, and lazily loaded modules are not carried because the observation did not reach them. nodemon (react-express-mongodb) is red in the compose-up matrix.

Kind: hard limit for the fork itself; a gap for the tool, which could run the real program directly instead of the wrapper.

Evidence: gunicorn run 44808943029. npm: project notes 2026-11-10 (npm start images break). nodemon: react-express-mongodb red in the matrix of 2026-11-20. No run ids recorded for the last two. Single-process variants are needed for fastapi (uvicorn) and django (runserver --noreload); the option --command gives them. The report now suggests the --command for three cases, from the observed command line: django runserver without --noreload, uvicorn with --workers above 1 or --reload, gunicorn with the worker class of uvicorn (a command for uvicorn; for any other worker class of gunicorn only a note that a single-process server has to be chosen). The suggestion is a guess to review; it is not applied. It repeats only the options of an allowlist (an option outside it, which may hold a secret, gives no command), writes --workers 1 for uvicorn (the last --workers given counts; the numeric options --timeout-keep-alive, --limit-concurrency, --backlog, --limit-max-requests, --timeout-graceful-shutdown and --h11-max-incomplete-event-size are carried), and says when the service starts the program through another one (a console script started through its shebang line is read as the command of the service). The note says that UVICORN_RELOAD is not covered by --workers 1, and for every gunicorn suggestion that the settings of the configuration file, gunicorn.conf.py and GUNICORN_CMD_ARGS are not carried, and that --chdir became --app-dir, which does not change the working directory. Measured in the fork run 45223574856: the fastapi suggestion (gunicorn to uvicorn, with host and port said to be assumed), the django suggestion (--noreload), and django with --command alone, which printed the warning that the Host was rejected and names --exercise-host; the ci run 45223366657 and the integration run 45223366390 were green. Not measured: uvicorn with --workers or --reload, the body of a 400 of Django with DEBUG off, webpack, Rails, Vite, and WEB_CONCURRENCY in the environment. A request of --exercise that the program answers with a status of 400 or more is a warning; when the status is 400 or 403 and the start of the body is a Host rejection of Django, webpack or Vite, or Rails, the warning names --exercise-host SVC=localhost. With --exercise-host given and a bare Bad Request (400) the warning says that the Host given may have been rejected.

## apache (apache2, httpd)

Cause: apache starts several processes (fork, prefork), and nanos has no fork. The option -DONE_PROCESS keeps one process.

Kind: hard limit for the fork itself; the report suggests a command for one image family, as a guess to review.

Evidence: apache-php (php:7.2-apache, ENTRYPOINT docker-php-entrypoint, CMD apache2-foreground) answers 200 on nanos with --command 'web=env APACHE_RUN_USER=www-data APACHE_RUN_GROUP=www-data APACHE_PID_FILE=/var/run/apache2/apache2.pid APACHE_RUN_DIR=/var/run/apache2 APACHE_LOCK_DIR=/var/lock/apache2 APACHE_LOG_DIR=/var/log/apache2 apache2 -DONE_PROCESS -DFOREGROUND' (run 45405287188). The same command without the env words fails with AH00111 (APACHE_RUN_DIR not defined), because apache2-foreground sources /etc/apache2/envvars (run 45402837918). apache2ctl instead of apache2 fails: it is a shell script (run 45407623718). nextcloud (the same apache family, with its own /entrypoint.sh that checks that the first word starts with apache) with the env form: apache starts and exits again and again, the cause was not found (run 45405287188). httpd -DONE_PROCESS on httpd:2.4-alpine got no answer on port 80 after 15 minutes (survey-run, runs 43418241488 and 43440436471), and the log of the guest ends with AH00557 (apr_sockaddr_info_get failed for 10-0-2-15) and AH00014 (Configuration check failed), probably the host name. That run is therefore not evidence against -DONE_PROCESS itself; it measured nothing about it.

What the tool does: when the observed program is apache2 with the single argument -DFOREGROUND (what apache2-foreground runs), the service starts it through apache2-foreground and the entrypoint is none or docker-php-entrypoint, the item "processes" prints the --command above, says that the user, group and directories are assumed, that it was measured on php:7.2-apache only and that nextcloud failed once for an unknown cause. The environment is a fixed list; the arguments of the user are never repeated (only their number is told, and with any other argument no command is given). The program must be apache2 or httpd itself (busybox httpd, started as an applet, is not read as apache). The script apache2-foreground must be a word of the command of the service on its own, not a piece of a shell script. After docker-php-entrypoint the item names apache2-foreground as the program started before apache2. For httpd no command is suggested, only because nothing was measured: the item says the one run made ended with AH00014. The unit tests of the report are in the ci run 45414476357 (the branch feat/apache-suggest at 1b6cf49); the earlier head was green in run 45412489832. Hypothesis, not run: the /entrypoint.sh of nextcloud installs and copies the files of the application only when "$1" starts with "apache"; with the env form $1 is "env", so that step is skipped and the package may lack the files of /var/www/html, which could be why apache exits again and again. It is not known to be the cause. Not measured: other Debian images that use apache2-foreground, other entrypoints, the httpd image with -DFOREGROUND added.

## Code never run during the observation

Cause: the observation (internal/observe; it does the work of from-docker --observe of nanovms/ops#1802 but is code of this tool, which runs docker and does not run ops) runs the image under strace and carries the files it saw. What does not run during the observation is not seen. Known limits of the observation: it needs Docker, it takes strace from an Alpine image with the musl loader, and the choice of the program is an estimate.

Kind: hard limit of the method.

Evidence: sparkjava backend failed on a missing tzdb.dat after db was resolved (the JVM file was not carried because the observation never reached it); fastapi after a changed Args failed with "No module named runpy" (run 45003079974, see manual-changes.md); the mongo and node lazy modules. The output is what was observed and has to be reviewed; the tool says so.

## JVM crashes with compiled code

Cause: on nanos, JIT-compiled code crashed the JVM at random places in the petclinic (GlassFish) case: 5 of 5 runs without -Xint failed. Java servers under emulation were also not stable: 12 Java servers started on CI but not stably (ActiveMQ, Helidon, WildFly sometimes crash).

Kind: open, cause not isolated. Workaround is -Xint, manual.

Evidence: petclinic-up workflow (2026-11-08); no run id recorded.

## ip timeout from ops

Cause: ops often reports "ip timeout" although the guest has an address. Two causes were seen. The arp lookup missed a guest that had already printed its address (suspected cause stated in nanovms/ops#1803, not verified; the arp fix is nanovms/ops#1805, merged). On an Italian locale the ops regex needs the English "at" in the output of arp -a; with LC_ALL=C it works. The second one is not isolated from a temporary iptables accept on ops0 and is not reported to ops.

Kind: gap in ops.

Also: ops compose up panics inside ops when the dns instance is late. The tool does not retry: it prints one ops compose up command (see the next steps it prints), so run it again if it fails. The CI workflows of the project run it up to three tries (docs/top30.md on the branch check/top30 records the tries per row that reached ops compose up).

## Hub packages

The hub package for postgres has no entrypoint: POSTGRES_DB, POSTGRES_USER, POSTGRES_PASSWORD and initdb.d are ignored, and ops compose up does not create the database. The tool writes post-up-<package>.sh next to compose.yaml, which creates the database and the user with psql, and prints the command to run it by hand once the instance is up (ops compose does not run it). Not measured: the script is covered by unit tests only, no CI run of it is recorded in this document. A second boot after a kill fails on a stale postmaster.pid. Data retention is not measured. The branch for POSTGRES_USER different from the superuser is unit-tested only.

## Init wrappers (tini, dumb-init)

Cause: many images start the program through a tiny init (ENTRYPOINT ["/sbin/tini", "--"], ["dumb-init", "--"]). The init starts the program as its child and waits for it. The observation took the init for the program (it is the only process that nobody started), the package ran tini, and tini cannot fork on nanos: the guest got an address, the console stayed empty and no port was open.

Kind: gap of the tool, fixed. The observation now passes over an init that has exactly one running child, as it does for a shell or a package manager launcher, and names it in the report ("init passed over").

Evidence: before, dashy (tini, program node server.js) and verdaccio (dumb-init) answered 000 x24 (dashy in run 45467614282, verdaccio in run 45462110286); the console had only the address line, and run 45485671510 measured every port from 1 to 10000 closed with nmap and package.manifest with Program /sbin/tini (dashy). After, run 45489113069 (tool commit 7a77d52): dashy 200 and verdaccio 200 on the first try. wallos also starts through dumb-init, but its command is startup.sh, which starts nginx, php-fpm and crond: see Process supervisors.

## Process supervisors (s6-svscan, runsvdir, supervisord)

Cause: some images start every service as a child of a supervisor. s6-svscan (gitea, gogs, kanboard) starts one process per service (web server, sshd, cron); nanos has no fork, so the supervisor cannot run. The consoles of gitea, gogs and kanboard were empty and ops reported ip timeout (runs 45462110286 and 45485671510).

Kind: hard limit for the supervisor. The tool prints "supervisor: <name> is a process supervisor ..." with the way out.

Way out, measured only where stated. Run the one server as the only process, with command: (and entrypoint: when the entrypoint of the image does not run its arguments) in a docker-compose.yml, or with --command SERVICE=CMD:
- gitea: command ["/usr/local/bin/gitea", "web"] with GITEA_I_AM_BEING_UNSAFE_RUNNING_AS_ROOT=true (the entrypoint of the image runs its arguments with exec). Measured: the front page answered 200 on 3000 on the first try, run 45489113069 (ci/top30-compose/gitea-web.yml on the check branch). The SSH server and the git commands that Gitea runs as child processes were not tried.
- kanboard: entrypoint ["php", "-S", "0.0.0.0:80", "-t", "/var/www/app"] (the entrypoint of the image ignores its arguments and ends in s6-svscan, so command: is not enough). Measured: it did not answer (console silent, every port from 1 to 10000 closed, instance Running), run 45489113069. The cause is not known (HYPOTHESIS: php -S does not get to listen on nanos; not diagnosed).
- wallos: command ["php", "-S", "0.0.0.0:80", "-t", "/var/www/html"] behind dumb-init. Measured: same silent result, run 45489113069. The original command (startup.sh) starts nginx, php-fpm and crond, which needs a fork each.
- gogs: its entrypoint start.sh runs its arguments, so command ["/app/gogs/gogs", "web"] is the candidate. Not tried. The image alone does not run in docker either without /data/gogs/conf/app.ini (docker run of the image, run 45485671510: FATAL custom config not found), so a config must be given by a bind mount.

Which programs the note names: every program whose file name starts with s6- (s6-svscan, s6-supervise, s6-linux-init, ...: the rule of isSupervisor in the survey fork of ops), runsv, runsvdir and supervisord, by the name of the program or of argv[0], wherever the file is (/usr/bin, /command of s6-overlay, a versioned folder of s6, /sbin or /usr/sbin for runit). A script that an interpreter runs is told only by the exact names (supervisord, s6-svscan, runsvdir, runsv), never by the s6- prefix, so a server that is given a path such as /etc/s6-overlay is not taken for a supervisor; so is supervisord when python runs it as a script or a module. The prefix is the only test: every s6-* name is taken for a tool of the suite, also those that are not supervisors at all (s6-tcpserver, s6-dns, s6-log, s6-setuidgid, ...), as the fork does. For these and for runsv the advice is softer and does not say what the tool does: "taken for a tool of the s6 or runit suite, by its name". Measured on real images: gitea, gogs and kanboard have /usr/bin/s6-svscan as their program and the report has the supervisor item (run 45578832813); the other names are covered by unit tests only. The list decides which program gets the supervisor note and which programs are never taken for the program of a shell by the nearest-program rule; it does not make the observation choose another program: gitea, gogs and kanboard still have /usr/bin/s6-svscan as their program (the report has the supervisor item and the "processes" item for each, compose up fails 3 of 3 with ip timeout). The tool does not go under a supervisor that is not a shell, so the one server has to be named by command: or --command, as above. Wallos is not an example of the note: its program there was busybox sh startup.sh (a shell script that starts three servers), for which only the "processes" item of the report appears.

The program under a shell that runs several things. A shell started with a command such as "(while :; do sleep 60; done) & java -jar x" has two running children, and the observation used to stop at the shell. The program is now the process nearest the shell that is not a shell (sh, bash, dash, ash, zsh, ksh, mksh), a supervisor (the list above, and nodemon and the like), ps, busybox (only an execve of the file busybox itself: an applet run through its own link, /bin/sleep or /usr/sbin/httpd, is judged by its own name), a command that only waits (sleep, tail, watch) or only copies or filters what it is given (tee, cat, logger, rotatelogs, cronolog, svlogd, multilog, grep, egrep, sed, awk, gawk, mawk, cut, tr, ts, jq, gzip, sort, uniq), and of those at the same distance the one whose fork is the later one: the forks are compared on the way down from the shell, in the order the shell made them (the order on the command line; the line used is the one where the clone returned, the "<... clone resumed>" line when strace cut the call in two). What runs below the program is its own (a name resolver of a runtime, plugins it installs), and a setup step beside it comes first on the command line. Which of two children calls execve first is a race of the start and is never used. The waiters and the copiers are a primary filter, not a patch: the order of the forks does not help when the wait is forked last ("nginx & (sleep infinity)"), and a pipeline "server | tee log" forks the reader last. The distance counts the processes that executed a program between the shell and the process: a subshell that only forked (the loop above) is the shell, a shell that runs a command is a step. If every process under the shell is one of the kinds left out the shell stays. What is below a supervisor is the supervisor's own: in "supervisord -n & tail -f x" the program is supervisord (as for a shell that has only it) and nginx and php-fpm are not named. The rule is only for a shell with more than one running child; a shell, launcher or init with exactly one running child is passed over as before (zsh, ksh and mksh now count as shells here, so one child of them is passed over too, which it was not before), and an init or a launcher with several keeps its place.

Not covered by the rule, and not new: a waiter that is the LAST command of -c. busybox ash, recent dash and bash run the last command of -c in the pid of the shell, without a clone: in "server & tail -f /dev/null", "nginx & sleep infinity" or "supervisord -c x & tail -f log" the shell becomes the tail (an execve in the same pid), there is one running process at the top, and the rule, which needs a shell with two running children, does not apply: the program is the wait, as it was before the rule. The rule covers a wait that is not last ("sleep infinity & server"). The report now has the item "program is a waiter" when the program is a command that only waits or copies and programs ran under it, naming them; it does not name what ran before and ended. The trace rows "tail beside the server" and "a supervisor and a tail" model a fork for the last command, which these shells do not make; the rows named "in the pid of the shell" are the realistic ones and assert the limit.

Not covered by the rule, known: a pipeline is told from "a & b" only by name, because the pipe and dup2 calls are not in the trace (adding them to the traced set needs a real strace format and a rule for dup2; not done), so "server | filter" with a reader that is not in the list above takes the reader for the program; the item "also ran beside the program" says so when the program and another program ran at the same distance from the shell. Commands that an inner shell ran and that ended ("bash -c 'git status; server'") are not in the commands-not-run item; only a launcher chain has that. A wrapper that forks and waits as the last branch ("a & timeout 5 b", su, sudo, runuser) is taken for the program, and what it starts is its own. A server in a wrapper script that does not exec ("redis-server & ./run.sh": redis is at distance 1, the gunicorn of the script at 2) loses to a helper started directly; the item names it. "( (loop) & exec server ) & worker": the loop is a child of the server's own branch, so it counts as the server's own and is not named.

What was not chosen is not dropped: the report has the item "also ran beside the program" with the names of the other programs that ran under the shell (not those below the chosen one, not shells), so "celery worker & gunicorn app" names the worker. An interpreter is named with its script, its -m module or its jar ("python3 app.py", "python3 -m celery", "java -jar app.jar"), by file name only. For a program that the hub replaces whole the names are in the item "also ran beside" of the hub items.

Origin: the rule is mainProgram of cmd/extract_from_dockerfile.go in the user's fork of ops (AngeloRubens/ops, branch survey/hub-categories), where it is tested on the table of "docker top". Differences: here it reads the strace trace, not a snapshot, so a process that has already exited is not a candidate, a thread that started a process (a Go program) is not a step (the starter of a process is the nearest process that executed a program), and "started last" is decided by the order of the forks of the shell, not by the execve calls or the pid (a snapshot has no such order; the fork takes the highest pid). The fork also leaves busybox out, and so does this one (a program run through busybox is not chosen). Tested on traces only (TestFinalExec, rows of the nearest-program rule). The row measured is below ("Measured").

If the observation keeps an init as the program (it has no child, or more than one), the report says so ("init kept"); unit-tested only.

## Programs that need a config file, variables or another service

Cause: some images do not start without what the user gives them in the compose file of the project: glance needs /app/config/glance.yml, reactive-resume needs APP_URL, AUTH_SECRET and DATABASE_URL (and a postgres), linkwarden needs DATABASE_URL (Prisma, error P1012), gogs needs app.ini. Converted from the Dockerfile alone (--dockerfile) there is nothing to give them. The same error is what docker prints when the image is run alone (docker run of the image, run 45485671510), so it is not nanos. The observation says it ("the container stopped with status 1 ... Log: ...").

Kind: not a limit of nanos or of the tool; use the docker-compose.yml of the project (-f), which has the bind mount and the variables. Measured: glance with a compose file that binds docs/glance.yml answers 200 on 8080 on the first try, run 45489113069. reactive-resume with the three variables and an unreachable DATABASE_URL starts the program and stops at the database ("Running database migrations", ECONNRESET 127.0.0.1:5432): it needs a postgres service next to it (not tried). linkwarden also needs a postgres (not tried).

## Files opened through a linked directory

Cause: pnpm keeps a package once in node_modules/.pnpm and links it (node_modules/x -> ../../node_modules/.pnpm/x/node_modules/x). The observation copied the files the program opened under the name of the link, which made a real directory with only those files in the package, and the program then did not find the others beside them (reactive-resume: ERR_MODULE_NOT_FOUND for dist/standard.js, console of run 45467614282; the package had env-core/dist/index.js and package.json as real files, package-files of run 45485671510).

Kind: gap of the tool, fixed: when the link is carried, what the directory holds is moved to the directory the link leads to and the link takes its place. The link is made, or the directory merged, only for a relative text that has ".." only at its start and leads inside the package as the directory really is on disk; an absolute text, a text that goes up again after a name (l/../x), a link that would lead out of the package, and a directory that holds a link with ".." or an absolute text are left as they are, with a line in the report. Measured: run 45489113069, the module error is gone and the program runs up to its own error (database connection).

## The home of the user of the image in the observation

Cause: the traced container starts as root and the program runs as the user of the image through strace -u; docker had set HOME=/root, where that user cannot write. directus (user node) runs pm2, which writes /root/.pm2: mkdir EACCES in the strace file of run 45485671510, the container stopped with status 1, and the observation took the last short command (node cli.js bootstrap) for the program.

Kind: gap of the tool, fixed: HOME is the home of the user in /etc/passwd of the image unless the image or the options set HOME. To read it the tool now creates one more container that is never started (and runs docker cp for /etc/passwd) for each image that runs as a named user; before, only a numeric uid was looked up. Measured: the observation of directus now ends with program node docker-entrypoint.cjs (run 45489113069). The row still does not answer: the console shows "futex op 3 not implemented" twice (FUTEX_REQUEUE, see above) and then nothing, and the entrypoint starts pm2-runtime, which forks. Which of the two stops it is not measured (HYPOTHESIS).

## A program started through a thread

Cause: a Go program (RoadRunner, rr, of shlink) starts its children from any of its threads. The thread has no execve of its own, so the observation did not see the children as children of rr, took the youngest php worker for the program, and the package ran bin/roadrunner-worker.php.

A thread that is not the leader and calls execve is written by strace as "T execve(... <pid changed to N ...>" then "N +++ superseded by execve in pid T +++" and "N <... execve resumed>) = 0" (read from a real trace of strace 5.16 made by a reviewer; not captured in a CI run of this project). The tool had read both lines the other way round and dropped the execve; it now reads them as strace writes them.

Kind: gap of the tool, fixed: the starter of a process is the nearest process that executed a program (also for the commands reported as not run and for the launchers a program started). Measured: shlink has rr serve -c config/roadrunner/.rr.yml as its program (run 45492200295). The row still does not answer, see the next section and No fork.

## The working directory of the program

Cause: the package took the working directory from /proc/<pid>/cwd at the end of the observation, where the program is, not where it started. rr starts in /etc/shlink (WORKDIR of the Dockerfile, and the entrypoint ends in exec ./bin/rr serve -c config/roadrunner/.rr.yml) and changes to the folder of its config; the manifest then had cwd /etc/shlink/config/roadrunner and rr stopped with "chdir /etc/shlink/config/roadrunner/config/roadrunner: no such file or directory" (console of run 45492200295). That was a bug of the tool, not of nanos.

Kind: gap of the tool, fixed: the directory is the one the process has at its execve line, read from the trace (chdir calls followed, processes cloned with CLONE_FS sharing one directory, as in the kernel), and /proc is used only when the trace does not know it. Known gap: a relative chdir("..") after a chdir through a symbolic link is followed lexically, where the kernel goes to the parent of what the link leads to. Not modelled either: unshare(CLONE_FS) (a chdir is wrongly shared afterwards), chroot and setns (paths are read against the wrong root). A thread or clone shares the directory only with CLONE_FS, as the kernel does. Measured: the manifest of shlink now has cwd /etc/shlink and rr gets as far as starting its plugins (run 45496410983). The row is still red: rr then stops with "jobs_plugin_serve: WorkerAllocate: static_pool_allocate_workers: fork/exec /usr/local/bin/php: function not implemented", and compose up reports ip timeout because the guest ends. That is the no-fork limit: RoadRunner starts a php process for each worker, and there is no single-process mode.

## The version of the build comes from git tags

Cause: syncthing computes its version from git describe in the build (go run build.go). The workflow cloned with depth 1 and no tags, so the version was the commit id, and the program refused to start: "Invalid version string 992ae894" in docker as well. Not a limit of the tool or of nanos.

Fix: the workflow fetches the history and the tags for that row (blobless). Measured: run 45485671510, syncthing answers 200 on 8384. If a Dockerfile needs git metadata, build from a full clone.

### Measured: the program under a shell with a loop and a server

A row built for this rule, ci/nearest/Dockerfile on the check branches: python:3.12-alpine with CMD ["sh", "-c", "(while :; do sleep 60; done) & python3 -m http.server 8000 --bind 0.0.0.0 & wait"], converted with --dockerfile as it is, probed on 8000.
- Without the rule (feat/modules, check/top30-nearest-before, run 45582803752): the program is busybox sh (2 arguments, the shell), the guest has an address, the console shows nothing, 8000 answers 000 x24.
- With the first version of the rule (run 45582811522): the program is the sleep of the loop, 000 x24. In the real trace the server is exec'd (line 17) before the sleep of the loop subshell (line 23), so "the latest at the same distance" is the sleep. That is why sleep and tail are not taken for the program.
- With the rule as it is now (check/top30-nearest-after, run 45584598066, dock2nano fcc7593): the program is /usr/local/bin/python3.12 with its 5 arguments and the row answers 200 on 8000 at the first try; the console shows the request of the probe.
- With the tie decided by the order of the forks (check/top30-nearest-after, run 45587576129, dock2nano a66acec): the same program (python3.12) and 200 on 8000 at the first try; the report has the item "also ran beside the program: sleep".
A first version of the row, without the "& wait", answered 200 also without the rule (runs 45581649928 and 45581655781): the shell of busybox runs the last command of -c in its own process, so no shell was left. Only the second form is a case of the rule. One image and one shell (busybox ash) were measured; a java server, or bash, were not.
- A waiter as the last command (check/top30-nearest-after, run 45596587190, dock2nano 77544d7, ci/nearest-tail: `python3 -m http.server 8000 --bind 0.0.0.0 & tail -f /dev/null`): as the realistic trace says, the program is the tail (busybox, 2 arguments), the report has the item "program is a waiter" naming python3 -m http.server, and 8000 answers 000 x24. The same run, with the first row (the loop, the server and a wait): python3.12, 200 on the first try, at the head 77544d7 of the code (the rule with the order of the forks, the waiters and copiers, the beside item).
- The same two rows at the head of the code (check/top30-nearest-after, run 45621460987, merge 29e5218 of fix/top30-nearest at 469d83a): loopsrv python3.12 and 200 on 8000; tailsrv the tail (busybox, 2 arguments) and 000 x24, as above.

## The name of the machine

Cause: nanos reads etc/hostname from the package filesystem at boot (the whole file, less the CR and LF at its end). Without it the guest is named after its address (192-168-33-209) and nothing resolves that name. A program that looks up its own host name fails: WildFly with UnknownHostException in InetAddress.getLocalHost() (2 of 2 rows, wildfly-bm-a and -b, run 46016545089, 3 console lines each) and the ASP.NET Razor sample with SocketException (00000001, 11) from Dns.GetHostEntry (aspnet-dll rows, same run, 2 of 3; the third stopped with signal 11).

Kind: gap of the tool, fixed, not measured in this form. The machine is named after the package name of the service with "-host" added (the package name is unique among the services and at most 15 characters, so two services never get the same machine name: web gives web-host, web_app gives web-app-host; the whole is at most 63 characters; dock2nano when nothing is left of the name). When that name is the service name or the package name of any service of the file (no network aliases: the parser does not model them; lower case; every service counts, selected or not, with profiles, with 0 replicas or skipped, and a service not converted is given the package name the generator would give it), "-host2", "-host3" and so on are tried until one is free; only those names are checked, not any other name on the network of the program. The package gets /etc/hostname with that name, and /etc/hosts gets one line naming it on 127.0.0.1 (the line "127.0.0.1<TAB>name", the form that was measured, with another name). Only the machine name is put on loopback: the service name and the package name are not, so they keep resolving through the DNS of ops to the address of the machine. The names that the DNS of ops answers are the package names: peers write <pkg>.service (and <pkg> alone with an ops that includes nanovms/ops#1815). A service name that differs from its package name (web_app becomes web-app) is not answered by that DNS. A service name on loopback would make a program that is configured with its own service name (ZooKeeper, Kafka, Cassandra) bind or announce 127.0.0.1 and be unreachable for its peers, with no error. The report has the item "hostname".
- An /etc/hostname of the sysroot that is a regular file is replaced with the name of the machine (it is almost never there: the file of the container is not carried). If it is a link or a directory, it is not touched, nothing is claimed (the report has no item "hostname") and there is one warning.
- /etc/hosts and /etc/hostname are checked before anything is written: /etc/hosts must be a regular file that can be read, and /etc/hostname must not be a link or a directory. If /etc/hosts is a link, a directory, or not readable, or /etc/hostname is a link or a directory, nothing is written, nothing is claimed and there is one warning. A missing /etc/hosts says "the /etc/hosts of the package does not exist"; one that cannot be read says "could not be read: <reason>". The line is appended to /etc/hosts first, then /etc/hostname is written, so nothing is rolled back: if the append fails, /etc/hostname is not written; /etc/hostname is written to a temporary file of the same directory that is renamed over it, so a failed write leaves the old file (or none) and no temporary file; if the write fails after the append, /etc/hosts only gained a loopback line for a name nothing else uses, and if it fails when the line was already there the warning says /etc/hosts is unchanged; either way there is one warning and no claim. A line of /etc/hosts counts as naming the machine only when the name is on 127.0.0.1; a line with the name on another address does not count, and the line on 127.0.0.1 is appended after it.
- A package used whole from the hub gets no /etc/hostname, as it gets no /etc/hosts of ours (the same rule as for the names of localhost).
- The hostname: key of a compose file is not read; the package name of the service is used.
- A program that announces the address of its own host name (Cassandra with listen_address unset, the default advertised listener of Kafka, the node names of RabbitMQ and Hazelcast) is expected to announce loopback or <name>-host with no error, where without the file it failed loudly with UnknownHostException (not measured). Set its advertised address to <pkg>.service. The report says so.
- Not measured: the exact name <x>-host (the rows used the name of the service), the ::1 form (no line for ::1 is written), the order of the lookups, the lookup order of a glibc program whose package has no nsswitch.conf, and the alternative of naming the machine <pkg>.service with no line in /etc/hosts. A glibc program whose package has no nsswitch.conf uses the glibc default order (dns before files), so the name may not resolve from /etc/hosts there; the nsswitch.conf is carried only when the observation opened it.
Measured (run 46056953308, with a package made by hand): with /etc/hostname = web and the line 127.0.0.1 web in /etc/hosts, wildfly-hn-a and wildfly-hn-b answer 200 (WFLYSRV0025 in the log, no UnknownHostException), and aspnet-hn-a answers 200 (1 of the 3 rows with the name; hn-b and hn-c stopped with signal 11, next section). Those rows used the name "web", not "web-host", and the name was on 127.0.0.1 as the name of the service. Measured with the naming of the tool (<pkg>-host, one line for 127.0.0.1): run 46148940246 (check/hn-real, dock2nano 509144f, the tool makes the machine name <package>-host itself, kvm on the runner): wildfly-hn-a and -b answer 200 (with --command naming java as before), aspnet-hn-b answers 200, aspnet-hn-a and -c stop with signal 11 in all 3 tries. The package had etc/hostname = <name>-host and a line 127.0.0.1 <name>-host in etc/hosts (read in the log). Run 46150843303 (feat/modules 76a543e): the package of openliberty has etc/hostname openliberty-host and the row answers 200 (1 of 1).
Not shown: the effect on other programs; an aspnetapp row with the name but without the copied library was not tried.

## A .NET program stops with signal 11

Measured (run 46056953308): aspnet-hn-b, aspnet-hn-c and the control without the name stopped with signal 11 (a page fault in the CLR, also seen on btcpay) in every attempt, with and without the name; aspnet-hn-a answered 200. Counted over the 9 rows with the library or the framework directory copied (runs 46016545089: aspnet-dll-a, -b, -c, aspnet-fw-a, -b; and 46056953308: aspnet-hn-a, -b, -c, aspnet-ctl), all with DOTNET_EnableWriteXorExecute=0 DOTNET_TieredCompilation=0 DOTNET_TieredPGO=0 DOTNET_gcConcurrent=0 DOTNET_gcServer=0 and the wrapper that adds accel=kvm (see the next section for what the logs print about it): 3 rows started the server (dll-a, dll-b, hn-a; hn-a had a signal 11 in its first attempt), 5 stopped with signal 11 (dll-c, fw-a, hn-b, hn-c, ctl), 1 (fw-b) printed neither signal 11 nor "Now listening" (not looked at further). Only hn-a answered 200; dll-a and dll-b answered with the error page of the sample (the failure of Dns.GetHostEntry, see the section on the name of the machine).
A library that the CLR loads only when an exception is thrown (Microsoft.AspNetCore.Diagnostics.Abstractions.dll) is not carried unless the observation reaches that path.

Kind: open. The report has the item "dotnet" for a program that is the .NET host: the program is named dotnet, or is a file under /usr/share/dotnet or /usr/lib/dotnet, or the package has libcoreclr.so in the directory of the program, or in a shared framework directory (shared/Microsoft.NETCore.App/<version>/ under usr/share/dotnet, usr/lib/dotnet, usr/lib64/dotnet or opt/dotnet). The package is looked at through a root: a link that leads out of the sysroot (an absolute link to /usr/share/dotnet of the machine that builds) is not followed. A single-file bundle with no libcoreclr.so in the package is not detected: the start is not reliable and the output is to be reviewed.
Measured later, on a runner that has kvm: a probe on the branch mut/kvmprobe (run 46149800711) showed /dev/kvm present, kvm_amd loaded, AMD EPYC 9V74, and qemu with accel=kvm answered "kvm support: enabled"; the rows run qemu through a wrapper that adds accel=kvm and -cpu host (ops compose does not set the accelerator itself). What the logs print: the qemu command lines are listed by the row while its machine is running, and the list has "-machine q35,accel=kvm" for aspnet-dll-a and -b and wildfly-bm-a and -b (run 46016545089), aspnet-hn-a, wildfly-hn-a and -b (run 46056953308), aspnet-hn-b, wildfly-hn-a and -b (run 46148940246), aspnet-gc-a, aspnet-gc-c and aspnet-n9-a (run 46149673710), helidon-a, -b and petclinic-kt-a, -b (run 46154261699) and tomee-a, -b (run 46155589628). The rows that stopped with signal 11 in the runs below print no such line (no machine was running when the list was made), so for them the accelerator was not read from the log: the wrapper was in the workflow of those rows, and that is all that is known.
- Run 46148940246 (check/hn-real, dock2nano 509144f): aspnet-hn-b answers 200; aspnet-hn-a and -c signal 11 in all 3 tries.
- Run 46149673710 (check/hn-net, dock2nano 411067b), aspnetapp: with DOTNET_GCHeapHardLimit=0x20000000 two of three rows answered (gc-a after one signal 11, gc-c at the first try) and gc-b signal 11 in all 3 tries. The sample at dotnet-docker commit 36d3f44e7719 (.NET 9, samples/aspnetapp) did not answer in 3 of 3 rows: the console says "Failed to load System.Private.CoreLib.dll (error code 0x8007000E) ... Error message: Out Of Memory" (n9-a started its machine at the second try and did not answer). Two rows with debugsyscalls="t" in the manifest (sys-a, sys-b) gave signal 11 and no syscall trace appeared on the console (the nightly kernel prints none). The fault is a page fault write at an address 0x1014xxxxx (seen 0x101480020 and 0x101040020) with rip in libcoreclr; the address changes at each try.
- Run 46154261699 (check/java-kvm2): btcpay-a, -b, -c signal 11 in 3 of 3 tries each (through the wrapper; the log of these rows has no qemu line).
- Not changed by the above: btcpay and aspnetapp .NET 11 signal 11.
Not shown: the cause of signal 11; whether the settings above change the rate (they were set in every trial); whether DOTNET_GCHeapHardLimit explains the two answers of run 46149673710 (one row of three still failed in all tries); the "Out Of Memory" of the .NET 9 sample was seen in 3 of 3 rows and its cause was not measured.

## A program that is a shell script

Measured: the image jboss-dockerfiles/wildfly runs ENTRYPOINT /__cacert_entrypoint.sh, which executes /opt/jboss/wildfly/bin/standalone.sh, a script that starts java as its child (its interpreter is /bin/sh in the run logs 46153712267 and 46158057808) (pid 92 in the trace, a child of the process of the script, pid 9). The program was chosen by the base name of the exec path, which is standalone.sh and not a shell, so the tool took the script as the program. On CI run 46150843303 the program was the script and the instance stopped with a General protection fault in the kernel in 3 of 3 tries. With the java process as the program, the same image answered 200 in earlier rows (runs 46056953308 and 46148940246), where the program was given by --command. The cause of the general protection fault is not known: it was not measured why the script as the program ends in it.
The change: when /proc/<pid>/cmdline of the chosen program shows a shebang whose interpreter is a shell (sh, bash, dash, ash, zsh, ksh, mksh, also through env), the choice is made again below the script (FinalExecBelow), with the script passed over like a shell, for the process it ran, and a note says so. The choice among the children of an outer shell is not made again: a worker that the outer shell started beside the script is never taken in place of it. When no process runs below the script, the script is kept, with the note of the shebang. A script of another interpreter (python, node) is not passed over. The interpreter after env -S ("#!/usr/bin/env -S bash -e") is read from its one argument. The env forms (env bash, env -S with its options and the value of -u, -C and -P) are a fallback: with "#!/usr/bin/env bash" the kernel starts env, and env then runs the shell in the same process, so /proc shows the shell at once and the base name test already applies; the env forms apply only when /proc is read between the kernel exec and the exec of env, which is a short moment. "#!/bin/busybox sh" is read as a shell.
Refused replacements and what the script ran: when what the script ran last is a command that only waits (sleep, tail, watch) or only copies (tee, cat, logger and the others of that set), or a shell that did not go on, the script is not replaced: it is kept, with the note of the shebang. An example is an entrypoint script that starts a daemon (which forks and exits) and then waits with "tail -f /dev/null" as a child: the only running child is the tail, and taking it would run the wait. When a script is replaced, the note says that what the script ran besides the program is not run; the commands it ran that ended (mkdir, chown) are listed as commands not run, and the script is listed as passed over, once each: what the process of the script ran before it became the script is said by the first choice only. Not measured: no image of this document has this shape; the cases are unit tests on constructed traces.
The runs below were made before this change of the choice (it was made again among all the processes then, and warnings and the environment read from the script stayed after the replacement); a run with the change is not available.
Measured: run 46153712267 (check/java-fix, feat/script-shell 8742c71): wildfly answers 200 with the normal conversion, no --command; the report says the program started was the shell script standalone.sh and the process it ran, java, is taken instead. Run 46158057808 (check/java-r3, feat/java-fixes c2b34a8): wildfly-a answers 200; payara-a and -b answer 200 (the report says the program started was the shell script /opt/payara/scripts/entrypoint.sh and java is taken instead); activemq-a and -b started, GET / answers 403 in 60 of 60, and the program is java (replaced from entrypoint.sh); 403 is not a green by the strict probe.
Not measured: other shell scripts than those three images.

## A JVM that only starts the program

Measured: the image glassfish (GlassFish 7.0.25) runs asadmin start-domain --verbose. asadmin starts a first JVM (java -jar appserver-cli.jar, class AdminMain), which starts the real server as a second JVM (java -cp /opt/glassfish7/glassfish/modules/glassfish.jar ... com.sun.enterprise.glassfish.bootstrap.GlassFishMain) and waits for it. The tool took the first JVM as the program ("java and 4 arguments"). On nanos that JVM cannot start the second: the console of CI run 46155589628 shows "JVM failed to start: java.io.IOException: Cannot run program "/opt/java/openjdk/bin/java" ... posix_spawn failed, error: 38" (Function not implemented), so the instance never answered. In the trace the second JVM is pid 49, made by a thread of the first (pid 9), which executes jspawnhelper and then java; at the end only these two processes were running.
The change: a running process whose exec path has the base name java, whose command line starts appserver-cli.jar (the operand of -jar, by its file name) or the class com.sun.enterprise.admin.cli.AdminMain (the first argument that is not an option or the value of -cp and the other path options), and that has exactly one running child with the base name java is passed over for that child, and the report has the note "jvm passed over". It is not applied when the JVM has more than one running child, when the child has another name, when the command line is not one of those (a JVM option or an argument of the program that only ends with the name, as -Dtools.cli=/opt/tools/appserver-cli.jar or a value of -cp, does not count: unit test; the application JVM of SonarQube, whose only JVM child may be Elasticsearch when the observation ends, is kept: unit test), or when the parent is not java (a Python or Node process with one child of its own binary, a reloader, is not passed over).
Why a table: the trace holds file calls and forks only (strace -e trace=%file,fchdir,clone,clone3,fork,vfork). grep -c on the saved trace of the glassfish row (glassfish-a.strace, 5.4 MB) for "bind(\|listen(\|accept" gives 0, so a rule such as "the parent made no bind or listen call" cannot be read from the trace. The table (jvmLaunchers in internal/trace/trace.go) is the list of what was seen, to be extended with measured cases.
Measured: run 46158057808 (check/java-r3, feat/java-fixes c2b34a8): glassfish-a and -b answer 200, with the rule before the table (any java parent with one java child); a run with the table is not available.
Not measured: other images whose first JVM starts a second one.

## A directory that is a link

Measured on CI (run 46155589628), image payara/server-full: JAVA_HOME is /usr/lib/jvm/zulu21, a link to the directory zulu21-ca-amd64. The program is /usr/lib/jvm/zulu21/bin/java. The JVM reads its own real path (/proc/self/exe is /usr/lib/jvm/zulu21-ca-amd64/bin/java) and opens its libraries there. The package held /usr/lib/jvm/zulu21/bin/java as a file in a real directory zulu21 and the libraries under zulu21-ca-amd64, so on nanos the libraries were not beside the program, and the console said "error while loading shared libraries: libjli.so: cannot open shared object file".

Cause: docker cp of a file gives the file whatever links lie on its way, so a directory of the path that is a link was never asked for as itself, and it was never seen to be a link. Now the directories above each carried path are asked for too (from the top, after the paths that are known, and once in an observation: the call that carries the interpreters does not ask again for one that was asked for and was not a link; a directory that failed for a reason other than a missing path is asked one more time, counted against the cap, and then left), and a link among them is kept as a link when it is relative and leads to a directory that is carried, as links of files already are. An absolute link, a link at the top of the image and a link that leads out of the package are not made as links: the directory stays as the files opened through it left it, and what was left out is a warning where it is said today.

Measured: run 46158057808 (check/java-r3, feat/java-fixes c2b34a8): payara-a and -b answer 200 (the row that failed in run 46155589628 with libjli.so). Not measured: other images with a JAVA_HOME that is a link. Each directory asked for is one docker cp. At most 400 directories are asked for in an observation (maxProbes in internal/observe/observe.go); past that the report says one time how many were left out and that a directory among them that is a link may not be kept as a link. A directory that leads into /dev, /proc or /sys is left as the files opened through it left it. How many directories a real image has and what they cost is not measured.

## SonarQube starts a child process

Measured: sonarqube cannot start. The runs that measured it were made on commits without the JVM rule (see below), and no run with the rule is available for sonarqube: what the rule does to it is not measured. The application JVM starts Elasticsearch as a child process, and the console shows posix_spawn error 38 (Function not implemented); observed in the console of run 46150843303 (feat/modules 76a543e): ip timeout in 3 of 3 tries. Run 46153712267 (feat/script-shell 8742c71): ip timeout 3 of 3 again.
Kind: open.
Not measured: whether an Elasticsearch started outside the JVM, or a sonarqube setting that runs it in the same process, would start.

## A page of the JDK library that is loaded late (halo)

Measured: halo (halo-dev/halo d29609ae, after gradlew bootJar) started its machine and stopped with java.lang.UnsatisfiedLinkError: no extnet in system library path: /opt/java/openjdk/lib; libextnet.so is not in the package (run 46155342940, check/java-final). Run 46158057808 (check/java-r3, feat/java-fixes c2b34a8): halo-a started and stopped with the same UnsatisfiedLinkError (extnet) even with --seconds 90; halo-b: the gradle build before docker build failed, row not measured.
Observed with --seconds 90 (run 46158057808): the same UnsatisfiedLinkError, and libextnet.so is not in the trace of that observation and not in the package.
Not measured: the cause; why the trace has no extnet; whether the library is opened at a point the observation does not reach.

## ActiveMQ and Keycloak need build arguments: a compose file

Measured: the Dockerfiles of these projects need build arguments, so the rows used a compose file written by the workflow (run 46154898219, check/java-compose, 4 rows).
- keycloak 26.8.2 (KEYCLOAK_VERSION=26.8.2, command start-dev): keycloak-b answers 200; keycloak (a) started with no answer: console NoSuchFileException /opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar, a jar that the trace of that observation only had in statx calls (never opened), while the other row opened it. Run 46158057808 (check/java-r3): keycloak-a and -b answer 200 with --seconds 90 (one run each, so this does not prove that the cause was the observation time).
- activemq (apache/activemq 2dae41f0, assembly/src/docker/Dockerfile, activemq_dist given as an https URL): the tool kept /usr/local/bin/entrypoint.sh as the program and the instance crashed in the kernel. docker run of the image itself printed "activemq: command not found" (ADD of an URL does not unpack the archive), so that row did not measure the tool. Run 46158057808: with the archive downloaded into the context before the build and activemq_dist the local file name, activemq-a and -b started, GET / answers 403 in 60 of 60, and the program is java (replaced from entrypoint.sh); 403 is not a green by the strict probe.
- jenkins (jenkinsci/docker 155bf287, debian/Dockerfile, context the repository root, JAVA_RELEASE=21 passed in a compose file; run 46155342940): started, GET / answers 403 in 60 of 60 (the login page of a server that runs; not a green by the strict probe).
Not measured: that the tool reads build arguments from a compose file for these projects beyond the rows above; why keycloak-a lacked a jar that keycloak-b opened.
