"""The Fiscal gate must notice a check that stopped running."""
import importlib.util
import json
from pathlib import Path
import re
import subprocess
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("checks", ROOT / "scripts/fiscal-checks.py")
checks = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checks)


def events(action, names):
    for name in names:
        package, test = name.rsplit(".", 1)
        yield json.dumps({"Action": action, "Package": package, "Test": test}) + "\n"


def output(packages=False, drop=(), extra=(), python=None, java=True):
    allowed, workbooks = checks.expected(packages)
    ran = [checks.MODULE + "nfe.TestOther"]
    if java:
        ran += [checks.MODULE + "nfe.TestGoodsSignatureJava", checks.MODULE + "nfse.TestDPSJavaVerify"]
    skipped = workbooks if python is None else python
    return [
        "Ran 12 tests in 0.1s\n", f"OK (skipped={skipped})\n" if skipped else "OK\n",
        *events("pass", ran), *events("skip", (allowed - set(drop)) | set(extra)),
    ]


class FiscalChecks(unittest.TestCase):
    def test_the_declared_state_passes(self):
        for packages in (False, True):
            self.assertEqual(checks.problems(output(packages), packages), [])

    def test_a_new_or_vanished_skip_fails(self):
        gone = checks.MODULE + "nfe.TestGoodsSignatureSchema"
        for lines, text in (
            (output(extra=[checks.MODULE + "nfe.TestNew"]), "without being declared"),
            (output(drop=[gone]), "gone or it ran"),
            (output(python=0), "Python tests"),
            (output(python=2), "Python tests"),
            (output(java=False), "Java verification"),
            ([], "no Go test"),
        ):
            found = checks.problems(lines, False)
            self.assertTrue(any(text in item for item in found), found)
        # The gate without packages is not enough when the packages are required.
        self.assertGreater(len(checks.problems(output(False), True)), 7)

    def test_a_missing_verifier_stops_before_the_tests(self):
        def run(version):
            return lambda *_, **__: subprocess.CompletedProcess([], 0, "", f'openjdk version "{version}" LTS\n')

        def present(tool):
            return "/usr/bin/" + tool

        self.assertEqual(checks.tools(False, {}, present, run("21")), [])
        self.assertEqual(checks.tools(False, {}, present, run("21.0.5")), [])
        self.assertEqual(checks.tools(False, {}, present, run("17.0.1")), ["Java 21 is required"])
        self.assertEqual(
            checks.tools(False, {}, lambda tool: None if tool == "xmllint" else tool, run("21")),
            ["xmllint is not installed"],
        )
        self.assertEqual(len(checks.tools(True, {}, present, run("21"))), 3)
        self.assertEqual(len(checks.tools(False, {"NFE_XSD_ZIP": "/x"}, present, run("21"))), 1)

    def test_every_declared_test_exists_and_asks_for_its_package(self):
        for package, tests in [*checks.SCHEMAS.items(), *checks.CONTRACTS.items()]:
            folder = ROOT / "backend/internal/modules/fiscalissuance/adapters" / package.removeprefix(checks.MODULE)
            text = "\n".join(path.read_text() for path in folder.glob("*_test.go"))
            for test in tests:
                self.assertRegex(text, rf"(?m)^func {test}\(t \*testing\.T\)")

    def test_every_test_that_opens_an_official_package_is_declared(self):
        # An undeclared one is skipped in the workflow and fails the whole gate.
        for package in checks.SCHEMAS:
            folder = ROOT / "backend/internal/modules/fiscalissuance/adapters" / package.removeprefix(checks.MODULE)
            text = "\n".join(path.read_text() for path in folder.glob("*_test.go"))
            functions = dict(re.findall(r"(?ms)^func (\w+)\(t \*testing\.T.*?\{\n(.*?)^\}$", text))
            opening = {name for name, body in functions.items()
                       if re.search(r'verifygoods\.\w*Schema\(t\)|t\.Skipf?\("set (?!NFS?E_JAVA_VERIFY)', body)}
            before = None
            while opening != before:
                before = set(opening)
                calls = re.compile(rf"\b(?:{'|'.join(before)})\(t\b")
                opening |= {name for name, body in functions.items() if calls.search(body)}
            self.assertEqual({name for name in opening if name.startswith("Test")},
                             checks.SCHEMAS[package] | checks.CONTRACTS[package])

    def test_the_workflow_runs_the_whole_gate_without_secrets(self):
        workflow = (ROOT / ".github/workflows/fiscal.yml").read_text()
        self.assertIn("        run: python3 scripts/fiscal-checks.py\n", workflow)
        self.assertIn("permissions:\n  contents: read\n", workflow)
        self.assertIn("github.event.pull_request.draft == false", workflow)
        # Suites of this gate read these files, and no other workflow runs them.
        for path in ("docs/enterprise/fiscal/**", "docs/enterprise/modules/fiscal-issuance.md",
                     "contracts/testdata/enterprise/fiscal/**", "contracts/openapi/**", "scripts/fiscal_*/**"):
            self.assertIn(f"      - {path}\n", workflow)
        for word in ("secrets.", "continue-on-error", "pull_request_target", "curl ", "wget "):
            self.assertNotIn(word, workflow)
        makefile = (ROOT / "Makefile").read_text()
        recipe = re.search(r"(?ms)^test-fiscal:\n(.*?)\n\n", makefile).group(1)
        for part in ("fiscal_pricing", "fiscal_schemas", "fiscal_ncm", "fiscal_codes", "fiscal_contract", "infra/stripe", "$(FISCAL_GO_FLAGS)"):
            self.assertIn(part, recipe)


if __name__ == "__main__":
    unittest.main()
