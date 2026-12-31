# dock2nano

dock2nano moves a project that is built and run with Docker or docker compose to nanos. You keep your Dockerfile and your docker-compose.yml as they are. The tool reads them, builds the images with docker, runs each service for a while and watches what it uses, writes one nanos package per service, and writes a compose.yaml that "ops compose" runs.

The name of the tool is a working name (the constant ToolName in cmd/name.go).

What the tool writes is what it observed, not a proof that the program works on nanos: review it. What it cannot convert is printed in the report, never dropped in silence. The goal is zero impact on your files; the tool aims at it and does not guarantee it.

## Requirements

- docker, running on the machine where you convert. The images are built and observed with docker.
- ops, to run the result. For "ops compose" you need an ops built from master since commit 2177c54. Release 0.1.47 and earlier also have a bug that makes "ops compose up" report "ip timeout" for about 28% of the guests (computed): ops strips the leading zeros of the MAC address before searching "arp -a". It is fixed in ops master (nanovms/ops#1805), and ops publishes a nightly of master that has the fix, so you need not build it (run 53026176490 ran the linux one). "ops update" overwrites a nightly or an ops you built yourself: install it again after it. docs/limits.md, section "ip timeout from ops", has the measurement (run 53009045332) and an arp wrapper for a released ops. Bare service names (db instead of db.service) in compose.yaml need ops master since 2177c54 (no release up to 0.1.47); with a released ops write <package>.service (see --short-names in the usage text and docs/limits.md, section "ops-dns answers only .service names").
- sudo to run "ops compose up" (it creates network interfaces and starts qemu).

The tool does not run ops. It prints the ops commands to run (below).

## Quick start

From the directory of a docker-compose.yml (the tool looks for compose.yaml, compose.yml, docker-compose.yml, docker-compose.yaml, in this order, as docker compose does, and says which one it uses when there are several; it looks in the current directory only, not in the parent ones, and skips a compose file of ops such as the one of an earlier run):

    dock2nano convert

or name the file and the output directory:

    dock2nano convert -f docker-compose.yml -o out --pull

compose.yaml and the scripts go into the folder nanos/ of the current directory (created if it is missing; -o changes it), not beside your compose file, so that docker compose keeps reading yours. When nanos/ is inside a docker build context (COPY . takes it into the image), the tool says so: add nanos/ to .dockerignore yourself, or give -o a directory outside the context. A compose.yaml of ops that an earlier version left in the project folder is still read by docker compose: move or delete it.

With --pull the images that are not on the machine are pulled. At the end the tool prints the report and a "Next steps" block with the commands to run, in this shape:

    OPS_HOME=<home> ops pkg get <the dns package>    (once, if you do not have it yet)
    sudo env OPS_HOME=<home> PATH="$PATH" ops compose up -f <absolute path of compose.yaml>
    (cd <folder of compose.yaml> && sudo env OPS_HOME=<home> PATH="$PATH" ops compose down)    (to stop)

Stop the instances before you convert again: ops finds its bridge by the content of compose.yaml. ops compose down has no -f: it reads the compose.yaml of the current directory, and it deletes every local instance of that ops home.

(the OPS_HOME prefix is left out when no home is known; the paths are absolute.)

Run those commands as printed. The full list of flags is the usage text of the tool; run dock2nano without arguments to read it. An example with two services (nginx and an app) is in examples/two-services.

## How to get the tool

There is no release channel documented in this repository: no release, no package, no "go install" line, and nothing in the CI that publishes a binary. The module is github.com/AngeloRubens/dock2nano (go.mod, go 1.26.0, one dependency, gopkg.in/yaml.v3) and main.go is at the root, so you build the tool from a checkout with Go installed:

    go build -o dock2nano .

The CI of the project builds it with the same command in the workflow top30.yml (go build -o "$RUNNER_TEMP/d2n" .) and checks the whole module with go build ./... in ci.yml. The version command prints "dock2nano dev" unless a build sets cmd.Version with -ldflags (cmd/app.go); no versioned build is documented. The tool never runs ops: it prints the "ops pkg get" and "ops compose up" commands and you run them.

## The two inputs

1. A compose file: dock2nano convert -f docker-compose.yml. Every service with a build section is built with docker; every service with an image is taken from this machine (--pull to pull it). --service NAME converts only that service.
2. One Dockerfile: dock2nano convert --dockerfile path/to/Dockerfile. The Dockerfile is converted as a single service. --context DIR sets the build context (default: the directory of the Dockerfile) and --build-arg NAME=VALUE (repeatable) gives a build argument and --name NAME sets the service and project name (default: the name of the context directory). --dockerfile cannot be used with -f.

## How long the observation lasts (--seconds)

Each service is observed for 30 seconds by default (--seconds N). Raise it for a program that starts slowly, so that the observation sees the code that runs after the start. The CI of the project that converts the sample projects of docker/awesome-compose uses --seconds 90 (see .github/workflows/compose-up.yml). Not measured: the lowest value that is enough for a given program; no run compares 30 with 90 seconds, so the choice of 90 is not backed by a comparison in docs/coverage.md. The tool also cuts the time short when all the ports have been asked and nothing new shows up (see internal/observe).

## Files the observation did not use

The package holds what the program used while it was observed. With --carry-copied, convert also adds what the COPY and ADD of the Dockerfile put in the built image (jar, war, templates, modules loaded on a later request); it is off by default and the report lists what it added and what it left out. Limits and rules are in docs/usage.md.

## What the report means

The report lists, per service, what was converted, approximated or not converted. These notes are the ones people ask about most:

- "port N could not be asked for /" (a warning on stderr): during the observation the tool asks each port the program listens on, or the image exposes, for its front page, so that the files the program opens only to answer are seen. This port did not answer (for example connection refused, because the program was not listening yet or does not speak HTTP). What to do: if the program needs a request to load its code, run again with --exercise to say what to ask (a path or a port), or --exercise-cmd for a program that does not speak HTTP; raise --seconds if the program was still starting.
- "unsupported processes": the program started child processes (fork or clone) while it was observed. Nanos runs one process and has no fork, so the program may not start. What to do: look at the option of the program to run in a single process (no master process, a single worker), and give that command with --command SERVICE=CMD. See "No fork in nanos" in docs/limits.md.
- "note expose": expose in the compose file and EXPOSE in the image do not publish a port; only a port with a published value (ports: in the compose file) is published. What to do: if the service must be reached from the host, add a ports: entry. Services reach each other by name through ops-dns without it.
- "unsupported dockerfile: not converted: line N: COPY --link" (and the same for any other instruction or option the Dockerfile parser does not model): the tool does not read that instruction or option for the report. The image was still built by docker and observed as it is, so the files come from the observation, but anything the report would take from that line (environment, user, working directory) can be missing. What to do: check by hand the values that the instruction sets.
- Other lines you will see: unsupported items for the parts that nanos or ops compose cannot do (healthchecks, networks other than the default, replicas, volumes that are not simple; --volumes keeps the data of named volumes in ops volumes, see docs/usage.md), and "approximated" items for the guesses of the tool (for example the user of the program). They are described in docs/limits.md. A report with an unsupported item makes the exit status 2 with --strict.

## Architecture

### Flow

The flow runs from top to bottom. Before the observation, each service can change its image in three ways: a glibc twin (libc twin) of an Alpine image, a JVM swap from musl to glibc, or a pull. The image is run under strace in a container (internal/observe), and the trace is read to choose the program that becomes the nanos package. Two optional steps follow: a second observation with the start-mode command, when a start mode applies, and a recipe from the ops hub (repo.ops.city), when the program is not a single process or the package must be used whole. Only then does gen build the package, and output writes it. The tool never runs ops: it prints the "ops pkg get" and "ops compose up" commands under Next steps, and you run them. Dashed arrows are data dependencies, not control flow.

```mermaid
flowchart TD
  DF["Dockerfile (--dockerfile)"]
  DC["docker-compose.yml (-f)"]
  DFP["dockerfileProject: synthetic project with one service (cmd/convert.go)"]
  PDF["dockerfile.ParseFile (internal/dockerfile)"]
  PC["compose.ParseFile (internal/compose)"]
  INT["interpolateBuilds and interpolateImages, with .env (cmd/buildinterp.go, internal/interp)"]
  PRE["prepare per service (cmd/convert.go)"]
  BLD["docker build (cmd/convert.go build, internal/docker); hints and warnings before the build (cmd/buildhint.go, cmd/prebuild.go)"]
  TW["glibc twin of an Alpine image (cmd/libctwin.go, internal/twin)"]
  JS["JVM swap, musl to glibc (cmd/jvmswap.go, internal/jvmswap)"]
  FE["pull or local image (--pull, cmd/convert.go fetch)"]
  OBS["observe: container under strace, alpine:3.20 as tracer (internal/observe)"]
  TR["trace reading: program, files, children, ports (internal/trace)"]
  SM{"startModeStep: does the program have children? a row in hints/hub-tables.yaml? (cmd/convert.go)"}
  OBS2["second observation with the start-mode command"]
  HUB{"hubStep: the program is not a single process, or must be used whole? (cmd/hub.go)"}
  HR["ops hub repo.ops.city: recipe and environment variables (internal/hub)"]
  GEN["gen.Generate: package, compose.yaml, report (internal/gen)"]
  PLAN["plan.Plan: unsupported, approximated, note, observed entries (internal/plan)"]
  RND["gen.Render: report on stdout"]
  OUT["output.Write (internal/output)"]
  PKG["package: .ops/local_packages/ARCH/NAME (sysroot, manifest)"]
  COMP["compose.yaml next to the package"]
  NS["Next steps: printed commands (cmd/convert.go nextSteps)"]
  OPS["ops pkg get and ops compose up: external, run by the user, not by the tool"]
  DIAG["dock2nano diagnose: reads the ops console, with --repair copies files (cmd/diagnose.go, internal/diagnose)"]

  DF --> DFP --> PDF
  DC --> PC --> INT
  PDF -.-> PRE
  INT --> PRE
  PRE --> BLD
  PRE --> TW
  PRE --> JS
  PRE --> FE
  BLD --> OBS
  TW --> OBS
  JS --> OBS
  FE --> OBS
  OBS --> TR --> SM
  SM -->|"yes: start mode"| OBS2 --> HUB
  SM -->|"no"| HUB
  HUB -->|"yes"| HR --> GEN
  HUB -->|"no"| GEN
  GEN --> PLAN --> RND
  PLAN --> OUT --> PKG
  OUT --> COMP
  OUT --> NS -.-> OPS
  OPS -.->|"ops console"| DIAG
```

### Go packages

The arrows come from the imports of the non-test files. The only external dependency declared is gopkg.in/yaml.v3, used by internal/catalog, internal/compose, internal/hub and internal/output; the rest is the standard library. hints/ is not under internal/: it is a top-level package with the YAML files embedded with go:embed.

```mermaid
flowchart LR
  MAIN["main.go"] --> CMD["cmd (orchestrator)"]
  CMD --> COMPOSE["internal/compose"]
  CMD --> DOCKERFILE["internal/dockerfile"]
  CMD --> DOCKER["internal/docker"]
  CMD --> OBSERVE["internal/observe"]
  CMD --> TRACE["internal/trace"]
  CMD --> GEN["internal/gen"]
  CMD --> HUB["internal/hub"]
  CMD --> JVMSWAP["internal/jvmswap"]
  CMD --> TWIN["internal/twin"]
  CMD --> OUTPUT["internal/output"]
  CMD --> PLAN["internal/plan"]
  CMD --> INTERP["internal/interp"]
  CMD --> TEXTCLEAN["internal/textclean"]
  CMD --> DIAGNOSE["internal/diagnose"]
  CMD --> SPEC["internal/spec"]
  CMD --> CATALOG["internal/catalog"]
  CMD --> DJANGO["internal/spec/django"]
  CMD --> UVICORN["internal/spec/uvicorn"]
  CMD --> GUNICORN["internal/spec/gunicorn"]
  CMD --> NGINX["internal/spec/nginx"]
  CMD --> POSTGRES["internal/spec/postgres"]
  CMD --> CARRY["internal/carry"]
  GEN --> POSTGRES
  NGINX --> HUB
  NGINX --> SPEC
  POSTGRES --> HUB
  POSTGRES --> SPEC
  DIAGNOSE --> DOCKER
  DIAGNOSE --> TRACE
  GEN --> COMPOSE
  GEN --> DOCKER
  GEN --> DOCKERFILE
  GEN --> OBSERVE
  GEN --> TRACE
  GEN --> HUB
  GEN --> INTERP
  GEN --> PLAN
  GEN --> SPEC
  GEN --> APACHE["internal/spec/apache"]
  SPEC --> COMPOSE
  SPEC --> DOCKER
  SPEC --> OBSERVE
  SPEC --> PLAN
  APACHE --> SPEC
  APACHE --> HUB
  APACHE --> TRACE
  GEN --> DJANGO
  GEN --> UVICORN
  GEN --> GUNICORN
  GEN --> DOTNET["internal/spec/dotnet"]
  GEN --> NODELAUNCHERS["internal/spec/nodelaunchers"]
  GEN --> SUPERVISORS["internal/spec/supervisors"]
  GEN --> INITS["internal/spec/inits"]
  DOTNET --> OBSERVE
  DOTNET --> PLAN
  DOTNET --> SPEC
  NODELAUNCHERS --> OBSERVE
  NODELAUNCHERS --> PLAN
  NODELAUNCHERS --> SPEC
  NODELAUNCHERS --> TRACE
  SUPERVISORS --> PLAN
  SUPERVISORS --> SPEC
  SUPERVISORS --> TRACE
  INITS --> PLAN
  INITS --> SPEC
  INITS --> TRACE
  DJANGO --> SPEC
  DJANGO --> PYSERVER["internal/spec/pyserver"]
  UVICORN --> SPEC
  UVICORN --> PYSERVER
  GUNICORN --> SPEC
  GUNICORN --> PYSERVER
  GUNICORN --> TRACE
  PYSERVER --> HUB
  PYSERVER --> SPEC
  PYSERVER --> TRACE
  TRACE --> CATALOG
  CATALOG --> HINTS
  HUB --> HINTS["hints (embedded YAML)"]
  OBSERVE --> DOCKER
  OBSERVE --> TRACE
  OBSERVE --> TEXTCLEAN
  OUTPUT --> PLAN
  TWIN --> DOCKERFILE
  CARRY --> TRACE
```

internal/compose, internal/dockerfile, internal/docker, internal/interp, internal/plan, internal/textclean, internal/jvmswap import no other internal package. cmd imports every internal package except internal/spec/apache, dotnet, nodelaunchers, supervisors and inits, which it reaches through internal/gen, internal/spec/pyserver, which it reaches through the cards of django, uvicorn and gunicorn, and internal/goldentest, which only tests use; convert.go and jvmswap.go in cmd hold rules as well as wiring.

### Components

| Package or file | Role |
| --- | --- |
| main.go, cmd | Entry point and orchestration: parses convert, diagnose and version, and connects docker and observe to their real implementations |
| internal/compose | Reads docker-compose.yml without changing it and reduces it to a Project model with services |
| internal/dockerfile | Reads a Dockerfile (stages, FROM, ARG, ENV, COPY, ENTRYPOINT, CMD, EXPOSE); instructions it does not model are reported as unsupported |
| internal/interp | Expands variables the way docker compose does, with the .env file next to the compose file (build and image only) |
| internal/docker | Thin wrapper around the docker command line (build, pull, run, cp, manifest inspect); no Docker SDK |
| internal/carry | Adds what the COPY and ADD of the Dockerfile put in the built image (--carry-copied) |
| internal/twin | Finds the glibc twin of an Alpine image (same tag without the alpine part) |
| internal/jvmswap | For Java on musl without a twin: builds a derived image on eclipse-temurin of the same major version |
| internal/observe | Runs the image under strace in a container, asks its ports for their front page, and copies the files it used into a sysroot |
| internal/trace | Reads the strace log: which process is the program, which files were opened, which children were started |
| hints/ | Tables embedded in the binary: start modes per program, rewrites, entrypoints to replace, required packages |
| internal/hub | Reads the ops hub (repo.ops.city) in read-only mode: package list, version, program recipe, environment variables |
| internal/gen | Turns the compose model, the observation result and the choices into a plan: manifest, names, command, environment, volumes, report |
| internal/plan | Types of the result: packages, entries (unsupported, approximated, note, observed), post-up names |
| internal/output | Writes the packages under .ops/local_packages, the compose.yaml and, when needed, the post-up script; refuses to overwrite without --force |
| internal/diagnose | Reads the ops console and recognizes known failures; with --repair copies missing files from the image; never runs ops |
| internal/textclean | Removes characters from a text that can change what the user sees (control characters, bidi marks) |
| internal/spec | Types of a specialization card and of the start plan, the registry of the cards, and ApplyStart, the policy of the entrypoint and of the command of a start mode (docs/spec.md) |
| internal/spec/apache | The card of httpd and apache2: the suggestion of the report that runs them in one process |
| internal/spec/django, internal/spec/uvicorn, internal/spec/gunicorn | The cards of the Python servers: the command that runs them in one process, suggested in the report and applied through their rows; gunicorn also reads its configuration file and checks the environment |
| internal/spec/nginx | The card of nginx: the configuration files that the recipe of the hub package is read for, and the least volume |
| internal/spec/postgres | The card of postgres: the file of the password of a build used whole, and what was seen of the passwords of the hub packages |
| internal/spec/dotnet, internal/spec/nodelaunchers, internal/spec/supervisors, internal/spec/inits | The cards that only add notes to the report: a .NET program, the launchers of node, the supervisors and the init wrappers |
| internal/spec/pyserver | What the three cards share: how the command line of a Python server is read, and the start plan made of their advice |
| internal/catalog | The lists of program names embedded in hints/programs.yaml, read once and checked (docs/catalog.md) |

### Where the result is uncertain

- internal/trace (trace.go, launcher.go): the program chosen for the package is an estimate; the report says "observed program" and asks you to check package.manifest.
- internal/observe: code that the program does not run during the observation (30 seconds by default) is not in the package.
- internal/observe: a port that does not answer the request means that files used only to answer are not seen.
- internal/observe (runShell): --exercise-cmd runs a command with sh -c on your machine, outside the container, with a one-minute timeout.
- internal/spec/apache, django, uvicorn and gunicorn: the single-process command is an estimate; nanos has no fork.
- hints/hub-tables.yaml, cmd/convert.go: the start-mode rewrites are measured on a few programs; the gunicorn configuration reader in internal/spec/gunicorn/conf.go is a best-effort whitelist.
- internal/twin: the glibc twin name is a guess from the image tag.
- internal/jvmswap: the derived image uses the floating eclipse-temurin tag, so a later conversion can use another JVM; the musl check reads only the start of each file.
- internal/observe (JDK libraries): all .so files of the JDK are copied, up to 200; a heuristic, not measured on other JDKs.
- internal/hub, cmd/hub.go: recipes and environment variables come from a package made by someone else, and the hub changes over time.
- internal/trace, internal/gen, internal/observe: the working directory, user and hostname are rebuilt from strace, not read from the container.
- internal/dockerfile: an instruction or option that is not modeled becomes "unsupported dockerfile"; variables in FROM, ENV, ARG and LABEL are not expanded.
- internal/compose, internal/gen (env.go, command.go): ports and volumes are not expanded at all; environment, command and entrypoint are expanded only with the tool environment, not with .env.
- internal/diagnose: "no known failure found" does not mean that the program works.
- internal/observe (tracerScript): strace is installed with apk on every observation, so the result depends on the network and the Alpine repository.

### Ideas for improvement (ideas, not commitments)

- internal/observe and internal/trace: strace is installed with apk on every run (cause: tool). Idea: a tracer image built once and pinned by digest.
- cmd/convert.go and cmd/jvmswap.go: rules and orchestration are in the same files (cause: tool). Idea: move the decision rules into internal/ and keep cmd as wiring.
- Start-mode rules are spread over hints/, internal/hub, internal/spec and cmd/convert.go (cause: tool). Idea: one place for each rule, with a test for the consistency of the table.
- internal/hub and cmd/hub.go: recipes are read from the hub at conversion time and are not pinned (cause: the ops hub, an external source, and the tool, which does not pin it). Idea: pin the digest, or record the recipe in the report as an input.
- Failures on the nanos side: fork, FUTEX_REQUEUE, Alpine redis, .NET signal 11 (cause: nanos for fork and FUTEX_REQUEUE; for redis and .NET the cause is not known and may be in nanos or in the program). The tool can only report them better.
- ip timeout from ops (cause: ops, see ops issues 1803 and 1805; docs/limits.md, "ip timeout from ops"). The tool prints one "ops compose up" command and does not retry; idea: read the console before a restart. The diagnose package already recognizes the case.

## Measured results

Head 9c7d6f1, run in GitHub Actions on the fork AngeloRubens/dock2nano. One line per trial: a result, not a frequency.

- Dockerfile rows: 121 rows with a result, after a rerun of 21 rows that failed because of network problems on the GitHub side.
- build ok: 59; convert ok: 58; started with an address: 43.
- Of the 43 started: 19 answered 2xx or 3xx, 7 had an open TCP port, 12 answered 4xx or 5xx, 5 had a closed port.
- Compared with v4 (head 9816a58, 119 rows): build 60, convert 59, started 43, 2xx or 3xx 19, 4xx or 5xx 8, open port 7. The rows were not compared one by one; the differences are not explained.
- Compose-only rows (13): camelbee-compose and ditto-compose answered 200. "ops compose up" is not stable between runs.
- CamelBee generator 4.2.1: with --no-jvm-swap the guest starts and does not answer on port 8090 after 15 minutes; with the default it answers HTTP 200. One trial per side. The functions of the generator, which use Maven with fork, were not tested.

A started guest, an open port or a 2xx answer does not show that the application works.

These rows ran "ops compose" with ops release 0.1.47, which loses the address of part of the guests (docs/results.md, "Runs that used ops release 0.1.47").

The details of v4 are in docs/corpus-results-v4.md. The numbers for the current head are in this README and on the docs-site branch.

## Limits and what is not measured

The results above are single trials. The known limits of the tool, and what has not been measured, are listed in docs/limits.md.

## When docker build fails

If docker build fails, convert exits with status 1 and prints docker's own error. For two common causes it adds a hint below the error: a COPY or ADD source that is not in the build context (it does not exist, or .dockerignore excludes it; many Dockerfiles expect a file made by make, goreleaser or npm before docker build: run that step first, then convert again), and a RUN step that fails (the build runs with --quiet, so the hint says to run docker build without --quiet to see the output of the step; a common cause is an ARG without a default that is not given: VERSION in datasette and TARGET in redlib were empty in the real runs). The missing-source hint also says that a build argument used in the path can be empty (a "--" or "//" in the path is a sign; seen in tile38 as /packages/tile38--linux-amd64/... and in etcd as /etcd--linux-amd64/...). The tool reads the failing instruction from the lines that docker marks with ">>>", including a COPY split on several lines. When the failing instruction is COPY --from=<stage or image>, the hint is a different one: the stage or image named in --from has no such path, so check the path in that stage or image. Run id of the observation of these failures: 45439008280 (docs/top30.md on the branch check/top30, 11 Dockerfiles). The hints are covered by unit tests, and they were printed in a CI run: in run 46183985211 (branch check/top30-kvm) the 12 rows whose docker build failed all print one (the missing-source hint in 9 rows, the RUN hint in 3; read from the job logs). The Dockerfiles that need a build before docker build, with what each one expects and what was measured when the step was run first, are listed in docs/prebuild/README.md.

## A database from the hub (postgres)

For a program that did not start as one process, the tool can take the environment of the package of the same program from the hub of ops packages (https://repo.ops.city), unless you give --no-hub. The hub package of postgres has no entrypoint: POSTGRES_DB, POSTGRES_USER, POSTGRES_PASSWORD and initdb.d are ignored. For that case the tool writes a script, post-up-<package>.sh, next to compose.yaml and prints a line "then, once <package> is up: sudo --preserve-env=PGHOST,POSTUP_TRIES env OPS_HOME=<home> PATH="$PATH" sh <absolute path of post-up-<package>.sh>" (plus POSTGRES_PASSWORD in the list only when the password comes from the environment; without OPS_HOME when no home is known). ops compose up does not run it: you run it yourself, after compose up, with the password in the variable POSTGRES_PASSWORD of your shell (export it first). The script creates the database and the user with psql (not measured: unit tests only; no CI run of the generated script is recorded here, except that spring-postgres with the generated script and a password file answered 200 in run 45405259016 on the fork). See "Hub packages" in docs/limits.md.

## The probe used in CI

The CI of the project checks a converted project with a strict probe: after ops compose up it asks the address of the instance (from ops instance logs) on the exposed port, up to 24 times, 10 seconds apart. Green means an HTTP status 2xx or 3xx, or an open TCP port; a 4xx or 5xx answer is "reached, not a success"; no answer is red. See docs/coverage.md.

Which port to probe when EXPOSE uses a variable (EXPOSE $PORT): not measured. What the code does: the tool takes the exposed ports from the image as docker reports them, and during the observation it also asks every port the program listens on; the Dockerfile parser keeps a variable in EXPOSE as written. Runs of Dockerfiles with a variable in EXPOSE are recorded in docs/top30.md on the branch check/top30 (run 45432518617): homepage (EXPOSE $PORT) was reached, with 400 x24; verdaccio (EXPOSE $VERDACCIO_PORT) got no answer; http-echo (EXPOSE $HTTP_PORT $HTTPS_PORT) answered 200 on 8080, the first port. Not measured: the general rule of which port to pick.

## More

- docs/usage.md: the guide of how to use the tool, from a Dockerfile or a docker-compose.yml to "ops compose up", the reference of the flags, the report and what to do when the instance does not start.
- docs/diagnose.md: dock2nano diagnose reads the console that ops printed, names the failures that are known and, with --repair, copies the files a program could not find from the image into the package. It never runs ops.
- docs/prebuild/README.md: the Dockerfiles that copy a file made by a build before docker build (echo-server, ttyd, coredns and others), what each expects and what was measured.
- docs/limits.md: what does not convert or does not run on nanos, why, and the evidence.
- docs/coverage.md: the matrix of docker/awesome-compose samples run in CI.
- docs/manual-changes.md and docs/results.md: changes needed by hand and results.
