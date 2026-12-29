#!/usr/bin/env python3
"""Exercise the public guide without making a company or a network account."""
import json
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST
from reportcheck import PublicPages


def run(shots=None):
    if shots:
        shots.mkdir(parents=True,exist_ok=True)
    server = ThreadingHTTPServer(("127.0.0.1",0), partial(PublicPages,directory=str(DIST)))
    threading.Thread(target=server.serve_forever,daemon=True).start()
    origin = f"http://127.0.0.1:{server.server_address[1]}"
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch()
            page = browser.new_page(viewport={"width":1400,"height":940},locale="pt-BR")
            q = page.locator
            expect.set_options(timeout=15000)
            failed, errors = [], []
            page.on("pageerror", lambda err: errors.append(str(err)))
            page.on("request",lambda r: failed.append(r.url) if not r.url.startswith(origin+"/empresas/") else None)
            page.route("**/assets/lessons.*.json",lambda r:r.fulfill(status=503),times=1)
            page.goto(origin+"/empresas/ajuda/")
            q("#guide-retry").click()
            catalog = json.loads(next((DIST / "assets").glob("lessons.*.json")).read_text())
            expect(q("#guide-groups a")).to_have_count(len(catalog))
            def screen(name):
                page.evaluate("document.fonts.ready")
                page.evaluate("Promise.all([...document.images].filter(p=>p.y<innerHeight).map(p=>p.decode()))")
                assert page.evaluate("document.documentElement.scrollWidth<=innerWidth"), name
                if shots:
                    page.screenshot(path=shots/(name+".png"))
            screen("ajuda")
            crumb = q(".site-crumb")
            expect(crumb).to_have_text("Início / Abastevo Empresas / Como usar", use_inner_text=True)
            q("#guide-platform").select_option("app")
            expect(q("#guide-groups a")).to_have_count(50)
            q("#guide-query").fill("invalido convite")
            expect(q("#guide-groups a")).to_have_count(1)
            q("#guide-query").fill("nome-impossivel")
            expect(q("#guide-status")).to_contain_text("Nenhum tutorial")
            q("#guide-clear").click()
            q("#guide-query").fill("manutencao")
            q('#guide-groups a[href="#maintenance"]').click()
            expect(q("#lesson-title")).to_be_focused()
            expect(q("#lesson")).to_contain_text("Troca de óleo")
            screen("manutencao")
            button = q("figure button").first
            button.press("Enter")
            expect(q("#guide-dialog")).to_be_visible()
            page.keyboard.press("Escape")
            expect(button).to_be_focused()
            page.go_back()
            expect(q("#guide-query")).to_have_value("manutencao")
            q("#guide-clear").click()
            q('#guide-groups a[href="#trackers"]').click()
            screen("guia-rastreadores")
            expect(crumb).to_have_text("Início / Abastevo Empresas / Como usar / " + q("#lesson-title").inner_text(), use_inner_text=True)
            # The skip link moves inside the page. It is not the address of a lesson.
            q(".skip-link").press("Enter")
            page.wait_for_function("location.hash === '#conteudo'")
            page.wait_for_timeout(100)
            expect(q("#lesson-title")).to_be_visible()
            page.reload()
            expect(q("#guide-status")).to_have_text(f"{len(catalog)} tutoriais encontrados")
            page.goto(origin+"/empresas/ajuda/#trackers")
            expect(q("#lesson-title")).to_be_visible()
            page.set_viewport_size({"width":390,"height":840})
            screen("guia-celular")
            q("figure button").first.click()
            expect(q("#guide-dialog")).to_be_visible()
            expect(q(".guide-scroll img")).to_be_visible()
            page.wait_for_function("document.querySelector('.guide-scroll').scrollLeft > 0")
            q("#picture-close").click()
            page.goto(origin+"/empresas/ajuda/#inexistente")
            expect(q("#guide-status")).to_contain_text("Tutorial não encontrado")
            page.set_viewport_size({"width":320,"height":800})
            screen("guia-busca")
            for row in catalog:
                key=row["key"]
                page.evaluate("key=>{location.hash=key}",key)
                expect(q("#lesson-title")).to_have_text(row["title"])
                assert q(".guide-step").count()==len(row["steps"])
                assert page.evaluate("document.documentElement.scrollWidth<=innerWidth"),key
                if row.get("mobile") and row["steps"][0].get("image"):
                    expect(q(".guest-entry")).to_be_visible()
                    screen("guia-perfil")
            # Verify actual JPEG decoding and the red annotation, one file at a time.
            urls = {s["image"] for row in catalog for s in row["steps"] if s.get("image","").endswith(".jpg")}
            for url in sorted(urls):
                ok = page.evaluate("""async url=>{
                  const image = new Image();image.src=url;await image.decode();
                  const canvas=document.createElement("canvas");
                  canvas.width=image.width;canvas.height=image.height;
                  const ctx=canvas.getContext("2d");ctx.drawImage(image,0,0);
                  const p=ctx.getImageData(0,0,image.width,image.height).data;
                  let red=0;
                  for(let i=0;i<p.length;i+=4)if(p[i]>175&&p[i+1]<55&&p[i+2]<68)red++;
                  return red>100;
                }""",url)
                assert ok,url
            assert not errors and not failed, (errors,failed)
            assert page.evaluate("localStorage.length+sessionStorage.length")==0
            browser.close()
            print("PASS: guide search, retry, keyboard, 320px lessons and annotated screenshots",len(catalog),len(urls))
    finally:
        server.shutdown()
        server.server_close()


if __name__ == "__main__":
    run()
