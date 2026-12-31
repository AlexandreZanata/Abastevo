#!/usr/bin/env python3
"""The backoffice in a real browser: the owner gives an employee limited access,
who moderates a report and decides a station request with its document. A
reviewer of Abastevo Coins compares the photos of visits with their prices. In
a second run, with Abastevo Empresas on, the owner suspends a company and
reactivates it. In a third one, with the forum on, the owner writes posts and
schedules them. In a fourth one, with a sealing key made here, the owner turns
the second factor on, uses it and loses it, and the key leaves the server.
In the last one, with the active defence allowed, a flood on loopback is
observed, slowed and released, and the owner stops everything.

Uses the real API, a disposable PostGIS and a disposable loopback S3 (the
ANPFUEL_TEST_STORAGE_* values). Build business-web and admin-web first.
"""
import argparse
import base64
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
import hashlib
import hmac
import os
import re
from pathlib import Path
import secrets
import ssl
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

import psycopg
from playwright.sync_api import expect, sync_playwright

from browser import ROOT, disposable_database, ordinary_runtime, run

SCREENSHOTS = None
PDF = b"%PDF-1.4\n" + b"documento sintetico\n" * 2000 + b"%%EOF\n"
NO_COMPANIES = {"ANPFUEL_ENTERPRISE_ENABLED": "false", "ANPFUEL_ENTERPRISE_BILLING_ENABLED": "false"}
STORAGE = {name: os.environ["ANPFUEL_TEST_STORAGE_" + name] for name in ("ENDPOINT", "BUCKET", "REGION", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY")}


def fixture_id(n):
    return "7b0e2a54-0000-4000-8000-%012d" % n


ACCOUNT, STATION, CLAIM, PROOF, COMMENT, CASE, COMPANY = map(fixture_id, range(1, 8))


def store(key, content=PDF, kind="application/pdf"):
    """One PUT; the credentials never reach the command line."""
    with tempfile.TemporaryDirectory() as directory:
        body, config = Path(directory, "body"), Path(directory, "curl")
        body.write_bytes(content)
        config.write_text('user = "%s:%s"\n' % (STORAGE["ACCESS_KEY_ID"], STORAGE["SECRET_ACCESS_KEY"]))
        subprocess.run(["curl", "-sSf", "-K", config, "--aws-sigv4", "aws:amz:" + STORAGE["REGION"] + ":s3", "-H", "Content-Type: " + kind,
                        "-T", body, STORAGE["ENDPOINT"] + "/" + STORAGE["BUCKET"] + "/" + key], check=True)


def seed(dsn):
    key = "claims/" + CLAIM + "/" + secrets.token_hex(32) + ".pdf"
    store(key)
    with psycopg.connect(dsn, autocommit=True) as db:
        db.execute("INSERT INTO accounts(id,alias,status) VALUES (%s,'donodoposto','active')", (ACCOUNT,))
        db.execute("""INSERT INTO directory_stations(id,display_name,address,municipality_code,state,status)
            VALUES (%s,'Posto Sintético','{"street":"Rua das Flores","number":"100"}','5103403','MT','ACTIVE')""", (STATION,))
        db.execute("INSERT INTO directory_identifiers(id,station_id,kind,normalized_value) VALUES (gen_random_uuid(),%s,'CNPJ','11222333000181')", (STATION,))
        db.execute("""INSERT INTO profile_claims(id,account_id,station_id,operator_cnpj,operator_source,role,scopes,state,policy_version)
            VALUES (%s,%s,%s,'11222333000181','registry','administrator','profile.edit','in_review','profile-v1')""", (CLAIM, ACCOUNT, STATION))
        db.execute("""INSERT INTO claim_declarations(id,claim_id,nonce_digest,expected_digest,declaration,expires_at)
            VALUES (%s,%s,'n','d','declaração',now()+interval '30 minutes')""", (PROOF, CLAIM))
        db.execute("""INSERT INTO claim_proofs(id,claim_id,declaration_id,sha256,bytes_size,evidence_kind,object_key,expires_at)
            VALUES (%s,%s,%s,%s,%s,'scan',%s,now()+interval '20 hours')""", (PROOF, CLAIM, PROOF, hashlib.sha256(PDF).hexdigest(), len(PDF), key))
        db.execute("""INSERT INTO feedback_comments(id,account_id,station_id,product,depth,text,revision,created_at,updated_at,visibility)
            VALUES (%s,%s,%s,'GASOLINE',0,'Comentário ofensivo <b>sintético</b>',1,now(),now(),'visible')""", (COMMENT, ACCOUNT, STATION))
        db.execute("""INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version)
            VALUES (%s,'COMMENT',%s,'OPEN','P1','HARASSMENT','',now()-interval '1 hour','moderation-v1')""", (CASE, COMMENT))


def viewports(page, name):
    assert not page.evaluate("[...document.querySelectorAll('input, select, textarea')].some(e => e.checkVisibility() && !e.labels.length && !e.getAttribute('aria-label'))")
    for scheme in ("light", "dark"):
        page.emulate_media(color_scheme=scheme)
        for width in (360, 768, 1440):
            page.set_viewport_size({"width": width, "height": 900})
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), (name, width)
            # The black column goes on below the menu, and only where the menu stays in view: sign-in has no menu.
            column = width > 960 and not page.locator("#view-login").is_visible()
            assert (page.evaluate("getComputedStyle(document.body).backgroundImage") != "none") == column, (name, width)
            if SCREENSHOTS:
                page.screenshot(path=SCREENSHOTS / f"backoffice-{name}-{width}-{scheme}.png", full_page=True)
    page.emulate_media(color_scheme="light")
    page.set_viewport_size({"width": 1440, "height": 1000})


def menu(page, name):
    # A counter of waiting work may follow the name of the area.
    page.locator("#main-nav a:visible", has=page.locator("span", has_text=re.compile("^" + name + "$"))).click()


def tab(page, name):
    page.get_by_role("tab", name=name, exact=True).click()


def login(page, admin, value):
    page.goto(admin + "/admin/login/")
    page.locator("#admin-key").fill(value)
    page.locator("#login-form button[type=submit]").click()
    expect(page.locator("#view-overview")).to_be_visible()


def exercise(origin, dsn, key):
    admin = origin.replace("//localhost", "//admin.localhost")
    seed(dsn)
    errors = []
    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        owner, ana = [browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR",
                                          timezone_id="America/Cuiaba").new_page() for _ in range(2)]
        for page in (owner, ana):
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.on("dialog", lambda dialog: dialog.accept())

        login(owner, admin, key)
        expect(owner.locator("#overview-list")).to_contain_text("1Denúncias para analisar")
        expect(owner.locator("#overview-list")).to_contain_text("1Pedidos de posto com documento")
        viewports(owner, "overview")
        menu(owner, "Equipe")
        expect(owner.locator("#team-members")).to_contain_text("Ninguém além de você")
        owner.get_by_role("button", name="Criar cargo").click()
        owner.locator("#team-name").fill("Análise de postos")
        for label in ("Moderação: ver denúncias", "Moderação: decidir", "Postos: ver pedidos", "Postos: abrir documentos pessoais", "Postos: aprovar e negar pedidos"):
            owner.get_by_label(label, exact=True).check()
        viewports(owner, "role")
        owner.locator("#team-reason").fill("Primeiro cargo da equipe")
        owner.get_by_role("button", name="Salvar cargo").click()
        expect(owner.locator("#team-roles")).to_contain_text("Análise de postos")
        owner.get_by_role("button", name="Convidar pessoa").click()
        owner.locator("#team-name").fill("Ana Revisora")
        owner.get_by_label("Análise de postos", exact=True).check()
        owner.locator("#team-reason").fill("Contratada para revisar postos")
        owner.get_by_role("button", name="Criar convite").click()
        expect(owner.locator("#team-invited")).to_be_visible()
        invitation = owner.locator("#team-invitation").input_value()
        expect(owner.locator("#team-invited p")).to_be_in_viewport(ratio=1)
        expect(owner.locator("#team-members")).to_contain_text("Convite enviado")
        viewports(owner, "team")
        # Every answer is on screen in both tabs, and a form opens in view also on a phone.
        tab(owner, "Cargos")
        owner.set_viewport_size({"width": 360, "height": 740})
        owner.locator("#team-roles li", has_text="Análise de postos").get_by_role("button", name="Editar").click()
        expect(owner.locator("#team-editor-title")).to_be_in_viewport()
        owner.locator("#team-reason").fill("Conferência do cargo da equipe")
        owner.get_by_role("button", name="Salvar cargo").click()
        expect(owner.locator("#team-status")).to_have_text("Cargo salvo.")
        expect(owner.locator("#team-status")).to_be_in_viewport()
        owner.locator("#team-roles li", has_text="Análise de postos").get_by_role("button", name="Editar").click()
        owner.locator("#team-name").fill("Outro nome")
        owner.locator("#team-reason").fill("Conferência do cargo da equipe")
        owner.route("**/v1/admin/team/roles/*/edit", lambda route: route.fulfill(status=503, content_type="application/json", body='{"error":{"code":"admin.unavailable","message":"x"}}'))
        owner.get_by_role("button", name="Salvar cargo").click()
        expect(owner.locator("#team-form-error")).to_contain_text("Serviço indisponível")
        expect(owner.locator("#team-form-error")).to_be_in_viewport()
        owner.unroute("**/v1/admin/team/roles/*/edit")
        owner.get_by_role("button", name="Cancelar").click()
        owner.set_viewport_size({"width": 1440, "height": 1000})
        tab(owner, "Pessoas")
        print("PASS: the owner creates a role and invites an employee")

        ana.goto(admin + "/admin/login/")
        ana.get_by_text("Recebi um convite para a equipe").click()
        ana.locator("#invitation").fill(invitation)
        ana.get_by_role("button", name="Criar a minha chave").click()
        expect(ana.locator("#personal-key-name")).to_have_text("Ana Revisora")
        ana.locator("#personal-key-use").click()
        ana.locator("#login-form button[type=submit]").click()
        expect(ana.locator("#session-fingerprint")).to_have_text("Ana Revisora")
        # The header is set before the security probe finishes and the role menu opens.
        expect(ana.locator("#view-overview")).to_be_visible()
        assert [name.split("\n")[0] for name in ana.locator("#main-nav a:visible").all_inner_texts()] == ["Início", "Moderação", "Postos"]
        # The menu is only a courtesy: the server refuses the other areas.
        assert ana.evaluate("fetch('/v1/admin/audit').then(r => r.status)") == 403
        print("PASS: the employee creates a personal key and sees only the allowed areas")

        menu(ana, "Moderação")
        ana.locator("#moderation-list button").click()
        expect(ana.locator("#moderation-case")).to_contain_text("Comentário ofensivo <b>sintético</b>")
        viewports(ana, "moderation")
        ana.locator("#moderation-reason").fill("Ofensa direta a outra pessoa")
        ana.get_by_role("button", name="Retirar conteúdo").click()
        expect(ana.locator("#moderation-status")).to_contain_text("Conteúdo retirado")
        with psycopg.connect(dsn) as db:
            assert db.execute("SELECT visibility FROM feedback_comments WHERE id=%s", (COMMENT,)).fetchone()[0] != "visible"
        print("PASS: the reported comment leaves the air")

        menu(ana, "Postos")
        ana.locator("#claims-queue-list button").click()
        expect(ana.locator("#claims-case")).to_contain_text("11.222.333/0001-81")
        ana.get_by_role("button", name="Abrir documento digitalizado").click()
        link = ana.locator("#claims-case a[target=_blank]")
        expect(link).to_be_visible()
        assert link.get_attribute("href").startswith("blob:")
        viewports(ana, "claim")
        ana.locator("#claims-reason").fill("Contrato social conferido na Receita")
        ana.get_by_role("button", name="Aprovar", exact=True).click()
        expect(ana.locator("#claims-detail-error")).to_contain_text("três conferências")
        for box in ana.locator("#claims-case input[type=checkbox]").all():
            box.check()
        ana.get_by_role("button", name="Aprovar", exact=True).click()
        expect(ana.locator("#claims-queue-status")).to_contain_text("Pedido aprovado")
        tab(ana, "Quem representa")
        expect(ana.locator("#representations-list")).to_contain_text("Posto Sintético")
        assert ana.locator("#representations-list button").count() == 0, "ending a representation needs its own permission"
        assert ana.evaluate("id => fetch('/v1/stations/' + id + '/profile').then(r => r.json())", STATION)["has_badge"] is True
        print("PASS: the employee reads the document and approves the request, and the station shows the badge")

        menu(owner, "Equipe")  # The list was read before the invitation was accepted.
        owner.get_by_role("button", name="Suspender", exact=True).click()
        owner.locator("#team-reason").fill("Fim do período de teste")
        owner.get_by_role("button", name="Confirmar", exact=True).click()
        expect(owner.locator("#team-members")).to_contain_text("Suspenso")
        menu(ana, "Moderação")
        expect(ana.locator("#view-login")).to_be_visible()
        menu(owner, "Auditoria")
        expect(owner.locator("#audit-list")).to_contain_text("Ana Revisora")
        viewports(owner, "audit")
        print("PASS: a suspension ends the access on the next click and the audit names the person")

        owner.locator("#main-nav summary", has_text="Números").click()
        menu(owner, "Fontes de dados")
        expect(owner.locator("#sources-rows")).to_contain_text("Preços semanais da ANP")
        viewports(owner, "sources")
        owner.set_viewport_size({"width": 360, "height": 900})
        names = owner.locator("#sources-rows th").evaluate_all("cells => cells.map(cell => cell.clientWidth)")
        assert len(names) > 10 and min(names) >= 140, names  # A name reads as words also on a phone.
        assert owner.locator("#view-sources thead").evaluate("head => head.offsetHeight") < 90, "a heading breaks inside its words"
        print("PASS: the owner reads the state of every data source, also on a phone")

        # What the search opens stays below the black bar, which has two lines here.
        # Where the page rests: on its way a smooth scroll passes good places.
        rest = """async title => {
          for (let still = 0, last = -1; still < 20; still = scrollY === last ? still + 1 : 0) { last = scrollY; await new Promise(requestAnimationFrame); }
          const box = title.getBoundingClientRect();
          return [document.querySelector('.portal-bar').getBoundingClientRect().bottom, box.top, box.bottom, innerHeight];
        }"""
        for words, title in (("Últimas ações", "Últimas ações"), ("Conceder benefício", "Contas")):
            owner.keyboard.press("/")
            owner.locator("#portal-query").fill(words)
            owner.keyboard.press("Enter")
            heading = owner.locator("main :is(h1, h2, h3):visible", has_text=re.compile("^" + title + "$")).first
            expect(heading).to_be_focused()
            edges = heading.evaluate(rest)
            assert edges == sorted(edges), (words, edges)
        expect(owner.locator(".portal-note")).to_contain_text("aparece aqui depois que você abre um registro")
        print("PASS: on a phone the search brings a title into view and says when a record must be opened first")
        assert not errors, errors
        browser.close()


# A price board as a driver would photograph it, drawn here: nobody took it.
BOARD = """<body style="margin:0;background:#8fa9bd"><div style="width:560px;margin:70px auto;padding:36px;background:#0c2f1c;color:#fff;font:700 52px sans-serif">
<p style="margin:0 0 28px;font-size:44px">POSTO FICTÍCIO %s</p>%s</div></body>"""
PRICES = {"ETHANOL": ("ETANOL", 3990), "GASOLINE_REGULAR": ("GASOLINA", 6190), "DIESEL_S10": ("DIESEL S10", 5890)}
VISITS = "/v1/admin/coins/reviews/"


def board(browser, name):
    page = browser.new_page(viewport={"width": 900, "height": 700})
    lines = "".join('<p style="display:flex;justify-content:space-between;margin:14px 0">%s<span>%s</span></p>' % (text, ("%.3f" % (milli / 1000)).replace(".", ",")) for text, milli in PRICES.values())
    page.set_content(BOARD % (name, lines))
    picture = page.screenshot(type="jpeg", quality=85)
    page.close()
    return picture


def collector(db, n, alias, credited=0):
    """A driver in the program; each credited visit paid 20 coins ten days ago."""
    db.execute("INSERT INTO accounts(id,alias,status,created_at) VALUES (%s,%s,'active',now()-interval '40 days')", (fixture_id(n), "conta-%d" % n))
    db.execute("INSERT INTO community_driver_aliases(account_id,alias) VALUES (%s,%s)", (fixture_id(n), alias))
    db.execute("INSERT INTO coin_accounts(account_id,joined_at,terms_version,terms_accepted_at,balance,updated_at) VALUES (%s,now()-interval '20 days','coins-terms-v1',now(),%s,now())", (fixture_id(n), 20 * credited))
    for at in range(credited):
        db.execute("""WITH v AS (INSERT INTO coin_visits(id,account_id,received_at,coin_day,coin_week,presence,external_camera,state,coins,flags,review_state,review_deadline,decided_by,decided_at,settle_after,settled_at,release_at,closed_at)
            SELECT gen_random_uuid(),%s,t,t::date,t::date-(extract(isodow FROM t)::int-1),'NEAR',false,'CREDITED',20,'{new-member}','APPROVED',t,'owner',t,t,t,t+interval '48 hours',t
            FROM (SELECT now()-interval '10 days' t) x RETURNING id,account_id,received_at)
            INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,visit_id,created_at) SELECT account_id,%s,'EARN',20,%s,id,received_at FROM v""", (fixture_id(n), at + 1, 20 * (at + 1)))


def waiting_visit(db, picture, n, driver, minutes, flags, presence="NEAR", unusual=False):
    """One photographed visit whose review ends in the given minutes."""
    visit, capture, station, digest = fixture_id(n), fixture_id(n + 100), fixture_id(n + 200), hashlib.sha256(picture).hexdigest()
    key = "f/" + secrets.token_hex(16) + ".jpg"
    store(key, picture, "image/jpeg")
    db.execute("INSERT INTO directory_stations(id,display_name,municipality_code,state,status) VALUES (%s,%s,'5103403','MT','ACTIVE')", (station, "Posto Fictício %d" % n))
    db.execute("""INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,expires_at,policy_version)
        VALUES (%s,'ref',%s,'image/jpeg',1,'x',%s,'READY',now()+interval '1 day','v1')""", (capture, capture, "q/" + capture))
    db.execute("INSERT INTO evidence_objects(id,session_id,final_key,source_sha256,sanitized_sha256,width,height,dhash,bound_capture_id) VALUES (%s,%s,%s,'x',%s,900,700,%s,%s)", (capture, capture, key, digest, n, capture))
    db.execute("INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at) VALUES (%s,%s,%s,'READY',now()+make_interval(mins=>%s))", (key, capture, digest, minutes))
    db.execute("""INSERT INTO community_photo_captures(id,contributor_ref,key_id,client_capture_id,station_id,issued_at,camera_expires_at,expires_at,policy_version,presence_band)
        VALUES (%s,'ref',%s,%s,%s,now(),now()+interval '2 minutes',now()+interval '1 day','photo-capture-community-v2',%s)""", (capture, capture, capture, station, presence))
    for product, (_, milli) in PRICES.items():
        observation = db.execute("""INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,evidence_id,received_at,claimed_captured_at,policy_version,photo_capture_id)
            VALUES (gen_random_uuid(),'ref',%s,%s,%s,'L',%s,'STANDARD','STANDARD',%s,now(),now(),'v1',%s) RETURNING id""", (capture + product, station, product, milli + (1500 if unusual and product == "DIESEL_S10" else 0), capture, capture)).fetchone()[0]
        db.execute("INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) VALUES (gen_random_uuid(),%s,1,'VALIDATED','v1')", (observation,))
        db.execute("INSERT INTO community_observation_signals(observation_id,proximity_band,recency_band,capture_flag,photo_signal,regional_band,policy_version) VALUES (%s,'X','X','X','X',%s,'v1')",
                   (observation, "DEVIANT" if unusual and product == "DIESEL_S10" else "TYPICAL"))
    db.execute("""INSERT INTO coin_visits(id,account_id,capture_id,station_id,received_at,coin_day,coin_week,presence,external_camera,state,coins,flags,review_state,review_deadline,settle_after,settled_at,release_at)
        SELECT %s,%s,%s,%s,t,t::date,t::date-(extract(isodow FROM t)::int-1),%s,%s,'PENDING',20,%s,'WAITING',now()+make_interval(mins=>%s),t,t,t+interval '48 hours'
        FROM (SELECT now()-interval '1 hour' t) x""", (visit, fixture_id(driver), capture, station, presence, "external-camera" in flags, flags, minutes))


READY = "Revisor de fotos"


def hire(owner, page, admin, role, name, account=""):
    """The owner invites one person with one role, who logs in. Gives the token
    that the page of this person sends with every command."""
    menu(owner, "Equipe")
    owner.get_by_role("button", name="Convidar pessoa").click()
    owner.locator("#team-name").fill(name)
    owner.get_by_label(role, exact=True).check()
    owner.locator("#team-account").fill(account)
    owner.locator("#team-reason").fill("Contratada para o painel")
    owner.get_by_role("button", name="Criar convite").click()
    expect(owner.locator("#team-invited")).to_be_visible()
    page.goto(admin + "/admin/login/")
    page.get_by_text("Recebi um convite para a equipe").click()
    page.locator("#invitation").fill(owner.locator("#team-invitation").input_value())
    page.get_by_role("button", name="Criar a minha chave").click()
    expect(page.locator("#personal-key-name")).to_have_text(name)
    page.locator("#personal-key-use").click()
    with page.expect_response(lambda answer: answer.url.endswith("/v1/admin/session") and answer.request.method == "POST") as session:
        page.locator("#login-form button[type=submit]").click()
    expect(page.locator("#session-fingerprint")).to_have_text(name)
    # The header is set before the security probe finishes and the role menu opens.
    expect(page.locator("#view-overview")).to_be_visible()
    return session.value.json()["csrf_token"]


def give(owner, name, role, on, reason):
    """The owner changes the roles of a person who already works here."""
    menu(owner, "Equipe")
    owner.locator("#team-members > li").filter(has_text=name).get_by_role("button", name="Mudar cargos").click()
    owner.locator("#team-form").get_by_label(re.compile("^" + role)).set_checked(on)
    owner.locator("#team-reason").fill(reason)
    owner.get_by_role("button", name="Salvar cargos").click()
    expect(owner.locator("#team-status")).to_contain_text("Cargos de " + name + " atualizados")


# What the server itself answers to this session, whatever the menu shows.
ANSWERS = """async ([id, csrf]) => {
    const call = async (method, path, body) => {
        const answer = await fetch('/v1/admin/coins/' + path, {method, body: body && JSON.stringify(body),
            headers: body ? {'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID(), 'X-Admin-CSRF': csrf} : {}});
        return answer.ok ? answer.status : (await answer.json()).error.code;
    };
    const reason = 'tentativa sem permissão';
    return [await call('GET', 'overview'), await call('GET', 'reviews'), await call('GET', 'reviews/' + id),
        await call('POST', `reviews/${id}/photo`, {reason}), await call('POST', `reviews/${id}/decide`, {reason, decision: 'approve'})];
}"""
REFUSED = ["admin.forbidden"] * 5


def compare(page, n):
    """Opens one visit and its photo."""
    page.locator("#coins-queue-list > li").filter(has_text="Posto Fictício %d" % n).get_by_role("button").click()
    page.get_by_role("button", name="Abrir foto").click()
    expect(page.locator("#coins-case canvas")).to_be_visible()


def photo_reviewers(origin, dsn, key):
    """BUC-BO-11: the owner approves and refuses alone, then hands the photos to
    people, new and old, and takes them back."""
    admin = origin.replace("//localhost", "//admin.localhost")
    errors = []
    with sync_playwright() as p, psycopg.connect(dsn, autocommit=True) as db:
        browser = p.chromium.launch(headless=True)
        collector(db, 41, "lago-2041-0001")
        for n, minutes, flag in ((51, 90, "similar-photo"), (52, 300, "new-member"), (53, 800, "sample"), (54, 900, "unusual-price"), (55, 1000, "new-member"), (56, 1100, "sample")):
            waiting_visit(db, board(browser, str(n)), n, 41, minutes, [flag], unusual=flag == "unusual-price")
        state = lambda n: db.execute("SELECT state,review_state,decided_by FROM coin_visits WHERE id=%s", (fixture_id(n),)).fetchone()
        owner, nina, otto = [browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR",
                                                 timezone_id="America/Cuiaba").new_page() for _ in range(3)]
        for page in (owner, nina, otto):
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.on("dialog", lambda dialog: dialog.accept())

        # The owner needs no role: the key opens everything.
        login(owner, admin, key)
        expect(owner.locator("#overview-list")).to_contain_text("2 vencem em menos de 6 horas")
        viewports(owner, "overview-photos")
        menu(owner, "Moedas")
        expect(owner.locator("#coins-queue-summary")).to_contain_text(re.compile(r"^6 visitas esperam análise\. A mais antiga chegou há 1 h.*A primeira foto vence em 1 h 2\d min\.$"))
        expect(owner.locator("#coins-queue-due")).to_contain_text("2 fotos vencem em menos de 6 horas")
        viewports(owner, "coins-warning")
        compare(owner, 51)
        owner.get_by_role("button", name="Aprovar visita").click()
        expect(owner.locator("#coins-queue-status")).to_have_text("Visita aprovada.")
        expect(owner.locator("#coins-queue-due")).to_contain_text("1 foto vence em menos de 6 horas")
        compare(owner, 52)
        owner.locator("#coins-reason").fill("A placa mostra outro preço")
        owner.get_by_role("button", name="Recusar visita").click()
        expect(owner.locator("#coins-queue-status")).to_contain_text("Visita recusada")
        expect(owner.locator("#coins-queue-due")).to_be_hidden()
        expect(owner.locator("#count-coin-reviews")).to_contain_text("4")
        assert state(51) == ("PENDING", "APPROVED", "owner") and state(52) == ("CLOSED", "REJECTED", "owner")
        print("PASS: the owner sees the time left, approves one photo and refuses another")

        # Otto already works here with another role. The server refuses him.
        menu(owner, "Equipe")
        owner.get_by_role("button", name="Criar cargo").click()
        owner.locator("#team-name").fill("Números de uso")
        owner.get_by_label("Uso: consultar", exact=True).check()
        owner.locator("#team-reason").fill("Cargo para acompanhar o uso")
        owner.get_by_role("button", name="Salvar cargo").click()
        expect(owner.locator("#team-roles")).to_contain_text("Números de uso")
        otto_token = hire(owner, otto, admin, "Números de uso", "Otto Antigo")
        link = otto.locator("#main-nav a[data-route='/admin/coins/']")
        expect(link).to_be_hidden()
        assert otto.evaluate(ANSWERS, [fixture_id(53), otto_token]) == REFUSED
        assert state(53)[1] == "WAITING"
        tab(owner, "Cargos")
        expect(owner.locator("#team-roles")).to_contain_text("Cargo pronto, ainda não criado")
        viewports(owner, "team-ready-role")
        tab(owner, "Pessoas")

        # The ready role reaches a new person in the form of the invitation.
        nina_token = hire(owner, nina, admin, READY + " (cargo pronto)", "Nina Nova")
        assert nina.locator("#main-nav a:visible").evaluate_all("links => links.map(a => a.dataset.route)") == ["/admin/overview/", "/admin/stations/", "/admin/coins/"]
        menu(nina, "Moedas")
        expect(nina.locator("#coins-account-section")).to_be_hidden()
        compare(nina, 53)
        nina.get_by_role("button", name="Aprovar visita").click()
        expect(nina.locator("#coins-queue-status")).to_have_text("Visita aprovada.")
        assert state(53)[:2] == ("PENDING", "APPROVED") and state(53)[2].startswith("member:")

        # And the person who already works here, without a new invitation.
        menu(owner, "Equipe")
        owner.locator("#team-members > li").filter(has_text="Otto Antigo").get_by_role("button", name="Mudar cargos").click()
        viewports(owner, "team-change-roles")
        give(owner, "Otto Antigo", READY, True, "Também vai conferir as fotos")
        menu(otto, "Início")
        expect(link).to_be_visible()
        menu(otto, "Moedas")
        compare(otto, 54)
        otto.locator("#coins-reason").fill("A bomba não aparece na foto")
        otto.get_by_role("button", name="Recusar visita").click()
        expect(otto.locator("#coins-queue-status")).to_contain_text("Visita recusada")
        assert state(54)[:2] == ("CLOSED", "REJECTED") and state(54)[2] != state(53)[2]
        assert db.execute("SELECT count(*) FROM backoffice_roles WHERE name=%s", (READY,)).fetchone()[0] == 1
        print("PASS: the ready role reaches a new and an existing employee in one short form, and each sees only the review")

        # Taken away, the next request of the open session is refused.
        nina.get_by_role("button", name="Atualizar fila").click()
        expect(nina.locator("#coins-queue-list > li")).to_have_count(2)
        compare(nina, 55)
        give(owner, "Nina Nova", READY, False, "Outra pessoa assumiu as fotos")
        nina.get_by_role("button", name="Aprovar visita").click()
        expect(nina.locator("#coins-detail-error")).to_have_text("Seu cargo não permite esta ação.")
        assert state(55) == ("PENDING", "WAITING", None)
        assert nina.evaluate(ANSWERS, [fixture_id(55), nina_token]) == REFUSED
        menu(nina, "Início")
        expect(nina.locator("#main-nav a[data-route='/admin/coins/']")).to_be_hidden()
        roles = db.execute("SELECT jsonb_array_length(before->'role_ids'), COALESCE(jsonb_array_length(after->'role_ids'),0) FROM admin_audit_events WHERE action='admin.team.member-edit' ORDER BY id DESC LIMIT 1").fetchone()
        assert roles == (1, 0), roles
        print("PASS: a role taken away stops the open session on the next request and the audit keeps both sides")
        assert not errors, errors
        browser.close()


def coins(origin, dsn, key):
    admin = origin.replace("//localhost", "//admin.localhost")
    errors, questions, photos = [], [], []
    with sync_playwright() as p, psycopg.connect(dsn, autocommit=True) as db:
        browser = p.chromium.launch(headless=True)
        collector(db, 21, "azul-2021-0001", 2)
        collector(db, 22, "mato-2022-0002", 3)
        collector(db, 23, "rita-2023-0003")
        waiting_visit(db, board(browser, "31"), 31, 21, 55, ["new-member"])
        waiting_visit(db, board(browser, "32"), 32, 21, 400, ["unusual-price", "external-camera"], unusual=True)
        waiting_visit(db, board(browser, "33"), 33, 22, 700, ["similar-photo"], "NO_PIN")
        waiting_visit(db, board(browser, "34"), 34, 22, 900, ["sample"])
        waiting_visit(db, board(browser, "35"), 35, 23, 1200, ["new-member"])
        state = lambda n: db.execute("SELECT state,review_state FROM coin_visits WHERE id=%s", (fixture_id(n),)).fetchone()

        owner, rita = [browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR",
                                           timezone_id="America/Cuiaba").new_page() for _ in range(2)]
        for page in (owner, rita):
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.on("console", lambda message: errors.append(message.text) if "Content Security Policy" in message.text else None)
            page.on("dialog", lambda dialog: (questions.append(dialog.message), dialog.accept()))
            page.on("response", lambda response: photos.append(response) if response.url.endswith("/photo") else None)
        login(owner, admin, key)
        expect(owner.locator("#overview-list")).to_contain_text("5Visitas com moedas para analisar")
        hire(owner, rita, admin, READY + " (cargo pronto)", "Rita Revisora", fixture_id(23))
        assert rita.locator("#main-nav a:visible").evaluate_all("links => links.map(a => a.dataset.route)") == ["/admin/overview/", "/admin/stations/", "/admin/coins/"]
        assert rita.evaluate("id => fetch('/v1/admin/coins/accounts/' + id).then(r => r.status)", fixture_id(21)) == 403

        menu(rita, "Moedas")
        rows = rita.locator("#coins-queue-list > li")
        expect(rows).to_have_count(5)
        assert [row.split("\n")[0] for row in rows.all_inner_texts()] == ["Posto Fictício %d · MT" % n for n in (31, 32, 33, 34, 35)], "the first photo to expire comes first"
        expect(rows.first).to_contain_text(re.compile("Faltam 5[45] min"))
        expect(rita.locator("#coins-enabled")).to_have_text("desligado")
        expect(rita.locator("#coins-pending")).to_have_text("100")
        expect(rita.locator("#coins-account-section")).to_be_hidden()
        viewports(rita, "coins-queue")

        tab(rita, "Programa")
        viewports(rita, "coins-program")
        tab(rita, "Visitas")
        opened = lambda: db.execute("SELECT count(*) FROM admin_audit_events WHERE action='admin.coin-review.photo'").fetchone()[0]
        rows.nth(1).get_by_role("button").click()
        case = rita.locator("#coins-case")
        prices = rita.locator(".coins-prices > div")
        expect(prices).to_have_count(3)
        for row, noted in zip(prices.all_inner_texts(), (True, False, False)):
            assert ("7,390 por litro" in row) == ("fora do normal da região" in row.lower()) == noted, row
        rita.get_by_role("button", name="Aprovar visita").click()
        expect(rita.locator("#coins-detail-error")).to_contain_text("Abra a foto")
        assert opened() == 0 and not photos
        rita.get_by_role("button", name="Abrir foto").click()
        canvas = case.locator("canvas")
        expect(canvas).to_be_visible()
        assert opened() == 1 and len(photos) == 1 and photos[0].headers["cache-control"] == "no-store"
        assert canvas.evaluate("""c => { const d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data; let light = 0;
            for (let i = 0; i < d.length; i += 4) light += d[i] > 200 && d[i + 1] > 200 && d[i + 2] > 200; return [c.width, c.height, light > 2000]; }""") == [900, 700, True]
        assert "blob:" not in rita.content() and "data:image" not in rita.content(), "the photo has no address"
        viewports(rita, "coins-visit")
        rita.get_by_role("button", name="Ver no tamanho real").click()
        assert canvas.evaluate("c => c.getBoundingClientRect().width") == 900
        assert rita.evaluate("document.documentElement.scrollWidth <= innerWidth")
        rita.get_by_role("button", name="Aprovar visita").click()
        expect(rita.locator("#coins-queue-status")).to_have_text("Visita aprovada.")
        expect(rows).to_have_count(4)
        assert state(32) == ("PENDING", "APPROVED")
        print("PASS: the reviewer opens an audited photo without an address, compares it with the prices and approves")

        # The photo leaves while the visit is open.
        rows.first.get_by_role("button").click()
        expect(case).to_contain_text("Posto Fictício 31")
        db.execute("UPDATE coin_visits SET review_deadline=now() WHERE id=%s", (fixture_id(31),))
        rita.get_by_role("button", name="Abrir foto").click()
        expect(case).to_contain_text("A foto venceu ou foi apagada")
        expect(rita.get_by_role("button", name="Aprovar visita")).to_have_count(0)
        viewports(rita, "coins-expired")
        rita.locator("#coins-reason").fill("Ninguém comparou a placa a tempo")
        rita.get_by_role("button", name="Recusar visita").click()
        expect(rita.locator("#coins-queue-status")).to_contain_text("Visita recusada")
        assert state(31) == ("CLOSED", "REJECTED") and db.execute("SELECT balance FROM coin_accounts WHERE account_id=%s", (fixture_id(21),)).fetchone()[0] == 40
        # Nobody decides the own visit.
        rows.filter(has_text="Posto Fictício 35").get_by_role("button").click()
        expect(case).to_contain_text("conta ligada a você")
        expect(rita.get_by_role("button", name="Recusar visita")).to_have_count(0)
        viewports(rita, "coins-own")
        # Rita keeps a visit open while the owner marks fraud on another one.
        rows.filter(has_text="Posto Fictício 34").get_by_role("button").click()
        expect(case).to_contain_text("Posto Fictício 34")

        menu(owner, "Moedas")
        owner.locator("#coins-queue-list > li").filter(has_text="Posto Fictício 33").get_by_role("button").click()
        owner.get_by_role("button", name="Ver conta no programa").click()
        expect(owner.locator("#coins-account")).to_contain_text("60 moedas")
        viewports(owner, "coins-account")
        tab(owner, "Visitas")
        owner.get_by_role("button", name="Marcar fraude").click()
        owner.locator("#coins-reason").fill("Mesma placa enviada por dois postos")
        owner.get_by_role("button", name="Confirmar fraude").click()
        expect(owner.locator("#coins-detail-error")).to_contain_text("1 a 3.650 dias")
        owner.locator("#coins-fraud-days").fill("90")
        viewports(owner, "coins-fraud")
        owner.get_by_role("button", name="Confirmar fraude").click()
        expect(owner.locator("#coins-queue-status")).to_contain_text("Fraude registrada: 2 visitas encerradas, 60 moedas retiradas e conta suspensa até")
        assert state(33) == ("CLOSED", "FRAUD") and state(34) == ("CLOSED", "EXPIRED"), (state(33), state(34))

        rita.locator("#coins-reason").fill("A placa mostra outro preço")
        rita.get_by_role("button", name="Recusar visita").click()
        expect(rita.locator("#coins-detail-error")).to_contain_text("já foi decidida ou encerrada")
        expect(case).to_contain_text("não muda mais")
        expect(rows).to_have_count(1)
        viewports(rita, "coins-closed")
        print("PASS: an expired photo, the own visit and a visit closed by somebody else say so")

        tab(owner, "Conta")
        owner.locator("#coins-account-id").fill(fixture_id(22))
        owner.get_by_role("button", name="Consultar conta").click()
        account = owner.locator("#coins-account")
        expect(account).to_contain_text("Suspensa por fraude desde")
        expect(account).to_contain_text("0 moedas")
        owner.locator("#coins-suspension-reason").fill("Caso explicado pelo motorista")
        owner.get_by_role("button", name="Encerrar a suspensão").click()
        expect(owner.locator("#coins-account-status")).to_have_text("Suspensão encerrada.")
        expect(account).to_contain_text("Encerrada em")
        viewports(owner, "coins-lifted")
        menu(owner, "Auditoria")
        expect(owner.locator("#audit-list")).to_contain_text("Suspensão no programa de moedas alterada")
        print("PASS: the owner marks fraud, reads the account and lifts its suspension")
        assert len(questions) == 5 and questions[2].count("90 dias") == 1, questions
        assert not errors, errors
        browser.close()


def companies(origin, dsn, key):
    admin = origin.replace("//localhost", "//admin.localhost")
    with psycopg.connect(dsn, autocommit=True) as db:
        # Companies as they are stored; their own commands are tested by their module.
        with db.transaction():
            db.execute("SET LOCAL session_replication_role=replica")
            for n, name, state, reason in ((7, "Transportes São João", "ACTIVE", ""), (8, "Frota do Norte", "SUSPENDED", "BILLING"), (9, "Agro Sul", "PENDING_SETUP", "")):
                db.execute("""INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,revision,suspension_reason)
                    VALUES (%s,TRUE,%s,'America/Cuiaba','{OTHER}',%s,2,%s)""", (fixture_id(n), name, state, reason))
                db.execute("INSERT INTO org_platform_index(org_id,state,pilot,approved) VALUES (%s,%s,TRUE,%s)", (fixture_id(n), state, state != "PENDING_SETUP"))
    errors = []
    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        owner = browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR",
                                    timezone_id="America/Cuiaba").new_page()
        owner.on("pageerror", lambda error: errors.append(str(error)))
        questions = []
        owner.on("dialog", lambda dialog: (questions.append(dialog.message), dialog.accept()))
        login(owner, admin, key)
        menu(owner, "Empresas")
        expect(owner.locator("#pilots-list")).to_contain_text("Agro Sul")
        tab(owner, "Todas as empresas")
        rows = owner.locator("#companies-list > li")
        expect(rows).to_have_count(3)
        expect(rows.filter(has_text="Frota do Norte")).to_contain_text("Suspensa (Cobrança)")
        owner.get_by_label("Parte do nome").fill("sao joao")
        owner.get_by_label("Parte do nome").press("Enter")
        expect(rows).to_have_count(1)
        owner.get_by_role("button", name="Suspender Transportes São João").press("Enter")
        expect(owner.get_by_label("Tipo de motivo")).to_be_focused()
        owner.get_by_label("Tipo de motivo").select_option("TERMS")
        owner.get_by_label("Motivo por escrito").fill("Termos vencidos e sem resposta")
        viewports(owner, "companies")
        owner.get_by_role("button", name="Suspender empresa").click()
        expect(owner.locator("#companies-status")).to_have_text("Transportes São João suspensa.")
        expect(rows).to_contain_text("Suspensa (Termos de uso)")
        expect(owner.get_by_role("button", name="Reativar Transportes São João")).to_be_focused()
        with psycopg.connect(dsn) as db:
            assert db.execute("SELECT state,suspension_reason,revision FROM organizations WHERE org_id=%s", (COMPANY,)).fetchone() == ("SUSPENDED", "TERMS", 3)
            # Another command reached the company while this screen was open.
            db.execute("SET session_replication_role=replica")
            db.execute("UPDATE organizations SET revision=4 WHERE org_id=%s", (COMPANY,))
        for revision, expected in ((4, "A empresa mudou"), (5, "reativada")):
            owner.get_by_role("button", name="Reativar Transportes São João").click()
            owner.get_by_label("Motivo por escrito").fill("Termos aceitos pelo proprietário")
            owner.get_by_role("button", name="Reativar empresa").click()
            expect(owner.locator("#companies-error" if revision == 4 else "#companies-status")).to_contain_text(expected)
        expect(rows).to_contain_text("Ativa")
        print("PASS: the owner finds a company, suspends it, is told that it changed and reactivates it")
        assert [q.split("?")[0] for q in questions] == ["Suspender Transportes São João"] + ["Reativar Transportes São João"] * 2, questions
        assert not errors, errors
        browser.close()


def team(origin, dsn, key):
    """The review of coins needs the employees of the first part."""
    exercise(origin, dsn, key)
    coins(origin, dsn, key)


def agenda(origin, dsn, key):
    admin = origin.replace("//localhost", "//admin.localhost")
    brasilia = timezone(timedelta(hours=-3))
    first, second = [(datetime.now(brasilia) + timedelta(days=days)).date() for days in (1, 3)]
    errors = []
    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        # The computer is one hour behind Brasília: the agenda must not care.
        owner = browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR",
                                    timezone_id="America/Cuiaba").new_page()
        owner.on("pageerror", lambda error: errors.append(str(error)))
        owner.on("dialog", lambda dialog: dialog.accept())
        login(owner, admin, key)
        menu(owner, "Agenda do fórum")
        expect(owner.locator("#agenda-status")).to_contain_text("Nenhum post agendado")
        viewports(owner, "agenda-empty")
        days, status, desk = owner.locator("#agenda-days"), owner.locator("#agenda-status"), owner.locator("#agenda-write")

        def write(title, format_name, day, time):
            owner.get_by_role("button", name="Escrever post").click()
            expect(owner.locator("#agenda-write-title")).to_be_focused()
            desk.get_by_label("Título", exact=True).fill(title)
            desk.get_by_label("Resumo, para a lista do fórum").fill("O que mudou nos preços e o que isso significa para quem abastece toda semana.")
            owner.locator("#agenda-body").fill("O que os números mostram\n\nA média da semana subiu. Os dados são sintéticos e servem só para o teste.\n\n"
                                               "- Primeiro ponto da lista\n- Segundo ponto da lista\n\nFonte: dados sintéticos.")
            desk.get_by_label("Formato").select_option(label=format_name)
            desk.get_by_label("Guia ou ferramenta do site no fim do post").select_option("/guias/pesquisa-anp/")
            desk.get_by_label("Dia", exact=True).fill(day.isoformat())
            desk.get_by_label("Hora de Brasília").fill(time)

        write("Relatório: o preço do etanol na semana", "Relatório estatístico", first, "09:00")
        expect(owner.locator("#agenda-paper h5")).to_have_text("O que os números mostram")
        expect(owner.locator("#agenda-paper li")).to_have_count(2)
        expect(owner.locator("#agenda-date-text")).to_contain_text("às 09:00, no horário de Brasília")
        viewports(owner, "agenda-write")
        owner.get_by_role("button", name="Agendar post").click()
        expect(status).to_contain_text("Agendado")
        write("Como uma frota controla o gasto com diesel", "Artigo", second, "08:00")
        owner.get_by_role("button", name="Agendar post").click()
        expect(days.locator(".agenda-post")).to_have_count(2)
        write("A nova regra do ICMS em fevereiro", "Notícia", second, "18:30")
        owner.get_by_role("button", name="Agendar post").click()
        expect(days.locator(".agenda-day")).to_have_count(2)
        expect(owner.locator("#agenda-waiting")).to_have_text("3")
        with psycopg.connect(dsn) as db:
            assert db.execute("SELECT publish_at,format,state FROM forum_post_schedules ORDER BY publish_at").fetchall() == [
                (datetime(day.year, day.month, day.day, hour, minute, tzinfo=brasilia), kind, "SCHEDULED")
                for day, hour, minute, kind in ((first, 9, 0, "REPORT"), (second, 8, 0, "ARTICLE"), (second, 18, 30, "NEWS"))]
            assert db.execute("SELECT DISTINCT kind,landing_route,comments_enabled,publication_state FROM forum_posts").fetchall() == [("EDITORIAL", "/guias/pesquisa-anp/", True, "DRAFT")]
            # The text changes in another screen after the date was chosen.
            db.execute("UPDATE forum_posts SET revision=revision+1 WHERE title LIKE 'A nova regra%'")
        print("PASS: the owner writes three posts and each one gets its day and hour of Brasília")

        menu(owner, "Fórum")
        menu(owner, "Agenda do fórum")
        changed = days.locator(".agenda-post", has_text="A nova regra")
        expect(changed.locator(".error")).to_contain_text("O texto mudou depois do agendamento")
        expect(owner.locator("#agenda-attention")).to_have_text("1")
        viewports(owner, "agenda")
        changed.get_by_role("button", name="Editar ou mudar a data").click()
        expect(desk.get_by_label("Hora de Brasília")).to_have_value("18:30")
        desk.get_by_label("Hora de Brasília").fill("19:00")
        owner.get_by_role("button", name="Agendar post").click()
        expect(changed.locator("time")).to_have_text("19:00")
        expect(changed.locator(".error")).to_have_count(0)

        days.locator(".agenda-post", has_text="Como uma frota").get_by_role("button", name="Tirar da agenda").click()
        expect(status).to_contain_text("continua nos rascunhos")
        expect(days.locator(".agenda-post")).to_have_count(2)
        tab(owner, "Rascunhos")
        expect(owner.locator("#agenda-drafts > li")).to_have_count(1)
        viewports(owner, "agenda-drafts")
        # The search leaves a text that is being written, and a draft opens the desk again.
        owner.get_by_role("button", name="Escrever post").click()
        owner.locator("#portal-query").fill("Rascunhos sem data")
        owner.keyboard.press("Enter")
        expect(owner.locator("#agenda-drafts-title")).to_be_visible()
        expect(desk).to_be_hidden()
        # By the keyboard: the page still scrolls to what the search opened.
        owner.get_by_role("button", name="Continuar: Como uma frota").press("Enter")
        expect(desk.get_by_label("Título", exact=True)).to_be_visible()
        expect(desk.get_by_label("Título", exact=True)).to_have_value("Como uma frota controla o gasto com diesel")
        owner.get_by_role("button", name="Voltar para a agenda").click()
        expect(desk).to_be_hidden()
        tab(owner, "Agendados")
        days.locator(".agenda-post", has_text="Relatório:").get_by_role("button", name="Publicar agora").click()
        expect(status).to_contain_text("já está no app")
        with psycopg.connect(dsn) as db:
            assert db.execute("SELECT title FROM forum_posts WHERE publication_state='PUBLISHED'").fetchall() == [("Relatório: o preço do etanol na semana",)]
            assert db.execute("SELECT state,count(*) FROM forum_post_schedules GROUP BY 1 ORDER BY 1").fetchall() == [("PUBLISHED", 1), ("SCHEDULED", 1)]

        # The older page of the forum reads the same posts and can edit them.
        menu(owner, "Fórum")
        expect(owner.locator("#view-forum")).to_contain_text("Relatório: o preço do etanol na semana")
        assert "undefined" not in owner.locator("#view-forum").inner_text()
        print("PASS: a changed text is approved again, one post leaves the agenda and one is published now")
        assert not errors, errors
        browser.close()


class Authenticator:
    """The application on the phone (RFC 6238). The server takes each time step
    once and one ahead of its clock, so a second code may take some seconds."""

    def __init__(self, shown):
        self.secret, self.step = base64.b32decode(shown.replace(" ", "")), 0

    def code(self):
        self.step = max(self.step + 1, int(time.time() // 30))
        while self.step > time.time() // 30 + 1:
            time.sleep(1)
        digest = hmac.digest(self.secret, self.step.to_bytes(8, "big"), "sha1")
        start = digest[-1] & 15
        return "%06d" % ((int.from_bytes(digest[start:start + 4], "big") & 0x7FFFFFFF) % 1_000_000)


def send_key(page, admin, key):
    page.goto(admin + "/admin/login/")
    expect(page.locator("#login-code")).to_be_hidden()
    page.locator("#admin-key").fill(key)
    page.locator("#login-form button[type=submit]").click()


def send_code(page, code):
    page.locator("#login-code").fill(code)
    page.locator("#login-form button[type=submit]").click()


def start_factor(page, key):
    """The page after the start: nothing is active yet, everything is shown."""
    menu(page, "Segurança")
    expect(page.locator("#security-status")).to_contain_text("Desativada")
    page.get_by_label("Sua chave de administração, de novo").fill(key)
    page.get_by_role("button", name="Começar").click()
    expect(page.locator("#security-codes")).to_be_visible()
    codes = page.locator("#security-recovery").inner_text().split()
    assert len(set(codes)) == 10, "ten recovery codes before the activation"
    return Authenticator(page.locator("#security-secret").input_value()), codes


def confirm_factor(page, phone):
    page.locator("#security-code").fill(phone.code())
    page.get_by_role("button", name="Confirmar", exact=True).click()
    expect(page.locator("#security-status")).to_contain_text("Ativada")


def reset_factor(dsn):
    """The command of the operator, with the database role of the server."""
    with ordinary_runtime(dsn) as runtime_dsn:
        env = {k: v for k, v in os.environ.items() if not k.startswith("ANPFUEL_")}
        env.update(ANPFUEL_ENV="development", ANPFUEL_DATABASE_URL=runtime_dsn)
        return subprocess.run(["go", "run", "./cmd/ops", "second-factor", "reset", "--owner", "--operator", "panel-test", "--reason", "lost the authenticator"],
                              cwd=ROOT / "backend", env=env, check=True, stdout=subprocess.PIPE, text=True).stdout


def factor(origin, dsn, key):
    admin = origin.replace("//localhost", "//admin.localhost")
    errors = []

    def state():
        with psycopg.connect(dsn) as db:
            return db.execute("SELECT confirmed_at IS NOT NULL FROM admin_second_factors").fetchall()

    def logout(page):
        with page.expect_response(lambda answer: answer.url == admin + "/v1/admin/session" and answer.request.method == "DELETE") as session:
            page.locator("#logout-button").click()
        assert session.value.status == 204
        expect(page.locator("#view-login")).to_be_visible()

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        owner, other = [browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR",
                                            timezone_id="America/Cuiaba").new_page() for _ in range(2)]
        for page in (owner, other):
            page.on("pageerror", lambda error: errors.append(str(error)))

        login(other, admin, key)
        login(owner, admin, key)
        menu(owner, "Segurança")
        viewports(owner, "security-off")
        owner.locator("#security-key").fill("abv_admin_" + secrets.token_urlsafe(32))
        owner.get_by_role("button", name="Começar").click()
        expect(owner.locator("#security-error")).to_contain_text("Chave recusada")
        assert state() == [], "a wrong key starts nothing"
        phone, recovery = start_factor(owner, key)
        assert state() == [(False,)], "the recovery codes come before the activation"
        viewports(owner, "security-start")
        confirm_factor(owner, phone)
        assert state() == [(True,)]
        expect(owner.locator("#security-codes")).to_be_visible()
        expect(owner.locator("#security-secret")).to_be_hidden()
        viewports(owner, "security-on")
        menu(owner, "Início")
        assert recovery[0] not in owner.content() and owner.locator("#security-secret").input_value() == ""
        menu(owner, "Segurança")
        expect(owner.locator("#security-status")).to_contain_text("Restam 10 códigos")
        menu(other, "Auditoria")
        expect(other.locator("#view-login")).to_be_visible()
        print("PASS: the owner keeps the recovery codes, activates the factor, and the other session ends")

        logout(owner)
        send_key(owner, admin, key)
        expect(owner.locator("#login-error")).to_contain_text("Informe o código")
        viewports(owner, "login-code")
        right = phone.code()
        send_code(owner, "%06d" % ((int(right) + 1) % 1_000_000))
        expect(owner.locator("#login-error")).to_contain_text("Código recusado")
        expect(owner.locator("#login-code")).to_have_value("")
        send_code(owner, right[:3] + " " + right[3:])
        expect(owner.locator("#view-overview")).to_be_visible()
        assert owner.locator("#admin-key").input_value() == ""
        logout(owner)
        send_key(owner, admin, key)
        send_code(owner, right)
        expect(owner.locator("#login-error")).to_contain_text("Código recusado")
        print("PASS: the login asks for the code, refuses a wrong one, and takes the right one once")

        send_code(owner, recovery[0])
        expect(owner.locator("#view-overview")).to_be_visible()
        send_key(other, admin, key)
        send_code(other, recovery[0])
        expect(other.locator("#login-error")).to_contain_text("Código recusado")
        menu(owner, "Segurança")
        expect(owner.locator("#security-status")).to_contain_text("Restam 9 códigos")
        print("PASS: a recovery code opens the panel once")

        owner.locator("#security-code").fill(recovery[1])
        owner.get_by_role("button", name="Desativar").click()
        expect(owner.locator("#security-status")).to_contain_text("Desativada")
        assert state() == []
        login(other, admin, key)
        print("PASS: the owner turns the factor off and the key alone opens the panel")

        phone, _ = start_factor(owner, key)
        confirm_factor(owner, phone)
        assert "second factor removed" in reset_factor(dsn) and state() == []
        menu(owner, "Auditoria")
        expect(owner.locator("#view-login")).to_be_visible()
        login(owner, admin, key)
        menu(owner, "Auditoria")
        for name in ("iniciada", "ativada", "desativada", "removida no servidor"):
            expect(owner.locator("#audit-list")).to_contain_text("Verificação em duas etapas " + name)
        for name in ("Código recusado", "Código já usado, recusado", "Código de recuperação usado", "Chave certa sem código"):
            expect(owner.locator("#audit-list")).to_contain_text(name)
        expect(owner.locator("#audit-list")).to_contain_text("operator panel-test: lost the authenticator")
        assert "undefined" not in owner.locator("#audit-list").inner_text()
        print("PASS: the operator resets the factor, the session ends and the audit tells the story")

        phone, _ = start_factor(owner, key)
        confirm_factor(owner, phone)

        def without_key(plain_origin, _dsn):
            plain = plain_origin.replace("//localhost", "//admin.localhost")
            assert state() == [(True,)], "the person is still enrolled"
            login(owner, plain, key)
            assert "Segurança" not in owner.locator("#main-nav").inner_text()
            assert owner.evaluate("fetch('/v1/admin/second-factor').then(r => r.status)") == 404
            owner.evaluate("history.pushState({}, '', '/admin/security/'); dispatchEvent(new PopStateEvent('popstate'))")
            expect(owner.locator("#view-overview")).to_be_visible()
            expect(owner.locator("#view-security")).to_be_hidden()
            viewports(owner, "security-absent")

        run(dsn, without_key, hashlib.sha256(key.encode()).hexdigest(), NO_COMPANIES)
        print("PASS: without the sealing key the login is the old one, also for an enrolled person")
        assert not errors, errors
        browser.close()


def defence(origin, dsn, key):
    """BUC-BO-16: the owner sees a flood, lets the defence act, releases and stops it."""
    admin = origin.replace("//localhost", "//admin.localhost")
    errors = []
    trust = ssl._create_unverified_context()  # The certificate of this loopback proxy is new in each run.

    def read(client):
        request = urllib.request.Request(origin + "/v1/community/drivers/ranking", headers={"X-Forwarded-For": client})
        try:
            with urllib.request.urlopen(request, context=trust, timeout=15) as answer:
                return answer.status
        except urllib.error.HTTPError as refused:
            assert refused.code != 429 or int(refused.headers["Retry-After"]) >= 1
            return refused.code

    def flood(client, times):
        with ThreadPoolExecutor(8) as pool:
            return list(pool.map(read, [client] * times))

    def again(page, condition):
        """The API writes its state every few seconds; the page reads when a person asks."""
        limit = time.monotonic() + 40
        while not condition():
            assert time.monotonic() < limit, page.locator("#view-defense").inner_text()
            page.wait_for_timeout(1500)
            page.locator("#defense-refresh").click()

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        owner = browser.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 1000}, locale="pt-BR", timezone_id="America/Cuiaba").new_page()
        owner.on("pageerror", lambda error: errors.append(str(error)))
        owner.on("dialog", lambda dialog: dialog.accept())
        state, status = owner.locator("#defense-state"), owner.locator("#defense-status")
        text = lambda name: owner.locator("#defense-" + name).inner_text()
        confirmed = lambda text="Servidor principal: confirmado às": expect(status).to_contain_text(text, timeout=40_000)

        login(owner, admin, key)
        menu(owner, "Defesa")
        expect(state).to_have_text("Desligada")
        assert 429 not in flood("198.18.200.1", 700)
        viewports(owner, "defense-off")
        tab(owner, "Modo")
        owner.get_by_role("button", name="Mudar para “Só observar”").click()
        confirmed()
        expect(state).to_have_text("Vigiando")
        assert 429 not in flood("198.18.200.2", 700)
        tab(owner, "Agora")
        again(owner, lambda: "Enxurrada de consultas de uma conexão" in text("open"))
        owner.locator("#defense-open").get_by_role("button", name="Enxurrada de consultas de uma conexão").click()
        expect(owner.locator("#defense-case")).to_contain_text("Teria sido desacelerada")
        assert "198.18." not in owner.content()
        viewports(owner, "defense-incident")
        owner.get_by_role("button", name="Alarme falso").click()
        expect(status).to_have_text("Resposta guardada.")
        tab(owner, "Agora")
        owner.locator("#defense-open").get_by_role("button", name="Enxurrada de consultas de uma conexão").click()
        expect(owner.locator("#defense-case")).to_be_visible()  # The one already open opens again.
        assert read("198.18.200.2") != 429
        print("PASS: off counts nothing; observing names a flood and slows nobody")

        tab(owner, "Modo")
        owner.get_by_role("button", name="Mudar para “Agir”").click()
        confirmed()
        assert 429 in flood("198.18.200.3", 1500)
        tab(owner, "Medidas em vigor")
        again(owner, lambda: "Conexão" in text("holds"))
        assert read("198.18.200.4") != 429
        viewports(owner, "defense-measures")
        owner.locator("#defense-holds").get_by_role("button", name="Liberar", exact=True).click()
        confirmed("Pedido enviado. Feito.")
        expect(owner.locator("#defense-holds-status")).to_have_text("Ninguém está desacelerado agora.")
        assert 429 not in flood("198.18.200.3", 5)
        print("PASS: only the flooding client is slowed, and one button releases it")

        assert 429 in flood("198.18.200.5", 1500)
        owner.locator("#defense-stop").click()
        confirmed()
        expect(state).to_have_text("Desligada")
        assert 429 not in flood("198.18.200.5", 200)
        viewports(owner, "defense-stopped")
        menu(owner, "Auditoria")
        for action in ("Modo da defesa mudado", "Conexão liberada na defesa", "Incidente da defesa avaliado"):
            expect(owner.locator("#view-audit")).to_contain_text(action)
        with psycopg.connect(dsn) as db:
            stored = " ".join(str(row) for table in ("defense_incidents", "defense_instances", "defense_orders", "admin_audit_events") for row in db.execute("SELECT to_jsonb(t) FROM " + table + " t"))
            assert "198.18." not in stored
        print("PASS: one button stops everything, the audit names each order and no address was stored")
        assert not errors, errors
        browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    parser.add_argument("--only", choices=("team", "reviewers", "companies", "agenda", "factor", "defence"))
    options = parser.parse_args()
    SCREENSHOTS = options.screenshots
    if SCREENSHOTS:
        SCREENSHOTS.mkdir(parents=True, exist_ok=True)
    admin_key = "abv_admin_" + secrets.token_urlsafe(32)
    digest = hashlib.sha256(admin_key.encode()).hexdigest()
    runs = {
        "team": (team, {"ANPFUEL_ENTERPRISE_ENABLED": "false", "ANPFUEL_ENTERPRISE_BILLING_ENABLED": "false", "ANPFUEL_STATION_CLAIMS_ENABLED": "true",
                        **{"ANPFUEL_R2_" + name: value for name, value in STORAGE.items()}}),
        "reviewers": (photo_reviewers, {"ANPFUEL_ENTERPRISE_ENABLED": "false", "ANPFUEL_ENTERPRISE_BILLING_ENABLED": "false",
                                        **{"ANPFUEL_R2_" + name: value for name, value in STORAGE.items()}}),
        # Export storage is HTTPS only, so this run has no storage.
        "companies": (companies, {"ANPFUEL_ENTERPRISE_BILLING_ENABLED": "false"}),
        "agenda": (agenda, {"ANPFUEL_ENTERPRISE_ENABLED": "false", "ANPFUEL_ENTERPRISE_BILLING_ENABLED": "false", "ANPFUEL_FORUM_ENABLED": "true"}),
        "factor": (factor, {**NO_COMPANIES, "ANPFUEL_ADMIN_TOTP_KEY": base64.b64encode(secrets.token_bytes(32)).decode()}),
        # The policy of the Go tests: small numbers that are not the ones in use.
        "defence": (defence, {**NO_COMPANIES, "ANPFUEL_DEFENSE_MODE": "act",
                              "ANPFUEL_DEFENSE_POLICY": (ROOT / "backend/internal/modules/defense/defensetest/policy.go").read_text().split("`")[1]}),
    }
    for name, (checks, settings) in runs.items():
        if options.only in (None, name):
            with disposable_database() as test_dsn:
                run(test_dsn, lambda origin, dsn: checks(origin, dsn, admin_key), digest, settings)
