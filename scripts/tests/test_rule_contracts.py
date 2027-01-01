import contextlib
import io
import json
import pathlib
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1]))
import rule_contracts as contracts  # noqa: E402

LEAN = 'namespace Abastevo.Demo\n@[rule "B-BR-DEMO-01"] theorem a : True := trivial\ndef vectors := []\n'


class RuleContractsTest(unittest.TestCase):
    """B-BR-RULE-01, B-BR-RULE-02: a small repository in a temporary folder."""

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        root = pathlib.Path(folder.name)
        for name, value in {"ROOT": root, "RULES": root / "rules", "LEAN": root / "lean", "CASES": root / "cases"}.items():
            patch = mock.patch.object(contracts, name, value)
            patch.start()
            self.addCleanup(patch.stop)
        self.root = root
        self.write("docs/demo.md", "- **B-BR-DEMO-01 — First rule.** Text.\n- **B-BR-DEMO-02 — Second rule.** Text.\n")
        self.write("lean/Abastevo/Rules/Demo.lean", LEAN)
        self.write("cases/demo/a.json", "{}")
        self.write("a.go", "func Decide() {}")
        self.write("a_test.go", 'func TestDecide() { Replay("demo/a") }')
        self.quiet(contracts.sync)

    def write(self, name, text):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")

    def quiet(self, command, *arguments):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = command(*arguments)
        return code, out.getvalue() + err.getvalue()

    def fill(self, **changes):
        path = self.root / "rules/B-BR-DEMO.json"
        rows = json.loads(path.read_text())
        rows[0] |= {"state": "proved", "code": ["a.go#Decide"], "tests": ["a_test.go#TestDecide"], "models": ["demo/a"]} | changes
        path.write_text(json.dumps(rows))
        return self.quiet(contracts.check)

    def test_a_complete_row_passes(self):
        code, text = self.fill()
        self.assertEqual((0, "2 rules registered; 1 open, 1 proved\n"), (code, text))

    def test_a_false_claim_fails(self):
        for expected, changes in {
            "a.go has no Decode": {"code": ["a.go#Decode"]},
            "b.go does not exist": {"code": ["b.go"]},
            "proved without a test": {"tests": []},
            "the model demo/b has no cases": {"models": ["demo/b"]},
            "none of its tests replays demo/a": {"tests": ["a.go#Decide"]},
            "proved without the model": {"models": []},
            "the row does not say proved": {"state": "tested"},
            "unknown kind or state": {"state": "certain"},
        }.items():
            with self.subTest(expected):
                code, text = self.fill(**changes)
                self.assertEqual(1, code)
                self.assertIn(expected, text)

    def statement(self, **changes):
        return self.fill(**{"state": "statement", "kind": "operation", "code": [], "tests": [], "models": [],
                            "note": "The number of a road."} | changes)

    def test_a_statement_is_counted_apart(self):
        """B-BR-RULE-05"""
        self.write("lean/Abastevo/Rules/Demo.lean", "")
        self.quiet(contracts.sync)
        self.assertEqual((0, "1 rules registered; 1 open; 1 lines that are no rule\n"), self.statement())
        total = self.quiet(contracts.report)[1].splitlines()[-1].split()
        self.assertEqual(["TOTAL", "0", "0", "1", "1", "1", "0", "0", "0"], total)

    def test_a_statement_never_hides_a_missing_proof(self):
        """B-BR-RULE-05"""
        self.write("lean/Abastevo/Rules/Demo.lean", "")
        self.quiet(contracts.sync)
        evidence = "a statement has no code, test or model"
        for changes, expected in (
            ({"note": "  "}, "a statement needs a note with its reason"),
            ({"code": ["a.go#Decide"]}, evidence),
            ({"tests": ["a_test.go#TestDecide"]}, evidence),
            ({"models": ["demo/a"]}, evidence),
            ({"kind": "logic"}, "only an operation row can be a statement"),
            ({"kind": "data"}, "only an operation row can be a statement"),
            ({"kind": "interface"}, "only an operation row can be a statement"),
        ):
            with self.subTest(changes):
                code, text = self.statement(**changes)
                self.assertEqual(1, code)
                self.assertIn(expected, text)
        self.write("lean/Abastevo/Rules/Demo.lean", LEAN)
        self.quiet(contracts.sync)
        code, text = self.statement()
        self.assertEqual(1, code)
        self.assertIn("a theorem carries it", text)

    def test_a_new_rule_is_named_and_does_not_fail(self):
        self.fill()
        self.write("docs/other.md", "- **B-BR-DEMO-03 — Third rule.** Text.\n")
        code, text = self.quiet(contracts.check)
        self.assertEqual(0, code)
        self.assertIn("B-BR-DEMO-03", text)

    def test_the_audit_compares_both_ways(self):
        self.fill()
        for rules, expected in ((["B-BR-DEMO-01"], 0), ([], 1), (["B-BR-DEMO-01", "B-BR-DEMO-02"], 1)):
            self.write("audit.json", json.dumps([{"rule": rule, "theorem": "x"} for rule in rules]))
            self.assertEqual(expected, self.quiet(contracts.audit, self.root / "audit.json")[0], rules)


if __name__ == "__main__":
    unittest.main()
