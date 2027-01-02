# Coverage of docker/awesome-compose

Every sample of docker/awesome-compose that has a compose file with a published or exposed HTTP or TCP port is a row of the matrix of .github/workflows/compose-up.yml. Plain rows (no flags) measure what the tool does without help. Flags appear where the project notes record a command that was needed (django, fastapi), where a Host override is set (django-host), and in the later rows that carry --short-names or --with db. The probe is strict: green means the status is 2xx or 3xx, or the TCP port is open. A 4xx or 5xx answer prints "result: SVC reached, status N is not a success" and fails the job. The probe tries up to 24 times, 10 seconds apart, and prints, for http rows, the code of every try on the line after "answer:"; when a try got an HTTP status and the last try got no HTTP response (000), the report names the last status other than 000, so "reached, status N" can come from an earlier try. The body file is removed before each try; the body of the last try that got a status other than 000 is kept in a second file and is the one printed, so a 502 page is not lost to a later no-answer try. Run 45392317073 (branch check/fixes-loop, 1f9d9ea, rows flask, django-ip and nginx-aspnet-mysql) showed this loop: flask "answer: 200", "codes of the tries: 200" on the first try, success; django-ip (with the --command row) "answer: 400", all 24 tries 400, "reached, status 400 is not a success"; nginx-aspnet-mysql "answer: 000", all 24 tries 000, no answer. That run had the first version of the loop, without the second body file.

## Results

| Sample (job) | Flags | Probe | Result | Run id |
| --- | --- | --- | --- | --- |
| django-host | --command 'web=manage.py runserver 0.0.0.0:8000 --noreload' (Host: localhost:8000) | web:8000:http | red: reached, status 500 | 45372721961 |
| django-ip | --command 'web=manage.py runserver 0.0.0.0:8000 --noreload' | web:8000:http | red: reached, status 400 (DisallowedHost) | 45372721961 |
| flask | - | web:8000:http | green | 45372721961 |
| fastapi | --command 'api=uvicorn app.main:app --host 0.0.0.0 --port 8000 --workers 1' | api:8000:http | green | 45372721961 |
| angular | - | web:4200:http | red: no answer (000) | 45372721961 |
| apache-php | - | web:80:http | red: no answer (000) | 45372721961 |
| aspnet-mssql | - | web:80:http | red: no address | 45372721961 |
| elasticsearch-logstash-kibana | - | elasticsearch:9200:http logstash:9600:http kibana:5601:http | red: no address (names of services in config files noted) | 45372721961 |
| gitea-postgres | - | gitea:3000:http db:5432:tcp | red: gitea no answer, db port open | 45372721961 |
| minecraft | - | minecraft:25565:tcp | red: no address | 45372721961 |
| nextcloud-postgres | - | nc:80:http | red: no answer | 45372721961 |
| nextcloud-redis-mariadb | - | nc:80:http | red: no answer | 45372721961 |
| nginx-aspnet-mysql | - | proxy:80:http | red: proxy no answer | 45372721961 |
| nginx-flask-mysql | - | proxy:80:http backend:8000:http | red: no answer; observation of backend: ImportError url_quote from werkzeug.urls | 45372721961 |
| nginx-golang-mysql | - | proxy:80:http | red: proxy no answer | 45372721961 |
| nginx-golang-postgres | - | proxy:80:http | red: proxy no answer | 45372721961 |
| nginx-wsgi-flask | - | nginx-proxy:80:http flask-app:8000:http | red: no address; docker build failed at pip install -r requirements.txt | 45372721961 |
| pihole-cloudflared-DoH | - | pihole:80:http | red: no answer | 45372721961 |
| postgresql-pgadmin | - | postgres:5432:tcp pgadmin:80:http | red: no address; the postgres container stopped with status 1 during the observation | 45372721961 |
| prometheus-grafana | - | prometheus:9090:http grafana:3000:http | red: no answer, no address | 45372721961 |
| react-express-mysql | - | frontend:3000:http backend:80:http | red: no address, backend no answer | 45372721961 |
| react-java-mysql | - | frontend:3000:http | red: no address | 45372721961 |
| react-nginx | - | frontend:80:http | green | 45372721961 |
| react-rust-postgres | - | frontend:3000:http db:5432:tcp | red: no address; docker build of backend (target development) failed | 45372721961 |
| sparkjava | - | sparkjava:8080:http | green | 45372721961 |
| spring-postgres | - | backend:8080:http db:5432:tcp | red: backend no answer, db open | 45372721961 |
| vuejs | - | web:8080:http | red: no address; docker build (target development) failed | 45372721961 |
| nginx-golang | - | proxy:80:http backend:80:http | green | 45372721961 |
| nginx-golang-plain | --short-names | proxy:80:http backend:80:http | green | 45372721961 |
| sparkjava-mysql | - | backend:8080:http db:3306:tcp | red: backend no answer, db open | 45372721961 |
| sparkjava-mysql-short | --short-names | backend:8080:http db:3306:tcp | green | 45372721961 |
| sparkjava-mysql-plain | --short-names --with db | backend:8080:http db:3306:tcp | green | 45372721961 |
| flask-redis | - | web:8000:http redis:6379:tcp | green | 45372721961 |
| nginx-nodejs-redis | - | nginx:80:http web1:5000:http redis:6379:tcp | green | 45372721961 |
| react-express-mongodb | - | frontend:3000:http backend:3000:http mongo:27017:tcp | red: frontend and backend no answer, mongo open | 45372721961 |
| nginx-flask-mongo | - | web:80:http backend:9091:http mongo:27017:tcp | green | 45372721961 |
| nginx-flask-mongo-plain | --short-names | web:80:http backend:9091:http mongo:27017:tcp | green | 45372721961 |

## Skipped samples

| Sample | Reason |
| --- | --- |
| official-documentation-samples | no compose file at the top of the directory (subdirectories django, rails, wordpress hold the samples); the wordpress and django ones duplicate rows above |
| plex | network_mode host: the guest has no host network, and the service needs the media paths of the host |
| portainer | mounts the Docker socket of the host (/var/run/docker.sock): it manages a Docker daemon that a unikernel does not have |
| traefik-golang | traefik reads the Docker socket (--providers.docker) to find backends and routes by container labels: nothing to probe without it |
| wireguard | needs NET_ADMIN, kernel modules and a UDP port: not an HTTP or TCP probe |
| wasmedge-kafka-mysql | images run on a WasmEdge runtime (wasm platform), not a Linux program |
| wasmedge-mysql-nginx | the backend image is a wasm module run by WasmEdge, not a Linux program |

## Probed in part

- pihole-cloudflared-DoH: only the web port 80 of pihole is probed; the DNS ports (53 tcp and udp, 67 udp) and the cloudflared service are not probed. The compose file needs the variables TIMEZONE and PIHOLE_PW, which are not set in CI, and a fixed address in a network.
- elasticsearch-logstash-kibana, postgresql-pgadmin, aspnet-mssql: database ports are probed only where listed in the Probe column.
- Services of a row that are not in its probe list start with the rest but are not asked.

Reading of run 45372721961 (2026-11-24, ops 1183538 plus f3ee91e of the fork, nightly nanos; runs before this change used ops 1183538 plus f3ee91e, later runs use ops 2177c54 without the fork commit): 12 of 37 jobs green, 25 red. The causes in the table are the first visible symptom in the log, not a diagnosis: the rows that say "no answer" or "no address" were not yet investigated one by one, and each needs its own look before a fix is claimed. The probe asks "/" with Host ip:port, so a service that rejects that Host (django-ip) counts as red under the strict probe.

Run 45372721961 ran at 56f19bf, where the probe stopped at the first 4xx or 5xx, so django-host (500) and django-ip (400) were measured with a single try.

Second round, 2026-11-24 (causes read from the logs of run 45372721961 and measured on the fork CI; run 45383667105 is branch check/short-names, commit 62c33e8):

| sample | change | result | run id |
|---|---|---|---|
| nginx-golang-mysql | --short-names | green; also green with no flags and ops 2177c549 (branch check/ops-master, commit af6f942) | 45383667105, 45393646760 |
| nginx-aspnet-mysql | --short-names | proxy answered 502 at the first try (run 45383667105, the probe did not retry); with the retry loop fixed (run 45387284406, branch check/fix-aspnet-sn at 4b7c336) 24 tries over about 5 minutes ended with the last try getting no HTTP response (000), and a 502 page of an earlier try stayed in the body file; a later run of the loop (45392317073, check/fixes-loop) got 000 on all 24 tries, with no 502 at all; not a success; the backend behind the proxy was not diagnosed | 45383667105, 45387284406, 45392317073 |
| nginx-golang-postgres | --short-names | red, proxy no answer; the hub postgres ignores POSTGRES_DB, POSTGRES_USER and the password | 45383667105 |
| spring-postgres | --short-names | red: the name db resolves now; the backend dies on FATAL database "example" does not exist (hub postgres creates no database) | 45383667105 |
| gitea-postgres | --short-names | red: the program chosen is the supervisor s6-svscan (fork), the guest reboots | 45383667105 |
| nextcloud-postgres, nextcloud-redis-mariadb | --short-names | red: apache2 prefork needs fork, nothing listens | 45383667105 |
| angular | /proc/self/stat for node (commit e2a2a4a) | green, answer 200 | 45384816850 |

Causes read from the logs, not fixed and not yet confirmed by a run (hypotheses): nginx-flask-mysql has an upstream backend that fails by itself (ImportError url_quote from werkzeug.urls, unpinned requirements); apache2 may need a one-process setting (the option -X is a guess not yet run); gitea may need the choice of the listening child instead of the supervisor (not yet run). The bare names note and the proc/self/stat file are covered by tests that fail when the change is reverted (ci runs 45384856263 and 45384954905).

Run 45393646760 (2026-11-24, branch check/ops-master, commit af6f942, ops 2177c549, each job with the flags of its row): green with no flags: nginx-golang, sparkjava-mysql (backend 200, db open), nginx-golang-mysql (proxy 200), flask-redis; green with --short-names: nginx-golang-plain; red: nginx-golang-postgres, nginx-aspnet-mysql and spring-postgres.

Revert checks of the machine note and the bare names note (2026-11-24, branches from 9321c5d with the change removed and the tests kept):

| branch | change reverted | ci run | tests that failed |
|---|---|---|---|
| check/fixes-r4a | the node sentence of the machine note is printed whether or not /proc/self/stat is in the list | 45393185622 | TestMachineFilesOfThePackageAreNoted (the negative half: the node sentence was printed without /proc/self/stat). TestMachineNoteSaysTheNodeFileOnlyWhenTheListHasIt did not fail: its list has /proc/self/stat, so it passes with the sentence unconditional and is a guard of the positive half |
| check/fixes-r4b | the bare names note is not added | 45393191478 | TestBareNamesNoteIsPrintedWithoutShortNames, TestBareNamesNoteIsAlsoPrintedWithAFindingInAFile |

In the tests of this round the arm64 and existing-file cases of writeMachineFiles are guards: they pass with the change reverted and do not test a change.

Revert checks of the review fixes of the start modes (2026-12-10, branches check/review-fixes4-revert-N cut from 14393e6 with the change removed, the API and the tests kept; ci runs read, all red on the tests named):

| branch | change reverted | ci run | tests that failed |
|---|---|---|---|
| revert-1 | --manage-script-name back in keep_values of the uwsgi row | 48666762156 | TestUwsgiManageScriptNameIsAFlag, TestUwsgiRowFlagsAndValues |
| revert-2 | ReadGunicornConf reports no unknown setting | 48666769702 | TestGunicornConfUnknownSettingWithholds, TestGunicornConfUnknownSettingNamed, TestReadGunicornConfNamesWhatItDoesNotKnow, cmd case "gunicorn with a configuration file that sets certfile and keyfile is withheld" |
| revert-3 (re-cut from 8e5f2f4) | OnlyRunsItsArguments accepts any script | 48682832903 (first cut from 14393e6: 48666775100) | TestOnlyRunsItsArguments, TestHaproxyEntrypointOfTheUserWithTheSameName, cmd case "entrypoint script of the user that has the same name and does more" |
| revert-4 (re-cut from 8e5f2f4) | replaceableEntrypoint allows every entrypoint of the list | 48682838334 (first cut: 48666782600) | TestHaproxyEntrypointOfTheUserWithTheSameName, cmd cases "does more", "has arguments", "not in the copy of the image" |
| revert-5 | no check that an option is named once, or that a rename target is not dropped or set | 48666788696 | TestRewriteOptionInTwoListsIsRefused, TestRewriteRowIsChecked |
| revert-6 | start_entrypoints and start_rewrite accepted on a start_args row | 48666793444 | TestEntrypointsOnStartArgsRowIsRefused, TestRewriteRowIsChecked |
| revert-7 | sysrootReader reads a file up to the limit and uses the part | 48666799890 | TestGunicornConfLargerThanTheLimit, TestSysrootReaderLimit |
| revert-8 | no plain-word check of prefix and set_values, no "replaced and kept" check | 48666806840 | TestRewriteRowIsChecked |
| revert-9 | ByOption never set (the old stderr sentence) | 48666812102 | TestStartModeReportsTheOptionNotItsValue |
| revert-10 | the withheld text does not name the option | 48666819093 | TestApplyUnknownNamesTheOptionNotItsValue, TestGunicornConfUnknownSettingNamed, TestStartModeReportsTheOptionNotItsValue, cmd cases "certfile" and "haproxy with an option the row does not know" |
| revert-11 | apache2 environment not read from the image | 48666826443 | TestPrefixFrom, cmd case "apache2 with the environment read from the image" |
| revert-12 | the call site in observe.go (head -c 256 and the rebuilt line) removed | 48666834431 | TestObserveScriptWithItsOwnProcessTitle |
| revert-14 | the entrypoint script is not asked for (Options.ReadFiles not set by convert) | 48682843165 | cmd cases "entrypoint script of the official image" (by name and by path), "does more", TestStartModeReportsTheOptionNotItsValue |
| revert-15 | observe does not read the files of Options.ReadFiles | 48682849787 | TestObserveReadFiles |
| revert-13 | an explicit -c file that cannot be read is not said | 48666839822 | TestGunicornConfUnreadableIsSaid |

Guard-only tests of the start modes (they pass with the change reverted; they check that nothing else changed, not a change): haproxy without -W is left alone, gunicorn with a configuration file that has a sync worker, uvicorn with one worker is left alone, the "no reader" half of TestGunicornConfigFileSettings, and the rows "ok" and "a rename to a kept option is fine" of TestRewriteRowIsChecked. The call site of observe.go has a unit test now (TestObserveScriptWithItsOwnProcessTitle).

The first cut of the entrypoint check read the script from the sysroot of the observation. The acceptance run 48672745712 (check/starts4-r1, 14393e6 code) showed it is not there (the sysroot has only the files the program reached): the row haproxy went 0 of 5 (item: the script was not found, the entrypoint was not replaced, one observation only; the old code passed 5 of 5 the same day, run 48679770638 on check/starts4-6 and run 48680697037 on the feat head). The script is now read from the running container by the observation (Options.ReadFiles, Result.ImageFiles); the unit tests did not see it because their sysroot held the script.

Revert checks of the review fixes, round 5 (2026-12-11, branches check/review-fixes5-revert-N cut from d819c30 with the change removed, the API and the tests kept; ci runs read, all red on the tests named). Branches 1 to 15 re-cut the earlier checks of this table from the new head.

| N | change reverted | ci run | tests that failed |
|---|---|---|---|
| 1 | --manage-script-name in keep_values (uwsgi) | 48692089179 | TestUwsgiManageScriptNameIsAFlag, TestUwsgiRowFlagsAndValues |
| 2 | ReadGunicornConf reports no unknown setting | 48692094697 | TestGunicornConfSettingThatEvadesTheReader, TestGunicornConfStringsAndContinuations, TestGunicornConfUnknownSettingNamed, TestGunicornConfUnknownSettingWithholds, TestReadGunicornConfNamesWhatItDoesNotKnow, cmd certfile case |
| 3 | OnlyRunsItsArguments accepts any script | 48692099742 | TestOnlyRunsItsArguments, TestHaproxyEntrypointOfTheUserWithTheSameName, TestRelativeEntrypointWithDirectory, TestEntrypointLookedUpInThePathOfTheImage, TestReplaceableEntrypointJudgesTheFirstExisting, cmd "does more" case |
| 4 | replaceableEntrypoint allows every entrypoint of the list | 48692104692 | the same cmd tests as 3 (not TestOnlyRunsItsArguments) |
| 5 | an option named once, rename target not dropped or set | 48692109476 | TestRewriteOptionInTwoListsIsRefused, TestRewriteRowIsChecked |
| 6 | start_entrypoints and start_rewrite accepted on a start_args row | 48692114856 | TestEntrypointsOnStartArgsRowIsRefused, TestRewriteRowIsChecked |
| 7 | sysrootReader reads up to the limit and uses the part | 48692119112 | TestGunicornConfLargerThanTheLimit, TestSysrootReaderLimit |
| 8 | no plain-word check of prefix and set_values, no "replaced and kept" check | 48692124752 | TestRewriteRowIsChecked |
| 9 | ByOption never set | 48692129994 | TestStartModeReportsTheOptionNotItsValue |
| 10 | the withheld text does not name the option | 48692135110 | TestApplyUnknownNamesTheOptionNotItsValue, TestGunicornConfUnknownSettingNamed, TestStartModeReportsTheOptionNotItsValue, cmd cases |
| 11 | apache environment read from the sysroot, not from the observed container | 48692139898 | cmd cases "apache2 with the environment read from the image" and "envvars only in the sysroot" |
| 12 | the call site in observe.go (head -c 256, rebuilt line) removed | 48692145126 | TestObserveScriptWithItsOwnProcessTitle |
| 13 | an explicit -c file that cannot be read is not said | 48692150073 | TestGunicornConfUnreadableIsSaid |
| 14 | convert does not ask for the files (ReadFiles not set) | 48692153912 | TestObserveOptions, TestStartModeReportsTheOptionNotItsValue, cmd cases "official script" |
| 15 | observe does not read the files of ReadFiles | 48692158854 | TestObserveReadFiles, TestObserveReadFilesTimeout |
| 16 | M1: the entrypoint looked up in the fixed list of directories, not as docker does | 48692163811 | TestEntrypointCandidates, TestEntrypointLookedUpInThePathOfTheImage, TestRelativeEntrypointWithDirectory, TestReplaceableEntrypointJudgesTheFirstExisting |
| 17 | M1: every candidate is judged, the first official one wins | 48692169035 | TestEntrypointLookedUpInThePathOfTheImage, TestReplaceableEntrypointJudgesTheFirstExisting, cmd cases |
| 18 | M2: a ; outside a string is not reported | 48692174301 | TestGunicornConfSettingThatEvadesTheReader, TestGunicornConfStringsAndContinuations, TestReadGunicornConfNamesWhatItDoesNotKnow |
| 19 | M2: strings are not tracked (a # inside a string cuts the line) | 48692179579 | TestGunicornConfSettingThatEvadesTheReader, TestGunicornConfStringsAndContinuations |
| 20 | m3: -e, -u, -g, --forwarded-allow-ips are dropped on the command line | 48692183710 | TestGunicornOptionsThatWithhold |
| 21 | m1: the prefix_file is not asked for (readFilesOf) | 48692188100 | TestEntrypointCandidates, TestObserveOptions, cmd apache case |
| 22 | m5: the exclusion "program != name" of hub.ReplacesEntrypoint | 48692193123 | TestEntrypointCandidates |
| 23 | m6: no timeout on the read of a file | 48692197772 | TestObserveReadFilesTimeout (it ends at its own 20 s net) |
| 24 | m6: the shell command opens a FIFO | 48692203643 (red only by a 10 minute timeout of go test: the test hung) and, re-cut from ac286f4 with the test fixed (WaitDelay), 48708226322 | TestReadFileCmdOnRealFiles (fifo: killed after 5 s, directory: exit status 1) |
| 25 | nit: a short option of 3 or 4 characters prints its value | 48692208323 | TestApplyUnknownNamesTheOptionNotItsValue |
| 26 | nit: unbalanced quotes accepted in a shell value | 48692213317 | TestShellVariableQuotes |
| 27 | a docstring is an unknown statement | 48692219387 | TestGunicornConfStringsAndContinuations |

Guard-only in this round: none new beyond the list above; the ci and integration run ids of 1759cff were 48685753281 (ci) and 48685753407 (integration), the other way round in the text of the report of round 4.

Revert checks of the review fixes, round 6 (2026-12-11, branches check/review-fixes6-revert-N cut from 713670b with the change removed, the API and the tests kept; ci runs read, all red on the tests named).

| N | change reverted | ci run | red tests |
|---|---|---|---|
| 1 | M1: the whole reader of the gunicorn configuration file back to the one of round 5 | 48711189239 | TestGunicornConfSettingSetByAnImport, TestGunicornConfSettingSetInsideAValue, TestGunicornConfWhitelist |
| 2 | M1: import lines skipped again | 48711193024 | TestGunicornConfSettingSetByAnImport, TestGunicornConfWhitelist |
| 3 | m1: the value of an assignment is not looked at | 48711197921 | TestGunicornConfSettingSetInsideAValue, TestGunicornConfWhitelist |
| 4 | m1: a docstring is any text that starts and ends with triple quotes | 48711204019 | TestGunicornConfSettingSetInsideAValue |
| 5 | M2: the command that asks for a file does not test the execute bit | 48711208589 | TestReadFileCmdTellsANonExecutableFile (of the reviewer, run for real) |
| 6 | M2: the answer P (no execute bit) is not understood | 48711213941 | TestObserveReadFilesTellsAFileWithoutAnExecuteBit |
| 7 | m2: an exec that failed is told as a timeout | 48711219285 | TestObserveReadFilesWhenTheExecFails |
| 8 | n2: the files after one without an answer are still asked for | 48711224193 | TestObserveReadFilesWhenTheExecFails |
| 9 | M2: replaceableEntrypoint judges a file without an execute bit | 48711228519 | TestReplaceableEntrypointSkipsAFileWithoutAnExecuteBit |
| 10 | m2: a file with no answer is said to exist | 48711234284 | TestReplaceableEntrypointSkipsAFileWithoutAnExecuteBit |
| 11 | n1: the paths of the candidates are cleaned | 48711238931 | TestEntrypointCandidates, TestEntrypointCandidatesAreNotCleaned, TestReplaceableEntrypointSkipsAFileWithoutAnExecuteBit |
| 12 | M2: the item does not say that files without the bit were skipped | 48711244173 | TestReplaceableEntrypointSkipsAFileWithoutAnExecuteBit |
| 13 | a value of a line with ; is named a second time | 48711248850 | TestReadGunicornConfNamesWhatItDoesNotKnow (a test of round 4; the change is the guard of a flaw of the first commit of this round, found by that test in ci run 48710888698) |

The tests of the reviewer (TestGunicornConfSettingSetByAnImport, TestGunicornConfSettingSetInsideAValue, TestReadFileCmdTellsANonExecutableFile) were red on the base (check/review6-1, -2, -3) and are green here. Guard-only in this round: none; the ci and integration runs of 713670b are 48711060341 and 48711060547.

Revert checks of the review fixes, round 7 (2026-12-11, branches check/review-fixes7-revert-N cut from the head of feat/review-fixes7 with the change removed, the tests kept; ci runs read, all red on the tests named). Branches 3, 6 and 12 were cut again after the first cut was green (the NUL test and the -c python: test did not isolate the change, and the first revert of 12 edited the wrong line): the tests were made stricter in 0d137fa, the code is the one of 752efc6, and revert 12 was cut three times: the first cut (ffe9196, ci run 48726304739) was red for a broader reason than the change (it counted the entries of other variables too), the second (f0eadc5, ci run 48726321195) did not vet (an unused variable), and the third (ac6eed0, ci run 48729032310) is the one in the table.

| N | change reverted | ci run | red tests |
|---|---|---|---|
| 1 | M1: a carriage return alone is not a line end | 48722528985 | TestGunicornConfCarriageReturnEndsAComment (the lone CR case of TestGunicornConfReadAsPythonReads did not fail: the value of an assignment is checked too) |
| 2 | M1: a coding declaration is not named | 48722533706 | TestGunicornConfCodingDeclaration, TestGunicornConfReadAsPythonReads |
| 3 | M1: a NUL byte is not named | 48726294741 | TestGunicornConfReadAsPythonReads |
| 4 | M2: an import may bind the name of a callee | 48722543760 | TestGunicornConfImportsOfModules (the test of the reviewer stays green: builtins is not on the allowlist of m2, which names it) |
| 5 | m2: any module may be imported | 48722548514 | TestGunicornConfImportsOfModules, TestGunicornConfWhitelist |
| 6 | M3: -c python: is not a withheld form | 48726300317 | TestGunicornConfPythonModuleWithoutAReaderWithholds (with a reader the colon rule withholds it too) |
| 7 | M3: the file: prefix is not stripped | 48722557083 | TestGunicornConfFilePrefixIsStripped |
| 8 | M3: an explicit -c file that cannot be read does not withhold | 48722561562 | TestGunicornConfigThatIsNotReadWithholds |
| 9 | M3: the default file that exists and cannot be read does not withhold | 48722566082 | TestGunicornConfigThatExistsAndIsNotReadWithholds |
| 10 | M3: sysrootReader does not tell unreadable from missing | 48722570583 | TestSysrootReaderTellsMissingFromUnreadable |
| 11 | M4: GUNICORN_CMD_ARGS does not withhold | 48722575665 | TestGunicornCmdArgsInTheEnvironmentWithholds (of the reviewer) |
| 12 | M4: an empty GUNICORN_CMD_ARGS withholds | 48729032310 | TestGunicornCmdArgsEmptyDoesNotWithhold |
| 13 | m1: the execute bit is not asked for as the user of the image | 48722584617 | TestReadImageFileAsksTheUserOfTheImage |

The tests of the reviewer (TestGunicornConfCarriageReturnEndsAComment, TestGunicornConfCodingDeclaration, TestGunicornConfImportRebindsACallee, TestGunicornConfigThatIsNotReadWithholds, TestGunicornCmdArgsInTheEnvironmentWithholds) were red on check/review7-1 and are green here. Guard-only: TestGunicornConfImportRebindsACallee is not red on any revert alone (the rebinding rule of M2 and the allowlist of m2 each cover its cases; revert 4 and 5 are red on the tests of this round instead).

Revert checks of the review fixes, round 8 (2026-12-11, branches check/review-fixes8-revert-N cut from the code of feat/review-fixes8 with the change removed, the tests kept; ci runs read, all red on the tests named). Re-cuts: revert 2 (first cut did not vet, unused variable startMarks; ci 48736864508) is 48744130752; revert 5 (first cut did not vet, unused variable assumed; ci 48737251196) is 48746551118; revert 12 (first cut 48736921547 was green because the reader of the test returned an empty slice for a missing file; the test was fixed) is 48741655947; reverts 5 and 14 were pushed a second time because the first push started no ci run.

| N | change reverted | ci run | red tests |
|---|---|---|---|
| 1 | M1: the form feed does not reset the indentation | 48736859080 | TestGunicornConfIndentedLineThatFollowsNoNamedStatement |
| 2 | M1: an indented line that follows no named statement is not named | 48744130752 | TestGunicornConfIndentedLineThatFollowsNoNamedStatement |
| 21 | M1: both of 1 and 2 | 48748098422 | TestGunicornConfFormFeedAfterIndentIsTopLevel (of the reviewer), TestGunicornConfIndentedLineThatFollowsNoNamedStatement. The test of the reviewer is red on neither 1 nor 2 alone: each of the two rules names the line |
| 3 | M2: PORT is not read | 48736869631 | TestGunicornPortInTheEnvironment (of the reviewer), TestGunicornAssumedBindIsReported |
| 4 | M2: a PORT that is not a port number does not withhold | 48736875778 | TestGunicornAssumedBindIsReported |
| 5 | M2: the assumed bind is not carried into the start mode | 48746551118 | TestGunicornAssumedBindIsReported |
| 20 | M2: gen does not print the assumed bind | 48736966076 | TestGunicornAssumedBindIsReported |
| 6 | M2: WEB_CONCURRENCY is not said | 48736886989 | TestGunicornEnvironmentThatTheReplacementReadsOrDrops |
| 7 | nit: UVICORN_ variables do not withhold | 48736893388 | TestGunicornEnvironmentThatTheReplacementReadsOrDrops |
| 8 | m1: the = of -b=VALUE is kept | 48736898753 | TestGunicornShortOptionWithEquals (of the reviewer), TestGunicornAttachedShortOptionsWithEquals |
| 9 | m2: several -b do not withhold | 48736904658 | TestGunicornBindThatIsNotHostPortWithholds |
| 10 | m2: a bind that is not host:port is assumed to be 0.0.0.0:8000 | 48736910986 | TestGunicornBindThatIsNotHostPortWithholds, TestSingleProcess |
| 11 | m2: a bind list of several addresses is not named | 48736916171 | TestGunicornBindThatIsNotHostPortWithholds |
| 12 | nit: the default file of / is not looked for | 48741655947 | TestGunicornDefaultConfigOfTheRoot |
| 13 | m4: a -c path with a : or a $ does not withhold | 48736927324 | TestGunicornConfPathWithColonOrDollarWithholds, TestGunicornConfigThatExistsAndIsNotReadWithholds |
| 14 | m3: the working_dir of the service is not used (effectiveImage) | 48737257256 | TestEntrypointCandidatesUseTheServiceWorkingDirAndPath |
| 15 | m3: the environment (PATH) of the service is not used | 48736938151 | TestEntrypointCandidatesUseTheServiceWorkingDirAndPath |
| 16 | nit: imageReader gives nil for a file that exists and was not read | 48736943826 | TestFileReadersFollowTheConvention |
| 17 | nit: sysrootReader gives nil when the copy cannot be opened | 48736949632 | TestFileReadersFollowTheConvention |
| 18 | m3: the execute bit is asked as root, not as the user of the image as written | 48736955166 | TestReadImageFileAsksTheImageUserAsWritten |
| 19 | m3: root is asked about twice | 48736960575 | TestReadImageFileAsksTheImageUserAsWritten |

The call of effectiveImage in convertService (rs.effImg) is covered by TestEntrypointLookupUsesTheServicePathInTheWholeConversion (round 9).

Round 9 (review of feat/review-fixes8 2b5d45b). Each revert branch is cut from the code head 6c25dae with one change taken out and the tests kept; the red tests were read in the ci log.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | M1: the report says the default of gunicorn is 127.0.0.1:8000 and the command binds 0.0.0.0:8000 | check/review-fixes9-revert-1 | 48755945090 | TestGunicornDefaultBindIsLoopback, TestGunicornAssumedBindIsReported |
| 2 | M1: a PORT that is set and empty withholds | check/review-fixes9-revert-2 | 48755951014 | TestGunicornAssumedBindIsReported |
| 3 | M2: a read setting that is not a text is named | check/review-fixes9-revert-3 | 48755957243 | TestGunicornConfReadSettingThatIsNotATextIsNamed |
| 4 | M3: --chdir must be the observed working directory | check/review-fixes9-revert-4 | 48755962977 | TestGunicornChdirAppliedSaysTheWorkingDirectory, TestGunicornChdirMustBeTheWorkingDirectory |
| 5 | nit: the last entry of a duplicated variable | check/review-fixes9-revert-5 | 48755968930 | TestGunicornAssumedBindIsReported |
| 6 | m1: observe reads the files of the image with the working_dir and PATH of the service | check/review-fixes9-revert-6 | 48755975415 | TestEntrypointLookupUsesTheServicePathInTheWholeConversion |
| 7 | m1: the script that is judged is looked up with the PATH of the service | check/review-fixes9-revert-7 (first cut 48755981532 failed vet, an unused import; re-cut 6a95bc7) | 48757812731 | TestEntrypointLookupUsesTheServicePathInTheWholeConversion |

The reviewer's own check branches check/review9-1, -2 and -3 (runs 48754124054, 48753693569, 48753699030) were red on the base for the same tests.

Round 10 (review of feat/review-fixes9 cf478e4). Each revert branch is cut from the code head 660eaf8 with one change taken out and the tests kept; the red tests were read in the ci log.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | m1: the first value of a variable given twice counts (cmd/convert.go back to the last value) | check/review-fixes10-revert-1 | 48766017402 | TestGunicornAssumedBindIsReported, TestGunicornDuplicatedVariableFirstValueCounts |
| 2 | m2: a read setting bound by an import is named (singleproc.go) | check/review-fixes10-revert-2 | 48766022090 | TestGunicornConfReadSettingBoundByImportIsNamed |

Not run: the 127.0.0.1 to 0.0.0.0 widening of the gunicorn command is covered by unit tests only, and the row gunicorn-noport is an expected reference failure (the plain docker baseline cannot be reached on a loopback-only default); the widening is a choice the user must confirm.

Round 11 (candidates of the start modes, feat/start-modes-5). Each revert branch is cut from the code head with one change taken out and the tests kept; the red tests were read in the ci log. Heads: the branches 1 to 4 were cut from fe66692, branch 5 from 8169ef8.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | python is an interpreter whose script can have a row (cmd/convert.go interpreterName) | check/start-modes5-revert-1 | 48774960893 | TestStartModeReplacesEntrypointsAndRewritesOptions: celery_worker_run_by_python_gets_the_solo_pool, celery_worker_with_a_pool_of_its_own_is_rewritten_to_solo, celery_worker_with_an_option_the_row_does_not_know_is_withheld |
| 2 | puma carries -C and --config (hints/hub-tables.yaml) | check/start-modes5-revert-2 | 48774965865 | TestStartModeReplacesEntrypointsAndRewritesOptions: puma_with_a_configuration_file_keeps_it_and_gets_-w_0, puma_with_the_long_form_of_the_configuration_file |
| 3 | the row celery | check/start-modes5-revert-3 | 48774970704 (first cut; the later commit of the branch only changes the plan of the acceptance run, 48775078861, which is the measurement of celery-prefork without the row, 0 of 5) | the same three celery subtests |
| 4 | the row syncthing (the row and its two tests were removed later, because the row did not start syncthing: docs/limits.md) | check/start-modes5-revert-4 | 48774977101 | TestStartModeReplacesEntrypointsAndRewritesOptions: syncthing_the_entrypoint_script_stays_and_the_command_gets_STNORESTART, syncthing_with_an_option_the_row_does_not_know_is_withheld |
| 5 | docker_wait of scripts/acceptance.py (the row field for a slow application) | check/start-modes5-revert-5 | 48783604419 | scripts/acceptance-test.py: ImportError cannot import name docker_wait (the test test_the_docker_control_waits_120_seconds_unless_the_row_says_more cannot run without the function) |

The change of the existing test "puma with a configuration file is not rewritten" into "puma with a configuration file keeps it and gets -w 0" is the test of revert 2. The measurement rows of the run are in docs/acceptance.md (section Start modes, candidates of round 11). Not covered by a test that runs the program: the fixtures themselves (they are measured by the acceptance runs).

Round 12 (review of feat/start-modes-5 d54fa57, fixes in feat/review-fixes11). Each revert branch is cut from the code head with one change taken out and the tests kept; the red tests are read in the ci log (the head of the code is 0cb6088).

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | M1: CELERY_WORKER_* of the environment withholds the celery row (cmd/convert.go) | check/review-fixes11-revert-1 | 48790547537 | TestCeleryBeatFromTheEnvironmentIsNamed, TestCeleryEnvironmentVariablesOfTheRowAreNamedWithoutTheirValue |
| 2 | m1: the celery row rewrites only the subcommand worker (subcommand: worker in hints/hub-tables.yaml) | check/review-fixes11-revert-2 | 48790553759 | TestCeleryMultiIsNotRewritten, TestCeleryAndPumaRowsCarrySubcommandEnvAndNotes |
| 3 | n2: the advice of gofork says what was tried for syncthing (internal/diagnose) | check/review-fixes11-revert-3 | 48790559506 | TestGoForkAdviceSaysWhatWasTriedForSyncthing |
| 4 | n3: run_row passes wait=docker_wait(row) (scripts/acceptance.py) | check/review-fixes11-revert-4 | 48790565448 | test_run_row_gives_the_docker_control_the_wait_of_the_row (reads the source of run_row; the wiring is not run) |
| 5 | n5: puma -C and --config notes in the report (hints/hub-tables.yaml) | check/review-fixes11-revert-5 | 48790572266 | TestPumaConfigurationFileIsSaidNotToBeRead, TestCeleryAndPumaRowsCarrySubcommandEnvAndNotes |

The hub unit test TestRewriteSubcommandEnvAndNotes tests the mechanism and stays green in reverts 1, 2 and 5 (they take out table rows or the call, not the mechanism). n1 (job count) and n4 (the push trigger of acceptance.yml, a branch check/start-modes5-revert-zz at 0cb6088 started ci, integration and top30 but no acceptance run) are not covered by a test.

Round 13 (review of feat/review-fixes11 11437e9, fixes in feat/review-fixes12). Each revert branch is cut from the code head 31dfbd8 with one change taken out and the tests kept; the red tests are read in the ci log.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | m1: the word of a command line that is not the subcommand is not told (internal/hub/rewrite.go) | check/review-fixes12-revert-1 | 48795054225 | TestSubcommandWordIsNotTold, TestRewriteSubcommandEnvAndNotes |
| 2 | n1: own withheld texts for environment and subcommand (trace.WithheldEnv, trace.WithheldSubcommand, cmd/convert.go) | check/review-fixes12-revert-2 | 48795060341 | TestCeleryEnvironmentVariablesOfTheRowAreNamedWithoutTheirValue, TestSubcommandWordIsNotTold |
| 3 | n2: the named cases check that the value alone is absent (code changed to tell the value after the name, NAME=VALUE not present) | check/review-fixes12-revert-3 | 48798349263 | TestCeleryEnvironmentVariablesOfTheRowAreNamedWithoutTheirValue |
| 4 | n3: run_row is read with ast and every docker functional_check needs wait (scripts/acceptance.py line 359 without wait) | check/review-fixes12-revert-4 | 48795074521 | test_run_row_gives_the_docker_control_the_wait_of_the_row |

The test of revert 3 is a mutation of the code, because n2 changes only the test. The wiring of wait is not run, only read from the source.

Corpus fixes (branch feat/corpus-fixes, code head 82220fd, from the findings of docs/corpus-results-v3.md). Each revert branch is cut from 82220fd with one change taken out and the tests kept (each compiles and passes vet; the ci job fails in go test); the red tests are read in the ci log. The head 82220fd has ci run 48851771822 and integration run 48851771718, both success.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | twin rule: a FROM ${ARG} or FROM alias that names an earlier stage inherits its decision (internal/twin/stages.go, root through baseIndex with the ARG values put in) | check/corpus-fixes-revert-1 | 48851793473 | TestApkInStageThatInheritsThroughAnArg, TestInheritanceThroughABuildArgument, TestInheritanceThroughAnArgAndAnAlias |
| 2 | twin rule: a FROM whose variable cannot be expanded keeps the alias stages that no COPY --from uses, and says why | check/corpus-fixes-revert-2 | 48851839211 | TestUnresolvedFromKeepsAliasStage |
| 3 | convert: the hint after a failed build of a swapped Dockerfile names the swap as a possible cause (cmd/convert.go, cmd/libctwin.go) | check/corpus-fixes-revert-3 | 48851806266 | TestLibcTwinBuildFailureHint |
| 4 | diagnose: eight new kinds in the catalog (pagefill, coreclr, jvmerror, erlchild, usermissing, openfailed, nofeatures, kernelassert) | check/corpus-fixes-revert-4 | 48851871035 | TestRulesOnCorpusV3Consoles (nine subtests), TestJVMErrorAdviceByClass, TestNginxLogAndUserAreTwoFindings, TestDotnetMemoryNeedsTheMessage |
| 5 | diagnose: configmissing reads msg="open /path: no such file or directory" (quay-web) | check/corpus-fixes-revert-5 | 48851877036 | TestRulesOnCorpusV3Consoles/configmissing/configmissing_quay.txt |
| 6 | diagnose: coreclr does not fire when "Out Of Memory" is near (dotnetmemory keeps it) | check/corpus-fixes-revert-6 | 48851884760 | TestCoreCLRDoesNotRepeatDotnetMemory, TestRulesOnRealConsoles/dotnetmemory/dotnetmemory_n9.txt, TestDotnetMemoryNeedsTheMessage |
| 7 | diagnose: the last line says console empty, only network lines, or output with no known pattern (cmd/diagnose.go) | check/corpus-fixes-revert-7 | 48851890554 | TestDiagnoseHealthyConsole, TestDiagnoseSaysWhatTheConsoleHeld |
| 8 | diagnose.Classify tells the three kinds of console apart (a version that answers output for every console) | check/corpus-fixes-revert-8 | 48851930192 | TestClassify, TestDiagnoseSaysWhatTheConsoleHeld |
| 9 | build hints for a FROM image that was not found, denied, or a placeholder (cmd/buildhint.go) | check/corpus-fixes-revert-9 | 48851905978 | TestBuildHintFromErrorsOfTheCorpus |

Controls that pass on the reverts by design: TestInheritanceThroughAnArgWithoutApkSwaps and TestUnresolvedFromLeavesBuilderSwapped (the swap stays), TestCorpusV3ConsolesWithoutFailure (a console of a program that started gives no finding). The first push (584a98c) had TestDotnetMemoryNeedsTheMessage failing in ci run 48851306865 because the old test expected no finding for a CoreCLR failure without the memory message; the test was changed to expect the coreclr finding (dc2c8a7). Revert 8 first used an unreachable return that failed go vet (run 48851897940); it was redone (66c62f5).

Round 13 of the corpus fixes (review of feat/corpus-fixes 9f82f84, fixes in feat/corpus-fixes2, code head 29fd3bd, ci run 48858890419 success). Each revert branch is cut from 29fd3bd with one change taken out and the tests kept; the red tests are read in the ci log.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | M1: openfailed only for [emerg] and the alert about the error log, never for a line with client: or request: (internal/diagnose) | check/cfix2-revert-1 | 48858916386 | TestOpenFailedIgnoresRequestErrors |
| 2 | m2: the Maven hint only for a name with @placeholder@; other bad names get the ARG and lower case hint (cmd/buildhint.go) | check/cfix2-revert-2 | 48858920908 | TestBadReferenceIsNotAlwaysMaven |
| 3 | m3: HRESULT 0x8007000E is read as out of memory (coreclr) | check/cfix2-revert-3 | 48858927791 | TestCoreCLROutOfMemoryHResult |
| 4 | m4: an undeclared variable is unset for :-, -, :+ and + (internal/twin/stages.go); TestArgForms changed to expect it | check/cfix2-revert-4 | 48858933757 | TestUndeclaredDefaultNamesAStage, TestArgForms |
| 5 | n5, n6: usermissing is a reading; jvmerror does not blame the image | check/cfix2-revert-5 | 48858939864 | TestUserMissingMeaningIsAReading, TestJVMErrorMeaningDoesNotBlameTheImage |
| 6 | n7: coreclr is skipped when dotnetmemory fired, at any distance | check/cfix2-revert-6 | 48858946061 | TestCoreCLRSkippedWhenDotnetMemoryFired (the gap of 5 lines) |

TestBadReferenceWithPlaceholderIsMaven is a control that passes on revert 2 by design. The case of the CoreLib line with the memory line 4 lines later and CoreCLR 5 lines after passes on the old code too (the old window of 4 lines before covers it); the test has a second case with CoreCLR further away, which is the red one.

Round 14 of the corpus fixes (review of feat/corpus-fixes2 38339e4, fixes in feat/corpus-fixes3). Each revert branch is cut from the code head with one change taken out and the tests kept; the red tests are read in the ci log.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | m1: BuildKit platform arguments (TARGETARCH, BUILDPLATFORM and the others) without an ARG are kept as written for every form, and the note does not ask for an ARG default (internal/twin/stages.go) | check/cfix3-revert-1 | 48863488325 | TestBuiltinPlatformArg, TestBuiltinPlatformNote |
| 2 | m2: coreclr 0x8007000E gets the memory advice and the meaning does not state the cause (internal/diagnose) | check/cfix3-revert-2 | 48863493615 | TestCoreCLRMemoryAdvice |
| 3 | m3: coreclr with Out Of Memory near gets the memory advice (the near branch) | check/cfix3-revert-3 | 48863499929 | TestCoreCLRMemoryAdvice (second case) |
| 4 | n4: the word of a default is expanded, with matched braces (internal/twin/stages.go) | check/cfix3-revert-4 | 48863505996 | TestNestedWord |
| 5 | n5: the client:/request: guard of openFailedAtStart | check/cfix3-revert-5 | 48863512343 | TestOpenFailedEmergInURI |

Non-answering rows (feat/nonanswer, corpus-nonanswer.md). Each revert branch is cut from the code head 993dbc7 with one change taken out and the tests kept (the code compiles); the red tests were read in the ci log. The head 993dbc7 is green in ci (run 48953875263) and integration (run 48953875295).

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | observe records the ports that answered (Result.AnsweredPorts) | check/nonans-revert-1 | 48953893692 | TestObserveSaysWhichPortsAnswered, TestObserveAnsweredPortsHoldAListeningPortThatIsNotExposed |
| 2 | gen says which ports answered when they are not the EXPOSE ports (note "listening") | check/nonans-revert-2 | 48953896468 | TestAnsweredPortThatIsNotTheWholeExposeIsSaid, TestAnsweredPortsSaidInThePlural, TestAnsweredPortWithoutExposeIsSaid |
| 3 | a usage text behind the tags of a logger is a usage text (pinot) | check/nonans-revert-3 | 48953899219 | TestObserveUsageBehindTheTagsOfALogger |
| 4 | the warning and the report show the first line and the last two lines of the log of a stopped container (LogDigest); TestObserveStoppedEarlyIsReported and TestStoppedEarlyIsReported changed to expect it | check/nonans-revert-4 | 48953902142 | TestLogDigestKeepsTheEndOfALongLog, TestObserveStoppedEarlyIsReported, TestStoppedEarlyIsReported |
| 5 | diagnose: advice for a JVM exception that names a startup timeout (GreenMail, wildfly-quickstart-mail) | check/nonans-revert-5 | 48953905024 | TestGreenMailStartupTimeoutIsNamed |

Guard tests that pass on the reverts by design: TestObserveNoPortAnsweredLeavesNoAnsweredPorts, TestAnsweredPortsThatAgreeWithExposeAreNotSaid, TestObserveLoggedUsageNeedsACapitalAndAWord, TestLogDigestOfAShortLogIsAllOfIt, TestOtherIllegalStateExceptionKeepsTheGenericAdvice (they check that nothing else changed). Revert 2 leaves the observe tests of revert 1 green and the reverse.

Round 17 (review of feat/nonanswer 073e553, fixes in feat/nonanswer2, code head d1e1382, ci run 48960034941 and integration run 48960034903 success). Each revert branch is cut from d1e1382 with one change taken out (or, for 7 to 11, one guard mutated) and the tests kept; the code compiles; the red tests were read in the ci log. The tests of the reviewer (branch check/review17-1, ci 48959003011) are adopted without the Review17 prefix.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | LogDigest drops the lines of a stack and keeps the lines that name a cause (m1) | check/nonans2-revert-1 | 48960417709 | TestStoppedLogKeepsTheExceptionHeader, TestLogDigestOfCorpusLogs/couchdb-335, TestLogDigestDropsFramesAndKeepsTheCauses, TestLogDigestKeepsTheFirstAndLastOfManyCauses |
| 2 | the marker "(N lines not shown)" instead of "..." (n6) | check/nonans2-revert-2 | 48960420213 | TestLogDigestKeepsTheEndOfALongLog, TestLogDigestOfCorpusLogs (couchdb-335, nginx-unprivileged-debian, pinot, quay-web), TestLogDigestDropsFramesAndKeepsTheCauses, TestLogDigestKeepsTheFirstAndLastOfManyCauses, TestObserveStoppedEarlyIsReported, TestStoppedEarlyIsReported |
| 3 | a logged "Usage: " needs a word that looks like a command (m2) | check/nonans2-revert-3 | 48960422655 | TestLoggedMetricIsNotAUsageText |
| 4 | diagnose says the network was up only after an IPv4 "assigned" line (m3) | check/nonans2-revert-4 | 48960425715 | TestStartupTimeoutWithoutAddressDoesNotClaimTheNetwork |
| 5 | observe records NotAskedPorts (n5) | check/nonans2-revert-5 | 48960429295 | TestObservePortsNotAskedBeforeTheDeadlineAreNotSilent |
| 6 | gen does not say that a port not asked did not answer (n5) | check/nonans2-revert-6 | 48960431493 | TestPortsNotAskedAreNotSaidToHaveNotAnswered |

Mutation checks of guard tests (the guard is changed, the tests are kept): 7 removes slices.Equal from answeredPortsNote (red TestAnsweredPortsThatAgreeWithExposeAreNotSaid, run 48960434752); 8 makes Result.AnsweredPorts hold the refused ports (red TestObserveNoPortAnsweredLeavesNoAnsweredPorts and TestObserveSaysWhichPortsAnswered, run 48960437556); 9 makes loggedUsageLine case insensitive (red TestObserveLoggedUsageNeedsACapitalAndAWord, run 48960439686; for this the test got the case "usage: disk is fine", since the check of the command alone no longer told a small u apart); 10 stops skipping empty lines in LogDigest (red TestLogDigestOfAShortLogIsAllOfIt and the other digest tests, run 48960442910); 11 removes the startup timeout condition of the diagnose advice (red TestOtherIllegalStateExceptionKeepsTheGenericAdvice, run 48960444970). A threshold of 3 lines in LogDigest was first written down here as not testable: that was wrong, a threshold of 4 changes the output for "a\nb\nc\nd" (a | (1 line not shown) | c | d against a | b | c | d); round 18 adds TestLogDigestThresholdIsThreeLines and mutates it. TestLogDigestOfAShortLogIsAllOfIt guards the skipping of empty lines.

Round 18 (review of feat/nonanswer2 c360b75, fixes in feat/nonanswer3, code head e89a151, ci run 48976766402 and integration run 48976766310 success). Each revert branch is cut from e89a151 with one change taken out (or, for 11, one guard mutated) and the tests kept; the code compiles (revert 7 first did not: a declared and unused variable, run 48976806672, redone); the red tests were read in the ci log. The tests of the reviewer (branch check/review18-1, ci 48976288801) are adopted without the Review18 prefix; the others of this round are new.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | the frames of a stack are removed before the log is cut to 1 KiB (M1) | check/nonans3-revert-1 | 48976787708 | TestExceptionHeaderSurvivesALongStack |
| 2 | a port refused in an earlier round is not put in NotAskedPorts (m1) | check/nonans3-revert-2 | 48976791217 | TestRefusedPortIsNotNotAsked |
| 3 | a probe cut short by the end of the observation is not asked, not refused (m1) | check/nonans3-revert-3 | 48976794007 | TestProbeEndedByTheDeadlineIsNotAsked |
| 4 | a logged usage needs a placeholder, an option or two plain words (m2) | check/nonans3-revert-4 | 48976796916 | TestLoggedMetricWithAWordIsNotAUsageText |
| 5 | more cause words in causeLine (m3) | check/nonans3-revert-5 | 48976800565 | TestDigestKeepsCausesWithoutTheListedWords (postgres-initdb, cannot-open-second-line, segfault, python-traceback, permission-denied, gcc-style-failed) |
| 6 | stackFrameLine does not take "at least ..." for a frame (m3) | check/nonans3-revert-6 | 48976803410 | TestDigestKeepsCausesWithoutTheListedWords/at-least-message, TestStackFrameLine |
| 7 | the line after "Description:" is kept (m3) | check/nonans3-revert-7 | 48978475053 | TestDigestKeepsCausesWithoutTheListedWords/spring-boot-failure-analysis |
| 8 | the digest is shortened to 1 KiB and keeps the cause line (m3) | check/nonans3-revert-8 | 48976810178 | TestLogDigestIsShortenedAndKeepsTheCause |
| 9 | a log of frames only is not a marker alone (M1) | check/nonans3-revert-9 | 48976813174 | TestLogDigestOfFramesOnlyIsNotAMarker |
| 10 | gen says "(the time of the observation was up)" only (n1) | check/nonans3-revert-10 | 48976815833 | TestPortsNotAskedAreNotSaidToHaveNotAnswered |
| 11 | mutation: the digest threshold is 4 lines, not 3 (n2) | check/nonans3-revert-11 | 48976819191 | TestLogDigestThresholdIsThreeLines, TestObserveStoppedEarlyIsReported, TestStoppedEarlyIsReported |

n3 (the three tini lines verbatim in TestLogDigestOfCorpusLogs/couchdb-335) and n4 (devfile-springboot port in docs/corpus-nonanswer.md) change test data and text only: no revert. For n4 the artifact of run 48882784184 (id 16572064899) was read in round 19: warnings.txt:3, report.txt:13 and convert.stderr:5 hold port 37253; the value 37789 written in round 18 was wrong and is corrected in docs/corpus-nonanswer.md.

Round 19 (review of feat/nonanswer3 47096de, fixes in feat/nonanswer4). The reviewer tests are on check/review19-1 (ci 48981480897) and check/review19-2; they are adopted without the Review19 prefix (TestReview19LoggedMetricIsNotAUsageText is TestLoggedMetricWithUsedAndMaxIsNotAUsageText, the name TestLoggedMetricIsNotAUsageText being taken). Design of the round: the digest is a superset of what the first version showed (the first three lines of the last KiB of the log, after redaction and cleaning); on top of them it shows the last two lines, the cause lines and the line after the last "Description:", and only these are shortened when the digest passes 2 KiB. The log that is kept (StoppedLog) is at most 2 KiB: the last KiB as it is, and before it the lines without the frames that are unambiguous (JVM, Node, Go, Ruby). Each revert branch is cut from 4dbae93 (the code of the head, tests of the round) with one change taken out and the tests kept; it compiles; the red tests were read in the ci log. Tests that were red on the first run of a branch and were then changed (the Ruby test has 30 frames, because with 20 the whole log fitted in the kept log and the test was green on revert 6; the test of many "Description:" fills the kept log, because with 68 it was green on revert 1 and 7) were run again on the branches that need them (1, 6, 7, 8). The integration workflow was cancelled on the revert branches.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | the digest of the superset design, frames only when unambiguous, the kept log of 2 KiB (M2, m1, m2, n1) | check/nonans4-revert-1 | 48985740478 | TestLogDigestKeepsTheEndOfALongLog, TestLogDigestOfCorpusLogs (couchdb-335, quay-web, nginx-unprivileged-debian, pinot), TestLogDigestKeepsTheFirstAndLastOfManyCauses, TestLogDigestThresholdIsThreeLines, TestObserveStoppedEarlyIsReported, TestObserveStoppedLogIsTheLastKiB, TestObserveStoppedLogIsCutAtAWholeLine, TestObserveStoppedLogDropsABrokenCharacter, TestAtMessageWithParenthesisIsKept, TestLowercaseNoSuchFileIsKept, TestLowercaseCausesAreCauseLines, TestGoPanicHeaderSurvives, TestRubyBacktraceHeaderSurvives, TestNodeAnonymousFrame, TestDigestShowsTheFirstThreeLinesOfTheLastKiB, TestStoppedLogKeepsTheLastKiBAsItIs, TestDigestOfManyDescriptionsStaysWithinTheCap, and in gen TestStoppedEarlyIsReported, TestStoppedLogLowercaseCause |
| 2 | watch warns of the ports not asked when no port answered (M1, observe) | check/nonans4-revert-2 | 48984101069 | TestPortCutShortIsNotSilent |
| 3 | gen says the ports not asked when no port answered (M1, gen) | check/nonans4-revert-3 | 48984104300 | TestNotAskedPortWithoutAnswerIsSaid |
| 4 | the lower case texts of Go and of the shell in causeLine (M2) | check/nonans4-revert-4 | 48984107484 | TestLowercaseCausesAreCauseLines |
| 5 | the frame shapes of stackFrameLine (m1, n2) | check/nonans4-revert-5 | 48984110638 | TestAtMessageWithParenthesisIsKept, TestNodeAnonymousFrame |
| 6 | the Go and Ruby frames (m2) | check/nonans4-revert-6 | 48986818326 | TestGoPanicHeaderSurvives, TestRubyBacktraceHeaderSurvives, TestNodeAnonymousFrame |
| 7 | mutation: every "Description:" adds a cause line, not only the last (n1) | check/nonans4-revert-7 | 48985743821 | TestDigestOfManyDescriptionsStaysWithinTheCap |
| 8 | mutation: the frames are removed from the last KiB of the kept log too | check/nonans4-revert-8 | 48986822191 | TestStoppedLogKeepsTheLastKiBAsItIs |

Not red on a revert, and why: TestLowercaseNoSuchFileIsKept and TestStoppedLogLowercaseCause (gen) are green on revert 4 because the four-line log of the reviewer shows its cause as the second of the first three lines, whatever words it is written in: that is the design of the round, and TestLowercaseCausesAreCauseLines guards the words. TestLoggedMetricWithUsedAndMaxIsNotAUsageText is green on the base (the reviewer's probe passes there as well); it is kept as a regression test and is not claimed to guard a change of this round. m3 and n3 change text and comments only: no revert. For m3 the artifact of run 48882784184 (id 16572064899) was downloaded and read: port 37253.

Round 20 (review of feat/nonanswer4 9c016ad, fixes in feat/nonanswer5, code head b8ade98, ci run 48989629120). The reviewer tests are on check/review20-1 (ci 48988916473) and are adopted without the Review20 prefix (TestAtMessageWithPathIsKept, TestGoTrimpathPanicHeaderSurvives). Design: the first three lines of the last KiB are never masked as frames, so that the first three lines of the last KiB are in the digest again (the property of TestDigestSupersetRandomized; tested, not proven); the Node frame with a parenthesis needs file:line:col inside it; a Go frame is a file with or without a leading slash (-trimpath) after "goroutine N [state]:" or "goroutine N gp=... m=... mp=... [state]:". The report holds the log of a stop once (the item of the observation; the warning of the stop is skipped in gen, its usage note kept). The advice "raise --seconds" is said only for ports of EXPOSE. Each revert branch is cut from b8ade98 with one change taken out and the tests kept; it compiles; the red tests were read in the ci log. The integration and top30 runs of the check branches were cancelled.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | the head lines are not masked (M1) | check/nonans5-revert-1 | 48989865296 | TestDigestKeepsTheFirstThreeLinesVerbatim (ruby-in-head and others), TestLogDigestDropsFramesAndKeepsTheCauses |
| 2 | the Node frame needs file:line:col in the parenthesis (M1) | check/nonans5-revert-2 | 48989868758 | TestStackFrameLineNeedsLineAndColumn |
| 3 | Go frames without a leading slash (m1) | check/nonans5-revert-3 | 48989872105 | TestGoTrimpathPanicHeaderSurvives, TestGoroutineHeaderWithGpAndMp |
| 4 | the goroutine header with gp, m and mp (n1) | check/nonans5-revert-4 | 48989875444 | TestGoroutineHeaderWithGpAndMp |
| 5 | gen shows the log of a stop once (m3) | check/nonans5-revert-5 | 48989879097 | TestStoppedLogIsInTheReportOnce |
| 6 | observe: "raise --seconds" only for a port of EXPOSE (n2) | check/nonans5-revert-6 | 48989882049 | TestPortNotInExposeCutShortHasNoAdvice |
| 7 | gen: "raise --seconds" only for a port of EXPOSE (n2) | check/nonans5-revert-7 | 48989885531 | TestNotAskedPortOutsideExposeHasNoAdvice |
| 8 | mutation: looksLikeCommand without the rule of the second word (n3) | check/nonans5-revert-8 | 48989889345 | TestLoggedMetricWithUsedAndMaxIsNotAUsageText, TestLoggedMetricIsNotAUsageText |
| 9 | revert 1 and 2 together | check/nonans5-revert-9 | 48990204368 | TestAtMessageWithPathIsKept, TestDigestKeepsTheFirstThreeLinesVerbatim, TestLogDigestDropsFramesAndKeepsTheCauses, TestStackFrameLineNeedsLineAndColumn |

n3: TestLoggedMetricWithUsedAndMaxIsNotAUsageText was green on the base because it guards no change of a round; it is kept, and it is now red on a mutation (revert 8: the second word of "Usage: used 312MB, max 512MB" and "Usage: entries 1200, size 45 MB" is a number, which is what tells these from a command). TestAtMessageWithPathIsKept is green on reverts 1 and 2 taken alone, because each change is enough to keep the message (the head is not masked, and the pattern no longer takes the message for a frame); it is red when both are reverted (revert 9). The tests of the round that moved: TestLogDigestDropsFramesAndKeepsTheCauses and TestGoPanicHeaderSurvives had expected a frame among the first three lines to be dropped; that was the loss of the cause that the round fixes, and they now expect the line as it is. m2 (mosquitto-alpine row of docs/corpus-nonanswer.md) changes text only: the artifact corpus-mosquitto-alpine of run 48882784184 was downloaded and read (warnings.txt:1 and report.txt:12 hold port 34283 refused; port 1883 is in no warning or note, so it was asked and answered: read from the absence).

Round 21 (review of feat/nonanswer5 c55af3b, fixes in feat/nonanswer6, code head e86c8bc, ci run 49007308076). The reviewer tests are on check/review21-1, check/review21-2 and check/review21-3 and are adopted without the Review21 prefix (internal/gen/nonanswer6_test.go and internal/observe/nonanswer6_test.go; TestDigestSupersetRandomized keeps seed 21 and 400 logs). Design: observe gives the stop as data (Result.StopWarning, StopStatus, StoppedUsage) and gen leaves out exactly the warning equal to StopWarning, so the warnings of cmd/hub.go that begin with the same words stay, and the reason of an unknown status stays in the item; the usage note has one name (observe.UsageNote); StoppedLog is trimmed after the control characters are removed, and keptLog never returns a blank text for a log that is not blank; the ports that were not asked are said in the report of gen only (observe has no warning for them), and gen names a listening port that is not in EXPOSE when another port answered and gives the advice "raise --seconds" for a port of EXPOSE, expose: or ports: of the compose file. Docs: the claims "always in it", "never lost" and "strict superset" are now the property that the randomized test checks, said as tested, not proven. Each revert branch is cut from e86c8bc with one change taken out and the tests kept; it compiles; the red tests were read in the ci log. The integration and top30 runs of the check branches were cancelled.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | gen leaves out exactly the warning StopWarning, not by its first words (M1) | check/nonans6-revert-1 | 49007627955 | TestHubStopWarningsAreKept |
| 2 | StoppedLog is trimmed after Clean (M2) | check/nonans6-revert-2 | 49007631036 | TestDigestSupersetRandomized, TestTrailingWhitespaceAfterCleanKeepsTheHead |
| 3 | keptLog keeps the tail when only blanks would be left (M2) | check/nonans6-revert-3 | 49007634579 | TestKeptLogOfOneLongLineIsNotBlank |
| 4 | observe has no warning for a port that was not asked (m2) | check/nonans6-revert-4 | 49007637753 | TestPortCutShortIsNotSilent, TestPortNotInExposeCutShortHasNoAdvice |
| 5 | gen names a listening port that is not in EXPOSE when another answered (m3) | check/nonans6-revert-5 | 49007641658 | TestUnaskedPortIsNotSilentWhenAnotherAnswered, TestUnaskedComposePortGetsTheAdvice, TestUnaskedPortNoteWhenAnsweredEqualsExpose |
| 6 | the advice for an EXPOSE port not asked when another answered (m4) | check/nonans6-revert-6 | 49007644686 | TestUnaskedExposedPortGetsTheAdviceWhenAnotherAnswered, TestPortsNotAskedAreNotSaidToHaveNotAnswered |
| 7 | the ports of the compose file count for the advice (m4) | check/nonans6-revert-7 | 49007647991 | TestUnaskedComposePortGetsTheAdvice |
| 8 | the item of the stop says StopStatus (the reason of an unknown status) (m1) | check/nonans6-revert-8 | 49007651700 | TestUnknownStatusReasonIsKept |
| 9 | Result.StopWarning is set | check/nonans6-revert-9 | 49007654991 | TestObserveStoppedEarlyIsReported |

Not red on a revert: TestNotAskedPortIsSaidOnce (gen) guards that the report says a port that was not asked once; since observe no longer warns, it passes without a change in gen, and the revert that would make it red is revert 4 (observe warning back) only with a warning injected, which the test no longer does; the tests of revert 4 hold that half. TestStoppedLogIsInTheReportOnce stays green on revert 1 because the stop warning it builds equals StopWarning and begins with the old words as well. n2 and n3 (docs/corpus-nonanswer.md: mosquitto-alpine row with commit 5aa3715, "accepted a TCP connection", haproxy-alpine in the group of rows whose report shows why) and the wording of m5 change text only: no revert. The test TestPortsNotAskedAreNotSaidToHaveNotAnswered moved: it expected no advice for an EXPOSE port that was not asked while another answered, which is the case that m4 changes.

Round 22 (review of feat/nonanswer6 0995147, fixes in feat/nonanswer7, code head 75ec24d, ci run 49010690453, integration 49010690569). The reviewer tests are on check/review22-1 (ci 49009903686) and are adopted without the Review22 prefix (internal/observe/nonanswer7_test.go and internal/gen/nonanswer7_test.go). Design: noteStopped measures the head of the digest once, on the whole cleaned and trimmed output (HeadBytes, Result.StoppedHeadBytes: the size of the end of StoppedLog that holds the first three lines of the last KiB of the original), and LogDigest(log, headBytes) reads the head there, never from the length of StoppedLog; keptLog trims every return; the advice "raise --seconds" is given per port (only the ports that qualify, named when not all do), a udp entry of ports: and expose: does not qualify, a range a-b is matched; the note says that a probe, a client or a published port "finds nothing" only for the ports that were asked and did not answer, and names them. The keptLog branch for a rest of blanks only stays as a guard for direct callers (noteStopped trims first). Each revert branch is cut from 75ec24d with one change taken out and the tests kept; it compiles; the red tests were read in the ci log. The integration and top30 runs of the check branches were cancelled.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | LogDigest reads the head from StoppedHeadBytes, not from the length of the log (M1) | check/nonans7-revert-1 | 49011044486 | TestLongLineEndingAtTheKiBKeepsTheHead, TestFramesBeforeTheKiBKeepTheHead |
| 2 | keptLog trims every return (m2) | check/nonans7-revert-2 | 49011048040 | TestStoppedLogIsTrimmed, TestKeptLogProperties, TestKeptLogOfOneLongLineIsNotBlank |
| 3 | a udp entry of ports: does not get the advice (m3) | check/nonans7-revert-3 | 49011050914 | TestUdpComposePortGetsNoTCPAdvice |
| 4 | a range a-b of ports: and expose: is matched (m4) | check/nonans7-revert-4 | 49011054782 | TestRangeComposePortGetsTheAdvice |
| 5 | "finds nothing" only for the silent ports, named (m5) | check/nonans7-revert-5 | 49011058052 | TestNotAskedPortIsNotSaidToFindNothing, TestSilentPortIsNamedAsFindingNothing |
| 6 | Result.StopStatus and Result.StoppedUsage are set (m6) | check/nonans7-revert-6 | 49011061218 | TestResultCarriesStoppedUsage, TestUnknownStatusIsData, TestObserveStoppedEarlyIsReported |
| 7 | the advice is per port when nothing answered (n9) | check/nonans7-revert-7 | 49011064550 | TestAdviceIsPerPortWhenNothingAnswered, TestNotAskedPortOutsideExposeHasNoAdvice |

Not red on a revert: TestHeadBoundaries (the table of outputs of 1023 to 2049 bytes with a line boundary at, before and after the cut) is green on revert 1: the old derivation from the length gives the same head for those shapes; the shapes that break it are the two tests of revert 1. The table guards the new code (StoppedHeadBytes equals HeadBytes of the output, the head read there is the first version's). TestDigestSupersetMoreSeeds is green on revert 1 too. n8 (the comment of the blank branch of keptLog) is a comment, with no test.

Round 23 (review of feat/nonanswer7 7bac78b, fixes in feat/nonanswer8, code head 0633769). The reviewer tests are on check/review23-1 (ci 49012671705, green on 7bac78b) and are adopted without the Review23 prefix (internal/observe/nonanswer8_test.go: TestHeadOracleBoundaries, TestHeadOracleCorpus, TestHeadOracleThroughObserve, TestZeroHeadBytes; internal/gen/nonanswer8_test.go: TestPortForms). The grid of the reviewer (about 505000 texts) took 98 s in CI (the package went from 11 s to 91 s); the adopted grid has about 73000 texts and the package takes 21 s (+10 s): totals within 3 (not 6) bytes of the cuts of 1, 2 and 3 KiB, 2 phases of the fill (not 4), and the two newlines varied one against the other absent or at its cut (not the 8 x 8 product); every offset within 3 bytes of each cut and every fill is still there. check/review23-2 (the code of check/nonans7-revert-1 with the oracle, run 49013128164) is red in TestLongLineEndingAtTheKiBKeepsTheHead, TestFramesBeforeTheKiBKeepTheHead, TestReview23HeadOracleBoundaries (98 s), TestReview23HeadOracleCorpus and TestReview23HeadOracleThroughObserve. Fixes: TestHeadBoundaries now also runs the two shapes that break the derivation from the length of the log (kibShapes), so it is red on revert 1; TestDigestSupersetMoreSeeds is dropped (it could not go red); checkDigest requires the three head lines as consecutive items of the digest (containsItems, tested by TestContainsItems) and of the warning; the comments of LogDigest, of answeredPortsNote and of TestHeadBoundaries and item 3 of docs/corpus-nonanswer.md say what the tests check (TestKeptLogProperties does not call LogDigest); LogDigest says that log must be trimmed; the gap "a compose port never seen listening and not in EXPOSE gets no remark" is in docs/limits.md. No behaviour of the tool changed. Each revert branch is cut from da7d18a (or 0633769 for 6) with one change taken out and the tests kept; it compiles; the red tests were read in the ci log. The integration and top30 runs of the check branches were cancelled.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | LogDigest reads the head from StoppedHeadBytes (round 22 M1; the code of nonans7-revert-1) | check/nonans8-revert-1 | 49013469230 | TestHeadBoundaries, TestLongLineEndingAtTheKiBKeepsTheHead, TestFramesBeforeTheKiBKeepTheHead, TestHeadOracleBoundaries, TestHeadOracleCorpus, TestHeadOracleThroughObserve |
| 2 | a udp entry of ports: gets no advice (round 22 m3; the code of nonans7-revert-3) | check/nonans8-revert-2 | 49013474087 | TestPortForms, TestUdpComposePortGetsNoTCPAdvice |
| 3 | a range a-b is matched (round 22 m4; the code of nonans7-revert-4) | check/nonans8-revert-3 | 49013478433 | TestPortForms, TestRangeComposePortGetsTheAdvice |
| 4 | a marker "(0 lines not shown)" put between the head lines (mutation of LogDigest) | check/nonans8-revert-4 | 49013484029 | TestDigestSupersetRandomized, TestHeadBoundaries, the two shape tests, the three oracle tests, TestLogDigest* and others |
| 5 | the same mutation with the tests of 7bac78b (no oracle, old checkDigest) | check/nonans8-revert-5 | 49013489879 | TestLogDigestKeepsTheEndOfALongLog, TestLogDigestOfAShortLogIsAllOfIt and the other exact-text TestLogDigest*, TestObserveStoppedEarlyIsReported |
| 6 | containsItems is strings.Contains (m3) | check/nonans8-revert-6 | 49013814010 | TestContainsItems |

Rows 4 and 5 do not separate the strictness of checkDigest: the exact-text tests of LogDigest are red on that mutation with the old checkDigest too, so m3 is shown by TestContainsItems only (row 6), not by a mutation of the digest that the old Contains check lets pass.

Image interpolation (branch feat/compose-image-interp, code head 9b1619d (feat/compose-image-interp2), ci run 48953724306 and integration run 48953724354 success; from the compose rows ditto-compose and apisix-compose of docs/corpus-results-v4.md). Each revert branch is cut from the code head with one change taken out and the tests kept; the red tests are read in the ci log.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | the variables of image: are expanded (cmd/buildinterp.go interpolateImages, called in cmd/convert.go) | check/cimg-revert-1 | 48952354018 (on the tests of 9407bc5; the tests of this branch also fail on check/cimg2-revert-4, 48953744524) | TestImageDefaultIsExpanded, TestImageEnvironmentWinsOverDotEnv, TestImageDotEnvEntrySeesEarlierEntry, TestImageOtherForms, TestImageRequiredVariableFailsWithMessage, TestImageUnsetVariableIsNamed, TestImageUnsetMessageHidesSetValues, TestImageUnsetVariableValidNameIsWarned |
| 2 | a variable of image: that is not set and has no default is named, with how to give it, when the name is left unreadable (imageUnset, imageUnsetError, badImageRef) | check/cimg-revert-2 | 48952356864 (on the tests of 9407bc5) | TestImageUnsetVariableIsNamed, TestImageUnsetMessageHidesSetValues |
| 3 | an unset image variable stops only a service that is converted, not one with profiles, outside --service or with 0 replicas (cmd/buildinterp.go interpolateImages no longer returns the error; cmd/convert.go) | check/cimg2-revert-1 | 48953727590 | TestUnsetImageOfProfileServiceDoesNotStop, TestUnsetImageOfUnselectedServiceDoesNotStop |
| 4 | badImageRef follows the reference grammar (leading / : @ . -, //, tag start) | check/cimg2-revert-2 | 48953738915 | TestUnsetLeavesBadRefStops (${REGISTRY}/apisix:3.9, myreg.io/${ORG}/app:1, nginx:${TAG}-alpine) |
| 5 | a converted service whose image is only unset variables stops with the message (cmd/convert.go) | check/cimg2-revert-3 | 48953741643 | TestUnsetImageOfConvertedServiceStops |
| 6 | the image is expanded and the expanded name is printed (interpolateImages off) | check/cimg2-revert-4 | 48953744524 | TestExpandedImageNameIsPrinted, TestUnsetImageOfConvertedServiceStops, TestUnsetImageOfProfileServiceDoesNotStop, TestUnsetLeavesBadRefStops and the 8 TestImage* tests of rows 1 and 2 |

TestImageUnsetVariableValidNameIsWarned passes on revert 2 by design (the warning stays; only the error for an unreadable name is taken out). The first version of TestImageUnsetMessageHidesSetValues passed on revert 1 because the name of the variable is in the "pulling" line; it now looks for the sentence "variable APISIX_DOCKER_TAG, which is not set". The tests use the fake docker; they do not run docker.

Round 16 of the image interpolation (branch feat/compose-image-interp3). Each revert branch is cut from the code head with one change taken out and the tests kept; the red tests are read in the ci log.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | m1: a tag may end in - . or _ (badImageRef checks the trailing separator only in the repository path) | check/cimg3-revert-1 | 48956005060 | TestValidTagEndingInSeparatorIsNotStopped |
| 2 | m2: an empty port (:/) stops with the not set message | check/cimg3-revert-2 | 48956008448 | TestEmptyPortStopsWithNotSet |
| 3 | n1: the expanded name is printed and compose.yaml does not hold it (interpolateImages off) | check/cimg3-revert-3 | 48956011550 (interpolateImages off: the 14 tests of the other rows fail too, and TestPortSetPasses) | TestExpandedNameNotInComposeYaml |

TestPortSetPasses is a control that passes on every revert by design.

Round JVM (branch feat/jvm-glibc, code head e5523b7, ci run 50250678144 and integration run 50250678115 success). A glibc JVM for a Java image on Alpine that has no glibc twin (docs/jvm-glibc.md). Each revert branch is cut from e5523b7 with one change taken out and the tests kept; it compiles and passes gofmt and vet; the red tests were read in the ci log. The integration and top30 runs of the check branches were cancelled.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | the image must be musl before the swap | check/jvm-revert-1 | 50251364883 | TestJvmSwapTriggerMatrix (java on glibc) |
| 2 | --no-jvm-swap turns the swap off | check/jvm-revert-2 | 50251369430 | TestJvmSwapTriggerMatrix (java on alpine, flag off) |
| 3 | --no-libc-swap turns the swap off too | check/jvm-revert-3 | 50251374855 | TestJvmSwapTriggerMatrix (java on alpine, libc flag off) |
| 4 | Major reads 1.8.0_402 as 8 | check/jvm-revert-4 | 50251379552 | TestMajor, TestJvmSwapBaseChoice |
| 5 | the JDK is chosen when the original has javac | check/jvm-revert-5 | 50251383794 | TestJvmSwapBaseChoice |
| 6 | system dirs, JAVA_HOME and the root are not copied | check/jvm-revert-6 | 50251388269 | TestCandidates, TestCandidatesUrlAndRootAreNotPaths, TestJvmSwapCamelbee, TestJvmSwapCopiedPaths, TestJvmSwapFailuresKeepTheOriginal, TestJvmSwapMuslListIsCapped, TestJvmSwapNoMuslFileNoLine |
| 7 | the user and the group of the original are created | check/jvm-revert-7 | 50251394853 | TestJvmSwapCamelbee, TestJvmSwapUser |
| 8 | WORKDIR is written in the Dockerfile | check/jvm-revert-8 | 50251400873 | TestDockerfileGolden, TestDockerfileWithoutUserOrEntrypoint, TestJvmSwapCamelbee |
| 9 | CMD is emptied when the original has neither entrypoint nor command | check/jvm-revert-9 | 50251421508 | TestDockerfileWithoutUserOrEntrypoint |
| 10 | a musl interpreter is found in a copied ELF | check/jvm-revert-10 | 50251427371 | TestJvmSwapCamelbee, TestJvmSwapMuslListIsCapped, TestMuslFile |
| 11 | a failed build keeps the original image | check/jvm-revert-11 | 50251432655 | TestJvmSwapFailuresKeepTheOriginal (build fails) |
| 12 | JAVA_HOME and JAVA_VERSION are left out of the environment | check/jvm-revert-12 | 50251437843 | TestEnvPlanCamelbee, TestJvmSwapCamelbee |
| 13 | the copied files linked to musl are said | check/jvm-revert-13 | 50251442629 | TestJvmSwapCamelbee, TestJvmSwapMuslListIsCapped, TestJvmSwapNameOfAMuslLibraryIsFlagged |
| 14 | a path that is not in the image is told from an error (docker cp) | check/jvm-revert-14 | 50251448100 | TestImageFilesNotFound |
| 15 | a base image that does not exist is detected | check/jvm-revert-15 | 50251453100 | TestJvmSwapFailuresKeepTheOriginal (tag does not exist) |
| 16 | Outermost drops the paths below another one | check/jvm-revert-16 | 50251458205 | TestOutermost |
| 17 | the flag --no-jvm-swap is parsed | check/jvm-revert-17 | 50251463557 | TestJvmSwapNoJvmSwapFlagIsParsed, TestJvmSwapTriggerMatrix |
| 18 | entries of PATH of the application are put in front of the PATH of the base | check/jvm-revert-18 | 50251468004 | TestEnvPlanPathAndLibraryPathOfTheApp |
| 19 | the shell of an Alpine user is mapped to one of the base | check/jvm-revert-19 | 50251472705 | TestResolveUser, TestJvmSwapCamelbee |
| 20 | the old JAVA_HOME named by the start is warned | check/jvm-revert-20 | 50251477844 | TestJvmSwapOldJavaHomeNamedByTheStartIsWarned |
| 21 | a path that is not in the image is not copied | check/jvm-revert-21 | 50251483037 | TestJvmSwapCamelbee, TestJvmSwapCopiedPaths |
| 22 | the report says that it is an approximation to be reviewed | check/jvm-revert-22 | 50251487859 | TestJvmSwapCamelbee |

Not red on a revert: TestJvmSwapAfterTheTwin (the image that the twin rule found is glibc; with the musl check taken out the swap is tried and stops for lack of a path, so the test stays green; the matrix row java on glibc is the one that is red on revert 1). Not tested: the second observation of a service reuses the swapped image (the reused flag of prepare in cmd/convert.go); the musl scan reads only the start of each file; the user script of the Dockerfile (userdel, groupmod) was run only in the A/B runs (docs/jvm-glibc.md), where the uid 10001 and the group did not collide with the base, not against a base that has the same uid or name.

Round JVM 2 (branch feat/jvm-glibc2, code head 8ba60e6, ci run 50266647742 and integration run 50266647832 read). Review of the JVM swap: the probe tests of the review (branch check/review-jvm-1, ci run 50259109510) were adopted without the Review prefix and every finding was fixed. Each revert branch is cut from 8ba60e6 with one change taken out and the tests kept; it compiles and passes vet; the red tests were read in the ci log. The integration and top30 runs of the check branches were cancelled.

| # | change under test | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | M1: names and values of the environment are checked in EnvPlan (a refused variable is left out and named) | check/jvm2-revert-1 | 50267094442 | TestEnvNameWithLineBreakAddsNoInstruction, TestEnvPlanNames, TestEnvPlanRefusesALineBreak, TestEnvPlanRefusesControlAndUnicodeSpaces, TestJvmSwapEnvironmentThatCannotBeWrittenIsLeftOutAndSaid |
| 2 | M1: Dockerfile refuses an env name or value of its own | check/jvm2-revert-2 | 50267099436 | TestDockerfileRefuses, TestDockerfileRefusesAnEnvNameAndValueOfItsOwn |
| 3 | M2: ENTRYPOINT [] when the original has none | check/jvm2-revert-3 | 50267104244 | TestDockerfileCmdOnlyAndNoHome, TestDockerfileWithoutUserOrEntrypoint, TestNoEntrypointClearsTheEntrypointOfTheBase |
| 4 | M3: a path that holds JAVA_HOME is excluded and blocks the swap (Excluded) | check/jvm2-revert-4 | 50267109284 | TestAncestorOfJavaHomeIsNotCopied, TestJvmSwapRefusesAnAncestorOfJavaHome |
| 5 | M4: the program of the start and the -jar/-cp targets are copied also under /usr/local and /usr/share | check/jvm2-revert-5 | 50267114898 | TestEntrypointProgramUnderUsrLocalIsNotLost (both subtests), TestJarUnderUsrShareIsCopiedAndAProgramThatIsNotInTheImageFailsTheSwap |
| 6 | M4: the swap fails when the program of the start is not among the copies | check/jvm2-revert-6 | 50267119937 | TestJarUnderUsrShareIsCopiedAndAProgramThatIsNotInTheImageFailsTheSwap |
| 7 | M5: command, entrypoint, working_dir and environment of the service (not only the image config) | check/jvm2-revert-7 | 50267125466 | TestComposeCommandThatIsJavaMakesTheServiceJava, TestPathsOfTheComposeServiceAreCopied |
| 8 | m6: the JVM is musl when the interpreter of its java file says so | check/jvm2-revert-8 | 50267132131 | TestGlibcJvmOnAlpineIsNotSwapped, TestJvmSwapTriggerMatrix (glibc java on alpine, musl found by the java file only) |
| 9 | m7: WORKDIR, USER, EXPOSE and the copy paths refuse control characters, unicode spaces and $ * ? [ ]; a WORKDIR candidate goes through the class of absPath | check/jvm2-revert-9 | 50267138476 | TestDockerfileRefusesUnsafeWords, TestWorkDirWithVerticalTabIsRefused, TestWorkDirWithACharacterOutsideTheClassIsNotACandidate, TestJvmSwapFailuresKeepTheOriginal (workdir with a vertical tab) |
| 10 | m8: the home of the user must match /[A-Za-z0-9_./-]+ | check/jvm2-revert-10 | 50267143542 | TestHomeWithShellRedirectionIsNotUsed, TestDockerfileRefusesAHomeThatTheShellReads |
| 11 | a: the report says what is not carried (truststore, HEALTHCHECK, labels, VOLUME, compose user, chown) | check/jvm2-revert-11 | 50267150859 | TestJvmSwapReportSaysWhatIsNotCarried |
| 12 | b: a derived image that was built and could not be inspected is removed | check/jvm2-revert-12 | 50267156627 | TestJvmSwapStepsThatFailKeepTheOriginalWithAWarning (inspect of the derived image), TestJvmSwapInterruptedAtEachStep (inspect), TestJvmSwapDerivedImageThatCannotBeRemovedIsSaid |
| 13 | d: the wording of the twin (lookup failed, none found, stage kept) | check/jvm2-revert-13 | 50267163328 | TestJvmSwapTwinWording (the lookup failed, the twin does not exist), TestJvmSwapTwinWordingOfAKeptStageAndOfTheLookupThatFailed |
| 14 | e: Alpine openjdk without JAVA_HOME is read in /usr/lib/jvm/default-jvm | check/jvm2-revert-14 | 50267168492 | TestJvmSwapOpenjdkPackageOfAlpineWithoutJavaHome, TestComposeCommandThatIsJavaMakesTheServiceJava |
| 15 | f: COPY --from names a private tag made from the image ID | check/jvm2-revert-15 | 50267173694 | TestJvmSwapCamelbee, TestJvmSwapCopiedPaths, TestJvmSwapCopiesFromAPrivateTagOfTheImageID, TestJvmSwapTagFailureKeepsTheOriginal, TestJvmSwapInterruptedAtEachStep (tag) |
| 16 | a/g: the VOLUME paths of the original are put on the configuration of the derived image | check/jvm2-revert-16 | 50267180274 | TestJvmSwapKeepsTheVolumesOfTheOriginalForTheNotes, TestJvmSwapSecondObservationReusesTheSwappedImage |
| 17 | g: the second observation puts the VOLUME paths back on the reused swapped image | check/jvm2-revert-17 | 50267185246 | TestJvmSwapSecondObservationReusesTheSwappedImage |
| 18 | h: the note says that the base tag is floating | check/jvm2-revert-18 | 50267190447 | TestJvmSwapReportSaysWhatIsNotCarried |
| 19 | c: the temporary directory and the Dockerfile of the swap are made through the seams that the tests replace | check/jvm2-revert-19 | 50267195807 | TestJvmSwapStepsThatFailKeepTheOriginalWithAWarning (Dockerfile, temporary directory) |
| 20 | c (mutation: the failure paths say nothing and ignore an interruption) | check/jvm2-revert-20 | 50267202039 | TestJvmSwapInterruptedAtEachStep (alpine-release, javac, java file, passwd, program, release, tag, walk), TestJvmSwapStepsThatFailKeepTheOriginalWithAWarning (read of /etc/alpine-release, read of the java file) |
| 21 | M3: a path that holds JAVA_HOME blocks the swap in the command (Blocks) | check/jvm2-revert-21 | 50267207781 | TestJvmSwapRefusesAnAncestorOfJavaHome |
| 22 | M1: the refused variables are named in the report | check/jvm2-revert-22 | 50267212498 | TestJvmSwapEnvironmentThatCannotBeWrittenIsLeftOutAndSaid |
| 23 | f: a failed tag stops the swap | check/jvm2-revert-23 | 50267219327 | TestJvmSwapTagFailureKeepsTheOriginal, TestJvmSwapInterruptedAtEachStep (tag) |

Not red on a revert by design: the tests of the failure paths of code that did not change in this round (the read of /etc/passwd and /etc/group, the look for the program, the walk, the build fail with a warning) pass on the base too; they are green on the head and the interruption half of them is red on revert 20, which takes out the warning and the interruption check of the failure paths. TestEnvPlanEscapes and the golden Dockerfile of the camelbee image changed only in the name after --from (revert 15). The user script of the derived Dockerfile (userdel, groupmod) was run only in the A/B runs.

Round JVM 3 (branch feat/jvm-glibc3, code head 986eafe, ci run 50275206613 and integration run 50275206575, both read: the integration log has TestJvmUserScriptOnTheBase with id uid=10001(app) gid=1000(app) on eclipse-temurin:21-jre, and TestJvmEnvAndStartOnTheBase passing). Review of the JVM swap, second review: the probe tests of the review (branch check/review-jvm-2, ci run 50273275234, 7 red probes) were adopted without the Review prefix (cmd/jvmswap_round3_test.go, cmd/jvmswap_integration_test.go) and every finding was fixed. Each revert branch is cut from 986eafe with one change taken out and the tests kept; it compiles and passes gofmt and vet, the red tests are failures of go test read in the ci log. The integration and top30 runs of the check branches were cancelled, so the integration test of n2 was not run on a revert (the unit tests of n2 were).

| # | finding and fix | probe of the review | check branch | ci run | red tests |
|---|---|---|---|---|---|
| 1 | M1: a JVM found through the PATH without JAVA_HOME is the JAVA_HOME of the original (Candidates, Excluded, EnvPlan and the notes get it; release and javac are read there); a java outside a bin directory refuses the swap | TestJvmDirFoundInPathIsTreatedAsJavaHome (R2-1) | check/jvm3-revert-1 | 50276084181 | TestJvmDirFoundInPathGivesTheVersionAndTheJdk, TestJvmDirFoundInPathIsNotCopiedNorInThePath, TestJvmDirFoundInPathIsTreatedAsJavaHome, TestJvmJavaInPathOutsideABinDirectoryIsRefused |
| 2 | M2: a start program of a system directory, and the interpreter of a copied script, must exist in the base (the base is opened for it); else the swap fails and names it | TestJvmSystemProgramOfTheStartMissingInTheBaseRefusesTheSwap (R2-2) | check/jvm3-revert-2 | 50276090183 | TestJvmSystemProgramOfTheStartMissingInTheBaseRefusesTheSwap, TestJvmShebangInterpreterMissingInTheBaseRefusesTheSwap (/bin/ash), TestJvmSwapCamelbee (the base is opened for sh), TestJvmSwapSecondObservationReusesTheSwappedImage |
| 3 | m1: a class path entry with a wildcard is replaced by its directory | TestJvmClasspathWildcardUnderUsrLocalIsCopied (R2-3) | check/jvm3-revert-3 | 50276093943 | TestJvmClasspathWildcardUnderUsrLocalIsCopied, TestStartTargetsClasspathWildcardIsItsDirectory |
| 4 | m2: an Alpine image whose java names the glibc loader and has no /usr/glibc-compat is kept with a warning | TestJvmGlibcLoaderNameOnAlpineWithoutGlibcIsSaid (R2-8) | check/jvm3-revert-4 | 50276099548 | TestJvmGlibcLoaderNameOnAlpineWithoutGlibcIsSaid |
| 5 | m3: a home that cannot be written in a RUN line is said in the note of the user | TestJvmDroppedHomeIsSaid (R2-4) | check/jvm3-revert-5 | 50276105446 | TestDroppedHomeIsInTheNote, TestJvmDroppedHomeIsSaid |
| 6 | m4: a private tag that could not be removed is said, with docker image rm | TestJvmPrivateTagThatStaysIsSaid (R2-5) | check/jvm3-revert-6 | 50276110068 | TestJvmPrivateTagThatStaysIsSaid |
| 7 | n1: the image is opened by its ID | TestJvmImageIsOpenedByItsID (R2-7) | check/jvm3-revert-7 | 50276115147 | TestJvmImageIsOpenedByItsID, TestJvmSwapCamelbee, TestJvmSwapSecondObservationReusesTheSwappedImage |
| 8 | n2: the group of the base that holds the gid is renamed (groupmod -n), a failed groupdel is not hidden | the id probe of TestJvmUserScriptOnTheBase, now checking the group name (integration) | check/jvm3-revert-8 | 50276120789 | TestDockerfileGolden, TestGroupOfTheBaseWithTheGidIsRenamedNotHidden, TestJvmSwapCamelbee |
| 9 | n3: "1 copied file is", "N copied files are" | | check/jvm3-revert-9 | 50276125227 | TestJvmMuslFilesPlural, TestJvmSwapCamelbee |
| 10 | n4: STOPSIGNAL, and the LANG and LC_ALL of the base, are named in what is not carried | | check/jvm3-revert-10 | 50276130486 | TestJvmNotCarriedNamesStopsignalAndLocale, TestJvmSwapReportSaysWhatIsNotCarried |
| 11 | n5: a copied path that is a link has its target scanned and the link is said | | check/jvm3-revert-11 | 50276135610 | TestJvmCopiedPathThatIsALinkIsScanned |
| 12 | n6: the private tag has a random part of the run; the derived tag has none, by decision | | check/jvm3-revert-12 | 50277436403 | TestJvmPrivateTagHasAPartOfTheRun, TestJvmPrivateTagThatStaysIsSaid, TestJvmSwapCamelbee, TestJvmSwapCopiedPaths, TestJvmSwapCopiesFromAPrivateTagOfTheImageID, TestJvmSwapTagFailureKeepsTheOriginal, TestJvmSwapInterruptedAtEachStep (inspect), TestJvmSwapStepsThatFailKeepTheOriginalWithAWarning (inspect of the derived image), TestJvmDirFoundInPathIsNotCopiedNorInThePath |

The first push of revert 12 failed the gofmt step (a trailing blank left by the edit); it was corrected and pushed again, run 50277436403 is the second one.

Tests that are guards and are not red on a revert by design: TestJvmGlibcLoaderOnAlpineWithGlibcCompatIsSilent (a real glibc on Alpine stays silent), TestJvmSystemProgramOfTheStartInTheBaseIsFine, TestJVMHomeOfJava, TestShebangInterpreter and TestLoaderOf (pure helpers; taking the helper out would not compile). Decisions: m2 keeps the image and warns, it does not read the link target of the loader (no Linkname for the loader; FileEntry.Link is used for n5); n6 leaves the derived tag without a part of the run (docs/jvm-glibc.md says why); a failed groupdel now stops the build and so the swap, which keeps the original with a warning.

Round JVM 4 (branch feat/jvm-glibc4, code head 9eac9cf, ci run 50294938614 and integration run 50294938820, both green and read). Review of the JVM swap, third review: the probe tests of the review (branch check/review-jvm-3, ci run 50282200047, 5 red probes) were adopted without the Review prefix (cmd/jvmswap_round4_test.go, internal/jvmswap/round4_test.go). Each fix was reverted alone on a branch cut from the code head, the tests kept; the red tests are test failures, not compile errors.

| # | finding and fix | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | m1: the script behind a linked start program is read for its shebang | check/jvm4-revert-1 | 50295582676 | TestJvm4LinkedStartScriptShebangIsChecked |
| 2 | m2: with #!/usr/bin/env PROGRAM the program is looked for in the PATH of the base (ShebangProgram) | check/jvm4-revert-2 | 50295589488 | TestJvm4EnvShebangProgramMissingInTheBase |
| 3 | m3: a system directory that holds JAVA_HOME does not block | check/jvm4-revert-3 | 50295595395 | TestJvm4SystemDirThatHoldsJavaHomeDoesNotBlock |
| 4 | m4: the rules of the paths are applied to the targets of links and to the real place of a path reached through a linked directory | check/jvm4-revert-4 | 50295602060 | TestJvm4LinkToJavaHomeIsNotCopied, TestJvm4LinkToRootOrSystemDirIsNotCopied (/rootlink, /syslink), TestJvm4PathDirThroughALinkToJavaHomeIsNotCopied |
| 5 | m5: a helper container that could not be removed is said, with docker rm -f | check/jvm4-revert-5 | 50295606939 | TestJvm4HelperContainerThatStaysIsSaid |
| 6 | n1: a relative link target is resolved against the real directory of the link | check/jvm4-revert-6 | 50295613170 | TestJvm4RelativeLinkUnderALinkedDirectory |
| 7 | n2: a java that is a link is followed, so its home is protected | check/jvm4-revert-7 | 50295619564 | TestJvm4JavaThatIsALinkProtectsItsHome |
| 8 | n2: a start program under /usr/local inside JAVA_HOME is not copied (ExcludedTarget) | check/jvm4-revert-8 | 50295625566 | TestJvm4StartProgramInsideJavaHome (/usr/local/jdk) |
| 9 | n3: wording for a start program in JAVA_HOME | check/jvm4-revert-9 | 50295631105 | TestJvm4StartProgramInsideJavaHome (both) |
| 10 | n3: a directory in a PATH directory is not the program | check/jvm4-revert-10 | 50295635969 | TestJvm4PathLookupSkipsADirectory |
| 11 | n3: the private tag is not removed when the name of the original moved | check/jvm4-revert-11 | 50295640468 | TestJvm4PrivateTagIsKeptWhenTheOriginalNameMoved |

Tests that are guards and not red on a revert: the two steps added to TestJvmSwapInterruptedAtEachStep (opening the base, reading the base) and TestJvm4BaseThatCannotBeReadKeepsTheImage test code that did not change (the base read failure paths already existed); TestJvm4PrivateTagIsRemovedByName, TestJvm4UsrLocalThatHoldsJavaHomeBlocks, TestJvm4ShebangProgram and TestJvm4ExcludedTarget are guards or helper tests (taking the helper out would not compile). Not tested: the guard of removeTag for an original named by its ID or a digest. Tests of the same files that changed: TestJvmSwapCamelbee (calls now include the inspect of the original name before the removal), the program lookup of the interruption table and of the failure table (it is now a walk, not a read). The fake of the image files now follows a link in a directory of a path as the daemon does.

Camelbee A/B on the code head 9eac9cf (branch check/jvm4-ab, survey-run run 50296365761, ops release 0.1.47 in both arms: docs/results.md, "Runs that used ops release 0.1.47"): default flags, RESULT: answers HTTP 200 on 8090; --no-jvm-swap, RESULT: no answer on 8090 after 15 minutes. The step investigate fails in both jobs (known, old step).

Round JVM 5 (branch feat/jvm-glibc5, cut from feat/jvm-glibc4 67f5c75). Review of the JVM swap, fourth review (no critical, no major): the probe tests of the review (branch check/review-jvm-4, ci run 50301767259, 9 red probes) were adopted without the Probe prefix (cmd/jvmswap_round5_test.go, internal/jvmswap/round5_test.go). Each fix was reverted alone on a branch cut from the code head 61b4972, the tests kept; the red tests are test failures, not compile errors (all 12 ci runs were read). Finding m2 (a chain longer than 8 links) and m3 (a cycle) have one fix, the limit on the links, so they share one branch.

| # | finding and fix | check branch | ci run | red tests |
|---|---|---|---|---|
| 1 | m1: JAVA_HOME that is a link is resolved once; the written and the real place are both the JVM (Excluded, ExcludedTarget and Candidates take several homes) | check/jvm5-revert-1 | 50304318258 | TestJvm5LinkedJavaHomeRealPlaceIsNotCopied (link, direct) |
| 2 | m2 and m3: a chain of more than 8 links, or a cycle, is an error (errLinkLimit) and the path is left out with its reason | check/jvm5-revert-2 | 50304324478 | TestJvm5LongLinkChainToJavaHomeIsNotCopied, TestJvm5LongLinkChainInADirectoryIsNotCopied, TestJvm5LinkCycleIsLeftOutNotCopied |
| 3 | m4: a link in a PATH directory is the program only when it leads to a regular file | check/jvm5-revert-4 | 50304328970 | TestJvm5PathLookupSkipsALinkToADirectory |
| 4 | m5: the copied PATH entries are searched first for the program of #!/usr/bin/env | check/jvm5-revert-5 | 50304333829 | TestJvm5EnvProgramInACopiedPathDirectory |
| 5 | m6: --split-string=PROGRAM | check/jvm5-revert-6 | 50304341370 | TestJvm5ShebangProgramLongSplitString, TestJvm4ShebangProgram (new rows) |
| 6 | m7: a start program that is a link in a system directory to a copied script is made in the derived image with ln -s and said | check/jvm5-revert-7 | 50304346971 | TestJvm5StartLinkInUsrBinToCopiedScript |
| 7 | m8 and n2: the private tag is removed only when the RepoTags of the image (read by its ID) hold another name | check/jvm5-revert-8 | 50304353328 | TestJvm5OriginalNamedByBareIDKeepsPrivateTag (12 and 64 hex), TestJvm5PrivateTagIsRemovedWhenAnotherNameRemains, TestJvm4PrivateTagIsKeptWhenTheOriginalNameMoved, TestJvmSwapCamelbee (calls and wording changed) |
| 8 | m8: removeTag runs before the helper container of the original is closed (order of the defers, with a comment) | check/jvm5-revert-8b | 50304358884 | TestJvm5RemoveTagRunsBeforeTheHelperContainerIsClosed (also two failure tables of the swap, which count the order of the closes) |
| 9 | n1: an inspect that fails before the removal of the tag is said, with its error | check/jvm5-revert-9 | 50304364276 | TestJvm5InspectFailureBeforeTagRemovalIsSaid |
| 10 | n3: ExcludedTarget keeps a bin/java under /usr/local and /usr/share excluded | check/jvm5-revert-10 | 50304369866 | TestJvm5ExcludedTargetKeepsTheJavaProgram |
| 11 | n4: links inside the copied paths whose target is not copied are named | check/jvm5-revert-11 | 50304375940 | TestJvm5LinksInsideCopiedPathsAreReported |
| 12 | n5: the fake of the image files resolves links from the root down, in a fixed order, until none is left (test infrastructure; the revert is the old fake) | check/jvm5-revert-12 | 50304381355 | TestJvm5FakeResolvesNestedLinks |

Tests that are guards and not red on a revert: TestJvm5ShebangProgramForms, TestJvm5PathLookupTakesALinkToAFile, TestJvm5EnvProgramNotInTheCopiedPathDirectoryIsRefused, TestJvm5StartLinkToAFileThatIsNotCopiedIsNotMade, TestJvm5NoLinksNoLine, TestJvm5ExcludedWithTheRealPlaceOfJavaHome, TestJvm5EnvPlanPathFront and TestJvm5DockerfileLinks (helpers: taking them out would not compile), TestInspectRepoTags (internal/docker). Not done: the executable bit of a program found through the PATH is not checked (the entries of the image listing do not carry the mode). The race between the read of the names and the removal of the private tag stays: docker has no removal that is done only if another tag is left. The fake of the files gives the links of the original to the base too, so a test cannot make a link exist in the original and not in the base. The probe workflow probe-rmi.yml of the review branch was not adopted.

## Round interp

Branch feat/interp, cut from feat/modules 4b63708. Two gaps of docs/limits.md closed: (A) environment, command and entrypoint read the .env beside the compose file (cmd/buildinterp.go valueLookup, used by cmd/convert.go, cmd/hub.go, cmd/jvmswap.go and passed to internal/gen as HostEnv); (B) ports and volumes are expanded after the parse (cmd/mountinterp.go interpolateMounts, internal/compose SourceType; the protocol of a long port may hold a variable). Tests: cmd/mountinterp_test.go (fake docker), internal/compose/mountvar_test.go.

| change | check branch | ci run | red tests |
|---|---|---|---|
| A: values use the environment only (valueLookup replaced by LookupEnv at the five sites) | check/interp-revert-1 | 50472810951 | TestEnvironmentValueSeesDotEnv, TestEnvironmentNamedWithoutValueSeesDotEnv, TestCommandAndEntrypointSeeDotEnv, TestCommandRequiredVariableFromDotEnv (test failures, no compile error) |
| B: interpolateMounts not called | check/interp-revert-2 | 50472483796 | TestPortsAreExpanded, TestPortsLongFormIsExpanded, TestPortsEnvironmentWinsOverDotEnv, TestPortLeftEmptyByAnUnsetVariableIsNotPublishedAndWarned, TestMalformedPortIsLeftOutWithAWarning, TestRequiredPortVariableIsAnError, TestVolumesAreExpanded, TestVolumeDefaultAndEnvironmentOrder, TestMalformedVolumeIsLeftOutWithAWarning, TestRequiredVolumeVariableIsAnError, TestMountWarningsNameVariablesNotValues |

Guards, not red on a revert: TestEnvironmentValueEnvironmentWinsOverDotEnv, TestEnvironmentUnsetVariableIsNamedNotShown, TestCommandEnvironmentWinsOverDotEnv (the environment wins also without the .env), TestLongPortProtocolMayHoldAVariable and TestSourceType (internal/compose; they pass on the reverts, which keep the parser and SourceType).

ci on the head of feat/interp: see the report of the round. Run on a real docker (branch check/interp-run, workflow interp-run, ops pinned as in e2e.yml, nginx:1.27-alpine, convert only, ops compose up not run): "${PORT}:80", "${DATA_DIR}:/usr/share/nginx/html:ro", "${VOL}:/var/cache/nginx" and GREETING from the .env gave the report lines "ports[0]: the port mapping 8080:80 is not applied", "volumes[0]: bind mount /tmp/proj/site at /usr/share/nginx/html" and "volumes[1]: named volume cachevol at /var/cache/nginx", and Env GREETING=hello-from-dotenv in package.manifest; an unset ${NOPE_SRC}:/gone was left out with a warning, an unset ${NOPE_PORT}:81 was a note "not published" (run 50472873555, its first step, for the .env: its second step failed on an existing package folder, a mistake of the workflow; run 50473203954, green, both steps, the second with PORT=9090 and ONLY_ENV in the environment: Env FROM_ENV=from-shell, GREETING from the .env, port mapping 9090:80). Not run: ops compose up of the result; docker compose itself on the same files (the equivalence with docker compose is read in its documentation, not measured).

## Round interp 2

Branch feat/interp, code head ed3d6ee (review of ae998a7, probes of check/review-interp adopted under their own names in cmd/mountinterp2_test.go and internal/compose/mountvar_test.go). Fixes: (1) --command is read with the lookup of the other values (environment, then .env), the note shows the words that run; (2) the values of ports and volumes are printed as expanded in the report (decision, documented in docs/limits.md), the warnings and errors on stderr name variables only, pinned by a test; (3) a $ in an expanded value is a character, the type of the volume decides; (4) the mode of a short volume and the protocol of a short port may hold a variable and are read after the expansion; (5) an entry that is left out is in the report too; (6) a service that is not converted is not read (no warning, no error for ${V:?msg}); (7) a Windows drive path from a variable is a bind.

| fix | check branch | ci run | red tests |
|---|---|---|---|
| 1 | check/interp2-revert-1 | 50475021185 | TestCommandFlagSeesDotEnv |
| 3 | check/interp2-revert-3 | 50475024223 | TestDollarInAnExpandedValueIsNotAVariable, TestVolumes/dollar_in_a_bind_source (internal/gen) |
| 4 | check/interp2-revert-4 | 50475027665 | TestVolumeModeVariable, TestShortPortProtocolVariable, TestShortEntriesWithAVariableInModeAndProtocol, TestMountValuesShowInTheReportNotInTheMessages (its mode entry) |
| 5 | check/interp2-revert-5 | 50475030847 | TestLeftOutEntryIsInTheReport, TestVolumeModeVariable (the report line of the mode entry) |
| 6 | check/interp2-revert-6 | 50475033925 | TestUnconvertedServiceMountsAreNotRead |
| 7 | check/interp2-revert-7 | 50475037317 | TestSourceType (the drive paths) |

Every failure was a test failure, no compile error. Fix 2 changes no code (a test and the documentation): TestMountValuesShowInTheReportNotInTheMessages pins the behaviour and is red on revert 4 only because of its mode entry; it is a guard for the values. TestParseVolumeMode is a guard (it passes on revert 4, which keeps the function). Other entries that the parser rejects before the expansion were looked for: the published and target ports and the protocol of the long form were already read after it; the type of a long volume and its read_only are not read from a variable (read_only goes to the unknown keys as before); not changed.

Real docker, final code head (branch check/interp-run = ed3d6ee plus the workflow, run 50475370002, green): convert of a compose file with "${PORT}:80", a bind and a named volume from variables, a mode "${MODE}" from the .env (the bind at /mnt was carried as a bind mount), an unset source (left out, in the warning and in the report as "volumes[2] (left out: ...)"), and a service dbg with a profile and "${NEED_DBG:?set it}" (the conversion was not stopped). Second convert with PORT and ONLY_ENV in the environment: mapping 9090:80, FROM_ENV=from-shell, GREETING from the .env. ops compose up was not run.

## Round interp 3

Branch feat/interp, code head 22b269d (round 2 review of 4933051). Fixes: m1 a kept entry keeps its index in the file in the report keys (Port.At, Volume.At); m2 expose, working_dir and user are expanded with the same lookup, malformed ones are left out with a warning and a report line, services not converted are not read; n3 the comment and the paragraph say "every service that is converted"; n4 the scanners of the short forms skip "$$"; n5 the program word of the --command note is printed as expanded (documented in docs/limits.md); cost: a variable that is not set is named once for each service (with the number of other fields), the warnings of entries left out are limited to 20 for each service, the report keeps every entry.

| fix | check branch | ci run | red tests |
|---|---|---|---|
| m1 | check/interp3-revert-1 | 50477604363 | TestKeptEntryKeepsItsIndex |
| m2 | check/interp3-revert-2 | 50477606711 | TestWorkingDirExposeAndUserVariables, TestMalformedWorkingDirAndExposeAreLeftOut |
| n4 | check/interp3-revert-4 | 50477610551 | TestScannersSkipDoubleDollar |
| cost | check/interp3-revert-6 | 50477613433 | TestRepeatedWarningsAreCollapsed |

All failures are test failures, no compile error. Guard, not red on the revert of m2: TestUnconvertedServiceStringsAreNotRead (the unconverted service is skipped by the step that was already there). n3 and n5 are text only; the cost was not measured again (the figures of the review were 1.46 s for 10000 entries, 4.74 s for 40000, 7.9 MB of stderr for 30000).

Real docker, round 3 head (check/interp-run, run 50477671212, green; ops compose up not run): the same project as before with working_dir ${WDIR:-/} and expose ["${EXPOSE_PORT:-80}"]; the report says "expose and the EXPOSE of the image (80, 80/tcp)", the left out volume is volumes[2] with its report line, the manifest has the same Env as before (FROM_ENV from the .env, then from the environment in the second convert) and cwd "/".
