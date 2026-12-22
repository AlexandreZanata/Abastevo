#!/usr/bin/env python3
"""Exercise the host edge file in a disposable container.

The real file runs with dummy certificates, as an import of a small global
file, next to stub upstreams on the loopback ports it names. Nothing outside
the container is contacted.
"""
import http.client
import os
from pathlib import Path
import socket
import ssl
import subprocess
import tempfile
import time

HERE = Path(__file__).resolve().parent
IMAGE = os.environ.get(
    "ABASTEVO_HOST_CADDY_IMAGE",
    "caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d")
APEX, ADMIN, API, DEVELOPERS = ("abastevo.com.br", "admin.abastevo.com.br",
                                "api.abastevo.com.br", "developers.abastevo.com.br")

GLOBAL = """{
	admin off
	auto_https disable_redirects
}
import /etc/caddy/abastevo.caddy
"""

# Two upstreams that say which one answered and what they received.
STUB = """{
	admin off
	auto_https off
	persist_config off
}
:30250 {
	bind 127.0.0.1
	respond "api {method} {uri}" 200
}
:30251 {
	bind 127.0.0.1
	respond "web {method} {uri}" 200
}
"""


def docker(*args, **kwargs):
    return subprocess.run(["docker", *args], check=True, text=True, capture_output=True, **kwargs).stdout


class Edge:
    """One container with the edge on 443 and the stub upstreams behind it."""

    def __init__(self, tree: Path, name: str):
        self.tree, self.name = tree, name

    def __enter__(self):
        docker("run", "-d", "--name", self.name, "-p", "127.0.0.1::443", "--memory", "256m",
               "-v", f"{self.tree}:/etc/caddy:ro", IMAGE,
               "caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile")
        self.port = int(docker("port", self.name, "443/tcp").splitlines()[0].rsplit(":", 1)[1])
        return self

    def __exit__(self, *_exc):
        subprocess.run(["docker", "rm", "-f", self.name], check=False, capture_output=True)

    def start_upstreams(self):
        docker("exec", "-d", self.name, "caddy", "run", "--config", "/etc/caddy/stub.Caddyfile",
               "--adapter", "caddyfile")

    def get(self, host, path, method="GET", headers=None):
        context = ssl.create_default_context()
        context.check_hostname = False
        context.verify_mode = ssl.CERT_NONE
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=30)
        connection.sock = context.wrap_socket(
            socket.create_connection(("127.0.0.1", self.port), timeout=30), server_hostname=host)
        connection.request(method, path, headers={"Host": host, **(headers or {})})
        response = connection.getresponse()
        body = response.read().decode()
        connection.close()
        return response.status, response.headers, body

    def wait(self):
        deadline = time.monotonic() + 20
        while True:
            try:
                if self.get(APEX, "/health/ready")[0] == 200:
                    return
            except OSError:
                pass
            if time.monotonic() > deadline:
                raise AssertionError("the edge did not become ready")
            time.sleep(0.1)


def build(tree: Path):
    (tree / "abastevo").mkdir()
    for name in ("origin", "developers"):
        subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2",
                        "-subj", "/CN=abastevo.test", "-keyout", str(tree / f"abastevo/{name}.key"),
                        "-out", str(tree / f"abastevo/{name}.crt"),
                        "-addext", "subjectAltName=DNS:abastevo.com.br,DNS:*.abastevo.com.br"],
                       check=True, capture_output=True)
        (tree / f"abastevo/{name}.key").chmod(0o644)
    (tree / "abastevo.caddy").write_text((HERE / "abastevo.caddy").read_text())
    (tree / "Caddyfile").write_text(GLOBAL)
    (tree / "stub.Caddyfile").write_text(STUB)
    tree.chmod(0o755)


def check_routes(edge: Edge):
    for host, path, expected in (
            (APEX, "/", "web GET /"),
            (APEX, "/precos/", "web GET /precos/"),
            (APEX, "/v1/stations?limit=1", "api GET /v1/stations?limit=1"),
            (API, "/v1/stations", "api GET /v1/stations"),
            (ADMIN, "/v1/admin/me", "api GET /v1/admin/me"),
            (ADMIN, "/admin/login/", "web GET /admin/login/"),
            (DEVELOPERS, "/developers/", "web GET /developers/")):
        status, _, body = edge.get(host, path)
        assert (status, body) == (200, expected), (host, path, status, body)
    for host, path in ((APEX, "/v1/admin/me"), (API, "/v1/admin/me"), (DEVELOPERS, "/v1/admin/me"),
                       (API, "/"), (DEVELOPERS, "/precos/")):
        assert edge.get(host, path)[0] == 404, (host, path)
    assert edge.get(APEX, "/", method="POST")[0] == 403, "the static tier accepts writes"
    print("PASS: host edge routes")


def check_portal_manifest(edge: Edge):
    for path in ("/portal-manifest.json", "/portal-manifest.json?x=1", "//portal-manifest.json",
                 "/%70ortal-manifest.json", "/PORTAL-MANIFEST.JSON", "/precos/../portal-manifest.json"):
        status, _, body = edge.get(APEX, path)
        assert status == 404 and body == "", f"{path} reaches the web tier: {status} {body!r}"
    print("PASS: the portal manifest is closed at the public edge")


def main():
    with tempfile.TemporaryDirectory(prefix="abastevo-host-edge-") as directory:
        tree = Path(directory)
        build(tree)
        docker("run", "--rm", "--network", "none", "-v", f"{tree}:/etc/caddy:ro", IMAGE,
               "caddy", "validate", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile")
        with Edge(tree, f"abastevo-host-edge-{os.getpid()}") as edge:
            edge.start_upstreams()
            edge.wait()
            check_routes(edge)
            check_portal_manifest(edge)


if __name__ == "__main__":
    main()
