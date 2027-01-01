#!/usr/bin/env python3
"""Check the market pages and price route index against the actual static tier."""

import http.client
import json
import os
import subprocess
import tempfile
import time
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[2]
IMAGE = "caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d"


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


def get(port, path):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request("GET", path, headers={"Host": "abastevo.com.br"})
        res = conn.getresponse()
        return res.status, res.headers, res.read()
    finally:
        conn.close()


def check():
    config = ROOT / "infra/caddy/staging-web.Caddyfile"
    mirror = ROOT / "infra/k8s/staging/web-caddy-configmap.yaml"
    assert yaml.safe_load(mirror.read_text())["data"]["Caddyfile"] == config.read_text()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        landing = root / "landing"
        portal = root / "portal"
        national = root / "national"
        national.mkdir()
        (national / "weekly.json").write_text('{"edition":"test"}')
        (national / ".probe").write_text("private")
        pages = ["/mercado/", "/mercado/mt/sorriso/", "/mercado/pro/"]
        for path in pages:
            folder = landing / path.strip("/")
            folder.mkdir(parents=True)
            (folder / "index.html").write_text(path)
        (landing / "404.html").write_text("missing")
        (portal / "precos").mkdir(parents=True)
        (portal / "portal-manifest.json").write_text("{}")
        index = portal / "precos/market-routes.json"
        data = {"version": 1, "routes": {"BR": "/precos/"}}
        index.write_text(json.dumps(data))
        name = f"abastevo-market-web-{os.getpid()}"
        docker(
            "run",
            "-d",
            "--name",
            name,
            "--memory",
            "256m",
            "-p",
            "127.0.0.1::8080",
            "-v",
            f"{config}:/etc/caddy/Caddyfile:ro",
            "-v",
            f"{landing}:/srv/landing/current:ro",
            "-v",
            f"{portal}:/srv/portal/current:ro",
            "-v",
            f"{national}:/srv/portal/national:ro",
            IMAGE,
        )
        try:
            port = int(docker("port", name, "8080/tcp").rsplit(":", 1)[1])
            for _ in range(50):
                try:
                    get(port, "/robots.txt")
                    break
                except OSError:
                    time.sleep(0.1)
            for path in pages:
                status, headers, body = get(port, path)
                assert status == 200 and body.decode() == path
                assert "connect-src 'self'" in headers["Content-Security-Policy"]
            assert get(port, "/mercado")[0] in {301, 308}
            assert get(port, "/mercado/invalid/")[0] == 404
            status, headers, body = get(port, "/precos/market-routes.json")
            assert status == 200 and json.loads(body) == data
            assert headers["Cache-Control"] == "no-store"
            assert headers["X-Robots-Tag"] == "noindex"
            assert "Cloudflare-CDN-Cache-Control" not in headers
            status, headers, body = get(port, "/dados/anp/medias-nacionais.json")
            assert status == 200 and json.loads(body) == {"edition": "test"}
            assert "max-age=300" in headers["Cache-Control"]
            assert get(port, "/dados/anp/.probe")[0] == 404
            (national / "weekly.json").unlink()
            assert get(port, "/dados/anp/medias-nacionais.json")[0] == 404
            index.unlink()
            assert get(port, "/precos/market-routes.json")[0] == 404
            (portal / "portal-manifest.json").unlink()
            assert get(port, "/precos/market-routes.json")[0] == 503
            assert get(port, "/mercado/")[0] == 200
        finally:
            docker("rm", "-f", name)
    print("Mercado pages, cache policy, rollback and withdrawal checks passed")


if __name__ == "__main__":
    check()
