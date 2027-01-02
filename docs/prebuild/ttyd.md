ttyd (tsl0922/ttyd) with a pre-build step

Repository and commit: tsl0922/ttyd 2922cb89f518bae4d0fcf4d757a7419638fc71fc, Dockerfile at the root, context ".", port 7681.

What the Dockerfile expects
Dockerfile at the pinned commit: FROM ubuntu:24.04, ARG TARGETARCH, installs tini, then
COPY ./dist/${TARGETARCH}/ttyd /usr/bin/ttyd, ENTRYPOINT ["/usr/bin/tini", "--"], CMD ["ttyd", "-W", "bash"].
For amd64 the source is dist/amd64/ttyd, a file that is not in the repository. First round (docs/top30.md):
"/dist/amd64/ttyd": not found.

Commands that produced it (as run in CI, field pre of the row; the line breaks are only for reading)
  sudo apt-get update -qq && sudo apt-get install -y autoconf automake build-essential cmake curl file libtool
  && export CROSS_ROOT=/tmp/cross STAGE_ROOT=/tmp/stage BUILD_ROOT=/tmp/build
  && sed "s#https://zlib.net/zlib-\${ZLIB_VERSION}.tar.gz#https://github.com/madler/zlib/releases/download/v\${ZLIB_VERSION}/zlib-\${ZLIB_VERSION}.tar.gz#" scripts/cross-build.sh > /tmp/cross-build-patched.sh
  && BUILD_TARGET=amd64 bash /tmp/cross-build-patched.sh
  && mkdir -p dist/amd64 && cp build/ttyd dist/amd64/ttyd && ls -l dist/amd64/
Two things differ from the project's own steps, both on purpose:
1. CROSS_ROOT, STAGE_ROOT and BUILD_ROOT are set to /tmp paths because the script defaults to /opt/..., which needs root.
2. The script downloads zlib-1.3.2 from https://zlib.net/zlib-1.3.2.tar.gz. That URL returned 404 on the runner (zlib.net
   keeps only the newest release in the root; older ones are under /fossils/). Run 46189259615 failed there:
   "curl: (22) The requested URL returned error: 404 ... tar: Error is not recoverable". The sed above, applied to a copy
   of the script outside the repository, takes the same version from the GitHub release of zlib. The repository is not changed.
   An attempt with https://zlib.net/fossils/ (run 46189943690) failed with "gzip: stdin: not in gzip format" on the runner,
   although the same URL gave a valid gzip file when fetched from another network; the cause was not investigated.

Result lines read from the log of the job (workflow top30, branch check/pb-a of AngeloRubens/dock2nano)
  Run 46189259615, job 141116102738: pre-build step ended on the zlib 404 (the workflow of that run did not print "pre-build exit"; the log was read from the artifact prebuild.log); ROW result docker_build=not-run
  Run 46189943690, job 141118217554: ROW pre-build exit 2 (zlib fossils, not in gzip format); ROW docker_build=fail
  Run 46190736178, job 141120692539: ROW pre-build exit 0; ROW docker_build=ok seconds=163; ROW convert_exit=0;
    ROW compose_up=ok attempt=1; ROW address=192.168.33.251:7681 answer=200;
    ROW result name=ttyd source=yes docker_build=ok converted=yes started=yes probe=success
Console (run 46190736178): "N: ttyd 1.7.7-2922cb8 (libwebsockets 4.5.7-unknown)", "start command: bash",
"Listening on port: 7681", then the address lines of nanos. The probe asked "/" and got 200.

Does the project document these steps
Yes for the build. scripts/cross-build.sh at the pinned commit (header lines 3 to 4, the example "env BUILD_TARGET=mips
./scripts/cross-build.sh"; the amd64 case at lines 193 to 194) and .github/workflows/docker.yml lines 16 to 27 (apt packages
autoconf automake build-essential cmake curl file libtool; "env BUILD_TARGET=$arch ./scripts/cross-build.sh"; then
mkdir -p dist/$arch && cp build/ttyd dist/$arch/ttyd) are the source of the commands above. The README does not mention them.
The /tmp roots and the zlib URL are changes of this measurement, not in the project.

What is NOT known
- Whether the websocket shell works: the probe is an HTTP GET of "/". The command is "bash" and it was not checked that the
  package has a bash and a terminal; a connection from a browser was not made.
- The script builds zlib, json-c, libuv, openssl and libwebsockets from source and downloads them from several hosts; only the zlib
  download failed in these runs. The docker build step took 163 seconds; the time of the pre step was not printed.
