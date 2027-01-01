"""Synthetic examples only. No network access or release artifacts in these tests."""

import hashlib
import io
import json
import unittest
import zipfile
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

import models

MONTH = "2026-10"
HEADER = "UF;Município;Marca Modelo;Ano Fabricação Veículo CRV;Qtd. Veículos\r\n"
MEMBER = "I_Frota_por_UF_Municipio_Marca_e_Modelo_Ano_Outubro_2026.TXT"


def archive(rows, name=MEMBER, header=HEADER):
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, "w", zipfile.ZIP_DEFLATED) as z:
        z.writestr(name, header + "".join(r + "\r\n" for r in rows))
    stream.seek(0)
    return stream


class RankingTests(unittest.TestCase):
    def test_sum_years_and_keep_versions_imports_and_compound_names(self):
        data = archive(
            [
                "MATO GROSSO;SORRISO;VW/GOL 1.0;2010; 7.0",
                "MATO GROSSO;SORRISO;VW/GOL 1.0;2011; 1.0",
                "MATO GROSSO;SORRISO;VW/GOL 1.0 GIV;2011; 5.0",
                "MATO GROSSO;SORRISO;IMP/VW GOLF GL;1995; 2.0",
                "MATO GROSSO;SORRISO;HARLEY DAVIDSON/FXCWC;2009; 5.0",
                "MATO GROSSO;SORRISO;SR/RANDON SR CA;Sem Informação; 2.0",
                "MATO GROSSO;SORRISO;Sem Informação;Sem Informação; 3.0",
                "MATO GROSSO;SORRISO;FORD WITHOUT DELIMITER;2013; 7.0",
                "Sem Informação;Sem Informação;VW/GOL 1.0;2010; 2.0",
            ]
        )
        places, residuals, rows = models.aggregate(data, MONTH)
        self.assertEqual(rows, 9)
        self.assertEqual(residuals, {"Sem Informação": 2})
        self.assertEqual(places["BR"], places["MT"])
        self.assertEqual(places["BR"], places["5107925"])
        br = places["BR"]
        self.assertEqual(br["total"], 32)
        self.assertEqual(br["brands"], [["Volkswagen", 15], ["Harley-Davidson", 5]])
        self.assertEqual(br["unknownBrands"], 12)
        self.assertEqual(br["unknownModels"], 3)
        self.assertEqual(br["models"][0], ["VW/GOL 1.0", 8])
        self.assertEqual(
            br["models"][2:4], [["HARLEY DAVIDSON/FXCWC", 5], ["VW/GOL 1.0 GIV", 5]]
        )
        self.assertIn(["IMP/VW GOLF GL", 2], br["models"])

    def test_state_aggregates_the_eleventh_model_before_truncation(self):
        rows = []
        for prefix, city in [("A", "SORRISO"), ("B", "SINOP")]:
            rows.extend(f"MT;{city};VW/{prefix}{i};2009;5" for i in range(10))
            rows.append(f"MT;{city};VW/COMMON;2010;4")
        places, _, _ = models.aggregate(archive(rows), MONTH)
        self.assertNotIn(["VW/COMMON", 4], places["5107925"]["models"])
        self.assertEqual(places["MT"]["models"][0], ["VW/COMMON", 8])
        self.assertEqual(places["BR"]["models"][0], ["VW/COMMON", 8])

    def test_detect_order_and_separator(self):
        header = "Município,Marca Modelo,UF,Qtd. Veículos,Ano Fabricação Veículo CRV\n"
        data = archive(["SORRISO,VW/GOL,MT,2.0,2001"], header=header)
        self.assertEqual(models.aggregate(data, MONTH)[0]["BR"]["total"], 2)

    def test_reject_unknown_geography_dates_duplicates_bad_schema_and_truncation(self):
        valid = "MT;SORRISO;VW/GOL;2000;1.0"
        for data in (
            archive([valid, valid]),
            archive([valid, valid.replace("SORRISO", "TOTAL")]),
            archive([valid.replace("2000", "190a")]),
            archive([valid.replace("1.0", "-1")]),
            archive([valid.replace("1.0", "1.3")]),
            archive([valid.replace("1.0", "")]),
            archive([valid.replace("1.0", "1.0;5")]),
            archive([valid], "../" + MEMBER),
            archive([valid], MEMBER.replace("2026", "2025")),
            archive([valid], header=HEADER.replace("Marca Modelo", "Ano Modelo")),
            archive([valid], header=HEADER.replace("Marca Modelo", "Município")),
            io.BytesIO(archive([valid]).getvalue()[:-12]),
        ):
            with self.assertRaises((ValueError, zipfile.BadZipFile)):
                models.aggregate(data, MONTH)

    def test_independent_control_counts_include_residuals_and_fail_closed(self):
        keys = ["UF", "Município", "Combustível Veículo", "Qtd. Veículos"]
        rows = [
            ["MT", "SORRISO", "A", "2"],
            ["MT", "SORRISO", "B", "1"],
            ["Sem Informação", "Sem Informação", "C", "9"],
        ]
        places = {"5107925": {"total": 3}, "MT": {"total": 3}, "BR": {"total": 3}}
        models.crosscheck([keys] + rows, places, {"Sem Informação": 9})
        for bad in (rows[:-1], rows + [rows[-1]], rows[1:]):
            with self.assertRaises(ValueError):
                models.crosscheck([keys] + bad, places, {"Sem Informação": 9})

    def test_group_changes_cannot_hide_a_duplicate_city_block(self):
        rows = [
            "MT;SORRISO;VW/GOL;2022;1.0",
            "MT;SINOP;FORD/KA;2015;2.0",
            "MT;SORRISO;FORD/KA;2015;2.0",
        ]
        with self.assertRaisesRegex(ValueError, "duplicate municipality"):
            models.aggregate(archive(rows), MONTH)

    def test_invalid_city_group_and_malformed_header_fail_explicitly(self):
        for line in ("", "MT"):
            with self.assertRaises(ValueError):
                models.aggregate(archive([line]), MONTH)
        with self.assertRaises(ValueError):
            models.aggregate(archive([], header="changed schema\n"), MONTH)


class AcquisitionTests(unittest.TestCase):
    def test_ckan_uses_package_month_filename_size_and_license(self):
        resource = {
            "url": "https://dados.transportes.gov.br/dataset/12686da0-3d71-4499-b432-d270f785c907/"
            "resource/453f37c0-f01a-4193-b7ac-7b0c38901be7/download/"
            "i_frota_por_uf_municipio_marca_e_modelo_ano_outubro_2026.zip",
            "id": "453f37c0-f01a-4193-b7ac-7b0c38901be7",
            "size": 120,
            "name": "...",
            "format": "ZIP",
        }

        def catalog(entries, license_id="other-pd"):
            return json.dumps(
                {
                    "result": {
                        "resources": entries,
                        "license_id": license_id,
                        "id": models.PACKAGE,
                    },
                    "success": True,
                }
            ).encode()

        self.assertEqual(models.resources(catalog([resource]))[MONTH]["size"], 120)
        html = f'Outra (Domínio Público)<a href="{resource["url"]}">file</a>'.encode()
        self.assertEqual(models.resources(html, html=True)[MONTH]["id"], resource["id"])
        for data in (
            catalog([resource, resource]),
            catalog([resource], "unknown"),
            catalog([resource | {"id": "other"}]),
            catalog(
                [resource | {"url": resource["url"].replace("gov.br", "example.org")}]
            ),
        ):
            with self.assertRaises(ValueError):
                models.resources(data)
        for bad in (None, 7, {}, []):
            with self.assertRaises(TypeError):
                models.resources(catalog([resource | {"url": bad}]))

    def test_offline_repeat_is_verified_and_network_failure_preserves_cache(self):
        with TemporaryDirectory() as tmp:
            cache = Path(tmp)
            url = "https://dados.transportes.gov.br/dataset/test"
            resource = {"url": url, "size": 3}
            with patch.object(
                models, "download", side_effect=lambda u, f, n: f.write(b"old")
            ):
                path = models.obtain(cache, MONTH, resource)
            self.assertEqual(models.digest(path), hashlib.sha256(b"old").hexdigest())
            with patch.object(models, "download", side_effect=OSError("offline")):
                self.assertEqual(models.obtain(cache, MONTH, resource), path)
                with self.assertRaises(OSError):
                    models.obtain(cache, MONTH, resource, refresh=True)
            with patch.object(
                models, "download", side_effect=lambda u, f, n: f.write(b"new")
            ):
                corrected = models.obtain(cache, MONTH, resource, refresh=True)
            self.assertNotEqual(corrected, path)
            self.assertEqual(path.read_bytes(), b"old")
            corrected.write_bytes(b"bad")
            with self.assertRaises(ValueError):
                models.obtain(cache, MONTH, resource, offline=True)

    def test_legacy_rar_mislabeled_as_zip_is_skipped(self):
        url = (
            "https://dados.transportes.gov.br/dataset/12686da0-3d71-4499-b432-d270f785c907/"
            "resource/453f37c0-f01a-4193-b7ac-7b0c38901be7/download/"
            "i_frota_por_uf_municipio_marca_e_modelo_ano_outubro_2026.zip"
        )
        entry = {
            "id": "453f37c0-f01a-4193-b7ac-7b0c38901be7",
            "format": "ZIP",
            "url": url,
        }
        rar = entry | {"url": url.removesuffix(".zip") + ".rar"}
        data = {
            "success": True,
            "result": {
                "id": models.PACKAGE,
                "license_id": "other-pd",
                "resources": [rar, entry],
            },
        }
        self.assertEqual(list(models.resources(json.dumps(data).encode())), [MONTH])

    def test_cached_catalog_has_same_bound_as_live_response(self):
        with TemporaryDirectory() as tmp:
            cache = Path(tmp)
            with (cache / "catalog").open("wb") as f:
                f.truncate((4 << 20) + 1)
            with self.assertRaisesRegex(ValueError, "oversized"):
                models.discover(cache, offline=True)
