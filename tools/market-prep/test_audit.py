"""Synthetic controls for the offline comparison with built pages."""

import unittest

from audit import compare_page, source_totals

PAGE = """
<dt>veículos registrados</dt><dd>1.001<small>outubro de 2026</small></dd>
<tr data-row><th scope="row">setembro de 2026</th><td data-label="Veículos registrados">Sem dados</td></tr>
<tr data-row><th scope="row">outubro de 2026</th><td data-label="Veículos registrados">1.001</td></tr>
<tr data-row><th scope="row">Ônibus</th><td data-label="Veículos">1.001</td></tr>
<tr data-row><th scope="row"><span class="market-rank">1.</span> X &amp; Y</th><td data-label="Veículos">983</td></tr>
"""
PLACE = {
    "id": "BR",
    "total": 1001,
    "month": "2026-10",
    "history": {"2026-09": None, "2026-10": 1001},
    "types": [{"name": "Ônibus", "count": 1001}],
    "brands": {"top": [{"name": "X & Y", "count": 983}]},
    "models": {"top": []},
}


class AuditTest(unittest.TestCase):
    def test_detects_bad_displayed_number_month_and_label(self):
        self.assertEqual(1001, compare_page(PAGE, PLACE))
        for token in (
            "outubro de 2026",
            "1.001",
            "setembro",
            "Sem dados",
            "Ônibus",
            "X &amp; Y",
            "983",
        ):
            with self.subTest(token=token), self.assertRaises(ValueError):
                compare_page(PAGE.replace(token, "0", 1), PLACE)

    def test_read_total_directly_with_reordered_columns_and_no_double_counting(self):
        header = ["MUNICIPIO", "UF", "TOTAL"]
        cities = [
            ["Title"],
            ["7"],
            header,
            header,
            ["SORRISO", "MT", "3"],
            ["MUNICIPIO NAO INFORMADO", "SP", "4"],
        ]
        self.assertEqual({"5107925": 3}, source_totals(cities, "city"))
        states = [
            ["TOTAL", "Grandes Regiões e\nUnidades da Federação"],
            ["7", "Brasil"],
            ["3", "Centro-Oeste"],
            ["3", "Mato Grosso "],
            ["Tabela 2"],
        ]
        self.assertEqual({"BR": 7, "MT": 3}, source_totals(states, "state"))
