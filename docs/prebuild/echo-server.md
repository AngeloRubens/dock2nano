echo-server (jmalloc/echo-server) with a pre-build step

Repository and commit: jmalloc/echo-server 332dd6e8153b4315a3581a990f0b849f914a9a93, Dockerfile at the root, context ".", port 8080.

What the Dockerfile expects
The Dockerfile (path Dockerfile at the pinned commit) is "FROM scratch", declares ARG TARGETPLATFORM and does
COPY artifacts/build/release/$TARGETPLATFORM/echo-server /bin/echo-server. With docker build on linux/amd64 the
source path is artifacts/build/release/linux/amd64/echo-server. The directory is not in the repository: a static
binary that the project builds before docker build. First round (docs/top30.md): docker build fails with
"/artifacts/build/release/linux/amd64/echo-server": not found.

Command that produced it (as run in CI, field pre of the row, run in the root of the checked-out repository)
  make artifacts/build/release/linux/amd64/echo-server && ls -l artifacts/build/release/linux/amd64/
The Makefile includes .makefiles/Makefile and .makefiles/pkg/go/v1/Makefile, which it downloads on first use from
makefiles.dev. The first lines of prebuild.log show what that target ran:
  CGO_ENABLED=0 GOOS="linux" GOARCH="amd64" go build -tags=release -buildmode=default -trimpath -v -ldflags "-X main.version=0.0.0+332dd6e -s -w" -o "artifacts/build/release/linux/amd64/echo-server" "./cmd/echo-server"
The binary was 8474786 bytes. Go is the one of the runner (setup-go with the version of the go.mod of dock2nano); the go.mod of the project says go 1.25.0.

Result lines read from the log of the job (workflow top30 on branch check/pb-a of AngeloRubens/dock2nano)
  Run 46189259615, job 141116102463: ROW pre-build exit 0; ROW docker_build=ok seconds=13; ROW convert_exit=0;
    ROW compose_up=ok attempt=1; ROW address=192.168.33.167:8080 answer=200;
    ROW result name=echo-server source=yes docker_build=ok converted=yes started=yes probe=success
  Run 46189943690, job 141118217651: same, answer=200, probe=success
  Run 46190736178, job 141120692548: ROW pre-build exit 0; docker_build=ok seconds=13; address=192.168.33.155:8080 answer=200; probe=success
Console of the instance (run 46189259615): "Echo server listening on port 8080." then the address lines of nanos.
The probe asked "/" and got 200. Kvm was on (the workflow wraps qemu with accel=kvm and -cpu host).

Does the project document these steps
Partly. README.md at the pinned commit, around lines 79 to 82, says the docker image "can be built locally with:
make docker". The CI workflow .github/workflows/ci.yml line 21 runs "make ci". Neither names the target
artifacts/build/release/linux/amd64/echo-server; that name comes from the Dockerfile COPY line and from the
makefiles.dev include of the Makefile (lines 1 to 12), so the exact target was derived, not copied from the docs.
"make docker" itself was not run.

What is NOT known
- Whether "make docker" produces the same file (it was not run).
- The content of the downloaded .makefiles at the time of the run is not pinned: the build depends on makefiles.dev.
- Only the root path "/" was asked; no other route of the server was tested.
