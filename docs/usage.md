# Using dock2nano

This guide is for a person who has a Dockerfile or a docker-compose.yml and wants to run it on nanos with ops. The name of the tool is the constant ToolName in cmd/name.go (today "dock2nano", a working name); the commands below use it. Every command, flag and output line here comes from the code (cmd/app.go, cmd/convert.go, cmd/diagnose.go, internal/gen, internal/observe) or from a real log of a CI run; where the code does not say, the guide says that it is not documented.

Related documents: README.md (short version), docs/limits.md (what does not convert or run), docs/diagnose.md (the diagnose command), docs/corpus.md (real traces for the choice of the program), docs/top30.md (the programs tried), docs/coverage.md, docs/results.md, docs/manual-changes.md.

## 1. What the tool does and does not do

It does:
- read a docker-compose.yml, or one Dockerfile;
- build the images with docker (or take them from this machine, or pull them with --pull);
- run each service for a while under docker and watch what the program uses (the observation);
- write one nanos package per service into the local packages of ops, and a compose.yaml for "ops compose";
- print a report of what it converted, approximated and could not convert, and the commands you run next.

It does not:
- run ops, qemu or the nanos instance. It never runs ops (the project rule in CLAUDE.md). It prints the commands "ops pkg get ..." and "ops compose up -f ..." and you run them. The only external programs it calls are docker (build, run, cp, inspect) and, for diagnose --repair, docker again.
- prove that the program works on nanos. The output is what was observed from the image and read from the compose file. The first line of the report says so: "This is what was observed from the images and read from the compose file, not a guarantee: review it before you use it."
- guarantee zero impact. Zero impact on your Dockerfile and compose file (you do not change them) is the aim; it is not guaranteed. Some programs need a flag of the tool (--command, --with, --exercise) or a change by hand (docs/manual-changes.md).
- drop anything in silence. What it does not convert is printed in the report (unsupported items) or as a warning.

What is not measured (stated here once, because it matters): the tool was tried on a limited set of programs (section 10), most of them in one or two CI runs, so the outcomes are not rates; the lowest --seconds that is enough for a program is not measured; behaviour on a released ops with "ops compose" is not measured (the CI uses ops master 2177c54); the cause of the signal 11 of .NET programs and of several JVM crashes is not known; what the observation did not run is not in the package.

## 2. Requirements

- docker, running on the machine where you convert. The images are built and observed with docker. The observation takes strace from an Alpine image (docs/limits.md, "Code never run during the observation"), so the machine needs to be able to pull that image the first time (the exact image name is in internal/observe; not repeated here).
- ops, to run the result. For "ops compose" you need an ops built from master since commit 2177c54; a released ops (up to 0.1.47) was not measured with ops compose (README.md, docs/results.md).
- sudo, to run "ops compose up" (it creates network interfaces and starts qemu) (README.md).
- kvm is optional: without /dev/kvm qemu is slow (the diagnose advice for "ip timeout" says so) and Java servers were seen to crash under emulation (docs/limits.md, "JVM crashes with compiled code"). The runs that answered 200 for Java were on a runner with kvm (section 8).
- Go, only to build the tool from source. The repository has go.mod (module github.com/AngeloRubens/dock2nano, go 1.26.0) and main.go; the CI builds it with "go build" (workflows ci.yml and top30.yml). The README does not say how to get a binary, and the repository documents no release channel, no "go install" line and no package: the guide does not claim one. The version command prints "dock2nano dev" unless a release build sets cmd.Version with -ldflags (comment in cmd/app.go); no release build is documented.

## 3. Quick start

The tool is the binary built from this repository (see section 2). Run "dock2nano" without arguments to read the usage text.

### One Dockerfile

    dock2nano convert --dockerfile path/to/Dockerfile --context path/to/context --name myapp -o out --pull

- --context defaults to the directory of the Dockerfile; --name defaults to the name of the context directory; --dockerfile cannot be used with -f.
- The CI rows of the project use exactly this form with --ops-home, -o and --pull (workflow top30.yml: convert --dockerfile "$W/$DOCKERFILE" --context "$W/$CTX" --name "$NAME" -o "$R/compose" --ops-home "$OPS_HOME" --pull).

### A docker-compose.yml

    dock2nano convert -f docker-compose.yml -o out --pull

Without -f the tool looks in the current directory for docker-compose.yml, docker-compose.yaml, compose.yml, compose.yaml, in this order.

### What it prints and what you run

At the end the tool prints the report, then "Written:" and "Next steps:". This is the real ending of a report of a CI row (the WildFly row, home /home/runner):

    Written:
      /home/runner/.ops/local_packages/amd64/wildfly_wildfly
      /tmp/out/wildfly/compose/compose.yaml

    Next steps:
      OPS_HOME=/home/runner ops pkg get eyberg/ops-dns:0.0.1    (once, if you do not have it yet)
      sudo env OPS_HOME=/home/runner PATH="$PATH" ops compose up -f /tmp/out/wildfly/compose/compose.yaml

Run those two commands as printed (the paths are absolute; the OPS_HOME prefix is left out when no home is known). The tool does not run them. How to reach the service afterwards: a published port of the compose file is not forwarded by ops compose; the service is reachable at the address of the instance on the bridge ops0 and by its package name (report items "ports" and "expose"). The CI rows find the address with "ops instance logs" and ask it on the port.

If the instance does not start, go to section 7.

## 4. Reference

Every subcommand and flag of cmd/app.go.

### Commands

| command | what it does |
| --- | --- |
| convert [flags] | builds, observes, writes packages and compose.yaml, prints the report |
| diagnose --console FILE [flags] | reads the console that ops printed and names the known failures (never runs ops) |
| version | prints "dock2nano dev" (or the version of a release build) |
| help, -h, --help | prints the usage text |

Run without arguments the tool prints the usage text on stderr and exits with 1. An unknown command exits with 1.

### Flags of convert

| flag | meaning | default | example |
| --- | --- | --- | --- |
| -f FILE | the compose file | the first of docker-compose.yml, docker-compose.yaml, compose.yml, compose.yaml in the current directory | -f docker-compose.yml |
| --dockerfile FILE | convert one Dockerfile as a single service; cannot be used with -f | none | --dockerfile docker/Dockerfile |
| --context DIR | build context, only with --dockerfile | the directory of the Dockerfile | --context . |
| --name NAME | service and project name, only with --dockerfile | the name of the context directory | --name web |
| -o DIR | directory where compose.yaml goes (must not be empty) | . | -o out |
| --ops-home DIR | like OPS_HOME of ops: the folder that holds .ops | $OPS_HOME, then the home folder of the user | --ops-home /home/runner |
| --seconds N | how long each service is observed (must be greater than 0) | 30 | --seconds 90 |
| --pull | pull the images that are missing on this machine | off | --pull |
| --force | replace package folders and a compose.yaml that exist | off | --force |
| --strict | exit with status 2 if the report has an unsupported item | off | --strict |
| --short-names | write dns_search: [service] in compose.yaml so a service is reached by the package name (db) and not only as db.service; read only by an ops that includes nanovms/ops#1815 (master since 2177c54), where it is already the default; a released ops (up to 0.1.47, read from its source, not run) ignores it | off | --short-names |
| --exercise [SVC=]REQ | ask the program for something once it is up so the files it opens only to answer are carried: /health is asked of the first exposed port; http://container:9000/ping names the port; can be repeated; SVC= limits it to one service | none | --exercise web=/admin/login/ |
| --exercise-host [SVC=]HOST | send HOST as the Host header of the --exercise requests (for a framework that answers 400 to a host it does not allow); at most one per service; one without SVC= is for the services that have none of their own; the front page request keeps the address of the container; --exercise-cmd is not touched | none | --exercise-host web=localhost:8000 |
| --exercise-cmd [SVC=]CMD | run a command here once the program is up, for a program that does not speak HTTP; it sees DOCK2NANO_HOST and DOCK2NANO_PORT | none | --exercise-cmd 'web=curl -s http://$DOCK2NANO_HOST:$DOCK2NANO_PORT/' (the shape is from the usage text; this exact line was not run) |
| --with SERVICE | start this service for the observation of the others, as if each had it in depends_on; can be repeated; it is also listed before them in compose.yaml | none | --with db |
| --no-with | start no service for the observation of another (neither depends_on nor --with); cannot be used with --with. Without it, a service that lists no depends_on and stops with an error is observed once more with others running, at most 5 containers for it, and the report suggests the depends_on to add (nothing is changed) | off | --no-with |
| --command SVC=CMD | replace the command of this service before the observation, so the observation and the package run CMD (read as a string; $VAR is taken from the environment of the tool, $$ escapes it); the file is not changed; once per service; an entrypoint stays and receives CMD as arguments; a package taken whole from the hub does not run CMD (the report says so); the report names the program and the number of arguments of the old and the new command, not the arguments | none | --command 'api=uvicorn app.main:app --host 0.0.0.0 --port 8000' (from docs/manual-changes.md) |
| --no-hub | never read the hub of ops packages (https://repo.ops.city); without it the hub is read only for a program that did not start as one process; only its environment variables are taken from the closest package; the table of single-process directives of this tool is turned off too | off | --no-hub |
| --no-jdk-libs | carry only the .so files of the JDK that the observation opened; without it, when the program is a <home>/bin/java, every .so file of <home>/lib and <home>/lib/server is carried (the report says how many) | off | --no-jdk-libs |
| --service NAME | convert only this service; can be repeated | all services | --service web |

The flag parser is the standard Go one: a flag may be written with one or two dashes. Any other argument is refused ("unexpected argument").

Environment: DOCK2NANO_KEEP_TRACE=DIR keeps the raw strace output of each observation in DIR (one file SERVICE.strace per service; the directory must exist; the files hold command lines, file paths and link targets, not the values of environment variables or file contents; a service observed more than once keeps only the last trace). It is how the traces of the corpus are taken (docs/corpus.md).

Exit status of convert: 0 on success, 1 on an error, 2 with --strict and an unsupported item in the report (stderr: "--strict: the report has N unsupported item(s)").

### Flags of diagnose

| flag | meaning | default | example |
| --- | --- | --- | --- |
| --console FILE | the console text; - reads the standard input; required | none | --console console.txt |
| --package DIR | a package folder made by convert (it holds sysroot/); only with --repair | none | --package ~/.ops/local_packages/amd64/web_web |
| --image IMAGE | the image the files are copied from; only with --repair | none | --image myimage |
| --repair | copy the missing files (a shared library, a file a JVM opened, a library of the JDK) from --image into the sysroot of --package; paths under /proc, /sys, /dev and paths with .. are refused | off | --repair |

--package and --image without --repair, and --repair without both, are usage errors. Exit status of diagnose: 0 when nothing was found or every repairable finding was repaired, 1 when a finding remains or on an error, 2 on a usage error. See docs/diagnose.md.

## 5. Reading the report

The report is printed on stdout after the progress lines. Progress, warnings and errors go to stderr ("SERVICE: building ...", "SERVICE: observing IMAGE for N seconds", "SERVICE: warning: ..."). The same warnings of the observation come back in the report as "note observe" lines.

Layout (internal/gen/report.go): first the review line, then "project:" items, then one block "service NAME:" per service. Inside a block the lines are grouped by kind in this order: unsupported, approximated, note, observed. Each line is "  KIND KEY: message". Lines are not wrapped.

- unsupported: something that was not converted or that may not work. Read each one. With --strict they make the exit status 2.
- approximated: a guess of the tool. Check the value.
- note: information about what was done.
- observed: what the observation saw (the program, the configuration files, the files created at runtime).

### Notes that exist (what to do about each)

The texts below are shortened; the full wording is in internal/gen/gen.go and internal/gen/hub.go. Every item named here was seen in a real report unless marked.

| line | what to do |
| --- | --- |
| observed program: program PATH and N arguments, which are in package.manifest (observed from the image; the choice of the program is an estimate) | open package.manifest and check the program and its arguments; if wrong, say the command with --command |
| observed configuration files: files the program reads that you are likely to replace | these files are in the package as they were in the image; replace the ones you want to change |
| observed created at runtime: files the program created while it ran | they are carried as they were at the end of the observation; a fresh start may not make them |
| note observe: port N could not be asked for / | the program did not answer on that port (refused, or not HTTP); use --exercise or --exercise-cmd, or raise --seconds |
| note observe: the program was started through a shebang ... | the command line from /proc is used; check it in the manifest |
| note observe: the program started was the shell script S (interpreter I); the process it ran, P, is taken instead; what the script ran besides it is not run (the "script replaced" note) | the package runs P directly; anything the script did besides (exports, setup) is not run: read the script, and carry the effect by hand if you need it. Seen on WildFly (standalone.sh), Payara (entrypoint.sh) and ActiveMQ (entrypoint.sh) |
| note observe: not carried PATH: docker cp ... | the file did not exist in the container (often a loader search path that the program tried and missed); ignore unless a program later says it misses that file |
| note observe: and N more paths were not carried | the list is capped; the rest is not shown |
| note observe: the entrypoint made N files before the program started ... | state that the image starts from is carried as it was at the end of the observation |
| note vanished: N files that the program created while it ran were gone when the observation ended | temporary files, not in the package |
| note hosts: the /etc/hosts of the container is not carried | the package gets one that names localhost; nothing to do |
| note hostname: the machine is named X-host ... | see the hostname note below |
| note machine: the package carries /proc/cpuinfo ... as files of ours | nanos has no /proc, /sys, /dev for these; the files are fixed content (one processor); a program that reads the real figures gets these |
| note tmp: the package carries an empty /tmp | nanos has no /tmp; only written when the tool decides it is needed (PHP case in the text) |
| note expose: expose and EXPOSE do not publish a port | add a ports: entry if the host must reach it; services reach each other by name |
| note dockerfile: X holds a variable; the value in the package is the one observed | a variable in FROM, ENV, ARG, LABEL is not interpolated by the tool; check the observed value |
| note volumes (image): the VOLUME paths of the image are not kept as volumes | data written there is not kept |
| note jvm passed over | the first JVM only starts the program as a second JVM (GlassFish asadmin); the package runs the second directly; what the first did besides is not run |
| note jdk native libraries: the observation opened only some of the .so files of the JDK (DIR); all of them (N files) are carried ... | nothing to do; --no-jdk-libs turns it off |
| note launcher passed over: the commands passed over were A, then B (outermost first), and the package runs the command they started | read the original commands in the CMD or ENTRYPOINT of the Dockerfile; what the commands passed over did is not run |
| note init passed over | an init (tini, dumb-init) was replaced by the program it started; signals it forwarded are not forwarded |
| note hub ..., approximated hub, unsupported hub result | the hub of ops packages was consulted because the program started child processes; see "hub notes" below |
| note address wait | exec_wait_for_ip4_secs is set in the manifest (measured on nginx only) |
| note post-up script | a script written next to compose.yaml that you run yourself after ops compose up (hub postgres) |
| note start order, name at start, service names, bare names, environment, package name | explain start order, how services find each other, and that environment variables of one service stay set for the ones after it (ops compose reads all packages into one configuration); read them when services talk to each other |
| note dotnet | the program is a .NET one; see section 9 (signal 11) |
| approximated user: the program ran as uid U (gid G) ... | uid and gid are set in the manifest; a nanos that does not read them (release 0.1.56) runs the program as root; a program that refuses root or depends on file owners may not work |
| approximated working_dir | cwd is set in the manifest as observed |
| approximated ports: reachable at NAME and at the address of the instance; not forwarded to the host | ops compose does not forward ports; use the address of the instance |
| approximated restart, depends_on | the policy or condition is kept as start order only |
| unsupported processes: the program started N child processes while it was observed (fork/clone) | nanos has no fork: the program may not start. Find the option of the program that runs it as one process and give it with --command SVC=CMD. For some programs the line says which command to copy (django, uvicorn, gunicorn, apache2, nginx) |
| unsupported launcher, launcher child, supervisor, init kept | npm, yarn, a process supervisor or an init was the program: run the program it starts directly (command: in the compose file, or --command with entrypoint: [] ) |
| unsupported also ran beside the program, program is a waiter, commands not run | the shell started several programs and the tool took one: the others are not run; say the real command with --command, or make a second service |
| unsupported observation: the container stopped with status N before the end of the observation | what was observed is not a running server; the first lines of its log are in the message; fix the cause (a variable, a config, a service it needs: --with) and convert again |
| unsupported dockerfile: not converted: line N: ... | an instruction or option the Dockerfile parser does not model; check by hand what it sets |
| unsupported volumes, networks, network_mode, healthcheck, replicas, ports (protocol, range, host address, variable) | nanos or ops compose cannot do it; the message says what happens instead (one instance, bridge ops0, no healthcheck) |
| unsupported user, working_dir | the user or directory of the file could not be applied; the message says what is done instead |

### The hostname note

The tool names the machine after the package name with "-host" added and writes /etc/hostname and a line for it in /etc/hosts, because nanos names the guest after its address and a program that looks up its own host name (WildFly, ASP.NET) fails otherwise (docs/limits.md, "The name of the machine"). What to do: a program that announces the address of its own host name (Cassandra, the default advertised listener of Kafka, RabbitMQ and Hazelcast node names) is expected to announce loopback; set its advertised address to PACKAGE.service. Peers reach a service as PACKAGE.service (and PACKAGE alone with an ops since 2177c54).

### Hub notes

For a program that did not start as one process the tool reads the hub of ops packages (unless --no-hub). It takes only the environment variables of the closest package, never its arguments; the files stay the ones of your image. The report names the package, its digest and how its version differs from yours ("approximated hub"). If no directive for one process is known for that program the line "unsupported hub result" says the package is as it was observed (real example: GlassFish and SonarQube rows).

### What is never silently dropped

Parts of the compose file that are not converted appear as "unsupported" lines (top-level keys, service keys, volumes, networks, healthchecks, replicas, ports). Instructions of the Dockerfile that the parser does not model appear as "unsupported dockerfile". Variables of the file that are not set on this machine appear as notes ("variables used in the file are not set on this machine and became empty"). A file the observation could not copy appears as "note observe: not carried". What the program did during the observation but ran only once (children, scripts, commands that ended) appears as unsupported or note lines. What the report cannot say: code the program did not run while it was observed (docs/limits.md, "Code never run during the observation").

