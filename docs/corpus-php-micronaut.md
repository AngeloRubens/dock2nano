PHP and Micronaut rows: why they did not answer, and what was changed

Branch fix/php-micronaut (off feat/modules b11804e). Measured on the fork AngeloRubens/dock2nano with corpus.yml from check/corpus-pm-1 (same code as the branch). Rates are runs out of 5 (input repeats=5: five independent ops compose up and probe runs of one built package). New in corpus.yml: a docker control step (the image run by docker with the same command, in the same runner), DOCK2NANO_KEEP_TRACE kept in the artifact (trace/), and a compose mode (a prepare step may write .d2n-compose.yml). Rows pm-* and mn-* are diagnosis rows built with extra.tsv (prepare, command); the Dockerfile and compose file of the project are never edited, a prepare step writes a copy next to them.

"answered" means a status line from the probe; 403 and 404 are answers when docker gives the same status for the same image (docker control).

Runs: 47194275499 and 47194282209 (first round, repeats=1), 47198044247 (musl php, repeats=1), 47199285786 (a Maven Central 429 in the build), 47304371668 and 47304376514 (repeats=5, the table below). Mutation branches, ci red in "go test": mut/pm-1 47199353839, mut/pm-2 47199362949, mut/pm-3 (run 47308921484, see the end). ci and integration green on the branch head 7607838: 47304357034 and 47304357279.

PHP

| row | docker control | nanos, 5 runs | kind |
|---|---|---|---|
| php-8-3-apache as converted | 403 | 0 of 5 (000) | input fix exists, see next line |
| pm-apache-onep (same image, --command of the report) | 403 | 5 of 5 answered 403 | input fix: it answers like docker (empty docroot) |
| pm-apache-index (same plus an index.php) | 200 | 5 of 5 200 | input fix |
| wordpress-apache as converted | 302 | 0 of 5 (000) | input fix exists |
| pm-wp-onep (Dockerfile copy with ENV APACHE_*, --command 'apache2 -DONE_PROCESS -DFOREGROUND') | 302 | 5 of 5 302 | input fix |
| pm-cli-s (php:8.3-cli, php -S 0.0.0.0:80) | 200 | 5 of 5 200 | works: php -S runs on nanos |
| pm-cli-alpine-s (php:8.3-cli-alpine, the same command) | 200 | 0 of 5 (000), console "Development Server started", no "Accepted" | nanos limit with musl, cause not found |
| pm-wallos-s (wallos, php -S, alpine) | 200 | 0 of 5 | same as the line above |
| pm-kanboard-s (compose entrypoint php -S, alpine) | 302 | 0 of 5 | same |
| pm-shlink-e (compose entrypoint php -S -t public, alpine) | 404 | 0 of 5 | same |
| php-8-3-fpm-alpine | tcp open | 0 of 5 (noaddress) | nanos limit (fork), see below |
| wallos as converted | 302 | 502 (run 47194275499, 1 run) | nanos limit (fork of php-fpm), input fix not found |
| kanboard as converted | 302 | noaddress (1 run, 47194275499) | s6-svscan, not fixable by the tool; the php -S route fails like the other alpine rows |
| shlink as converted | 404 with php -S | RoadRunner: "fork/exec /usr/local/bin/php: function not implemented" (run 47194275499, console of pm-shlink-s) | nanos limit (fork/exec) |

Evidence, by line.

- Apache: the report of the tool already said that apache starts 5 child processes and suggested the one-process command. With that command (pm-apache-onep, pm-apache-index) the package answers exactly what docker answers, 5 of 5. The earlier "403 x5" of docs/corpus-php.md was a correct answer, not a failure: docker answers 403 for php:8.3-apache with an empty /var/www/html (docker control line "docker control: 403"). WordPress: the entrypoint of the image copies the WordPress files only when the first word of the command starts with apache2, so the "env ..." form of the suggestion would leave an empty docroot; with the variables in ENV and the command "apache2 -DONE_PROCESS -DFOREGROUND" the package answers 302 like docker (5 of 5). This needs a Dockerfile change (ENV lines) for the image of the user: an input fix, and a limit of the suggestion of the tool (it cannot know the entrypoint rule of an image).
- php -S with a glibc image works (pm-cli-s 5 of 5 200). So "php -S does not get to listen" in docs/limits.md was not about php -S; the earlier silent result of kanboard and wallos is the musl case below.
- musl: the same command on php:8.3-cli-alpine (pm-cli-alpine-s) prints "PHP 8.3.37 Development Server (http://0.0.0.0:80) started" and never accepts a connection (0 of 5), where the glibc image answers 200 5 of 5, and docker answers 200 for both. The same holds for wallos, kanboard and shlink (all alpine, php -S started, 0 of 5). The cause inside nanos or musl was not found; it is a limit of the guest for these programs. nginx on alpine is a row that works in this corpus, so it is not "all musl programs".
- php-fpm: the first line, "ERROR: failed to open error_log (/proc/self/fd/2)", is fixable by a Dockerfile copy that points error_log and access.log elsewhere (pm-fpm-stderr, pm-fpm-tmp); after that the instance ends before it gets an address (noaddress, "couldn't find mac"; 1 run each, run 47194275499), with an empty console. php-fpm forks its workers; nanos has no fork (the same limit that stops RoadRunner). The fork as the cause is a reading, not a log line of fpm: the messages of fpm went to the file. Not fixable.
- wallos as converted: nginx answers 502, the upstream (php-fpm) is not there: same fork limit.

Micronaut (testdata/micronaut/demo of feat/corpus-micronaut, c22d5c5, rows mn-*)

| row | docker control | nanos, 5 runs | kind |
|---|---|---|---|
| mn-jvm (Dockerfile of the user, eclipse-temurin:21-jre-alpine) | 404 on / | 0 of 5, console "java" x20 | nanos limit (musl launcher), input fix below |
| mn-jvm-dbg (the same with _JAVA_LAUNCHER_DEBUG=1) | | 0 of 5, same console | no extra output |
| mn-jvm-glibc (copy of the Dockerfile with eclipse-temurin:21-jre and gradle:8.5-jdk21, groupadd) | 404 | 5 of 5 404 (the answer of docker; the app answers 200 on /hello, the probe path was /) | input fix |
| mn-native (Dockerfile.native of the user) | build fails | build fails | input error (xargs), tool now says why |
| mn-native-fixed (copy: findutils installed, runtime stage debian:bookworm-slim) | 404 | 5 of 5 404 | input fix; a native ELF runs on nanos |

Evidence.

- Alpine JVM: the strace of the observation (DOCK2NANO_KEEP_TRACE, artifact trace/mn-jvm-dbg.strace of run 47304371668) shows two execve of /opt/java/openjdk/bin/java in docker: the first with 9 environment variables, the second with 10 (LD_LIBRARY_PATH added). The musl JDK launcher re-executes itself to set LD_LIBRARY_PATH; the glibc JDK does not (it has no second execve and runs). nanos has no execve. The console on nanos is the program name repeated, "javajava..." 20 times, no JVM message. That the repeated word is the failed re-execution is a reading consistent with the trace, not a line printed by the launcher. The package carries LD_LIBRARY_PATH already (the environment of the last execve was observed), and still did not start, so the tool could not repair this by itself. The same console is in rocketmq-alpine and artemis-alpine-jre (docs/corpus-apache.md): the same limit.
- netty epoll native library in /tmp (the hypothesis from Halo) did not apply: with glibc the same jar starts (console "Startup completed in 1131ms" in pm run 47194282209, mn-jvm-glibc) with no /tmp library problem; the "Failed to find a usable hardware address" line is a warning.
- Memory size and port binding were not the cause (the glibc package with the default memory answers).
- Native: the failing line is "xargs is not available" from gradlew; the image ghcr.io/graalvm/native-image-community:21 has no xargs. busybox xargs and -r are not involved (no xargs at all in that image). After findutils is installed, the binary is a glibc ELF; the runtime stage of the user is alpine:3.19, where the binary cannot start (docker: "exec /app/application: no such file or directory", from corpus-micronaut.md); with a glibc runtime stage the docker image answers 404 and the nanos package answers 404, 5 of 5.

What was changed in the tool

1. internal/docker: when a quiet build fails in a RUN step ("did not complete successfully"), the build is run once more without --quiet (--progress=plain) and the last 12 lines of the failing step are added to the error (ExitError.FailedStep, filtered with textclean, build argument values hidden). Before, the error said only "exit code: 1" and "run docker build without --quiet", so the user never saw "xargs is not available" (or the 429 of Maven Central, seen in run 47199285786: "Received status code 429 from server: Too Many Requests"). Cost: the failing step runs twice; steps before it come from the cache. Tests: internal/docker/failedstep_test.go. Mutation branch mut/pm-1 (the second run removed, the test kept): ci red in go test, run 47199353839.
2. cmd/buildhint.go: a hint for "xargs is not available" (gradlew on an image without xargs: install findutils), and the generic RUN hint no longer says the output is not shown when it is shown. Tests: cmd/buildhint_xargs_test.go. mut/pm-2 (xargs hint removed): ci red, run 47199362949. mut/pm-3 (generic wording restored): ci run 47308921484. The names of the failing tests were not read: the logs were not read, only that the step "go test" failed on each mutation branch (and that ci passes on the head).
3. Observed on a real build: convert.stderr of run 47194282209 (mn-native) shows the new text and the hint.

Not changed, with reason

- musl JDK and musl php -S: no cause found inside the guest; a tool warning for every musl program would be false for nginx on alpine. The way out for a user is an input change (a glibc image of the same program).
- php-fpm and RoadRunner: fork, hard limit.
- kanboard: s6-svscan supervisor, known limit; php -S on its alpine image hits the musl case.

Rows added: testdata/official/rows.tsv (php rows of feat/corpus-php, pm-*, mn-*), testdata/official/extra.tsv.
