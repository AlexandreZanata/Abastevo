"""A review queue must not silently become an executable tax schedule."""

import hashlib
import unittest

import sources
import transition


class TransitionIndex(unittest.TestCase):
    def setUp(self):
        self.text = transition.CALENDAR.read_bytes().decode()
        self.catalog = sources.index()
        self.export = transition.build(self.text, self.catalog)
        self.events = {row["key"]: row for row in self.export["items"]}

    def test_integrity(self):
        self.assertEqual(transition.build(self.text, self.catalog), self.export)
        self.assertEqual(
            self.export["sha256"], hashlib.sha256(self.text.encode()).hexdigest()
        )
        self.assertEqual(self.export["review_date"], self.catalog["review_date"])
        self.assertFalse(self.export["network_authorized"])
        self.assertFalse(self.export["automatic_decisions"])
        self.assertIn("plenary", self.export["court_review"]["text"])
        self.assertEqual(len(self.events), len(self.export["items"]))
        self.assertEqual(len(self.events), 26)
        urls = {r["url"] for r in self.catalog["sources"]}
        lines = self.text.splitlines()
        for event in [*self.events.values(), self.export["court_review"]]:
            self.assertTrue(event["sources"] and set(event["sources"]) <= urls)
            self.assertIn(event["marker"], lines[event["line"] - 1])
            self.assertNotIn("rate", event)

    def test_same_day_distinct_questions(self):
        march = {
            r["key"]: r["category"]
            for r in self.events.values()
            if "2027-03-01" in r["dates"]
        }
        self.assertEqual(
            march,
            {
                "collection": "guidance",
                "prior-credits": "guidance",
                "later-scope": "schedule",
                "fuel-streams": "fuel",
            },
        )
        self.assertEqual(self.events["display"]["dates"], ["2027-01-01", "2027-02-28"])
        self.assertEqual(self.events["technical"]["dates"], [])
        self.assertEqual(
            self.events["credentials"]["dates"], ["2029-03-02", "2029-03-03"]
        )
        self.assertIn("adjustment module", self.events["adjustment"]["text"])
        self.assertEqual(self.events["adjustment"]["dates"], ["2027-04-16"])
        self.assertIn("No automatic offset", self.events["prior-credits"]["text"])
        self.assertIn("Technical CNPJ", self.events["registration"]["text"])
        self.assertIn("8/10", self.events["legacy-2030"]["text"])
        self.assertIn("9/10", self.events["legacy-2029"]["text"])
        self.assertIn("fifth day", self.events["cancel-service"]["text"])
        self.assertIn("30 minutes", self.events["cancel-retail"]["text"])
        self.assertIn("24 hours", self.events["cancel-goods"]["text"])
        self.assertIn("168-hour", self.events["substitution"]["text"])
        self.assertNotIn("168-hour", self.events["cancel-goods"]["text"])

    def test_unresolved_and_dated_findings(self):
        # The law and the guidance disagree on IS. Keep both dates in the case,
        # never as a boundary that a reader could take for a decision.
        selective = self.events["collection"]
        for text in ("Unresolved conflict", "2 Feb 2027", "1 Mar", "blocked"):
            self.assertIn(text, selective["text"])
        self.assertEqual(selective["dates"], ["2027-03-01"])
        self.assertTrue(any("l15588" in url for url in selective["sources"]))
        self.assertIn("5 Apr 2027", self.events["technical"]["text"])
        # An unopened note stays out of the calendar.
        self.assertNotIn("2026.013", self.text)
        status = (sources.DIRECTORY / "official-sources.md").read_text()
        row = next(v for v in status.splitlines() if v.startswith("| NT 2026.013 |"))
        self.assertIn("**UNCONFIRMED**", row)

    def test_review_required_on_drift(self):
        for old, new in [
            (
                "starts its IS chapter on 2 Feb 2027",
                "starts its IS chapter on 1 Mar 2027",
            ),
            ("**Unresolved conflict.** ", ""),
            ("1 Jan–28 Feb 2027", "1 Jan–27 Feb 2027"),
            ("No automatic offset", "Automatic offset"),
            ("**Guidance.** Begin CBS", "**Law.** Begin CBS"),
            ("**5 April 2027**", "**6 April 2027**"),
            ("**5 May 2027**", "**6 May 2027**"),
            (
                "| Ordinary NF-e cancellation",
                "| Extra | A | B |\n| Ordinary NF-e cancellation",
            ),
            ("| 1 Jan 2030 |", "| 1 Jan 2030 | Extra |"),
            (
                "**Documentary review as of 2026-12-28",
                "**Documentary review as of 2027-12-28",
            ),
        ]:
            with self.subTest(old=old), self.assertRaises(ValueError):
                transition.build(self.text.replace(old, new), self.catalog)
        with self.assertRaises(ValueError):
            transition.build(self.text, {**self.catalog, "sources": []})
