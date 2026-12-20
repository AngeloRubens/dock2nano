etcd: Dockerfile that needs a release directory built before docker build

Repository etcd-io/etcd, commit 1f940dc7ecd194bfc4d1de602c5f0f3aef87586f, Dockerfile in the root, context ".", port 2379 (tcp probe).

What the Dockerfile expects
Dockerfile lines 3-9: three build arguments without a default (TARGETARCH, VERSION, BUILDDIR) and ADD ${BUILDDIR}/etcd-${VERSION}-linux-${TARGETARCH}/etcd, etcdctl and etcdutl into /usr/local/bin. Docker sets TARGETARCH (amd64); VERSION and BUILDDIR must be given. Without them the first round ended with: "/etcd--linux-amd64/etcd": not found. The repository has no .dockerignore.

Does the project document how to produce it
Yes, in two ways, both in the repository.
1. scripts/build-docker.sh (lines 30-46 and 56-62): BUILDDIR defaults to "release"; for each platform it downloads the release tarball etcd-${VERSION}-linux-${arch}.tar.gz from the github releases of the project and unpacks it in ${BUILDDIR}; then it runs "docker build --build-arg VERSION=... --build-arg BUILDDIR=... --build-arg TARGETARCH=$(go env GOARCH) ." (lines 58-62). That path uses published release binaries, not the source at the pinned commit; I did not use it.
2. From source: Makefile lines 7-9 (target build runs ./scripts/build.sh, which writes etcd, etcdctl, etcdutl in bin/). scripts/build-binary.sh (lines 94-103, function package at 43-65) shows how the project lays out a release: it runs "GO_LDFLAGS=\"-s -w\" ./scripts/build.sh" with GOOS and GOARCH set and copies etcd, etcdctl, etcdutl into a directory etcd-${VER}-${GOOS}-${GOARCH}. I did the same for linux/amd64 only, in the directory release/etcd-3.8.0-alpha.0-linux-amd64. The version string 3.8.0-alpha.0 is the Version of api/version/version.go line 29 at the pinned commit; it only names the directory and has to equal the build argument VERSION. The copy of the three binaries into that directory is my step following build-binary.sh, not a command that the project runs on its own for this commit.
The go.mod asks for go 1.27 and toolchain go1.27.4 (.go-version: 1.27.4); the runner had Go 1.26.0 and go switched to the toolchain by itself.

Commands run in CI (in the checked-out repository, before docker build), and the build arguments
  GOOS=linux GOARCH=amd64 GO_LDFLAGS="-s -w" ./scripts/build.sh && mkdir -p release/etcd-3.8.0-alpha.0-linux-amd64 && cp bin/etcd bin/etcdctl bin/etcdutl release/etcd-3.8.0-alpha.0-linux-amd64/ && ls -l release/etcd-3.8.0-alpha.0-linux-amd64
  build arguments (matrix field bargs): VERSION=3.8.0-alpha.0 BUILDDIR=release

CI measurement, attempt 1 (as the Dockerfile and the documented steps give it)
Run 46189360492 (workflow top30, branch check/pb-b), job 141116390977. Lines read from the job log:
  ROW pre-build exit 0   ("SUCCESS: etcd_build (GOARCH=amd64)"; etcd 25264288 bytes, etcdctl 17346720, etcdutl 17318048)
  ROW docker_build=ok seconds=52
  ROW convert_exit=0
  ROW compose_up=ok attempt=1
  ROW address=192.168.33.231:2379 answer=closed
  ROW probe=no-answer
  ROW result name=etcd source=yes docker_build=ok converted=yes started=yes probe=no-answer
So the prebuild fixed the original error (the build, the conversion and the start work), but the port did not answer. The console of the instance shows etcd running as a single member: "serving client traffic insecurely", address 127.0.0.1:2379, "ready to serve client requests", raft leader elected. The diagnose step of the tool said "no known failure found in the console" (with and without --repair); a restart after the repair step gave address 192.168.33.4 and codes 000 for all 24 tries.
Cause, from the log of the same job: the line "ROW docker run of the image as it is" (docker, not nanos) shows the same default: "configuring client listeners","listen-client-urls":["http://localhost:2379"]. The image has no flag and no variable that makes etcd listen on a non-loopback address, so the container is reachable only from inside; the Dockerfile CMD is just /usr/local/bin/etcd (line 17). It is the behaviour of the image, not of the prebuild.

CI measurement, attempt 2 (measurement beyond the Dockerfile)
Run 46190885385 (same workflow, branch check/pb-b, matrix limited to etcd), job 141121161588. The only difference: the workflow field env put two variables into the manifest of the package after the conversion (this is a measurement; the tool does not do it, and a user would pass them in the environment of the service in docker-compose.yml): ETCD_LISTEN_CLIENT_URLS=http://0.0.0.0:2379 and ETCD_ADVERTISE_CLIENT_URLS=http://0.0.0.0:2379. Lines read from the job log:
  ROW pre-build exit 0
  ROW docker_build=ok seconds=37
  ROW convert_exit=0
  ROW injected env into .../etcd_etcd/package.manifest: ETCD_LISTEN_CLIENT_URLS=... ETCD_ADVERTISE_CLIENT_URLS=...
  ROW compose_up=ok attempt=1
  ROW address=192.168.33.212:2379 answer=open
  ROW probe=success
  ROW result name=etcd source=yes docker_build=ok converted=yes started=yes probe=success

What is not known
The probe is an open TCP port: no put or get with etcdctl was run. The variable names ETCD_LISTEN_CLIENT_URLS and ETCD_ADVERTISE_CLIENT_URLS are the etcd convention (flag name in capitals with the prefix ETCD_); I did not read the place in the etcd source or documentation that states it, but the port opened. The release layout is built from the source of the pinned commit, which is not the same as the published tarball. Only linux/amd64 was built. In a docker-compose.yml of a user the listen address would come from the compose file; this was not tried through the compose reader of the tool.
