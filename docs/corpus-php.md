# PHP programs on nanos, measured

Workflow corpus.yml, kvm=true, on the fork AngeloRubens/dock2nano, branches check/corpus-php-1 (code of the rows) and
check/corpus-php-2 (the same plus the input "command"). Rows are in testdata/official/rows.tsv (five were added on
feat/corpus-php: kanboard, shlink, wallos, php-8-3-apache, php-8-3-fpm-alpine; wordpress-apache was there). Shas of
kanboard, shlink and wallos are those of docs/top30.md; php rows use docker-library/php b818334584b5da533ccae4c0886724d1d6a2417e.

## What a try is

scripts/verify.sh takes TRIES as the number of attempts of one run, and it stops after the first attempt when
nothing was repaired and ops did not fail ("another attempt would change nothing"). So tries=5 in one run is not five
tries: run 46464496831 (tries=5) made 1 to 3 attempts per row. One try here is the FIRST attempt of one run, and a row
has 5 runs: 46464496831 plus four runs with tries=1 (46471266120, 46471286248, 46471307476, 46471326822). The extra
attempts of 46464496831 are not counted (they gave the same answers: wallos 502 x3, php-8-3-apache 000 x2).

Columns: 2xx/3xx, 4xx/5xx, TCP open only, no answer (000 or "noaddress", the instance never printed an address the probe could use),
ops flake (the first "ops compose up" ended with the addDNS panic after "ip timeout" AND the probe got no answer), not run (docker build failed).
A row whose probe answered 5xx in a run with the panic is counted as 5xx; those runs are listed in the flake note.

## Results, 5 tries each

| row | 2xx/3xx | 4xx/5xx | TCP open | no answer | ops flake | not run |
|---|---|---|---|---|---|---|
| wordpress-apache | 0 | 0 | 0 | 4 | 1 | 0 |
| php-8-3-apache (as the tool converts it) | 0 | 0 | 0 | 4 | 1 | 0 |
| php-8-3-apache with the --command the tool suggested | 0 | 5 (403 x5) | 0 | 0 | 0 | 0 |
| php-8-3-fpm-alpine (probe: tcp 9000) | 0 | 0 | 0 | 3 | 2 | 0 |
| kanboard | 0 | 0 | 0 | 2 | 3 | 0 |
| wallos | 0 | 5 (502 x5) | 0 | 0 | 0 | 0 |
| shlink | 0 | 0 | 0 | 4 | 0 | 1 |

Totals over the 7 lines: 35 tries counted, 0 answered 2xx/3xx, 10 answered 4xx/5xx, 0 TCP open only, 17 no answer, 7 ops flake, 1 not run.
No row answered 2xx or 3xx. Nothing that "up=ok" in the CORPUS line means a probe answer: it only means the instance got an address.

Which runs had the panic in the first attempt (found with grep -a panic in verify-out/up-attempt-1.log of the artifact corpus-<row>):
wordpress-apache 46471326822; php-8-3-apache 46464496831; php-8-3-fpm-alpine 46471266120, 46471307476;
kanboard 46471266120, 46471307476, 46471326822; wallos 46464496831, 46471266120, 46471326822 (the probe still got 502 there, so counted as 5xx).
The panic text: "ip timeout" after "booting dns ...", then 'Get "http://:8080/add?svc=...&ip=": dial tcp :8080: connect: connection refused',
then "panic: runtime error: invalid memory address or nil pointer dereference". Single "ip timeout" lines also appear in runs that went on fine, so only the panic is counted.

## Why a row does not answer

- wordpress-apache, php-8-3-apache (observed): the console has one line, "AH00558: apache2: Could not reliably determine the server's fully qualified domain name", then the address line; the probe gets 000. The report of the tool says "the program started 5 child processes while it was observed (fork/clone); nanos runs a single process". That apache needs the fork for its workers is a guess, but the next line supports it: with the one-process command (below) the same image answers.
- php-8-3-apache with the suggestion (observed): the report of the tool prints "to run it in one process, try: dock2nano convert ... --command 'php-8-3-apache=env APACHE_RUN_USER=www-data ... apache2 -DONE_PROCESS -DFOREGROUND'". Runs 46471508418, 46471524606, 46471539913, 46471553888, 46471569188 (branch check/corpus-php-2, input command = that value) all gave 403. The 403 is the answer of apache with an empty /var/www/html (guess; the page was not read). The tool prints no such suggestion for wordpress-apache (its report has only the hub note), so that row was not run with a command.
- php-8-3-fpm-alpine (observed, same line in all 5 consoles): "ERROR: failed to open error_log (/proc/self/fd/2): No such file or directory (2)", "ERROR: failed to post process the configuration", "ERROR: FPM initialization failed". php-fpm exits at start; the missing /proc/self/fd/2 on nanos is the cause by the log line (the fix is not measured).
- kanboard (observed): the console is empty (0 lines) in all 5 runs. The report says "s6-svscan is a process supervisor ... cannot run on nanos. Run the one server you need as the only process: give it as command ...". This is the known limit of docs/limits.md. The php -S recipe of docs/limits.md was measured there (run 45489113069, no answer), and the tool does not print it as a ready command, so it was not run again.
- wallos (observed): nginx answers 502, so nginx runs and its upstream does not; the console has only the two address lines. That php-fpm is missing (it needs a fork from startup.sh) is a guess from the report: "the image starts the program under a shell that ran more than one program ... nginx" and the list of commands not run (php x5, crontab, ...).
- shlink (observed in 4 runs, console line): '{"level":"INFO","msg":"lock backend initialized"...' then "handle_serve_command: Function call error: ... static_pool_allocate_workers: fork/exec /usr/local/bin/php: function not implemented". RoadRunner starts its php workers with fork/exec, which nanos does not have. Run 46464496831: docker build of the image failed at "RUN ln -s ... php ./vendor/bin/rr get" (the step downloads roadrunner; the network or rate limit as cause is a guess); the next 4 runs built it.

## Unstable rows

kanboard, wallos, php-8-3-fpm-alpine, wordpress-apache and php-8-3-apache differ in whether ops panics at start (1 to 3 of 5), but the probe result of the row does not change with it. shlink is stable in its answer; its docker build failed once of 5. The only change of outcome between runs is the one build failure.

## Rows and options not run

- Wallos and kanboard with a supervisor recipe (php -S): not run; the tool does not print a complete command (kanboard) or prints none (wallos), and docs/limits.md has the measured result.
- wordpress-apache with the apache command: not run (no suggestion printed, see above), and it needs MySQL for the page.
- No row of docker-library/php other than 8.3-apache and 8.3-fpm-alpine (alpine3.23) was run.

## Runs and artifacts

Recount with: gh run download RUN -R AngeloRubens/dock2nano -p 'corpus-line-*'. The artifacts corpus-<row> hold verify.log, verify-out/, console-final.txt, report.txt.

| run | branch | inputs | artifacts |
|---|---|---|---|
| 46464496831 | check/corpus-php-1 | rows = the six, tries=5 | corpus-line-wordpress-apache, -kanboard, -shlink, -wallos, -php-8-3-apache, -php-8-3-fpm-alpine (and corpus-<row>) |
| 46471266120, 46471286248, 46471307476, 46471326822 | check/corpus-php-1 | same rows, tries=1 | same names |
| 46471508418, 46471524606, 46471539913, 46471553888, 46471569188 | check/corpus-php-2 | rows ^php-8-3-apache$, tries=1, command = the suggestion | corpus-line-php-8-3-apache, corpus-php-8-3-apache |

The first push of each check branch also started the push run of corpus.yml (one nginx row) and the other workflows of check/**; top30.yml
ignores them (its filter '!check/corpus-**' matches corpus-php-N).
