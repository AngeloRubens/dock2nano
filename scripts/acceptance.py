#!/usr/bin/env python3
"""Plan isolated acceptance jobs, run one job, or summarize the run artifacts."""

import argparse
import http.client
import json
import os
from pathlib import Path
import re
import shutil
import stat
import signal
import subprocess
import time
import traceback


ROOT = Path(__file__).resolve().parents[1]
CATALOG = json.loads((ROOT / "testdata/acceptance/rows.json").read_text())
STAGES = ("source", "prebuild", "docker_start", "docker_function",
          "convert", "nanos_start_function", "nanos_down", "nanos_restart_function")


def plan(args):
    rows = {row["name"]: row for row in CATALOG["rows"]}
    selected = args.rows.split(",") if args.rows else list(rows)
    selected = [name.strip() for name in selected]
    if not set(selected) <= rows.keys() or len(set(selected)) != len(selected):
        raise SystemExit(f"Select distinct rows from: {', '.join(rows)}")
    if not 1 <= args.repeats <= 5:
        raise SystemExit("repeats must be between 1 and 5")
    variants = ["current", "baseline"] if args.variant == "both" else [args.variant]
    jobs = [{"row": name, "rep": rep, "variant": variant,
             "slug": f"{name}-{variant}-{rep}", "java": rows[name]["source"] == "quarkus"}
            for name in selected for variant in variants for rep in range(1, args.repeats + 1)]
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print("matrix=" + json.dumps({"include": jobs}, separators=(",", ":")), file=output)


def probe(row, address, port, log, wait=0):
    deadline = time.monotonic() + wait
    with log.open("w") as evidence:
        while True:
            response_body = ""
            status = None
            problem = ""
            connection = http.client.HTTPConnection(address, port, timeout=5)
            try:
                headers = {"Host": row["host"]} if "host" in row else {}
                connection.request("GET", row["path"], headers=headers)
                response = connection.getresponse()
                status = response.status
                raw = response.read(1024 * 1024 + 1)
                if len(raw) > 1024 * 1024:
                    raise ValueError("response exceeds 1 MiB")
                response_body = raw.decode("utf-8")
                if status != row["status"] or row["body"] not in response_body:
                    raise ValueError("unexpected status or response body")
                if row.get("exact") and response_body != row["body"]:
                    raise ValueError("unexpected exact response body")
                if "json" in row and json.loads(response_body) != row["json"]:
                    raise ValueError("unexpected JSON response")
                if "json_names" in row:
                    fruits = json.loads(response_body)
                    if sorted(fruit["name"] for fruit in fruits) != sorted(row["json_names"]):
                        raise ValueError("unexpected fruit list")
            except (OSError, http.client.HTTPException, ValueError, KeyError, TypeError) as error:
                problem = str(error) or type(error).__name__
            finally:
                connection.close()
            print(json.dumps({"status": status, "body": response_body, "problem": problem}), file=evidence)
            if not problem:
                return response_body
            if time.monotonic() >= deadline:
                raise RuntimeError(f"HTTP probe failed ({status}): {problem}; see {log.name}")
            time.sleep(3)


DOCKER_WAIT = 120


def docker_wait(row):
    """Seconds the Docker control may take to answer: 120, or the "docker_wait" of a row whose application starts slowly."""
    return int(row.get("docker_wait", DOCKER_WAIT))


def functional_check(row, address, port, out, phase, wait=0):
    first = probe(row, address, port, out / f"{phase}-http.jsonl", wait)
    if row.get("counter"):
        second = probe(row, address, port, out / f"{phase}-http-second.jsonl")
        counters = [re.fullmatch(r"This webpage has been viewed ([0-9]+) time\(s\)", body)
                    for body in (first, second)]
        if not all(counters) or int(counters[1][1]) != int(counters[0][1]) + 1:
            raise RuntimeError("two HTTP requests must increment the Redis counter by one")


def regular_file_bytes(directory):
    total = 0
    for path in directory.rglob("*"):
        info = path.lstat()
        if stat.S_ISREG(info.st_mode):
            total += info.st_size
    return total


STARTUP_MARKERS = ("ip timeout", "panic:")


def startup_markers(log_text):
    """The ops compose up failure markers that the startup log holds."""
    return [marker for marker in STARTUP_MARKERS if marker in log_text]


def startup_problem(up_exit, markers):
    """Why a started project fails the trial even when the application answered, or None.

    The exit status of ops compose up must be recorded and be 0, and the log must hold no marker.
    """
    if up_exit == 0 and not markers:
        return None
    return f"ops compose up exit {up_exit}, error markers {', '.join(markers) if markers else 'none'}"


def teardown_problem(container_ids, remaining):
    """Why the Docker control teardown fails, or None. remaining is the output of docker ps -aq --no-trunc."""
    if set(container_ids).intersection(remaining.split()):
        return "Docker control containers are still present after teardown"
    return None


def convert_problem(rc, strict_reported, compose_generated):
    """Why the conversion fails the trial, or None.

    Exit status 2 with the strict diagnostic ("the report has N unsupported item(s)") is the
    report of unconverted items, and the trial goes on when the Compose file was generated.
    """
    if (rc != 0 and not (rc == 2 and strict_reported)) or not compose_generated:
        return f"convert exited {rc} or did not generate compose.yaml; see convert.log"
    return None


def event_images(events):
    """The image references of the docker events (JSON lines) that name one.

    An event without an image attribute (a container of another kind) or a cut last line is
    left out, so that the harness records the other events instead of failing on them.
    """
    images = set()
    for line in events.splitlines():
        try:
            image = json.loads(line)["Actor"]["Attributes"].get("image")
        except (ValueError, KeyError, TypeError, AttributeError):
            continue
        if image:
            images.add(image)
    return sorted(images)


def remove_probe_bodies(directory):
    """Delete the response body files of verify.sh that its own cleanup left (a SIGKILL skips it)."""
    for body in directory.glob(".probe-body.*"):
        body.unlink(missing_ok=True)


MAVEN_ATTEMPTS = 3
MAVEN_MIRROR_URL = "https://maven-central.storage-download.googleapis.com/maven2/"
MAVEN_THROTTLE = re.compile(r"status 429|status code: 429|HTTP Status: 429|Return code is: 429|429 Too Many Requests")
MAVEN_RESOLUTION = re.compile(
    r"Could not transfer|Could not resolve|could not be resolved|Failed to read artifact descriptor|Non-resolvable")


def maven_throttled(log_text):
    """True when the log shows a 429 together with a dependency or plugin resolution failure.

    A 429 line alone is not enough: Maven prints it for a transfer that a retry of its own
    later completed, and a failure of another kind (compilation, a test) is not cured by it.
    """
    return bool(MAVEN_THROTTLE.search(log_text) and MAVEN_RESOLUTION.search(log_text))


def maven_with_throttle_retry(build, read_log, record, *, attempts=MAVEN_ATTEMPTS, pause=15, sleep=time.sleep):
    """Run build(log_name, use_mirror) again only when the failed log shows Maven Central answering 429
    together with a resolution failure.

    The first attempt uses Maven Central. The retries use a mirror of it, because the 429
    seen in the evidence lasted longer than a pause and began with the first request of
    the runner.

    Any other failure is raised at once. Every retry is passed to record(), so the
    outcome counts it and nothing is hidden. The last failure is raised as is.
    """
    for attempt in range(1, attempts + 1):
        log = "maven.log" if attempt == 1 else f"maven-retry-{attempt - 1}.log"
        try:
            return build(log, attempt > 1)
        except RuntimeError:
            if attempt == attempts or not maven_throttled(read_log(log)):
                raise
            record(attempt)
            sleep(pause * attempt)


def describe_error(error):
    """The text and the traceback (or None) that the outcome records for an exception.

    A RuntimeError is a failure the harness raised with its own message. Any other exception
    is named by its type, with its traceback, because a bare KeyError text is "'image'".
    """
    if type(error) is RuntimeError:
        return str(error), None
    trace = "".join(traceback.format_exception(type(error), error, error.__traceback__))
    return f"{type(error).__name__}: {error}", trace


def run_stage(result, name, action, save):
    """Run action as stage name of result and save() before and after, whatever the outcome.

    Any exception marks the stage failed (a harness bug must not leave it "running") and is raised again.
    """
    start = time.monotonic()
    result["stages"][name] = {"status": "running"}
    save()
    try:
        action()
    except Exception as error:
        text, trace = describe_error(error)
        result["stages"][name] = {"status": "failed", "error": text}
        if trace:
            result["stages"][name]["harness_error"] = trace
        raise
    else:
        result["stages"][name] = {"status": "passed"}
    finally:
        result["stages"][name]["seconds"] = round(time.monotonic() - start, 2)
        save()


def run_cleanup(result, steps):
    """Run every cleanup step even when one fails, and record the first failure as cleanup_failure."""
    for step in steps:
        try:
            step()
        except Exception as error:
            text, trace = describe_error(error)
            result.setdefault("cleanup_failure", text)
            if trace:
                result.setdefault("cleanup_harness_error", trace)
            print(f"Cleanup failed: {text}", flush=True)


def run_group(argv, *, timeout, **options):
    """subprocess.run with a process group of its own that is killed as a whole when the wait ends badly.

    subprocess.run kills only the child on a timeout, and its own children go on running. Here a
    timeout, an interrupt or any other exception that leaves the command running kills the
    group, and the exception is raised again. Returns the exit status.

    Limits: a process that verify.sh starts with setsid (ops compose up, and with it qemu) is in
    a session of its own and outside the group; nanos_down stops those. With start_new_session
    the command has no controlling terminal, so a sudo inside verify.sh cannot ask for a
    password on a local run (the runners of GitHub have passwordless sudo).
    """
    proc = subprocess.Popen(argv, start_new_session=True, **options)
    try:
        return proc.wait(timeout=timeout)
    except BaseException:
        # Kill first and reap after: the leader that has exited but is not reaped still holds
        # its pid, so the group id cannot belong to anything else, and its children are killed.
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        proc.wait()
        raise


def verify_call(generated, url):
    """The command and the options with which nanos_up runs scripts/verify.sh.

    It runs in a group of its own with a timeout, so that the probe subshells of verify.sh die with
    it when the timeout ends or an exception interrupts the wait (they end by themselves when it exits).
    """
    return {"argv": ["bash", ROOT / "scripts/verify.sh", generated, url, "1", "150"],
            "options": {"allowed": None, "timeout": 240, "group": True}}


def run_row(args):
    row = next(row for row in CATALOG["rows"] if row["name"] == args.row)
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    source = CATALOG["sources"].get(row["source"])
    result = {"slug": args.slug, "row": row, "source": source, "tool": args.tool,
              "run_id": os.environ.get("GITHUB_RUN_ID"),
              "run_attempt": os.environ.get("GITHUB_RUN_ATTEMPT"),
              "fixture_commit": os.environ.get("GITHUB_SHA"), "persistence": "unmeasured",
              "strict_unsupported": None, "convert_exit": None,
              "stages": {stage: {"status": "not-run"} for stage in STAGES}}
    if args.provenance.is_file():
        result["runtime"] = json.loads(args.provenance.read_text())
    workspace = out.parent / "application"
    directory = (workspace if source else ROOT) / row["directory"]
    generated = out / "converted"
    compose = ["docker", "compose", "-p", "acceptance", "-f", str(directory / "compose.yaml")]
    container = "acceptance-app"
    image = "acceptance-reference:local"
    ops = ["sudo", "env", f"OPS_HOME={os.environ['OPS_HOME']}", f"PATH={os.environ['PATH']}", "ops"]
    dockerfile = row.get("dockerfile")
    docker_started = False
    docker_container_ids = set()
    nanos_started = False

    def save():
        temp = out / "outcome.tmp"
        temp.write_text(json.dumps(result, indent=2) + "\n")
        temp.replace(out / "outcome.json")

    def command(argv, log, *, cwd=ROOT, env=None, allowed=(0,), append=False, timeout=900, group=False):
        print("+", subprocess.list2cmdline([str(arg) for arg in argv]), flush=True)
        with (out / log).open("a" if append else "w") as output:
            if group:
                returncode = run_group(argv, cwd=cwd, env=env, stdout=output,
                                       stderr=subprocess.STDOUT, timeout=timeout)
            else:
                returncode = subprocess.run(argv, cwd=cwd, env=env, stdout=output,
                                            stderr=subprocess.STDOUT, timeout=timeout, check=False).returncode
        if allowed and returncode not in allowed:
            raise RuntimeError(f"{argv[0]} exited {returncode}; see {log}")
        return returncode

    def stage(name, action):
        run_stage(result, name, action, save)

    def checkout():
        if source:
            workspace.mkdir()
            command(["git", "init"], "source.log", cwd=workspace)
            command(["git", "fetch", "--depth=1", f"https://github.com/{source['repository']}.git",
                     source["commit"]], "source.log", cwd=workspace, append=True)
            command(["git", "checkout", "--detach", source["commit"]], "source.log",
                    cwd=workspace, append=True)
        if not directory.is_dir():
            raise RuntimeError(f"missing application directory {directory}")

    def docker_start():
        nonlocal docker_started
        docker_started = True
        if dockerfile:
            command(["docker", "build", "-t", image, "-f", directory / dockerfile, directory],
                    "docker-build.log")
            command(["docker", "run", "-d", "--name", container, "-p", f"127.0.0.1::{row['port']}", image],
                    "docker-up.log")
        else:
            command(compose + ["up", "-d", "--build"], "docker-up.log")

    def docker_check():
        argv = (["docker", "port", container] if dockerfile else compose + ["port", row["service"]])
        endpoint = subprocess.check_output(argv + [str(row["port"])], text=True, timeout=20)
        port = int(endpoint.splitlines()[0].rsplit(":", 1)[1])
        functional_check(row, "127.0.0.1", port, out, "docker", wait=docker_wait(row))

    def docker_image_info():
        ids = ([container] if dockerfile else subprocess.check_output(
            compose + ["ps", "-aq"], text=True, timeout=30).split())
        if not ids:
            return
        output = subprocess.check_output(["docker", "inspect", *ids], text=True, timeout=30)
        containers = json.loads(output)
        docker_container_ids.update(item["Id"] for item in containers)
        images = {item["Name"].lstrip("/"): item["Image"] for item in containers}
        metadata = docker_image_digests(sorted(set(images.values())))
        result["docker_reference_images"] = images
        (out / "docker-images.json").write_text(json.dumps(metadata, indent=2) + "\n")

    def docker_image_digests(references):
        value = subprocess.check_output(["docker", "image", "inspect", *references], text=True, timeout=30)
        return [{"id": item["Id"], "tags": item["RepoTags"], "digests": item["RepoDigests"]}
                for item in json.loads(value)]

    def docker_down(required):
        logs = ["docker", "logs", container] if dockerfile else compose + ["logs", "--no-color"]
        down = ["docker", "rm", "-f", container] if dockerfile else compose + ["down", "-v"]
        try:
            command(logs, "docker-console.log", allowed=None, timeout=30, append=True)
        except (OSError, subprocess.SubprocessError) as error:
            print(f"Could not collect Docker control logs: {error}", flush=True)
        command(down, "docker-down.log", allowed=(0,) if required else None, timeout=60, append=True)
        remaining = subprocess.check_output(["docker", "ps", "-aq", "--no-trunc"], text=True, timeout=30)
        problem = teardown_problem(docker_container_ids, remaining)
        if problem:
            raise RuntimeError(problem)

    def convert():
        argv = [os.environ["D2N"], "convert", "--ops-home", os.environ["OPS_HOME"],
                "-o", generated, "--pull", "--seconds", "90", "--strict"]
        if dockerfile:
            argv += ["--dockerfile", directory / dockerfile, "--context", directory, "--name", container]
        else:
            argv += ["-f", directory / "compose.yaml"]
        service = row.get("service", container)
        if row["source"] != "quarkus":
            argv += ["--exercise", f"{service}={row['path']}"]
        if "host" in row:
            argv += ["--exercise-host", f"{service}={row['host']}"]
        argv += row.get("flags", [])
        event_path = out / "converter-container-events.jsonl"
        # Docker retains a bounded event history. Stream it during conversion so
        # the events from initial container starts are still available at the end.
        with event_path.open("w") as events, (out / "converter-events.stderr").open("w") as stderr:
            listener = subprocess.Popen(
                ["docker", "events", "--since", str(time.time()), "--filter", "type=container",
                 "--filter", "event=start", "--format", "{{json .}}"], stdout=events, stderr=stderr)
            try:
                rc = command(argv, "convert.log", allowed=None)
            finally:
                listener.terminate()
                try:
                    listener.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    listener.kill()
                    listener.wait()
        result["convert_exit"] = rc
        report = (out / "convert.log").read_text(errors="replace")
        unsupported = re.search(r"--strict: the report has (\d+) unsupported item\(s\)", report)
        result["strict_unsupported"] = int(unsupported[1]) if unsupported else (0 if rc == 0 else None)
        added = re.findall(r"Quarkus fast-jar[^\n]*: added (\d+) application JARs", report)
        result["quarkus_added_jars_reported"] = sum(map(int, added))
        # Build tags are local and image IDs may not have a registry digest.
        references = event_images(event_path.read_text())
        if references:
            images = docker_image_digests(references)
            (out / "converter-images.json").write_text(json.dumps(images, indent=2) + "\n")
            result["converter_image_ids"] = sorted({image["id"] for image in images})
        packages = Path(os.environ["OPS_HOME"]) / ".ops/local_packages"
        result["packages"] = [
            {"name": str(manifest.parent.relative_to(packages)),
             "package_regular_bytes": regular_file_bytes(manifest.parent),
             "sysroot_regular_bytes": regular_file_bytes(manifest.parent / "sysroot")}
            for manifest in sorted(packages.glob("*/*/package.manifest"))
        ]
        problem = convert_problem(rc, bool(unsupported), (generated / "compose.yaml").is_file())
        if problem:
            raise RuntimeError(problem)

    def nanos_up(phase):
        nonlocal nanos_started
        compose_text = (generated / "compose.yaml").read_text()
        package_ids = re.findall(r"^\s*- pkg:\s*([\w.-]+)\s*$", compose_text, re.M)
        service = row.get("service")
        if service:
            instance = service
            if service not in package_ids:
                raise RuntimeError(f"no package for service {service} in generated compose")
        else:
            if len(package_ids) != 1:
                raise RuntimeError("expected one package in generated compose")
            instance = package_ids[0]
        nanos_started = True
        verify_out = out / f"{phase}-verify"
        verify_out.mkdir()
        ops_wrapper = out.parent / "acceptance-bin"
        ops_wrapper.mkdir(exist_ok=True)
        shutil.copyfile(ROOT / "scripts/acceptance-ops.sh", ops_wrapper / "ops")
        (ops_wrapper / "ops").chmod(0o755)
        (generated / ".acceptance-startup").write_text(str(verify_out) + "\n")
        env = dict(os.environ, VERIFY_OUT=str(verify_out), VERIFY_INSTANCE=instance,
                   PATH=f"{ops_wrapper}:{os.environ['PATH']}",
                   VERIFY_EXPECT_STATUS=str(row["status"]), VERIFY_EXPECT_BODY=row["body"],
                   VERIFY_HOST=row.get("host", ""))
        url = f"http://@ip@:{row['port']}{row['path']}"
        try:
            call = verify_call(generated, url)
            rc = command(call["argv"], f"{phase}-verify.log", env=env, **call["options"])
        finally:
            # After a timeout the child gets SIGKILL and verify.sh cannot remove its body file.
            remove_probe_bodies(verify_out)
        exit_file = verify_out / "ops-up-exit"
        deadline = time.monotonic() + 165
        while rc == 0 and not exit_file.is_file() and time.monotonic() < deadline:
            time.sleep(1)
        up_exit = int(exit_file.read_text()) if exit_file.is_file() else None
        up_log = verify_out / "up-attempt-1.log"
        startup_errors = []
        if up_log.is_file():
            contents = up_log.read_text(errors="replace")
            startup_errors = startup_markers(contents)
        result[f"{phase}_startup"] = {"ops_exit": up_exit, "log_markers": startup_errors,
                                      "verify_exit": rc, "functional": "failed" if rc else "not-run"}
        command(ops + ["instance", "list"], f"{phase}-instances.txt", allowed=None, timeout=25)
        for pkg in package_ids + ["dns"]:
            command(ops + ["instance", "logs", pkg], f"{phase}-console-{pkg}.txt", allowed=None, timeout=25)
        if rc != 0:
            raise RuntimeError(f"verify exited {rc}; see {phase}-verify.log")
        console = (out / f"{phase}-console-{instance}.txt").read_text(errors="replace")
        addresses = re.findall(r"assigned (192\.168\.33\.\d+)", console)
        if not addresses:
            raise RuntimeError("no guest address in instance console")
        address = addresses[-1]
        result[f"{phase}_address"] = address
        try:
            functional_check(row, address, row["port"], out, phase)
        except RuntimeError:
            result[f"{phase}_startup"]["functional"] = "failed"
            raise
        result[f"{phase}_startup"]["functional"] = "passed"
        problem = startup_problem(up_exit, startup_errors)
        if problem:
            raise RuntimeError(f"{problem}; see {phase}-verify")

    def nanos_down(log="nanos-down.log"):
        nonlocal nanos_started
        command(ops + ["compose", "down"], log, cwd=generated, timeout=90)
        nanos_started = False
        address = result.get("nanos-start_address")
        if log == "nanos-down.log" and address:
            # A second successful probe counts as restart evidence only after the old
            # listener goes away. A fresh TCP connection cannot reuse the previous response.
            command(["bash", "-c", 'for i in {1..15}; do timeout 1 bash -c \'exec 3<>/dev/tcp/$1/$2\' _ "$1" "$2" || exit 0; sleep 1; done; exit 1',
                     "_", address, str(row["port"])], log, append=True, timeout=35)

    save()
    try:
        stage("source", checkout)
        if row["source"] == "quarkus":
            def record_retry(attempt):
                result["maven_throttled_retries"] = attempt
                print(f"Maven Central answered 429 on attempt {attempt}; retrying", flush=True)
                save()

            def read_maven_log(log):
                return (out / log).read_text(errors="replace")

            def maven_build(log, use_mirror):
                argv = ["mvn", "-B", "-ntp", "-DskipTests", "package"]
                if use_mirror:
                    result["maven_mirror_used"] = MAVEN_MIRROR_URL
                    save()
                    argv[1:1] = ["-s", str(ROOT / "scripts/maven-mirror-settings.xml")]
                return command(argv, log, cwd=directory)

            stage("prebuild", lambda: maven_with_throttle_retry(
                maven_build, read_maven_log, record_retry))
        stage("docker_start", docker_start)
        docker_image_info()
        stage("docker_function", docker_check)
        docker_down(required=True)
        docker_started = False
        stage("convert", convert)
        stage("nanos_start_function", lambda: nanos_up("nanos-start"))
        stage("nanos_down", nanos_down)
        stage("nanos_restart_function", lambda: nanos_up("nanos-restart"))
    except Exception as error:
        result["failure"] = describe_error(error)[0]
        print(f"Acceptance failed: {result['failure']}", flush=True)
    finally:
        steps = []
        if docker_started:
            steps.append(lambda: docker_down(required=False))
        if nanos_started:
            steps.append(lambda: nanos_down("nanos-cleanup.log"))
        run_cleanup(result, steps)
        save()
    return int("failure" in result or "cleanup_failure" in result)


def attempt_of(item):
    """The attempt of the run that wrote an outcome (run_attempt); an outcome with none is of attempt 1."""
    try:
        return int(item.get("run_attempt") or 1)
    except (TypeError, ValueError):
        return 1


def summarize(args):
    # a re-run of the failed jobs of a run writes its outcomes as a new attempt: the outcome of a
    # trial is the one of its highest attempt, whichever attempt the summary job belongs to
    results = {}
    for path in sorted(args.results.rglob("outcome.json")):
        item = json.loads(path.read_text())
        slug = item["slug"]
        if slug in results and attempt_of(results[slug]) > attempt_of(item):
            continue
        results[slug] = item
    attempts = sorted({attempt_of(item) for item in results.values()})
    # the attempt of this summary job: given, else the highest attempt that left an outcome
    own = args.attempt if args.attempt else (attempts[-1] if attempts else 1)
    expected = json.loads(args.matrix)["include"]
    lines = ["## Docker to nanos acceptance", "",
             "The stages use one runner per row, variant and repetition. Persistence was unmeasured.", "",
             "| Row | Tool | Rep | Source | Maven | Docker up | Docker function | Convert | Unsupported | nanos HTTP / ops exit | Stop | Recreated HTTP / ops exit | Result |",
             "| --- | --- | --- | --- | --- | --- | --- | --- | ---: | --- | --- | --- | --- |"]
    failed = 0
    for job in expected:
        item = results.get(job["slug"], {})
        stages = item.get("stages", {})
        fields = [stages.get(stage, {}).get("status", "missing") for stage in STAGES]
        required = [field for stage, field in zip(STAGES, fields) if stage != "prebuild" or job["java"]]
        passed = all(field == "passed" for field in required) and "failure" not in item and "cleanup_failure" not in item
        failed += not passed
        for index, phase in ((5, "nanos-start"), (7, "nanos-restart")):
            startup = item.get(f"{phase}_startup")
            if startup:
                status = startup["ops_exit"]
                markers = ", ".join(startup["log_markers"])
                fields[index] = f"{startup['functional']} / {status if status is not None else 'unrecorded'}"
                if markers:
                    fields[index] += f" ({markers})"
        unsupported = item.get("strict_unsupported")
        fields.insert(5, str(unsupported) if unsupported is not None else "—")
        outcome = "passed" if passed else ("failed" if item else "missing")
        lines.append("| " + " | ".join([job["row"], job["variant"], str(job["rep"]), *fields, outcome]) + " |")
    retried = sorted((job["slug"], results[job["slug"]]["maven_throttled_retries"]) for job in expected
                     if results.get(job["slug"], {}).get("maven_throttled_retries"))
    lines += ["", f"**{len(expected) - failed}/{len(expected)} passed.**"]
    if retried:
        lines += ["", "Maven Central throttled (429) and the build was retried. A trial that passed after a retry "
                  "counts as passed in the rate above, and the retries are listed here: "
                  + ", ".join(f"{slug} ({count} retries)" for slug, count in retried) + "."]
    older = [f"{slug} (attempt {attempt_of(results[slug])})" for slug in sorted(results)
             if attempt_of(results[slug]) < own]
    if older:
        lines += ["", f"This is attempt {own} of the run. For {len(older)} trials the outcome is the one of an earlier "
                  "attempt (taken from an earlier attempt): the later attempt left no outcome for them, normally "
                  "because it did not run them again after a re-run of the failed jobs. The pass rate above may "
                  "include such trials: " + ", ".join(older) + "."]
    lines += [
              f"Matrix job conclusion: `{args.matrix_result}`."]
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as summary:
        print("\n".join(lines), file=summary)
    return int(bool(failed) or args.matrix_result != "success")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    planner = commands.add_parser("plan")
    planner.add_argument("--rows", default="")
    planner.add_argument("--repeats", type=int, required=True)
    planner.add_argument("--variant", choices=("current", "baseline", "both"), required=True)
    runner = commands.add_parser("run")
    for option in ("row", "slug", "tool"):
        runner.add_argument(f"--{option}", required=True)
    runner.add_argument("--out", type=Path, required=True)
    runner.add_argument("--provenance", type=Path, required=True)
    summary = commands.add_parser("summary")
    summary.add_argument("--results", type=Path, required=True)
    summary.add_argument("--matrix", required=True)
    summary.add_argument("--matrix-result", required=True)
    summary.add_argument("--attempt", type=int, default=0,
                         help="the attempt of this run (github.run_attempt); default: the highest attempt with an outcome")
    args = parser.parse_args()
    return {"plan": plan, "run": run_row, "summary": summarize}[args.command](args)


if __name__ == "__main__":
    raise SystemExit(main())
