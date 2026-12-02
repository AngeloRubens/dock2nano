#!/usr/bin/env python3
"""Exercise the acceptance planner and aggregator in GitHub Actions."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from acceptance import STAGES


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


if __name__ == "__main__":
    unittest.main()
