#!/usr/bin/env python3
"""Capacity refusal matrix over the actual reviewed API pod."""
import copy
import json
from pathlib import Path
import runpy
import subprocess
import sys
import unittest

ROOT = Path(__file__).resolve().parents[1]
MODULE = runpy.run_path(str(ROOT / "surge-capacity.py"))
check, QuotaBusy = MODULE["check"], MODULE["QuotaBusy"]

class Capacity(unittest.TestCase):
    def setUp(self):
        self.deployment = json.loads((ROOT.parents[1] / "k8s/staging/api-deployment.yaml").read_text())
        self.quota = {"status": {
            "hard": {"limits.cpu":"6","limits.memory":"8Gi","requests.cpu":"2","requests.memory":"4Gi"},
            "used": {"limits.cpu":"3500m","limits.memory":"3840Mi","requests.cpu":"400m","requests.memory":"1088Mi"}}}

    def test_current_namespace_can_fit_independent_api_pod(self):
        self.assertEqual(len(check(self.deployment, self.quota)), 4)

    def test_every_resource_dimension_refuses_independently(self):
        for key in self.quota["status"]["hard"]:
            with self.subTest(resource=key):
                quota = copy.deepcopy(self.quota)
                quota["status"]["used"][key] = quota["status"]["hard"][key]
                with self.assertRaises(ValueError):
                    check(self.deployment, quota)

    def test_busy_quota_is_told_apart_from_a_quota_that_never_fits(self):
        self.quota["status"]["used"]["limits.cpu"] = "5"
        with self.assertRaises(QuotaBusy): check(self.deployment, self.quota)
        self.assertEqual(self.run_script().returncode, 75)
        self.quota["status"]["hard"]["limits.cpu"] = "2"
        self.quota["status"]["used"]["limits.cpu"] = "1500m"
        with self.assertRaises(ValueError) as refused: check(self.deployment, self.quota)
        self.assertNotIsInstance(refused.exception, QuotaBusy)
        self.assertEqual(self.run_script().returncode, 1)

    def run_script(self):
        return subprocess.run([sys.executable, str(ROOT / "surge-capacity.py")], text=True, capture_output=True,
                              input=json.dumps({"deployment": self.deployment, "quota": self.quota}))

    def test_missing_unknown_and_shared_writer_fail_closed(self):
        pod = self.deployment["spec"]["template"]["spec"]
        pod["containers"].append({"name":"private-storage"})
        with self.assertRaises(ValueError): check(self.deployment, self.quota)
        pod["containers"].pop()
        self.quota["status"]["used"]["limits.memory"] = "unknown"
        with self.assertRaises(ValueError): check(self.deployment, self.quota)
        del self.quota["status"]["used"]["limits.memory"]
        with self.assertRaises(KeyError): check(self.deployment, self.quota)

if __name__ == "__main__":
    unittest.main()
