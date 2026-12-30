import contextlib
import hashlib
import io
import json
import tempfile
import unittest
import zipfile
from pathlib import Path

from scripts.fiscal_archive import verify

ONE = "00000000-0000-4000-8000-000000000001"
TWO = "00000000-0000-4000-8000-000000000002"


def line(document, raw, number=7, **changes):
    return {"name": f"55-001-{number:09d}-{document}.xml", "document_id": document, "model": "55", "series": 1, "number": number,
            "starts_on": "2026-12-22", "bytes": len(raw), "sha256": hashlib.sha256(raw).hexdigest(), **changes}


class VerifyArchive(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.path = Path(folder.name) / "month.zip"
        self.first, self.second = b"<nfeProc>1</nfeProc>", b"<nfeProc>2</nfeProc>"
        self.lines = [line(ONE, self.first), line(TWO, self.second, 8)]
        self.files = {self.lines[0]["name"]: self.first, self.lines[1]["name"]: self.second}

    def write(self, manifest=None, files=None, twice=None):
        base = {"schema": verify.SCHEMA, "month": "2026-12", "document_count": len(self.lines), "files": self.lines}
        body = manifest if isinstance(manifest, (str, bytes)) else json.dumps({**base, **(manifest or {})})
        with zipfile.ZipFile(self.path, "w", zipfile.ZIP_DEFLATED) as package:
            for name, raw in (self.files if files is None else files).items():
                package.writestr(name, raw)
            package.writestr(verify.MANIFEST, body)
            if twice:
                with contextlib.suppress(UserWarning):
                    package.writestr(twice, b"again")
        return self.path

    def refused(self, text, **package):
        with self.assertRaisesRegex(verify.Refused, text):
            verify.verify(self.write(**package))

    def test_accepts_the_exact_package(self):
        path = self.write()
        self.assertEqual(verify.verify(path)["document_count"], 2)
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        self.assertEqual(verify.verify(path, digest)["month"], "2026-12")
        with self.assertRaisesRegex(verify.Refused, "not the file"):
            verify.verify(path, "0" * 64)
        self.assertEqual(verify.verify(self.write(manifest={"document_count": 0, "files": []}, files={}))["files"], [])

    def test_refuses_a_changed_document(self):
        name = self.lines[0]["name"]
        self.refused("was changed", files={**self.files, name: self.first.replace(b"1", b"3")})
        self.refused("was changed", files={**self.files, name: self.first + b" "})
        self.refused("larger than allowed", files={**self.files, name: b" " * (verify.MAX_DOCUMENT + 1)})

    def test_refuses_missing_extra_and_repeated_files(self):
        self.refused("missing", files={self.lines[0]["name"]: self.first})
        self.refused("not in the manifest", files={**self.files, "extra.xml": b"x"})
        self.refused("not in the manifest", files={**self.files, "../escape.xml": b"x"})
        with self.assertWarns(UserWarning):
            self.write(twice=self.lines[0]["name"])
        with self.assertRaisesRegex(verify.Refused, "twice"):
            verify.verify(self.path)

    def test_refuses_a_manifest_that_disagrees_with_itself(self):
        raw = self.first
        for text, manifest in {
            "number of documents": {"document_count": 3},
            "not a manifest": {"schema": "abastevo.fiscal_archive.v2"},
            "valid period": {"month": "2026-13"},
            "outside of the period": {"month": "2026-11"},
            "outside of the package": {"files": [line(ONE, raw, name="../../etc/passwd")]},
            "does not match its description": {"files": [line(ONE, raw, series=2)]},
            "size or digest": {"files": [line(ONE, raw, bytes=True)]},
            "other fields": {"files": [line(ONE, raw, note="x")]},
            "valid date": {"files": [line(ONE, raw, starts_on="2026-12-32")]},
        }.items():
            with self.subTest(text):
                self.refused(text, manifest=manifest)
        self.refused("outside of the period", manifest={"day": "2026-12-23"})
        self.refused("repeats a field", manifest='{"schema":"a","schema":"b"}')
        self.refused("not readable", manifest=b"\xff")
        self.refused("not a manifest", manifest="[]")

    def test_refuses_a_damaged_package_and_reports_it(self):
        self.path.write_bytes(self.write().read_bytes()[:-30])
        quiet = io.StringIO()
        with contextlib.redirect_stderr(quiet):
            self.assertEqual(verify.main([str(self.path)]), 1)
        self.assertIn("REFUSED", quiet.getvalue())
        with contextlib.redirect_stdout(quiet):
            self.assertEqual(verify.main([str(self.write())]), 0)
        self.assertIn("not signed", quiet.getvalue())


if __name__ == "__main__":
    unittest.main()
