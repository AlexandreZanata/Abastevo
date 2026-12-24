#!/usr/bin/env python3
"""replica.sh settings: what two servers compare before a planned change."""
import json
import os
import subprocess
import tempfile
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "replica.sh"
COINS = "ANPFUEL_COINS_ENABLED"
FAKE_K3S = """#!/bin/bash
# k3s kubectl -n NAMESPACE get WHAT -o json
[ "$1 $2 $4 $6 $7" = "kubectl -n get -o json" ] || { echo "unexpected call: $*" >&2; exit 1; }
cat "$CLUSTER/${5//\\//-}.json"
"""


def container(name, **values):
    env = [{"name": key, "value": value} for key, value in values.items()]
    env.append({"name": "ANPFUEL_DATABASE_URL", "valueFrom": {"secretKeyRef": {"name": "secrets", "key": "url"}}})
    return {"name": name, "image": "registry/image:1", "env": env}


def settings(folder: Path, api, worker, secret="c2VjcmV0"):
    """Runs the command on one server and returns {name: digest}."""
    (folder / "secret,configmap.json").write_text(json.dumps({"items": [
        {"kind": "Secret", "metadata": {"name": "secrets"}, "data": {"url": secret}},
        {"kind": "Secret", "metadata": {"name": "abastevo-replica"}, "data": {"conninfo": "b3du"}},
        {"kind": "ConfigMap", "metadata": {"name": "web"}, "data": {"Caddyfile": "x"}}]}))
    (folder / "deployment-api.json").write_text(json.dumps({
        "metadata": {"name": "api"}, "spec": {"template": {"spec": {"containers": [api, worker, {"name": "bare"}]}}}}))
    env_file = folder / "replica.env"
    env_file.write_text("NAMESPACE=test\nAPI=deployment/api\n")
    done = subprocess.run(["bash", str(SCRIPT), "settings"], text=True, capture_output=True, env={
        **os.environ, "PATH": f"{folder / 'bin'}:{os.environ['PATH']}", "CLUSTER": str(folder), "ABASTEVO_REPLICA_ENV": str(env_file)})
    assert done.returncode == 0, done.stderr
    lines = done.stdout.splitlines()
    assert lines == sorted(lines), "comm needs sorted lines"
    assert "visible-value" not in done.stdout and secret not in done.stdout, "a value is printed"
    return dict(line.split(" ") for line in lines)


def main():
    with tempfile.TemporaryDirectory() as directory:
        folder = Path(directory)
        (folder / "bin").mkdir()
        (folder / "bin/k3s").write_text(FAKE_K3S)
        (folder / "bin/k3s").chmod(0o755)

        def differences(one, other):
            return {name for name in one.keys() | other.keys() if one.get(name) != other.get(name)}

        base = settings(folder, container("api", ANPFUEL_MAIL_MODE="visible-value", GOMAXPROCS="2"), container("worker"))
        assert set(base) == {"Secret/secrets", "ConfigMap/web", "Deployment/api/api/ANPFUEL_MAIL_MODE",
                             "Deployment/api/api/ANPFUEL_DATABASE_URL", "Deployment/api/worker/ANPFUEL_DATABASE_URL"}, base
        # Processor limits belong to a server, and so does the order of the list.
        same = container("api", GOMAXPROCS="8", ANPFUEL_MAIL_MODE="visible-value")
        assert not differences(base, settings(folder, same, container("worker")))
        assert differences(base, settings(folder, same, container("worker"), secret="b3RoZXI=")) == {"Secret/secrets"}
        print("PASS: equal servers print the same lines, without a value")

        # B-BR-COIN-19: the switch of a program is set on the Deployment, not in
        # a Secret. Forgotten on one server, a promotion would turn it off.
        def coins(api, worker):
            on = {"ANPFUEL_MAIL_MODE": "visible-value"}
            return settings(folder, container("api", **on, **({COINS: api} if api else {})),
                            container("worker", **({COINS: worker} if worker else {})))
        both = coins("true", "true")
        assert differences(both, base) == {f"Deployment/api/api/{COINS}", f"Deployment/api/worker/{COINS}"}
        assert differences(both, coins("true", None)) == {f"Deployment/api/worker/{COINS}"}
        assert differences(both, coins("false", "true")) == {f"Deployment/api/api/{COINS}"}
        print("PASS: a switch that is set on one server only is named")


if __name__ == "__main__":
    main()
