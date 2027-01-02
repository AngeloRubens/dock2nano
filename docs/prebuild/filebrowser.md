filebrowser (filebrowser/filebrowser) with a pre-build step

Repository and commit: filebrowser/filebrowser 833d908884d5c801f30f5c098d7977177eb3a36b, Dockerfile at the root, context ".", port 80.

What the Dockerfile expects
Dockerfile at the pinned commit: a second stage FROM busybox:1.37.0-musl with COPY --chown=user:user filebrowser /bin/filebrowser
(a binary named filebrowser at the root of the context), plus docker/common/ and docker/alpine/ (in the repository) and files
from an alpine stage. The binary is not in the repository (.gitignore has /filebrowser). First round: "/filebrowser": not found.

Commands that produced it (as run in CI, field pre of the row, in the root of the checked-out repository)
  sudo npm install -g pnpm@10.33.4 && (cd frontend && pnpm install --frozen-lockfile && pnpm run build)
  && CGO_ENABLED=0 go build -ldflags='-s -w' -o filebrowser . && ls -l filebrowser
The workflow has an extra step before the row: actions/setup-node@v4 with node 24 (frontend/package.json says engines node >=24).
The pnpm version is the one of "packageManager" in frontend/package.json (10.33.4). The binary was 36585634 bytes. The frontend
build writes frontend/dist, which the Go code embeds. Go is the one of the runner (setup-go with the version of the go.mod of dock2nano); go.mod of the project says go 1.25.0.
The version string is not set (-X flags of the project are left out), so the binary reports its default version.

Result lines read from the log of the job (workflow top30, branch check/pb-a of AngeloRubens/dock2nano)
  Run 46189259615, job 141116102758: ROW pre-build exit 0; ROW docker_build=ok seconds=70; ROW convert_exit=0; ROW compose_up=ok attempt=1;
    ROW address=192.168.33.32:80 answer=200; ROW result name=filebrowser source=yes docker_build=ok converted=yes started=yes probe=success
  Run 46189943690, job 141118217311: pre-build exit 0; docker_build=ok seconds=62; answer=200; probe=success
  Run 46190736178, job 141120692423: pre-build exit 0; docker_build=ok seconds=67; address=192.168.33.26:80 answer=200; probe=success
Console (run 46189259615): "Using config file: /config/settings.json", "Using database: /database/filebrowser.db",
"NOTICE: File Browser is being wound down", "Listening on [::]:80". The probe asked "/" and got 200.

Does the project document these steps
Yes. CONTRIBUTING.md at the pinned commit (section Build, about lines 20 to 47) says "task build", and installing the frontend with
pnpm install and pnpm run build. Taskfile.yml lines 4 to 25 define build:frontend (pnpm install --frozen-lockfile; pnpm run build in
frontend) and build:backend (go build ... -o filebrowser .). .github/workflows/ci.yaml lines 70 to 90 (job build) runs "task build".
The pre command above runs the content of the two tasks directly, because build:backend runs "git describe --tags", which fails in the
shallow clone of the workflow (one commit, no tags); task itself was not run. CGO_ENABLED=0 is the setting of .goreleaser.yml (lines 9 to 10).

What is NOT known
- Whether "task build" gives the same binary (not run).
- Only "/" was asked; the login and the file operations were not tried. The first start creates the database in /database.
