prometheus: Dockerfile that needs binaries and a built web UI before docker build

Repository prometheus/prometheus, commit ad8f26eed18a6aabfd9729bb281c6a3e53beabe9, Dockerfile in the root, context ".", port 9090 (http probe).

What the Dockerfile expects
Dockerfile lines 17-18: COPY .build/${OS}-${ARCH}/prometheus /bin/prometheus and COPY .build/${OS}-${ARCH}/promtool /bin/promtool, with OS=linux and ARCH=amd64 by default (lines 1-2 and 15-16). The other COPY lines (documentation/examples/prometheus.yml, LICENSE, NOTICE) are in the repository. The .dockerignore of the repository lets .build/linux-amd64/ into the context. Without the files the first round ended with: "/.build/linux-amd64/prometheus": not found.

Does the project document how to produce it
Partly. The README (section "Building from source") lists what is needed: Go of go.mod, NodeJS of web/ui/.nvmrc (24.21.0), npm 10. Makefile line 200-201: "build: assets assets-compress common-build". The target assets (lines 123-129) runs check-node-version, ui-install (pnpm install in web/ui and web/ui/react-app, lines 73-79) and ui-build. common-build is in Makefile.common (lines 234-237) and runs promu build, which writes the binaries prometheus and promtool in the repository root (PREFIX is the current directory, Makefile.common line 82). The file .promu.yml lists the binaries and the tags (netgo, builtinassets). The path .build/linux-amd64/ is what "promu crossbuild -p linux/amd64" writes; the CI workflow .github/workflows/ci.yml (job build, lines 240-272, step promci/build with promu crossbuild) uses that, inside docker containers. I did not run crossbuild: I ran "make build" (the documented local build) and copied the two binaries to .build/linux-amd64/. That copy is my step, not a documented one.
Makefile.common lines 398-405: the target promu downloads promu 0.20.0 from github releases with curl.

Commands run in CI (in the checked-out repository, before docker build)
  npm install -g pnpm@10 && make build && mkdir -p .build/linux-amd64 && cp prometheus promtool .build/linux-amd64/ && ls -l .build/linux-amd64
Added to the workflow of the check branch for all rows: actions/setup-node@v4 with node-version 24 (the .nvmrc asks 24.21.0; check-node-version.sh only warns). pnpm is not installed on the runner, the Makefile calls it, so it was installed with npm (version 10 is my choice; the project does not state one in the files I read).

CI measurement
Run 46189360492 (workflow top30, branch check/pb-b), job 141116390945. Lines read from the job log:
  ROW pre-build exit 0   (last lines: "-rwxr-xr-x ... prometheus" 151773140 bytes, "promtool" 124649868 bytes)
  ROW docker_build=ok seconds=214
  ROW convert_exit=0
  ROW compose_up=ok attempt=1
  ROW address=192.168.33.191:9090 answer=302
  ROW codes of the tries: 302
  ROW probe=success
  ROW result name=prometheus source=yes docker_build=ok converted=yes started=yes probe=success
Console of the instance: "Starting Prometheus Server" mode=server version="(version=3.16.0, branch=HEAD, revision=ad8f26eed18...)", build_context go=go1.26.10 platform=linux/amd64 tags=netgo,builtinassets..., "Start listening for connections" address=0.0.0.0:9090. The 302 is the answer of / (a redirect); the redirect target was not followed.

What is not known
The built UI (the pnpm build) was not checked beyond the binary starting with the tag builtinassets; that the web pages render was not looked at. The tool reported: the observation could not ask the port it saw ("port 43033 could not be asked for /: connection refused"), files created while it ran (/prometheus/lock, queries.active, wal) are carried as they were; the VOLUME /prometheus is not kept as a volume; uid and gid 65534 depend on a nanos that reads them from the manifest. The check of the Go version in .promu.yml (1.27) against go.mod (1.26.10) was not an issue: the binary was built with go1.26.10 (the toolchain of go.mod). The pre-build took about 3 minutes; its full output is in the artifact prebuild.log of the run, the job log shows only its last five lines.
