# CI example: convert, start with ops, probe, diagnose, repair

This is a template for a CI that was built on Docker or docker compose and now runs the same project on nanos. It has two files:

- examples/ci/github-actions.yml: a GitHub Actions workflow to copy into .github/workflows/.
- scripts/verify.sh: the loop that the workflow runs after the conversion.

## What it does

1. Builds dock2nano and ops, and makes kvm usable on the runner. These steps are the ones that the CI rows of this repository run (.github/workflows/top30.yml, and the wrapper of qemu in docs/usage.md section 8).
2. Runs "dock2nano convert" on your docker-compose.yml or Dockerfile. This builds the packages and writes compose.yaml. The report says what was not converted; read it.
3. Runs scripts/verify.sh COMPOSE_DIR PROBE [TRIES] [WAIT_SECONDS]:
   - ops compose up -f COMPOSE_DIR/compose.yaml, in the background;
   - the probe, repeated for WAIT_SECONDS: an HTTP status 2xx or 3xx for an http:// URL, an open port for HOST:PORT;
   - when the probe does not answer: the console of the instance is saved (console-attempt-N.txt), "dock2nano diagnose --console FILE" reads it and, when VERIFY_PACKAGE and VERIFY_IMAGE are set, "--repair" copies the files that the program could not find;
   - ops compose up again when something was repaired or when ops compose up itself failed (ip timeout, the dns instance can be late); the loop stops at TRIES;
   - the last line is always "VERIFY result=ok|fail tries=N probe=... last=...". The exit status is 0 for ok, 1 for fail, 2 for a usage error.

In the probe, the text @ip@ stands for the address of the guest. The address is read again at every probe from the console of the instance named in VERIFY_INSTANCE ("assigned 192.168.33.N").

The output directory (VERIFY_OUT, default ./verify-out) holds up-attempt-N.log, instances-attempt-N.txt, console-attempt-N.txt, diagnose-attempt-N.txt, diagnose-repair-attempt-N.txt and summary.txt. The workflow uploads it as an artifact.

## Prerequisites

- A runner with /dev/kvm and sudo (ubuntu-24.04 of GitHub has them), docker, Go.
- ops is built from source in the template (a pinned commit) and the nanos kernel is the nightly one, as in the rows of this repository. Pin what you trust.
- dock2nano is installed with go install; pin a commit or a tag instead of main.

## What to edit

- The convert step: your compose file or Dockerfile.
- VERIFY_INSTANCE: the name of the service whose console is read.
- PROBE: for a web service http://@ip@:PORT/path; for a plain port @ip@:PORT.
- For the repair: VERIFY_PACKAGE (the package folder under $OPS_HOME/.ops/local_packages/amd64/, a glob is allowed) and VERIFY_IMAGE (the image convert built for that service).
- The pins of ops and dock2nano.

## What it does not prove

- A green probe is an HTTP status 2xx or 3xx, or an open port. It does not say that the program does the work, that its data is right or that every route answers. A 403 or 404 is not green here, although the server runs.
- The repair copies files that the console named as missing. It does not know whether the repair is enough; the loop tries again and the probe decides.
- Nothing here shows that the nanos run behaves like the docker run under load, or that a service you did not probe works.
- The convert report lists what was not converted (volumes that are not simple, networks, replicas, healthcheck). This script does not read it.
- Reaching the probe on the first attempt means that no repair was needed, not that the repair branch works.

The script is run on this repository by .github/workflows/verify-example.yml (a row that answers, and a row with a wrong port that must end in VERIFY result=fail).
