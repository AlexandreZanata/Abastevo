#!/usr/bin/env python3
"""The backoffice in a real browser: the owner gives an employee limited access,
who moderates a report and decides a station request with its document. In a
second run, with Abastevo Empresas on, the owner suspends a company and
reactivates it.

Uses the real API, a disposable PostGIS and a disposable loopback S3 (the
ANPFUEL_TEST_STORAGE_* values). Build business-web and admin-web first.
"""
import argparse
import hashlib
import os
import re
from pathlib import Path
import secrets
import subprocess
import tempfile

import psycopg
from playwright.sync_api import expect, sync_playwright

from browser import disposable_database, run

SCREENSHOTS = None
PDF = b"%PDF-1.4\n" + b"documento sintetico\n" * 2000 + b"%%EOF\n"
STORAGE = {name: os.environ["ANPFUEL_TEST_STORAGE_" + name] for name in ("ENDPOINT", "BUCKET", "REGION", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY")}


def fixture_id(n):
    return "7b0e2a54-0000-4000-8000-%012d" % n


ACCOUNT, STATION, CLAIM, PROOF, COMMENT, CASE, COMPANY = map(fixture_id, range(1, 8))


def store(key):
    """One PUT; the credentials never reach the command line."""
    with tempfile.TemporaryDirectory() as directory:
        body, config = Path(directory, "body"), Path(directory, "curl")
        body.write_bytes(PDF)
        config.write_text('user = "%s:%s"\n' % (STORAGE["ACCESS_KEY_ID"], STORAGE["SECRET_ACCESS_KEY"]))
        subprocess.run(["curl", "-sSf", "-K", config, "--aws-sigv4", "aws:amz:" + STORAGE["REGION"] + ":s3", "-H", "Content-Type: application/pdf",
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
        expect(owner.locator("#team-members")).to_contain_text("Convite enviado")
        viewports(owner, "team")
        print("PASS: the owner creates a role and invites an employee")

        ana.goto(admin + "/admin/login/")
        ana.get_by_text("Recebi um convite para a equipe").click()
        ana.locator("#invitation").fill(invitation)
        ana.get_by_role("button", name="Criar a minha chave").click()
        expect(ana.locator("#personal-key-name")).to_have_text("Ana Revisora")
        ana.locator("#personal-key-use").click()
        ana.locator("#login-form button[type=submit]").click()
        expect(ana.locator("#session-fingerprint")).to_have_text("Ana Revisora")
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


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    SCREENSHOTS = parser.parse_args().screenshots
    if SCREENSHOTS:
        SCREENSHOTS.mkdir(parents=True, exist_ok=True)
    admin_key = "abv_admin_" + secrets.token_urlsafe(32)
    with disposable_database() as test_dsn:
        run(test_dsn, lambda origin, dsn: exercise(origin, dsn, admin_key), hashlib.sha256(admin_key.encode()).hexdigest(),
            {"ANPFUEL_ENTERPRISE_ENABLED": "false", "ANPFUEL_ENTERPRISE_BILLING_ENABLED": "false", "ANPFUEL_STATION_CLAIMS_ENABLED": "true",
             **{"ANPFUEL_R2_" + name: value for name, value in STORAGE.items()}})
    # Export storage is HTTPS only, so this run has no storage.
    with disposable_database() as test_dsn:
        run(test_dsn, lambda origin, dsn: companies(origin, dsn, admin_key), hashlib.sha256(admin_key.encode()).hexdigest(),
            {"ANPFUEL_ENTERPRISE_BILLING_ENABLED": "false"})
