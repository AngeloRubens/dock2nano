#!/usr/bin/env python3
"""Exercise the acceptance planner and aggregator in GitHub Actions."""

import ast
import inspect
import json
import re
import shutil
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import textwrap
import time
import unittest

from acceptance import (STAGES, convert_problem, event_images, maven_throttled, maven_with_throttle_retry,
                        describe_error, docker_wait, run_row, verify_call, remove_probe_bodies, run_cleanup, run_group, run_stage, startup_markers, startup_problem, teardown_problem)


SCRIPT = Path(__file__).with_name("acceptance.py")
CHECK_RUNTIME = Path(__file__).with_name("check-runtime.sh")


class AcceptanceTest(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.work = Path(work.name)
        self.output = self.work / "output"
        self.summary = self.work / "summary"
        self.env = dict(os.environ, GITHUB_OUTPUT=str(self.output), GITHUB_STEP_SUMMARY=str(self.summary))

    def invoke(self, *args):
        return subprocess.run([sys.executable, str(SCRIPT), *args], env=self.env,
                              capture_output=True, text=True, check=False)

    def test_planner_produces_independent_repetitions_for_both_variants(self):
        completed = self.invoke("plan", "--rows", "quarkus-config,node-http", "--repeats", "5",
                                "--variant", "both")
        self.assertEqual(completed.returncode, 0, completed.stderr)
        jobs = json.loads(self.output.read_text().removeprefix("matrix="))["include"]
        self.assertEqual(len(jobs), 20)
        self.assertEqual(len({job["slug"] for job in jobs}), 20)
        self.assertEqual({job["rep"] for job in jobs if job["row"] == "node-http"}, set(range(1, 6)))

    def test_planner_rejects_bad_rows_and_repetition_counts(self):
        for rows, repeat in (("missing", "1"), ("django,django", "1"), ("django", "0"), ("django", "6")):
            with self.subTest(rows=rows, repeat=repeat):
                result = self.invoke("plan", "--rows", rows, "--repeats", repeat, "--variant", "current")
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(self.output.exists())

    def test_summary_rejects_a_missing_outcome_and_a_failed_recreation(self):
        job = {"row": "node-http", "slug": "node-http-current-1", "rep": 1,
               "java": False, "variant": "current"}
        matrix = json.dumps({"include": [job]})
        args = ("summary", "--matrix", matrix, "--matrix-result", "success", "--results", str(self.work))
        self.assertEqual(self.invoke(*args).returncode, 1)
        self.assertIn("0/1 passed", self.summary.read_text())
        outcome = {"slug": job["slug"], "stages": {stage: {"status": "passed"} for stage in STAGES}}
        outcome["stages"]["prebuild"]["status"] = "not-run"
        outcome["stages"]["nanos_restart_function"]["status"] = "failed"
        path = self.work / "outcome.json"
        path.write_text(json.dumps(outcome))
        self.assertEqual(self.invoke(*args).returncode, 1)
        outcome["stages"]["nanos_restart_function"]["status"] = "passed"
        path.write_text(json.dumps(outcome))
        self.assertEqual(self.invoke(*args).returncode, 0)
        self.assertIn("1/1 passed", self.summary.read_text())


    def test_summary_takes_the_highest_attempt_of_each_trial(self):
        jobs = [{"row": "node-http", "slug": f"node-http-current-{i}", "rep": i, "java": False, "variant": "current"}
                for i in (1, 2)]
        matrix = json.dumps({"include": jobs})
        args = ("summary", "--matrix", matrix, "--matrix-result", "success", "--results", str(self.work))

        def put(slug, attempt, restart):
            # the higher attempt sorts first in the directory listing, so that taking the last file read would be wrong
            d = self.work / f"{9 - attempt}-acceptance-outcome-{slug}-{attempt}"
            d.mkdir(exist_ok=True)
            stages = {stage: {"status": "passed"} for stage in STAGES}
            stages["prebuild"]["status"] = "not-run"
            stages["nanos_restart_function"]["status"] = restart
            (d / "outcome.json").write_text(json.dumps({"slug": slug, "run_attempt": str(attempt), "stages": stages}))

        # attempt 1: trial 1 passed, trial 2 failed; attempt 2 re-ran only trial 2 and it passed
        put(jobs[0]["slug"], 1, "passed")
        put(jobs[1]["slug"], 1, "failed")
        self.assertEqual(self.invoke(*args).returncode, 1)
        put(jobs[1]["slug"], 2, "passed")
        self.assertEqual(self.invoke(*args).returncode, 0)
        text = self.summary.read_text()
        self.assertIn("2/2 passed", text)
        self.assertIn("taken from an earlier attempt", text)
        self.assertIn("node-http-current-1 (attempt 1)", text)
        self.assertNotIn("node-http-current-2 (attempt 2)", text)
        # the highest attempt wins also when it failed
        put(jobs[0]["slug"], 3, "failed")
        self.assertEqual(self.invoke(*args).returncode, 1)
        # a planned trial with no outcome in any attempt still fails
        for d in self.work.glob("*-acceptance-outcome-*"):
            if not d.name.endswith("current-1-1"):
                shutil.rmtree(d)
        self.assertEqual(self.invoke(*args).returncode, 1)
        self.assertIn("1/2 passed", self.summary.read_text())


    def test_summary_missing_run_attempt_is_attempt_one_and_older_trials_are_marked(self):
        job = {"row": "node-http", "slug": "node-http-current-1", "rep": 1, "java": False, "variant": "current"}
        base = ("summary", "--matrix", json.dumps({"include": [job]}), "--matrix-result", "success", "--results", str(self.work))
        stages = {stage: {"status": "passed"} for stage in STAGES}
        stages["prebuild"]["status"] = "not-run"
        (self.work / "outcome.json").write_text(json.dumps({"slug": job["slug"], "stages": stages}))
        # an outcome with no run_attempt is of attempt 1: nothing is marked in the summary of attempt 1,
        # nor when the attempt is not given
        for extra in (("--attempt", "1"), ()):
            self.summary.write_text("")
            self.assertEqual(self.invoke(*base, *extra).returncode, 0)
            self.assertNotIn("taken from an earlier attempt", self.summary.read_text())
        # the summary of attempt 2 that finds only the outcome of attempt 1 marks the trial
        self.summary.write_text("")
        self.assertEqual(self.invoke(*base, "--attempt", "2").returncode, 0)
        text = self.summary.read_text()
        self.assertIn("taken from an earlier attempt", text)
        self.assertIn("node-http-current-1 (attempt 1)", text)


class MavenRetryTest(unittest.TestCase):
    def run_build(self, logs):
        """logs: text of each attempt; an empty string means the attempt passes."""
        calls, recorded, slept = [], [], []
        self.mirrors = []

        def build(log, use_mirror):
            calls.append(log)
            self.mirrors.append(use_mirror)
            if logs[len(calls) - 1]:
                raise RuntimeError(f"mvn exited 1; see {log}")

        def read_log(log):
            return logs[calls.index(log)]

        try:
            maven_with_throttle_retry(build, read_log, recorded.append, pause=1, sleep=slept.append)
            error = None
        except RuntimeError as caught:
            error = str(caught)
        return calls, recorded, slept, error

    def test_a_429_is_retried_counted_and_can_pass(self):
        calls, recorded, slept, error = self.run_build(["Could not transfer artifact: HTTP Status: 429", ""])
        self.assertIsNone(error)
        self.assertEqual(calls, ["maven.log", "maven-retry-1.log"])
        self.assertEqual(recorded, [1])
        self.assertEqual(slept, [1])
        self.assertEqual(self.mirrors, [False, True])

    def test_other_failures_are_not_retried(self):
        calls, recorded, _, error = self.run_build(["[ERROR] compilation failure", ""])
        self.assertEqual(calls, ["maven.log"])
        self.assertEqual(recorded, [])
        self.assertIn("mvn exited 1", error)

    def test_a_persistent_429_stops_after_the_attempts_and_fails(self):
        throttled = "Could not transfer artifact x: GET request failed due to status 429"
        calls, recorded, _, error = self.run_build([throttled] * 3)
        self.assertEqual(len(calls), 3)
        self.assertEqual(recorded, [1, 2])
        self.assertIn("maven-retry-2.log", error)

    def test_a_429_line_without_a_resolution_failure_is_not_retried(self):
        compilation = "[WARNING] Retrying: status 429 on a transfer that later passed\n[ERROR] compilation failure"
        calls, recorded, _, error = self.run_build([compilation, ""])
        self.assertEqual(calls, ["maven.log"])
        self.assertEqual(recorded, [])
        self.assertIn("mvn exited 1", error)

    def test_a_resolution_failure_without_a_429_is_not_retried(self):
        calls, recorded, _, error = self.run_build(["Could not transfer artifact x: status code: 404", ""])
        self.assertEqual(calls, ["maven.log"])
        self.assertEqual(recorded, [])
        self.assertIn("mvn exited 1", error)

    def test_the_other_forms_of_a_429_count(self):
        resolution = "Could not transfer artifact x"
        for form in ("Return code is: 429, ReasonPhrase: Too Many Requests", "429 Too Many Requests"):
            with self.subTest(form=form):
                self.assertTrue(maven_throttled(f"{form}\n{resolution}"))
                self.assertFalse(maven_throttled(form))

    def test_maven_throttled_needs_both_signs(self):
        resolution = "Could not resolve dependencies for project x"
        self.assertTrue(maven_throttled(f"status code: 429, reason phrase: Too Many Requests\n{resolution}"))
        self.assertFalse(maven_throttled("status code: 429, reason phrase: Too Many Requests"))
        self.assertFalse(maven_throttled(resolution))

    def test_summary_lists_retries_apart_from_the_pass_rate(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        root = Path(work.name)
        job = {"row": "quarkus-config", "slug": "quarkus-config-current-1", "rep": 1,
               "java": True, "variant": "current"}
        outcome = {"slug": job["slug"], "maven_throttled_retries": 1,
                   "stages": {stage: {"status": "passed"} for stage in STAGES}}
        (root / "outcome.json").write_text(json.dumps(outcome))
        summary = root / "summary"
        env = dict(os.environ, GITHUB_STEP_SUMMARY=str(summary))
        subprocess.run([sys.executable, str(SCRIPT), "summary", "--results", str(root),
                        "--matrix", json.dumps({"include": [job]}), "--matrix-result", "success"],
                       env=env, check=True, capture_output=True)
        text = summary.read_text()
        self.assertIn("1/1 passed", text)
        self.assertIn("quarkus-config-current-1 (1 retries)", text)
        self.assertIn("A trial that passed after a retry counts as passed in the rate above", text)
        self.assertNotIn("not in the pass rate", text)


class GateTest(unittest.TestCase):
    """The pure rules that decide whether a trial phase failed."""

    def test_startup_needs_a_recorded_zero_exit_and_no_marker(self):
        self.assertIsNone(startup_problem(0, []))
        self.assertIn("exit 3", startup_problem(3, []))
        self.assertIn("exit None", startup_problem(None, []))
        self.assertIn("ip timeout", startup_problem(0, ["ip timeout"]))
        self.assertIn("panic:", startup_problem(0, ["panic:"]))

    def test_startup_markers_are_read_from_the_log(self):
        self.assertEqual(startup_markers("all fine\n"), [])
        self.assertEqual(startup_markers("x\nip timeout\npanic: y"), ["ip timeout", "panic:"])

    def test_teardown_fails_while_a_control_container_remains(self):
        self.assertIsNone(teardown_problem({"aaa"}, "bbb\nccc\n"))
        self.assertIsNone(teardown_problem({"aaa"}, ""))
        self.assertIsNone(teardown_problem(set(), "aaa\n"))
        self.assertIn("still present", teardown_problem({"aaa"}, "bbb\naaa\n"))

    def test_convert_accepts_strict_exit_2_only_with_the_diagnostic_and_a_compose_file(self):
        self.assertIsNone(convert_problem(0, False, True))
        self.assertIsNone(convert_problem(2, True, True))
        self.assertIn("exited 2", convert_problem(2, False, True))
        self.assertIn("exited 1", convert_problem(1, True, True))
        self.assertIn("exited 0", convert_problem(0, False, False))
        self.assertIn("exited 2", convert_problem(2, True, False))

    def test_events_without_an_image_are_left_out(self):
        events = "\n".join([
            json.dumps({"Actor": {"Attributes": {"image": "b:1", "name": "x"}}}),
            json.dumps({"Actor": {"Attributes": {"name": "no-image"}}}),
            json.dumps({"Actor": {}}),
            json.dumps({"status": "start"}),
            json.dumps({"Actor": {"Attributes": {"image": "a:2"}}}),
            json.dumps({"Actor": {"Attributes": {"image": "a:2"}}}),
            '{"Actor": {"Attrib',
        ])
        self.assertEqual(event_images(events), ["a:2", "b:1"])
        self.assertEqual(event_images(""), [])

    def test_a_stage_that_raises_a_lookup_error_is_recorded_as_failed(self):
        result = {"stages": {"convert": {"status": "not-run"}}}
        saved = []

        def action():
            raise KeyError("image")

        with self.assertRaises(KeyError):
            run_stage(result, "convert", action, lambda: saved.append(result["stages"]["convert"]["status"]))
        self.assertEqual(result["stages"]["convert"]["status"], "failed")
        self.assertIn("image", result["stages"]["convert"]["error"])
        self.assertEqual(saved, ["running", "failed"])

    def test_any_exception_fails_the_stage_with_its_type_and_traceback(self):
        for error in (KeyError("image"), TypeError("bad"), AttributeError("nope"),
                      NotImplementedError("later"), RecursionError("deep")):
            with self.subTest(error=type(error).__name__):
                result = {"stages": {"convert": {"status": "not-run"}}}

                def action():
                    raise error

                with self.assertRaises(type(error)):
                    run_stage(result, "convert", action, lambda: None)
                stage = result["stages"]["convert"]
                self.assertEqual(stage["status"], "failed")
                self.assertTrue(stage["error"].startswith(type(error).__name__ + ": "))
                self.assertIn("Traceback", stage["harness_error"])

    def test_a_runtime_error_keeps_its_message_and_has_no_traceback(self):
        result = {"stages": {"convert": {"status": "not-run"}}}

        def action():
            raise RuntimeError("convert exited 1; see convert.log")

        with self.assertRaises(RuntimeError):
            run_stage(result, "convert", action, lambda: None)
        self.assertEqual(result["stages"]["convert"]["error"], "convert exited 1; see convert.log")
        self.assertNotIn("harness_error", result["stages"]["convert"])
        self.assertEqual(describe_error(RuntimeError("x")), ("x", None))

    def test_cleanup_runs_every_step_and_records_any_failure(self):
        result = {}
        ran = []

        def broken():
            raise KeyError("image")

        run_cleanup(result, [broken, lambda: ran.append("second")])
        self.assertEqual(ran, ["second"])
        self.assertEqual(result["cleanup_failure"], "KeyError: 'image'")
        self.assertIn("Traceback", result["cleanup_harness_error"])
        clean = {}
        run_cleanup(clean, [lambda: None])
        self.assertEqual(clean, {})

    def test_a_timeout_kills_the_children_of_the_command_too(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        marker = Path(work.name) / "orphan"
        script = f"(sleep 2; touch '{marker}') & sleep 60"
        with self.assertRaises(subprocess.TimeoutExpired):
            run_group(["bash", "-c", script], timeout=1, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        time.sleep(3)
        self.assertFalse(marker.exists(), "a child of the timed out command went on running")

    def test_any_exception_while_waiting_kills_the_group_too(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        marker = Path(work.name) / "orphan"
        script = f"(sleep 2; touch '{marker}') & sleep 60"
        with self.assertRaises(TypeError):
            # A timeout that is not a number makes the wait raise at once, with the command running.
            run_group(["bash", "-c", script], timeout="soon", stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        time.sleep(3)
        self.assertFalse(marker.exists(), "a child of the command went on running after an exception")

    def test_a_leader_that_exited_before_the_wait_failed_still_has_its_children_killed(self):
        class SlowTimeout:
            """Raises from the addition inside Popen.wait, after the leader has exited unreaped."""

            def __radd__(self, other):
                time.sleep(1)
                raise ValueError("wait failed")

        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        marker = Path(work.name) / "orphan"
        script = f"(sleep 2; touch '{marker}') & exit 0"
        with self.assertRaises(ValueError):
            run_group(["bash", "-c", script], timeout=SlowTimeout(), stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        time.sleep(3)
        self.assertFalse(marker.exists(), "a child survived because the leader had already exited")

    def test_verify_runs_in_its_own_group_with_a_timeout(self):
        # This checks the call that nanos_up makes. That nanos_up passes call["options"] on to
        # command() is not tested: nanos_up is a closure of run_row, and moving it out would be a
        # large refactor; the call site is one line.
        call = verify_call(Path("/out"), "http://@ip@:80/")
        self.assertIs(call["options"]["group"], True)
        self.assertEqual(call["options"]["timeout"], 240)
        self.assertIsNone(call["options"]["allowed"])
        self.assertEqual([str(arg) for arg in call["argv"]][0:1] + [str(call["argv"][1]).rsplit("/", 1)[-1]],
                         ["bash", "verify.sh"])
        self.assertEqual(call["argv"][2:], [Path("/out"), "http://@ip@:80/", "1", "150"])

    def test_the_docker_control_waits_120_seconds_unless_the_row_says_more(self):
        self.assertEqual(docker_wait({"name": "x"}), 120)
        self.assertEqual(docker_wait({"name": "x", "docker_wait": 400}), 400)

    def test_run_row_gives_the_docker_control_the_wait_of_the_row(self):
        # run_row is one large function with closures, so this reads its source with ast: every
        # functional_check of the docker phase (a call of any layout, on several lines too) must
        # pass wait=docker_wait(row), never a number or nothing
        tree = ast.parse(textwrap.dedent(inspect.getsource(run_row)))
        calls = [node for node in ast.walk(tree)
                 if isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id == "functional_check"
                 and any(isinstance(arg, ast.Constant) and arg.value == "docker"
                         for arg in list(node.args) + [kw.value for kw in node.keywords])]
        self.assertTrue(calls, "run_row has no functional_check of the docker phase")
        for call in calls:
            waits = [kw.value for kw in call.keywords if kw.arg == "wait"]
            self.assertEqual(len(waits), 1, "functional_check at line %d has no wait" % call.lineno)
            self.assertEqual(ast.unparse(waits[0]), "docker_wait(row)", "functional_check at line %d" % call.lineno)

    def test_a_passing_stage_is_recorded_as_passed(self):
        result = {"stages": {"convert": {"status": "not-run"}}}
        run_stage(result, "convert", lambda: None, lambda: None)
        self.assertEqual(result["stages"]["convert"]["status"], "passed")

    def test_probe_body_files_are_removed_and_other_files_stay(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        root = Path(work.name)
        for name in (".probe-body.AbC123", ".probe-body.x", "up-attempt-1.log", "probe-body.txt"):
            (root / name).write_text("secret body")
        remove_probe_bodies(root)
        self.assertEqual(sorted(path.name for path in root.iterdir()), ["probe-body.txt", "up-attempt-1.log"])


class RuntimeCheckTest(unittest.TestCase):
    """scripts/check-runtime.sh, which the workflow runs on the ops build and the nanos archive."""

    COMMIT = "2177c549df3fab2662d6386042c74bec859275bd"

    def check(self, *args):
        return subprocess.run(["bash", str(CHECK_RUNTIME), *args], capture_output=True, text=True, check=False)

    def build_info(self, revision=COMMIT, modified="false"):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        path = Path(work.name) / "ops-build.txt"
        path.write_text(f"ops: go1.26\n\tpath\tgithub.com/nanovms/ops\n\tbuild\tvcs=git\n"
                        f"\tbuild\tvcs.revision={revision}\n\tbuild\tvcs.modified={modified}\n")
        return str(path)

    def test_the_build_must_name_the_pinned_commit_unmodified(self):
        self.assertEqual(self.check("ops-build", self.build_info(), self.COMMIT).returncode, 0)
        wrong = self.check("ops-build", self.build_info(revision="0" * 40), self.COMMIT)
        self.assertEqual(wrong.returncode, 1)
        self.assertIn("was not built from", wrong.stderr)
        dirty = self.check("ops-build", self.build_info(modified="true"), self.COMMIT)
        self.assertEqual(dirty.returncode, 1)
        self.assertIn("modified", dirty.stderr)

    def test_a_revision_that_only_starts_like_the_pin_is_rejected(self):
        self.assertEqual(self.check("ops-build", self.build_info(revision=self.COMMIT + "0"), self.COMMIT).returncode, 1)

    def test_a_hash_list_must_name_a_file(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        listing = Path(work.name) / "list.sha"
        empty_input = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855  -\n"
        for text, code in (("", 1), (empty_input, 1), ("abc123  ./dns\n" + empty_input, 1),
                           ("abc123  ./x  -\n", 0),
                           ("abc123  ./dns\ndef456  ./package.manifest\n", 0)):
            with self.subTest(text=text):
                listing.write_text(text)
                self.assertEqual(self.check("hash-list", str(listing)).returncode, code)
        self.assertEqual(self.check("hash-list", str(Path(work.name) / "missing")).returncode, 1)

    def test_the_release_directory_must_be_a_version(self):
        for name, code in (("0.1.56", 0), ("1", 0), ("", 1), ("../x", 1), ("0.1/56", 1), ("latest", 1), (".1", 1)):
            with self.subTest(name=name):
                self.assertEqual(self.check("release-dir", name).returncode, code)

    def test_the_archive_pin_ignores_letter_case(self):
        self.assertEqual(self.check("archive-pin", "ABC123", "abc123").returncode, 0)
        self.assertEqual(self.check("archive-pin", "abc123", "ABC123").returncode, 0)
        self.assertEqual(self.check("archive-pin", "abc123", "ABC124").returncode, 1)

    def test_the_archive_pin_is_exact_and_optional(self):
        self.assertEqual(self.check("archive-pin", "abc").returncode, 0)
        self.assertEqual(self.check("archive-pin", "abc", "").returncode, 0)
        self.assertEqual(self.check("archive-pin", "abc", "abc").returncode, 0)
        different = self.check("archive-pin", "abc", "abd")
        self.assertEqual(different.returncode, 1)
        self.assertIn("not the pinned abd", different.stderr)


if __name__ == "__main__":
    unittest.main()
