#!/usr/bin/env python3
"""Synthetic company board, live positions and geofence controls. No external maps."""
import argparse
import gzip
import struct
import json
import re
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from panels import open_section
from workspace import ACCOUNT, COMPANY, MEMBER, ORIGIN, Company, check_layout, uid


class Board(Company):
    def __init__(self):
        super().__init__()
        self.directory = [{**COMPANY, "data_mode": "SYNTHETIC"}]
        self.empty = False
        self.version = 1
        self.street_reads = []
        self.live_reads = []
        self.map_unavailable = False
        data = gzip.compress(json.dumps([["street", "Avenida de teste", [-234014000,-465002000,-234000000,-464996000]]]).encode())
        directory = json.dumps({"-1171:-2326":[0,len(data)]}).encode()
        index = json.dumps({"version":2,"source":"OpenStreetMap","sha256":"f"*64,
                            "tiles":{"-24:-47":[len(data),len(directory)]}}).encode()
        self.roads = b"ABMAP2\n"+struct.pack("<I",len(index))+index+data+directory
        self.case = dict(status="OPEN", revision=1)
        self.decisions = []
        self.replays = 0
        self.refuse = False
        self.fences = [dict(id=uid(500), name="Pátio norte", kind="CIRCLE", center_lat_e7=-234017000,
                            center_lon_e7=-465011000, radius_m=350, enabled=True, revision=1, recipients=[], on_enter=True,
                            on_exit=True, dwell_seconds=600, unit_id=None)]
        self.at = "2026-11-20T13:10:02Z"

    def route(self, route):
        path = urlparse(route.request.url).path
        reply = lambda value: route.fulfill(json=value, headers={"Cache-Control": "no-store"})
        if path.startswith("/dados/mapa-dist/"):
            assert re.fullmatch(r"/dados/mapa-dist/empresas/streets-[0-9a-f]{64}\.abmap", path)
            assert route.request.url == ORIGIN+path
            assert "cookie" not in route.request.headers and "referer" not in route.request.headers
            assert "x-csrf" not in route.request.headers
            if self.map_unavailable:
                return route.fulfill(status=503)
            start, end = map(int, re.fullmatch(r"bytes=(\d+)-(\d+)", route.request.headers["range"]).groups())
            self.street_reads.append((start,end))
            return route.fulfill(status=206, body=self.roads[start:end+1],
                                 headers={"Content-Range":f"bytes {start}-{end}/{len(self.roads)}"})
        if path.endswith("/contexts/read"):
            return reply(dict(account_id=ACCOUNT, organization=self.directory[0],
                              permissions=["gps.location.read_live", "gps.track.read", "gps.geofence.manage",
                                           "idn.employee.read", "idn.employee.manage", "idn.membership.manage",
                                           "auth.role.assign", "idn.invitation.manage"],
                              invitation_validity_days=7, invitation_grants=[dict(role="DRIVER", scope="SELF")],
                              role_guide={"DRIVER": dict(assigned=[], own=["trip.trip.start", "check.checklist.execute"])}))
        if path.endswith("/employees/list"):
            rows = [dict(id=uid(600 + i), state="ACTIVE", access_state=["ACTIVE", "NONE", "INVITED", "SUSPENDED"][i % 4],
                         display_name=f"Equipe de campo {i+1:02}", registration_number=f"EQ-{i+1:03}",
                         job_title=["Motorista", "Assistente", "Supervisor de operações"][i % 3],
                         work_email="", work_phone="", home_unit_id="", profile_revision=1) for i in range(50)]
            return reply(dict(items=rows, next_cursor="more", jobs=[dict(title="Motorista", employees=48),
                              dict(title="Assistente", employees=12), dict(title="Supervisor de operações", employees=3)],
                              jobs_partial=False))
        if "/tracking/alerts/cases/" in path:
            data = route.request.post_data_json
            if path.endswith("/read") and "alert_id" not in data:
                matches = self.decisions and data["closed"] == (self.case["status"] == "RESOLVED")
                entry = dict(**self.case, alert_id=uid(890), trip_id=uid(100), kind="LONG_STOP")
                return reply(dict(items=[entry] if matches else [], next_before_revision=0, next_id="", replayed=False))
            assert data["alert_id"] == uid(890)
            if path.endswith("/change"):
                assert data["revision"] == self.case["revision"]
                self.case.update(status="RESOLVED" if data["action"] == "RESOLVE" else "ASSIGNED",
                                 revision=self.case["revision"]+1, owner_membership_id=MEMBER)
                if data.get("due_at"):
                    self.case["due_at"] = data["due_at"]
                self.decisions.insert(0, dict(**self.case, actor_membership_id=MEMBER, alert_id=uid(890),
                                              recorded_at=self.at, action=data["action"], note=data["note"]))
            return reply(dict(items=self.decisions, current=self.case, next_before_revision=0, next_id="", replayed=False))
        if path.endswith("/tracking/live/list"):
            self.live_reads.append(route.request.post_data_json["since_revision"])
            if self.refuse:
                return route.fulfill(status=403, json={"error": {"code": "FORBIDDEN"}})
            if self.empty:
                return reply(dict(items=[], alerts=[], max_revision=0))
            start = route.request.post_data_json["since_revision"]
            items = [dict(trip_id=uid(100+i), asset_id=uid(210+i), session_id=uid(330+i), revision=(i+1) * 10 + 1,
                          trip_state="IN_PROGRESS", session_state="RECORDING", driver_name=f"Condutor {i+1:02}",
                          unit_name="Unidade " + ("Leste" if i % 2 else "Norte"), asset_label=f"Frota {i+1:02}",
                          source="PHONE" if i % 2 else "VEHICLE_GPS", collected_at=self.at, accuracy_m=6, coarse=False,
                          freshness=["CURRENT", "STALE", "CURRENT", "NO_SIGNAL"][i % 4], last_communication_at=self.at,
                          lat_e7=-234000000 + 7000*(i % 9), lon_e7=-465000000 + 12000*(i // 9)) for i in range(103)]
            items[0]["lat_e7"] += self.version * 1200
            items[0].update(collected_at=f"2026-11-20T13:10:{self.version:02}Z", speed_cm_s=1000, bearing_deg=15)
            if self.version > 1:
                items[0].update(revision=1100+self.version, source="PHONE" if self.version == 3 else "VEHICLE_GPS")
            items = sorted((row for row in items if row["revision"] > start), key=lambda row: row["revision"])[:100]
            alert = dict(id=uid(890), kind="LONG_STOP", trip_id=uid(100), observed_at=self.at,
                         duration_seconds=780, threshold_seconds=600)
            return reply(dict(items=items, alerts=[alert], max_revision=items[-1]["revision"] if items else 0))
        if path.endswith("/track/replay"):
            self.replays += 1
            points = [dict(lat_e7=-234016000 + i * 1000, lon_e7=-465012000 + min(i, 12)*1000, accuracy_m=8,
                           collected_at=f"2026-11-20T13:09:{i:02}Z", received_at=self.at) for i in range(16 + self.version)]
            return reply(dict(trip_id=path.split("/")[-3], points=points, summary=dict(quality="GOOD", distance_m=2300),
                              gaps=[], logbook=[], raw_expired=False, simplified_lines=[]))
        if path.endswith("/geofences/list"):
            if self.empty:
                return reply(dict(geofences=[], events=[], alerts=[]))
            return reply(dict(geofences=self.fences, events=[dict(id=uid(550), trip_id=uid(100), geofence_name="Pátio norte",
                              event_kind="ENTER", fix_at=self.at, detected_at=self.at, late_suppressed=False)], alerts=[]))
        if path.endswith("/geofences/create"):
            new = route.request.post_data_json
            assert new["dwell_seconds"] == 900 and new["on_enter"] and new["on_exit"]
            self.fences.append(dict(new, revision=1, id=uid(502), recipients=[]))
            return reply(dict(geofence=self.fences[-1], replayed=False))
        if path.endswith("/geofences/" + uid(502) + "/change"):
            data = route.request.post_data_json
            assert data["enabled"] and data["revision"] == 1 and data["radius_m"] == 425 and data["dwell_seconds"] == 900
            self.fences[1].update(radius_m=425, revision=2)
            return reply(dict(geofence=self.fences[1], replayed=False))
        if path.endswith("/geofences/" + uid(500) + "/change"):
            data = route.request.post_data_json
            assert not data["enabled"] and data["revision"] == 1 and data["radius_m"] == 350
            self.fences[0].update(enabled=False, revision=2)
            return reply(dict(geofence=self.fences[0], replayed=False))
        return super().route(route)


def verify(screenshots):
    with sync_playwright() as p:
        browser = p.chromium.launch()
        api, errors = Board(), []
        page = browser.new_page(viewport={"width": 1440, "height": 960}, timezone_id="America/Sao_Paulo")
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.on("dialog", lambda d: d.accept())
        page.route("**/*", api.route)
        page.clock.install(time="2026-11-20T13:10:04Z")
        page.goto(ORIGIN + "/empresas/")
        page.locator("#account-key").fill("a" * 32)
        page.locator("#account-key").press("Enter")
        page.locator("#company-choices button").press("Enter")
        expect(page.locator("#selected-company")).to_have_text(COMPANY["name"])
        open_section(page, "employees")
        page.locator("#employee-load-jobs").click()
        expect(page.locator("#employee-job-summary")).to_contain_text("Motorista")
        check_layout(page, "#employee-access")
        if screenshots:
            screenshots.mkdir(parents=True, exist_ok=True)
            page.locator("#employees-title").evaluate("e => e.scrollIntoView({block:'start'})")
            page.screenshot(path=screenshots / "pessoas.png")
        assert not api.street_reads and not api.live_reads
        open_section(page, "ops")
        expect(page.locator(".ops-fleet li")).to_have_count(100)
        expect(page.locator("#ops-street-status")).to_contain_text("cobertura parcial")
        assert api.street_reads[0] == (0, 10) and len(api.street_reads) == 4
        assert page.locator("#ops-street-file").input_value() == ""
        page.locator("#ops-more").click()
        expect(page.locator(".ops-fleet li")).to_have_count(103)
        page.locator("#ops-search").fill("frota 01")
        expect(page.locator(".ops-fleet button")).to_have_count(1)
        expect(page.locator(".ops-fleet button")).to_contain_text("GPS veicular")
        page.locator(".ops-fleet button").press("Enter")
        expect(page.locator("#ops-replay-summary")).to_contain_text("17 ponto")
        expect(page.locator("#ops-map-host")).to_contain_text("OpenStreetMap")
        expect(page.locator("#ops-live-card")).to_contain_text("36 km/h")
        page.locator("#ops-play").click()
        expect(page.locator("#ops-mode")).to_contain_text("Reprodução")
        page.clock.fast_forward(1100)
        assert int(page.locator("#ops-replay-cursor").input_value()) > 0
        page.locator("#ops-scrub").press("End")
        expect(page.locator("#ops-mode")).to_have_text("Reprodução")
        expect(page.locator("#ops-live-card")).to_contain_text("17 de 17")
        page.locator("#ops-latest").click()
        expect(page.locator("#ops-mode")).to_contain_text("Ao vivo")
        api.version = 2
        page.clock.fast_forward(3100)
        expect(page.locator("#ops-replay-summary")).to_contain_text("18 ponto")
        expect(page.locator("#ops-live-card")).to_contain_text("10:10:02")
        expect(page.locator("#ops-live-card")).to_contain_text("GPS veicular")
        assert 1031 in api.live_reads, api.live_reads
        api.version = 3
        page.clock.fast_forward(3100)
        expect(page.locator("#ops-live-card")).to_contain_text("10:10:03")
        expect(page.locator("#ops-live-card")).to_contain_text("App")
        assert 1102 in api.live_reads, api.live_reads
        page.clock.fast_forward(15500)
        expect(page.locator("#ops-replay-summary")).to_contain_text("19 ponto")
        page.locator("#ops-map-host canvas").click()
        expect(page.locator("#ops-zone-card")).to_contain_text("Pátio norte")
        page.locator("#ops-dismiss-zone").click()
        expect(page.locator("#ops-zone-card")).to_be_hidden()
        page.locator("#ops-zones").click()
        expect(page.locator("#ops-zones")).to_have_attribute("aria-pressed", "false")
        page.locator("#ops-zones").click()
        page.locator("#ops-follow").click()
        expect(page.locator("#ops-follow")).to_have_attribute("aria-pressed","true")
        page.locator("#ops-follow").click()
        page.locator("#ops-expand").click()
        check_layout(page, "#ops-panel")
        page.locator("#ops-expand").click()
        page.locator(".ops-layer summary").click()
        streets = page.locator("#ops-street-file")
        streets.set_input_files({"name":"invalid.abmap","mimeType":"application/octet-stream","buffer":b"invalid"})
        expect(page.locator("#ops-street-status")).to_contain_text("Não foi possível")
        data = gzip.compress(json.dumps([["street", "Rua de teste", [-234014000,-465002000,-234000000,-464996000]]]).encode())
        index = json.dumps({"version":1,"source":"OpenStreetMap","sha256":"f"*64,
                            "tiles":{"-1171:-2326":[0,len(data)]}}).encode()
        streets.set_input_files({"name":"region.abmap","mimeType":"application/octet-stream",
                                 "buffer":b"ABMAP1\n"+struct.pack("<I",len(index))+index+data})
        expect(page.locator("#ops-street-status")).to_contain_text("cobertura parcial")
        api.map_unavailable = True
        page.locator("#ops-street-remove").click()
        expect(page.locator("#ops-street-status")).to_contain_text("Ruas indisponíveis")
        expect(page.locator("#ops-live-card")).to_contain_text("Frota 01")
        api.map_unavailable = False
        page.locator("#ops-street-reload").click()
        expect(page.locator("#ops-street-status")).to_contain_text("cobertura parcial")
        files = page.locator("#ops-reference")
        files.set_input_files({"name": "bad.geojson", "mimeType": "application/json", "buffer": b"{}"})
        expect(page.locator(".ops-layer")).to_contain_text("Não foi possível abrir")
        # The test site's roads and lots have no counterpart outside this fixture.
        refs = [
            ("Depósito", "Polygon", [[[-46.504, -23.4], [-46.502, -23.4], [-46.502, -23.398], [-46.504, -23.398], [-46.504, -23.4]]]),
            ("Acesso leste", "LineString", [[-46.51,-23.4004], [-46.498,-23.4004], [-46.49,-23.4004]]),
            ("Via interna", "LineString", [[-46.5,-23.41], [-46.5,-23.398], [-46.5,-23.39]]),
            ("", "LineString", [[-46.51,-23.41],[-46.5,-23.4004]]),
            ("", "LineString", [[-46.505,-23.41],[-46.505,-23.39]]),
            ("", "LineString", [[-46.51,-23.397],[-46.49,-23.397]]),
            ("", "LineString", [[-46.51,-23.403],[-46.49,-23.403]]),
        ]
        layer = dict(type="FeatureCollection", features=[
            dict(type="Feature", geometry=dict(type=t, coordinates=c), properties=dict(name=n)) for n, t, c in refs])
        files.set_input_files({"name":"site.geojson", "mimeType":"application/json", "buffer":json.dumps(layer).encode()})
        expect(page.locator(".ops-layer")).to_contain_text("Referências no mapa 7")
        page.locator(".ops-layer summary").click()
        canvas = page.locator("#ops-map-host canvas")
        canvas.press("ArrowLeft")
        expect(canvas).to_be_focused()
        canvas.press("ArrowRight")
        page.locator("#ops-zoom-in").click()
        page.locator("#ops-zoom-out").click()
        expect(page.locator("#ops-geofence-list")).to_contain_text("entrada")
        check_layout(page, "#ops-panel")
        if screenshots:
            for width, label in [(1440, "mapa"), (390, "mapa-celular")]:
                page.set_viewport_size({"width": width, "height": 980})
                page.locator("#ops-title").evaluate("e => e.scrollIntoView({block:'start'})")
                page.screenshot(path=screenshots / (label + ".png"))
        page.set_viewport_size({"width":1440,"height":980})
        page.locator("#ops-pick").click()
        page.locator("#ops-map-host canvas").click(position={"x": 90, "y": 140})
        expect(page.locator("#ops-fence-name")).to_be_focused()
        page.locator("#ops-fence-name").fill("Garagem de apoio")
        page.locator("#ops-dwell").fill("15")
        page.get_by_role("button", name="Criar cerca", exact=True).click()
        expect(page.locator("#ops-geofence-list")).to_contain_text("Garagem de apoio")
        page.get_by_role("button", name="Editar cerca", exact=True).last.click()
        expect(page.locator("#ops-dwell")).to_have_value("15")
        page.locator("#ops-fence-radius").fill("425")
        page.locator("#ops-geofence-form button[type=submit]").click()
        expect(page.locator("#ops-geofence-list")).to_contain_text("425 m")
        expect(page.locator(".ops-event")).to_contain_text("Localizar Frota 01 · Condutor 01")
        if screenshots:
            page.locator("#ops-geofences").evaluate("e => e.scrollIntoView({block:'start'})")
            page.screenshot(path=screenshots / "cercas.png")
        page.get_by_role("button", name="Pausar cerca", exact=True).first.click()
        expect(page.locator("#ops-geofence-list")).to_contain_text("Inativa")
        page.locator("#ops-fit").click()
        if not page.locator("#ops-freshness").is_visible():
            page.locator(".ops-filters summary").click()
        page.locator("#ops-freshness").select_option("NO_SIGNAL")
        expect(page.locator(".ops-fleet li")).to_have_count(25)
        page.locator("#ops-toggle-view").click()
        expect(page.locator("#ops-map-host")).to_contain_text("Condutor 04")
        page.locator("#ops-alert-list").get_by_role("button", name="Atendimento").click()
        page.locator("#ops-cases input[type=datetime-local]").fill("2027-01-15T12:00")
        page.locator("#ops-cases").get_by_role("button", name="Assumir alerta").click()
        expect(page.locator("#ops-cases-status")).to_contain_text("Você")
        page.locator("#ops-case-note").fill("Descarga concluída.")
        page.locator("#ops-cases").get_by_role("button", name="Registrar solução").click()
        expect(page.locator("#ops-cases-status")).to_contain_text("Resolvido")
        page.locator("#ops-cases").get_by_role("button", name="Resolvidos", exact=True).click()
        expect(page.locator("#ops-cases-list")).to_contain_text("Parada prolongada · viagem "+uid(100)[:8])
        page.locator("#ops-cases").get_by_role("button", name="Abrir atendimento").click()
        page.locator("#ops-cases input[type=datetime-local]").fill("2027-01-20T12:00")
        page.locator("#ops-case-note").fill("Revisar a mudança de turno.")
        page.locator("#ops-cases").get_by_role("button", name="Reabrir e assumir").click()
        expect(page.locator("#ops-cases-list")).to_contain_text("Reabriu")
        expect(page.locator("#ops-cases-list")).to_contain_text("Descarga concluída.")
        expect(page.locator("#ops-load")).to_be_enabled()
        api.refuse = True
        page.locator("#ops-load").click()
        expect(page.locator("#ops-geofence-list")).not_to_contain_text("Garagem de apoio")
        assert "Condutor 04" not in page.locator("#ops-panel").text_content()
        expect(page.locator("#ops-cases")).to_be_hidden()
        expect(page.locator("#ops-cases-list")).to_be_empty()
        expect(page.locator(".ops-layer")).not_to_contain_text("Referências no mapa")
        expect(page.locator("#ops-live-card")).to_be_hidden()
        expect(page.locator("#ops-map-host canvas")).to_have_count(0)
        refused = len(api.live_reads)
        page.clock.fast_forward(30000)
        assert refused == len(api.live_reads)
        api.refuse, api.empty = False, True
        page.locator("#ops-toggle-view").click()
        page.locator("#ops-load").click()
        expect(page.locator(".ops-fleet")).to_contain_text("Nenhuma posição")
        page.locator(".ops-layer summary").click()
        streets.set_input_files({"name":"region.abmap","mimeType":"application/octet-stream",
                                 "buffer":b"ABMAP1\n"+struct.pack("<I",len(index))+index+data})
        expect(page.locator("#ops-map-host canvas")).to_have_count(1)
        expect(page.locator("#ops-pick")).to_be_visible()
        expect(page.locator("#ops-street-status")).to_contain_text("Ruas carregadas")
        assert api.replays >= 2 and not errors, errors
        assert page.evaluate("localStorage.length+sessionStorage.length") == 0
        browser.close()
        print("PASS: scoped roster, 103 live positions, GPS source, route, map controls, fences, responsive layout and revocation")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    verify(parser.parse_args().screenshots)
