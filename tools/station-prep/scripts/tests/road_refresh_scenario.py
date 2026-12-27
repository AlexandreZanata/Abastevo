"""Two synthetic towns and all three edition checks. No external requests."""
import datetime as dt
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import road_cost_refresh as refresh

BINARY = Path(sys.argv[1])
DAY = dt.date(2026, 12, 29)
TARIFF = "tariffs/autopista-fluminense.html"


def freight():
    cargo = ["Granel sólido", "Granel líquido", "Frigorificada ou aquecida", "Conteinerizada",
             "Carga geral", "Neogranel", "Perigosa granel sólido", "Perigosa granel líquido",
             "Perigosa frigorificada ou aquecida", "Perigosa conteinerizada", "Perigosa carga geral",
             "Carga granel pressurizada"]
    page = "<p>PORTARIA SUROC Nº 22, DE 28 DE SETEMBRO DE 2026</p><p>R$ 7,33 por litro</p>"
    for n in range(1, 5):
        page += "<table>"
        for name in cargo:
            page += f"<tr><td>{name}</td><td>Deslocamento (CCD)</td><td>R$/km</td>" + f"<td>{n},10</td>" * 7 + "</tr>"
            page += "<tr><td>Carga e descarga (CC)</td><td>R$</td>" + "<td>5,00</td>" * 7 + "</tr>"
        page += "</table>"
    return page


def fixtures(raw):
    (raw / "tariffs").mkdir(parents=True)
    for row in refresh.source.load_table():
        if row["file"].startswith("tariffs/"):
            (raw / row["file"]).write_text(
                "<p>Atualizado em 05/11/2026</p><table><tr><td>1</td><td>Automóvel</td><td>2</td>"
                "<td>Simples</td><td>1,0</td><td>14,70</td></tr></table>", encoding="utf-8")
    (raw / "freight_act.html").write_text(freight(), encoding="utf-8")
    (raw / "freight_index.html").write_text("Pisos mínimos de frete - Portaria SUROC 22/2026", encoding="utf-8")
    (raw / "antt_plazas.csv").write_text(
        "concessionaria;praca_de_pedagio;situacao;data_da_inativacao;latitude;longitude;uf;rodovia;sentido\n"
        "AUTOPISTA FLUMINENSE;P1 Teste;ATIVO;;0;0.05;SP;BR-116;N/S\n")
    (raw / "aneel_flags.csv").write_text("day;month;NomBandeiraAcionada\nx;2026-12-01;Verde\n")
    (raw / "aneel_flag_values.csv").write_text("day;act;date;NomBandeiraAcionada;price\nx;1;2025-01-01;Amarela;18,85\n")
    records = [{"DscREH": "REH 1", "SigAgente": f"Example{n}", "NumCNPJDistribuidora": "1",
                "DatInicioVigencia": "2026-01-01", "DatFimVigencia": "2027-03-01",
                "DscBaseTarifaria": "Tarifa de Aplicação", "DscSubGrupo": "B1", "DscModalidadeTarifaria": "Convencional",
                "DscSubClasse": "Residencial", "DscDetalhe": "Não se aplica", "DscUnidadeTerciaria": "MWh",
                "VlrTUSD": "500,00", "VlrTE": "300,00"} for n in range(80)]
    refresh.write(raw / "aneel_b1.json", {"result": {"records": records}})
    refresh.write(raw / "antt_concessions.json", [])
    refresh.write(raw / "ibge_municipalities.json", [
        {"municipio-id": 3500000 + i, "municipio-nome": f"City {i}", "UF-sigla": "SP"} for i in (1, 2)])
    refresh.write(raw / "ibge_boundaries.geojson", {"type": "FeatureCollection", "features": [
        {"properties": {"codarea": "3500001"}, "geometry": {"type": "Polygon",
         "coordinates": [[[-1, -1], [-1, 1], [1, 1], [1, -1], [-1, -1]]]}}]})
    for name in ("help_numbers.csv", "emergency.csv", "ff_operators.csv", "antt_buildings.csv"):
        (raw / name).write_text("header\n")
    row = r"Médio | TEST | Model{} | LT | 1.0T | Combustão | A-6 | S | E | F | 44 | 162 | 5 | B | 0 | 121 | 99 | \ | 8,6 | 10,9 | 9,5 | 12,1 | 15,3 | 13,4 | \ | \ | \ | \ | 1,59 | \ | C | C | -"
    (raw / "pbev_2026.txt").write_text("\n".join(row.format(i).replace("|", "   ") for i in range(100)),
                                      encoding="utf-8")
    (raw / "anp_pml.csv").write_text(
        "DETENTOR;MARCA_COMERCIAL;GRAU_SAE;NÍVEL_DESEMPENHO;LOTE;RESULTADO_FINAL;RESUMO;BOLETIM;ANO\n"
        + "Example;OIL;5W30;SN;01;Conforme;ok;1;2026\n" * 1000, encoding="utf-8")
    shutil.copyfile(refresh.HERE / "road_cost_run.json", raw / "run.json")


def scenario(root):
    raw = root / "previous"
    snapshot = root / "snapshot"
    network = root / "network"
    network.write_bytes(sys.stdin.buffer.read())
    fixtures(raw)
    stored = root / "stored"
    stored.mkdir()
    refresh.write(stored / "tolls.json", {"tolls": [{}]})
    subprocess.run([BINARY, raw, network, stored, snapshot, "2"], check=True, stdout=subprocess.DEVNULL)
    baseline = refresh.verify(snapshot)
    assert baseline["counts"]["cities"] == 2
    assert baseline["counts"]["tolls"]["by_status"]["OFFICIAL"] == 1
    files = {p.relative_to(raw).as_posix(): p.read_bytes() for p in raw.rglob("*") if p.is_file()}

    def download(row, day, cache):
        body = files[row["file"]]
        refresh.source.check_body(row["file"], body, row.get("contains", ""))
        return body

    with patch.object(refresh.source, "check_day", return_value=DAY), patch.object(refresh.source, "daily", download):
        unchanged = refresh.check(root / "equal", BINARY, DAY, snapshot)
        assert all(r["status"] == "same" for r in unchanged.values()), unchanged
        files[TARIFF] = files[TARIFF].replace(b"14,70", b"15,00")
        files["aneel_flags.csv"] += b"x;2027-01-01;Amarela\n"
        files["freight_act.html"] = files["freight_act.html"].replace(b"5,00", b"5,20")
        out = root / "changed"
        report = refresh.check(out, BINARY, DAY, snapshot)
        assert {k for k, v in report.items() if v["status"] == "new"} == {TARIFF, "flags", "freight"}, report
        refresh.stage(out, BINARY, DAY, report, raw, network, snapshot)
        candidate = out / "candidate"
        refresh.verify(candidate)
        assert refresh.read(candidate / "tolls.json")["tolls"][0]["car"] == 1500
        assert refresh.read(candidate / "energy-next.json")["surcharge_e4"] == 189
        assert "freight-floor.json" in (out / "edition.diff").read_text(encoding="utf-8")
        assert refresh.verify(snapshot) == baseline
        files[TARIFF] = b"<table>unavailable</table>"
        bad = root / "broken"
        report = refresh.check(bad, BINARY, DAY, snapshot)
        assert report[TARIFF]["status"] == "unavailable"
        try:
            refresh.stage(bad, BINARY, DAY, report, raw, network, snapshot)
        except refresh.SourceError:
            assert not (bad / "candidate").exists()
        else:
            raise AssertionError("an unavailable tariff must block staging")


with tempfile.TemporaryDirectory() as folder:
    scenario(Path(folder))
