#!/usr/bin/env python3
"""Authorized dispatch, geofences and route review with synthetic company trips."""
import argparse
import gzip
import json
import re
import struct
from pathlib import Path
from urllib.parse import urlparse
from playwright.sync_api import expect, sync_playwright
from workspace import ACCOUNT, ORIGIN, check_layout, uid
from workfleet import Board, open_section


class Dispatch(Board):
    def __init__(self):
        super().__init__()
        self.directory[0]['data_mode'] = 'SYNTHETIC'
        # A route-only planner has no private geometry. Include a street at
        # the national archive's initial viewport in the synthetic map.
        tile = gzip.compress(json.dumps([["street", "Via de teste", [-157945000,-478823000,-157941000,-478817000]]]).encode())
        directory = json.dumps({"-790:-2395":[0,len(tile)]}).encode()
        index = json.dumps({"version":2,"source":"OpenStreetMap","sha256":"f"*64,
                            "tiles":{"-16:-48":[len(tile),len(directory)]}}).encode()
        self.roads = b"ABMAP2\n"+struct.pack("<I", len(index))+index+tile+directory
        self.plan = None
        self.route_only = False
        self.fail_read = False
        self.revoke_track = False
        self.mission_saves = 0
        self.fixes = None
        self.busy = 0
        self.lose_answer = False
        self.fences[0].update(center_lat_e7=-235620000, center_lon_e7=-466547000, radius_m=200, name="Pátio Bela Vista")

    def route(self, route):
        path = urlparse(route.request.url).path
        reply = lambda data: route.fulfill(json=data, headers={"Cache-Control": "no-store"})
        if path.endswith("/contexts/read"):
            return reply(dict(account_id=ACCOUNT, organization=self.directory[0], invitation_grants=[], invitation_validity_days=7, permissions=["route.plan.manage"] if self.route_only else [
                "gps.location.read_live", "gps.track.read", "gps.geofence.manage", "route.plan.manage"]))
        if path.endswith("/tracking/live/list"):
            if self.refuse:
                return route.fulfill(status=403, json={"error":{"code":"FORBIDDEN"}})
            if self.busy:
                self.busy -= 1
                return route.fulfill(status=503, json={"error":{"code":"INTERNAL"}})
            assert not self.route_only
            places = [(-235620000,-466547000),(-235662000,-466591000),(-235639000,-466572000),(-235625000,-466550000)]
            items = [dict(trip_id=uid(100+i), asset_id=uid(200+i), session_id=uid(300+i), revision=i+1,
                          session_state="RECORDING", trip_state="IN_PROGRESS", driver_name=f"Condutor {i+1:02}",
                          asset_label=f"Frota {i+1:02}", unit_name="Filial Centro", accuracy_m=8, coarse=False,
                          source="PHONE" if i%2==0 else "VEHICLE_GPS", lat_e7=lat, lon_e7=lon,
                          speed_cm_s=[0,2500,2700,0][i], freshness="STALE" if i==2 else "CURRENT",
                          collected_at=self.at,last_communication_at=self.at,received_at=self.at)
                     for i,(lat,lon) in enumerate(places)]
            if self.fixes is not None:
                # Frota 01 drives inside the yard and sends a new position for every read.
                self.fixes += 1
                items[0].update(revision=4+self.fixes, lat_e7=-235620000+self.fixes*100,
                                collected_at=f"2026-11-20T13:10:{3+self.fixes:02}Z")
            items = [row for row in items if row["revision"]>route.request.post_data_json["since_revision"]]
            return reply(dict(items=items,max_revision=4+(self.fixes or 0),alerts=[]))
        if path.endswith("/track/replay"):
            if self.revoke_track:
                return route.fulfill(status=403, json={"error":{"code":"FORBIDDEN"}})
            points=[dict(lat_e7=-235620000-min(i,2)*9000,lon_e7=-466547000-min(i,2)*8000,accuracy_m=8,
                         speed_cm_s=3000 if i==1 else 0,coarse=False,received_at=self.at,
                         collected_at=f"2026-11-20T13:0{5+i}:00Z") for i in range(5)]
            return reply(dict(trip_id=path.split('/')[-3],points=points,summary=dict(quality="PRECISE",distance_m=300),
                              raw_expired=False,logbook=[
                                  dict(kind="NOTE",occurred_at=self.at,summary=f"ROUTE/{uid(777)}/2/ACK"),
                                  dict(kind="ARRIVAL",occurred_at=self.at,summary=f"ROUTE/{uid(777)}/2/ARRIVAL/2/MANUAL"),
                                  dict(kind="STOP",occurred_at=self.at,summary=f"ROUTE/{uid(777)}/1/SKIP/3/MANUAL")],gaps=[],simplified_lines=[]))
        if path.endswith("/geofences/create") or path.endswith("/geofences/"+uid(601)+"/change"):
            body=route.request.post_data_json
            assert body["kind"]=="POLYGON" and len(body["vertices"])==3 and "radius_m" not in body
            if path.endswith("/create"):
                if self.fences[-1].get("operation_id") != body["operation_id"]:
                    self.fences.append(dict(body,revision=1,id=uid(601),recipients=[uid(712)]))
                if self.lose_answer:
                    self.lose_answer = False
                    return route.abort()
            else:
                assert body["revision"]==1 and body["recipients"]==[uid(712)]
                self.fences[-1].update(body)
                self.fences[-1]["revision"]=2
            return reply(dict(geofence=self.fences[-1],replayed=False))
        if "/routes/plans/" in path:
            body=route.request.post_data_json
            if body["owner_kind"] == "MISSION":
                if path.endswith("/save"):
                    self.mission_saves += 1
                plan = dict(self.plan, owner_kind="MISSION", owner_id=uid(821), planned_distance_source="ENGINE")
                return reply(dict(owner_kind="MISSION", owner_id=uid(821), plan=plan))
            if self.fail_read:
                return route.fulfill(status=409, json={"error":{"code":"CONFLICT"}})
            assert body["owner_kind"]=="TRIP" and body["owner_id"]==uid(100)
            if path.endswith("/save"):
                if self.plan:
                    assert body["revision"]==self.plan["revision"]
                else:
                    assert "revision" not in body and "planned_distance_m" not in body
                assert [p["sequence"] for p in body["waypoints"]]==[1,2,3]
                assert body["options"]["avoid_toll"] and body["heavy_asset_notice"]
                self.plan=dict(body,id=uid(777),created_at=self.at,revision=1+body.get("revision",0))
            return reply(dict(owner_kind="TRIP",owner_id=uid(100),plan=self.plan))
        return super().route(route)


def verify(screenshots=None, intercept=None, capture=None):
    expect.set_options(timeout=18000)
    with sync_playwright() as pw:
        browser=pw.chromium.launch()
        page=browser.new_page(viewport={"width":1480,"height":1050},timezone_id="America/Sao_Paulo")
        api,errors=Dispatch(),[]
        page.on("pageerror",lambda err:errors.append(str(err)))
        prompts = []
        def confirm(dialog):
            prompts.append(dialog.message)
            if "sem a distância" in dialog.message:
                dialog.dismiss()
            else:
                dialog.accept()
        page.on("dialog",confirm)
        page.route("**/*",api.route)
        if intercept:
            page.route("**/*.abmap",intercept)
        page.clock.install(time="2026-11-20T13:10:04Z")
        page.goto(ORIGIN+"/empresas/")
        q=page.locator
        def snap(name,selector):
            if screenshots:
                screenshots.mkdir(exist_ok=True,parents=True)
                q(selector).evaluate("e=>e.scrollIntoView({block:'start'})")
                page.wait_for_timeout(300)
                page.screenshot(path=screenshots/(name+".png"))
        q("#account-key").fill("a"*32)
        q("#account-key").press("Enter")
        q("#company-choices button").press("Enter")
        open_section(page,"ops")
        expect(q(".ops-fleet li")).to_have_count(4)
        if capture:
            capture(page, "ops", "#ops-analyze")
        q("#ops-analyze").click()
        q("#ops-call").click()
        q("#ops-map-host canvas").click(position={"x":200,"y":210})
        expect(q("#ops-call-lat")).not_to_have_value("")
        q("#ops-call-lat").fill("-23.562")
        q("#ops-call-lon").fill("-46.6547")
        expect(q("#ops-desk .ops-matches li")).to_have_count(3)
        expect(q("#ops-desk .ops-matches li").first).to_contain_text("Frota 01 · 0 m")
        if capture:
            capture(page, "dispatch", "#ops-call-lat")
        snap("despacho","#ops-desk")
        q("#ops-desk .ops-matches li button").first.click()
        expect(q("#ops-replay-summary")).to_contain_text("5 ponto")
        q("#ops-analysis").select_option("yard")
        expect(q("#ops-desk .ops-result")).to_contain_text("2 dentro · 1 fora · 1 sem confirmação")
        if capture:
            capture(page, "yard", "#ops-analysis")
        else:
            # A new position moves the list. It announces nothing and leaves the open selector alone.
            page.evaluate("""()=>{
              window.rewrites = [];
              for (const [name,node] of [['status','.ops-result'],['selector','#ops-area'],['list','.ops-matches']])
                new MutationObserver(()=>rewrites.push(name))
                  .observe(document.querySelector('#ops-desk '+node),{childList:true,subtree:true,characterData:true});
            }""")
            api.fixes = 0
            for n in range(1,4):
                page.clock.run_for(3100)
                expect(q("#ops-desk .ops-matches")).to_contain_text(f"10:10:{3+n:02}")
            assert set(page.evaluate("rewrites"))=={"list"}, page.evaluate("rewrites")
            api.fixes = None
        q("#ops-analysis").select_option("speed")
        q("#ops-speed-reference").fill("80")
        expect(q("#ops-desk .ops-result")).to_contain_text("1 acima")
        expect(q("#ops-desk .ops-matches")).to_contain_text("Frota 02")
        expect(q("#ops-desk .ops-matches")).to_contain_text("108 km/h")
        if capture:
            capture(page, "speed", "#ops-speed-reference")
        q("#ops-analysis").select_option("stop")
        q("#ops-minimum").fill("1")
        expect(q("#ops-desk .ops-matches")).to_contain_text("Parada de 2 min")
        if capture:
            capture(page, "stops", "#ops-minimum")
        q("#ops-desk .ops-matches button").first.click()
        expect(q("#ops-mode")).to_have_text("Reprodução")
        if capture:
            capture(page, "replay", "#ops-latest")
        q("#ops-latest").click()
        q("#ops-geofences details summary").click()
        q("#ops-fence-kind").select_option("POLYGON")
        q("#ops-fence-name").fill("Pátio de entregas")
        q("#ops-vertex-mark").click()
        q("#ops-map-host canvas").click(position={"x":170,"y":150})
        for _ in range(2):
            q("#ops-vertex-add").click()
        for i,(lat,lon) in enumerate([("-23.561","-46.655"),("-23.562","-46.652"),("-23.565","-46.654")]):
            q(f"#ops-vertex-{i+1}-lat").fill(lat)
            q(f"#ops-vertex-{i+1}-lon").fill(lon)
        if capture:
            capture(page, "fence", "#ops-vertex-mark")
        expect(q("#ops-geofence-form")).to_contain_text("Contorno válido")
        q("#ops-geofence-form button[type=submit]").click()
        expect(q("#ops-geofence-list")).to_contain_text("Pátio de entregas")
        edit = page.get_by_role("button", name="Editar cerca", exact=True).last
        if capture:
            capture(page, "fence-edit", edit)
        edit.click()
        q("#ops-fence-name").fill("Pátio de cargas")
        q("#ops-geofence-form button[type=submit]").click()
        expect(q("#ops-geofence-list")).to_contain_text("Pátio de cargas")
        if capture:
            capture(page, "streets", "#ops-zones")
            q(".ops-layer summary").click()
            capture(page, "street-package", "#ops-street-file")
            capture(page, "street-reference", "#ops-reference")
            q(".ops-layer summary").click()
        snap("patios","#ops-title")
        q("#ops-route-plan > summary").click()
        q("#ops-route-selected").click()
        expect(q("#ops-route-form")).to_contain_text("Nenhum roteiro")
        for name,value in dict(origin="Base",olat="-23.562",olon="-46.6547",dest="Entrega",dlat="-23.5638",dlon="-46.6563").items():
            q("#ops-route-"+name).fill(value)
        q("#ops-stop-add").click()
        q("#ops-stop-1-name").fill("Coleta")
        q("#ops-stop-1-lat").fill("-23.5629")
        q("#ops-stop-1-lon").fill("-46.6555")
        q("#ops-route-form").get_by_label("Evitar pedágios").check()
        q("#ops-route-form").get_by_label("Veículo pesado").check()
        q("#ops-route-form button[type=submit]").click()
        expect(q("#ops-route-revision")).to_have_value("1")
        q("#ops-route-read").click()
        expect(q("#ops-route-form")).to_contain_text("revisão 1 carregada")
        q("#ops-route-distance").fill("450")
        q("#ops-deliveries > summary").click()
        q("#ops-schedule-check").click()
        q("#ops-truck-height").fill("3950")
        q("#ops-truck-weight").fill("18000")
        q("#ops-truck-cargo").select_option("GENERAL")
        for i in (1,2):
            for key,value in {"ref":f"Pedido {i}","from":f"2026-11-20T1{i-1}:00","to":f"2026-11-20T1{i-1}:20","travel":"25","service":"30"}.items():
                q(f"#ops-leg-{i}-"+key).fill(value)
        q("#ops-leg-1-source").fill("Vistoria de teste")
        q("#ops-leg-1-day").fill("2026-11-18")
        q("#ops-leg-1-height").fill("3600")
        q("#ops-leg-1-weight").fill("25000")
        q("#ops-leg-1-cargo").select_option("yes")
        q("#ops-schedule-check").click()
        expect(q("#ops-deliveries")).to_contain_text("Incompatível · altura")
        q("#ops-route-form button[type=submit]").click()
        expect(q("#ops-route-revision")).to_have_value("1")
        q("#ops-leg-1-height").fill("4200")
        q("#ops-schedule-check").click()
        expect(q("#ops-deliveries")).to_contain_text("1 trecho(s) com dados incompletos")
        snap("trechos","#ops-deliveries")
        if capture:
            capture(page,"freight","#ops-schedule-check")
        q("#ops-route-form button[type=submit]").click()
        expect(q("#ops-route-revision")).to_have_value("2")
        if capture:
            capture(page, "route", "#ops-stop-add")
        snap("roteiro","#ops-route-plan")
        q("#ops-analysis").select_option("visits")
        q("#ops-visit-read").click()
        expect(q("#ops-desk .ops-result")).to_contain_text("3 de 3 pontos")
        if capture:
            capture(page, "visits", "#ops-visit-read")
        expect(q("#ops-desk")).to_contain_text("Confirmada pelo motorista")
        expect(q("#ops-desk")).to_contain_text("Chegada manual")
        expect(q("#ops-desk")).not_to_contain_text("Parada pulada")
        expect(q("#ops-desk")).to_contain_text("Pedido 2")
        snap("passagens","#ops-desk")
        check_layout(page,"#ops-panel")
        page.set_viewport_size({"width":390,"height":850})
        page.emulate_media(color_scheme="dark")
        snap("passagens-celular","#ops-desk")
        # Reading another itinerary in the analysis pane cannot erase the editor's warning.
        page.set_viewport_size({"width":1480,"height":1050})
        q("#ops-route-kind").select_option("MISSION")
        q("#ops-route-owner").fill(uid(821))
        q("#ops-route-read").click()
        expect(q("#ops-route-form")).to_contain_text("Distância calculada no app")
        expect(q("#ops-route-distance")).to_have_attribute("placeholder", "")
        q("#ops-visit-read").click()
        expect(q("#ops-desk .ops-result")).to_contain_text("3 de 3 pontos")
        q("#ops-route-form button[type=submit]").click()
        assert any("sem a distância" in text for text in prompts) and api.mission_saves == 0, prompts
        api.fail_read = True
        q("#ops-route-selected").click()
        expect(q("#ops-route-owner")).to_have_value(uid(100))
        expect(q("#ops-route-revision")).to_have_value("")
        expect(q("#ops-route-origin")).to_have_value("")
        expect(q("#ops-route-distance")).to_have_attribute("placeholder", "Não informada")
        # The answer to a new fence is lost: what was typed stays and a second press creates no second one.
        q("#ops-geofences details summary").click()
        q("#ops-fence-kind").select_option("POLYGON")
        q("#ops-fence-name").fill("Pátio repetido")
        for i,value in enumerate(["-23.561","-46.655","-23.562","-46.652","-23.565","-46.654"]):
            if i % 2 == 0:
                q("#ops-vertex-add").click()
            q("#ops-geofence-form .ops-sequence input").nth(i).fill(value)
        api.lose_answer, fences = True, len(api.fences)
        q("#ops-geofence-form button[type=submit]").click()
        expect(q("#ops-status")).to_contain_text("Não foi possível")
        expect(q("#ops-fence-name")).to_have_value("Pátio repetido")
        q("#ops-geofence-form button[type=submit]").click()
        expect(q("#ops-geofence-list")).to_contain_text("Pátio repetido")
        expect(q("#ops-fence-name")).to_have_value("")
        assert len(api.fences) == fences + 1
        # One read without an answer takes the positions away and keeps what the manager typed.
        q("#ops-geofences details summary").click()
        q("#ops-fence-kind").select_option("POLYGON")
        q("#ops-vertex-add").click()
        q("#ops-stop-add").click()
        rows = q("#ops-geofence-form .ops-sequence li, #ops-route-form .ops-sequence li")
        typed = [(q("#ops-fence-name"),"Pátio novo"), (q("#ops-geofence-form .ops-sequence input").first,"-23.561"),
                 (q("#ops-route-origin"),"Base"), (q("#ops-route-dest"),"Entrega"),
                 (q("#ops-route-form .ops-sequence input").first,"Coleta"), (q("#ops-search"),"Frota")]
        for field,value in typed:
            field.fill(value)
        def kept():
            for field,value in typed:
                expect(field).to_have_value(value)
        expect(q(".ops-fleet li")).to_have_count(4)
        api.busy = 1
        page.clock.run_for(3100)
        expect(q("#ops-status")).to_contain_text("Não foi possível")
        expect(q(".ops-fleet li")).to_have_count(0)
        expect(q("#ops-geofence-list")).not_to_contain_text("Pátio")
        kept()
        page.clock.run_for(3100)
        expect(q(".ops-fleet li")).to_have_count(4)
        kept()
        # A refusal clears everything.
        api.refuse=True
        q("#ops-load").click()
        expect(q("#ops-desk")).to_be_hidden()
        expect(q("#ops-route-owner")).to_have_value("")
        for field in ("#ops-fence-name","#ops-route-origin","#ops-route-dest","#ops-search"):
            expect(q(field)).to_have_value("")
        expect(rows).to_have_count(0)
        expect(q("#ops-geofence-list")).not_to_contain_text("Pátio")
        assert page.evaluate("localStorage.length+sessionStorage.length")==0
        # A manager can lose only track access without any new vehicle fix.
        # An unchanged live revision must not leave old positions on screen.
        api.refuse = False
        q("#ops-load").click()
        q(".ops-fleet button").first.click()
        expect(q("#ops-replay-summary")).to_contain_text("5 ponto")
        expect(q("#ops-replay-logbook li")).to_have_count(3)
        api.revoke_track = True
        page.clock.fast_forward(16000)
        expect(q("#ops-replay-detail")).to_be_hidden()
        expect(q("#ops-replay-logbook")).to_be_empty()
        expect(q("#ops-replay-summary")).to_be_empty()
        expect(q("#ops-replay-cursor-readout")).to_be_empty()
        expect(q("#ops-map-host canvas")).to_have_count(0)
        # A planner may use the map without reading fleet positions.
        api.route_only, api.fail_read, api.refuse = True, False, False
        page.goto(ORIGIN+"/empresas/")
        q("#account-key").fill("a"*32)
        q("#account-key").press("Enter")
        q("#company-choices button").press("Enter")
        open_section(page,"ops")
        q("#ops-route-plan > summary").click()
        q("#ops-route-form").get_by_role("button",name="Marcar origem").click()
        expect(q("#ops-map-host canvas")).to_be_visible()
        expect(q("#ops-street-status")).to_contain_text(re.compile("cobertura parcial|Ruas carregadas"))
        q("#ops-map-host canvas").click(position={"x":160,"y":130})
        expect(q("#ops-route-olat")).not_to_have_value("")
        q("#ops-route-owner").fill(uid(100))
        q("#ops-route-read").click()
        expect(q("#ops-route-revision")).to_have_value("2")
        q("#ops-route-frame").click()
        expect(q("#ops-map-host canvas")).to_be_visible()
        expect(q("#ops-zoom-in")).to_be_visible()
        expect(q(".ops-fleet li")).to_have_count(0)
        assert not errors,errors
        browser.close()
        print("PASS: dispatch, yard occupancy, speed, stops, polygon creation and revision, itinerary, visit evidence, scope loss and mobile reflow")


if __name__ == "__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--screenshots",type=Path)
    verify(parser.parse_args().screenshots)
