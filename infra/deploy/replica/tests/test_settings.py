#!/usr/bin/env python3
"""The settings of two servers: what they compare before a planned change, and
the values that the scripts refuse before they send anything."""
import json
import os
import shlex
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
FAKE_DATABASE = """#!/bin/bash
# Every call of k3s kubectl with what it reads from its input; the database is a primary.
input=; [[ " $* " != *" -i "* ]] || input=$(cat)
printf '%s\\n' "$*" "$input" >> "$CLUSTER/calls"
case "$input" in *pg_is_in_recovery*) echo f ;; *pg_hba_file_rules*) echo 0 ;; esac
"""
FAKE_SSH = """#!/bin/bash
printf '%s\\n' "$*" >> "$CLUSTER/calls"
exit 1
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


def tool(folder: Path, name: str, text: str):
    (folder / "bin").mkdir(exist_ok=True)
    (folder / "bin" / name).write_text(text)
    (folder / "bin" / name).chmod(0o755)


def run(folder: Path, script: str, *args, **values):
    """Runs a script and returns its exit code, its errors and the calls it made."""
    calls = folder / "calls"
    calls.unlink(missing_ok=True)
    done = subprocess.run(["bash", str(SCRIPT.with_name(script)), *args], text=True, capture_output=True, env={
        **os.environ, "PATH": f"{folder / 'bin'}:{os.environ['PATH']}", "CLUSTER": str(folder), **values})
    return done.returncode, done.stdout + done.stderr, calls.read_text() if calls.exists() else ""


def refused_values(folder: Path):
    tool(folder, "k3s", FAKE_DATABASE)
    tool(folder, "ssh", FAKE_SSH)
    env_file, key_file = folder / "replica.env", folder / "replica.key"

    def replica(command, key, peer="server_a", server="server_b"):
        env_file.write_text(f"NAMESPACE=test\nDB=statefulset/db\nDATA_DIR={folder}\nPEER_DB_HOST=10.42.0.1\nPEER_DB_PORT=15432\n"
                            f"SERVER={shlex.quote(server)}\nPEER_SERVER={shlex.quote(peer)}\n")
        key_file.write_bytes(key)
        return run(folder, "replica.sh", command, ABASTEVO_REPLICA_ENV=str(env_file), REPLICA_KEY=str(key_file))

    # The shape of the password in use is unknown: all that works in the
    # statement and in the connection string is accepted.
    for key in ("a", "0123456789abcdef", '$HOME`id`"#%&*()+,-./:;<=>?@[]^_{|}~', "senha-ção"):
        code, output, calls = replica("open", key.encode() + b"\n")
        assert code == 0, (key, output)
        assert f"connection limit 4 password '{key}';" in calls, (key, calls)
        assert calls.index("set log_statement = 'none'") < calls.index("alter role abastevo_replica login"), "the password reaches the log"
        assert "set log_min_error_statement = panic" in calls and "set log_min_duration_statement = -1" in calls
        assert key == "a" or key not in output, "the password is printed"
    print("PASS: a password without quotes, backslashes, spaces and line breaks is accepted and stays out of the log")

    for command in ("open", "copy", "follow"):
        for key in (b"secret'key", b"secret\\key", b"secret key", b"secret\nkey\n", b"secret\r\n", b"\n", b""):
            code, output, calls = replica(command, key)
            assert code != 0 and str(key_file) in output, (command, key, output)
            assert "secret" not in output, "the password is printed"
            assert calls == "", (command, key, calls)
    print("PASS: a password that would break the statement or the connection stops before any call")

    for names in ({"peer": "server'a"}, {"peer": "server a"}, {"server": "server-b"}, {"server": "Server_b"}, {"peer": "a" * 64}):
        for command in ("open", "close", "promote", "status"):
            code, output, calls = replica(command, b"key\n", **names)
            assert code != 0 and "SERVER" in output and calls == "", (command, names, output, calls)
    print("PASS: a server name that no replication slot can have stops before any call")

    for path in ("/etc/a.env; id", "/etc/a b.env", "/etc/$(id)", "etc/a.env", "/etc/a'.env"):
        code, output, calls = run(folder, "switchover.sh", "old", "new", "--check", SETTINGS=path)
        assert code != 0 and "SETTINGS" in output and calls == "", (path, output, calls)
    for values in ({}, {"SETTINGS": "/root/rehearsal-1/replica.env"}):
        _, output, calls = run(folder, "switchover.sh", "old", "new", "--check", **values)
        assert "SETTINGS" not in output, output
        assert f"ABASTEVO_REPLICA_ENV={values.get('SETTINGS', '/etc/abastevo-replica.env')} " in calls, calls
    print("PASS: a settings path with other than a plain name stops before any connection")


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

    with tempfile.TemporaryDirectory() as directory:
        refused_values(Path(directory))


if __name__ == "__main__":
    main()
