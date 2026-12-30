"""Synthetic fleet ingestion tests. No official download or live cache needed."""

import tempfile
import unittest
from io import BytesIO
from pathlib import Path
from unittest.mock import patch
from zipfile import BadZipFile, ZipFile

from fleet import (
    catalog,
    city_name,
    discover,
    fetch,
    index_cities,
    month_range,
    parse_sheet,
    prepare,
    reconcile,
    resolve,
    sheet_rows,
    state_code,
)

from release import exclusive


class GeographyTest(unittest.TestCase):
    def test_names_are_qualified_by_state(self):
        self.assertEqual("MT", state_code("mato  grosso "))
        self.assertEqual("5107925", resolve("MT", " Sorriso "))
        self.assertEqual("5300108", resolve("DF", "Brasilia"))
        self.assertEqual("4317103", resolve("RS", "Santana do Livramento"))
        self.assertEqual("1100122", resolve("RO", "ji-paraná"))
        self.assertEqual("São Paulo", city_name("3550308"))
        self.assertEqual("Serra da Saudade", city_name("3166600"))
        self.assertEqual("2513653", resolve("PB", "SANTAREM"))
        self.assertNotEqual(resolve("PA", "Santarém"), resolve("PB", "Santarém"))
        self.assertIsNone(resolve("SP", "MUNICIPIO NAO INFORMADO"))
        with self.assertRaises(ValueError):
            resolve("MG", "CIDADE INEXISTENTE")

    def test_codes_are_text_and_ambiguous_names_are_rejected(self):
        one = {"0100001": {"n": "ABC-DEF", "u": "RO"}}
        self.assertEqual("0100001", index_cities(one)[("RO", "ABCDEF")])
        with self.assertRaisesRegex(ValueError, "ambiguous"):
            index_cities({**one, "0100002": {"n": "ABC DEF", "u": "RO"}})


# Synthetic rows. The state and city books use slightly different labels.
TYPES = [
    "AUTOMOVEL",
    "BONDE",
    "CAMINHAO",
    "CAMINHAO TRATOR",
    "CAMINHONETE",
    "CAMIONETA",
    "CHASSI PLATAF",
    "CICLOMOTOR",
    "MICRO-ONIBUS",
    "MOTOCICLETA",
    "MOTONETA",
    "ONIBUS",
    "QUADRICICLO",
    "REBOQUE",
    "SEMI-REBOQUE",
    "SIDE-CAR",
    "OUTROS",
    "TRATOR ESTEI",
    "TRATOR RODAS",
    "TRICICLO",
    "UTILITARIO",
]
HEADER = ["MUNICIPIO", "TOTAL", "UF", *TYPES]
TITLE = [
    "Frota de veículos, por tipo e com placa, segundo os Municípios da Federação - OUTUBRO/2026"
]
CITY = ["SORRISO", "5", "MT", "4", *(["0"] * 15), "1", "0", "0", "0", "0"]


def city_book(*rows):
    return parse_sheet([TITLE, ["5"], HEADER, HEADER, *rows], "city", "2026-10")


class WorkbookTest(unittest.TestCase):
    def test_shared_strings_blank_cells_named_sheet_and_corrupt_archive(self):
        buffer = BytesIO()
        with ZipFile(buffer, "w") as z:
            z.writestr("xl/sharedStrings.xml", "<sst><si><t>Nome</t></si></sst>")
            z.writestr(
                "xl/worksheets/sheet4.xml",
                '<worksheet><row><c r="A1" t="s"><v>0</v></c><c r="C1"><v>8</v></c></row></worksheet>',
            )
        self.assertEqual([["Nome", "", "8"]], list(sheet_rows(buffer.getvalue())))
        with self.assertRaises(BadZipFile):
            list(sheet_rows(buffer.getvalue()[:-30]))

    def test_uses_header_labels_and_excludes_total_and_repeated_header(self):
        cities, total = city_book(CITY)
        self.assertEqual(5, total)
        self.assertEqual({"5107925"}, set(cities))
        self.assertEqual(4, cities["5107925"]["Automóvel"])
        self.assertEqual(1, cities["5107925"]["Outros"])

    def test_state_region_and_percentage_footer_are_not_detail(self):
        title = [
            "Frota de veículos, por tipo e com placa, segundo as Grandes Regiões e Unidades da Federação - OUT / 2026"
        ]
        header = ["Grandes Regiões e\nUnidades da Federação", "TOTAL", *TYPES]
        counts = ["5", *CITY[3:]]
        rows = [
            title,
            header,
            ["Brasil", *counts],
            ["Centro-Oeste", *counts],
            ["Mato Grosso ", *counts],
            ["Tabela 2 - Percentagem de veículos"],
            ["Brasil %"],
        ]
        states, _ = parse_sheet(rows, "state", "2026-10")
        self.assertEqual({"MT", "BR"}, set(states))
        with self.assertRaisesRegex(ValueError, "month"):
            parse_sheet(rows, "state", "2025-10")

    def test_changed_header_duplicate_key_negative_quantity_and_truncation(self):
        with self.assertRaises(ValueError):
            parse_sheet([TITLE, ["5"], [*HEADER[:-1], "NOVA"], CITY], "city", "2026-10")
        with self.assertRaisesRegex(ValueError, "duplicate"):
            city_book(CITY, CITY)
        for row in (
            CITY[:-1],
            [*CITY[:3], "-1", *CITY[4:]],
            [*CITY[:3], "4.1", *CITY[4:]],
            [*CITY[:3], "8", *CITY[4:]],
        ):
            with self.subTest(row=row), self.assertRaises(ValueError):
                city_book(row)

    def test_all_ufs_match_each_type_and_keep_official_residual_separate(self):
        cities, total = city_book(CITY)
        states = {"MT": cities["5107925"], "BR": cities["5107925"]}
        self.assertEqual(5, reconcile(cities, states, total, {"MT"})["MT"]["total"])
        with self.assertRaises(ValueError):
            reconcile(cities, states, total, {"MT", "SP"})
        with self.assertRaises(ValueError):
            reconcile(cities, states, 10, {"MT"})
        states["MT"] = {**states["MT"], "Outros": 2, "Automóvel": 3}
        with self.assertRaises(ValueError):
            reconcile(cities, states, total, {"MT"})
        residuals, total = city_book(["MUNICIPIO NAO INFORMADO", "5", "SP", *CITY[3:]])
        states["SP"] = states.pop("BR")
        states["BR"] = states["SP"]
        del states["MT"]
        places = reconcile(residuals, states, total, {"SP"})
        self.assertEqual({"SP", "BR"}, set(places))
        self.assertEqual(5, places["SP"]["unassigned"])
        self.assertEqual(5, places["BR"]["unassigned"])


ANNUAL = """<p><b>Frota Nacional (<i>Março</i> de 2026)</b></p>
<p>01 - <a href="/transportes/uf.xlsx/@@download/file">Frota por UF e Tipo de Veículo</a>
02 - <a href="https://www.gov.br/transportes/c.xlsx">Frota por Município e Tipo</a></p>
<p>Quantidade de Veículos por Município (Março de 2026)</p>
<p>03 - <a href="/transportes/conf.xlsx">Quantidade de Veículos por UF Município e Combustível</a></p>"""


class CatalogTest(unittest.TestCase):
    def test_nested_headings_exact_labels_and_year_boundary(self):
        links = discover(ANNUAL)
        self.assertEqual({"2026-03"}, set(links))
        self.assertEqual({"state", "city", "fuel"}, set(links["2026-03"]))
        self.assertEqual(
            "https://www.gov.br/transportes/c.xlsx", links["2026-03"]["city"]
        )
        self.assertEqual(["2025-12", "2026-01"], month_range("2026-01", 2))

    def test_refuses_bad_links_duplicate_resources_and_incomplete_html(self):
        for html in (
            ANNUAL.replace("www.gov.br", "example.org"),
            ANNUAL + ANNUAL,
            "not a catalog",
        ):
            with self.assertRaises(ValueError):
                discover(html)
        with self.assertRaises(ValueError):
            fetch("https://www.gov.br@example.org/transportes/f.xlsx")

    def test_network_failure_and_invalid_response_preserve_offline_catalog(self):
        with tempfile.TemporaryDirectory() as folder:
            cache = Path(folder)
            with patch("fleet.fetch", return_value=ANNUAL.encode()):
                expected = catalog(cache, 2026)
            with (
                patch("fleet.fetch", side_effect=OSError("offline")),
                self.assertRaises(OSError),
            ):
                catalog(cache, 2026)
            with (
                patch("fleet.fetch", return_value=b"unexpected"),
                self.assertRaises(ValueError),
            ):
                catalog(cache, 2026)
            self.assertEqual(expected, catalog(cache, 2026, offline=True))


class PreparationTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.cache = Path(temp.name)
        self.output = self.cache / "fleet.json"
        self.output.write_bytes(b"previous")
        self.sources = discover(ANNUAL)

    def test_failure_missing_month_and_concurrent_run_cannot_replace_output(self):
        with patch("fleet.catalog", return_value=self.sources):
            with self.assertRaisesRegex(ValueError, "unavailable"):
                prepare("2026-04", 1, self.cache, self.output)
            with (
                patch("fleet.fetch", side_effect=OSError("offline")),
                self.assertRaises(OSError),
            ):
                prepare("2026-03", 1, self.cache, self.output)
            with exclusive(self.cache), self.assertRaises(BlockingIOError):
                prepare("2026-03", 1, self.cache, self.output)
            self.assertEqual(b"previous", self.output.read_bytes())

    def test_reimport_replacement_correction_and_failed_refresh(self):
        # This synthetic pair is intentionally unrelated to the national catalog.
        def mock_pair(raw, period):
            n = int(raw["city"])
            return {
                "BR": {"total": n, "unassigned": 0},
                "MT": {"total": n, "unassigned": 0},
            }

        with (
            patch("fleet.catalog", return_value=self.sources),
            patch("fleet.read_pair", side_effect=mock_pair),
            patch("fleet.fetch", return_value=b"1") as download,
        ):
            first = prepare("2026-03", 1, self.cache, self.output)
            repeated = prepare("2026-03", 1, self.cache, self.output, offline=True)
            self.assertEqual(first, repeated)
            self.assertEqual(download.call_count, 2)
            download.return_value = b"2"
            correction = prepare(
                "2026-03", 1, self.cache, self.output, refresh=["2026-03"]
            )
            self.assertEqual(2, correction["places"]["BR"]["total"])
            self.assertNotEqual(
                first["sources"][0]["sha256"], correction["sources"][0]["sha256"]
            )
            previous = self.output.read_bytes()
            download.return_value = b"truncated"
            with self.assertRaises(ValueError):
                prepare("2026-03", 1, self.cache, self.output, refresh=["2026-03"])
            self.assertEqual(previous, self.output.read_bytes())
            self.assertEqual(
                correction, prepare("2026-03", 1, self.cache, self.output, offline=True)
            )

    def test_missing_historical_month_is_a_gap_and_known_data_never_disappears(self):
        area = {"BR": {"total": 3, "unassigned": 0}}
        with (
            patch("fleet.catalog", return_value=self.sources),
            patch("fleet.read_pair", return_value=area),
            patch("fleet.fetch", return_value=b"3"),
        ):
            result = prepare("2026-03", 2, self.cache, self.output)
            self.assertEqual([None, 3], result["places"]["BR"]["history"])
            self.sources["2026-02"] = self.sources["2026-03"]
            result = prepare("2026-03", 2, self.cache, self.output)
            self.assertEqual([3, 3], result["places"]["BR"]["history"])
            del self.sources["2026-02"]
            with self.assertRaisesRegex(ValueError, "unavailable"):
                prepare("2026-03", 2, self.cache, self.output)

    def test_local_files_also_prepare_the_offline_cache_and_reject_corruption(self):
        local = self.cache / "inputs"
        local.mkdir()
        (local / "2026.html").write_text(ANNUAL, encoding="utf-8")
        (local / "2026-03-city.xlsx").write_bytes(b"synthetic city")
        (local / "2026-03-state.xlsx").write_bytes(b"synthetic state")
        with patch(
            "fleet.read_pair", return_value={"BR": {"total": 3, "unassigned": 0}}
        ):
            expected = prepare("2026-03", 1, self.cache, self.output, local=local)
            self.assertEqual(
                expected, prepare("2026-03", 1, self.cache, self.output, offline=True)
            )
            next(self.cache.glob("*.xlsx")).write_bytes(b"truncated")
            with self.assertRaisesRegex(ValueError, "digest mismatch"):
                prepare("2026-03", 1, self.cache, self.output, offline=True)
