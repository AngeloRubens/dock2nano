# Using dock2nano

This guide is for a person who has a Dockerfile or a docker-compose.yml and wants to run it on nanos with ops. The name of the tool is the constant ToolName in cmd/name.go (today "dock2nano", a working name); the commands below use it. Every command, flag and output line here comes from the code (cmd/app.go, cmd/convert.go, cmd/diagnose.go, internal/gen, internal/observe) or from a real log of a CI run; where the code does not say, the guide says that it is not documented.

Related documents: README.md (short version), docs/limits.md (what does not convert or run), docs/diagnose.md (the diagnose command), docs/corpus.md (real traces for the choice of the program), docs/top30.md (the programs tried), docs/prebuild/README.md (Dockerfiles that need a build before docker build), docs/coverage.md, docs/results.md, docs/manual-changes.md.

## 1. What the tool does and does not do

It does:
- read a docker-compose.yml, or one Dockerfile;
- build the images with docker (or take them from this machine, or pull them with --pull);
- run each service for a while under docker and watch what the program uses (the observation);
- write one nanos package per service into the local packages of ops, and a compose.yaml for "ops compose";
- print a report of what it converted, approximated and could not convert, and the commands you run next.

It does not:
- run ops, qemu or the nanos instance. It never runs ops (a fixed rule of the project). It prints the commands "ops pkg get ..." and "ops compose up -f ..." and you run them. The only external programs it calls are docker (build, run, cp, inspect) and, for diagnose --repair, docker again.
- prove that the program works on nanos. The output is what was observed from the image and read from the compose file. The first line of the report says so: "This is what was observed from the images and read from the compose file, not a guarantee: review it before you use it."
- guarantee zero impact. Zero impact on your Dockerfile and compose file (you do not change them) is the aim; it is not guaranteed. Some programs need a flag of the tool (--command, --with, --exercise) or a change by hand (docs/manual-changes.md).
- drop anything in silence. What it does not convert is printed in the report (unsupported items) or as a warning.

What is not measured (stated here once, because it matters): the tool was tried on a limited set of programs (section 10), most of them in one or two CI runs, so the outcomes are not rates; the lowest --seconds that is enough for a program is not measured; with a released ops, "ops compose" has the bug of section 11 ("ip timeout"), and many rows were measured with release 0.1.47 (docs/results.md); the cause of the signal 11 of .NET programs and of several JVM crashes is not known; what the observation did not run is not in the package.

## 2. Requirements

- docker, running on the machine where you convert. The images are built and observed with docker. The observation takes strace from an Alpine image (docs/limits.md, "Code never run during the observation"), so the machine needs to be able to pull that image the first time (the exact image name is in internal/observe; not repeated here).
- ops, to run the result. For "ops compose" you need an ops built from master since commit 2177c54; releases up to 0.1.47 report "ip timeout" for part of the guests (docs/limits.md, "ip timeout from ops"), and "ops update" overwrites an ops you built: install your build again after it.
- sudo, to run "ops compose up" (it creates network interfaces and starts qemu) (README.md).
- kvm is optional: without /dev/kvm qemu is slow (the diagnose advice for "ip timeout" says so) and Java servers were seen to crash under emulation (docs/limits.md, "JVM crashes with compiled code"). The runs that answered 200 for Java were on a runner with kvm (section 8).
- Go, only to build the tool from source. The repository has go.mod (module github.com/AngeloRubens/dock2nano, go 1.26.0) and main.go; the CI builds it with "go build" (workflows ci.yml and top30.yml). The README does not say how to get a binary, and the repository documents no release channel, no "go install" line and no package: the guide does not claim one. The version command prints "dock2nano dev" unless a release build sets cmd.Version with -ldflags (comment in cmd/app.go); no release build is documented.


The registry is asked (docker manifest inspect) for the glibc twin of an Alpine image: the image of the same tag without the Alpine part (python:3.12-alpine gives python:3.12, then python:3.12-bookworm, -slim and -bookworm-slim). A floating tag such as nginx:alpine is looked up as nginx:latest, and the note says so. An image of that name that is already on this machine is taken before the registry is asked, and the note says so. An image pinned by a digest has no twin and the note says so. In a Dockerfile, a builder stage whose output is copied into FROM scratch, or into a stage that stays Alpine, keeps its image: the note says so. A COPY --from that names an Alpine image outside the file gets a note and no decision, when the stage it copies into is swapped; that note is not given for a destination that stays Alpine. A stage that copies files with COPY --from from a stage that stays Alpine (apk in its RUN, or the image alpine itself) is kept too, with a note, since files linked against musl may not run on glibc; the same holds along a chain of stages. A final stage FROM scratch, or from gcr.io/distroless/static (that exact prefix), keeps its builder; FROM ${NAME} counts as scratch when the ARG NAME before the first FROM has the default scratch. A transient failure is tried again, up to 3 attempts with waits of 2 s and 5 s; if all fail, the Alpine (musl) image is kept and the warning and the report say the number of attempts and the last error, and that the program may not start on nanos (docs/limits.md, "The lookup of the glibc twin can fail"). --no-libc-swap turns the rule off, and then the registry is not asked.

A Java image that is still Alpine (musl) after that rule, because it has no twin (camelbee/camelbee-generator:4.2.1 is one: its tag has no Alpine part), is replaced by a derived image built on the glibc eclipse-temurin:MAJOR-jre (-jdk when the image has javac): the files of the application, the user, the environment, WORKDIR, EXPOSE, ENTRYPOINT and CMD of the original are put on it, and the report says the base, the paths copied, the environment kept or left out, the user, the difference of JVM versions and every copied file linked to musl. It is an approximation to be reviewed. --no-jvm-swap turns it off alone; --no-libc-swap turns it off as well. See docs/jvm-glibc.md.

## 3. Quick start

The tool is the binary built from this repository (see section 2). Run "dock2nano" without arguments to read the usage text.

### One Dockerfile

    dock2nano convert --dockerfile path/to/Dockerfile --context path/to/context --name myapp -o out --pull

- --context defaults to the directory of the Dockerfile; --name defaults to the name of the context directory; --dockerfile cannot be used with -f.
- The CI rows of the project use exactly this form with --ops-home, -o and --pull (workflow top30.yml: convert --dockerfile "$W/$DOCKERFILE" --context "$W/$CTX" --name "$NAME" -o "$R/compose" --ops-home "$OPS_HOME" --pull).

### A docker-compose.yml

    dock2nano convert -f docker-compose.yml -o out --pull

Without -f the tool looks in the current directory for compose.yaml, compose.yml, docker-compose.yml, docker-compose.yaml, in this order, which is the one of docker compose. It looks in the current directory only, not in the parent directories. A file with one of these names that is a compose file of ops (packages: and no services:), as the compose.yaml of a run with -o . or of an older version is, is skipped, and the tool says so on standard error. When more than one of the others is there, it prints which one it uses and which ones it ignores. With --volumes a skipped file does not stop the volumes: it is a file of ops, which docker compose does not read as a project.

compose.yaml, create-volumes.sh and the post-up scripts go into the folder nanos/ of the current directory (not of the compose file's folder, when -f names another one), which is created if it is missing; -o DIR changes it. docker compose therefore keeps reading your file. A compose.yaml of ops left in the project folder by an older version is read by docker compose in place of docker-compose.yml: the tool says so when it skips it, and you move or delete it (with the create-volumes.sh and post-up scripts of that run). Files that you keep in nanos/ are left alone: a compose.yaml that is not of ops (packages: and no services:) stops the run before anything is built, with --force too, and a create-volumes.sh or post-up script that the tool did not write is never replaced.

When the output folder is inside a docker build context, COPY of the whole context takes it into the image, and each conversion changes what docker builds. Unless .dockerignore (or Dockerfile.dockerignore) excludes it, the tool prints one line that suggests adding nanos/ there, or giving -o a directory outside the context. It never edits your files. --carry-copied does not carry the compose.yaml and the scripts that the tool wrote there when a COPY or ADD of the build context puts them in the image under their own names, and the report says so. It still carries them when they arrive through COPY --from another stage or under a new name, when another source can put a file at the same path, and when the .dockerignore is one the tool cannot apply exactly (an exception with !, for example).

The tool does not write compose.yaml over its input file, with --force either: when the input is the compose.yaml of the output directory, give another one with -o. An empty -f names no file.

The tool reads one compose file and does not merge others. It prints a warning on standard error for what docker compose would read and the tool does not: an override file beside the compose file (compose.override.yml or .yaml, docker-compose.override.yml or .yaml), COMPOSE_FILE set in the environment or in the .env file, and, when -f is given more than once, every file but the last one. With -f, the override file and COMPOSE_FILE are warned about only when the file has one of the default names. There is no warning about COMPOSE_FILE of the .env file when the tool cannot tell what docker compose takes from it: the .env cannot be read or parsed (which has its own warning when the variables are needed), COMPOSE_ENV_FILES is set, or the .env sets COMPOSE_DISABLE_ENV_FILE; with COMPOSE_DISABLE_ENV_FILE=1 in the environment the .env is not used at all. With --volumes, what the messages about volumes already name is not said a second time. Nothing of these files is converted.

### What it prints and what you run

At the end the tool prints the report, then "Written:" and "Next steps:". This is the real ending of a report of a CI row (the WildFly row, home /home/runner):

    Written:
      /home/runner/.ops/local_packages/amd64/wildfly_wildfly
      /tmp/out/wildfly/compose/compose.yaml

    Next steps:
      OPS_HOME=/home/runner ops pkg get eyberg/ops-dns:0.0.1    (once, if you do not have it yet)
      sudo env OPS_HOME=/home/runner PATH="$PATH" ops compose up -f /tmp/out/wildfly/compose/compose.yaml

The report of the current version has one more line after these, the command that stops the instances (the run quoted above is older than that line, and used -o; without -o the paths are under nanos/):

      to stop: (cd /tmp/out/wildfly/compose && sudo env OPS_HOME=/home/runner PATH="$PATH" ops compose down)

Run it before you convert again: ops finds its bridge by the content of compose.yaml, so after a new conversion that changes the file, down leaves the bridge. ops compose down has no -f and reads the compose.yaml of the current directory, hence the cd; it deletes every local instance of that ops home. Run those commands as printed (the paths are absolute; the OPS_HOME prefix is left out when no home is known). The tool does not run them. How to reach the service afterwards: a published port of the compose file is not forwarded by ops compose; the service is reachable at the address of the instance on the bridge ops0 and by its package name (report items "ports" and "expose"). The CI rows find the address with "ops instance logs" and ask it on the port.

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
| -f FILE | the compose file | the first of compose.yaml, compose.yml, docker-compose.yml, docker-compose.yaml in the current directory | -f docker-compose.yml |
| --dockerfile FILE | convert one Dockerfile as a single service; cannot be used with -f | none | --dockerfile docker/Dockerfile |
| --build-arg NAME=VALUE | a build argument for the Dockerfile, only with --dockerfile; can be repeated; the value is passed as written | none | --build-arg VERSION=1.2 |
| --context DIR | build context, only with --dockerfile | the directory of the Dockerfile | --context . |
| --name NAME | service and project name, only with --dockerfile | the name of the context directory | --name web |
| -o DIR | directory where compose.yaml and the scripts go, relative to the current directory (must not be empty) | nanos | -o out |
| --ops-home DIR | like OPS_HOME of ops: the folder that holds .ops | $OPS_HOME, then the home folder of the user | --ops-home /home/runner |
| --seconds N | how long each service is observed (must be greater than 0) | 30 | --seconds 90 |
| --pull | pull the images that are missing on this machine | off | --pull |
| --force | replace package folders, a compose.yaml of ops and the scripts of an earlier run; a compose.yaml that is not of ops, and a create-volumes.sh or post-up script that the tool did not write, are never replaced | off | --force |
| --strict | exit with status 2 if the report has an unsupported item | off | --strict |
| --volumes | keep the data of named volumes of the compose file in ops volumes (section 11); without it nothing changes | off | --volumes |
| --short-names | write dns_search: [service] in compose.yaml so a service is reached by the package name (db) and not only as db.service; read only by an ops that includes nanovms/ops#1815 (master since 2177c54), where it is already the default; a released ops (up to 0.1.47, read from its source, not run) ignores it | off | --short-names |
| --exercise [SVC=]REQ | ask the program for something once it is up so the files it opens only to answer are carried: /health is asked of the first exposed port; http://container:9000/ping names the port; can be repeated; SVC= limits it to one service | none | --exercise web=/admin/login/ |
| --exercise-host [SVC=]HOST | send HOST as the Host header of the --exercise requests (for a framework that answers 400 to a host it does not allow); at most one per service; one without SVC= is for the services that have none of their own; the front page request keeps the address of the container; --exercise-cmd is not touched | none | --exercise-host web=localhost:8000 |
| --exercise-cmd [SVC=]CMD | run a command here once the program is up, for a program that does not speak HTTP; it sees DOCK2NANO_HOST and DOCK2NANO_PORT | none | --exercise-cmd 'web=curl -s http://$DOCK2NANO_HOST:$DOCK2NANO_PORT/' (the shape is from the usage text; this exact line was not run) |
| --with SERVICE | start this service for the observation of the others, as if each had it in depends_on; can be repeated; it is also listed before them in compose.yaml | none | --with db |
| --no-with | start no service for the observation of another (neither depends_on nor --with); cannot be used with --with. Without it, a service that lists no depends_on and stops with an error is observed once more with others running, at most 5 containers for it, and the report suggests the depends_on to add (nothing is changed) | off | --no-with |
| --command SVC=CMD | replace the command of this service before the observation, so the observation and the package run CMD (read as a string; $VAR is taken from the environment of the tool and then from the .env beside the compose file, as for the other values, and $$ escapes it); the file is not changed; once per service; an entrypoint stays and receives CMD as arguments; a package taken whole from the hub does not run CMD (the report says so); the report names the program and the number of arguments of the old and the new command, not the arguments | none | --command 'api=uvicorn app.main:app --host 0.0.0.0 --port 8000' (from docs/manual-changes.md) |
| --no-hub | never read the hub of ops packages (https://repo.ops.city); without it the hub is read only for a program that did not start as one process; only its environment variables are taken from the closest package; --no-hub also turns off the table of start modes of this tool (hints/hub-tables.yaml, single_process), which is not the hub | off | --no-hub |
| --no-jdk-libs | carry only the .so files of the JDK that the observation opened; without it, when the program is a <home>/bin/java, every .so file of <home>/lib and <home>/lib/server (JDK 9 and later), <home>/lib/<arch> and <home>/lib/<arch>/server (JRE 8) and <home>/jre/lib/<arch> and <home>/jre/lib/<arch>/server (JDK 8) is carried (the report says how many); none of the JDK 8 layouts was measured on a run | off | --no-jdk-libs |
| --carry-copied | also put in the package what the COPY and ADD of the Dockerfile put in the built image, also when the observation did not use it (see "Files of COPY and ADD" below) | off | --carry-copied |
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
| --repair | copy the missing files (kinds sharedlib, missingfile, jdklib and configmissing) from --image into the sysroot of --package; a path is refused, with the reason printed, when it is not absolute, has a .. element, is under /proc, /sys or /dev, is /etc/hosts, /etc/hostname or /etc/resolv.conf, or leads out of the sysroot through a link; a file that is in the package already is left as it is | off | --repair |

--package and --image without --repair, and --repair without both, are usage errors. Exit status of diagnose: 0 when no known failure was found or every finding was repaired (a file that was in the package already is not a repair), 1 when a finding remains (a finding that cannot be repaired, a repair that did not work, or a repairable finding without --repair) or when the console cannot be read, 2 on a usage error (cmd/diagnose.go). The catalog of kinds (12) is the table in section 7 and in docs/diagnose.md; the two tables are the same list as internal/diagnose. See docs/diagnose.md.

## 5. Reading the report

The report is printed on stdout after the progress lines. Progress, warnings and errors go to stderr ("SERVICE: building ...", "SERVICE: observing IMAGE for N seconds", "SERVICE: warning: ..."). The same warnings of the observation come back in the report as "note observe" lines.

Layout (internal/gen/report.go): first the review line, then "project:" items, then one block "service NAME:" per service. Inside a block the lines are grouped by kind in this order: unsupported, approximated, note, observed. Each line is "  KIND KEY: message". Lines are not wrapped.

- unsupported: something that was not converted or that may not work. Read each one. With --strict they make the exit status 2.
- approximated: a guess of the tool. Check the value.
- note: information about what was done.
- observed: what the observation saw (the program, the configuration files, the files created at runtime).

### Notes that exist (what to do about each)

The texts below are shortened; the full wording is in internal/gen/gen.go, internal/gen/hub.go and the card packages under internal/spec (dotnet, nodelaunchers, supervisors, inits, and apache, django, uvicorn and gunicorn for the suggested commands). Every item named here was seen in a real report unless marked.

| line | what to do |
| --- | --- |
| observed program: program PATH and N arguments, which are in package.manifest (observed from the image; the choice of the program is an estimate) | open package.manifest and check the program and its arguments; if wrong, say the command with --command |
| observed configuration files: files the program reads that you are likely to replace | these files are in the package as they were in the image; replace the ones you want to change |
| observed created at runtime: files the program created while it ran | they are carried as they were at the end of the observation; a fresh start may not make them |
| note observe: port N could not be asked for / | the program did not accept a connection on that port (refused, or no connection within 2 seconds; the answer to the request is not read); use --exercise or --exercise-cmd, or raise --seconds |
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
| approximated volumes[N]: named volume ... is kept in the ops volume ... (only with --volumes) | run create-volumes.sh before ops compose up |
| note kept volumes (only with --volumes) | what a kept volume holds and does not do; read it once |
| unsupported volumes[N]: ... it is not kept, no volume is mounted: REASON (only with --volumes) | the data of that volume is lost at each restart; the reason is in the line |
| note jvm passed over | the first JVM only starts the program as a second JVM (GlassFish asadmin); the package runs the second directly; what the first did besides is not run |
| note jdk native libraries: the .so files of the JDK that the observation did not open are carried too (DIR; N files in all) ... | nothing to do; --no-jdk-libs turns it off |
| note launcher passed over: the commands passed over were A, then B (outermost first), and the package runs the command they started | read the original commands in the CMD or ENTRYPOINT of the Dockerfile; what the commands passed over did is not run |
| note init passed over | an init (tini, dumb-init) was replaced by the program it started; signals it forwarded are not forwarded |
| note hub ..., approximated hub, unsupported hub result | the hub of ops packages was consulted because the program started child processes; see "hub notes" below |
| note address wait | exec_wait_for_ip4_secs is set in the manifest (measured on nginx only) |
| note post-up script | a script written next to compose.yaml that you run yourself after ops compose up (hub postgres) |
| note start order, name at start, service names, bare names, environment, package name | explain start order, how services find each other, and that environment variables of one service stay set for the ones after it (ops compose reads all packages into one configuration); read them when services talk to each other |
| note dotnet | the program is a .NET one; see section 9 (signal 11) |
| approximated user: the program ran as uid U (gid G) ... | uid and gid are set in the manifest; a nanos that does not read them (release 0.1.56) runs the program as root; a program that refuses root or depends on file owners may not work |
| approximated working_dir | cwd is set in the manifest as observed |
| approximated uname: the package has .../lib/rt.jar, the class library of a JDK 8 or older ... | uname.sysname Linux is set in the package manifest, so that such a JVM does not stop with "Platform not recognized"; every program of the guest sees Linux, and with an ops older than nanovms/ops#1816 the setting can also reach the services started after this one |
| approximated ports: reachable at NAME and at the address of the instance; not forwarded to the host | ops compose does not forward ports; use the address of the instance |
| approximated restart, depends_on | the policy or condition is kept as start order only |
| unsupported processes: the program started N child processes while it was observed (fork/clone) | nanos has no fork: the program may not start. Find the option of the program that runs it as one process and give it with --command SVC=CMD. For some programs the line says which command to copy (django, uvicorn, gunicorn, apache2, nginx); django, gunicorn with uvicorn workers and httpd are applied by the tool without a flag, see "Start modes" |
| unsupported launcher, launcher child, supervisor, init kept | npm, yarn, a process supervisor or an init was the program: run the program it starts directly (command: in the compose file, or --command with entrypoint: [] ) |
| unsupported also ran beside the program, program is a waiter, commands not run | the shell started several programs and the tool took one: the others are not run; say the real command with --command, or make a second service |
| unsupported observation: the container stopped with status N before the end of the observation | what was observed is not a running server; the first lines of its log are in the message; fix the cause (a variable, a config, a service it needs: --with) and convert again |
| warning: the .env file beside the compose file is not read: ... | the .env could not be read (larger than 1 MiB, not a regular file; a directory too, which docker compose ignores without a word) or parsed (the line is named; docker compose stops with an error where the tool only warns); the variables it holds are not set for the build section, which may then be wrong |
| warning: the .env file beside the compose file uses variables that are not set on this machine; they became empty: A, B | an entry of the .env uses ${A} and neither the environment nor an entry above it sets A; set it |
| warning: build.context (dockerfile, target) uses the variable V, which is not set; it is replaced by an empty string | as docker compose does; set V or give a default (${V:-x}) |
| error: service S: build.context: invalid interpolation format: ${1} (or build argument NAME: ...) | a ${ in a build field or a build arg whose body is not a variable expression (${1}, ${}, ${A B}), as in docker compose. A $ that is not followed by a name, { or $ is kept as a literal dollar sign, also as in docker compose |
| hint: docker could not pull NAME as an image. If NAME is a named build context ... | printed below a failed docker build when docker tried to pull a bare name: the Dockerfile has COPY --from=NAME (or FROM NAME) and NAME is a named context (docker build --build-context NAME=DIR, build.additional_contexts) that this tool does not pass to docker; the text says "NAME is a named build context of this service" when the compose file lists it, and "NAME is the image: of the service S" (no named context) when another service of the project has it as image:, which the tool does not tag. Build the image yourself and convert from it |
| unsupported dockerfile: not converted: line N: ... | an instruction or option the Dockerfile parser does not model; check by hand what it sets |
| warning: ports[N] (volumes[N]) is left out: its FIELD is not valid after the variables are expanded | the variable of a port or a volume left it malformed (a port that is not a number, an empty source or target); set the variable in the environment or in the .env beside the compose file |
| warning: ports[N].published (volumes[N].source, ...) uses the variable V, which is not set; it is replaced by an empty string | as for build fields; the values of ports, volumes, environment, command and entrypoint read the .env beside the compose file too |
| unsupported volumes, networks, network_mode, healthcheck, replicas, ports (protocol, range, host address) | nanos or ops compose cannot do it; the message says what happens instead (one instance, bridge ops0, no healthcheck) |
| unsupported user, working_dir | the user or directory of the file could not be applied; the message says what is done instead |

### The hostname note

The tool names the machine after the package name with "-host" added and writes /etc/hostname and a line for it in /etc/hosts, because nanos names the guest after its address and a program that looks up its own host name (WildFly, ASP.NET) fails otherwise (docs/limits.md, "The name of the machine"). What to do: a program that announces the address of its own host name (Cassandra, the default advertised listener of Kafka, RabbitMQ and Hazelcast node names) is expected to announce loopback; set its advertised address to PACKAGE.service. Peers reach a service as PACKAGE.service (and PACKAGE alone with an ops since 2177c54).

### Hub notes

Start modes. A row of the table single_process of hints/hub-tables.yaml can give arguments that make a program run as one process (httpd: -DONE_PROCESS). When the program was observed started with exactly the arguments of the row (httpd -DFOREGROUND, what httpd-foreground runs), started child processes, and the service has no command (neither --command nor command: in the file) and no entrypoint, the service is observed again with the arguments added after the program name, and the package runs that way. This adds one more observation of the length of --seconds to the conversion of the service, and the service is observed with fresh copies of its read-write binds (a bind that another service mounts keeps its copy, and a note says that the second observation started from what the first left). The report has the item "start mode" (approximated) with the evidence of the row, and says it was measured on one image only. A command of the user wins: the table is not applied and the item says so. --no-hub turns the table off. apache2 (Debian images, apache2-foreground) is a row that is only a suggestion, see the item "processes". Two rows REPLACE the command (start_command: single_process): django (the development server gets --noreload) and gunicorn with the worker class of uvicorn (the command becomes uvicorn APP --host H --port P --workers 1); the command is built from the observed command line by the same code that builds the suggestion, so no --command is needed for them. An entrypoint of the image stays and receives the command (django: python3). The item "start mode" says that the command was replaced and gives the evidence; when no command can be built (another worker class of gunicorn, an option the tool does not know) the item says it was not applied and the suggestion stays. django still needs a probe with an allowed Host (--exercise-host).

For a program that did not start as one process the tool reads the hub of ops packages (unless --no-hub). It takes only the environment variables of the closest package, never its arguments; the files stay the ones of your image. The report names the package, its digest and how its version differs from yours ("approximated hub"). If no directive for one process is known for that program the line "unsupported hub result" says the package is as it was observed (real example: GlassFish and SonarQube rows).

What is kept on disk. The list of the hub is kept for 24 hours in the cache folder of the user (on Linux $XDG_CACHE_HOME/dock2nano, or ~/.cache/dock2nano). Each package tarball that was downloaded is kept in its folder tarballs/, named by its sha256, and is not downloaded again; the digest is checked at every use and a file that does not match is downloaded again. A tarball can be several hundred MB and old versions are not removed: delete the folder to get the space back. A temporary file that a killed download left there is removed after a day, and when the folder cannot be written (no space, a quota) the tarball goes to the temporary directory of the machine.

### Files of COPY and ADD (--carry-copied)

A package holds what the observation saw the program use. A file that is read only later (a template of a page nobody asked for, a module imported on one request, a configuration read on reload) is missing. With --carry-copied, for each converted service built from a Dockerfile (build: of the compose file, or --dockerfile), the tool also copies out of the built image what is at the destinations of the COPY and ADD instructions of the stage that is built (build.target) and of the stages it is built FROM. Without the flag the report, the plan and the package are as before.

- A FROM with a variable is read with the ARGs before the first FROM, build.args or --build-arg, and TARGETOS and TARGETARCH of the built image. When a value is not known and the FROM may name a stage of the file, the report says that the COPY and ADD of that stage are not carried.
- A COPY --from=... is covered when it is in one of those stages; the COPY of a stage that is only the source of a --from is not. ADD of a URL or of an archive gives what is at the destination in the built image. With ADD of a git source (git@, a .git URL, a URL with #ref) or with --unpack=true the names of the files are not known; with --unpack=false an archive keeps its name. A default of an ARG before the first FROM also replaces TARGETOS and TARGETARCH there, and an ARG there with no default and no value given is unset.
- A relative destination is resolved with WORKDIR (the one of the base image when needed, which is known only if that image can be inspected on this machine). ARG and ENV are expanded with the values of the Dockerfile, of build.args or --build-arg, and, for a name the Dockerfile does not set, of the ENV of the built image. A destination that cannot be resolved is named in the report.
- A file removed or moved by a later step is not in the built image and is not added.
- A directory of the system is never carried whole, because it holds the files of the base image. These are: /, /bin, /boot, /etc, /etc/ssl and everything below it, /home and each /home/NAME, /lib, /lib32, /lib64, /libx32, /media, /mnt, /opt, /root, /run, /sbin, /srv, /tmp, /usr, /usr/bin, /usr/include, /usr/lib, /usr/lib32, /usr/lib64, /usr/libexec, /usr/sbin, /usr/share, /usr/src, /usr/local and its bin, etc, include, lib, sbin, share and src, /var, /var/cache, /var/lib, /var/log, /var/run, /var/tmp, /var/www, each directory directly under /lib, /usr/lib and /usr/local/lib, and every directory named site-packages or dist-packages. Only the files that the sources name are carried: the files of the build context for a source of the context, the last element of the path for --from and URLs (the whole path with --parents). A source that does not tell is reported as not carried: with --from a directory is looked up by its own name, and the report says that the names of its files are not known; an archive of the context that ADD unpacks leaves the names of that instruction unknown. Any other directory is carried with everything it has, also what the base image or a RUN put there.
- The names of the files of a source are not known with --exclude, and, for a directory or a pattern of the context, when the .dockerignore (the one beside the Dockerfile, else the one of the context) uses more than plain paths, *, ? and a leading **/ (an exception with !, for example). A file that the instruction names is carried in any case.
- ONBUILD COPY and ONBUILD ADD of a stage that another is built from are not carried, and the report says it. ONBUILD of an external base image is not looked at.
- Files that are in the package already are not replaced. Relative links that stay inside the destination are kept, and the report names those that lead to nothing in the package once every destination is in it (as a note when they lead to nothing in the built image either); other links, a destination reached through a link, /proc, /sys, /dev, and paths under a bind mount, a tmpfs (of volumes or of the tmpfs key) or a volume with nocopy of the service are not carried.
- When the JVM of the service was replaced by a glibc one, JAVA_HOME of the built image and what else the replacement does not take from it (the system directories) are not carried, and the report says it.
- At most 10000 files and 512 MiB for one service; a destination that does not fit in what is left is left out whole, and one that does fit after it is still carried; after a named file that does not fit, the other names of that instruction are not looked up, and once a limit of the service is reached nothing more is. The archive read for one destination is at most 1 GiB and 100000 entries. One destination or named file has 2 minutes and all of one service 10 minutes. An image that cannot be read is reported for the destination, of which nothing is added.
- base_volume_sz counts the added files.
- The report has, for each instruction, the files added with their sizes (never their content), and "unsupported carry-copied" lines for what was left out (with --strict they make the exit status 2). Files made by RUN are not covered unless they are under a carried destination. A service with image: only has a line that says there is nothing to carry. A package of the hub used whole gets nothing.

The files added were not seen in use, so anything in them that is secret (a .env copied by "COPY . .") ends up in the package, as it is already in the image.

### What is never silently dropped

Parts of the compose file that are not converted appear as "unsupported" lines (top-level keys, service keys, volumes, networks, healthchecks, replicas, ports). Instructions of the Dockerfile that the parser does not model appear as "unsupported dockerfile". Variables of the file that are not set on this machine appear as notes ("variables used in the file are not set on this machine and became empty"). A file the observation could not copy appears as "note observe: not carried". What the program did during the observation but ran only once (children, scripts, commands that ended) appears as unsupported or note lines. What the report cannot say: code the program did not run while it was observed (docs/limits.md, "Code never run during the observation").

## 6. Worked examples

The results are from docs/top30.md ("Java and .NET again, with kvm and the fixes") and docs/limits.md. Each program was run once or twice, so they are not rates. "200" is the strict probe of the CI rows: after ops compose up, the address of the instance is asked on the port up to 60 times (24 in the older workflows), and an HTTP 2xx or 3xx is green; a 4xx or 5xx is "reached, not a success".

### A Java server that answers 200: WildFly (a shell script as entrypoint)

The image jboss-dockerfiles/wildfly (commit 2c70dcb0) starts /opt/jboss/wildfly/bin/standalone.sh, a shell script that starts java as its child. Command used, from a clean Dockerfile, no flags beyond the usual:

    dock2nano convert --dockerfile Dockerfile --context . --name wildfly -o out --pull

The tool sees the script as the program, notices the shebang, and takes java instead. The report line (real format, from the activemq row of runs 46166550047 and 46168547965, the same rule applied to another script):

    note observe: the program started was the shell script /usr/local/bin/entrypoint.sh (interpreter /bin/bash); the process it ran, /opt/java/openjdk/bin/java, is taken instead; what the script ran besides it is not run

For WildFly the report says the shell script is /opt/jboss/wildfly/bin/standalone.sh (interpreter /bin/sh) (docs/top30.md). It also prints the machine name note (WildFly needs it: InetAddress.getLocalHost() failed without it) and, in the report of an earlier code version, "unsupported processes: the program started 55 child processes ..." (the shell and java start helpers). Result: wildfly-a answered 200 in runs 46158057808, 46166550047 and 46168547965 (one row each). Without the shell-script rule the program was the script and the instance stopped with a general protection fault in the kernel, ip timeout 3 of 3 (run 46150843303).

What to do after reading it: nothing is needed to start; if your script set variables or ran a setup step, check that the package has what it produced ("observed created at runtime").

### A Java server that starts a JVM: GlassFish

The image runs "asadmin start-domain --verbose"; asadmin starts a first JVM that starts the server as a second JVM. On nanos the first cannot start the second (posix_spawn error 38). The report of the row has "launcher passed over" and (from run 46166550047) the note "jvm passed over":

    note jvm passed over: the image starts a JVM that only starts the program as a second JVM and waits for it (a JVM of a known launcher, as the command line client of GlassFish). nanos has no fork, so the first JVM cannot start the second: the package runs the second JVM, the program the first one started, directly (in package.manifest). ...

Result: glassfish-a and -b answered 200 in runs 46158057808, 46166550047 and 46168547965. Only the launchers in the table (appserver-cli.jar, AdminMain) are covered; other images whose first JVM starts a second one are not measured. In the older run 46155589628 (before the rule) the console said "JVM failed to start: java.io.IOException: Cannot run program ... posix_spawn failed, error: 38 (Function not implemented)" and the instance never answered.

### A Java server that needs build arguments: Keycloak through a compose file

Keycloak's Dockerfile needs KEYCLOAK_VERSION. The tool reads build arguments from a compose file (build.args), so write a compose file next to the project; your own Dockerfile stays unchanged. With --dockerfile the same value can be given with --build-arg KEYCLOAK_VERSION=VALUE. The workflow of the rows (top30.yml) writes this, and the command that converts it:

    services:
      keycloak-a:
        build:
          context: quarkus/container
          dockerfile: Dockerfile
          args:
            KEYCLOAK_VERSION: "26.8.2"
        command: ["start-dev"]

    dock2nano convert -f d2n-compose.yml -o out --ops-home "$HOME" --pull --seconds 90

(the exact dockerfile path in the row is computed relative to the context; --seconds 90 is the value of the rows that answered). The command was given in the compose file as "command: [start-dev]", not by a flag. A build argument that uses a variable that is not set is warned: "warning: build argument NAME uses the variable V, which is not set; it is replaced by an empty string".

Report of the row keycloak-b (run 46154898219): observed program /usr/lib/jvm/java-21-openjdk-.../bin/java and 34 arguments, approximated user uid 1000, many "note dockerfile: ... holds a variable" lines (labels and ARG), "note vanished: 18 files". Results: keycloak-b answered 200 in run 46154898219; keycloak-a started with no answer there (NoSuchFileException for a jar that the observation had only seen in a stat); keycloak-a answered 200 in runs 46158057808 and 46166550047 with --seconds 90 (one run each; it is not shown that the time was the cause). Not measured: other Keycloak versions.

### A program with children that cannot run: SonarQube

SonarQube starts Elasticsearch as a child of its application JVM. The report of the row has:

    unsupported processes: the program started 8 child processes while it was observed (fork/clone); nanos runs a single process and has no fork, so the program may not start or may not work; threads are fine. Many servers have an option to run in one process (for example no master process); see the documentation of the program
    unsupported hub result: no directive for one process could be set in the configuration file (and the arguments of the recipe are never applied), so what was seen when the program was observed is not addressed: the program started 8 child processes (fork or clone) and nanos runs one process. The package is as it was observed

The tool wrote the package and the commands anyway. Result: ip timeout 3 of 3 tries in runs 46150843303, 46153712267, 46166550047 and 46168547965. The console has "Failed to launch process [ElasticSearch]" and "Cannot run program ... posix_spawn failed, error: 38 (Function not implemented)". diagnose names it "noprocess" and says it is not repairable and that SonarQube has no known single-process setting (docs/limits.md, "SonarQube starts a child process": open). The excerpt of the report is from the artifact of an earlier row (run id not recorded here); the outcome is from docs/top30.md.

### A .NET program that fails with signal 11

ASP.NET programs (the sample aspnetapp, btcpay) started their machine and stopped. The console has:

    *** signal 11 received by tid 2, errno 0, code 1
        fault address 0x101480020
    lastvector: 000000000000000e (Page fault)

(from internal/diagnose/testdata/signal11_aspnet.txt, a copy of a console of the rows). The report has the note "dotnet" with the counts of the 9 measured rows. Results: run 46148940246: aspnet-hn-b 200, aspnet-hn-a and -c signal 11 in all 3 tries; run 46154261699: btcpay-a, -b, -c signal 11 in 3 of 3 tries each. Running

    dock2nano diagnose --console console.txt

prints a block "finding 1: signal11" with the line of the console, the meaning "the program was stopped by signal 11 (a page fault) and had not printed "Now listening". The cause is not understood." and the advice "Not repairable. See docs/limits.md ...; some rows answered 200 and others stopped, so running ops again may help but is not a fix." and the last line "1 finding, 0 repaired, 1 remaining" (text from internal/diagnose and cmd/diagnose.go; this output was not captured from a CI run). Exit status 1.

## 7. When it does not start: the diagnose loop

1. Run ops as printed in "Next steps".
2. Save the console of the instance. The console is not in the output of "ops compose up" (that output has only lines of ops); take it from "ops instance logs INSTANCE" (the rows save it as console.txt this way; "ops instance list" lists the instances). Do this after an ip timeout too, while the instance is listed:

       sudo env OPS_HOME=... ops instance logs INSTANCE > console.txt

3. Run diagnose without --repair:

       dock2nano diagnose --console console.txt

4. Read each finding: the line of the console, the path, the meaning and the advice. A failure that the console shows many times is one finding.
5. If a finding is repairable, copy the files from the image into the package:

       dock2nano diagnose --console console.txt --package PACKAGE_DIR --image IMAGE --repair

   PACKAGE_DIR is the folder under .ops/local_packages/ARCH/ that holds sysroot/; IMAGE is the image that convert built (the CI rows tag it top30-NAME). Existing files are left as they are, so the command can be run again.
6. Run ops again (ops compose down first if the instances are up, from the folder of compose.yaml). diagnose does not know whether the repair is enough: a copied file may be followed by the next missing one.

The CI workflow of the rows runs this loop for rows marked diag (top30.yml): diagnose without --repair, diagnose --repair, ops compose down, ops compose up again, and a probe again. It runs it only after a started instance that did not answer the probe. It does not run it for a row where ops compose up fails with ip timeout in all its tries: the step ends there. For such a row save the console with "ops instance logs NAME" after the ip timeout and give that file to diagnose; the up.log of ops (the output of ops compose up) holds only lines of ops, so diagnose answers noboot for it. Use the up.log only when the console is empty. The real result of that loop on Halo is in the halo example below (run 46179406104) and in docs/diagnose.md.

### The payara example (docs/diagnose.md)

Console of one line: ": error while loading shared libraries: libjli.so: cannot open shared object file: No such file or directory". Without --repair diagnose prints "finding 1: sharedlib", the evidence line, "path: libjli.so", the meaning, the advice (JAVA_HOME may be a link: see docs/limits.md "A directory that is a link") and "repair: not tried (give --repair with --package and --image)", then "1 finding, 0 repaired, 1 remaining" (exit 1). With --repair the last lines have the form "1 finding, 1 repaired (sharedlib libjli.so), 0 remaining" and "dock2nano did not run ops: run ops again to see whether the repair is enough." (exit 0; shown by format only, docs/diagnose.md). The conversion itself now keeps a linked directory as a link, and payara-a and -b answered 200 without the repair (runs 46158057808, 46166550047, 46168547965).

### The keycloak example

The missing-file case: the console has "java.nio.file.NoSuchFileException: /opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar". The kind is "missingfile", repairable when the image has the path; the advice says that a file the observation only looked at (a stat) is not carried, and to run the conversion again with --exercise so the program opens it. The line is from internal/diagnose/testdata/missingfile_keycloak.txt (a copy of a console of run 46154898219).

### The halo example

The console ends with "java.lang.UnsatisfiedLinkError: no extnet in system library path: /opt/java/openjdk/lib". The kind is "jdklib": libextnet.so is loaded only on nanos (Netty uses NIO there; under docker it uses epoll), so the observation never opened it. --repair copies it from the image. Real run of that repair: run 46179406104 (check/diag-halo, jobs halo-r1 and halo-r2): diagnose printed "finding 1: jdklib", --repair printed "repair: copied /opt/java/openjdk/lib/libextnet.so" and "1 finding, 1 repaired (jdklib /opt/java/openjdk/lib/libextnet.so), 0 remaining"; after ops was run again Netty started on port 8090 and GET / answered 404 in all 60 tries (the printed lines are in docs/diagnose.md). The conversion now carries every .so file of the JDK lib directories when the program is the java of a JDK (note "jdk native libraries"; the flag --no-jdk-libs turns that off): run 46177990226 (check/java-r7, with the rule) has halo-a answering 404 in 60 of 60, with no UnsatisfiedLinkError in its job log. 404 is not a green by the strict probe. Halo rows before the rule: started, stopped with the error (runs 46155342940, 46158057808); no answer, 000 in 60 of 60 (runs 46166550047, 46168547965).

### The signatures in one place

| kind | what the console shows | repairable |
| --- | --- | --- |
| sharedlib | "error while loading shared libraries: NAME: cannot open shared object file: No such file or directory" | yes, if the image has the library under /lib, /usr/lib or /opt |
| missingfile | java.nio.file.NoSuchFileException: /path, or java.io.FileNotFoundException: /path (No such file or directory) | yes, if the image has the path |
| jdklib | java.lang.UnsatisfiedLinkError: no NAME in system library path: DIR | yes, if the image has DIR/libNAME.so |
| noprocess | "posix_spawn failed, error: 38 (Function not implemented)", "OSError: [Errno 38] Function not implemented", or "Cannot run program" | no: run the program as one process (--command) |
| kernelcrash | "no fault handler", "lastvector: 000000000000000d (General protection fault)" and "type: kernel" close together | no: check if the program is a shell script |
| signal11 | "*** signal 11 received" with "(Page fault)" and no "Now listening" | no |
| dotnetmemory | "Failed to load System.Private.CoreLib.dll" followed by "Out Of Memory" | no: more memory is a try, not a measured fix |
| hostname | java.net.UnknownHostException: HOST, or "HOST: Temporary failure in name resolution" | no: check etc/hostname and etc/hosts, or use PACKAGE.service |
| noboot | the "ip timeout" line of ops and nothing else but other lines of ops (including "couldn't find mac" and "mac is an empty string"); the file holds only ops lines, so it says nothing of what the guest printed | no: give the console of ops instance logs instead; if that is empty too, check ops, nanos, kvm; with ops 0.1.47 and earlier see docs/limits.md, "ip timeout from ops", else run ops again |
| gofork | "fork/exec PROGRAM: function not implemented" (Go) | no: the program starts a child process; no fork in nanos |
| configmissing | "...: open /abs/path: no such file or directory" (Go) | yes, if the image has the path; if not, it is probably a bind mount of the compose file: convert with -f |
| envinvalid | "Invalid environment variables: [" and the list of names | no: give the variables in the compose file |

"No known failure found" means the console shows none of these, not that the program works.

## 8. Using it in CI

The workflows of this repository (.github/workflows):

- ci.yml (on push, pull request, workflow_dispatch; ubuntu-24.04): gofmt check, go mod tidy check, go vet, go build, go test ./... .
- integration.yml (on push, workflow_dispatch): go test -tags integration for internal/docker, internal/observe and cmd, with docker, and uploads the traces.
- compose-up.yml, top30.yml, petclinic*.yml, survey*.yml, e2e.yml: convert real projects and, with ops, run them. compose-up.yml converts the docker/awesome-compose samples with --pull --seconds 90 (docs/coverage.md).

The pattern of a row (top30.yml): build the tool, build ops from source (master 2177c549), take the nanos kernels and the dns package with the action .github/actions/nanos-runtime (shared as an artifact and fetched again when older than 24 hours; jobs that start together without a fresh copy each fetch it, and ops itself still reads the 7 bytes of latest.txt at every invocation; "ops update" is not used in CI, it downloads the whole ops binary at every run), and share the hub packages that the tool keeps with .github/actions/hub-tarballs, convert, run the printed "ops compose up" command (up to three tries), find the address in "ops instance logs", probe the port, save console and report as artifacts, and for the rows with diag run diagnose.

kvm (docs/top30.md): the runner of GitHub has /dev/kvm: a probe on the branch mut/kvmprobe (run 46149800711) showed /dev/kvm present, kvm_amd loaded, AMD EPYC 9V74, and qemu with accel=kvm answered "kvm support: enabled". The rows make it usable with a udev rule written by the workflow:

    KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"

and run qemu through a wrapper at /usr/local/bin/qemu-system-x86_64 that changes "-machine q35" to "q35,accel=kvm" and "-cpu max" to "-cpu host" and then runs /usr/bin/qemu-system-x86_64. The wrapper exists because ops compose does not set the accelerator itself. It is a measurement device of the rows, not a part of the tool.

A template for your own CI is in examples/ci (README.md and github-actions.yml). Its loop is scripts/verify.sh: ops compose up in the background, a probe (an HTTP status 2xx or 3xx, or an open port), and when it does not answer the console is saved, dock2nano diagnose reads it (with --repair when VERIFY_PACKAGE and VERIFY_IMAGE are set), and ops runs again, up to TRIES attempts. The last line is "VERIFY result=ok|fail|usage tries=N probe=..." (usage is exit status 2, a wrong argument). A green probe does not prove that the program works. The script is fetched by the template from the dock2nano repository at the commit you pin. .github/workflows/verify-example.yml tests it (shellcheck, stubs, the fetch step of the template; two rows with ops and kvm on feat/ci-example, main, mut/ci-rows-* branches and by hand); it runs on a push to feat/ci-example, main and mut/ci-** when scripts/verify.sh, scripts/test-verify.sh, examples/ci, cmd/diagnose.go, internal/diagnose or the workflow file itself change, and by hand.

Rules of this project for the CI: build, test, gofmt and vet run in GitHub Actions of the fork, not on a local machine.

To add a program to the corpus of real traces (the test that guards the choice of the program), see docs/corpus.md: keep the strace with DOCK2NANO_KEEP_TRACE, reduce it with scripts/reduce-trace.py, write the expected program from the manifest of a row that answered, and run the CI of the fork.

## 9. Known limits on one page

Details and evidence in docs/limits.md.

- Several processes. nanos has one process and no fork (docs/limits.md, "No fork"): gunicorn workers, npm and nodemon, the Django autoreloader, supervisors (s6, runit, supervisord) and servers that start a child (SonarQube, "SonarQube starts a child process") do not run as they are. Remedy: run the real program in one process with --command (for the Django autoreloader, uvicorn, gunicorn with uvicorn workers, haproxy, uwsgi, puma and apache2 of the php images the tool does it itself, see "Start modes"; for node cluster, supervisord, php-fpm and gunicorn with a sync worker there is no single-process form that was found, see docs/limits.md); the tool prints the known single-process commands in the "unsupported processes" line. Init wrappers (tini, dumb-init), launcher JVMs of the table and shell scripts are passed over by the tool.
- .NET 11 signal 11 ("A .NET program stops with signal 11"): open; the cause is not known; some rows answer 200, others stop in all tries.
- No /tmp by default: the package gets an empty /tmp only when the tool decides it needs one ("note tmp").
- Hostnames ("The name of the machine", "ops-dns answers only .service names"): the machine is named PACKAGE-host; peers are reached as PACKAGE.service, and by the bare name only with an ops since 2177c54.
- Native libraries of the JDK ("Native libraries of the JDK that the observation did not open"): the observation opens only the .so files that the program loads under docker, and a program can load another one on nanos (libextnet.so of Netty). For a program that is the java of a JDK the tool carries every .so file of <home>/lib and <home>/lib/server and says how many (note "jdk native libraries"); --no-jdk-libs carries only the opened ones. With the rule halo-a answers 404 (run 46177990226), not a green; the rule covers no other directory than those two.
- Build arguments: a Dockerfile that needs ARGs without defaults must be given them in a compose file (build.args) or, with --dockerfile, with --build-arg NAME=VALUE (can be repeated; with a compose file it is an error). See docs/limits.md, "ActiveMQ and Keycloak need build arguments: a compose file". Before docker build the tool prints one warning for each ARG without a default that is not given. The value of --build-arg is passed as written, a $ in it is not read as a variable. The warnings come from reading the Dockerfile and the context; none of them runs a build, and none stops it.
- The observation sees only what runs: code that is not run during the observation is not carried ("Code never run during the observation"); use --exercise, --exercise-cmd and --seconds to make the program run more.
- Volumes are not converted unless --volumes keeps named ones (section 11); networks, replicas and healthchecks are not converted (printed in the report).
- Programs run as root on nanos; uid and gid are set in the manifest only for a nanos that reads them (release 0.1.56 does not).
- With compiled code the petclinic application crashes or fails to deploy on nanos; the cause is open and the workaround is -Xint by hand.
- ip timeout from ops can appear although the guest has an address. With release 0.1.47 and earlier it is a bug of ops (docs/limits.md, "ip timeout from ops"): use the nightly ops or one built from master, install it again after "ops update", or use the arp wrapper of that section.

## 10. Programs tried

From docs/top30.md, "Java and .NET again, with kvm and the fixes", the section "The 33 rows with kvm on the code of a437109" and the section on the rows with a build before docker build (rows, outcome and run id as written there or read in the job logs of the run; no rate added). Most rows are one or two runs, so these are outcomes, not rates. A green means the strict probe; 403 and 404 are not green. Several rows needed work before docker build (a build of the project, an archive downloaded, a compose file with build arguments); the table of docs/top30.md says which.

| row | outcome | run id |
| --- | --- | --- |
| wildfly-hn-a, -b | 200 (with --command naming java, before the script rule) | 46148940246 |
| wildfly (no --command, with the script rule) | 200 | 46153712267, 46158057808, 46166550047, 46168547965 |
| aspnet-hn-a, -c | signal 11 in all 3 tries | 46148940246 |
| aspnet-hn-b | 200 | 46148940246 |
| aspnetapp, DOTNET_GCHeapHardLimit=0x20000000 | gc-a 200 after one signal 11, gc-c 200 at the first try, gc-b signal 11 in 3 of 3 | 46149673710 |
| aspnetapp (.NET 9 sample) | no answer in 3 of 3 rows, "Out Of Memory" | 46149673710 |
| openliberty | 200 (1 of 1) | 46150843303 |
| openliberty-a, -b | 200 | 46155342940 |
| tomcat | started, GET / 404 in 60 of 60 | 46150843303, 46153712267 |
| sonarqube | ip timeout 3 of 3 | 46150843303, 46153712267, 46166550047, 46168547965 |
| spring-guide | 200 after ./mvnw package and jar extraction before docker build | 46153712267 |
| quarkus-gs | started, GET / 404 in 60 of 60, after mvn package | 46153712267 |
| helidon-a, -b | 200 | 46154261699 |
| petclinic-kt-a, -b | 200 | 46154261699 |
| btcpay-a, -b, -c | signal 11 in 3 of 3 tries each | 46154261699 |
| keycloak 26.8.2, keycloak-b | 200 (build arguments in a compose file) | 46154898219 |
| keycloak (a) | started, no answer (NoSuchFileException of a jar) | 46154898219 |
| keycloak-a, -b (--seconds 90) | 200 | 46158057808 |
| keycloak-a (--seconds 90) | 200 | 46166550047, 46168547965 |
| activemq-a, -b (archive downloaded before the build) | started, GET / 403 in 60 of 60 | 46158057808 |
| activemq-a | started, GET / 403 in 60 of 60 | 46166550047, 46168547965 |
| jenkins (compose file, JAVA_RELEASE=21) | started, GET / 403 in 60 of 60 | 46155342940 |
| halo (after gradlew bootJar) | started, stopped with UnsatisfiedLinkError (extnet) | 46155342940, 46158057808 |
| halo-a (--seconds 90) | started its machine, no answer (000 in 60 of 60) | 46166550047, 46168547965 |
| tomee-a, -b | 200 | 46155589628 |
| payara-a, -b | ip timeout (libjli.so missing) before the fix; 200 after | 46155589628; 46158057808, 46166550047, 46168547965 |
| glassfish-a, -b | ip timeout (posix_spawn) before the fix; 200 after | 46155589628; 46158057808, 46166550047, 46168547965 |
| openliberty, halo, keycloak, jenkins (some Dockerfiles) | docker build failed (the Dockerfile, not the tool: wget, ARG without default, missing build output) | 46153712267 |
| the same nine rows (glassfish-a, -b, payara-a, -b, wildfly-a, keycloak-a, activemq-a, halo-a, sonarqube) on the final review commit | glassfish, payara, wildfly, keycloak 200; activemq-a 403 in 60 of 60; halo-a no answer, 000 in 60 of 60; sonarqube ip timeout 3 of 3 | 46168547965 (check/java-r6) |
| halo-a (with the JDK native libraries rule) | started, GET / 404 in 60 of 60; no UnsatisfiedLinkError in the job log | 46177990226 (check/java-r7) |
| keycloak-a (30 s of observation, the rule) | 200 | 46177990226 |
| wildfly-a, glassfish-a, payara-a, openliberty-a, tomee-a, helidon-a | 200 | 46177990226 |
| petclinic-kt-a | 200 | 46177990226 |
| activemq-a | started, GET / 403 in 60 of 60 | 46177990226 |
| halo-r1, halo-r2 (diagnose --repair, then ops again) | the probe got no answer; after the repair Netty started and GET / answered 404 in 60 of 60 | 46179406104 (check/diag-halo) |
| the 33 rows of the top 30 plus aspnetapp, btcpay and orchardcore, with kvm, final code a437109 | 21 docker builds ok, 12 failed; 11 started; 9 answered (8 with 200, wallos 502); the table is in docs/top30.md | 46183985211 (check/top30-kvm) |
| echo-server, filebrowser, ntfy (--command ntfy=serve), ttyd, after the build of the project | 200 | 46190736178 (check/pb-a) |
| coredns, tile38 (open port), prometheus (302) after the build of the project | success | 46189360492 (check/pb-b) |
| etcd after the build of the project | started, port 2379 closed (no answer); open when two ETCD_ variables were put into the manifest by the workflow | 46189360492; 46190885385 |
| datasette (build argument VERSION from a compose file, command with -h 0.0.0.0) | 200 (started, no answer without the command) | 46190709706; 46189234803 |
| redlib (build argument TARGET from a compose file) | started, no answer; the console has OAuth errors, cannot connect to www.reddit.com | 46189234803 |
| orchardcore (NuGet.config copied before the build) | docker build ok, ip timeout in 3 of 3 tries in two runs, signal 11 on the console | 46189234803; 46190709706 |
| homarr (yarn install and yarn turbo build before the build) | the pre-build step failed (a package of the npm registry is gone); not run | 46189234803 |

The Dockerfiles of payara and glassfish are the two written for the rows (ci-rows/payara and ci-rows/glassfish on the check branches). The rows with a build before docker build are described one by one in docs/prebuild/README.md and the files of that directory. The rows of run 46177990226 are the ones named in its jobs (halo-a, petclinic-kt-a, wildfly-a, glassfish-a, keycloak-a, openliberty-a, tomee-a, activemq-a, payara-a, helidon-a); one row each, so no rate.

Not measured: rates of any row; the effect of --seconds on a given program; how many results of this section change with an ops that has the arp fix (docs/results.md, "Runs that used ops release 0.1.47"); the Dockerfiles that are not in this table (docs/top30.md and docs/coverage.md list other programs, with their own outcomes).

## 11. Troubleshooting

- "ip timeout" from ops. It is a known gap in ops (docs/limits.md, "ip timeout from ops"): it can appear although the guest has an address. With release 0.1.47 and earlier see that section first (the nightly ops, one built from master, or the arp wrapper); else run "ops compose up" again, as the CI rows do up to three times. Save the console with "ops instance logs NAME" and read it with diagnose; it is often not empty after an ip timeout. If it is empty, give diagnose the up.log of ops: it says "noboot"; check kvm.
- 403 or 404 on the probe is not a failure of the tool. The server runs and answers (tomcat 404, quarkus-gs 404, jenkins and activemq 403 in docs/top30.md). The strict probe of the CI does not count it as green; ask the right path or log in.
- docker build fails. The tool exits with status 1 and prints docker's own error. Most failures come from the Dockerfile: a COPY or ADD source that is not in the context or excluded by .dockerignore, a RUN step that fails, an ARG without a default. For these the tool adds a hint below the error (README.md, "When docker build fails"); for a RUN step it says to run docker build without --quiet. A "--" or "//" in a path of the error is a sign of an empty build argument. Give the argument in a compose file (build.args) or with --build-arg NAME=VALUE and --dockerfile. Before docker build the tool already prints warnings it finds by reading the Dockerfile and the context: an ARG without a default that is not given, a COPY or ADD source that is not in the context (with at most three lines found in a Makefile, Taskfile.yml, .goreleaser.yaml or .yml, package.json or .github/workflows that may make it; none of them is run by the tool and .dockerignore is not read), an ENTRYPOINT of one program with no CMD for the only service (the program may need --command), and a CMD or ENTRYPOINT that binds 127.0.0.1 or localhost with a flag such as --host or -b. These warnings do not stop the build; docker decides. They were written from the code and tested on temporary directories; they were not measured on the programs of docs/top30.md.
- The Dockerfile needs a build before docker build. Some Dockerfiles copy a file made by make, goreleaser, npm, gradle or mvn first (spring-guide after ./mvnw package; halo after gradlew bootJar; activemq after downloading its archive). Run that step in your own CI, then convert again. The tool converts the Dockerfile as it is and does not run that step. Before docker build it prints warnings from reading the Dockerfile and the context (a missing COPY source, with candidate lines from a Makefile, a Taskfile, goreleaser, package.json or the workflows, which it only reads and never runs); when docker build fails it prints docker's error and a hint. docs/prebuild/README.md lists twelve such programs, what each Dockerfile expects and what was measured.
- Everything starts but the program says it cannot find a file or a library: diagnose (section 7).
- The program exits during the observation: the report has "unsupported observation" with the first lines of its log. A program that needs a database or another service: use --with SERVICE or depends_on; an image that needs a variable or a config file fails under docker run too.
- A "port N could not be asked for /" warning: the program was not listening yet or does not speak HTTP; use --exercise, --exercise-cmd or a larger --seconds.

Start modes of the second kind (2026-12-10). Besides the rows that add arguments (httpd) and the rows whose command the card of the server (internal/spec) builds (django, gunicorn with uvicorn workers, uvicorn), a row can say start_command: rewrite with a rule start_rewrite: options that are dropped (haproxy -W, uwsgi --master), renamed (uwsgi --http becomes --http-socket), set to a value (uwsgi --processes 1 --threads 2, puma -w 0), added (haproxy -db) or written before the program (apache2: env APACHE_RUN_USER=www-data ...). Every option of the observed command line must be named by the rule: one that is not (a configuration file such as uwsgi --ini or puma -C, an option that may hold a secret) makes the tool apply nothing and print the item "start mode" as a note. A script run by ruby or perl is matched by the name of the script (puma). When the entrypoint of the image is a script that only starts the program (the docker-entrypoint.sh of haproxy, which adds -W; the observation reads the script from the running container and the tool replaces it only when it is made of the lines of the official script, a script of the user with the same name that does more is kept and the item says on which line it differs) or the program itself (ENTRYPOINT gunicorn; ENTRYPOINT uwsgi was not measured and is not replaced), the row can list its file name in start_entrypoints: the entrypoint is then REPLACED by the new command and the command of the image is cleared; the item "start mode" says "REPLACES the entrypoint of the image (...)". A row can list entrypoints that stay (start_entrypoints_stay: docker-php-entrypoint of the php images, which runs its arguments). An entrypoint with another name is never replaced: the item says so. What wins over the table: --command (the command), an entrypoint: written in the compose file (the entrypoint), --no-hub (the whole table). gunicorn reads bind, worker_class, wsgi_app and chdir from the file given with -c or from gunicorn.conf.py of the working directory when they are written as text (workers and the other settings are not carried; a setting the tool does not know, certfile and raw_env for example, withholds the command and the item names it; a worker class other than uvicorn, a sync worker included, has no single-process form and the item says it was not applied). The rows and what was measured are in docs/acceptance.md and docs/limits.md. The report line always says it is a guess to review, never a guarantee.

## 11. Keeping the data of named volumes (--volumes)

Without --volumes nothing is kept: a database loses its rows at each restart of the instance.

    dock2nano convert --volumes
    ops pkg get eyberg/ops-dns:0.0.1
    sh nanos/create-volumes.sh
    sudo env OPS_HOME=... PATH="$PATH" ops compose up -f nanos/compose.yaml

For each named volume that can be kept the tool writes "Mounts" in the package.manifest of the service, and the script create-volumes.sh next to compose.yaml. The tool does not run ops: you run the script, after the conversion and before ops compose up, as the user who ran the conversion (it sets the OPS_HOME of the conversion itself).

The project name is taken as docker compose takes it without -p: COMPOSE_PROJECT_NAME of the environment or of the .env file beside the compose file, then name: of the compose file with its variables expanded, then the folder. name: and the folder are made lower case and lose the characters outside a-z, 0-9, _ and -, and a leading _ or -, as docker compose does. With COMPOSE_DISABLE_ENV_FILE=1 the .env is not read for this. The tool prints the name it used; the options -p, --env-file and --project-directory of docker compose can give another one, which the tool cannot know. When the name cannot be determined (name: or COMPOSE_PROJECT_NAME uses a variable that is not set, the .env cannot be read or parsed, COMPOSE_ENV_FILES is set in the environment or in the .env, COMPOSE_DISABLE_ENV_FILE is set in the .env, name: of the compose file expands to nothing, COMPOSE_PROJECT_NAME is not a name that docker compose accepts, nothing is left of name: or of the folder) no volume is kept.

The tool reads one compose file. Without -f no volume is kept when docker compose without -f would read something else: COMPOSE_FILE is set in the environment or in the .env, or an override file is beside the compose file (compose.override.yml or .yaml, docker-compose.override.yml or .yaml). Such a file can change the project name and add services that mount the volume. With -f the tool assumes that docker compose is run with the same -f and nothing else, which loads no override file; when -f names one of those default files and an override file is beside it, or COMPOSE_FILE is set, the volume is kept and the tool prints that they are not read. Several -f, which docker compose merges, are not supported (the tool takes the last one), and with them no volume is kept. Services with profiles (COMPOSE_PROFILES, --profile) are counted whether they are active or not; a second YAML document in the file is refused by the tool in every mode.

The name of the ops volume is the project name and the volume name, cleaned to a-z0-9_- and cut, followed by six hex digits of a hash of both (demo_dbdata-1a2b3c): ops volume names are unique in an OPS_HOME and a nanos volume label has at most 31 characters. Two projects with the same project name and volume name share the name, as they do in docker compose.

The script creates a volume only if no volume of that name exists, from the directory of the package (ops volume create NAME -d PACKAGE/sysroot/TARGET -s SIZE). It never writes into, replaces or deletes a volume that exists. It first checks every volume, and stops without changing anything when two files of the volumes directory start with NAME: (ops takes each one as a volume of that name, a copy or a backup too: keep them elsewhere) or when the directory of a volume to create is missing or empty. It also stops with an error when ops fails or makes no volume, when it cannot write in the volumes directory, or when another run holds the lock directory .lock-NAME in the volumes directory (remove it by hand if a run was killed). SIZE is the content of the directory, plus a quarter, plus 1024 MB, rounded up to whole megabytes; the file is sparse. To use another size, edit the line of the script before the first run: growing an existing volume was not tried.

A volume is kept only when all of this holds: it is named (not anonymous), mounted once in the whole compose file, the file has no include and no service has extends or volumes_from, its source holds no variable, it has no external, name or driver_opts entry, no driver other than local and no nocopy option, no other mount or tmpfs of the service is at or under its target, its target is not /etc or under it, neither the program nor a file named by its arguments (a script, a configuration; dir/* in a class path names the files in dir) is under it, the package is not a hub package used whole, the target is a plain directory of the package, and the program or the entrypoint was seen making a file in it while it was observed (opened to create, or renamed into place with rename, also inside a directory that was then renamed; link is not counted, and a creation or a rename with a relative path on a directory descriptor, as renameat(5, "a", 5, "b"), is not followed). In all other cases the report has an unsupported line with the reason and nothing is mounted.

Measured (runs 52825987981 and 52832129300, the second after the checks of the project name and of renamed files were added; ops master 2177c549, nanos nightly kernel, ubuntu-24.04 with KVM): mysql:8.4 converted with --volumes (and command: --skip-name-resolve in the compose file) and a second service nginx; the script run twice, then up, a row written, down, the script again, up: the row was read back, the script changed no byte of the volume, and only the database instance had the disk.

What to know:

- A volume starts from the files of the package under that directory, as the observation carried them (the database of the first start, its users and passwords, generated keys): not from all the files that the image has there, as a new docker volume does, and not from a docker volume that you have. To bring existing data, load it into the running program.
- A new conversion does not update an existing volume. The program of the new package runs on the old data. To refresh a volume, delete it and run the script again.
- Deletion is by hand: ops volume delete NAME (same OPS_HOME). The data is lost.
- postgres observed from your image (--no-hub): ops compose down kills it, postmaster.pid stays on the volume and the next start may fail on it. It was measured with the hub package (docs/limits.md), not with an observed one.
- Run the script before ops compose up. A volume that Mounts names and that does not exist is not reported by ops: the instance does not start ("ip timeout").
- ops compose down stops the instance with kill -9. MySQL 8.4 with its default settings kept the committed rows; other programs were not measured.
- It needs an ops with nanovms/ops#1816: an older one reads all the manifests into one configuration, so the Mounts of a package reach the services started after it.
- A forced new conversion without --volumes writes a manifest without Mounts (the program then does not see the data, which stays in the volume) and leaves an old create-volumes.sh where it is.
- Not tried: more than one volume in a service, a read-only volume (the flag is not enforced), a shutdown of the host, arm64, a released ops.
