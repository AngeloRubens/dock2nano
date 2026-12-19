coredns: Dockerfile that needs a binary built before docker build

Repository coredns/coredns, commit a0606842e8fa7136e8157494d92d4beb098221e1, Dockerfile in the root, context ".", port 53 (tcp probe).

What the Dockerfile expects
Dockerfile line 8: COPY coredns /coredns. The file "coredns" must exist in the build context. The .dockerignore of the repository (lines 1-2: "*" then "!coredns") lets only that file into the context. Without it the first round ended with: "/coredns": not found.

Does the project document how to produce it
Yes. Makefile line 21-25 (all: coredns; the target coredns runs "CGO_ENABLED=0 go build -tags=grpcnotrace ... -o coredns", after the target check, lines 27-32, that runs "go generate coredns.go" and "go get"). Line 18 of the Makefile sets GOTOOLCHAIN to the version in .go-version, so the toolchain that the project asks for is downloaded by go itself. The README of the project is not needed for this step.

Commands run in CI (in the checked-out repository, before docker build)
  make coredns && ls -l coredns
The runner had Go 1.26.0 (setup-go of the dock2nano go.mod); the Makefile switched to the toolchain of .go-version (the console of the program prints go1.27.4). Nothing else was installed.

CI measurement
Run 46189360492 (workflow top30, branch check/pb-b), job 141116390766. Lines read from the job log:
  ROW pre-build exit 0   (last lines: the go build packages, then "-rwxr-xr-x 1 runner runner 78880928 coredns")
  ROW docker_build=ok seconds=106
  ROW convert_exit=0
  ROW compose_up=ok attempt=1
  ROW address=192.168.33.128:53 answer=open
  ROW probe=success
  ROW result name=coredns source=yes docker_build=ok converted=yes started=yes probe=success
Console of the instance: "CoreDNS-1.15.0", "linux/amd64, go1.27.4, a060684", ".:53", and "[WARNING] Failed to set GOMAXPROCS: open /proc/self/mountinfo: no such file or directory".

What is not known
The probe is an open TCP port 53; no DNS query was sent, so that the Corefile answers queries is not measured. The report of the tool had warnings "could not read /proc/net/tcp ... exit status 127" (the image is distroless: no cat), so the observation of the program was limited; the result rests on the image config. The binary was built for the host (linux/amd64) with the default build flags of the Makefile, not with the flags of the release process (Makefile.release). The setcap step of the Dockerfile ran in docker; whether the capability matters on nanos was not looked at.
