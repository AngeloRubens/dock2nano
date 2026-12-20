ntfy (binwiederhier/ntfy) with a pre-build step

Repository and commit: binwiederhier/ntfy 889b6f071acd6a6ab5dcc7cc802a8a9b457cf2c0, Dockerfile at the root, context ".", port 80.

What the Dockerfile expects
Dockerfile at the pinned commit: FROM alpine, apk add tzdata, COPY ntfy /usr/bin, EXPOSE 80/tcp, ENTRYPOINT ["ntfy"] and no CMD.
The binary named ntfy at the root of the context is not in the repository. First round: "/ntfy": not found. .dockerignore has
"dist", "*/node_modules" and "Dockerfile*", so the file has to be copied from dist/ to the root.

Commands that produced it (as run in CI, field pre of the row, in the root of the checked-out repository)
  sudo apt-get install -y qemu-user && make web && make cli-deps-all && export PATH=$PATH:$(go env GOPATH)/bin
  && make cli-linux-amd64 && cp dist/ntfy_linux_amd64_linux_amd64_v1/ntfy ntfy && ls -l ntfy
and in the field cargs of the row (extra argument of dock2nano convert): --command ntfy=serve
The workflow has an extra step before the row: actions/setup-node@v4 with node 24 (the node of ntfy's own CI). What the make targets do
(Makefile at the pinned commit): web runs npm ci and the web build and moves the result to server/site; cli-deps-all installs
goreleaser v2 (latest) with go install; cli-linux-amd64 (depends on cli-deps-static-sites, which touches placeholders in server/docs
and server/site) runs "goreleaser build --snapshot --clean --id ntfy_linux_amd64". The goreleaser build is CGO, static, with
tags sqlite_omit_load_extension,osusergo,netgo (.goreleaser.yml lines 7 to 15). A post-build hook (check-cpu-baseline.sh) runs the
binary under qemu-x86_64 when CI is set, so qemu-user is installed first (the same package is in "make build-deps-ubuntu").
The binary is in dist/ntfy_linux_amd64_linux_amd64_v1/ntfy (58335000 bytes); my first guess of the directory name, dist/ntfy_linux_amd64_v1,
was wrong (run 46189259615: "cp: cannot stat 'dist/ntfy_linux_amd64_v1/ntfy'").
The documentation pages (docs) are NOT built: "make cli-linux-amd64" uses an empty placeholder server/docs/index.html. So the web UI is real,
the embedded docs of the binary are empty.

Why --command ntfy=serve
With the Dockerfile as it is, the container runs "ntfy" without a command: it prints the help and stops with status 0 ("docker run of the
image as it is": 42 lines of help). In run 46189943690 the conversion observed that and the instance never got an address
(ROW first error of ops compose up: ip timeout). The project says to start the server with "ntfy serve": docs/install.md at the pinned
commit, line 19 ("To run the ntfy server, then just run ntfy serve") and line 41. A Docker user adds "serve" on the command line of
docker run; the tool has no command line, so it takes it with --command SERVICE=COMMAND (documented in the usage text of the tool).
This is an input of the user, not found by the tool: the report of the conversion says so ("the output was observed with this command and must be reviewed").

Result lines read from the log of the job (workflow top30, branch check/pb-a of AngeloRubens/dock2nano)
  Run 46189259615, job 141116102716: pre-build ended on the wrong cp path; ROW result docker_build=not-run
  Run 46189943690, job 141118217519: ROW pre-build exit 0; ROW docker_build=ok seconds=173; ROW convert_exit=0;
    ROW first error of ops compose up: ip timeout; ROW result ... docker_build=ok converted=yes started=no probe=not-run
    (no command: the image prints its help and exits)
  Run 46190736178, job 141120692477: ROW pre-build exit 0; ROW docker_build=ok seconds=255; ROW extra arguments of convert: --command ntfy=serve;
    ROW convert_exit=0; ROW compose_up=ok attempt=1; ROW address=192.168.33.45:80 answer=200;
    ROW result name=ntfy source=yes docker_build=ok converted=yes started=yes probe=success
Console (run 46190736178): "INFO Listening on :80[http], ntfy v0.0.0-next, log level is INFO (tag=startup)", then "INFO Server stats ...".
The probe asked "/" and got 200.

Does the project document these steps
Yes. Makefile targets web, cli-linux-amd64 and build-deps-ubuntu at the pinned commit; .github/workflows/build.yaml (job build:
make build-deps-ubuntu, then make build); the Makefile has "cli-linux-amd64: cli-deps-static-sites" with "goreleaser build --snapshot
--clean --id ntfy_linux_amd64". The step that copies the file from dist/ to the root is not in the project: a comment in build.yaml (job docker-build) says "Dockerfile-build is not used in releases", about the other file Dockerfile-build. Which Dockerfile the release uses was not read.

What is NOT known
- Whether the full "make build" (all platforms, real docs) gives the same linux/amd64 binary: not run.
- Only "/" was asked; publishing and subscribing to a topic were not tried. The state directories of ntfy (cache, attachments) were not checked.
