import concurrent.futures
import datetime as dt
import http.server
from pathlib import Path
import sys
import tempfile
import threading
import unittest
import urllib.request

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import road_cost_refresh as refresh
import road_cost_sources as source

DAY = dt.date(2026, 12, 29)
ROW = {"file": "tariffs/example.html", "url": "https://www.gov.br/antt/example",
       "max_bytes": 128, "contains": "<table"}


class DailyTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.cache = Path(tmp.name)
        self.requests = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_GET(handler):
                self.requests.append(handler.path)
                if handler.path == "/redirect":
                    handler.send_response(302)
                    handler.send_header("Location", "/fresh")
                elif handler.path == "/offline":
                    handler.send_response(503)
                else:
                    handler.send_response(200)
                handler.end_headers()
                handler.wfile.write(b"<html>broken</html>" if handler.path == "/bad" else b"<table>test</table>")

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.addCleanup(self.server.server_close)
        thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(thread.join)
        self.addCleanup(self.server.shutdown)

    def reader(self, path):
        def open_local(request, timeout):
            url = f"http://127.0.0.1:{self.server.server_port}/{path}"
            return source.single_request(urllib.request.Request(url), timeout)
        return open_local

    def acquire(self, path, day=DAY):
        return source.daily(ROW, day, self.cache, self.reader(path))

    def test_same_day_reuses_validated_bytes_only(self):
        expected = self.acquire("fresh")
        self.assertEqual(expected, b"<table>test</table>")
        self.assertEqual(expected, self.acquire("fresh"))
        self.assertEqual(expected, self.acquire("fresh", DAY + dt.timedelta(days=1)))
        self.assertEqual(["/fresh", "/fresh"], self.requests)

    def test_broken_page_outage_or_redirect_is_not_a_change_or_a_retry(self):
        for n, path in enumerate(("bad", "offline", "redirect")):
            for _ in range(2):
                with self.subTest(path=path), self.assertRaises(source.SourceError):
                    self.acquire(path, DAY + dt.timedelta(days=n))
        self.assertEqual(["/bad", "/offline", "/redirect"], self.requests)

    def test_concurrent_checks_only_contact_the_source_once(self):
        def read(_):
            try:
                return self.acquire("fresh")
            except source.SourceError:
                return None

        with concurrent.futures.ThreadPoolExecutor(5) as pool:
            results = list(pool.map(read, range(10)))
        self.assertIn(b"<table>test</table>", results)
        self.assertEqual(["/fresh"], self.requests)

    def test_bad_cache_cannot_be_reused_or_downloaded_again(self):
        self.acquire("fresh")
        next(self.cache.rglob("body")).write_bytes(b"<table>other</table>")
        with self.assertRaises(source.SourceError):
            self.acquire("fresh")
        self.assertEqual(1, len(self.requests))


class EditionTests(unittest.TestCase):
    def test_freight_index_sees_a_new_act_without_a_change_to_the_pinned_page(self):
        published = "Portaria SUROC 22/2026"
        body = "Pisos mínimos de frete <a>Portaria SUROC nº 22, de 28 de setembro de 2026</a>"
        self.assertEqual(published, refresh.latest_act(body, DAY))
        self.assertEqual("Portaria SUROC 1/2027", refresh.latest_act(
            body + '<a>Portaria <b>SUROC</b> n&ordm; 1/2027</a>', dt.date(2027, 1, 2)))
        for invalid in ["erro", "PORTARIA SUROC 22/2026", "pisos mínimos de frete PORTARIA SUROC 22"]:
            with self.assertRaises(source.SourceError):
                refresh.latest_act(invalid, DAY)

    def test_a_later_or_malformed_index_is_not_an_immediate_change(self):
        for text in ["Portaria SUROC Nº 0/2026", "Portaria SUROC 1/2099",
                     "Portaria SUROC 2, de 31 de fevereiro de 2026"]:
            with self.subTest(text=text), self.assertRaises(source.SourceError):
                refresh.latest_act("Piso mínimo de frete " + text, DAY)

    def test_freight_act_rejects_number_prefix_or_another_year(self):
        for identity in ("220/2026", "22/2025"):
            with self.subTest(identity=identity), self.assertRaises(source.SourceError):
                refresh.validate_act("Portaria SUROC Nº " + identity, "Portaria SUROC 22/2026", DAY)

    def test_published_announcement_survives_if_csv_has_no_next_month(self):
        january = {"month": "2027-01", "name": "Verde", "surcharge_e4": 0}
        published = {"month": "2026-12", "name": "Verde", "surcharge_e4": 0}
        self.assertEqual(january, refresh.next_flag([published, january], [published]))
        self.assertIsNone(refresh.next_flag([published, january], [january]))
        with self.assertRaises(source.SourceError):
            refresh.next_flag([published, january], [published, dict(january, name="Amarela", surcharge_e4=189)])

    def test_bad_month_and_absent_current_flag_are_refused(self):
        with tempfile.TemporaryDirectory() as folder:
            raw = Path(folder)
            for body in ("bad", "2027-01-01;Verde", "2026-12-01;\n", "2026-12-01;Verde\nx;2026-12-02;Verde"):
                (raw / "aneel_flags.csv").write_text("g;m;NomBandeiraAcionada\nx;" + body)
                with self.subTest(body=body), self.assertRaises(source.SourceError):
                    refresh.check_flags("unused", raw, [], DAY)

    def test_truncated_publication_stops_staging(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder)
            refresh.write(path / "manifest.json", {"format": "abastevo.road-costs-manifest-v1",
                                                   "files": {"road-graph.bin": refresh.fingerprint(b"ok")}})
            (path / "road-graph.bin").write_bytes(b"ok")
            with self.assertRaises(source.SourceError):
                refresh.verify(path)

    def test_equal_new_price_new_date_and_backwards_page(self):
        old = [{"price_date": "2026-12-01", "car": 100}]
        current = {"date": "2026-12-01", "uniform": {"car": 100}, "by_number": {}}
        self.assertFalse(refresh.tariff_changed(old, current, DAY))
        self.assertTrue(refresh.tariff_changed(old, dict(current, uniform={"car": 200}), DAY))
        self.assertTrue(refresh.tariff_changed(old, dict(current, date="2026-12-02"), DAY))
        for bad in [dict(current, date="2026-11-30"), dict(current, date="2026-12-30"),
                    dict(current, uniform=None), dict(current, uniform={"car": None})]:
            with self.assertRaises(source.SourceError):
                refresh.tariff_changed(old, bad, DAY)

    def test_current_or_reviewed_next_flag_is_not_new(self):
        december = {"month": "2026-12", "name": "Verde", "surcharge_e4": 0}
        january = dict(december, month="2027-01")
        self.assertFalse(refresh.flag_changed(december, [december, january], DAY))
        self.assertFalse(refresh.flag_changed(january, [december, january], DAY))
        self.assertTrue(refresh.flag_changed(january, [december], DAY))
        self.assertTrue(refresh.flag_changed(dict(january, name="Amarela", surcharge_e4=189),
                                             [december, january], DAY))
        with self.assertRaises(source.SourceError):
            refresh.flag_changed(dict(january, month="2027-02"), [december], DAY)

    def test_lost_ids_or_lost_official_prices_are_not_offset_by_new_ids(self):
        old = [{"id": str(i), "price_source": "ANTT"} for i in range(5)]
        keep = old[:4]
        refresh.guard_tolls(old, keep)
        for bad in [keep[:3], keep[:3] + [{"id": "new", "price_source": "ANTT"}],
                    keep + keep, [dict(row, price_source="OSM") for row in old]]:
            with self.assertRaises(source.SourceError):
                refresh.guard_tolls(old, bad)

    def test_published_snapshot_is_intact_and_has_every_source(self):
        manifest = refresh.verify(refresh.SNAPSHOT)
        self.assertIn("energy.json", manifest["files"])
        for row in source.load_table():
            if refresh.watched(row["file"]):
                self.assertIn(row["file"], manifest["inputs"])


if __name__ == "__main__":
    unittest.main()
