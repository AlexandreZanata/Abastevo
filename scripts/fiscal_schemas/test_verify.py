"""Safe, offline unit checks. The pinned integration uses verify.py explicitly."""

import hashlib
import io
import subprocess
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest.mock import patch
from xml.etree import ElementTree as ET

import verify


class SchemaTests(unittest.TestCase):
    def test_synthetic_guards(self):
        for model in ("55", "65"):
            with self.subTest(model=model):
                doc = verify.fixture(model)
                self.assertEqual(doc, verify.fixture(model))
                verify.guard(doc, model)
                self.assertIn(b"5107925", doc)
                self.assertIn(b"<IBSCBS>", doc)
                self.assertEqual(b"example.invalid" in doc, model == "65")
                self.assertIn(b"<tpAmb>2</tpAmb>", doc)
                ET.fromstring(doc)
                for invalid in verify.controls(doc, model).values():
                    self.assertNotEqual(doc, invalid)
                    ET.fromstring(invalid)
                for bad in (
                    doc.replace(b"<tpAmb>2", b"<tpAmb>1"),
                    doc.replace(b"5107925", b"5103403"),
                    doc.replace(b"<UF>MT", b"<UF>SP"),
                    doc.replace(b"<cUF>51", b"<cUF>35"),
                    doc.replace(b"<tpAmb>2", b"<tpAmb>1</tpAmb><tpAmb>2"),
                ):
                    with self.assertRaises(verify.Invalid):
                        verify.guard(bad, model)
                with self.assertRaises(verify.Invalid):
                    verify.guard(doc, "55" if model == "65" else "65")
        with self.assertRaises(verify.Invalid):
            verify.fixture("57")

    def test_production_url_never_enters_qr_fixture(self):
        bad = verify.fixture("65").replace(b"example.invalid", b"issuer.invalid")
        with self.assertRaises(verify.Invalid):
            verify.guard(bad, "65")

    def test_download_limits_and_redirects(self):
        with patch("verify.http.client.HTTPSConnection") as connect:
            response = connect.return_value.getresponse.return_value
            response.status = 302
            with self.assertRaises(verify.Invalid):
                verify.download()
            response.read.assert_not_called()
            response.status = 200
            response.getheader.return_value = None
            response.read.return_value = b"x" * (verify.SIZE + 1)
            with self.assertRaises(verify.Invalid):
                verify.download()
            response.read.assert_called_once_with(verify.SIZE + 1)
            connect.return_value.close.assert_called()

    def test_file_and_digest_fail_before_extraction(self):
        with self.assertRaises(verify.Invalid):
            verify.bounded(io.BytesIO(b"too small"))
        with patch("verify.zipfile.ZipFile") as archive:
            with self.assertRaises(verify.Invalid):
                verify.verify(b"x" * verify.SIZE)
            archive.assert_not_called()

    def test_local_source_is_bounded(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "sample.zip"
            for bad in (path, path.parent):
                with self.assertRaises(verify.Invalid):
                    verify.local(bad)
            path.write_bytes(b"x" * (verify.SIZE + 1))
            with self.assertRaises(verify.Invalid):
                verify.local(path)
            path.write_bytes(b"z" * verify.SIZE)
            self.assertEqual(verify.local(path), b"z" * verify.SIZE)

    def test_extraction_accepts_only_reviewed_names_and_sizes(self):
        def artificial_archive(length):
            out = io.BytesIO()
            with zipfile.ZipFile(out, "w", compression=zipfile.ZIP_DEFLATED) as archive:
                for name in verify.MEMBERS:
                    archive.writestr(verify.PREFIX + name, b"x" * length)
                archive.writestr("../../outside", "ignored")
            return out.getvalue()

        for size in (0, 1, verify.MAX_MEMBER + 1):
            raw = artificial_archive(size)
            with (
                tempfile.TemporaryDirectory() as directory,
                patch.multiple(
                    verify, SIZE=len(raw), SHA256=hashlib.sha256(raw).hexdigest()
                ),
            ):
                target = Path(directory)
                if size == 1:
                    verify.extract(raw, target)
                    self.assertCountEqual(
                        (f.name for f in target.iterdir()), verify.MEMBERS
                    )
                else:
                    with self.assertRaises(verify.Invalid):
                        verify.extract(raw, target)

    def test_validator_error_is_not_a_negative_control(self):
        with tempfile.TemporaryDirectory() as d:
            schema = Path(d) / "nfe_v4.00.xsd"
            with patch("verify.subprocess.run") as run:
                run.return_value = subprocess.CompletedProcess(
                    [], 5, stderr=b"bad schema"
                )
                with self.assertRaises(verify.Invalid):
                    verify.expect(schema, b"<x/>", valid=False)
                run.return_value = subprocess.CompletedProcess([], 0, stderr=b"")
                with self.assertRaises(verify.Invalid):
                    verify.expect(schema, b"<x/>", valid=False)
                run.return_value = subprocess.CompletedProcess([], 3, stderr=b"")
                with self.assertRaises(verify.Invalid):
                    verify.expect(schema, b"<x/>", valid=True)
                args = run.call_args.args[0]
                self.assertIn("--nonet", args)
                self.assertIn("--nocatalogs", args)
                self.assertIn("timeout", run.call_args.kwargs)


if __name__ == "__main__":
    unittest.main()
