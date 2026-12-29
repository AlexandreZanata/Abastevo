"""Offline discovery never grants operational authority."""

import unittest

import sources


class SourceIndexTests(unittest.TestCase):
    def test_specific_constitutional_dockets(self):
        prefix = "https://portal.stf.jus.br/processos/detalhe.asp?incidente="
        for suffix in ("7761308", "7773512"):
            self.assertEqual(sources.publisher(prefix + suffix), "portal.stf.jus.br")
        for suffix in ("1", "7761308&incidente=1", "7761308#fragment", "7773512%20"):
            with self.assertRaises(ValueError):
                sources.publisher(prefix + suffix)

    def test_canonical_references(self):
        result = sources.index()
        self.assertEqual(result, sources.index())
        self.assertFalse(result["network_authorized"])
        self.assertEqual(result["review_date"], "2026-12-28")
        rows = result["sources"]
        urls = [r["url"] for r in rows]
        self.assertEqual(urls, sorted(set(urls)))
        self.assertGreaterEqual(len(rows), 124)
        self.assertIn(
            "https://www.gov.br/nfse/pt-br/mei-e-demais-empresas/codigos-de-tributacao-nacional-nbs",
            urls,
        )
        self.assertEqual(sum("sha256" in r for r in rows), 5)
        for row in rows:
            self.assertTrue(row["references"])
            self.assertTrue(row["url"].startswith("https://" + row["host"] + "/"))
            for ref in row["references"]:
                self.assertIn("docs/enterprise/", ref["file"])
                self.assertGreater(ref["line"], 0)
                self.assertTrue(ref["label"])
        self.assertIn("https://cff.svrs.rs.gov.br/api/v1/consultas/classTrib", urls)
        self.assertEqual(
            sum(r["host"] == "homologacao.sefaz.mt.gov.br" for r in rows), 8
        )
        self.assertTrue(any(r["host"] == "portal.stf.jus.br" for r in rows))

    def test_unreviewed_or_private_locations_are_rejected(self):
        for url in (
            "http://www.gov.br/file",
            "https://user@www.gov.br/test",
            "https://www.gov.br:443/test",
            "https://www.gov.br.example.com/test",
            "https://other.gov.br/test",
            "https://www.gov.br/\nfile",
            "https://www.gov.br/a?token=synthetic",
        ):
            with self.subTest(url=url), self.assertRaises(ValueError):
                sources.publisher(url)
