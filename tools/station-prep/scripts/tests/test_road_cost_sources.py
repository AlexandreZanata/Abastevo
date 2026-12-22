import io
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import road_cost_sources as source


def answer(body):
    return lambda request, timeout: io.BytesIO(body)


class RoadCostSourceTests(unittest.TestCase):
    row = {"file": "a.csv", "url": "https://dados.antt.gov.br/a.csv", "max_bytes": 64, "contains": "praca"}

    def test_reviewed_table_covers_every_tariff_of_the_operators(self):
        files = {row["file"] for row in source.load_table()}
        operators = json.loads((source.TABLE.parents[1] / "src" / "road" / "operators.json").read_text(encoding="utf-8"))
        rows = operators if isinstance(operators, list) else next(v for v in operators.values() if isinstance(v, list))
        wanted = {f"tariffs/{row['tariff']}.html" for row in rows if row.get("tariff")}
        self.assertEqual(wanted, {name for name in files if name.startswith("tariffs/")})

    def test_foreign_hosts_and_redirects_are_refused(self):
        for url in ["http://dados.antt.gov.br/", "https://example.com/", "https://user@dados.antt.gov.br/", "https://dados.antt.gov.br:8443/"]:
            with self.subTest(url=url), self.assertRaises(source.SourceError):
                source.check_address(url)
        with self.assertRaises(source.SourceError):
            source.ReviewedRedirects().redirect_request(None, None, 302, "", {}, "https://example.com/a.csv")

    def test_a_refused_body_is_never_written(self):
        for body in [b"x" * 65, b"<html>moved</html>"]:
            with self.subTest(size=len(body)), tempfile.TemporaryDirectory() as root:
                with self.assertRaises(source.SourceError):
                    source.acquire(self.row, Path(root), answer(body))
                self.assertEqual([], list(Path(root).iterdir()))
        with tempfile.TemporaryDirectory() as root:
            source.acquire(self.row, Path(root), answer(b"praca;uf"))
            self.assertEqual(b"praca;uf", (Path(root) / "a.csv").read_bytes())

    def test_file_kinds_are_checked(self):
        source.check_body("a.pdf", b"%PDF-1.7", "")
        for name, body in [("a.pdf", b"<html>"), ("a.json", b"<html>"), ("a.geojson", b"{")]:
            with self.subTest(name=name), self.assertRaises(source.SourceError):
                source.check_body(name, body, "")

    def test_concessions_come_from_the_map_page(self):
        self.assertEqual([{"id": "a"}], source.concessions('<script>const CONC = [{"id": "a"}];</script>'))
        for page in ["<html></html>", "const CONC = {bad", "const CONC = []"]:
            with self.subTest(page=page), self.assertRaises(source.SourceError):
                source.concessions(page)


if __name__ == "__main__":
    unittest.main()
