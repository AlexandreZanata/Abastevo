"""B-BR-RULE-03, B-BR-RULE-04: the real scripts on a small repository that has
one rule. Needs Lean, so it runs in rule-contracts.yml and not in the quick
verification: python3 -m unittest scripts.tests.test_rule_proofs"""
import json
import pathlib
import shutil
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
MODEL = '''import Abastevo.Kernel.Contract
namespace Abastevo.Demo
open Lean
def double (n : Nat) : Nat := n + n
%s
def vectors : List Vectors := [⟨"demo/double", ["B-BR-DEMO-01"],
  #[vector (toJson 1) (toJson (double 1)), vector (toJson 2) (toJson (double 2))]⟩]
end Abastevo.Demo
'''
PROOF = '@[rule "B-BR-DEMO-01"] theorem double_is_even (n : Nat) : 2 ∣ double n := %s'
FINISHED = PROOF % "by unfold double; omega"


class RuleProofsTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        folder = tempfile.TemporaryDirectory()
        cls.addClassCleanup(folder.cleanup)
        cls.root = pathlib.Path(folder.name)
        for name in ("scripts/rule_contracts.py", "scripts/rule-contracts.sh", "contracts/lean/Tool.lean", "contracts/lean/lakefile.toml",
                     "contracts/lean/lean-toolchain", "contracts/lean/lake-manifest.json", "contracts/lean/Abastevo/Kernel/Contract.lean"):
            cls.write(name, (ROOT / name).read_text(encoding="utf-8"))
        cls.write("docs/demo.md", "- **B-BR-DEMO-01 — Twice a number is even.** Text.\n")
        cls.write("demo_test.go", 'func TestDouble() { Replay("demo/double") }')
        cls.write("contracts/rules/B-BR-DEMO.json", json.dumps([{
            "rule": "B-BR-DEMO-01", "title": "Twice a number is even", "doc": "docs/demo.md", "kind": "logic", "state": "proved",
            "code": ["demo_test.go"], "tests": ["demo_test.go#TestDouble"], "models": ["demo/double"], "note": ""}]))
        cls.write("contracts/lean/Abastevo/Rules/Demo.lean", MODEL % FINISHED)
        (cls.root / "contracts/testdata").mkdir()
        done = cls.run_script()
        if done.returncode:
            raise AssertionError(done.stdout + done.stderr)

    @classmethod
    def write(cls, name, text):
        path = cls.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")

    @classmethod
    def run_script(cls, *arguments):
        return subprocess.run(["bash", str(cls.root / "scripts/rule-contracts.sh"), *arguments], capture_output=True, text=True, timeout=300)

    def tearDown(self):
        self.write("contracts/lean/Abastevo/Rules/Demo.lean", MODEL % FINISHED)

    def refused(self, theorems):
        self.write("contracts/lean/Abastevo/Rules/Demo.lean", MODEL % theorems)
        done = self.run_script("--check")
        self.assertNotEqual(0, done.returncode, done.stdout)
        return done.stdout + done.stderr

    def test_a_finished_proof_passes(self):
        done = self.run_script("--check")
        self.assertEqual(0, done.returncode, done.stdout + done.stderr)

    def test_the_build_refuses_an_unfinished_proof(self):
        self.assertIn("declaration uses `sorry`", self.refused(PROOF % "sorry"))

    def test_the_audit_refuses_what_the_build_was_told_to_accept(self):
        silent = "set_option warn.sorry false\n"
        for name, theorems, axiom in (
            ("sorry", silent + PROOF % "sorry", "sorryAx"),
            ("sorry behind a lemma", silent + "theorem lemma_ (n : Nat) : 2 ∣ double n := sorry\n" + PROOF % "lemma_ n", "sorryAx"),
            ("a new axiom", "axiom trust (n : Nat) : 2 ∣ double n\n" + PROOF % "trust n", "trust"),
            ("native_decide", '@[rule "B-BR-DEMO-01"] theorem two : double 1 = 2 := by native_decide', "native_decide"),
        ):
            with self.subTest(name):
                text = self.refused(theorems)
                self.assertIn("rests on", text)
                self.assertIn(axiom, text)

    def test_a_case_that_lean_did_not_write_is_refused(self):
        path = self.root / "contracts/testdata/lean/demo/double.json"
        text = path.read_text(encoding="utf-8")
        self.addCleanup(path.write_text, text, encoding="utf-8")
        self.assertIn('{"in":2,"out":4}', text)
        path.write_text(text.replace('"out":4', '"out":5'), encoding="utf-8")
        done = self.run_script("--check")
        self.assertNotEqual(0, done.returncode)
        self.assertIn("the cases are not the ones of the model", done.stderr)

    def test_a_model_that_answers_differently_changes_the_cases(self):
        self.write("contracts/lean/Abastevo/Rules/Demo.lean", (MODEL % FINISHED).replace("n + n", "n + n + 2"))
        done = self.run_script("--check")
        self.assertNotEqual(0, done.returncode)
        self.assertIn("the cases are not the ones of the model", done.stderr)


if __name__ == "__main__":
    unittest.main()
