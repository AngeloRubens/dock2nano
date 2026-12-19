redlib (redlib-org/redlib ba116c1186f6b0f9d45f0ae50c827e13eb2f5ea2, Dockerfile, context ".", port 8080)

What failed
The Dockerfile has "ARG TARGET" with no default (line 3) and downloads
https://github.com/redlib-org/redlib/releases/latest/download/redlib-${TARGET}.tar.gz (line 7). With TARGET empty the
file name is "redlib-.tar.gz", which does not exist: curl gets a 404 page and tar fails (the first-round error
"RUN curl of the release tarball did not complete successfully").

Steps that fixed the build (as run in CI)
Build argument TARGET=x86_64-unknown-linux-musl, given through a compose file with build.args (field bargs). The value
is one of the asset names of the latest release as the GitHub API lists them: redlib-x86_64-unknown-linux-musl.tar.gz,
redlib-aarch64-unknown-linux-musl.tar.gz, redlib-armv7-unknown-linux-musleabihf.tar.gz.

CI result
Attempt 1, run 46189234803, job 141116021642: docker_build=ok seconds=5, convert_exit=0, compose_up=ok attempt=1,
address 192.168.33.44, 40 tries all 000, probe=no-answer. Not solved at the probe.
The console of the instance is only OAuth errors, one every 5 s, ending with "Failed to create OAuth client (mobile +
generic)": "error sending request for uri (https://www.reddit.com/auth/v2/oauth/access-token/loid): client error
(Connect)". It never prints "Starting Redlib..." and nmap of ports 1-10000 saw no open port. The same image under docker
prints "Got an invalid response from reddit ... 403 Forbidden", then "Starting Redlib...", "Running Redlib v0.40.0 on
[::]:8080!" (docker run in the same job). So the program in the unikernel could not connect to reddit.com and does not
start its server; under docker it connects (and is refused with 403) and starts. The log of the job has no "ROW diagnose" output (the lines of the diagnose step are not in it), so no diagnose result is reported. No second attempt was made for this row: nothing
in the project documents a step that gives a nanos instance an outbound connection.

Does the project document it
The Dockerfile only (lines 3 and 7). The README at the pinned commit does not mention TARGET; its docker section uses
the image quay.io/redlib/redlib:latest (README.md, "Docker" section, lines 171-217). scripts/build-musl-docker.sh
shows the three target names.

Not known
Why the connect fails in the unikernel (no route out from the ops compose network, DNS, or the TLS client of the
program): not measured. Whether the server would start after more waiting: the console of the whole row (about 10
minutes after start) never printed the start lines. The release used is "latest" at run time, not the pinned commit.
