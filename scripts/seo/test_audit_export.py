"""Integration tests for the offline sitemap audit (no network)."""
import tempfile
import unittest
from pathlib import Path

if __package__:
    from .audit_export import audit
else:
    from audit_export import audit


ORIGIN = "https://abastevo.com.br"


def page(route, lang, alternate):
    return f"""<!doctype html><html lang="{lang}"><head>
    <title>Price guide {lang}</title>
    <meta name="description" content="Public guide {lang}">
    <link rel="canonical" href="{ORIGIN}{route}">
    <meta name="viewport" content="width=device-width,initial-scale=1">
    <link rel="alternate" hreflang="pt-BR" href="{ORIGIN}/">
    <link rel="alternate" hreflang="en" href="{ORIGIN}{alternate}">
    <link rel="alternate" hreflang="x-default" href="{ORIGIN}/">
    </head><body><h1>Prices</h1><img alt="" src="/logo.svg"></body></html>"""


class AuditTest(unittest.TestCase):
    def setUp(self):
        box = tempfile.TemporaryDirectory()
        self.addCleanup(box.cleanup)
        self.root = Path(box.name)
        (self.root / "en").mkdir()
        (self.root / "index.html").write_text(page("/", "pt-BR", "/en/"))
        (self.root / "en/index.html").write_text(page("/en/", "en", "/en/"))
        self.map("/", "/en/")

    def map(self, *routes):
        urls = "".join(f"<url><loc>{ORIGIN}{path}</loc></url>" for path in routes)
        (self.root / "sitemap.xml").write_text(f"<urlset>{urls}</urlset>")

    def test_consistent(self):
        result = audit(self.root)
        self.assertEqual(result["pages"], 2)
        self.assertEqual(result["failures"], {})

    def test_catches_wrong_language_hidden_page_and_broken_alternates(self):
        bad = page("/", "es", "/absent/").replace("<head>", '<head><meta name="robots" content="noindex">')
        (self.root / "en/index.html").write_text(bad.replace('alt=""', ''))
        failures = audit(self.root)["failures"]
        for reason in ["language", "canonical", "indexability", "alt", "alternates"]:
            self.assertIn(reason, failures)

    def test_duplicate_missing_and_private_pages(self):
        self.map("/", "/", "/missing/", "/empresas/", "/admin/")
        result = audit(self.root)
        self.assertEqual(result["failures"]["private"], 2)
        self.assertEqual(result["failures"]["duplicate"], 1)
        self.assertEqual(result["failures"]["missing"], 1)

    def test_distinguish_svg_title_from_head_and_detect_broken_json(self):
        source = page("/", "pt-BR", "/en/").replace(
            "</body>", '<svg><title>Logo</title></svg><script type="application/ld+json">{</script></body>')
        (self.root / "index.html").write_text(source)
        self.assertEqual(audit(self.root)["failures"], {"json_ld": 1})

    def test_repeated_metadata_is_detected_across_locales(self):
        copy = page("/en/", "en", "/en/").replace("guide en", "guide pt-BR")
        (self.root / "en/index.html").write_text(copy)
        result = audit(self.root)
        self.assertEqual(result["repeated_titles"], 1)
        self.assertEqual(result["repeated_descriptions"], 1)

    def test_nested_sitemap(self):
        (self.root / "sitemaps").mkdir()
        (self.root / "sitemap.xml").rename(self.root / "sitemaps/pt.xml")
        (self.root / "sitemap.xml").write_text(
            f"<sitemapindex><sitemap><loc>{ORIGIN}/sitemaps/pt.xml</loc></sitemap></sitemapindex>")
        self.assertEqual(audit(self.root)["pages"], 2)

    def test_untrusted_origins_queries_traversal_and_outside_symlinks(self):
        self.map("/../", "/en/?id=a", "/%2e%2e/", "/outside/")
        (self.root / "outside").symlink_to(self.root.parent, target_is_directory=True)
        self.assertEqual(audit(self.root)["failures"]["unsafe"], 4)
        (self.root / "sitemap.xml").write_text(
            '<urlset><url><loc>https://other.test/</loc></url></urlset>')
        self.assertEqual(audit(self.root)["failures"]["unsafe"], 1)
