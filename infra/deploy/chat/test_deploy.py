"""Deployment contracts, run without Kubernetes or a working network."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
IMAGE = 'ghcr.io/alexandrezanata/abastevo-api@sha256:' + 'a' * 64
SHA = 'b' * 40


class Deployment(unittest.TestCase):
    def test_portal_is_built_from_source_without_sdks(self):
        docker = (ROOT / 'infra/docker/Dockerfile').read_text()
        api = docker.split('AS api\n')[1].split('FROM ')[0]
        self.assertIn('/out/chatconnect /chatconnect', api)
        self.assertIn('/src/chat-web/dist /chat-portal', api)
        self.assertIn('ENTRYPOINT ["/api"]', api)
        self.assertRegex(docker, r'node:24-bookworm-slim@sha256:[0-9a-f]{64}')
        self.assertIn('RUN --network=none node build.mjs', docker)
        patterns = (ROOT / '.dockerignore').read_text()
        self.assertIn('!chat-web/src/app.js', patterns)
        self.assertNotIn('!chat-web/tests/', patterns)
        self.assertNotIn('!chat-web/dist/', patterns)


    def render(self, sha=SHA, image=IMAGE, held=False, role="primary"):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "current.json").write_text(json.dumps({"images": {"api": image}, "sha": sha}))
            if held:
                (root / "inflight.json").touch()
            result = subprocess.run([sys.executable, str(HERE / "render.py"), "--state", folder,
                                     "--sha", SHA, "--role", role], text=True, capture_output=True)
            if result.returncode:
                self.assertFalse(result.stdout)
                return None
            return json.loads(result.stdout)["items"]

    def test_explicit_paths_match_in_both_proxies(self):
        proxy = ROOT / 'infra/caddy'
        def paths(file, marker):
            return set((proxy / file).read_text().split(marker, 1)[1].splitlines()[0].split())
        outer = paths('host/abastevo.caddy', '@connector path ')
        inner = paths('staging-web.Caddyfile', '@outside not path ')
        self.assertEqual(outer, inner)
        self.assertTrue({'/mcp', '/authorize', '/token', '/conectar/', '/revoke'} <= outer)
        self.assertFalse({'/', '/readyz', '/assets/*', '/v1/*'} & outer)

    def test_refuse_drift_hold_and_mutable_image(self):
        for kwargs in [dict(sha='c' * 40), dict(image=IMAGE.split('@')[0] + ':latest'),
                       dict(image=IMAGE.replace('abastevo-api', 'other-api')), dict(held=True)]:
            self.assertIsNone(self.render(**kwargs))

    def test_standby_installs_without_a_second_grant_store(self):
        _, _, standby = self.render(role="standby")
        self.assertEqual(standby["spec"]["replicas"], 0)
        self.assertIsNone(self.render(role="unknown"))

    def test_singleton_and_credential_isolation(self):
        policy, service, deploy = self.render()
        self.assertEqual(policy["kind"], "NetworkPolicy")
        [rule] = policy["spec"]["ingress"]
        self.assertEqual(rule["from"], [{"podSelector": {"matchLabels": {"app": "abastevo-temp-web"}}}])
        self.assertEqual(service["spec"]["type"], "ClusterIP")
        self.assertNotIn("nodePort", service["spec"]["ports"][0])
        self.assertEqual(deploy["spec"]["strategy"]["type"], "Recreate")
        self.assertEqual(deploy["spec"]["replicas"], 1)
        pod = deploy["spec"]["template"]["spec"]
        self.assertFalse(pod["automountServiceAccountToken"])
        [container] = pod["containers"]
        self.assertEqual(container["image"], IMAGE)
        self.assertEqual(container["command"], ["/chatconnect"])
        self.assertTrue(container["securityContext"]["readOnlyRootFilesystem"])
        self.assertNotIn("envFrom", container)
        self.assertEqual({e["valueFrom"]["secretKeyRef"]["name"] for e in container["env"]
                          if "secretKeyRef" in e.get("valueFrom", {})}, {"abastevo-chat-private"})
        self.assertNotIn("ANPFUEL_DATABASE_URL", json.dumps(deploy))


if __name__ == '__main__':
    unittest.main()
