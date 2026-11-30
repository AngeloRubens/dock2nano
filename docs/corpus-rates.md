Corpus rates: the 43 rows that started in the first run, five independent runs each

Source: runs of .github/workflows/corpus.yml on the branch feat/corpus-rates of the fork AngeloRubens/dock2nano, started by hand (workflow_dispatch) with repeats=5, tries=1, kvm=true, 150 seconds of probe per run, convert with --seconds 90. The input "repeats" is new in this branch: for each row it runs five times, independently, "ops compose up", one try of scripts/verify.sh (tries=1, so no repair and no second attempt inside a run), the probe, and "ops compose down". The input "tries" of the first run is not a count of independent runs: verify.sh stops at the first answer and only goes on while a repair or an ops failure asks for it. That is why it was not used for the rates.

Run ids (the artifacts are kept 14 days):
- 46461796247: 22 rows, artifacts corpus-NAME and corpus-line-NAME (rows answer ... nats-alpine in alphabetical order)
- 46461802929: 21 rows, same artifact names (rows nginx-basics-lab1 ... wordpress-apache, minus pinot and jetty-temurin-12.1-jdk21 which are in the next run)
- 46474724166: jetty-temurin-12.1-jdk21 and pinot. In the two runs above their docker build failed on the network of the runner (jetty: the apt-get step of the Dockerfile; pinot: Maven could not resolve com.gradle:develocity-maven-extension; see docker-build.log of corpus-jetty-temurin-12-1-jdk21 and corpus-pinot in those runs), so they were run again. In the table they count with the third run only.
- The 43 rows are the rows with up=ok of docs/corpus-results.md (runs 46303111647, 46303123092, 46303133470, 46303143935, one try each).

The artifact names carry the slug of the row (dots become dashes). corpus-line-NAME holds the CORPUS line and one line per run: "REPEAT name=NAME i=N result=ok|fail last=CODE flake=yes|no address=yes|no" (its flake field is read at the end of the probe and is lower than the final count; see below). corpus-NAME holds verify-out-N/ (summary.txt, up-attempt-1.log, console-run.txt of run N), report.txt, convert.stderr and compose/.
Download: gh run download -R AngeloRubens/dock2nano RUN -p 'corpus-*'

How the columns are counted

- 2xx/3xx, 4xx/5xx and TCP open: the last answer of the probe in summary.txt of run N ("VERIFY ... last=CODE"). "open" is the answer of a probe of the kind HOST:PORT. For a probe of the kind http, a port that is open but does not speak http shows as 000, so "TCP open only" cannot be told apart from "no answer" for those rows.
- no answer: last is closed, 000 or noaddress (noaddress: the console never printed an address).
- ops flake: runs in which up-attempt-1.log of "ops compose up" holds the text "ip timeout" or "nil pointer" (the panic in compose.go addDNS). It is counted from the final log, which grows after the probe: ops often prints the panic after the guest already answered, so the flake field of the REPEAT line (read right after the probe) is lower. A flake in a run that answered 2xx/3xx did not stop the answer. The last column counts the flake runs that did not answer (they are also counted in "ops flake"); a flake in a run with no answer is not shown to be its cause.
- Five runs of a row ran one after the other in the same job, so they share the runner.

| example | tries | 2xx/3xx | 4xx/5xx | TCP open only | no answer | ops flake | flake and no answer |
|---|---|---|---|---|---|---|---|
| answer | 5 | 5 | 0 | 0 | 0 | 3 | 0 |
| cassandra-5 | 5 | 0 | 0 | 0 | 5 | 4 | 4 |
| devfile-go | 5 | 5 | 0 | 0 | 0 | 1 | 0 |
| devfile-python | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| devfile-sample | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| ghost | 5 | 0 | 0 | 0 | 5 | 4 | 4 |
| glassfish-embedded | 5 | 0 | 5 | 0 | 0 | 5 | 5 |
| glassfish-embedded-7 | 5 | 0 | 5 | 0 | 0 | 4 | 4 |
| grafana | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| haproxy-alpine | 5 | 0 | 0 | 0 | 5 | 1 | 1 |
| helidon-mp-quickstart | 5 | 0 | 5 | 0 | 0 | 0 | 0 |
| helidon-se-quickstart | 5 | 0 | 5 | 0 | 0 | 2 | 2 |
| helidon-standalone-mp | 5 | 0 | 5 | 0 | 0 | 1 | 1 |
| helidon-standalone-se | 5 | 0 | 5 | 0 | 0 | 2 | 2 |
| helidon-translator-backend | 5 | 0 | 5 | 0 | 0 | 4 | 4 |
| jetty-temurin-12.1-jdk21 | 5 | 0 | 5 | 0 | 0 | 5 | 5 |
| memcached-alpine | 5 | 0 | 0 | 5 | 0 | 4 | 0 |
| memcached-debian | 5 | 0 | 0 | 5 | 0 | 1 | 0 |
| mongo-8 | 5 | 0 | 0 | 5 | 0 | 3 | 0 |
| mosquitto-alpine | 5 | 0 | 0 | 0 | 5 | 1 | 1 |
| mosquitto-ubuntu | 5 | 0 | 0 | 5 | 0 | 2 | 0 |
| nats-alpine | 5 | 0 | 0 | 5 | 0 | 2 | 0 |
| nginx-basics-lab1 | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| nginx-hello | 5 | 5 | 0 | 0 | 0 | 4 | 0 |
| nginx-mainline-alpine-perl | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| nginx-mainline-alpine-slim | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| nginx-mainline-debian | 5 | 5 | 0 | 0 | 0 | 0 | 0 |
| nginx-stable-alpine | 5 | 5 | 0 | 0 | 0 | 4 | 0 |
| nifi-dockerhub | 5 | 0 | 0 | 0 | 5 | 3 | 3 |
| openliberty-kernel-ubi17 | 5 | 0 | 0 | 0 | 5 | 2 | 2 |
| openliberty-ubi21 | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| openliberty-ubuntu17 | 5 | 5 | 0 | 0 | 0 | 4 | 0 |
| pinot | 5 | 0 | 0 | 0 | 5 | 5 | 5 |
| redis-74-debian | 5 | 0 | 0 | 5 | 0 | 1 | 0 |
| registry | 5 | 5 | 0 | 0 | 0 | 3 | 0 |
| sclorg-redis-c9s | 5 | 0 | 0 | 5 | 0 | 2 | 0 |
| solr-10 | 5 | 5 | 0 | 0 | 0 | 0 | 0 |
| solr-9 | 5 | 5 | 0 | 0 | 0 | 1 | 0 |
| tomcat-10-jdk17 | 5 | 0 | 5 | 0 | 0 | 2 | 2 |
| wildfly-jboss | 5 | 5 | 0 | 0 | 0 | 2 | 0 |
| wlp-ga-kernel-ubi21 | 5 | 0 | 0 | 0 | 5 | 4 | 4 |
| wlp-ga-ubuntu17 | 5 | 5 | 0 | 0 | 0 | 1 | 0 |
| wordpress-apache | 5 | 0 | 0 | 0 | 5 | 1 | 1 |
| total | 215 | 90 | 45 | 35 | 45 | 102 | 50 |

Totals: 43 rows, 215 runs. 90 runs answered 2xx/3xx (18 rows, each 5 of 5), 35 runs had the TCP port open (7 rows, each 5 of 5), 45 runs answered 4xx/5xx (9 rows, each 5 of 5), 45 runs had no answer (9 rows, each 5 of 5, apart from the address column below). 102 runs hold an ops flake in the final log, 50 of them in runs with no answer.

Stability between the five runs

- No row changed class between its five runs: every row answered 5 of 5 in the same class (2xx/3xx, 4xx/5xx, open or none). The only difference inside a row is the address: cassandra-5 run 4 never got an address on the console (the other four runs did and the port stayed closed).
- The ops flake does not decide the answer: of the 43 rows, every row that answered, answered 5 of 5 even in the runs with "ip timeout" or the nil pointer panic in the log (for example nginx-hello, 4 of 5 runs with a flake, 5 of 5 answered 200).
- Against the first run (one try each): solr-9 gave no answer then (its docker build had failed once and the convert build rebuilt it) and answers 302 in 5 of 5 now; pinot got an address then and in these runs gets none in 5 of 5. Every other row of the first run kept its class (answer, 4xx/5xx, open port or none) in the five runs.

Rows that start but never answer 2xx/3xx or open (18 rows)

Each class is "observed" when a line of a log of the run shows it (the line is quoted, the file is named), "guess" when it is only my reading. The causes are not tested: no row was run again with a change.

No answer at all (9 rows)

- cassandra-5: nanos, observed. console-run.txt of run 1 (corpus-cassandra-5/verify-out-1): "[9.988928] page fill failed with (result:out of memory)" repeated and "# A fatal error has been detected by the Java Runtime Environment:". The kernel ran out of memory while the JVM started. That the compose file sets too little memory (a tool matter) is a guess: the compose.yaml of the row has no memory setting.
- ghost: undetermined, guess program. convert.stderr (corpus-ghost): "the container stopped with status 2 before the end of the observation ... Ghost has shut down | Your site is now offline". The program ended by itself in docker during the observation (observed), so the package runs a program that stops; the reason (the start lines of the log are cut) is not in the files, so program is a guess. console-run.txt holds only the two lines of the address (en1: assigned 192.168.33.233), no program output.
- haproxy-alpine: program, observed. convert.stderr: "[ALERT] (9) : config : Cannot open configuration file/directory /usr/local/etc/haproxy/haproxy.cfg : No such file or directory", container "stopped with status 1" in the observation. The image has no configuration file; the user mounts it. The console shows only the address.
- mosquitto-alpine: undetermined, guess nanos or tool. The console shows only "en1: assigned 192.168.33.117" and port 1883 stays closed in 5 of 5 runs, while mosquitto-ubuntu opens 1883 in 5 of 5 runs. Nothing in the logs says why. The report notes "approximated user: the program ran as uid 1883 (gid 1883)" (nanos of the run runs it as root); a link to the failure is a guess.
- nifi-dockerhub: undetermined, guess probe or slow start. The probe is http://@ip@:8443/ and gets 000 in 5 of 5; console shows only "en1: assigned 192.168.33.38". NiFi serves https on 8443 (my knowledge, not seen in a log) and starts slowly; either the probe is the wrong kind or 150 seconds are not enough: guess.
- openliberty-kernel-ubi17: program, observed. console-run.txt: "[ERROR   ] CWWKF0001E: A feature definition could not be found for jsp-2.3" and "CWWKF0012I: The server installed the following features: []". The kernel image carries no features; no port is opened (also in the observation in docker: "port 9080 could not be asked for /: ... connection refused").
- wlp-ga-kernel-ubi21: program, observed. console-run.txt: "[WARNING ] CWWKF0009W: The server has not been configured to install any features." and "installed the following features: []"; docker observation: "port 9080 could not be asked for /: ... connection refused".
- pinot: tool or program, observed that the program printed its usage. console-run.txt (55 lines): "[PinotAdministrator] [main] Usage: pinot-admin.sh <subCommand>"; no address, ops prints "ip timeout" in 5 of 5. The program chosen (java with 23 arguments, report.txt) is the admin tool with no subcommand. Whether the image needs a subcommand (program) or the tool picked the wrong command (tool) is a guess. The first run (docs/corpus-results.md) noted the same for pinot: "the observed program printed the pinot-admin usage: no server command was found".
- wordpress-apache: nanos, guess. console-run.txt: "AH00558: apache2: Could not reliably determine the server's fully qualified domain name" then the address; port 80 gives 000 in 5 of 5. report.txt: "unsupported processes: the program started 5 child processes while it was observed (fork/clone); nanos runs a single process". That apache needs more than one process here is a guess (the console shows no error after the notice).

Answers 4xx/5xx (9 rows): the server is up, the probe path is not served

- glassfish-embedded and glassfish-embedded-7: program, observed. console-run.txt: "# No applications deployed. Listening on http://localhost:8080 #", probe gets 404 in 5 of 5.
- helidon-mp-quickstart, helidon-standalone-mp: program, observed server up and 404: "Server started on http://localhost:8080 (and all other host addresses)". That the application serves other paths and not / is a guess (the probe path is /).
- helidon-se-quickstart, helidon-standalone-se: program, same: "Started all channels in 49 milliseconds" and 404 at /; the other paths are a guess.
- helidon-translator-backend: program, observed 400 at / and in the console "java.net.UnknownHostException: zipkin" ("Dropped 1 spans due to UnknownHostException(zipkin)"): it expects a zipkin service that the compose file does not have. That the 400 comes from the missing service is a guess.
- jetty-temurin-12.1-jdk21: program, observed server up and 404: "Started oejs.ServerConnector@149bed8e{HTTP/1.1, (http/1.1)}{0.0.0.0:8080}"; no webapp is deployed in the image is a guess.
- tomcat-10-jdk17: program, observed server up and 404: "org.apache.catalina.startup.Catalina.start Server startup in [117] milliseconds"; no webapp in the image is a guess.

Rows that could not be run or did not start in these runs: none of the 43 was left out. jetty-temurin-12.1-jdk21 and pinot failed to build in their first dispatch for network reasons and were run again (third run id above). pinot built then but started no address in 5 of 5 runs.

Caveats

- The probe says that a port or a path answered, not that the program works.
- Five runs of a row ran in the same job, so a failure of the runner would hit all five; the stability seen here is the stability on the same runner.
- The first run's numbers (docs/corpus-results.md) and these are not the same experiment: that one was one try per row with verify.sh tries=1, this one five.
