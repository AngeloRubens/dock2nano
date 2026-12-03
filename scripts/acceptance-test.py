#!/usr/bin/env python3
"""Exercise the acceptance planner and aggregator in GitHub Actions."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from acceptance import STAGES, maven_with_throttle_retry


SCRIPT = Path(__file__).with_name("acceptance.py")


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
        calls, recorded, slept, error = self.run_build(["Could not transfer: HTTP Status: 429", ""])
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
        throttled = "GET request failed due to status 429"
        calls, recorded, _, error = self.run_build([throttled] * 3)
        self.assertEqual(len(calls), 3)
        self.assertEqual(recorded, [1, 2])
        self.assertIn("maven-retry-2.log", error)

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


if __name__ == "__main__":
    unittest.main()
