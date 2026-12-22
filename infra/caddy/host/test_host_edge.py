#!/usr/bin/env python3
"""Exercise the host edge files in a disposable container.

The real files run with dummy certificates next to stub upstreams on the
loopback ports they name. Nothing outside the container is contacted.
"""
import concurrent.futures
import http.client
import json
import os
from pathlib import Path
import re
import socket
import ssl
import subprocess
import tempfile
import time

HERE = Path(__file__).resolve().parent
IMAGE = os.environ.get(
    "ABASTEVO_HOST_CADDY_IMAGE",
    "caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d")
APEX, WWW, ADMIN, API, DEVELOPERS = ("abastevo.com.br", "www.abastevo.com.br", "admin.abastevo.com.br",
                                     "api.abastevo.com.br", "developers.abastevo.com.br")

RANGES = "173.245.48.0/20"

# Two upstreams that say which one answered and what they received. The API
# stub sends the headers of the real one: its own nosniff on every answer, a
# shared lifetime on public reads and no-store on the rest.
STUB = """{
	admin off
	auto_https off
	persist_config off
}
:30250 {
	bind 127.0.0.1
	header X-Content-Type-Options nosniff
	@minute path /v1/stations /v1/stations/* /v1/quality/* /v1/charging/* /v1/contributors
	header @minute Cache-Control "public, max-age=60"
	@detail path /v1/stations/detail
	header @detail Cache-Control "public, max-age=30, s-maxage=60"
	@hour path /v1/road-costs/*
	header @hour Cache-Control "public, max-age=3600"
	@private path /v1/stations/nearby /v1/account/*
	header @private Cache-Control "no-store"
	respond /v1/stations/missing "" 404
	@dropped path /v1/account/dropped
	abort @dropped
	# An answer that stops in the middle, like a stream that is cut.
	@cut path /v1/forum/posts/*
	header @cut >Content-Length 5000
	respond "api {method} {uri} {http.request.body}" 200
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

    def connect(self, host):
        context = ssl.create_default_context()
        context.check_hostname = False
        context.verify_mode = ssl.CERT_NONE
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=30)
        connection.sock = context.wrap_socket(
            socket.create_connection(("127.0.0.1", self.port), timeout=30), server_hostname=host)
        return connection

    def get(self, host, path, method="GET", headers=None, body=None):
        connection = self.connect(host)
        connection.request(method, path, body=body, headers={"Host": host, **(headers or {})})
        response = connection.getresponse()
        answer = response.read().decode().rstrip()
        connection.close()
        return response.status, response.headers, answer

    def wait(self):
        deadline = time.monotonic() + 20
        while True:
            try:
                if self.get(APEX, "/portal-manifest.json")[0] == 404:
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
    for name in ("Caddyfile", "abastevo.caddy", "cloudflare-ranges.caddy"):
        (tree / name).write_text((HERE / name).read_text())
    (tree / "stub.Caddyfile").write_text(STUB)
    tree.chmod(0o755)


def check_text():
    """The repository is public: no address of a server, only loopback and Cloudflare."""
    for name in ("Caddyfile", "abastevo.caddy"):
        found = set(re.findall(r"\b\d+\.\d+\.\d+\.\d+\b", (HERE / name).read_text()))
        assert found <= {"127.0.0.1"}, (name, found)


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


def check_headers(edge: Edge):
    for host, path in ((APEX, "/v1/stations"), (API, "/v1/stations"), (ADMIN, "/v1/admin/me"),
                       (DEVELOPERS, "/v1/stations"), (WWW, "/")):
        _, headers, _ = edge.get(host, path)
        assert headers.get_all("Strict-Transport-Security") == ["max-age=31536000"], (host, headers.items())
        if host != WWW:
            assert headers.get_all("X-Content-Type-Options") == ["nosniff"], (host, headers.items())
            assert headers.get_all("X-Frame-Options") == ["DENY"], host
    print("PASS: one copy of every security header")


def check_edge_ttl(edge: Edge):
    name = "Cloudflare-CDN-Cache-Control"
    for host, path in ((APEX, "/v1/stations?q=posto"), (API, "/v1/stations/detail"),
                       (APEX, "/v1/quality/overview"), (APEX, "/v1/charging/places")):
        headers = edge.get(host, path)[1]
        assert headers.get_all(name) == ["public, max-age=60, stale-if-error=600"], (path, headers.items())
    for host, path in ((APEX, "/v1/stations/nearby?lat=1&lon=2"), (APEX, "/v1/charging/places?lat=1&lon=2"),
                       (APEX, "/v1/account/me"), (APEX, "/v1/contributors"), (APEX, "/v1/road-costs/tolls"),
                       (APEX, "/v1/stations/missing"), (APEX, "/health/ready"), (ADMIN, "/v1/stations")):
        assert not edge.get(host, path)[1].get(name), f"{host}{path} offers itself to a shared cache"
    assert not edge.get(APEX, "/v1/stations", method="POST")[1].get(name), "a write offers itself to a shared cache"
    print("PASS: only short public reads carry an edge lifetime")


def check_hold(edge: Edge):
    """A restarting upstream delays a request; health tells the truth at once."""
    started = time.monotonic()
    status, headers, _ = edge.get(APEX, "/health/ready")
    assert status == 502 and time.monotonic() - started < 1, "health waits for the upstream"
    started = time.monotonic()
    assert edge.get(APEX, "/v1/stations")[0] == 502
    assert 5 < time.monotonic() - started < 9, "the hold is longer than the shortest client timeout (10 s)"
    started = time.monotonic()
    status, _, _ = edge.get(APEX, "/v1/account/me", "POST", {"Content-Type": "application/json"}, "{}")
    assert status == 502 and time.monotonic() - started < 1, "a write waits for nothing: its body cannot be sent twice"
    with concurrent.futures.ThreadPoolExecutor(40) as pool:
        started = time.monotonic()
        reads = [pool.submit(edge.get, APEX, path) for path in ("/v1/stations", "/precos/") for _ in range(20)]
        time.sleep(1.5)
        edge.start_upstreams()
        lost = [read.result()[0] for read in reads if read.result()[0] != 200]
        assert not lost, f"{len(lost)} of {len(reads)} reads are lost while the upstream restarts"
        assert time.monotonic() - started < 6
    # The API saw this one: a second copy of a signed read is a replay to it.
    started = time.monotonic()
    assert edge.get(APEX, "/v1/account/dropped")[0] == 502
    assert time.monotonic() - started < 1, "a read that reached the API is sent again"
    print("PASS: reads wait for a restarting upstream; health and writes answer at once")


def check_error_log(edge: Edge):
    """Written while the upstream was away: check_hold made these failures."""
    assert edge.get(APEX, "/v1/account/dropped?lat=-1.23&lon=-4.56", headers={"X-Probe": "private-value"})[0] == 502
    # A cut answer is logged by the proxy handler, not by the error logger.
    try:
        edge.get(APEX, "/v1/forum/posts/1/stream?lat=-1.23", headers={"X-Probe": "private-value"})
    except (http.client.HTTPException, OSError):
        pass
    done = subprocess.run(["docker", "logs", edge.name], check=True, text=True, capture_output=True)
    lines = [json.loads(line) for line in (done.stdout + done.stderr).splitlines() if line.startswith("{")]
    failures = [line for line in lines if line.get("logger", "").startswith("http.log.error")]
    assert any(line.get("logger", "").startswith("http.handlers.reverse_proxy") for line in lines), "cut answers are not logged"
    assert failures and all(line["status"] == 502 and "msg" in line for line in failures), "failures are not logged"
    for private in ("lat=", "private-value", "client_ip", "remote_ip"):
        assert not any(private in json.dumps(line) for line in lines), f"the log keeps {private}"
    print(f"PASS: {len(failures)} proxy failures are logged without the request")


def check_only_cloudflare(tree: Path):
    """The refusal of direct requests, off in the file, works once it is on."""
    edge_file, ranges = tree / "abastevo.caddy", tree / "cloudflare-ranges.caddy"
    switched = edge_file.read_text().replace("\t# import abastevo_only_cloudflare\n", "\timport abastevo_only_cloudflare\n")
    assert switched != edge_file.read_text(), "the switch is gone or already on"
    edge_file.write_text(switched)
    hosts = ((APEX, "/"), (APEX, "/v1/stations"), (ADMIN, "/admin/login/"), (ADMIN, "/v1/admin/me"),
             (API, "/v1/stations"), (API, "/"), (DEVELOPERS, "/developers/"), (DEVELOPERS, "/v1/stations"))
    with Edge(tree, f"abastevo-host-direct-{os.getpid()}") as edge:
        edge.start_upstreams()
        time.sleep(2)
        for host, path in hosts:
            for spoof in ({}, {"CF-Connecting-IP": "173.245.48.1", "X-Forwarded-For": "173.245.48.1"}):
                try:
                    status = edge.get(host, path, headers=spoof)[0]
                except (http.client.HTTPException, OSError):
                    continue
                raise AssertionError(f"a direct request to {host}{path} is answered: {status}")
        local = docker("exec", edge.name, "sh", "-c",
                       f"echo '127.0.0.1 {APEX}' >> /etc/hosts; wget -q -O - --no-check-certificate https://{APEX}/v1/stations")
        assert local.strip() == "api GET /v1/stations", "the host itself is refused"
    # The peer of these requests is a Docker bridge; as a listed range it passes.
    ranges.write_text(ranges.read_text().replace(RANGES, f"{RANGES} 172.16.0.0/12 192.168.0.0/16 10.0.0.0/8"))
    with Edge(tree, f"abastevo-host-listed-{os.getpid()}") as edge:
        edge.start_upstreams()
        edge.wait()
        for host, path in hosts:
            assert edge.get(host, path)[0] == (404 if (host, path) == (API, "/") else 200), (host, path)
    print("PASS: the refusal of direct requests is ready and off")


def main():
    check_text()
    with tempfile.TemporaryDirectory(prefix="abastevo-host-edge-") as directory:
        tree = Path(directory)
        build(tree)
        docker("run", "--rm", "--network", "none", "-v", f"{tree}:/etc/caddy:ro", IMAGE,
               "caddy", "validate", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile")
        with Edge(tree, f"abastevo-host-edge-{os.getpid()}") as edge:
            edge.wait()
            check_hold(edge)
            check_routes(edge)
            check_headers(edge)
            check_edge_ttl(edge)
            check_portal_manifest(edge)
            check_error_log(edge)
        check_only_cloudflare(tree)


if __name__ == "__main__":
    main()
