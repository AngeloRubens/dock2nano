datasette (simonw/datasette 775e8ba28525c6f7ca9552f126f1f88261978c2a, Dockerfile, context ".", port 8001)

What failed
The Dockerfile has "ARG VERSION" with no default (line 5) and installs
https://github.com/simonw/datasette/archive/refs/tags/${VERSION}.zip (line 13). With no value the URL ends in
"tags/.zip" and the docker build fails with HTTP 404 (first round, docs/top30.md). The tool reads ARG defaults only,
so the value has to come from a compose file with build.args or, with --dockerfile, from --build-arg VERSION=VALUE.

Steps that fixed it (as run in CI)
1. Build argument VERSION=1.0a44 (a tag of the repository; it is the newest tag listed by the GitHub API on the day of
   the run, 2026-11-28; the pinned commit is not that tag, so the installed code is the tag, not the commit).
2. A compose file written by the workflow (field bargs):
     services:
       datasette:
         build: {context: ".", dockerfile: Dockerfile, args: {VERSION: "1.0a44"}}
   and the convert run with -f on it.
3. The image as built starts "datasette" with the default host 127.0.0.1 (docker run of the image in CI:
   "Uvicorn running on http://127.0.0.1:8001"), so nothing outside the machine can reach it. First attempt result: the
   row converted and started on nanos, address 192.168.33.90, 40 probe tries all 000 (no answer). The second attempt
   added a command to the service (field ccmd): command: ["datasette", "-p", "8001", "-h", "0.0.0.0"].

CI result
Attempt 1, run 46189234803, job 141116021660: docker_build=ok, converted=yes, started=yes, probe=no-answer.
Attempt 2, run 46190709706, job 141120607732: docker_build=ok seconds=18, convert_exit=0, compose_up=ok attempt=1,
address=192.168.33.17:8001 answer=200, codes of the tries: 200, probe=success. The console shows
"Uvicorn running on http://0.0.0.0:8001". The manifest has Args python3.11 /usr/local/bin/datasette -p 8001 -h 0.0.0.0.
The body starts with "<title>Datasette: _memory</title>".

Does the project document it
Version: the Dockerfile itself (lines 3-5: "Version of Datasette to install, e.g. 0.55; docker build . -t datasette
--build-arg VERSION=0.55"). Host: docs/installation.rst lines 189-191 at the pinned commit:
"docker run -p 8001:8001 -v `pwd`:/mnt datasetteproject/datasette datasette -p 8001 -h 0.0.0.0 /mnt/fixtures.db".

Not known
Whether the pinned commit itself (not a tag) builds: the install is from the tag zip. Whether a database file given
by a volume works (not tried: no volume, datasette serves the in-memory database). The workflow change needed for
the command with several words (the ccmd text is split on spaces) is in the check branch only.
