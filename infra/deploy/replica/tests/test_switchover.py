#!/usr/bin/env python3
"""Exercise promotion ordering with two local fakes. No network or cluster."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "switchover.sh"
FAKE = r'''#!/usr/bin/env bash
set -eu
host=${@: -2:1}
cmd=${!#}
if [[ $cmd == *'abastevo-replica '* ]]; then
    arg=${cmd##*abastevo-replica }
    echo "$host $arg" >> "$TRACE"
    case "$arg" in
        status)
            if [[ $host == "$ORIGINAL" ]]; then
                echo '{"role":"primary","position":"1/AB","copies":[{"behind_bytes":0}]}'
            else
                echo '{"role":"standby","streaming":true,"replayed":"1/AC"}'
            fi ;;
        identity)
            if [[ $FAULT == no_identity ]]; then exit 2; fi
            if [[ $host == "$ORIGINAL" ]]; then
                if [[ $FAULT == sender ]]; then
                    echo '{"system_id":"7410000000000000001","server":"old","peer":"new","receiver":null,"senders":["other"]}'
                    exit 0
                fi
                echo '{"system_id":"7410000000000000001","server":"old","peer":"new","receiver":null,"senders":["new"]}'
            else
                id=7410000000000000001 peer=old receiver=new
                if [[ $FAULT == cluster ]]; then id=7410000000000000002; fi
                if [[ $FAULT == peer ]]; then peer=other; fi
                if [[ $FAULT == slot ]]; then receiver=other; fi
                echo "{\"system_id\":\"$id\",\"server\":\"new\",\"peer\":\"$peer\",\"receiver\":\"$receiver\",\"senders\":[]}"
            fi ;;
        settings)
            if [[ $FAULT == missing ]]; then exit 7; fi
            if [[ $FAULT == different ]]; then echo "test $host"; else echo "test 1"; fi ;;
        last-position)
            n=$(grep -c 'last-position' "$TRACE")
            if [[ $n == 1 ]]; then echo "the database state is: in production" >&2; exit 1; else echo "1/AC"; fi ;;
        media)
            if [[ $FAULT == copy ]] && grep -q ' hold$' "$TRACE"; then exit 7; fi ;;
        promote)
            if [[ $FAULT == uncertain ]]; then exit 7; fi ;;
        *) : ;;
    esac
elif [[ $cmd == *'get "$API" -o json'* ]]; then
    if [[ $FAULT == image ]]; then exit 7; fi
    echo '["example:1"]'
fi
exit 0
'''


class ChangePrimary(unittest.TestCase):
    def run_case(self, *args, fault="", hosts=("one", "two"), success=False):
        with tempfile.TemporaryDirectory() as tmp:
            trace = Path(tmp, "trace")
            trace.touch()
            ssh = Path(tmp, "ssh")
            ssh.write_text(FAKE)
            ssh.chmod(0o700)
            env = {"PATH": tmp + ":/usr/bin:/bin", "TRACE": str(trace), "FAULT": fault, "ORIGINAL": hosts[0]}
            result = subprocess.run(["bash", SCRIPT, *hosts, *args], env=env, timeout=90, capture_output=True, text=True)
            self.assertEqual(result.returncode == 0, success, result.stdout + result.stderr)
            return trace.read_text()

    def test_invalid_arguments_do_not_contact_hosts(self):
        for args in [("--chek",), ("--check", "extra"), ("",)]:
            self.assertEqual(self.run_case(*args), "")
        self.assertEqual(self.run_case(hosts=("one", "one")), "")

    def test_check_cannot_change_replica(self):
        trace = self.run_case("--check", success=True)
        self.assertIn("two settings", trace)
        for action in (" media", " hold", " promote", " schedules"):
            self.assertNotIn(action, trace)

    def test_no_promotion_on_missing_or_inconsistent_evidence(self):
        for fault in ("missing", "different", "image"):
            trace = self.run_case(fault=fault)
            self.assertNotIn(" hold", trace)
            self.assertNotIn(" promote", trace)

    def test_pair_identity_is_required_before_copying_or_holding_writes(self):
        for fault in ("cluster", "peer", "slot", "sender", "no_identity"):
            with self.subTest(fault=fault):
                trace = self.run_case(fault=fault)
                self.assertNotIn(" media", trace)
                self.assertNotIn(" hold", trace)
                self.assertNotIn(" promote", trace)

    def test_before_promotion_returns_to_original(self):
        trace = self.run_case(fault="copy")
        self.assertNotIn(" promote", trace)
        self.assertIn("one schedules on", trace)
        self.assertIn("two unhold", trace)

    def test_unknown_promotion_outcome_never_fails_back(self):
        trace = self.run_case(fault="uncertain")
        self.assertIn("two promote", trace)
        self.assertNotIn("one schedules on", trace)
        self.assertNotIn(" unhold", trace)

    def test_switch_and_return(self):
        for a, b in (("one", "two"), ("two", "one")):
            trace = self.run_case(hosts=(a, b), success=True)
            self.assertLess(trace.index(a + " hold"), trace.index(b + " promote"))
            self.assertLess(trace.index(b + " promote"), trace.index(b + " edge primary"))
            self.assertLess(trace.index(a + " follow"), trace.index(b + " schedules on"))
            self.assertIn(a + " role follower", trace)


if __name__ == "__main__":
    unittest.main()
