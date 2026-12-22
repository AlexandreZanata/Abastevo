#!/usr/bin/env python3
"""Real HTTP/process tests of the rollout proof, with no VPS access."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import subprocess
import tempfile
import runpy
import threading
import unittest

PROBE = Path(__file__).with_name("rollout-probe.py")

class Probe(unittest.TestCase):
    def campaign(self, *, status=200, unavailable=0, change=True, http_only=False, workers=128, surge=(), settles=True):
        observed_agents = []
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *_): pass
            def do_GET(self):
                observed_agents.append(self.headers.get("User-Agent"))
                self.send_response(status); self.end_headers(); self.wfile.write(b"fixture")
            def do_PUT(self):
                observed_agents.append(self.headers.get("User-Agent"))
                self.rfile.read(int(self.headers["Content-Length"]))
                self.send_response(200); self.end_headers()
        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        self.addCleanup(server.server_close); self.addCleanup(server.shutdown)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            descriptor = root/"upload.json"
            descriptor.write_text(json.dumps({"url":f"http://127.0.0.1:{server.server_port}/abastevo-dev-photos/q/synthetic?X-Amz-Signature=DO-NOT-LOG-THIS",
                "bytes":8192,"bytes_per_second":65536}))
            descriptor.chmod(0o600)
            watcher = root/"kubectl"
            # A real subprocess emits the same stream shape as kubectl.
            watcher.write_text('''#!/usr/bin/env python3
import json, time, sys
assert sys.argv[1:5] == ['-n','abastevo-temp','get','deployment']
def event(generation,image,unavailable,replicas=1,updated=1,available=None):
    return {"type":"MODIFIED","object":{"metadata":{"name":"abastevo-temp-api","namespace":"abastevo-temp","generation":generation},
      "spec":{"replicas":1,"template":{"spec":{"containers":[{"name":"api","image":image}]}}},
      "status":{"observedGeneration":generation,"replicas":replicas,"updatedReplicas":updated,
      "availableReplicas":1-unavailable if available is None else available,"unavailableReplicas":unavailable}}}
print(json.dumps(event(1,'old',0)),flush=True)
time.sleep(.1)
for step in SURGE:
    print(json.dumps(event(2,IMAGE,**step)),flush=True)
    time.sleep(.05)
if SETTLES:
    print(json.dumps(event(2,IMAGE,UNAVAILABLE)),flush=True)
time.sleep(30)
'''.replace("IMAGE",repr("new" if change else "old")).replace("UNAVAILABLE",str(unavailable))
                .replace("SURGE",repr(list(surge))).replace("SETTLES",repr(settles)))
            watcher.chmod(0o700)
            output = root/"events.jsonl"
            args=["python3",str(PROBE),"--base-url",f"http://127.0.0.1:{server.server_port}",
                "--workers",str(workers),"--duration",".5","--rate","20","--slow-start","0","--timeout","1",
                "--output",str(output),"--kubectl",str(watcher),"--slow-upload-file",str(descriptor)]
            if http_only: args.append("--http-only")
            run = subprocess.run(args,capture_output=True,text=True,timeout=15)
            events=output.read_text()
            self.assertNotIn("DO-NOT-LOG-THIS",events+run.stdout+run.stderr)
            self.assertTrue(all(a=="abastevo-rollout-probe/1.0" for a in observed_agents))
            return run.returncode,json.loads(events.splitlines()[-1])

    def test_complete_observed_rollout_passes(self):
        code,summary=self.campaign()
        self.assertEqual(code,0,summary)
        self.assertTrue(summary["acceptance_passed"])
        self.assertEqual(summary["requests"],11)

    def test_non_2xx_fails_without_retry(self):
        code,summary=self.campaign(status=503)
        self.assertEqual(code,1)
        self.assertGreater(summary["failed_requests"],0)

    def test_unavailable_replica_fails_even_with_green_http(self):
        code,summary=self.campaign(unavailable=1)
        self.assertEqual(code,1)
        self.assertFalse(summary["acceptance_passed"])

    # maxSurge 1: the new pod exists and is not ready, then both serve, then the
    # old one leaves. unavailableReplicas counts the new pod, not a gap.
    STARTING = {"unavailable": 1, "replicas": 2, "updated": 1, "available": 1}
    BOTH_SERVE = {"unavailable": 0, "replicas": 2, "updated": 1, "available": 2}

    def test_a_surge_rollout_passes_once_it_settled(self):
        code,summary=self.campaign(surge=(self.STARTING,self.BOTH_SERVE))
        self.assertEqual(code,0,summary)
        self.assertTrue(summary["availability_ok"] and summary["image_rollout_observed"])

    def test_a_rollout_that_did_not_settle_is_incomplete(self):
        for last in (self.STARTING,self.BOTH_SERVE):
            code,summary=self.campaign(surge=(last,),settles=False)
            self.assertEqual(code,2,summary)
            self.assertFalse(summary["image_rollout_observed"])

    def test_a_gap_during_a_surge_fails(self):
        code,summary=self.campaign(surge=({"unavailable":2,"replicas":2,"updated":1,"available":0},))
        self.assertEqual(code,1)
        self.assertFalse(summary["acceptance_passed"])

    def test_no_image_change_is_incomplete(self):
        code,summary=self.campaign(change=False)
        self.assertEqual(code,2)
        self.assertFalse(summary["acceptance_passed"])

    def test_scheduler_saturation_is_failure(self):
        code,summary=self.campaign(workers=1)
        self.assertEqual(code,1)
        self.assertFalse(summary["acceptance_passed"])

    def test_private_descriptor_permissions_refused(self):
        read=runpy.run_path(str(PROBE))["descriptor"]
        with tempfile.TemporaryDirectory() as directory:
            path=Path(directory)/"upload.json"
            path.write_text('{}')
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                read(str(path),"https://abastevo.com.br",60,0)

    def test_origin_is_the_official_host_or_loopback(self):
        origin=runpy.run_path(str(PROBE))["origin"]
        self.assertEqual(origin("https://abastevo.com.br").hostname,"abastevo.com.br")
        for raw in ("https://teste.abastevo.com.br","http://abastevo.com.br","https://abastevo.com.br:8443",
                    "https://abastevo.com.br.evil.example","https://user@abastevo.com.br"):
            with self.assertRaises(ValueError):
                origin(raw)

    def test_http_only_never_certifies(self):
        code,summary=self.campaign(http_only=True)
        self.assertEqual(code,2)
        self.assertFalse(summary["acceptance_passed"])

if __name__ == "__main__":
    unittest.main()
