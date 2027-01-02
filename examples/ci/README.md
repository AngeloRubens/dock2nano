# CI example: convert, start with ops, probe, diagnose, repair

This is a template for a CI that was built on Docker or docker compose and now runs the same project on nanos. It has two files:

- examples/ci/github-actions.yml: a GitHub Actions workflow to copy into .github/workflows/.
- scripts/verify.sh: the loop that the workflow runs after the conversion. It is not in your repository: the workflow fetches it from the dock2nano repository, at the same commit as the tool (step "verify script").

## What it does

1. Installs dock2nano (go install at a pinned commit), fetches scripts/verify.sh from that commit, builds ops, takes the nanos kernels and the dns package with scripts/nanos-runtime.sh (without "ops update"; the copy is kept by actions/cache and refreshed once for each day that has a run, and the hub packages that the conversion downloads are kept too; ops itself reads the 7 bytes of latest.txt at every invocation) and makes kvm usable on the runner. The kvm step (udev rule and qemu wrapper), the qemu packages, the ops build at commit 2177c549 and the nightly nanos kernel follow the CI rows of this repository (.github/workflows/top30.yml on the branch check/top30-kvm, and docs/usage.md section 8). What differs from the rows: the rows build dock2nano from the checkout, the template installs it with go install at D2N_REF; the rows run the "ops compose up" line that the report prints, verify.sh runs "ops compose up -f COMPOSE_DIR/compose.yaml" itself (as e2e.yml does); the rows probe after a fixed sleep and a count of tries, verify.sh probes for WAIT_SECONDS; the rows build the packages with their own flags (--pull and --seconds as given in each row), the template has the convert flags you write.
2. Runs "dock2nano convert" on your docker-compose.yml or Dockerfile. This builds the packages and writes compose.yaml. The report says what was not converted; read it.
3. Runs scripts/verify.sh COMPOSE_DIR PROBE [TRIES] [WAIT_SECONDS]:
   - ops compose up -f COMPOSE_DIR/compose.yaml, in the background;
   - the probe, repeated for WAIT_SECONDS, until its readiness or HTTP assertions pass;
   - when the probe does not answer: the console of the instance is saved (console-attempt-N.txt), "dock2nano diagnose --console FILE" reads it and, when VERIFY_PACKAGE and VERIFY_IMAGE are set, "--repair" copies the files that the program could not find;
   - ops compose up again when something was repaired or when ops compose up itself failed (ip timeout, the dns instance can be late); the loop stops at TRIES;
   - the last line is always "VERIFY result=ok|fail|usage tries=N probe=... last=..." (one line; newlines of a wrong probe are replaced by spaces). The exit status is 0 for ok, 1 for fail, 2 for a usage error (result=usage).

In the probe, the text @ip@ stands for the address of the guest. The address is read again at every probe from the console of the instance named in VERIFY_INSTANCE ("assigned 192.168.33.N"). The subnet 192.168.33.0/24 is the one that ops compose gives its instances; the script looks for that prefix only, so on a setup with another subnet @ip@ finds no address (the probe answer is "noaddress") and you give the address yourself in PROBE.

The output directory (VERIFY_OUT, default ./verify-out) holds up-attempt-N.log, instances-attempt-N.txt, console-attempt-N.txt, diagnose-attempt-N.txt, diagnose-repair-attempt-N.txt and summary.txt. The workflow uploads it as an artifact.

## Prerequisites

- A runner with /dev/kvm and sudo (ubuntu-24.04 of GitHub has them), docker, Go.
- ops is built from source in the template (a pinned commit) and the nanos kernel is the nightly one, as in the rows of this repository. Pin what you trust.
- dock2nano is installed with go install; pin a commit or a tag instead of main.

## What to edit

- D2N_REF: a full 40-character commit sha of dock2nano. It selects the tool (go install) and the script (scripts/verify.sh fetched from raw.githubusercontent.com/D2N_REPO/D2N_REF/scripts/verify.sh). The template holds a placeholder, REPLACE_WITH_A_COMMIT_SHA; the step "check D2N_REF" stops the job with an error for the placeholder, a branch or a tag, because raw.githubusercontent.com and the Go module proxy can resolve a branch to different commits.
- D2N_REPO: the module path of dock2nano without github.com/ (go.mod says github.com/AngeloRubens/dock2nano), because "go install github.com/D2N_REPO@D2N_REF" needs the module path. A fork under another owner has another URL but the same module path, so go install cannot install it: clone the fork at the commit, run go build in it and install the binary instead of the step "dock2nano", and set the URL of the fetch step to the fork. The workflow of this repository (the template job) runs the install step as written when its repository is the module path, and builds the checkout otherwise; it says which in its log.
- The convert step: your compose file or Dockerfile. The step has set -o pipefail so that a failed convert fails the step.
- VERIFY_INSTANCE: the instance name shown by "ops instance list" (not the name of the service in the compose file; for a compose project it is the name that ops compose gave the instance).
- PROBE: for a web service http://@ip@:PORT/path; for a plain port @ip@:PORT.
- "VERIFY_EXPECT_STATUS" selects an exact three-digit HTTP status from 200 through 599. HTTP probes without assertions accept 2xx or 3xx. For a body assertion without an exact status, the response must be 2xx. The probe checks the response from the requested URL without following redirects.
- "VERIFY_EXPECT_BODY" requires a literal substring of the response body, including any line breaks in the value. The response may be at most 1 MiB. The body is kept in a temporary file (.probe-body.XXXXXXXX in VERIFY_OUT) during the probe and is omitted from the logs. verify.sh removes the file when it ends, also after TERM; SIGKILL cannot run that cleanup, so a caller that stops verify.sh with SIGKILL must remove the .probe-body.* files before it uploads VERIFY_OUT (scripts/acceptance.py does this after its timeout).
- "VERIFY_HOST" sets the HTTP "Host" header while the URL still determines where curl connects. For example, set it to a hostname in Django's "ALLOWED_HOSTS" when "PROBE" uses "@ip@". Use a hostname with an optional numeric port from 1 through 65535.
- The HTTP variables are optional, and empty values act as unset. A TCP probe accepts a connection to an open port.
- For the repair: VERIFY_PACKAGE (the package folder under $OPS_HOME/.ops/local_packages/amd64/; the folder is named PROJECT_SERVICE, so the pattern is like .../amd64/*_web; one glob, spaces are allowed, a newline is not; the first match that is a folder is used, a match that is a file is skipped) and VERIFY_IMAGE (the image convert built for that service).
- The pins of ops (scripts/nanos-runtime.sh of D2N_REF names the commit) and dock2nano. D2N_REF must be a commit that holds scripts/nanos-runtime.sh.

## What it does not prove

- A readiness probe checks one HTTP response status or TCP connection. HTTP assertions check the configured status and body substring for one response.
- The repair copies files that the console named as missing. It does not know whether the repair is enough; the loop tries again and the probe decides.
- Nothing here shows that the nanos run behaves like the docker run under load, or that a service you did not probe works.
- The convert report lists what was not converted (volumes that are not simple, networks, replicas, healthcheck). This script does not read it.
- Reaching the probe on the first attempt means that no repair was needed, not that the repair branch works.

The last line of verify.sh is "VERIFY result=ok|fail|usage ...". usage (exit status 2) is a wrong argument or variable: the probe must be http(s)://HOST:PORT/path or HOST:PORT (a probe that is not shows as probe=invalid); TRIES is a whole number of at least 1; TRIES, WAIT_SECONDS, VERIFY_PROBE_INTERVAL and VERIFY_UP_GRACE are whole numbers of at most nine digits; VERIFY_PACKAGE, VERIFY_INSTANCE and COMPOSE_DIR hold no newline; COMPOSE_DIR holds compose.yaml.

Linux only: verify.sh uses setsid, GNU timeout and sudo kill on a process group. ops compose up runs in its own process group (setsid), and its group id is written to VERIFY_OUT/up.pgid. When the probe does not answer, verify.sh waits up to VERIFY_UP_GRACE seconds (default 30) for it to end: ended with an error counts as "failed" (the next attempt brings it up again), still running counts as "running". After a run that does not end ok, a still running ops compose up is ended too (the exit of verify.sh). Before the next attempt the process group is ended (TERM, then KILL after ten seconds) and waited for, and only then does "ops compose down" run.

## What is tested, and when

scripts/nanos-runtime.sh is tested by scripts/test-nanos-runtime.sh (stub curl and ops: a miss, a fresh and an old copy, a broken, incomplete or foreign artifact, servers that are down or answer with a wrong file, and the set of hub packages: checked, pruned, capped and not replaced when it could not be read), run by ci.yml on every push. The steps of the template that fetch the script, keep it with actions/cache and keep the hub packages are not run by any workflow.

.github/workflows/ci.yml runs scripts/test-verify.sh (job test) and shellcheck on scripts/*.sh and the Python tests of the acceptance harness (job scripts) on every push. .github/workflows/verify-example.yml runs on a push to feat/ci-example, to main and to mut/ci-** branches when scripts/verify.sh, scripts/test-verify.sh, examples/ci, cmd/diagnose.go, internal/diagnose or the workflow change, and by hand. It has: shellcheck on the two scripts; stubs (scripts/test-verify.sh: fake ops, dock2nano and curl; the retry after a repair, the stop when nothing was repaired, the retry after a failed "ops compose up", HTTP assertions, and usage errors); template (the fetch step and the convert step of the template, run as written); and, on feat/ci-example, main, mut/ci-rows-* branches (mutation tests of these rows) and by hand only, two rows with the real ops and kvm (examples/two-services: one that answers, one with a wrong port that must end in VERIFY result=fail). A Go test (cmd/diagnose_test.go) reads the pattern of the summary line from scripts/verify.sh and checks it against what dock2nano diagnose prints.
