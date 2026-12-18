# A glibc JVM for a Java image on Alpine that has no glibc twin

## The problem

A JVM linked against musl (the JVM of an Alpine image) does not start on nanos. Measured: camelbee/camelbee-generator:4.2.1 (Quarkus fast-jar on an Alpine JVM, JAVA_VERSION jdk-21.0.13.1+2) converts, and the guest prints only argv[0] in a loop and never starts (run 50152145240). The same symptom with eclipse-temurin:21-jdk-alpine and --no-libc-swap; with the glibc twin of that image the guest answers 200 (run 50189101889). The application copied onto a glibc JRE answers HTTP 200 on 8090 on nanos (run 50247873221, Dockerfile ci/df/camelbee-glibc.Dockerfile on the branch check/camelbee-3).

The libc twin rule (docs/limits.md, "The lookup of the glibc twin can fail") cannot help an image like camelbee: its tag has no Alpine part, so there is no twin to look up. This is the second strategy.

## What the tool does

Trigger, in this order, for the image of a service (an image: of the compose file, or the image built from the Dockerfile), after the libc twin rule:

1. The image is a Java program: JAVA_HOME or JAVA_VERSION is in its environment, or its entrypoint or command runs java (the word java, or a path ending in /bin/java, also inside a sh -c line). Other languages are never touched.
2. The image is still musl: it has /etc/alpine-release, /lib/ld-musl-x86_64.so.1 or /lib/ld-musl-aarch64.so.1. An image that the twin rule already replaced is glibc and is left alone.
3. Neither --no-libc-swap nor --no-jvm-swap is given. --no-jvm-swap turns off this strategy alone; --no-libc-swap turns off both.

Action: a derived image is built on the fly and observed and packaged in place of the original. Nothing of the user is changed; the Dockerfile of the derived image is written in a temporary directory.

- Base: eclipse-temurin:MAJOR-jre, or eclipse-temurin:MAJOR-jdk when the original has JAVA_HOME/bin/javac. MAJOR is read from JAVA_VERSION (jdk-21.0.13.1+2 gives 21, 17.0.2 gives 17, 1.8.0_402 and jdk8u402-b06 give 8, 11.0.x gives 11), or from JAVA_VERSION in JAVA_HOME/release when the environment has none. The tag is looked up like the libc twin: a local image first, then docker manifest inspect with up to 3 attempts and waits of 2 s and 5 s. When the tag does not exist or the lookup fails, the original image is kept and the warning says so.
- Copied from the original, to the same path: the WORKDIR and every absolute path named in the entrypoint, the command and the values of the environment that exists in the image and is not JAVA_HOME or under /usr /lib /lib32 /lib64 /bin /sbin /etc /proc /sys /dev. A path below another copied path is not copied twice. A path may be a directory or a file (a jar). A path that is not in the image is named in the report. The paths of PATH, LD_LIBRARY_PATH and JAVA_HOME that are system or Java paths are not listed.
- User and group: the USER of the image is read in /etc/passwd and /etc/group of the original; the user and the group are created in the derived image with the same name, uid and gid (a user or a group of the base that has the same uid, gid or name is replaced; the primary group is created by groupadd, or its gid changed with groupmod when the name exists). The copied files get --chown uid:gid. The USER line is the one of the original. A numeric USER that the original does not list is kept as a number, nothing is created. root is root.
- Environment: kept as it is, JAVA_OPTS and the other JAVA_ variables included, except: JAVA_HOME and JAVA_VERSION are left out (the base sets them); PATH is left out when it holds only the java directory and the standard system directories, and an entry that is neither is put in front of the PATH of the base (ENV PATH="/x/bin:${PATH}"); LD_LIBRARY_PATH is left out when it holds only directories under the old JAVA_HOME and system directories, and the other entries are kept. The report lists what was kept, left out and kept in part. A value of the environment with a line break stops the swap (the original is kept).
- Kept as the original has them: WORKDIR, USER, EXPOSE, ENTRYPOINT and CMD. When the original has neither entrypoint nor command, CMD is emptied so that the CMD of the base (jshell) does not stay. Not carried: labels and VOLUME.
- Then the normal observation and conversion run on the derived image (tag dock2nano/jvm/SERVICE:IMAGEID12).

## Never silent

A warning on stderr and a note in the report of the service, in lines: the Alpine JVM was replaced by the base (glibc) in the derived image, that this is an approximation to be reviewed (the application may use native libraries linked to musl, and the JVM differs: JAVA_VERSION of the original and of the base, read from the derived image); the paths copied, the paths named by the image that are not in it and those that are not copied (with the reason); the environment kept, left out and kept in part; the user and the group created; a warning when the entrypoint, the command or the environment name the old JAVA_HOME and the base has another (the base has /opt/java/openjdk); and the list of copied files that will not load on glibc.

That list is made by reading the files that are copied with debug/elf: every ELF whose interpreter (PT_INTERP) is a musl loader, and every ELF whose name says musl (a native library built for musl, such as a netty transport for linux-musl, has no interpreter). The first 20 are named, with the count. A native library of the application that is linked to musl and has a name without musl is not found: the scan reads the start of each file, not its dynamic section.

When any step fails (the tag is missing or cannot be looked up, a file cannot be read, a user or a group cannot be read or created, no path of the application is found, the build of the derived image fails), the original image is kept, and the warning says which step failed and that the Alpine image is kept, so the JVM may not start on nanos. An interrupted run is an error, as for the twin.

## What it does not do

- It does not make a musl native library work. It lists it.
- The JVM is the Eclipse Temurin one of the same major version. Another vendor or build of the original (Alpine's openjdk, Corretto, Zulu) is not the same build, and a JVM option that only that build knows may fail.
- Only Java. A Go, Node or Python image on Alpine without a twin is kept as it is.
- The derived image is built for the architecture of the machine that runs docker.
- The files of the original outside the copied paths (a file that the program opens under /var, /srv or /home, and that no path of the entrypoint, command or environment names) are not in the derived image. The observation does not see what it does not run.
- Not covered by a test: the second observation of a service (the swapped image of the first one is reused).

## Evidence

All in GitHub Actions on the fork, workflow survey-run, branch check/jvm-ab, plain image camelbee/camelbee-generator:4.2.1 in a compose file (no Dockerfile), ops a52795e and the nightly nanos kernel, as in the earlier camelbee runs.

Run 50251194739 (branch check/jvm-ab, commit 0861fd8, tool built from the code of e5523b7), two jobs of the same image and the same ops, one try each:

- default flags (job 154986704746): convert exit status 0, one stderr warning "its JVM was replaced by eclipse-temurin:21-jre (glibc), in the derived image dock2nano/jvm/svc:ff253bc21b76"; the guest answers HTTP 200 on 8090 (RESULT: answers HTTP 200).
- --no-jvm-swap (job 154986705185): convert exit status 0, no swap note; the program is /opt/java/openjdk/bin/java with uid 10001; the guest prints "javajavajava..." (argv[0] in a loop) and nothing answers on 8090 in 15 minutes.

The A/B differs only in the flag. One try each is an outcome, not a rate. The step "investigate" of the workflow failed in both jobs (it is the older diagnosis step, which is not used by this survey); it does not change the two results above.

Row camelbee-compose of testdata/official/rows.tsv (compose file examples/camelbee/docker-compose.yml, workflow corpus-compose, branch check/corpus4-compose-jvm, ops master 2177c549): run 50255296561, job 155000434042: convert and ops compose up ok, the swap warning is on stderr, the instance camelbee answers 200 on 8090 (probe hit=camelbee:200 running=1 addressed=1). One try.

Unit tests: internal/jvmswap (version, trigger words, paths, user and group, environment, Dockerfile text, ELF), internal/docker (reading the files of an image), cmd (trigger matrix, the swap with a fake docker and fake files, failure paths). Each was shown red with the change reverted (docs/coverage.md, round JVM).
