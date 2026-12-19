tile38: Dockerfile that needs a release package built before docker build

Repository tidwall/tile38, commit 34f86375d07fa89d90a4afb5132a8e35af1583e4, Dockerfile in the root, context ".", port 9851 (tcp probe).

What the Dockerfile expects
Dockerfile lines 9-11: ADD packages/tile38-$VERSION-$TARGETOS-$TARGETARCH/tile38-server, tile38-cli and tile38-benchmark. Three build arguments are involved: VERSION (declared on line 3, no default), TARGETOS and TARGETARCH (docker sets them, linux and amd64). Without VERSION the first round ended with: "/packages/tile38--linux-amd64/tile38-benchmark": not found. The repository has no .dockerignore.

Does the project document how to produce it
Yes. Makefile lines 22-29 (target package) call scripts/package.sh for six platforms; scripts/package.sh lines 9-30 build with "GOOS=$GOOS GOARCH=$GOARCH make all" and put tile38-server, tile38-cli, tile38-benchmark in packages/tile38-$VERSION-$GOOS-$GOARCH, with VERSION=$(git describe --tags --abbrev=0) (line 9). scripts/docker-push.sh lines 8-9 and 36-40 show how the project passes the version to the docker build: --build-arg VERSION=$GIT_VERSION, the same git describe, with the repository from "make package" in the context. scripts/RELEASE.md line 8 names "make package". scripts/build.sh runs core/gen.sh and go build with CGO_ENABLED=0.

Commands run in CI (in the checked-out repository, before docker build)
  git describe --tags --abbrev=0 && scripts/package.sh Linux linux amd64 && ls -l packages/tile38-1.38.0-linux-amd64
Only the Linux amd64 line of "make package" was run (the other five platforms are not needed). The row has full: "yes" in the matrix, so the workflow fetched the full history and the tags (git describe needs the tag; the default fetch is depth 1). The build argument VERSION=1.38.0 was given in the matrix (bargs); I found 1.38.0 as the nearest tag with the GitHub API (tag 1.38.0 is 9 commits behind the pinned commit) before the run, and the run confirmed it: the directory packages/tile38-1.38.0-linux-amd64 was made by the script with the version it computed, and the docker build found the files.

CI measurement
Run 46189360492 (workflow top30, branch check/pb-b), job 141116391074. Lines read from the job log:
  ROW pre-build exit 0   (last lines: LICENSE, README.md, tile38-benchmark, tile38-cli, tile38-server 97748589 bytes)
  ROW docker_build=ok seconds=94
  ROW convert_exit=0
  ROW compose_up=ok attempt=1
  ROW address=192.168.33.66:9851 answer=open
  ROW probe=success
  ROW result name=tile38 source=yes docker_build=ok converted=yes started=yes probe=success
Console of the instance: "Tile38 1.38.0 (34f8637) 64 bit (amd64/linux)", "Server started", "AOF loaded 0 commands", "Ready to accept connections at [::]:9851".

What is not known
The probe is an open TCP port; no command (for example PING with tile38-cli) was sent. The VERSION value was fixed by hand in the matrix: a user would take it from git describe or from the release script; the tool does not compute it. The tool reported that files created during observation (/data/appendonly.aof, /data/config, /data/queue.db) are carried as they were and that the VOLUME /data is not kept as a volume.
