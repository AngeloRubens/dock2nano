# Pre-build checks against the corpus run: misses and suspect warnings

Scope: 13 rows of the corpus run (docs/corpus-results.md; workflow runs 46303111647, 46303123092, 46303133470, 46303143935). For each row I read the Dockerfile at its pinned sha (testdata/official/rows.tsv, fetched with gh api), the artifact corpus-NAME of the run (convert.stderr, docker-build.log, warnings.txt, corpus-line.txt) and cmd/prebuild.go and internal/dockerfile/{dockerfile,parse}.go at commit 62c500e.

Method note: nothing here was compiled or run. The statements about what the artifacts contain are read from the artifacts. The statements about what the code does are reasoning from reading the code, and every proposed fix and every proposed test is untested: it must be checked in CI on the fork.

## Summary

Part 1, eight failed builds with no warning:

- Six rows (activemq, karaf-docker, sclorg-httpd-c9s, sclorg-nginx-c9s, spring-guide-docker, spring-guide-docker-kotlin) plus prometheus: seven rows with one cause, a tool bug. checkSources skips every COPY or ADD source that holds a "$" (cmd/prebuild.go:267), and in all seven the missing path is written with a variable whose value the Dockerfile itself gives (ARG default or ENV). The Dockerfile parser keeps values as written and has no expansion.
- apisix-all-in-one is not a miss. The corpus-results.md text for it ("wget of etcd release failed", counted as "ARG ETCD_VERSION used in a RUN") is wrong: the ARG has a default and the build fails because wget is not in the base image apache/apisix:latest.

Part 2, ten warnings on five rows that built:

- nifi-dockerhub (4 warnings): tool bug, a later "ARG X=..." with a default of the same name in the same stage is not seen.
- answer TIMEZONE, wlp-ga-kernel-ubi21 LIBERTY_URL: tool bug (false positive), the name is only used with a default written in the reference (${X:-...}).
- answer GOPROXY and CGO_EXTRA_CFLAGS, quay-web BUILD_TIMESTAMP: the ARG is never used in the Dockerfile; the warning is formally right (the ARG has no default and is not given) and useless. Proposed: do not warn.
- dubbo-admin ENTRYPOINT: the warning is right and points at the real cause of the convert failure.

## Part 1: the eight misses

### Why the check was silent (activemq, karaf-docker, sclorg-httpd-c9s, sclorg-nginx-c9s, spring-guide-docker, spring-guide-docker-kotlin, prometheus)

The reasoning, valid for all seven. prebuildChecks runs checkArgs, checkSources, checkEntrypointOnly, checkLoopback (prebuild.go:148). In checkArgs (prebuild.go:219-) the only ARGs considered are those without a default, and the ARGs of these Dockerfiles all have a default (or are not ARGs: sclorg uses ENV). In checkSources, the loop over the Copies of the built stages skips a source in this condition (prebuild.go:267):

    src == "" || strings.Contains(src, "$") || strings.Contains(src, "://") || strings.HasPrefix(src, "git@") || strings.Contains(src, "**")

Every source in these Dockerfiles holds a "$", so it is skipped before sourceExists is called. So the missing-file check is never reached, "missing" stays false, no warning. The corpus lines agree: warnings=0(ARG=0,SRC=0,...) for each row (corpus-line.txt of every artifact).

The skip is reasonable when the variable has no known value, because a Dockerfile source with an unknown value cannot be checked. It is wrong when the Dockerfile gives the value itself, which these seven do. The parser has the data: Stage.Args (Name, Default), File.Args (the ARGs before the first FROM, with defaults), Stage.Env (Name, Value). It has no line numbers on Arg and EnvVar, which matter for order (see the fix).

#### activemq (run 46303123092) and karaf-docker (run 46303133470): tool bug

Dockerfile (activemq, assembly/src/docker/Dockerfile):

    31  ARG activemq_dist=NOT_SET
    39  ADD $activemq_dist $ACTIVEMQ_INSTALL_PATH

Dockerfile (karaf-docker, assemblies/docker/Dockerfile):

    29  ARG karaf_dist=NOT_SET
    32  ADD $karaf_dist $KARAF_INSTALL_PATH

docker build error (convert.stderr and docker-build.log of both rows):

    Dockerfile:39 ... >>> ADD $activemq_dist $ACTIVEMQ_INSTALL_PATH
    ERROR: failed to build: failed to solve: failed to compute cache key: ... "/NOT_SET": not found

The error is the one the check aims at (a source that is not in the context), and the value NOT_SET is the ARG default on the line above. Classification: tool bug in prebuild.go:267 (source with $ skipped, no expansion of the ARG default). Note that the default is a placeholder meaning "the caller must pass the distribution"; a source that expands to a path that is not in the context and a default that is a placeholder is the same warning with the same advice ("give the ARG with build.args or --build-arg").

#### sclorg-httpd-c9s and sclorg-nginx-c9s (run 46303111647): tool bug, and a row with the wrong context

Dockerfile (httpd, 2.4/Dockerfile.c9s):

    11  ENV HTTPD_VERSION=2.4 \
    55  COPY ${HTTPD_VERSION}/s2i/bin/ ${STI_SCRIPTS_PATH}
    56  COPY ${HTTPD_VERSION}/root /

Dockerfile (nginx, 1.22/Dockerfile.c9s):

    6   ENV NAME=nginx \
    7       NGINX_VERSION=1.22 \
    50  COPY $NGINX_VERSION/s2i/bin/ $STI_SCRIPTS_PATH
    53  COPY $NGINX_VERSION/root/ /

docker build error:

    Dockerfile.c9s:55 ... ERROR: ... "/2.4/s2i/bin": not found       (httpd)
    Dockerfile.c9s:53 ... ERROR: ... "/1.22/root": not found        (nginx)

The build context of the row is the subdirectory (2.4 and 1.22, rows.tsv), while the Dockerfile writes its sources from the repository root. With the ENV value expanded the source is 2.4/s2i/bin; it is not in the context 2.4 (it would be 2.4/2.4/s2i/bin), so the check would have warned. Classification: tool bug (ENV value not expanded, same line prebuild.go:267). The row also has a configuration cause (context should be the repo root, as corpus-results.md says); the warning would have named the path and the context, which is how the user finds that.

#### spring-guide-docker and spring-guide-docker-kotlin (run 46303133470): tool bug

Dockerfile (complete/Dockerfile and complete-kotlin/Dockerfile, same shape):

    4  ARG DEPENDENCY=target/dependency          (kotlin: build/dependency)
    5  COPY ${DEPENDENCY}/BOOT-INF/lib /app/lib
    6  COPY ${DEPENDENCY}/META-INF /app/META-INF
    7  COPY ${DEPENDENCY}/BOOT-INF/classes /app

docker build error:

    Dockerfile:7 ... ERROR: ... "/target/dependency/BOOT-INF/classes": not found
    Dockerfile:7 ... ERROR: ... "/build/dependency/BOOT-INF/classes": not found   (kotlin)

Classification: tool bug, same line. The directory is made by "mvn package" and "mkdir target/dependency; unzip" before docker build (a project step); after the expansion the check warns and buildHints would show the Maven or Gradle hint only if the context has a Makefile, Taskfile, goreleaser, package.json or a workflow with a build line (hintMake, hintTaskfile, hintGoreleaser, hintPackageJSON, hintWorkflows: prebuild.go, buildHints); pom.xml and build.gradle are not looked at (buildCmd has mvn and gradlew but only inside workflow "run:" lines). That is a second, smaller gap: the warning would come without a hint.

#### prometheus (run 46303143935): tool bug

Dockerfile:

    1   ARG ARCH="amd64"
    2   ARG OS="linux"
    3   FROM quay.io/prometheus/busybox-${OS}-${ARCH}:latest
    15  ARG ARCH="amd64"
    16  ARG OS="linux"
    17  COPY .build/${OS}-${ARCH}/prometheus        /bin/prometheus
    18  COPY .build/${OS}-${ARCH}/promtool          /bin/promtool

docker build error:

    Dockerfile:18 ... ERROR: ... "/.build/linux-amd64/promtool": not found

Classification: tool bug, same line. Here the expansion needs the rule for the global ARG: lines 15-16 redeclare the names without a value, so the stage takes the default of the ARG before FROM ("linux", "amd64"). checkArgs already knows this rule (globalDefault, prebuild.go:221-227). The existing file docs/prebuild/prometheus.md records the missing step (make).

### apisix-all-in-one (run 46303133470): not a miss, build failure unrelated to the check; the corpus text is wrong

Dockerfile:

    18  ARG ENABLE_PROXY=false
    19  ARG ETCD_VERSION=v3.5.4
    22  FROM apache/apisix:latest
    25  ARG ETCD_VERSION
    32  RUN wget https://github.com/etcd-io/etcd/releases/download/${ETCD_VERSION}/etcd-${ETCD_VERSION}-linux-amd64.tar.gz \

The ARG of line 25 has no value of its own, but line 19 (before FROM) gives v3.5.4, and docker uses it. The docker-build.log shows it:

    > [3/4] RUN wget https://github.com/etcd-io/etcd/releases/download/v3.5.4/etcd-v3.5.4-linux-amd64.tar.gz ...
    0.173 /bin/sh: 1: wget: not found

and convert.stderr ends with "exit code: 127". So the build fails because the current apache/apisix:latest has no wget, not because of an ARG or a network error. checkArgs was right to be silent (globalDefault covers line 25). Classification: build failure unrelated to the checks (a floating base image tag changed). Two corrections for other documents: the row text in docs/corpus-results.md "wget of etcd release failed" and the counting of this row among "COPY of a file that is missing or an empty ARG" (corpus-results.md line 21) are wrong, so the number of misses is 7, not 8. Also the hint printed by convert for this failure ("a common cause is an ARG without a default that is not given") does not apply here; the hint is generic and says "common cause", but for exit code 127 ("command not found") a more useful hint would say that a program the RUN uses is not in the image. That is a hint improvement, not a prebuild check.

## Part 2: the ten warnings on rows that built

### nifi-dockerhub (4 warnings): tool bug, false positive

Dockerfile:

    22  FROM ${IMAGE_NAME}:${IMAGE_TAG}
    32  ARG MIRROR_BASE_URL
    33  ARG MIRROR_BASE_URL=${MIRROR_BASE_URL:-${BASE_URL}}
    35  ARG DISTRO_PATH
    36  ARG DISTRO_PATH=${DISTRO_PATH:-${NIFI_VERSION}}
    38  ARG NIFI_BINARY_PATH
    39  ARG NIFI_BINARY_PATH=${NIFI_BINARY_PATH:-nifi/${DISTRO_PATH}/nifi-${NIFI_VERSION}-bin.zip}
    41  ARG NIFI_TOOLKIT_BINARY_PATH
    42  ARG NIFI_TOOLKIT_BINARY_PATH=${NIFI_TOOLKIT_BINARY_PATH:-nifi/${DISTRO_PATH}/nifi-toolkit-${NIFI_VERSION}-bin.zip}

Warnings (artifact warnings.txt): ARG MIRROR_BASE_URL, DISTRO_PATH, NIFI_BINARY_PATH, NIFI_TOOLKIT_BINARY_PATH "without a default (in the stage of line 22)". The build was fine (build=ok).

Reasoning: the parser puts both declarations in Stage.Args. In checkArgs the second loop (prebuild.go:240-246) goes through st.Args one by one and warns for the first declaration, which has no default; it does not look at a later declaration of the same name in the same stage. The later declaration has a default, so the variable always has a value. Classification: tool bug (prebuild.go:240-246).

### answer TIMEZONE (1 warning): tool bug, false positive

    50  ARG TIMEZONE
    51  ENV TIMEZONE=${TIMEZONE:-"Asia/Shanghai"}
    64      && ln -sf /usr/share/zoneinfo/${TIMEZONE} /etc/localtime \

The ARG is read only through ${TIMEZONE:-"Asia/Shanghai"}, a default written in the reference, and then ENV TIMEZONE takes over. The build fine (build=ok, probe 302). checkArgs treats the reference default form only for the FROM line (the comment above checkArgs says so); for the stage ARGs it does not look at the references at all. Classification: tool bug, the same missing rule as for wlp (below).

### wlp-ga-kernel-ubi21 LIBERTY_URL (1 warning): tool bug, false positive

    23  ARG LIBERTY_URL
    33      && LIBERTY_URL=${LIBERTY_URL:-$(wget -q -O - https://public.dhe.ibm.com/.../index.yml | grep ... )}  \
    34      && if [ ! -f /tmp/wlp.zip ]; then wget $DOWNLOAD_OPTIONS $LIBERTY_URL ...

The ARG is an optional override: the RUN gives its own value when it is empty (${LIBERTY_URL:-...}). The ARG is passed to the shell as an environment variable; the reference with ":-" is the default. Build ok. Classification: tool bug, a stage ARG whose references have a default is not an error. Note the row note in rows.tsv for this Dockerfile ("ARG without default: LIBERTY_URL") has the same blind spot, so the row list produced by the same logic is also an overcount.

### answer GOPROXY and CGO_EXTRA_CFLAGS, quay-web BUILD_TIMESTAMP: warning right, not the cause (and not useful)

    answer:   21  ARG GOPROXY        (the only other lines with the name are comments: 22-23 "# ENV GOPROXY ...")
    answer:   33  ARG CGO_EXTRA_CFLAGS        (no other line of the Dockerfile has the name)
    quay-web: 225 ARG BUILD_TIMESTAMP         (no other line of the Dockerfile has the name; grep finds line 225 only)

The ARG has no default and is not given, so the formal condition of checkArgs holds and the warning is printed. The Dockerfile never writes the name again (answer's Makefile or the Go tooling may read the environment variable, which I did not check), so the build does not depend on a value the user must give. The builds were ok. The quay-web row failed later at runtime ("fatal: /quay-registry/conf/stack/config.yaml not found", corpus-results.md), unrelated to the ARG. Classification: warning is formally right, not the cause. Proposed: do not warn for an ARG that the Dockerfile does not reference after its declaration; the known cost is that a program that reads the variable from the environment of a RUN (Go reads GOPROXY, a Makefile may read the others) would not be covered; in the corpus the ARG warnings that were useful (keycloak-quarkus, rocketmq-*, apisix-dashboard, pulsar-docker, shardingsphere-proxy, shenyu-bootstrap, skywalking-oap, spring-petclinic-micro-config, etcd per corpus-results.md) are all ARGs the failing RUN or COPY writes with a $ (their Dockerfiles were not re-read for this report, so this has to be verified in CI before the rule is turned on).

### dubbo-admin ENTRYPOINT (1 warning): warning right, and it is the cause

    58  ENTRYPOINT ["./dubbo-admin"]      (no CMD)

warnings.txt and convert.stderr of the artifact: the container "stopped with status 0 before the end of the observation ... Universal Admin for Dubbo Application | Usage: | dubbo-admin [command]", then "did not open ./dubbo-admin: say it with --file". The program prints its usage and exits because it was started without a subcommand, which is what the warning says ("if it needs a subcommand or flags"). The ARG warnings did not apply to this row (TARGETOS and TARGETARCH are predefined, prebuild.go:127). Classification: the warning is right and points at the real cause; the corpus-results.md category "tool" for this row should read "program needs a subcommand (say it with --command)". Not a bug of the check.

## Table

Row | Result of the build | Warnings printed | Cause (evidence) | Classification
activemq | failed, COPY /NOT_SET | none | ARG activemq_dist=NOT_SET, ADD $activemq_dist skipped at prebuild.go:267 | tool bug (no expansion)
karaf-docker | failed, COPY /NOT_SET | none | ARG karaf_dist=NOT_SET, ADD $karaf_dist skipped | tool bug (no expansion)
sclorg-httpd-c9s | failed, /2.4/s2i/bin | none | ENV HTTPD_VERSION=2.4, COPY ${HTTPD_VERSION}/... skipped; row context is the subdirectory | tool bug (no expansion), plus wrong row context
sclorg-nginx-c9s | failed, /1.22/root | none | ENV NGINX_VERSION=1.22, COPY $NGINX_VERSION/... skipped | tool bug (no expansion), plus wrong row context
spring-guide-docker | failed, /target/dependency/BOOT-INF/classes | none | ARG DEPENDENCY=target/dependency, COPY ${DEPENDENCY}/... skipped | tool bug (no expansion); no build hint without a Makefile or similar
spring-guide-docker-kotlin | failed, /build/dependency/BOOT-INF/classes | none | same with build/dependency | tool bug (no expansion)
prometheus | failed, /.build/linux-amd64/promtool | none | global ARG OS and ARCH with defaults, redeclared in the stage; COPY .build/${OS}-${ARCH}/... skipped | tool bug (no expansion, needs the global default rule)
apisix-all-in-one | failed, wget: not found (exit 127) | none | ARG ETCD_VERSION has the default v3.5.4 (line 19), docker used it (log line); base apache/apisix:latest has no wget | not a miss; build failure unrelated (base image); corpus-results.md text is wrong
answer | ok | ARG x3 | GOPROXY and CGO_EXTRA_CFLAGS never referenced; TIMEZONE only with ${TIMEZONE:-...} | GOPROXY, CGO_EXTRA_CFLAGS: warning right, not the cause; TIMEZONE: tool bug (false positive)
nifi-dockerhub | ok | ARG x4 | each name is declared again with a default on the next line | tool bug (false positive, prebuild.go:240-246)
wlp-ga-kernel-ubi21 | ok | ARG x1 | LIBERTY_URL used only as ${LIBERTY_URL:-...} and then assigned | tool bug (false positive)
quay-web | ok (failed at runtime, config.yaml missing) | ARG x1 | BUILD_TIMESTAMP never referenced | warning right, not the cause
dubbo-admin | ok, convert failed | ENTRYPOINT x1 | program prints its usage and exits without a subcommand | warning right and is the cause

## Tool bugs and proposed fixes

Bug 1, checkSources skips a source with $ (prebuild.go:267). Fix: expand the source with the values the Dockerfile gives before the test, and skip it only when a variable of it has no known value. The scope of docker applies: a name is known inside a stage from its ARG with a default (or a build argument in in.Args) and from its ENV, declared before the instruction; an ARG without a value in a stage takes the default of the ARG of the same name before the first FROM (prebuild.go:221-227 knows this rule); ENV overrides ARG of the same name; later ARG or ENV of the same name replaces the earlier one. The parser needs Line on Arg and EnvVar (internal/dockerfile/dockerfile.go:171, 179) so that only what is declared before the COPY counts; stages built on an earlier stage (BaseStage) inherit its ENV and ARG values (the structs say a stage inherits nothing, "the caller merges"). Expand $X, ${X}, ${X:-d}, ${X-d}, ${X:+a}, ${X+a}; leave a source with any other form, or with a name of unknown value, unchecked as today. Where a source is expanded from an ARG default, name the ARG in the warning (so the advice to give it with --build-arg applies, as for NOT_SET).

Bug 2, checkArgs warns for an earlier declaration without default when a later one of the same name in the same stage has a default (prebuild.go:240-246). Fix: in the loop over st.Args, skip a name that has a declaration with a default anywhere later in the same stage (and the existing globalDefault rule).

Bug 3, checkArgs warns for a stage ARG that is read only with a default form, or never read. Fix: record in the parser, per stage, the names referenced after the ARG and in which form (needs the instruction text of RUN, ENV, COPY, ADD, LABEL, WORKDIR, USER, EXPOSE, VOLUME, CMD, ENTRYPOINT), or give checkArgs the Dockerfile text; do not warn when no reference exists, or when a reference of the name has a default form (:-, -, :+, +). This one is a change of policy as much as a bug fix, and the "never referenced" part should be turned on only after the corpus rows with an ARG warning that was useful are checked to still warn.

Smaller gaps (not bugs of the check):
- buildHints knows no pom.xml, build.gradle, build.gradle.kts, Cargo.toml, go.mod: the spring rows would get the warning without a hint.
- The hint for a RUN that fails with exit code 127 should say that a program is not in the image; today it names an ARG without a default as "a common cause".
- docs/corpus-results.md: apisix-all-in-one text and the count of 8 misses; dubbo-admin category.

## Proposed minimal test Dockerfiles

Each test is a Dockerfile string parsed with dockerfile.Parse and run through prebuildChecks with an empty temp directory as the context (as the existing tests in cmd/prebuild_test.go do); each must fail with the fix reverted.

Test for Bug 1, ARG default (activemq, karaf, spring, prometheus shape). Expected: one warning with the source "target/dependency/x":

    FROM alpine
    ARG DEP=target/dependency
    COPY ${DEP}/x /x

Test for Bug 1, ENV (sclorg shape). Expected: one warning with "1.22/root":

    FROM alpine
    ENV V=1.22
    COPY $V/root/ /

Test for Bug 1, global ARG redeclared in the stage (prometheus shape). Expected: one warning with ".build/linux-amd64/tool":

    ARG OS="linux"
    ARG ARCH="amd64"
    FROM alpine
    ARG OS
    ARG ARCH
    COPY .build/${OS}-${ARCH}/tool /bin/tool

Test for Bug 1, no false positive (the variable has no known value, or the file exists): the same Dockerfile with "ARG DEP" without a default must give no SRC warning (and one ARG warning), and with the file present in the temp dir must give none.

Test for Bug 1, order: "COPY ${V}/x /x" before "ENV V=a" must stay unchecked (value unknown at that point).

Test for Bug 2 (nifi shape). Expected: no warning:

    FROM alpine
    ARG V
    ARG V=${V:-x}
    RUN echo $V

Test for Bug 3, default form (wlp and answer TIMEZONE shape). Expected: no warning:

    FROM alpine
    ARG U
    RUN U=${U:-http://example.com}; echo $U

Test for Bug 3, never referenced (quay shape), to be added only if the policy is accepted. Expected: no warning:

    FROM alpine
    ARG BUILD_TIMESTAMP
    RUN date

Regression test for the rows that must keep warning: "ARG V" then "RUN echo $V" (and "COPY /app-$V.tar.gz /") still warn.
