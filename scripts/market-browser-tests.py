#!/usr/bin/env python3
"""Run Mercado and price portal browser tests with two loopback servers and an owned PostGIS."""

import http.client
import os
import secrets
import socket
import subprocess
import sys
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path
from urllib.parse import urlsplit

import psycopg
from psycopg import sql

ROOT = Path(__file__).resolve().parents[1]
SITE = ROOT / "landing/dist"
TESTS = ROOT / "landing/tests"
POSTGIS = "postgis/postgis:18-3.6@sha256:60f6ad1d21ea86a67d47780b9a0d1e1d200500f62b19293fa834d0dea80b8677"


def run(*args, **kwargs):
    return subprocess.run(args, check=True, cwd=ROOT / "backend", **kwargs)


@contextmanager
def database():
    # Never share an existing database, even if the caller exports a DSN.
    password = secrets.token_hex(24)
    container = run(
        "docker",
        "run",
        "--rm",
        "-d",
        "--tmpfs",
        "/var/lib/postgresql:rw,size=4g",
        "-p",
        "127.0.0.1::5432",
        "-e",
        "POSTGRES_PASSWORD",
        POSTGIS,
        env={**os.environ, "POSTGRES_PASSWORD": password},
        stdout=subprocess.PIPE,
        text=True,
    ).stdout.strip()
    try:
        address = run(
            "docker", "port", container, "5432/tcp", stdout=subprocess.PIPE, text=True
        ).stdout.strip()
        if not address.startswith("127.0.0.1:"):
            raise RuntimeError("Expected an isolated loopback database")
        for _ in range(60):
            if not subprocess.call(
                [
                    "docker",
                    "exec",
                    container,
                    "pg_isready",
                    "-h",
                    "127.0.0.1",
                    "-U",
                    "postgres",
                ],
                stdout=subprocess.DEVNULL,
            ):
                yield f"postgres://postgres:{password}@{address}/postgres?sslmode=disable"
                return
            time.sleep(1)
        raise RuntimeError("PostGIS did not start")
    finally:
        run("docker", "stop", container, stdout=subprocess.DEVNULL)


@contextmanager
def server(binary, ready, args=(), dsn=None):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    env = {k: v for k, v in os.environ.items() if not k.startswith("ANPFUEL_")}
    if dsn:
        address = f"127.0.0.1:{port}"
        env.update(
            ANPFUEL_ENV="development",
            ANPFUEL_HTTP_ADDR=address,
            ANPFUEL_CANONICAL_HOST=address,
            ANPFUEL_DATABASE_URL=dsn,
            ANPFUEL_METRICS_ADDR="",
            ANPFUEL_MAIL_MODE="off",
            ANPFUEL_ANP_DISCOVERY_ENABLED="false",
        )
        # Let the release migrator install exactly its own runtime grants.
        # A superuser here would hide permission errors in trial/account flows.
        password = secrets.token_hex(24)
        with psycopg.connect(dsn) as connection:
            connection.execute(
                sql.SQL(
                    "CREATE ROLE abastevo_runtime LOGIN NOSUPERUSER NOBYPASSRLS "
                    "NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD {}"
                ).format(sql.Literal(password))
            )
        run(binary.parent / "migrate", env=env, stdout=subprocess.DEVNULL)
        db = urlsplit(dsn)
        env["ANPFUEL_DATABASE_URL"] = db._replace(
            netloc=f"abastevo_runtime:{password}@127.0.0.1:{db.port}"
        ).geturl()
    else:
        args = (*args, "--port", str(port))
    with subprocess.Popen(
        [binary, *args],
        cwd=ROOT / "backend",
        env=env,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    ) as process:
        try:
            for _ in range(150):
                if process.poll() is not None:
                    break
                client = http.client.HTTPConnection("127.0.0.1", port, timeout=2)
                try:
                    client.request("GET", ready)
                    if client.getresponse().status == 200:
                        break
                except OSError:
                    pass
                finally:
                    client.close()
                time.sleep(0.2)
            else:
                raise RuntimeError(f"{binary.name} was not ready")
            if process.poll() is not None:
                raise RuntimeError(f"{binary.name} exited before the browser check")
            yield str(port)
        finally:
            process.terminate()
            try:
                process.wait(timeout=15)
            except subprocess.TimeoutExpired:
                process.kill()
                raise


def check(work):
    routes = SITE / "mercado/routes.json"
    if not routes.is_file():
        raise SystemExit("Build landing/dist with Mercado first")
    run(
        "go",
        "build",
        "-o",
        str(work) + "/",
        "./cmd/portalgen",
        "./cmd/marketpreview",
        "./cmd/migrate",
        "./cmd/api",
    )
    portal = work / "portal"
    run(work / "portalgen", "--anp-preview", "--market-routes", routes, "--out", portal)
    with server(
        work / "marketpreview",
        "/v1/market/fleet/5107925",
        ("--landing", SITE, "--portal", portal),
    ) as port:
        run(
            sys.executable,
            "-B",
            TESTS / "market_browser.py",
            "--port",
            port,
            "--runtime-prices",
            timeout=300,
        )
        # The iPhone card links to search pages generated by the price portal.
        run(sys.executable, "-B", TESTS / "app_channels_browser.py", "--port", port, timeout=300)
    with database() as dsn, server(work / "api", "/health/ready", dsn=dsn) as port:
        run(
            sys.executable,
            "-B",
            TESTS / "market_billing_browser.py",
            "--port",
            port,
            timeout=300,
        )


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="market-browser-") as directory:
        check(Path(directory))
